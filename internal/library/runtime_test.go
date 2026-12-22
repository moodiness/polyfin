package library

import (
	"testing"
	"time"
)

func TestAddonRuntimeIncludesSeconds(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]time.Duration{
		"6m 22s":            6*time.Minute + 22*time.Second,
		"1h02m09s":          time.Hour + 2*time.Minute + 9*time.Second,
		"44 seconds":        44 * time.Second,
		"90 SEC":            90 * time.Second,
		"1h 42min":          102 * time.Minute,
		"102":               102 * time.Minute,
		"1 hour 12 minutes": 72 * time.Minute,
		"":                  0,
	} {
		if got := parseRuntime(text); got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}
