package backup

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"sync"
)

// The swap of restore-app: the content of a backup goes into a folder inside
// the data directory of the app (the same fscrypt policy, so a rename and not
// a copy), the old content is put aside, the new one takes its place, and only
// then is the old one removed. A marker in the data directory says how far it
// got, and Recover - at the next start of the controller, before the app runs -
// puts the old content back unless the new one was complete. The data
// directory here is the folder the container gets as /data (runtime.DataSub):
// only its content is swapped, never the folder.
const (
	newDir = ".cd-restore-new"
	oldDir = ".cd-restore-old"
	marker = ".cd-restore"
	// Phases written into the marker.
	phaseOld  = "old"  // the old content is being moved aside
	phaseNew  = "new"  // the new content is being moved in
	phaseDone = "done" // the new content is in; the old one may go
)

// ErrMarker reports a marker this package did not write. The app owns its data
// directory and could put one there; it is then left as it is, and so is the
// app's data.
var ErrMarker = errors.New("backup: the data directory holds a restore marker of unknown content")

// crash stops a swap at a step, to test what Recover makes of it.
var crash = func(step string) bool { return false }

var errCrash = errors.New("backup: stopped for a test")

func reserved(name string) bool { return name == newDir || name == oldDir || name == marker }

// entries are the app's data in dir, a folder in root ("." for the data
// folder): every name in it but, at the top, the swap's own.
func entries(root *os.Root, dir string) ([]string, error) {
	es, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range es {
		if dir == "." && reserved(e.Name()) {
			continue
		}
		out = append(out, e.Name())
	}
	return out, nil
}

// move moves the app's data from the folder from into the folder to, one
// name of the top at a time. The data folder itself stays: its owner and mode
// are what the container is started with (runtime.checkDataSub).
func move(root *os.Root, from, to string) error {
	names, err := entries(root, from)
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := root.Rename(path.Join(from, n), path.Join(to, n)); err != nil {
			return err
		}
		if crash("move " + from) {
			return errCrash
		}
	}
	return nil
}

// drop removes the app's data from the data folder, the swap's names left.
func drop(root *os.Root) error {
	names, err := entries(root, ".")
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := root.RemoveAll(n); err != nil {
			return err
		}
	}
	return nil
}

func setPhase(root *os.Root, phase string) error {
	if err := root.WriteFile(marker+".tmp", []byte(phase), 0o600); err != nil {
		return err
	}
	if err := root.Rename(marker+".tmp", marker); err != nil {
		return err
	}
	return syncRoot(root)
}

func syncRoot(root *os.Root) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, os.ErrInvalid) && !errors.Is(err, fs.ErrPermission) {
		return err // Windows cannot sync a folder; it is no target (store.go, syncDir)
	}
	return nil
}

// swap puts the content of newDir in place of the app's data.
func swap(root *os.Root) error {
	steps := []struct {
		phase string
		do    func() error
	}{
		{phaseOld, func() error {
			if err := root.Mkdir(oldDir, 0o700); err != nil {
				return err
			}
			return move(root, ".", oldDir)
		}},
		{phaseNew, func() error {
			if err := move(root, newDir, "."); err != nil {
				return err
			}
			return root.RemoveAll(newDir)
		}},
		{phaseDone, func() error { return finish(root) }},
	}
	for _, s := range steps {
		if err := setPhase(root, s.phase); err != nil {
			return err
		}
		if crash(s.phase) {
			return errCrash
		}
		if err := s.do(); err != nil {
			return err
		}
	}
	return nil
}

func finish(root *os.Root) error {
	for _, n := range []string{oldDir, newDir, marker + ".tmp", marker} {
		if err := root.RemoveAll(n); err != nil {
			return err
		}
	}
	return syncRoot(root)
}

// Recover finishes or takes back a restore that stopped, in the data directory
// root: before phaseDone the old content comes back, at phaseDone the new one
// stays. Without a marker only a half unpacked newDir is removed. A restore
// that failed while it ran calls this too.
func Recover(root *os.Root) error {
	b, err := root.ReadFile(marker)
	if errors.Is(err, fs.ErrNotExist) {
		return root.RemoveAll(newDir)
	}
	if err != nil {
		return err
	}
	switch string(b) {
	case phaseOld:
		if _, err := root.Lstat(oldDir); errors.Is(err, fs.ErrNotExist) {
			return finish(root) // stopped before anything was moved
		}
	case phaseNew:
	case phaseDone:
		return finish(root)
	default:
		return ErrMarker
	}
	// Asked before anything goes: without the folder of the old content the
	// marker is none of this package's, and the app's data stays.
	if st, err := root.Lstat(oldDir); err != nil || !st.IsDir() {
		return ErrMarker
	}
	if string(b) == phaseNew {
		if err := drop(root); err != nil {
			return err
		}
	}
	if err := move(root, oldDir, "."); err != nil {
		return err
	}
	return finish(root)
}

// Locks are the apps whose data a restore holds. While one is held, nothing
// starts the app's container: no activation, no update, no channel to it.
type Locks struct {
	mu   sync.Mutex
	held map[string]bool
}

// Try takes app. ok is false while somebody else holds it; release gives it
// back.
func (l *Locks) Try(app string) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[app] {
		return nil, false
	}
	if l.held == nil {
		l.held = map[string]bool{}
	}
	l.held[app] = true
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.held, app)
	}, true
}
