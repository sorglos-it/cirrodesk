package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	cbackup "github.com/sorglos-it/cirrodesk/apps/server-controller/classes/backup"
	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/task"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

type fakeBackup struct {
	err      error
	run, app string
}

func (f *fakeBackup) Backup(context.Context) (string, error) { return "2026-12-06T121000Z", f.err }
func (f *fakeBackup) List(context.Context) (core.BackupList, error) {
	return core.BackupList{Runs: []core.BackupRun{}}, f.err
}
func (f *fakeBackup) RestoreApp(_ context.Context, run, app string) error {
	f.run, f.app = run, app
	return f.err
}

func restoreDecision(params string) access.Decision {
	a, _ := core.Lookup(core.AppBackup, core.ServiceController, core.ActRestoreApp)
	return access.Decision{Core: true, Action: a, Task: &task.Task{Params: json.RawMessage(params)}}
}

func TestBackupActions(t *testing.T) {
	f := &fakeBackup{}
	s := New(Deps{Backup: f})
	for _, a := range []string{core.ActBackup, core.ActList, core.ActRestoreApp} {
		if !s.Serves(core.AppBackup, core.ServiceController, a) {
			t.Errorf("%s is not served", a)
		}
	}
	if New(Deps{}).Serves(core.AppBackup, core.ServiceController, core.ActBackup) {
		t.Error("served without a Backuper")
	}
	ctx := context.Background()
	if v, cl := s.restoreApp(ctx, nil, restoreDecision(`{"run":"2026-12-06T121000Z","app":"org.sorglos.notes"}`), nil); cl != nil ||
		v != (core.BackupStarted{Run: "2026-12-06T121000Z"}) || f.app != "org.sorglos.notes" {
		t.Fatalf("%v %v %+v", v, cl, f)
	}
	f.app = ""
	if _, cl := s.restoreApp(ctx, nil, restoreDecision(`{"run":"../etc","app":"org.sorglos.notes"}`), nil); cl == nil || cl.Code != wire.CodeVerify || f.app != "" {
		t.Fatalf("a run that is a path: %v, reached %q", cl, f.app)
	}
	for err, want := range map[error]wire.Code{
		backup.ErrBusy:                          wire.CodeLimit,
		fmt.Errorf("x: %w", backup.ErrSpace):    wire.CodeLimit,
		cbackup.ErrNewer:                        wire.CodeForbidden,
		cbackup.ErrNoApp:                        wire.CodeNotFound,
		fmt.Errorf("%w: weg", cbackup.ErrNoRun): wire.CodeNotFound,
		errors.New("disk"):                      wire.CodeInternal,
	} {
		f.err = err
		if _, cl := s.backup(ctx, nil, access.Decision{}, nil); cl == nil || cl.Code != want {
			t.Errorf("%v: %v, want %s", err, cl, want)
		}
	}
	// A folder mounted over after the start: E_INTERNAL, whose sentence the
	// shell shows, and the sentence is German.
	f.err = fmt.Errorf("lock: %w", backup.ErrMoved)
	for _, act := range []func() *wire.Close{
		func() *wire.Close { _, cl := s.backup(ctx, nil, access.Decision{}, nil); return cl },
		func() *wire.Close { _, cl := s.backupList(ctx, nil, access.Decision{}, nil); return cl },
	} {
		if cl := act(); cl == nil || cl.Code != wire.CodeInternal || cl.Message != backup.MovedText {
			t.Errorf("moved: %+v", cl)
		}
	}
}
