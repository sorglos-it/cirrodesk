package coreapp

import (
	"context"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/audit"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/dbapi/memstore"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// doneLogStore refuses to write on a context that has ended, as a real
// database does, and keeps the deadline of the last write: memstore does
// neither.
type doneLogStore struct {
	dbapi.Store
	deadline time.Time
}

func (s *doneLogStore) LogAdd(ctx context.Context, e core.LogEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.deadline, _ = ctx.Deadline()
	return s.Store.LogAdd(ctx, e)
}

// TestTheLineOfAChannelOutlivesItsSession (decision B of U49): the session
// ended while the channel ran -- the admin left during a removal that waits
// up to core.RemoveWait -- and the line of the channel is written all the
// same, on a round of its own (dbwait.RoundWait), not on what was left of the
// session.
func TestTheLineOfAChannelOutlivesItsSession(t *testing.T) {
	db := &doneLogStore{Store: memstore.New()}
	d := &Dispatcher{Deps: Deps{Log: &audit.Log{DB: db, Now: func() int64 { return 1790000000 }}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	d.logLine(ctx, "u1", core.AppStore, core.ActUninstall, "ctl-1", wire.CodeTimeout, "")
	rows, err := d.Log.Query(context.Background(), core.LogQuery{Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("query: %v, %d lines, want the line of the channel", err, len(rows))
	}
	if rows[0].Kind != core.LogChannel || rows[0].Result != string(wire.CodeTimeout) {
		t.Fatalf("line %+v, want the channel's with E_TIMEOUT", rows[0])
	}
	if left := db.deadline.Sub(start); left < dbwait.RoundWait-time.Second || left > dbwait.RoundWait+time.Second {
		t.Fatalf("the line was written with %v left, want a round of its own (%v)", left, dbwait.RoundWait)
	}
}
