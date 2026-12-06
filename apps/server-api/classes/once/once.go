// Package once counts the wrong MACs against a pairing or join code (A13,
// Frage 23 in docs/thomas-entscheidet.md). Both handlers peek at the code,
// check the MAC and spend the code only for the right one, so a wrong MAC no
// longer burns a valid code -- and without a count it would cost nothing at
// all, an unbounded number of guesses against one code. Limit wrong MACs lock
// the code by spending it.
package once

import (
	"context"
	"errors"
	"log/slog"

	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
)

// Limit is the number of wrong MACs that locks a code: 3, decided on
// 24.10.2026 from measurement M3 (docs/messungen-m1-m3.md). An honest admin
// makes none -- the secret travels in the code unchanged -- so the two above
// one are room for a retry that got lost on the way.
const Limit = 3

// Miss counts one wrong MAC against the code of kind named by hash and, at
// the Limit-th, spends the code. locked reports that THIS call spent it, so
// the journal gets one line per lock and not one per racer.
//
// The count lies in the database beside the code, as one-time values of
// missKind: the code's hash plus the number of the miss. So it holds across a
// restart and across every API on the database, and it is atomic for the
// reason OnceCreate is: of two misses racing for one number exactly one gets
// it, and the other takes the next. A miss row lives tunnel.PairLifetime from
// now, which is at least as long as the code it counts against can still
// live, so OncePurge cannot reset a count while the code is valid.
//
// All Limit rows standing and the code not spent is a lock that failed
// before (the database did not take the OnceUse): the call spends it again.
// An error means the miss may not be counted; the MAC was wrong all the same,
// so the caller's answer does not change, and the line here says so.
func Miss(ctx context.Context, db dbapi.Local, kind, missKind string, hash []byte, now int64) (locked bool, err error) {
	for n := byte(1); n <= Limit; n++ {
		err := db.OnceCreate(ctx, missKind, append(hash[:len(hash):len(hash)], n), "", now+tunnel.PairLifetime)
		if errors.Is(err, dbapi.ErrUsed) {
			continue // the n-th miss was counted before
		}
		if err != nil {
			slog.Warn("a wrong MAC against a one-time code was not counted", "kind", kind)
			return false, err
		}
		if n < Limit {
			return false, nil
		}
		break
	}
	switch _, err := db.OnceUse(ctx, kind, hash, now); {
	case err == nil:
		// Neither the hash nor the secret: the kind says which step of an
		// installation lost its code, which is all an operator needs.
		slog.Warn("a one-time code is locked after wrong MACs", "kind", kind, "misses", Limit)
		return true, nil
	case errors.Is(err, dbapi.ErrUsed), errors.Is(err, dbapi.ErrNotFound):
		return false, nil // spent by its holder, by another miss, or run out
	default:
		slog.Warn("a one-time code could not be locked after wrong MACs", "kind", kind)
		return false, err
	}
}
