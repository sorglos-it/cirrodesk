package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/audit"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/dbapi/memstore"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// The cases of U49 in this package: a removal waits core.RemoveWait and a
// margin for its answer, everything else keeps CallTimeout.

var removals = []string{core.ActDeactivate, core.ActUninstall, core.ActDeleteData}

// answerAfter plays the controller of one call: it takes the OPEN, grants,
// waits for the API's EOF, and answers ok after d. A call that gave up before
// d finds no channel any more, and send drops the frames (fakeHop.send).
func answerAfter(t *testing.T, hop *fakeHop, d time.Duration) {
	go func() {
		hop.await(t, "open")
		hop.send(grant(wire.MaxWindow, nil))
		hop.await(t, "eof")
		time.Sleep(d)
		hop.send(wire.Frame{Type: wire.TypeData, Channel: 1, Payload: []byte("ok")})
		hop.send(wire.Frame{Type: wire.TypeEOF, Channel: 1})
		cl, _ := json.Marshal(wire.Close{Status: wire.StatusOK})
		hop.send(wire.Frame{Type: wire.TypeClose, Channel: 1, Payload: cl})
	}()
}

func callAs(rl *Relay, hop *fakeHop, action string) ([]byte, wire.Code) {
	return rl.CallAs(context.Background(), hop, core.AppStore, core.ServiceController,
		action, json.RawMessage(`{"app":"vendor.app"}`), nil, nil, nil, nil)
}

// TestARemovalOutwaitsTheCallTimeout: the controller of a removal answers after
// CallTimeout, and after half the margin past RemoveWait. Both are answers,
// not E_TIMEOUT: the app is gone from its node, and the API must hear it.
func TestARemovalOutwaitsTheCallTimeout(t *testing.T) {
	for _, action := range removals {
		for _, after := range []time.Duration{CallTimeout + time.Second,
			core.RemoveWait + removeMargin/2} {
			t.Run(action+"/"+after.String(), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					rl, hop := newRelay(), newHop(wire.MaxTunnelChannels)
					answerAfter(t, hop, after)
					body, code := callAs(rl, hop, action)
					if code != "" || string(body) != "ok" {
						t.Fatalf("answer after %v: %q %q, want the result", after, body, code)
					}
				})
			})
		}
	}
}

// TestARemovalEndsAtItsBound: past RemoveWait and the margin the call ends
// with E_TIMEOUT, at that bound to the tick, and the API closes its hop with
// that code.
func TestARemovalEndsAtItsBound(t *testing.T) {
	for _, action := range removals {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rl, hop := newRelay(), newHop(wire.MaxTunnelChannels)
				answerAfter(t, hop, core.RemoveWait+removeMargin+time.Second)
				start := time.Now()
				if _, code := callAs(rl, hop, action); code != wire.CodeTimeout {
					t.Fatalf("code %q, want %q", code, wire.CodeTimeout)
				}
				// endHop waits Drain for the controller's CLOSE after the API's.
				if took, want := time.Since(start), core.RemoveWait+removeMargin+rl.Drain; took != want {
					t.Fatalf("the call ended after %v, want %v", took, want)
				}
				// Let the controller's late answer run out inside the bubble
				// before anything can fail.
				time.Sleep(2 * time.Second)
				if e := hop.await(t, "close"); e.cl != wire.Error(wire.CodeTimeout) {
					t.Fatalf("the API closed the hop with %+v, want E_TIMEOUT", e.cl)
				}
			})
		})
	}
}

// TestEveryOtherCallKeepsTheCallTimeout: the install and migrate of an
// update, a licence, a removal sent WITHOUT a user (CallController) and the
// transfer of an activation all end at CallTimeout.
func TestEveryOtherCallKeepsTheCallTimeout(t *testing.T) {
	for _, c := range []struct {
		name string
		call func(*Relay, *fakeHop) wire.Code
	}{
		{"CallAs install", func(rl *Relay, h *fakeHop) wire.Code { _, c := callAs(rl, h, core.ActInstall); return c }},
		{"CallAs migrate", func(rl *Relay, h *fakeHop) wire.Code { _, c := callAs(rl, h, core.ActMigrate); return c }},
		{"CallAs license", func(rl *Relay, h *fakeHop) wire.Code { _, c := callAs(rl, h, core.ActLicense); return c }},
		{"CallController deactivate", func(rl *Relay, h *fakeHop) wire.Code {
			_, c := rl.CallController(context.Background(), h, core.AppStore, core.ServiceController,
				core.ActDeactivate, json.RawMessage(`{"app":"vendor.app"}`), nil)
			return c
		}},
		{"Transfer activate", func(rl *Relay, h *fakeHop) wire.Code {
			_, c := rl.Transfer(context.Background(), h, core.AppStore, core.ServiceController,
				core.ActActivate, json.RawMessage(`{"app":"vendor.app"}`),
				core.Transfer{Size: 4, SHA256: bytes.Repeat([]byte{3}, 32)},
				bytes.NewReader([]byte("file")), nil, nil, nil, nil)
			return c
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rl, hop := newRelay(), newHop(wire.MaxTunnelChannels)
				answerAfter(t, hop, CallTimeout+time.Second)
				if code := c.call(rl, hop); code != wire.CodeTimeout {
					t.Fatalf("code %q after CallTimeout, want %q", code, wire.CodeTimeout)
				}
				time.Sleep(2 * time.Second)
			})
		})
	}
}

// TestARemovalWhoseSessionEndedStillEndsAtItsBound: the admin left, so the
// caller cut the call loose from the session (appstore,
// context.WithoutCancel), and the controller never answers. The call ends all
// the same, at RemoveWait + removeMargin: no wait of the API runs without a
// clock.
func TestARemovalWhoseSessionEndedStillEndsAtItsBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rl, hop := newRelay(), newHop(wire.MaxTunnelChannels)
		go func() {
			hop.await(t, "open")
			hop.send(grant(wire.MaxWindow, nil))
		}()
		session, leave := context.WithCancel(context.Background())
		leave()
		start := time.Now()
		_, code := rl.CallAs(context.WithoutCancel(session), hop, core.AppStore, core.ServiceController,
			core.ActUninstall, json.RawMessage(`{"app":"vendor.app"}`), nil, nil, nil, nil)
		if code != wire.CodeTimeout {
			t.Fatalf("code %q, want %q", code, wire.CodeTimeout)
		}
		if took, want := time.Since(start), core.RemoveWait+removeMargin+rl.Drain; took != want {
			t.Fatalf("the call ended after %v, want %v", took, want)
		}
	})
}

// doneStore refuses to write on a context that has ended, as a real database
// does, and keeps the deadline of the last write: memstore does neither.
type doneStore struct {
	dbapi.Store
	deadline time.Time
}

func (s *doneStore) LogAdd(ctx context.Context, e core.LogEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.deadline, _ = ctx.Deadline()
	return s.Store.LogAdd(ctx, e)
}

// TestTheLineOfAForwardedChannelOutlivesItsSession: the session ended before
// the line was written (the admin left, U49), and the line is there all the
// same, written on a round of its own (dbwait.RoundWait) and not on what was
// left of the session.
func TestTheLineOfAForwardedChannelOutlivesItsSession(t *testing.T) {
	db := &doneStore{Store: memstore.New()}
	rl := newRelay()
	rl.Log = &audit.Log{DB: db, Now: func() int64 { return 1790000000 }}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	rl.logChannel(ctx, lineUser, "vendor.app", "run", "c1", "", reason.Reason(""))
	rows, err := rl.Log.Query(context.Background(), core.LogQuery{Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("query: %v, %d lines, want the line of the channel", err, len(rows))
	}
	if d := db.deadline.Sub(start); d < dbwait.RoundWait-time.Second || d > dbwait.RoundWait+time.Second {
		t.Fatalf("the line was written with %v left, want a round of its own (%v)", d, dbwait.RoundWait)
	}
}
