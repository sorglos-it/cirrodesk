package coreapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// The cases of U7: a core channel whose store was busy closes with E_BUSY, one
// whose store was away with E_UNREACHABLE, and the sentence is reason.DB for
// both. Code and sentence are compared one by one, never as an errClose as a
// whole (see errClose).

// TestABusyStoreClosesACoreChannelWithBusy is case (a) and (b) at a handler
// (store.go, SetSetting): each of the three held locks of httpapi.IsBusy is
// E_BUSY, and an error that is none of them stays E_UNREACHABLE.
func TestABusyStoreClosesACoreChannelWithBusy(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want wire.Code
	}{
		{"the store spent its retries", fmt.Errorf("x: %w", dbapi.ErrBusy), wire.CodeBusy},
		{"dbwait's deadline ran out", fmt.Errorf("x: %w", dbwait.ErrBusy), wire.CodeBusy},
		{"another API holds the step", state.ErrBusy, wire.CodeBusy},
		{"the database is away", errors.New("x"), wire.CodeUnreachable},
	} {
		t.Run(c.name, func(t *testing.T) {
			ru := &refusingUpdates{fakeUpdates: &fakeUpdates{}, err: c.err}
			fx := newFixtureWith(t, func(_ *harness, d *Deps) { d.Updates = ru })
			ch := fx.Open(t, wire.Open{App: core.AppStore, Service: core.ServiceAPI,
				Action: core.ActSetUpdate, Window: wire.MinWindow,
				Params: json.RawMessage(`{"target":"` + trust.AutoAPI + `","mode":"` + store.ModeAuto + `"}`)})
			cl := ch.closed(t)
			if cl.Code != c.want || cl.Message != string(reason.DB) {
				t.Fatalf("close %s %q, want %s %q", cl.Code, cl.Message, c.want, reason.DB)
			}
			e := fx.waitEntry(t, core.AppStore, core.ActSetUpdate)
			if e.Result != string(c.want) || e.Detail != string(reason.DB) {
				t.Fatalf("log entry %q %q, want %q %q", e.Result, e.Detail, c.want, reason.DB)
			}
		})
	}
}

// TestABusyStoreBeforeTheHandlerIsBusy is case (c): the reads before any
// handler runs follow the same rule -- rights.Check's, the first of every
// channel; the dispatcher's own read of the rights of a core channel
// (rights.Of), where the store fails from the second read on; and the row of
// an app channel (AppGet).
func TestABusyStoreBeforeTheHandlerIsBusy(t *testing.T) {
	for _, busy := range []bool{true, false} {
		err, want := errors.New("x"), wire.CodeUnreachable
		if busy {
			err, want = fmt.Errorf("x: %w", dbapi.ErrBusy), wire.CodeBusy
		}
		t.Run(fmt.Sprintf("rights busy=%v", busy), func(t *testing.T) {
			fx := newFixture(t)
			reads := 0
			fx.Lying.appListErr = func() error {
				if reads++; reads > 1 {
					return err
				}
				return nil
			}
			cl := fx.Open(t, wire.Open{App: core.AppDesktop, Service: core.ServiceAPI,
				Action: core.ActMe, Window: wire.MinWindow}).closed(t)
			if reads != 2 {
				t.Fatalf("%d reads of the apps, want rights.Check's and the dispatcher's", reads)
			}
			if cl.Code != want || cl.Message != string(reason.DB) {
				t.Fatalf("close %s %q, want %s %q", cl.Code, cl.Message, want, reason.DB)
			}
		})
		t.Run(fmt.Sprintf("rights.Check busy=%v", busy), func(t *testing.T) {
			fx := newFixture(t)
			fx.Lying.appListErr = func() error { return err }
			cl := fx.Open(t, wire.Open{App: core.AppDesktop, Service: core.ServiceAPI,
				Action: core.ActMe, Window: wire.MinWindow}).closed(t)
			if cl.Code != want || cl.Message != string(reason.DB) {
				t.Fatalf("close %s %q, want %s %q", cl.Code, cl.Message, want, reason.DB)
			}
		})
		t.Run(fmt.Sprintf("app row busy=%v", busy), func(t *testing.T) {
			fx := newFixture(t)
			fx.PutApp(t, appY, true)
			fx.Lying.appGetErr = err
			cl := fx.Open(t, wire.Open{App: appY, Service: appSvc, Action: appAct,
				Window: wire.MinWindow, E2E: make([]byte, wire.HandshakeSize)}).closed(t)
			if cl.Code != want || cl.Message != string(reason.DB) {
				t.Fatalf("close %s %q, want %s %q", cl.Code, cl.Message, want, reason.DB)
			}
		})
	}
}

// TestARollbackThatFailsBusyStaysUnreachable is case (d), users.go at the
// seat: the licence refused, and putting the row back failed with a busy
// store. The change stands, and E_BUSY would tell the admin to ask again,
// which undoes nothing; it stays E_UNREACHABLE.
func TestARollbackThatFailsBusyStaysUnreachable(t *testing.T) {
	fx := usersFixture(t)
	st := &fakeStore{seats: map[string]seatAnswer{appY: {n: 4, allowed: false}}}
	fx.D.Store = st
	puts := 0
	fx.Lying.rightsPutErr = func() error {
		puts++
		if puts > 1 {
			return fmt.Errorf("x: %w", dbapi.ErrBusy)
		}
		return nil
	}
	code := fx.refuse(t, core.ActSetRights,
		core.RoleRights{Role: trust.RoleAdmin, Rights: []string{appY + "/" + core.RightUse}})
	if puts != 2 {
		t.Fatalf("%d puts of the row, want the change and the rollback", puts)
	}
	if code != wire.CodeUnreachable {
		t.Fatalf("close code %q, want %q", code, wire.CodeUnreachable)
	}
}

// TestTheCauseNeverShows is case (e): the store's error rides along for
// codeOf only. Error is the code alone, so no text of the driver reaches a
// log through it.
func TestTheCauseNeverShows(t *testing.T) {
	err := failDB(errors.New("dsn=secret"))
	if got := err.Error(); got != string(wire.CodeUnreachable) {
		t.Fatalf("Error() = %q, want the code alone", got)
	}
	if codeOf(err) != wire.CodeUnreachable || reasonOf(err) != reason.DB {
		t.Fatalf("code %s reason %q", codeOf(err), reasonOf(err))
	}
	busy := failDB(dbapi.ErrBusy)
	if busy.Error() != string(wire.CodeUnreachable) || codeOf(busy) != wire.CodeBusy || reasonOf(busy) != reason.DB {
		t.Fatalf("busy: Error %q code %s reason %q", busy.Error(), codeOf(busy), reasonOf(busy))
	}
}
