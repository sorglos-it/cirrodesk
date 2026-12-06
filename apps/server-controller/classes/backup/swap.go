package backup

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync"
)

// The swap of restore-app: the content of a backup goes into a folder inside
// the data directory of the app (the same fscrypt policy, so a rename and not
// a copy), the old content is put aside, the new one takes its place, and only
// then is the old one removed. A marker in the data directory says how far it
// got, and Recover - at the next start of the controller, before the app runs -
// puts the old content back unless the new one was complete. Podman's store is
// never moved: it is not the app's data (PodmanStore).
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

// storeAncestor reports whether rel is a folder above podman's store: it is
// descended into and never moved as a whole.
func storeAncestor(rel string) bool {
	for _, p := range PodmanStore {
		if strings.HasPrefix(p, rel+"/") {
			return true
		}
	}
	return false
}

// walkData calls fn for the paths below dir (a folder in root, "." for the
// data directory) that are the app's data: never podman's store or the names
// of the swap. fn says whether a folder is entered.
func walkData(root *os.Root, dir, rel string, fn func(rel string, isDir bool) (descend bool, err error)) error {
	es, err := fs.ReadDir(root.FS(), path.Join(dir, rel))
	if err != nil {
		return err
	}
	for _, e := range es {
		r := path.Join(rel, e.Name())
		if rel == "." && reserved(e.Name()) || inStore(r) {
			continue
		}
		down, err := fn(r, e.IsDir())
		if err != nil {
			return err
		}
		if down {
			if err := walkData(root, dir, r, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// move moves the app's data from the folder from into the folder to. A folder
// above podman's store is entered where it is in to already or where keep is
// set (the old content: the store stays in the data directory); otherwise it
// is moved as a whole.
func move(root *os.Root, from, to string, keep bool) error {
	return walkData(root, from, ".", func(rel string, isDir bool) (bool, error) {
		dst := path.Join(to, rel)
		if storeAncestor(rel) && isDir {
			if st, err := root.Lstat(dst); err == nil && st.IsDir() {
				return true, nil
			}
			if keep {
				return true, root.MkdirAll(dst, 0o700)
			}
		}
		if err := root.Rename(path.Join(from, rel), dst); err != nil {
			return false, err
		}
		if crash("move " + from) {
			return false, errCrash
		}
		return false, nil
	})
}

// drop removes the app's data from the data directory, podman's store and the
// folders above it left in place.
func drop(root *os.Root) error {
	return walkData(root, ".", ".", func(rel string, isDir bool) (bool, error) {
		if storeAncestor(rel) && isDir {
			return true, nil
		}
		return false, root.RemoveAll(rel)
	})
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
			return move(root, ".", oldDir, true)
		}},
		{phaseNew, func() error {
			if err := move(root, newDir, ".", false); err != nil {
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
	if err := move(root, oldDir, ".", false); err != nil {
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
