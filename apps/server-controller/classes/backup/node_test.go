package backup

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/wire"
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

// inactive is installed and not active: a boot leaves its data locked.
const inactive = "org.sorglos.off"

type stand struct {
	n        *Node
	data     string
	stopped  []string
	started  []string
	unlocked []string
	locked   error // what Unlock answers; nil unlocks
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
			inactive:   {ID: inactive, Version: "1.0.0"},
			"cd.users": {ID: "cd.users", Version: "1.0.0", Active: true}},
		StateBackup: func(target string) error { return os.WriteFile(target, []byte("state"), 0o600) },
		IDs:         func(string) (IDs, error) { return IDs{1001, 1001, 524288, 524288}, nil },
		DataDir:     func(a string) string { return filepath.Join(s.data, a) },
		Stop:        func(_ context.Context, a string) error { s.stopped = append(s.stopped, a); return nil },
		Start:       func(_ context.Context, a dbapi.App) { s.started = append(s.started, a.ID) },
		// Locked, the data of an app shows nothing (fscrypt): here its folder
		// is there only once it was unlocked, so a pack before the unlock
		// finds no data.
		Unlock: func(_ context.Context, a string) error {
			s.unlocked = append(s.unlocked, a)
			if s.locked != nil {
				return s.locked
			}
			dir := filepath.Join(s.data, a)
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				return err
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "off.txt"), []byte("aus"), 0o600)
		},
		Locks: &Locks{}, Tmp: filepath.Join(base, "tmp"), DataRoot: base,
		Now: func() time.Time { clock = clock.Add(time.Second); return clock },
	}
	write(t, filepath.Join(s.data, app, "notes.txt"), "alt")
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
	// The inactive app is in it, unlocked first; the core app is not.
	slices.Sort(parts)
	want := []string{backup.PartState, backup.AppPart(app), backup.AppPart(inactive)}
	slices.Sort(want)
	if !slices.Equal(parts, want) {
		t.Fatalf("parts %v, want %v", parts, want)
	}
	if !slices.Equal(s.unlocked, []string{inactive}) {
		t.Fatalf("unlocked %v, want only %s", s.unlocked, inactive)
	}
	if _, err := os.Stat(filepath.Join(s.n.Store.Dir(), run, backup.ReadmeFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.n.Tmp); !os.IsNotExist(err) {
		t.Fatalf("the temporary folder is left: %v", err)
	}

	write(t, filepath.Join(s.data, app, "notes.txt"), "kaputt")
	write(t, filepath.Join(s.data, app, "neu.txt"), "kaputt")
	// The data folder is what the container gets as /data, checked before it
	// starts (runtime.checkDataSub): its content is swapped, never the folder.
	if err := os.Chmod(filepath.Join(s.data, app), 0o700); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(filepath.Join(s.data, app))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.n.RestoreApp(ctx, run, app); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, s.n); j.State != core.JobOK || j.App != app {
		t.Fatalf("%+v", j)
	}
	after, err := os.Stat(filepath.Join(s.data, app))
	if err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() {
		t.Fatalf("the data folder itself changed: %v, %v -> %v", err, before.Mode(), after.Mode())
	}
	got := content(t, filepath.Join(s.data, app))
	same(t, "restored", got, map[string]string{"notes.txt": "alt"})
	if len(s.stopped) != 1 || len(s.started) != 1 || len(s.unlocked) != 1 {
		t.Fatalf("stopped %v, started %v, unlocked %v", s.stopped, s.started, s.unlocked)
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

// changing is the row store of an activation or an update that lands after
// the first read of RestoreApp and before its locks.
type changing struct {
	apps
	reads int
	then  dbapi.App
}

func (c *changing) App(ctx context.Context, id string) (dbapi.App, error) {
	a, err := c.apps.App(ctx, id)
	if c.reads++; c.reads == 1 {
		c.apps[id] = c.then
	}
	return a, err
}

func TestRestoreAppDecidesByTheRowUnderItsLocks(t *testing.T) {
	ctx := context.Background()
	s := newNode(t, "1.0.0")
	run, err := s.n.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, s.n)
	rows := s.n.Apps.(apps)

	// Taken back to an older version than the backup's while it waited.
	s.n.Apps = &changing{apps: rows, then: dbapi.App{ID: app, Version: "0.9.0", Active: true}}
	if err := s.n.RestoreApp(ctx, run, app); !errors.Is(err, ErrNewer) {
		t.Fatalf("an older version by now: %v", err)
	}
	if len(s.stopped) != 0 {
		t.Fatalf("stopped %v", s.stopped)
	}

	// Deactivated while it waited: refused by the row under the locks,
	// nothing stopped, nothing started.
	rows[app] = dbapi.App{ID: app, Version: "1.0.0", Active: true}
	s.n.Apps = &changing{apps: rows, then: dbapi.App{ID: app, Version: "1.0.0"}}
	if err := s.n.RestoreApp(ctx, run, app); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, s.n); j.State != core.JobError || j.Message != ErrInactive.Error() {
		t.Fatalf("%+v", j)
	}
	if len(s.stopped) != 0 || len(s.started) != 0 {
		t.Fatalf("a deactivated app was stopped %v or started %v", s.stopped, s.started)
	}

	// Started while the app is still held: an update cannot come between.
	rows[app] = dbapi.App{ID: app, Version: "1.0.0", Active: true}
	s.n.Apps = rows
	held := false
	s.n.Start = func(_ context.Context, a dbapi.App) {
		if release, ok := s.n.Locks.Try(a.ID); ok {
			release()
		} else {
			held = true
		}
	}
	if err := s.n.RestoreApp(ctx, run, app); err != nil {
		t.Fatal(err)
	}
	wait(t, s.n)
	if !held {
		t.Fatal("the app was let go before it was started")
	}
}

// A run's message counts the aborted runs it removed and, where the folder is
// open to its group or others, ends with the warning (backup.OpenText).
func TestARunSaysWhatItRemovedAndWarns(t *testing.T) {
	s := newNode(t, "1.0.0")
	ctx := context.Background()
	dir := s.n.Store.Dir()
	cut := filepath.Join(dir, "2026-12-01T030000Z")
	old := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // the clock of newNode is days later
	if err := os.Mkdir(cut, 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(cut, old, old)
	_, msg, err := s.n.Run(ctx)
	if err != nil || !strings.Contains(msg, ", 1 abgebrochene Sicherungen entfernt") {
		t.Fatalf("%q, %v", msg, err)
	}
	if runtime.GOOS == "windows" {
		t.Log("Windows has no modes for group and others: every folder is 0777 there, the warning is not tried")
		return
	}
	if strings.Contains(msg, "Achtung") {
		t.Fatalf("a folder of 0700: %q", msg)
	}
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	if _, msg, err = s.n.Run(ctx); err != nil || !strings.HasSuffix(msg, ". "+backup.OpenText) {
		t.Fatalf("an open folder: %q, %v", msg, err)
	}
}

// An older run that cannot be removed fails no run (K1): the run is complete,
// its message counts what stayed, the log says why.
func TestARunThatCannotTidyIsOK(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs modes that keep the owner out: not on Windows, not as root")
	}
	s := newNode(t, "1.0.0")
	stuck := filepath.Join(s.n.Store.Dir(), "2026-12-01T030000Z")
	old := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // the clock of newNode is days later
	write(t, filepath.Join(stuck, "part"), "x")
	os.Chtimes(filepath.Join(stuck, "part"), old, old)
	os.Chtimes(stuck, old, old)
	t.Cleanup(func() { os.Chmod(stuck, 0o700) })
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	if _, err := s.n.Backup(context.Background()); err != nil {
		t.Fatal(err)
	}
	j := wait(t, s.n)
	if j.State != core.JobOK || !strings.Contains(j.Message, ", 1 ältere ließen sich nicht aufräumen") {
		t.Fatalf("%+v", j)
	}
	if w := log.String(); !strings.Contains(w, "level=WARN") || !strings.Contains(w, "2026-12-01T030000Z") {
		t.Fatalf("no warning with the run: %q", w)
	}
}

// An inactive app is in a run, but restore-app refuses it until it is
// active again (ErrInactive): nothing is unlocked, stopped, written or
// started, so its folder never holds a swap that activating would not
// finish. The whole machine brings its data back (TestRestoreAMachine).
func TestAnInactiveAppIsBackedUpButNotRestored(t *testing.T) {
	s := newNode(t, "1.0.0")
	ctx := context.Background()
	run, err := s.n.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if j := wait(t, s.n); j.State != core.JobOK || strings.Contains(j.Message, "nicht gesichert") {
		t.Fatalf("%+v", j)
	}
	write(t, filepath.Join(s.data, inactive, "off.txt"), "kaputt")
	if err := s.n.RestoreApp(ctx, run, inactive); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, s.n); j.State != core.JobError || j.Message != ErrInactive.Error() {
		t.Fatalf("restore-app of an inactive app: %+v", j)
	}
	same(t, "left", content(t, filepath.Join(s.data, inactive)), map[string]string{"off.txt": "kaputt"})
	if !slices.Equal(s.unlocked, []string{inactive}) || len(s.stopped) != 0 || len(s.started) != 0 {
		t.Fatalf("unlocked %v (only by the run), stopped %v, started %v", s.unlocked, s.stopped, s.started)
	}
}

// An inactive app whose data stays locked: the run goes on without it, names
// it and warns; restore-app refuses it before anything is stopped or written.
func TestALockedInactiveApp(t *testing.T) {
	s := newNode(t, "1.0.0")
	ctx := context.Background()
	run, err := s.n.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, s.n)
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	s.locked = errors.New("kein Schlüssel")
	second, err := s.n.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	j := wait(t, s.n)
	// The message names the app, the log says why.
	if j.State != core.JobOK || !strings.Contains(j.Message, ", inaktive App nicht gesichert: "+inactive) ||
		strings.Contains(j.Message, "kein Schlüssel") {
		t.Fatalf("a run with a locked inactive app: %+v", j)
	}
	if w := log.String(); !strings.Contains(w, "level=WARN") || !strings.Contains(w, "app="+inactive) ||
		!strings.Contains(w, "kein Schlüssel") {
		t.Fatalf("no warning with the reason: %q", w)
	}
	l, _ := s.n.List(ctx)
	i := slices.IndexFunc(l.Runs, func(r core.BackupRun) bool { return r.Run == second })
	if i < 0 || len(l.Runs[i].Parts) != 2 {
		t.Fatalf("runs %+v: want %s with state.db and %s only", l.Runs, second, app)
	}

	write(t, filepath.Join(s.data, inactive, "off.txt"), "kaputt")
	if err := s.n.RestoreApp(ctx, run, inactive); err != nil {
		t.Fatal(err)
	}
	unlocks := len(s.unlocked)
	if j := wait(t, s.n); j.State != core.JobError || j.Message != ErrInactive.Error() || len(s.unlocked) != unlocks {
		t.Fatalf("restore-app of an inactive app: %+v, unlocked %v", j, s.unlocked)
	}
	same(t, "left", content(t, filepath.Join(s.data, inactive)), map[string]string{"off.txt": "kaputt"})
	if len(s.stopped) != 0 || len(s.started) != 0 {
		t.Fatalf("stopped %v, started %v", s.stopped, s.started)
	}
}

// The shell shows no message that is not wire.ValidText of at most
// wire.MaxMessageText: no line break, no more bytes. Reasons of errors.Join
// span lines, and many long app ids are more than fit. The message stays
// valid and still names the first of them.
func TestSkippedAppsKeepTheMessageValid(t *testing.T) {
	// skip makes ids inactive apps of the stand whose data stays locked
	// with a reason that spans lines, and answers the message of a run.
	skip := func(t *testing.T, open bool, ids ...string) string {
		s := newNode(t, "1.0.0")
		if open && runtime.GOOS != "windows" { // there every folder reads as open
			if err := os.Chmod(s.n.Store.Dir(), 0o770); err != nil {
				t.Fatal(err)
			}
		}
		rows := s.n.Apps.(apps)
		for _, id := range ids {
			if !wire.ValidAppID(id) {
				t.Fatalf("%s is no app id", id)
			}
			rows[id] = dbapi.App{ID: id, Version: "1.0.0"}
		}
		s.locked = errors.Join(errors.New("fscrypt: kein Schlüssel"), errors.New("errno 126"))
		if _, err := s.n.Backup(context.Background()); err != nil {
			t.Fatal(err)
		}
		j := wait(t, s.n)
		if j.State != core.JobOK || !wire.ValidText(j.Message, wire.MaxMessageText) {
			t.Fatalf("the message of a run is not shown: %q (%d bytes)", j.Message, len(j.Message))
		}
		return j.Message
	}
	t.Run("three with a reason of errors.Join", func(t *testing.T) {
		// inactive is the third, already in the stand.
		msg := skip(t, false, "org.sorglos.b", "org.sorglos.c")
		if !strings.Contains(msg, ": org.sorglos.b, org.sorglos.c, "+inactive) {
			t.Fatalf("the first app is not named: %q", msg)
		}
	})
	t.Run("many with ids of 100 bytes", func(t *testing.T) {
		var ids []string
		for c := range "bcdefg" {
			ids = append(ids, "org.sorglos."+strings.Repeat("a", 86)+"."+string(rune('b'+c)))
		}
		msg := skip(t, false, ids...)
		want := `: org\.sorglos\.a+\.b(, org\.sorglos\.a+\.[a-z])* und \d+ weitere$`
		if runtime.GOOS == "windows" {
			// Every folder reads as open there: the warning comes last and
			// leaves no room for an id of 100 bytes, only for their count.
			want = `, 7 inaktive Apps nicht gesichert\. ` + regexp.QuoteMeta(backup.OpenText) + `$`
		}
		if !regexp.MustCompile(want).MatchString(msg) {
			t.Fatalf("the message does not end with the rest counted: %q", msg)
		}
	})
	// The list gets the room the rest of the message and the warning leave
	// it, no more: the warning stays whole, and the last net (backup.Slot)
	// cuts nothing, the list counts the rest.
	t.Run("many long ids and an open folder", func(t *testing.T) {
		open := ". " + backup.OpenText
		head, rest := ", inaktive Apps nicht gesichert: ", " und 6 weitere"
		room := wire.MaxMessageText - len("2 Teile gesichert") - len(open)
		// The first id, the smallest, fills the room to the byte; then five
		// of 100 bytes and the inactive app of the stand.
		first := "org.sorglos." + strings.Repeat("a", room-len(head)-len(rest)-len("org.sorglos..b")) + ".b"
		ids := []string{first}
		for c := range "cdefg" {
			ids = append(ids, "org.sorglos."+strings.Repeat("a", 86)+"."+string(rune('c'+c)))
		}
		msg := skip(t, true, ids...)
		if len(msg) != wire.MaxMessageText || !strings.HasSuffix(msg, head+first+rest+open) {
			t.Fatalf("%q (%d bytes)", msg, len(msg))
		}
	})
}

func TestSkippedText(t *testing.T) {
	a, z := "a.b."+strings.Repeat("c", 30), "z.b."+strings.Repeat("c", 30)
	both := ", inaktive Apps nicht gesichert: " + a + ", " + z
	for _, c := range []struct {
		ids  []string
		room int
		want string
	}{
		{nil, 100, ""},
		{[]string{"a.b.c"}, 100, ", inaktive App nicht gesichert: a.b.c"},
		{[]string{"z.b.c", "a.b.c"}, 100, ", inaktive Apps nicht gesichert: a.b.c, z.b.c"},
		{[]string{z, a}, len(both), both},
		{[]string{z, a}, len(both) - 1, ", inaktive Apps nicht gesichert: " + a + " und 1 weitere"},
		{[]string{"z.b.c", "a.b.c"}, 10, ", 2 inaktive Apps nicht gesichert"},
		{[]string{"a.b.c"}, 10, ", 1 inaktive App nicht gesichert"},
	} {
		if got := skippedText(c.ids, c.room); got != c.want {
			t.Errorf("%v in %d: %q, want %q", c.ids, c.room, got, c.want)
		}
	}
}
