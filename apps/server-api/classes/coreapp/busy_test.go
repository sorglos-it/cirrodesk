package coreapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/session"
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

// busySite is one place of this package that answers failDB: the OPEN that
// reaches it, made on a fresh fixture, and the store method whose call there
// is the one that fails.
type busySite struct {
	name, method string
	open         func(t *testing.T, fx *usersFx) wire.Open
}

func desktopOpen(action, params string) wire.Open {
	o := wire.Open{App: core.AppDesktop, Service: core.ServiceAPI, Action: action, Window: wire.MinWindow}
	if params != "" {
		o.Params = json.RawMessage(params)
	}
	return o
}

// TestEveryStoreSiteAnswersBusy is the table over the failDB sites (KLEIN 1 of
// the review of #385): each runs once as it is, which counts how often its
// action calls the method, and once on a fresh fixture where the LAST of those
// calls -- the handler's own -- answers dbapi.ErrBusy. The channel has to close
// E_BUSY with reason.DB, so a site that went back to failWhy shows here.
func TestEveryStoreSiteAnswersBusy(t *testing.T) {
	setRights := func(t *testing.T, fx *usersFx) wire.Open {
		fx.D.Store = &fakeStore{seats: map[string]seatAnswer{}}
		return usersOpen(t, core.ActSetRights, core.RoleRights{Role: trust.RoleAdmin, Rights: []string{appY + "/" + appAct}})
	}
	totpConfirm := func(t *testing.T, fx *usersFx) wire.Open {
		var begin core.TOTPBegin
		if err := json.Unmarshal(fx.call(t, core.ActTOTPBegin, ""), &begin); err != nil {
			t.Fatalf("begin: %v", err)
		}
		return desktopOpen(core.ActTOTPConfirm, `{"code":"`+totpCode(t, begin.Secret)+`"}`)
	}
	totpOff := func(t *testing.T, fx *usersFx) wire.Open {
		secret := fx.totpOn(t)
		return desktopOpen(core.ActTOTPOff, `{"code":"`+totpCodeAt(t, secret, testNow+session.TOTPPeriod)+`"}`)
	}
	plain := func(o func(t *testing.T) wire.Open) func(*testing.T, *usersFx) wire.Open {
		return func(t *testing.T, _ *usersFx) wire.Open { return o(t) }
	}
	for _, c := range []busySite{
		{"me", "UserGet", plain(func(*testing.T) wire.Open { return desktopOpen(core.ActMe, "") })},
		{"apps", "AppList", plain(func(*testing.T) wire.Open { return desktopOpen(core.ActApps, "") })},
		{"totp-confirm, the step", "OnceCreate", totpConfirm},
		{"totp-confirm, the secret", "UserSetTOTP", totpConfirm},
		{"totp-off, the lock", "BlobGet", totpOff},
		{"totp-off, the step", "OnceCreate", totpOff},
		{"totp-off, the secret", "UserSetTOTP", totpOff},
		{"list", "UserGet", plain(func(t *testing.T) wire.Open { return usersOpen(t, core.ActList, nil) })},
		{"rights", "BlobGet", plain(func(t *testing.T) wire.Open { return usersOpen(t, core.ActRights, nil) })},
		{"set-rights, the read", "BlobGet", setRights},
		{"set-rights, the write", "BlobPut", setRights},
		{"pair-code", "OnceCreate", plain(func(t *testing.T) wire.Open { return usersOpen(t, core.ActPairCode, nil) })},
		{"pending", "PendingList", plain(func(t *testing.T) wire.Open { return usersOpen(t, core.ActPending, nil) })},
		{"pending-api", "BlobFrom", plain(func(t *testing.T) wire.Open { return usersOpen(t, core.ActPendingAPI, nil) })},
		{"log", "LogQuery", plain(func(t *testing.T) wire.Open {
			return usersOpen(t, core.ActLog, core.LogQuery{Limit: 10})
		})},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx := usersFixture(t)
			o := c.open(t, fx)
			fx.Lying.countFrom(c.method, 0)
			if cl := fx.Open(t, o).closed(t); cl.Status != wire.StatusOK {
				t.Fatalf("the action as it is: close %+v", cl)
			}
			n := fx.Lying.counted(c.method)
			if n == 0 {
				t.Fatalf("%s is never called", c.method)
			}
			fx = usersFixture(t)
			o = c.open(t, fx)
			fx.Lying.countFrom(c.method, n)
			cl := fx.Open(t, o).closed(t)
			if cl.Code != wire.CodeBusy || cl.Message != string(reason.DB) {
				t.Fatalf("call %d of %s busy: close %s %q, want %s %q", n, c.method, cl.Code, cl.Message, wire.CodeBusy, reason.DB)
			}
		})
	}
	// join-code asks no store of its own but task 18's join codes, which the
	// fixture stands in for.
	t.Run("join-code", func(t *testing.T) {
		fx := usersFixture(t)
		fx.Join.err = fmt.Errorf("x: %w", dbapi.ErrBusy)
		cl := fx.Open(t, usersOpen(t, core.ActJoinCode, nil)).closed(t)
		if cl.Code != wire.CodeBusy || cl.Message != string(reason.DB) {
			t.Fatalf("close %s %q", cl.Code, cl.Message)
		}
	})
}

// busyRows answers Rows of the updates with err.
type busyRows struct {
	*fakeUpdates
	err error
}

func (b *busyRows) Rows(context.Context) ([]core.UpdateInfo, error) { return nil, b.err }

// TestBusyUpdateRowsAreBusy is the one failDB site the table above cannot
// reach through the store: cd.store/updates asks package updates, which the
// fixture stands in for.
func TestBusyUpdateRowsAreBusy(t *testing.T) {
	for _, c := range []struct {
		err  error
		want wire.Code
	}{
		{fmt.Errorf("x: %w", dbapi.ErrBusy), wire.CodeBusy},
		{errors.New("x"), wire.CodeUnreachable},
	} {
		fx := newFixtureWith(t, func(_ *harness, d *Deps) { d.Updates = &busyRows{&fakeUpdates{}, c.err} })
		cl := fx.Open(t, wire.Open{App: core.AppStore, Service: core.ServiceAPI,
			Action: core.ActUpdates, Window: wire.MinWindow}).closed(t)
		if cl.Code != c.want || cl.Message != string(reason.DB) {
			t.Errorf("%v: close %s %q, want %s %q", c.err, cl.Code, cl.Message, c.want, reason.DB)
		}
	}
}
