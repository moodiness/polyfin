package notifications

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/moodiness/polyfin/internal/tasks"
)

// Each run of a scheduled task that ends, done, failed or cancelled, is
// told to the server's targets and administrators' own, as task_completed
// to webhooks and as TaskCompleted to Jellyfin targets; members' targets
// cannot choose it.
func TestTaskRunsAreToldAsTheyEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if _, err := h.Create(t.Context(), &h.member, h.webhook("/member", TaskCompleted)); !errors.Is(err, ErrInvalidEvents) {
		t.Fatalf("a member's target chose task_completed: %v", err)
	}
	h.add(t, nil, h.webhook("/server", TaskCompleted))
	h.add(t, &h.admin, h.webhook("/admin", TaskCompleted))
	h.add(t, nil, h.jellyfinTarget("/jellyfin", JellyfinTaskCompleted))
	h.add(t, &h.member, h.jellyfinTarget("/member-jellyfin", JellyfinTaskCompleted))
	if err := h.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(h.loaded)

	registry := tasks.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	text := func(name string) map[string]tasks.Text {
		return map[string]tasks.Text{"en": {Name: name, Description: "Does " + name + "."}}
	}
	registry.Register(tasks.Task{Key: "Breaks", Category: tasks.CategoryMaintenance, Text: text("Breaks"),
		Run: func(context.Context) error { return errors.New("the disk is full") }})
	registry.Register(tasks.Task{Key: "Works", Category: tasks.CategoryLibrary, Text: text("Works"),
		Run: func(context.Context) error { return nil }})
	started := make(chan struct{})
	registry.Register(tasks.Task{Key: "Waits", Category: tasks.CategoryLiveTV, Text: text("Waits"),
		Run: func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() }})
	registry.OnEnded(h.TaskEnded)
	registry.Start(t.Context())

	if err := registry.Run(tasks.ID("Breaks")); err != nil {
		t.Fatal(err)
	}
	h.targets.wait(t, "/server", 1)
	if err := registry.Run(tasks.ID("Works")); err != nil {
		t.Fatal(err)
	}
	h.targets.wait(t, "/server", 2)
	if err := registry.Run(tasks.ID("Waits")); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := registry.Cancel(tasks.ID("Waits")); err != nil {
		t.Fatal(err)
	}
	got := h.targets.wait(t, "/server", 3)
	h.targets.wait(t, "/admin", 3)
	jellyfin := h.targets.wait(t, "/jellyfin", 3)
	h.idle(t)
	if got := h.targets.at("/member-jellyfin"); len(got) != 0 {
		t.Errorf("a member's Jellyfin target was told of %d runs", len(got))
	}

	for i, want := range []struct {
		key, result, category, title, status string
		err                                  any
	}{
		{"Breaks", TaskFailed, "Maintenance", "Task failed: Breaks", "Failed", "the disk is full"},
		{"Works", TaskDone, "Library", "Task done: Works", "Completed", nil},
		{"Waits", TaskCancelled, "Live TV", "Task cancelled: Waits", "Cancelled", nil},
	} {
		body := got[i].body
		task, _ := body["task"].(map[string]any)
		if body["type"] != TaskCompleted || body["title"] != want.title || task == nil {
			t.Fatalf("message %d: %v", i, body)
		}
		fields(t, want.key, task, map[string]any{"id": tasks.ID(want.key), "key": want.key, "name": want.key, "description": "Does " + want.key + ".",
			"category": want.category, "result": want.result})
		if want.err == nil {
			if task["error"] != nil {
				t.Errorf("%s: error %v", want.key, task["error"])
			}
		} else if task["error"] != want.err {
			t.Errorf("%s: error %v, want %v", want.key, task["error"], want.err)
		}
		if seconds, ok := task["duration"].(float64); !ok || seconds < 0 || task["startedAt"] == nil || task["endedAt"] == nil {
			t.Errorf("%s: %v", want.key, task)
		}
		fields(t, "Jellyfin "+want.key, jellyfin[i].body, map[string]any{"NotificationType": JellyfinTaskCompleted, "TaskId": tasks.ID(want.key),
			"TaskName": want.key, "TaskDescription": "Does " + want.key + ".", "TaskCategory": want.category, "TaskState": "Idle",
			"ResultKey": want.key, "ResultName": want.key, "ResultStatus": want.status})
		if message, ok := jellyfin[i].body["ResultErrorMessage"]; !ok || message != want.err {
			t.Errorf("Jellyfin %s: ResultErrorMessage %v, want %v", want.key, message, want.err)
		}
	}
}
