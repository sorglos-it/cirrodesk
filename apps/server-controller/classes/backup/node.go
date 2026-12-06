package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// Fixed places of a controller's backups. The browser names no path: a process
// that runs as root writes only here (design A22, section 2).
const (
	// Dir is the folder of the runs. ulh makes it; an NAS or a USB disk is
	// mounted there.
	Dir = "/var/backups/cd/controller"
	// Tmp is where state.db and the MariaDB copy are made before they are
	// packed: on this machine, beside the data, root only. It is emptied after
	// every run and at every start (Node.Clean).
	Tmp = "/var/lib/cd/backup-tmp"
	// MariaDBData is MariaDB's data, measured for the estimate of a run.
	MariaDBData = "/var/lib/mysql"
)

// maxListed bounds the runs a list answers, so it stays below
// wire.MaxCallResult. More than Keep are only there within a week of many runs.
const maxListed = 64

var (
	// ErrNoApp: the app is not installed on this controller.
	ErrNoApp = errors.New("backup: the app is not installed on this controller")
	// ErrNoRun: the run, or the app in it, is not there or not complete.
	ErrNoRun = errors.New("backup: the backup is not there")
	// ErrNewer: the backup is of a newer version of the app than the one
	// installed; its data may not fit the program that would read it.
	ErrNewer = errors.New("backup: the backup is of a newer version of the app")
)

// Apps is the part of the local store a backup reads (state.Store).
type Apps interface {
	Apps(ctx context.Context) ([]dbapi.App, error)
	App(ctx context.Context, id string) (dbapi.App, error)
}

// Node is the backup of one controller. Everything that touches the machine
// is a field, so a test stands in for it; node.wireUp sets them for operation.
type Node struct {
	Store   *backup.Store
	Node    func() string // the node in every header (wire.ValidName)
	Program string        // "cd-controller <version>", into the index
	Apps    Apps
	// StateBackup copies state.db to target (state.Backup).
	StateBackup func(target string) error
	// MariaDB copies the MariaDB node into the new folder dir (dbcli.Backup).
	// nil: this controller has no role db.
	MariaDB func(ctx context.Context, dir string) error
	IDs     func(app string) (IDs, error) // runtime.IDsOf
	DataDir func(app string) string       // runtime.DataDirOf
	// Stop stops the container of an app; Start starts an app as after a boot
	// (node.RestoreConfig.one), with its licence asked again.
	Stop  func(ctx context.Context, app string) error
	Start func(ctx context.Context, a dbapi.App)
	// Chown is set where this runs as root on Linux: restored files get the
	// owners of this machine (Mapper).
	Chown    bool
	Locks    *Locks
	Tmp      string // Tmp in operation
	DataRoot string // config.DataDir: a folder on the same device says so
	Now      func() time.Time
	Log      *slog.Logger

	slot backup.Slot
}

// Clean removes what a run that stopped with its process left in Tmp. The
// controller calls it at its start; it takes the folder's lock, so it never
// removes what a run of "cd-controller sicherung" is writing right then.
func (n *Node) Clean() error {
	unlock, err := n.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	return os.RemoveAll(n.Tmp)
}

// Backup starts a run and answers its name; the run goes on in the background
// and List says how it ended.
func (n *Node) Backup(ctx context.Context) (string, error) {
	now := n.Now()
	run := backup.RunName(now)
	apps, err := n.Apps.Apps(ctx)
	if err != nil {
		return "", err
	}
	// shortcut: the estimate is the plain size of what is packed; encryption
	// adds a header per part, tar its blocks. The reserve covers both, and a
	// part that gets there anyway stops (backup.Store, reserveWriter).
	var need int64
	for _, a := range n.backedUp(apps) {
		need += size(n.DataDir(a.ID))
	}
	if n.MariaDB != nil {
		db := size(MariaDBData)
		need += db
		if err := room(n.Tmp, db); err != nil {
			return "", err
		}
	}
	if err := n.Store.Room(need); err != nil {
		return "", err
	}
	unlock, err := n.Store.Lock()
	if err != nil {
		return "", err
	}
	bg := context.WithoutCancel(ctx)
	err = n.slot.Start(backup.Job{Kind: core.JobBackup, Run: run}, n.Now, func() (string, error) {
		defer unlock()
		return n.write(bg, run, apps)
	})
	if err != nil {
		unlock()
	}
	return run, err
}

// backedUp are the apps whose data goes into a run: installed and active. The
// data of an inactive app is locked (fscrypt) until it runs again.
func (n *Node) backedUp(apps []dbapi.App) []dbapi.App {
	var out []dbapi.App
	for _, a := range apps {
		if !wire.CoreApp(a.ID) && a.Version != "" && a.Active {
			out = append(out, a)
		}
	}
	return out
}

func (n *Node) write(ctx context.Context, run string, apps []dbapi.App) (msg string, err error) {
	// The lock of the folder is held (Backup), so Tmp is this run's.
	if err := os.RemoveAll(n.Tmp); err != nil {
		return "", err
	}
	if err := os.MkdirAll(n.Tmp, 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(n.Tmp)
	r, err := n.Store.Begin(run)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			r.Abort()
		}
	}()
	node := n.Node()
	file := filepath.Join(n.Tmp, "state.db")
	if err := n.StateBackup(file); err != nil {
		return "", err
	}
	if err := r.Part(backup.Header{Node: node, Part: backup.PartState}, backup.Part{}, copyOf(file)); err != nil {
		return "", err
	}
	os.Remove(file)
	parts := 1
	for _, a := range n.backedUp(apps) {
		ids, err := n.IDs(a.ID)
		if err != nil {
			return "", fmt.Errorf("%s: %w", a.ID, err)
		}
		dir := n.DataDir(a.ID)
		if err := r.Part(backup.Header{Node: node, Part: backup.AppPart(a.ID), AppVersion: a.Version},
			backup.Part{UID: ids.UID, GID: ids.GID, SubUID: ids.SubUID, SubGID: ids.SubGID},
			func(w io.Writer) error { return Pack(dir, true, w) }); err != nil {
			return "", fmt.Errorf("%s: %w", a.ID, err)
		}
		parts++
	}
	if n.MariaDB != nil {
		dir := filepath.Join(n.Tmp, "mariadb")
		if err := n.MariaDB(ctx, dir); err != nil {
			return "", err
		}
		if err := r.Part(backup.Header{Node: node, Part: backup.PartMariaDB}, backup.Part{},
			func(w io.Writer) error { return Pack(dir, false, w) }); err != nil {
			return "", err
		}
		parts++
	}
	if err := r.Readme(readme(run, node, n.Program, n.MariaDB != nil)); err != nil {
		return "", err
	}
	if err := r.Finish(node, n.Program); err != nil {
		return "", err
	}
	// Only now, with this run complete, may an older one go.
	gone, err := n.Store.Prune(n.Now())
	if err != nil {
		return "", fmt.Errorf("die Sicherung %s ist vollständig, ältere ließen sich nicht aufräumen: %w", run, err)
	}
	msg = fmt.Sprintf("%d Teile gesichert", parts)
	if len(gone) > 0 {
		msg += fmt.Sprintf(", %d ältere Sicherungen gelöscht", len(gone))
	}
	return msg, nil
}

func copyOf(file string) func(io.Writer) error {
	return func(w io.Writer) error {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	}
}

// size is the plain size of the files under dir; what cannot be read counts 0.
func size(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

// room checks that dir's device takes need more bytes and backup.Reserve.
func room(dir string, need int64) error {
	free, err := backup.Free(filepath.Dir(dir))
	if err != nil {
		return err
	}
	if free-need < backup.Reserve {
		return fmt.Errorf("%w: %s hat %d MiB frei, die Kopie der Datenbank braucht etwa %d MiB",
			backup.ErrSpace, filepath.Dir(dir), free>>20, need>>20)
	}
	return nil
}

// List answers the runs and the job of this machine.
func (n *Node) List(ctx context.Context) (core.BackupList, error) {
	idx, err := n.Store.Complete()
	if err != nil {
		return core.BackupList{}, err
	}
	free, err := n.Store.Free(n.Store.Dir())
	if err != nil {
		return core.BackupList{}, err
	}
	// A device that cannot be asked is not said to be the same: the warning
	// is for what is measured.
	same, _ := backup.SameDevice(n.Store.Dir(), n.DataRoot)
	l := core.BackupList{KeyID: n.Store.Keys().ID(), Free: free, SameDevice: same, Runs: []core.BackupRun{}}
	if j, ok := n.slot.Last(); ok {
		l.Job = &j
	}
	for _, i := range idx[:min(len(idx), maxListed)] {
		r := core.BackupRun{Run: i.Run, Program: i.Program, Parts: []core.BackupPart{}}
		for _, p := range i.Parts {
			r.Parts = append(r.Parts, core.BackupPart{Part: p.Part, Size: p.Size, AppVersion: p.AppVersion})
		}
		l.Runs = append(l.Runs, r)
	}
	return l, nil
}

// RestoreApp starts putting the data of app back from run; List says how it
// ended. While it runs the app is held (Locks): its container is stopped and
// nothing starts it, and afterwards it starts again if it is active.
func (n *Node) RestoreApp(ctx context.Context, run, app string) error {
	a, err := n.Apps.App(ctx, app)
	if errors.Is(err, dbapi.ErrNotFound) || err == nil && a.Version == "" {
		return ErrNoApp
	}
	if err != nil {
		return err
	}
	f, idx, p, err := n.Store.OpenPart(run, backup.AppPart(app))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoRun, err)
	}
	f.Close()
	if store.Newer(p.AppVersion, a.Version) {
		return ErrNewer
	}
	unlock, err := n.Store.Lock()
	if err != nil {
		return err
	}
	release, ok := n.Locks.Try(app)
	if !ok {
		unlock()
		return backup.ErrBusy
	}
	bg := context.WithoutCancel(ctx)
	err = n.slot.Start(backup.Job{Kind: core.JobRestoreApp, Run: run, App: app}, n.Now, func() (string, error) {
		defer unlock()
		err := n.restore(bg, run, idx.Node, a, p)
		release()
		if a.Active {
			n.Start(bg, a)
		}
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Daten von %s aus %s zurückgeholt", app, run), nil
	})
	if err != nil {
		release()
		unlock()
	}
	return err
}

func (n *Node) restore(ctx context.Context, run, node string, a dbapi.App, p backup.Part) error {
	if err := n.Stop(ctx, a.ID); err != nil {
		return err
	}
	to, err := n.IDs(a.ID)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(n.DataDir(a.ID))
	if err != nil {
		return err
	}
	defer root.Close()
	if err := Recover(root); err != nil {
		return err
	}
	if err := root.Mkdir(newDir, 0o700); err != nil {
		return err
	}
	if err := n.unpack(root, run, node, p, Mapper(IDs{p.UID, p.GID, p.SubUID, p.SubGID}, to)); err != nil {
		root.RemoveAll(newDir)
		return err
	}
	if err := swap(root); err != nil {
		// The old content back, now and not at the next start: the app is
		// started again right after this.
		if rerr := Recover(root); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	return nil
}

// unpack reads the part through both passes of backup.Open into newDir. tar
// sees only what passed the first; a file changed between the passes ends in
// backup.ErrChanged, and the caller removes newDir.
func (n *Node) unpack(root *os.Root, run, node string, p backup.Part, own Owner) error {
	f, _, _, err := n.Store.OpenPart(run, p.Part)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	sub, err := root.OpenRoot(newDir)
	if err != nil {
		return err
	}
	defer sub.Close()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := Unpack(pr, sub, own, n.Chown)
		if err == nil {
			// tar stops at its end marker; the rest still goes through, so
			// the second pass reaches the tag.
			_, err = io.Copy(io.Discard, pr)
		}
		pr.CloseWithError(err)
		done <- err
	}()
	want := backup.Header{Version: backup.Version, Node: node, Part: p.Part, Run: run, AppVersion: p.AppVersion}
	_, err = backup.Open(f, st.Size(), n.Store.Keys(), func(h backup.Header) error {
		if !h.Same(want) {
			return backup.ErrHeader
		}
		return nil
	}, pw)
	pw.CloseWithError(err)
	if uerr := <-done; err == nil {
		err = uerr
	}
	return err
}

// RecoverApp finishes or takes back a restore of app that stopped with the
// controller (Recover). node.RestoreConfig calls it before the app starts.
func (n *Node) RecoverApp(app string) error {
	root, err := os.OpenRoot(n.DataDir(app))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return Recover(root)
}
