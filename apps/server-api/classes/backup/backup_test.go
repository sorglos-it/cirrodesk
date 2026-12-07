package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	sbackup "github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
)

func newNode(t *testing.T) *Node {
	t.Helper()
	base := t.TempDir()
	k, err := sbackup.Derive(bytes.Repeat([]byte{9}, 64))
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(base, "runs"), 0o700)
	s, err := sbackup.OpenStore(filepath.Join(base, "runs"), k)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.Free = func(string) (int64, error) { return 1 << 40, nil }
	db := filepath.Join(base, "api.db")
	os.WriteFile(db, []byte("sqlite"), 0o600)
	clock := time.Date(2026, 12, 6, 12, 10, 0, 0, time.UTC)
	return &Node{Store: s, Node: "api-1", Program: "cd-api 1.2.3", DBFile: db,
		Copy: func(_ context.Context, target string) error {
			b, err := os.ReadFile(db)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, 0o600)
		},
		Tmp: filepath.Join(base, "tmp"), DataRoot: base,
		Now: func() time.Time { clock = clock.Add(time.Second); return clock }}
}

func TestBackupAndRestoreTheDatabase(t *testing.T) {
	n := newNode(t)
	ctx := context.Background()
	run, err := n.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var l core.BackupList
	for range 2000 {
		if l, _ = n.List(ctx); l.Job != nil && l.Job.State != core.JobRunning {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if l.Job == nil || l.Job.State != core.JobOK || len(l.Runs) != 1 || l.Runs[0].Run != run ||
		len(l.Runs[0].Parts) != 1 || l.Runs[0].Parts[0].Part != sbackup.PartAPI {
		t.Fatalf("%+v %+v", l, l.Job)
	}
	if _, err := os.Stat(n.Tmp); !os.IsNotExist(err) {
		t.Fatalf("the copy is left: %v", err)
	}
	// The way back: no database in place, then the same one, then another.
	os.Remove(n.DBFile)
	if err := n.Restore(run, io.Discard); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(n.DBFile); string(b) != "sqlite" {
		t.Fatalf("restored %q", b)
	}
	if err := n.Restore(run, io.Discard); err != nil {
		t.Fatalf("again: %v", err)
	}
	os.WriteFile(n.DBFile, []byte("lebt"), 0o600)
	if err := n.Restore(run, io.Discard); !errors.Is(err, ErrDBThere) {
		t.Fatalf("a living database: %v", err)
	}
	if b, _ := os.ReadFile(n.DBFile); string(b) != "lebt" {
		t.Fatalf("overwritten: %q", b)
	}
	if err := n.Restore("2026-12-06T000000Z", io.Discard); !errors.Is(err, ErrNoRun) {
		t.Fatalf("a run that is not there: %v", err)
	}
}

func TestATamperedBackupIsNotRestored(t *testing.T) {
	n := newNode(t)
	run, _, err := n.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(n.Store.Dir(), run, sbackup.FileOf(sbackup.PartAPI))
	b, _ := os.ReadFile(part)
	b[len(b)-40] ^= 1
	os.WriteFile(part, b, 0o600)
	os.Remove(n.DBFile)
	if err := n.Restore(run, io.Discard); err == nil {
		t.Fatal("restored")
	}
	if _, err := os.Stat(n.DBFile); !os.IsNotExist(err) {
		t.Fatalf("a database was written: %v", err)
	}
}

// A journal of SQLite left beside the missing database would be applied to
// the one put back: it is refused and left where it is.
func TestAJournalBesideIsRefused(t *testing.T) {
	for _, j := range []string{"-wal", "-shm"} {
		n := newNode(t)
		run, _, err := n.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		os.Remove(n.DBFile)
		os.WriteFile(n.DBFile+j, []byte("fremd"), 0o600)
		if err := n.Restore(run, io.Discard); !errors.Is(err, sbackup.ErrJournal) {
			t.Fatalf("%s: %v", j, err)
		}
		if _, err := os.Stat(n.DBFile); !os.IsNotExist(err) {
			t.Fatalf("%s: a database was written: %v", j, err)
		}
		if b, _ := os.ReadFile(n.DBFile + j); string(b) != "fremd" {
			t.Fatalf("%s: the journal was touched: %q", j, b)
		}
		os.Remove(n.DBFile + j)
		if err := n.Restore(run, io.Discard); err != nil {
			t.Fatalf("%s: without it: %v", j, err)
		}
	}
}

// An older run that cannot be removed fails no run (K1): the run is complete,
// its message counts what stayed, the log says why.
func TestARunThatCannotTidyIsOK(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs modes that keep the owner out: not on Windows, not as root")
	}
	n := newNode(t)
	stuck := filepath.Join(n.Store.Dir(), "2026-12-01T030000Z")
	old := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // the clock of newNode is days later
	if err := os.Mkdir(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stuck, "part"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(stuck, "part"), stuck} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Chmod(stuck, 0o700) })
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	_, msg, err := n.Run(context.Background())
	if err != nil || !strings.Contains(msg, ", 1 ältere ließen sich nicht aufräumen") {
		t.Fatalf("%q, %v", msg, err)
	}
	if w := log.String(); !strings.Contains(w, "level=WARN") || !strings.Contains(w, "2026-12-01T030000Z") {
		t.Fatalf("no warning with the run: %q", w)
	}
}

// A run's message counts the aborted runs it removed and, where the folder is
// open to its group or others, ends with the warning (sbackup.OpenText).
func TestARunSaysWhatItRemovedAndWarns(t *testing.T) {
	n := newNode(t)
	ctx := context.Background()
	dir := n.Store.Dir()
	cut := filepath.Join(dir, "2026-12-01T030000Z")
	old := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // the clock of newNode is days later
	if err := os.Mkdir(cut, 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(cut, old, old)
	_, msg, err := n.Run(ctx)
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
	if _, msg, err = n.Run(ctx); err != nil || !strings.HasSuffix(msg, ". "+sbackup.OpenText) {
		t.Fatalf("an open folder: %q, %v", msg, err)
	}
}
