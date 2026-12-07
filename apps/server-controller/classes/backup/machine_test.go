package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/backup"
)

// newMachine is the new machine a run goes back to: the same keys and the
// folder of the runs copied over, no state.db and no app data yet.
func newMachine(t *testing.T, s *stand) (Machine, string, *strings.Builder) {
	t.Helper()
	s.data = filepath.Join(t.TempDir(), "apps")
	file := filepath.Join(t.TempDir(), "state.db")
	m := Machine{
		StateFile: file,
		OpenApps:  func() (Apps, func(), error) { return s.n.Apps, func() {}, nil },
		Ensure: func(_ context.Context, app string) error {
			return os.MkdirAll(s.n.DataDir(app), 0o700)
		},
	}
	return m, file, &strings.Builder{}
}

func TestRestoreAMachine(t *testing.T) {
	s := newNode(t, "1.0.0")
	ctx := context.Background()
	run, _, err := s.n.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m, file, out := newMachine(t, s)
	if err := s.n.RestoreMachine(ctx, run, m, out); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := os.ReadFile(file); string(b) != "state" {
		t.Fatalf("state.db is %q", b)
	}
	same(t, "restored", content(t, filepath.Join(s.data, app)), map[string]string{"notes.txt": "alt"})
	// An inactive app comes back too: Ensure unlocks its data.
	same(t, "restored", content(t, filepath.Join(s.data, inactive)), map[string]string{"off.txt": "aus"})
	// Again, as after a failure: nothing changes, nothing fails.
	write(t, filepath.Join(s.data, app, "notes.txt"), "seither")
	if err := s.n.RestoreMachine(ctx, run, m, out); err != nil {
		t.Fatalf("again: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(s.data, app, "notes.txt")); string(b) != "seither" {
		t.Fatalf("data in place was overwritten: %q", b)
	}
	// A state.db of another content is never overwritten.
	os.WriteFile(file, []byte("lebt"), 0o600)
	if err := s.n.RestoreMachine(ctx, run, m, io.Discard); !errors.Is(err, ErrStateThere) {
		t.Fatalf("a living state.db: %v", err)
	}
}

func TestRestoreAMachineChecksEveryPartFirst(t *testing.T) {
	s := newNode(t, "1.0.0")
	ctx := context.Background()
	run, _, err := s.n.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The last part is broken: not even state.db may be written.
	part := filepath.Join(s.n.Store.Dir(), run, "app-"+app+".cdb")
	b, _ := os.ReadFile(part)
	b[len(b)-40] ^= 1
	os.WriteFile(part, b, 0o600)
	m, file, out := newMachine(t, s)
	if err := s.n.RestoreMachine(ctx, run, m, out); err == nil {
		t.Fatal("a broken part was restored")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("state.db was written: %v", err)
	}
	if _, err := os.Stat(s.data); !os.IsNotExist(err) {
		t.Fatalf("app data was written: %v", err)
	}
}

// A journal of SQLite beside the missing state.db would be applied to the one
// put back: refused before anything is written, and left where it is.
func TestRestoreAMachineRefusesAJournalBesideStateDB(t *testing.T) {
	for _, j := range []string{"-wal", "-shm"} {
		s := newNode(t, "1.0.0")
		ctx := context.Background()
		run, _, err := s.n.Run(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m, file, out := newMachine(t, s)
		os.WriteFile(file+j, []byte("fremd"), 0o600)
		if err := s.n.RestoreMachine(ctx, run, m, out); !errors.Is(err, backup.ErrJournal) {
			t.Fatalf("%s: %v\n%s", j, err, out)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("%s: state.db was written: %v", j, err)
		}
		if b, _ := os.ReadFile(file + j); string(b) != "fremd" {
			t.Fatalf("%s: the journal was touched: %q", j, b)
		}
	}
}
