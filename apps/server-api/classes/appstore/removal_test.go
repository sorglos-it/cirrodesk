package appstore

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/proof"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// The cases of U49 in this package: a removal waits for its controller on a
// context the admin's leaving does not end, and what it writes after the yes
// -- the row and the log entry -- goes on a round of its own.

// leavingSender is the controller of a removal that takes long: while it
// works, the admin leaves (leave ends the context of the request). A call
// whose own context ended by then ends as the relay would end it, with
// E_TIMEOUT; otherwise the controller answers as fakeSender does.
type leavingSender struct {
	*fakeSender
	leave func()
}

func (s *leavingSender) Call(ctx context.Context, node, action string, params json.RawMessage,
	tk *sign.Envelope, client []byte, pr, confirm *proof.Proof) ([]byte, wire.Code) {
	s.leave()
	if ctx.Err() != nil {
		return nil, wire.CodeTimeout
	}
	return s.fakeSender.Call(ctx, node, action, params, tk, client, pr, confirm)
}

// doneStore refuses every write of a removal on a context that has ended, as
// a real database does, and keeps the deadlines of those writes: memstore
// does neither.
type doneStore struct {
	dbapi.Store
	deadlines []time.Time
}

func (s *doneStore) wrote(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d, _ := ctx.Deadline()
	s.deadlines = append(s.deadlines, d)
	return nil
}

func (s *doneStore) AppPut(ctx context.Context, a dbapi.App) error {
	if err := s.wrote(ctx); err != nil {
		return err
	}
	return s.Store.AppPut(ctx, a)
}

func (s *doneStore) AppDelete(ctx context.Context, id string) error {
	if err := s.wrote(ctx); err != nil {
		return err
	}
	return s.Store.AppDelete(ctx, id)
}

func (s *doneStore) BlobDelete(ctx context.Context, kind, id string) error {
	if err := s.wrote(ctx); err != nil {
		return err
	}
	return s.Store.BlobDelete(ctx, kind, id)
}

func (s *doneStore) LogAdd(ctx context.Context, e core.LogEntry) error {
	if err := s.wrote(ctx); err != nil {
		return err
	}
	return s.Store.LogAdd(ctx, e)
}

// removal is one of the three, with the row it leaves and the line it writes.
type removal struct {
	name   string
	setup  func(*testing.T, actFixture)
	run    func(context.Context, *testing.T, actFixture) (wire.Code, error)
	row    func(*testing.T, actFixture) // the row as the removal leaves it
	detail string
}

var removalCases = []removal{
	{
		name:  core.ActDeactivate,
		setup: func(t *testing.T, af actFixture) { af.activated(t, "long file name", keptApp, 0x90) },
		run: func(c context.Context, t *testing.T, af actFixture) (wire.Code, error) {
			p := &core.AppParams{App: keptApp}
			return af.St.Deactivate(c, DeactivateRequest{
				Carried: af.carried(t, ctlNode, core.ActDeactivate, p, 0x94), Params: p})
		},
		row: func(t *testing.T, af actFixture) {
			if row, err := af.S.DB.AppGet(ctx, keptApp); err != nil || row.Active {
				t.Fatalf("row %+v, %v: want the app there and switched off", row, err)
			}
		},
		detail: "deaktiviert",
	},
	{
		name:  core.ActUninstall,
		setup: func(t *testing.T, af actFixture) { af.activated(t, "long file name", keptApp, 0x90) },
		run: func(c context.Context, t *testing.T, af actFixture) (wire.Code, error) {
			p := &core.UninstallParams{App: keptApp}
			return af.St.Uninstall(c, UninstallRequest{
				Carried: af.carried(t, ctlNode, core.ActUninstall, p, 0x95), Params: p})
		},
		row: func(t *testing.T, af actFixture) {
			if _, err := af.S.DB.AppGet(ctx, keptApp); !errors.Is(err, dbapi.ErrNotFound) {
				t.Fatalf("the row outlived the uninstall: %v", err)
			}
		},
		detail: "deinstalliert",
	},
	{
		name:  core.ActDeleteData,
		setup: kept,
		run: func(c context.Context, t *testing.T, af actFixture) (wire.Code, error) {
			p := &core.AppParams{App: keptApp}
			return af.St.DeleteData(c, DeleteDataRequest{
				Carried: af.carried(t, ctlNode, core.ActDeleteData, p, 0x96), Params: p})
		},
		row: func(t *testing.T, af actFixture) {
			if _, err := af.S.DB.AppGet(ctx, keptApp); !errors.Is(err, dbapi.ErrNotFound) {
				t.Fatalf("the row of kept data outlived its deletion: %v", err)
			}
		},
		detail: "aufgehobene Daten gelöscht",
	},
}

// lines counts the log entries of the app with detail.
func lines(t *testing.T, af actFixture, detail string) int {
	t.Helper()
	entries, err := af.St.Log.Query(ctx, core.LogQuery{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if e.Kind == core.LogApp && e.App == keptApp && e.Detail == detail {
			n++
		}
	}
	return n
}

// watched puts doneStore under the fixture, after its setup wrote what it
// needed, so only the writes of the removal are watched.
func watched(af actFixture) *doneStore {
	db := &doneStore{Store: af.S.DB}
	af.S.DB = db
	af.St.Log.DB = db
	return db
}

// TestTheAdminLeavesDuringARemoval: the admin leaves while the controller
// works. The call waits all the same, the controller's yes is heard, and the
// row and the log entry follow the node -- each written on a round of its own
// (dbwait.RoundWait), not on the request's context and not on what was left
// of the call's.
func TestTheAdminLeavesDuringARemoval(t *testing.T) {
	for _, c := range removalCases {
		t.Run(c.name, func(t *testing.T) {
			af := newActFixture(t)
			c.setup(t, af)
			af.Send.sents = nil
			db := watched(af)
			rctx, leave := context.WithCancel(ctx)
			defer leave()
			af.St.Send = &leavingSender{fakeSender: af.Send, leave: leave}
			start := time.Now()
			if code, err := c.run(rctx, t, af); code != "" || err != nil {
				t.Fatalf("the removal ended with %q, %v after the admin left, want ok", code, err)
			}
			c.row(t, af)
			if n := lines(t, af, c.detail); n != 1 {
				t.Fatalf("%d log entries %q, want 1", n, c.detail)
			}
			if len(db.deadlines) == 0 {
				t.Fatal("the removal wrote nothing")
			}
			for _, d := range db.deadlines {
				if left := d.Sub(start); left < dbwait.RoundWait-time.Second || left > dbwait.RoundWait+5*time.Second {
					t.Fatalf("a write had %v left, want a round of its own (%v)", left, dbwait.RoundWait)
				}
			}
		})
	}
}

// TestARemovalTheControllerDidNotFinishChangesNothing: the call ended without
// a yes (E_TIMEOUT past its bound). The row stays as it was and no log entry
// says the app went.
func TestARemovalTheControllerDidNotFinishChangesNothing(t *testing.T) {
	for _, c := range removalCases {
		t.Run(c.name, func(t *testing.T) {
			af := newActFixture(t)
			c.setup(t, af)
			before, err := af.S.DB.AppGet(ctx, keptApp)
			if err != nil {
				t.Fatal(err)
			}
			af.Send.code = wire.CodeTimeout
			if code, _ := c.run(ctx, t, af); code != wire.CodeTimeout {
				t.Fatalf("code %q, want %q", code, wire.CodeTimeout)
			}
			after, err := af.S.DB.AppGet(ctx, keptApp)
			if err != nil || after.Active != before.Active || after.Version != before.Version {
				t.Fatalf("row %+v, %v after a removal without a yes, want %+v", after, err, before)
			}
			if n := lines(t, af, c.detail); n != 0 {
				t.Fatalf("%d log entries %q for a removal without a yes", n, c.detail)
			}
		})
	}
}
