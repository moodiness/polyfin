package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/silo"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

const diffTimeout = `{"message":"Server Error: Sorry, this diff is taking too long to generate."}`

func TestFollowOverlapsAppsAndKeepsTheirOrder(t *testing.T) {
	t.Parallel()
	body, err := json.Marshal(contract())
	if err != nil {
		t.Fatal(err)
	}
	pins := silo.Pins{
		Contract: silo.ContractPin{Repository: "org/server", Path: "api", Commit: "base", SHA256: fmt.Sprintf("%x", sha256.Sum256(body))},
		Apps: []silo.AppPin{
			{Repository: "org/first", Commit: "base"},
			{Repository: "org/second", Commit: "base"},
		},
	}
	// The first app cannot finish until the second reaches its tree.
	second := make(chan struct{})
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		reply := "base"
		switch req.URL.RequestURI() {
		case "/repos/org/server/commits/main", "/repos/org/first/commits/main", "/repos/org/second/commits/branch":
		case "/repos/org/server/contents/api?ref=base":
			reply = string(body)
		case "/repos/org/first/git/trees/base?recursive=1":
			select {
			case <-second:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			reply = `{"tree":[]}`
		case "/repos/org/second/git/trees/base?recursive=1":
			close(second)
			reply = `{"tree":[]}`
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := follow(ctx, &github{client: client}, pins, served, map[string]string{"second": "branch"})
	if err != nil {
		t.Fatal(err)
	}
	if got.changed() || len(got.apps) != 2 || got.apps[0].pin.Repository != "org/first" || got.apps[1].pin.Repository != "org/second" {
		t.Fatalf("unexpected report %+v", got)
	}
}

func compareApp(t *testing.T, status int, diff, currentTree string) (appReport, error) {
	t.Helper()
	pin := silo.AppPin{Repository: "org/app", Commit: "base", Files: []string{"same", "edited", "gone"}}
	reads := 0
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		code, body := http.StatusOK, ""
		switch req.URL.RequestURI() {
		case "/repos/org/app/commits/main":
			body = "head"
		case "/repos/org/app/git/trees/base?recursive=1":
			body = `{"tree":[{"path":"same","type":"blob","sha":"a"},{"path":"edited","type":"blob","sha":"b"},{"path":"gone","type":"blob","sha":"c"}]}`
		case "/repos/org/app/compare/base...head?per_page=1":
			code, body = status, diff
		case "/repos/org/app/git/trees/head?recursive=1":
			reads++
			if currentTree == "" || reads > 1 {
				t.Fatal("unexpected read of the current tree")
			}
			body = currentTree
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)),
			Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return followApp(t.Context(), &github{client: client}, pin, "main")
}

func TestDiffTimeoutComparesFollowedBlobs(t *testing.T) {
	t.Parallel()
	app, err := compareApp(t, 422, diffTimeout,
		`{"tree":[{"path":"same","type":"blob","sha":"a"},{"path":"edited","type":"blob","sha":"d"},{"path":"other","type":"blob","sha":"c"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := []fileChange{{path: "edited", change: "modified"}, {path: "gone", change: "removed or renamed"}}
	if !slices.Equal(app.files, want) {
		t.Fatalf("changes %v, want %v", app.files, want)
	}
	r := report{apps: []appReport{app}}
	var out strings.Builder
	r.write(&out)
	if !r.changed() || !strings.Contains(out.String(), "compared by blob ID") || strings.Contains(out.String(), "0 commits") {
		t.Fatal(out.String())
	}
}

func TestDiffTimeoutWithUnchangedFiles(t *testing.T) {
	t.Parallel()
	app, err := compareApp(t, 422, diffTimeout,
		`{"tree":[{"path":"same","type":"blob","sha":"a"},{"path":"edited","type":"blob","sha":"b"},{"path":"gone","type":"blob","sha":"c"}]}`)
	if err != nil || len(app.files) != 0 {
		t.Fatalf("app %+v, error %v", app, err)
	}
}

func TestComparisonErrorsAreReported(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status           int
		diff, tree, want string
	}{
		{422, `{"message":"Validation Failed"}`, "", "Validation Failed"},
		{403, diffTimeout, "", "403"},
		{422, diffTimeout, `{"tree":[],"truncated":true}`, "too large"},
		{422, diffTimeout, `{}`, "did not return the tree"},
	} {
		if _, err := compareApp(t, tc.status, tc.diff, tc.tree); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("error %v, want %q", err, tc.want)
		}
	}
}

func TestComparisonAtTheFileLimitChecksTheOtherPaths(t *testing.T) {
	t.Parallel()
	diff := `{"files":[` + strings.Repeat(`{"filename":"unrelated"},`, compareLimit-1) +
		`{"filename":"edited","status":"modified","additions":2}]}`
	app, err := compareApp(t, 200, diff, `{"tree":[{"path":"same","type":"blob","sha":"a"},{"path":"edited","type":"blob","sha":"d"}]}`)
	if err != nil || len(app.files) != 2 || app.files[0].change != "modified, +2 -0" || app.files[1].path != "gone" {
		t.Fatalf("app %+v, error %v", app, err)
	}
}

func TestComparisonKeepsRenameAndCounts(t *testing.T) {
	t.Parallel()
	app, err := compareApp(t, 200,
		`{"total_commits":5,"html_url":"https://example.org/diff","files":[{"status":"renamed","previous_filename":"gone","filename":"moved","additions":2,"deletions":1}]}`, "")
	if err != nil || app.commits != 5 || len(app.files) != 1 || app.files[0].change != "renamed to moved, +2 -1" ||
		!strings.HasPrefix(app.files[0].link, "https://example.org/diff#diff-") {
		t.Fatalf("app %+v, error %v", app, err)
	}
}
