package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/sorglos-it/cirrodesk/shared/backup"
)

// Machine is what the way back of a whole machine needs besides Node: it runs
// on the command line of a new machine, with the controller stopped (design
// A22, section 5), because then there is no API to ask.
type Machine struct {
	// StateFile is where state.db belongs (config.Controller.DB).
	StateFile string
	// OpenApps opens the state.db that was put back, for the apps it names.
	OpenApps func() (Apps, func(), error)
	// Ensure makes the user and the empty data directory of an app
	// (runtime.EnsureUser and EnsureData, as tools/sicherung-zurueck did).
	Ensure func(ctx context.Context, app string) error
	// MariaDB copies a prepared MariaDB backup in dir back (dbcli.Restore).
	// nil: this machine has no role db.
	MariaDB func(ctx context.Context, dir string) error
}

// ErrStateThere: a state.db is in place and is not the one of the backup. It
// is never overwritten: it may be a living controller's.
var ErrStateThere = errors.New("backup: a state.db of another content is already in place")

// RestoreMachine puts run back on this machine: every part checked first, then
// state.db, then the data of every app whose data directory is still empty,
// then MariaDB. Run again after a failure, it goes on where it stopped: a
// state.db of the same content and data already in place are left as they
// are. out gets one line per step, in German.
func (n *Node) RestoreMachine(ctx context.Context, run string, m Machine, out io.Writer) error {
	f, idx, _, err := n.Store.OpenPart(run, backup.PartState)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoRun, err)
	}
	f.Close()
	// Every tag before the first byte goes anywhere: a backup that is broken
	// in its last part must not leave a machine half restored.
	for _, p := range idx.Parts {
		if err := n.decrypt(run, idx.Node, p, io.Discard); err != nil {
			return fmt.Errorf("%s: %w", p.File, err)
		}
	}
	fmt.Fprintf(out, "Alle %d Teile von %s geprüft.\n", len(idx.Parts), run)

	if err := n.putState(run, idx, m.StateFile, out); err != nil {
		return err
	}
	apps, closeApps, err := m.OpenApps()
	if err != nil {
		return err
	}
	defer closeApps()
	for _, p := range idx.Parts {
		app, ok := backup.AppOf(p.Part)
		if !ok {
			continue
		}
		if _, err := apps.App(ctx, app); err != nil {
			return fmt.Errorf("%s steht nicht in der zurückgelegten state.db: %w", app, err)
		}
		if err := m.Ensure(ctx, app); err != nil {
			return fmt.Errorf("%s: %w", app, err)
		}
		full, err := hasData(n.DataDir(app))
		if err != nil {
			return fmt.Errorf("%s: %w", app, err)
		}
		if full {
			fmt.Fprintf(out, "%s: im Datenordner liegen schon Daten, ausgelassen.\n", app)
			continue
		}
		if err := n.into(app, run, idx.Node, p); err != nil {
			return fmt.Errorf("%s: %w", app, err)
		}
		fmt.Fprintf(out, "%s: Daten zurückgelegt.\n", app)
	}
	if p, ok := idx.Find(backup.PartMariaDB); ok {
		if err := n.putMariaDB(ctx, run, idx.Node, p, m, out); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "Fertig. Die Container der Apps entstehen nicht aus der Sicherung: "+
		"jede App nach dem Start des Controllers in der Oberfläche erneut aktivieren.")
	return nil
}

func (n *Node) putState(run string, idx backup.Index, file string, out io.Writer) error {
	p, _ := idx.Find(backup.PartState)
	// shortcut: in memory; a controller's state.db is small (apps, trust list,
	// tasks). Stream through a file if that ever changes.
	var b bytes.Buffer
	if err := n.decrypt(run, idx.Node, p, &b); err != nil {
		return err
	}
	old, err := os.ReadFile(file)
	switch {
	case err == nil && bytes.Equal(old, b.Bytes()):
		fmt.Fprintln(out, "state.db ist schon die der Sicherung.")
		return nil
	case err == nil:
		return fmt.Errorf("%w: %s", ErrStateThere, file)
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	tmp := file + ".zurueck"
	if err := os.WriteFile(tmp, b.Bytes(), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return err
	}
	fmt.Fprintf(out, "state.db nach %s zurückgelegt.\n", file)
	return nil
}

func (n *Node) putMariaDB(ctx context.Context, run, node string, p backup.Part, m Machine, out io.Writer) error {
	if m.MariaDB == nil {
		fmt.Fprintln(out, "mariadb.cdb liegt bei, dieser Rechner hat aber keine Rolle db: ausgelassen.")
		return nil
	}
	if err := os.RemoveAll(n.Tmp); err != nil {
		return err
	}
	dir := filepath.Join(n.Tmp, "mariadb")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(n.Tmp)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	// Owned by root as unpacked: mariabackup --copy-back copies, and the
	// owners of the data directory are set afterwards (dbcli.Restore says so).
	err = n.unpack(root, run, node, p, nil, false)
	root.Close()
	if err != nil {
		return err
	}
	return m.MariaDB(ctx, dir)
}

// hasData reports whether the data directory holds anything of the app: podman's
// store and the names of a swap do not count.
func hasData(dir string) (bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	full := false
	err = walkData(root, ".", ".", func(rel string, isDir bool) (bool, error) {
		if storeAncestor(rel) && isDir {
			return true, nil
		}
		full = true
		return false, nil
	})
	return full, err
}
