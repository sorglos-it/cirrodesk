package rights

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbwait"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// failingRows is a store whose rows of rights cannot be read.
type failingRows struct {
	dbapi.Store
	err error
}

func (s failingRows) BlobGet(context.Context, string, string) (dbapi.Blob, error) {
	return dbapi.Blob{}, s.err
}

// TestABusyStoreAtTheRightsIsBusy is U7 at the first read of every channel:
// a busy store closes it E_BUSY, a store that is away E_UNREACHABLE, and the
// sentence is reason.DB for both. Code and sentence are compared one by one.
func TestABusyStoreAtTheRightsIsBusy(t *testing.T) {
	for _, c := range []struct {
		err  error
		want wire.Code
	}{
		{fmt.Errorf("x: %w", dbapi.ErrBusy), wire.CodeBusy},
		{errors.New("x"), wire.CodeUnreachable},
	} {
		fx := newFixture(t)
		fx.DB = failingRows{fx.DB, c.err}
		_, code, why := fx.checkAppOpen(t, fx.OfficeUser,
			wire.Open{App: termApp, Service: termSvc, Action: termAct, Window: wire.MinWindow})
		if code != c.want || why != reason.DB {
			t.Errorf("%v: code %s reason %q, want %s %q", c.err, code, why, c.want, reason.DB)
		}
	}
}

// onceFails is a store whose first OnceCreate fails with err and writes
// nothing; every later one is the store's own.
type onceFails struct {
	dbapi.Store
	err   error
	tries int
}

func (s *onceFails) OnceCreate(ctx context.Context, kind string, value []byte, data string, expires int64) error {
	if s.tries++; s.tries == 1 {
		return s.err
	}
	return s.Store.OnceCreate(ctx, kind, value, data, expires)
}

// TestABusyStoreAtTheTaskIsBusyAndNothingElse is U54: a task whose ID the
// store could not spend because it was busy closes E_BUSY, and the same task
// passes once on the next try and is a replay after that. Every other failure
// leaves open whether the task was spent and stays E_VERIFY -- dbwait's
// deadline among them, which can end a call in the middle of its COMMIT.
func TestABusyStoreAtTheTaskIsBusyAndNothingElse(t *testing.T) {
	action, _ := core.Lookup(core.AppStore, core.ServiceController, core.ActDeactivate)
	for _, c := range []struct {
		name string
		err  error
		code wire.Code
		why  reason.Reason
	}{
		{"the store spent its retries", fmt.Errorf("x: %w", dbapi.ErrBusy), wire.CodeBusy, reason.DB},
		{"dbwait's deadline ran out", fmt.Errorf("x: %w", dbwait.ErrBusy), wire.CodeVerify, reason.TaskSpent},
		{"the database is away", errors.New("x"), wire.CodeVerify, reason.TaskSpent},
		{"the task is spent", dbapi.ErrUsed, wire.CodeVerify, reason.TaskSpent},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.DB = &onceFails{Store: fx.DB, err: c.err}
			tk, code, why := Check(ctx, fx.DB, fx.List, Request{Action: action, Node: nodeOf(action),
				Session: fx.session(t, fx.AdminUser), Open: wire.Open{App: action.App, Service: action.Service,
					Action: action.Name, Window: wire.MinWindow, Task: fx.DeactivateTask(t)}}, now)
			if tk != nil || code != c.code || why != c.why {
				t.Fatalf("task %v code %s reason %q, want none, %s %q", tk != nil, code, why, c.code, c.why)
			}
			if c.code != wire.CodeBusy {
				return
			}
			// Nothing was written, so the same task passes once, and only once.
			if code := checkAs(t, fx, fx.AdminUser, action, fx.DeactivateTask(t)); code != "" {
				t.Fatalf("the same task after a busy store: %q", code)
			}
			if code := checkAs(t, fx, fx.AdminUser, action, fx.DeactivateTask(t)); code != wire.CodeVerify {
				t.Fatalf("a replay after it: %q", code)
			}
		})
	}
}
