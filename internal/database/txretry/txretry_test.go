package txretry

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// conflict is the conflict of an attempt, a deadlock or a serialization
// failure in turn, wrapped as a transaction returns it.
func conflict(attempt int) error {
	code := "40P01"
	if attempt%2 == 0 {
		code = "40001"
	}
	return fmt.Errorf("attempt %d: %w", attempt, &pgconn.PgError{Code: code})
}

// A transaction that keeps meeting conflicts runs 3 times in all, and
// returns the conflict of the last attempt.
func TestRunStopsAtTheThirdConflict(t *testing.T) {
	t.Parallel()
	var attempts int
	var last error
	err := Run(t.Context(), func() error {
		attempts++
		last = conflict(attempts)
		return last
	})
	if attempts != 3 || !errors.Is(err, last) {
		t.Errorf("ran %d times, returned %v; want 3 times, %v", attempts, err, last)
	}
}

// Another error, or none, ends Run at once.
func TestRunReturnsAnotherErrorAtOnce(t *testing.T) {
	t.Parallel()
	other := &pgconn.PgError{Code: "23505"}
	for _, want := range []error{other, errors.New("closed"), nil} {
		var attempts int
		err := Run(t.Context(), func() error {
			attempts++
			return want
		})
		if attempts != 1 || !errors.Is(err, want) {
			t.Errorf("%v: ran %d times, returned %v", want, attempts, err)
		}
	}
}

// A conflict after another attempt's conflict is run again too.
func TestRunTriesAgainUntilAnAttemptCommits(t *testing.T) {
	t.Parallel()
	var attempts int
	err := Run(t.Context(), func() error {
		if attempts++; attempts < 3 {
			return conflict(attempts)
		}
		return nil
	})
	if attempts != 3 || err != nil {
		t.Errorf("ran %d times, returned %v; want 3 times, nil", attempts, err)
	}
}

// A context that ends during the pause after a conflict ends Run with its
// error, without another attempt.
func TestRunReturnsTheContextEndedDuringThePause(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var attempts int
	err := Run(ctx, func() error {
		attempts++
		cancel()
		return conflict(attempts)
	})
	if attempts != 1 || !errors.Is(err, context.Canceled) {
		t.Errorf("ran %d times, returned %v; want once, %v", attempts, err, context.Canceled)
	}
}

// After the last attempt, Run returns its conflict without pausing: a
// context ended then does not replace it.
func TestRunDoesNotPauseAfterTheLastAttempt(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var attempts int
	var last error
	err := Run(ctx, func() error {
		if attempts++; attempts == 3 {
			cancel()
		}
		last = conflict(attempts)
		return last
	})
	if attempts != 3 || !errors.Is(err, last) {
		t.Errorf("ran %d times, returned %v; want 3 times, %v", attempts, err, last)
	}
}
