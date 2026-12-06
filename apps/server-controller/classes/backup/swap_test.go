package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// dataDir makes the data directory of an app with old content, podman's store,
// and the new content unpacked into newDir.
func dataDir(t *testing.T) (string, *os.Root) {
	t.Helper()
	d := t.TempDir()
	write(t, filepath.Join(d, "notes.txt"), "alt")
	write(t, filepath.Join(d, "sub", "a"), "alt")
	write(t, filepath.Join(d, ".local", "share", "app.db"), "alt")
	write(t, filepath.Join(d, ".local", "share", "containers", "storage", "x"), "Lager")
	write(t, filepath.Join(d, ".config", "containers", "storage.conf"), "Lager")
	write(t, filepath.Join(d, newDir, "notes.txt"), "neu")
	write(t, filepath.Join(d, newDir, "neu", "b"), "neu")
	write(t, filepath.Join(d, newDir, ".local", "share", "app.db"), "neu")
	return d, openRoot(t, d)
}

func content(t *testing.T, d string) map[string]string {
	t.Helper()
	got := map[string]string{}
	filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(d, p)
		b, _ := os.ReadFile(p)
		got[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	return got
}

var (
	podman = map[string]string{
		".local/share/containers/storage/x": "Lager",
		".config/containers/storage.conf":   "Lager",
	}
	oldContent = with(podman, map[string]string{"notes.txt": "alt", "sub/a": "alt", ".local/share/app.db": "alt"})
	newContent = with(podman, map[string]string{"notes.txt": "neu", "neu/b": "neu", ".local/share/app.db": "neu"})
)

func with(a, b map[string]string) map[string]string {
	m := map[string]string{}
	for k, v := range a {
		m[k] = v
	}
	for k, v := range b {
		m[k] = v
	}
	return m
}

func same(t *testing.T, step string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %v, want %v", step, got, want)
		return
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s is %q, want %q (all: %v)", step, k, got[k], v, got)
		}
	}
}

func TestSwap(t *testing.T) {
	d, root := dataDir(t)
	if err := swap(root); err != nil {
		t.Fatal(err)
	}
	same(t, "swap", content(t, d), newContent)
	if err := Recover(root); err != nil {
		t.Fatal(err)
	}
	same(t, "recover after a swap", content(t, d), newContent)
}

// TestACrashedSwapComesBack stops the swap at every step - as a crash or a
// lost power would - and starts again: before the new content was complete,
// the old one is back; after, the new one stays. Podman's store is never
// touched.
func TestACrashedSwapComesBack(t *testing.T) {
	for _, c := range []struct {
		step string
		want map[string]string
	}{
		{phaseOld, oldContent},
		{"move .", oldContent},
		{phaseNew, oldContent},
		{"move " + newDir, oldContent},
		{phaseDone, newContent},
	} {
		d, root := dataDir(t)
		crash = func(step string) bool { return step == c.step }
		err := swap(root)
		crash = func(string) bool { return false }
		if !errors.Is(err, errCrash) {
			t.Fatalf("%s: the swap did not stop: %v", c.step, err)
		}
		if err := Recover(root); err != nil {
			t.Fatalf("%s: %v", c.step, err)
		}
		same(t, c.step, content(t, d), c.want)
		for _, n := range []string{newDir, oldDir, marker} {
			if _, err := os.Lstat(filepath.Join(d, n)); !os.IsNotExist(err) {
				t.Errorf("%s: %s is left: %v", c.step, n, err)
			}
		}
	}
}

// TestACrashInEveryMoveComesBack stops each move after its n-th rename, for
// every n: a file only the new content has (neu/b) must not stay beside the
// old content once that is back.
func TestACrashInEveryMoveComesBack(t *testing.T) {
	for _, step := range []string{"move .", "move " + newDir} {
		for n := 1; ; n++ {
			d, root := dataDir(t)
			seen := 0
			crash = func(s string) bool {
				if s == step {
					seen++
				}
				return s == step && seen == n
			}
			err := swap(root)
			crash = func(string) bool { return false }
			if err == nil {
				if n == 1 {
					t.Fatalf("%s: no rename to stop at", step)
				}
				break
			}
			if !errors.Is(err, errCrash) {
				t.Fatalf("%s #%d: %v", step, n, err)
			}
			if err := Recover(root); err != nil {
				t.Fatalf("%s #%d: %v", step, n, err)
			}
			same(t, fmt.Sprintf("%s #%d", step, n), content(t, d), oldContent)
		}
	}
}

func TestRecoverLeavesAForeignMarker(t *testing.T) {
	d, root := dataDir(t)
	os.WriteFile(filepath.Join(d, marker), []byte("rm -rf /"), 0o600)
	if err := Recover(root); !errors.Is(err, ErrMarker) {
		t.Fatalf("%v", err)
	}
	// A marker of a phase but no folder of the old content: nothing is dropped.
	os.WriteFile(filepath.Join(d, marker), []byte(phaseNew), 0o600)
	if err := Recover(root); !errors.Is(err, ErrMarker) {
		t.Fatalf("%v", err)
	}
	got := content(t, d)
	delete(got, marker)
	for k := range got {
		if filepath.Dir(k) == newDir || len(k) > len(newDir) && k[:len(newDir)] == newDir {
			delete(got, k)
		}
	}
	same(t, "foreign marker", got, oldContent)
}

func TestLocks(t *testing.T) {
	var l Locks
	release, ok := l.Try("org.sorglos.notes")
	if !ok {
		t.Fatal("not taken")
	}
	if _, ok := l.Try("org.sorglos.notes"); ok {
		t.Fatal("taken twice")
	}
	if _, ok := l.Try("org.sorglos.terminal"); !ok {
		t.Fatal("another app is held too")
	}
	release()
	if _, ok := l.Try("org.sorglos.notes"); !ok {
		t.Fatal("not released")
	}
}
