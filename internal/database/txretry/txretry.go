// Package txretry runs a transaction again when it meets another one in a
// deadlock or a serialization failure. It stands apart from package
// database, whose tests use the stores that call it.
package txretry

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// attempts is how many times Run runs a transaction in all.
const attempts = 3

// Conflicted reports whether err is a serialization failure or a deadlock,
// which another attempt of the transaction may not meet.
func Conflicted(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}

// Run runs a transaction, and again while it is Conflicted, 3 times in
// all, after a short random pause, so that the transactions that met
// part; someone usually waits on it. run starts each attempt afresh: what
// an attempt collects is used once Run returns nil. A ctx ending during a
// pause returns its error.
func Run(ctx context.Context, run func() error) error {
	for attempt := 1; ; attempt++ {
		err := run()
		if attempt == attempts || !Conflicted(err) {
			return err
		}
		pause := time.NewTimer(20*time.Millisecond + rand.N(200*time.Millisecond))
		select {
		case <-ctx.Done():
			pause.Stop()
			return ctx.Err()
		case <-pause.C:
		}
	}
}
