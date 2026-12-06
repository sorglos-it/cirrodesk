package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
)

const app = "org.sorglos.notes"

type apps map[string]dbapi.App

func (a apps) Apps(context.Context) ([]dbapi.App, error) {
	var out []dbapi.App
	for _, x := range a {
		out = append(out, x)
	}
	return out, nil
}

func (a apps) App(_ context.Context, id string) (dbapi.App, error) {
	x, ok := a[id]
	if !ok {
		return dbapi.App{}, dbapi.ErrNotFound
	}
	return x, nil
}

type stand struct {
	n       *Node
	data    string
	stopped []string
	started []string
}

func newNode(t *testing.T, version string) *stand {
	t.Helper()
	base := t.TempDir()
	k, err := backup.Derive(bytes.Repeat([]byte{7}, 64))
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(base, "runs"), 0o700)
	st, err := backup.OpenStore(filepath.Join(base, "runs"), k)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.Free = func(string) (int64, error) { return 1 << 40, nil }
	s := &stand{data: filepath.Join(base, "apps")}
	clock := time.Date(2026, 12, 6, 12, 10, 0, 0, time.UTC)
	s.n = &Node{
		Store: st, Node: func() string { return "ctl-1" }, Program: "cd-controller 1.2.3",
		Apps: apps{app: {ID: app, Version: version, Active: true},
			"org.sorglos.off": {ID: "org.sorglos.off", Version: "1.0.0"},
			"cd.users":        {ID: "cd.users", Version: "1.0.0", Active: true}},
		StateBackup: func(target string) error { return os.WriteFile(target, []byte("state"), 0o600) },
		IDs:         func(string) (IDs, error) { return IDs{1001, 1001, 524288, 524288}, nil },
		DataDir:     func(a string) string { return filepath.Join(s.data, a) },
		Stop:        func(_ context.Context, a string) error { s.stopped = append(s.stopped, a); return nil },
		Start:       func(_ context.Context, a dbapi.App) { s.started = append(s.started, a.ID) },
		Locks:       &Locks{}, Tmp: filepath.Join(base, "tmp"), DataRoot: base,
		Now: func() time.Time { clock = clock.Add(time.Second); return clock },
	}
	write(t, filepath.Join(s.data, app, "notes.txt"), "alt")
	write(t, filepath.Join(s.data, app, ".local", "share", "containers", "x"), "Lager")
	return s
}

// wait answers the job of the node once it has ended.
func wait(t *testing.T, n *Node) backup.Job {
	t.Helper()
	for range 2000 {
		l, err := n.List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if l.Job != nil && l.Job.State != core.JobRunning {
			return *l.Job
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the job did not end")
	return backup.Job{}
}

func TestBackupAndRestoreAnApp(t *testing.T) {
	s := newNode(t, "1.0.0")
	ctx := context.Background()
	run, err := s.n.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if j := wait(t, s.n); j.State != core.JobOK || j.Run != run {
		t.Fatalf("%+v", j)
	}
	l, _ := s.n.List(ctx)
	if len(l.Runs) != 1 || l.KeyID != s.n.Store.Keys().ID() {
		t.Fatalf("%+v", l)
	}
	var parts []string
	for _, p := range l.Runs[0].Parts {
		parts = append(parts, p.Part)
	}
	// The inactive app and the core app are not in it.
	if len(parts) != 2 || parts[0] != backup.PartState || parts[1] != backup.AppPart(app) {
		t.Fatalf("parts %v", parts)
	}
	if _, err := os.Stat(filepath.Join(s.n.Store.Dir(), run, backup.ReadmeFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.n.Tmp); !os.IsNotExist(err) {
		t.Fatalf("the temporary folder is left: %v", err)
	}

	write(t, filepath.Join(s.data, app, "notes.txt"), "kaputt")
	write(t, filepath.Join(s.data, app, "neu.txt"), "kaputt")
	if err := s.n.RestoreApp(ctx, run, app); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, s.n); j.State != core.JobOK || j.App != app {
		t.Fatalf("%+v", j)
	}
	got := content(t, filepath.Join(s.data, app))
	same(t, "restored", got, map[string]string{"notes.txt": "alt", ".local/share/containers/x": "Lager"})
	if len(s.stopped) != 1 || len(s.started) != 1 {
		t.Fatalf("stopped %v, started %v", s.stopped, s.started)
	}
	if release, ok := s.n.Locks.Try(app); !ok {
		t.Fatal("the app is still held")
	} else {
		release()
	}
}

func TestRestoreAppRefuses(t *testing.T) {
	s := newNode(t, "2.0.0")
	ctx := context.Background()
	run, err := s.n.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, s.n)
	// The same backup on a machine where the app is older than in it.
	older := newNode(t, "1.9.0")
	older.n.Store = s.n.Store
	if err := older.n.RestoreApp(ctx, run, app); !errors.Is(err, ErrNewer) {
		t.Errorf("a newer backup: %v", err)
	}
	if err := s.n.RestoreApp(ctx, run, "org.sorglos.gone"); !errors.Is(err, ErrNoApp) {
		t.Errorf("an app not installed: %v", err)
	}
	if err := s.n.RestoreApp(ctx, "2026-12-06T000000Z", app); !errors.Is(err, ErrNoRun) {
		t.Errorf("a run that is not there: %v", err)
	}
	release, _ := s.n.Locks.Try(app)
	if err := s.n.RestoreApp(ctx, run, app); !errors.Is(err, backup.ErrBusy) {
		t.Errorf("a held app: %v", err)
	}
	release()
	if len(s.stopped) != 0 {
		t.Errorf("a refused restore stopped %v", s.stopped)
	}
}

func TestAFailedBackupLeavesNoRun(t *testing.T) {
	s := newNode(t, "1.0.0")
	s.n.IDs = func(string) (IDs, error) { return IDs{}, errors.New("kein Benutzer") }
	if _, err := s.n.Backup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, s.n); j.State != core.JobError {
		t.Fatalf("%+v", j)
	}
	es, _ := os.ReadDir(s.n.Store.Dir())
	for _, e := range es {
		if e.IsDir() {
			t.Fatalf("left: %v", e.Name())
		}
	}
}
