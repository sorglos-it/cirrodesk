package coreapp

import (
	"context"
	"fmt"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

type fakeBackup struct{ err error }

func (f *fakeBackup) Backup(context.Context) (string, error) { return "2026-12-06T121000Z", f.err }
func (f *fakeBackup) List(context.Context) (core.BackupList, error) {
	return core.BackupList{KeyID: "0123456789abcdef", Runs: []core.BackupRun{}}, f.err
}

// cd.backup/api/* without a backup of its own (an API on MariaDB) is not found;
// with one it answers, and a second job while one runs is E_LIMIT.
func TestBackupActionsOfTheAPI(t *testing.T) {
	fx := newFixture(t)
	for _, a := range []string{core.ActBackup, core.ActList} {
		c := fx.OpenAdmin(t, wire.Open{App: core.AppBackup, Service: core.ServiceAPI, Action: a, Window: wire.MinWindow})
		if cl := c.closed(t); cl.Code != wire.CodeNotFound {
			t.Fatalf("%s without a backup: %+v", a, cl)
		}
	}
	f := &fakeBackup{}
	with := newFixtureWith(t, func(_ *harness, d *Deps) { d.Backup = f })
	for _, a := range []string{core.ActBackup, core.ActList} {
		c := with.OpenAdmin(t, wire.Open{App: core.AppBackup, Service: core.ServiceAPI, Action: a, Window: wire.MinWindow})
		c.result(t)
	}
	// Held and full are told apart (U48): the one passes, the other needs room.
	for err, want := range map[error]wire.Code{backup.ErrBusy: wire.CodeBusy, backup.ErrSpace: wire.CodeLimit} {
		f.err = err
		c := with.OpenAdmin(t, wire.Open{App: core.AppBackup, Service: core.ServiceAPI, Action: core.ActBackup, Window: wire.MinWindow})
		if cl := c.closed(t); cl.Code != want {
			t.Fatalf("%v: %+v, want %s", err, cl, want)
		}
	}
	f.err = fmt.Errorf("lock: %w", backup.ErrMoved)
	for _, a := range []string{core.ActBackup, core.ActList} {
		c := with.OpenAdmin(t, wire.Open{App: core.AppBackup, Service: core.ServiceAPI, Action: a, Window: wire.MinWindow})
		if cl := c.closed(t); cl.Code != wire.CodeInternal || cl.Message != backup.MovedText {
			t.Fatalf("%s moved: %+v", a, cl)
		}
	}
}
