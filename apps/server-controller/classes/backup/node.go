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
	"slices"
	"strings"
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
	// ErrInactive: restore-app of an app that is not active. Its words are
	// the message of the job, which a person reads in the window. Decided
	// as (c): the data of an app come back one by one once it is active
	// again. A swap that stopped with the controller is finished by the boot
	// of an active app (node.RestoreConfig.one) and by every activation
	// (install.Deps.Recover), so the refusal no longer has to keep a half
	// swap from a container; it keeps restore-app to the apps that run.
	ErrInactive = errors.New("Die App ist deaktiviert. Ihre Daten lassen sich erst zurückholen, wenn sie wieder aktiviert ist.")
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
	// Unlock puts the key of an app's data back into the kernel
	// (runtime.UnlockData). A boot unlocks only the active apps, so the data of
	// an inactive one is locked after a restart until this runs.
	Unlock func(ctx context.Context, app string) error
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
	run, apps, unlock, err := n.begin(ctx)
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

// Run writes a run and returns when it is complete: "cd-controller sicherung"
// of the timer, which has no list to look at.
func (n *Node) Run(ctx context.Context) (run, msg string, err error) {
	run, apps, unlock, err := n.begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer unlock()
	msg, err = n.write(ctx, run, apps)
	return run, msg, err
}

// begin checks the room for a run and takes the folder for it.
func (n *Node) begin(ctx context.Context) (run string, apps []dbapi.App, unlock func(), err error) {
	run = backup.RunName(n.Now())
	apps, err = n.Apps.Apps(ctx)
	if err != nil {
		return "", nil, nil, err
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
			return "", nil, nil, err
		}
	}
	if err := n.Store.Room(need); err != nil {
		return "", nil, nil, err
	}
	unlock, err = n.Store.Lock()
	if err != nil {
		return "", nil, nil, err
	}
	return run, apps, unlock, nil
}

// backedUp are the apps whose data goes into a run: every installed one,
// active or not. write unlocks an inactive one first.
func (n *Node) backedUp(apps []dbapi.App) []dbapi.App {
	var out []dbapi.App
	for _, a := range apps {
		if !wire.CoreApp(a.ID) && a.Version != "" {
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
	var skipped []string
	for _, a := range n.backedUp(apps) {
		if !a.Active {
			// A data folder that stays locked is not the run's fault: the
			// others are still worth a backup, and the message names it.
			// Its reason goes to the log only (skippedText).
			if err := n.Unlock(ctx, a.ID); err != nil {
				slog.Warn("an inactive app could not be unlocked and is not in this backup",
					"app", a.ID, "run", run, "err", err)
				skipped = append(skipped, a.ID)
				continue
			}
		}
		ids, err := n.IDs(a.ID)
		if err != nil {
			return "", fmt.Errorf("%s: %w", a.ID, err)
		}
		dir := n.DataDir(a.ID)
		if err := r.Part(backup.Header{Node: node, Part: backup.AppPart(a.ID), AppVersion: a.Version},
			backup.Part{UID: ids.UID, GID: ids.GID, SubUID: ids.SubUID, SubGID: ids.SubGID},
			func(w io.Writer) error { return Pack(dir, w) }); err != nil {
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
			func(w io.Writer) error { return Pack(dir, w) }); err != nil {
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
	tidied, perr := n.Store.Tidy(n.Now())
	if perr != nil {
		// The run is complete: an older one that stays fails it not, the
		// message counts what stayed.
		slog.Warn("older runs could not be removed", "run", run, "err", perr)
	}
	msg = fmt.Sprintf("%d Teile gesichert", parts) + tidied
	// The skipped apps belong to the list before; the warning is a sentence
	// of its own and comes last, so the room of the list leaves it its bytes.
	warn := ""
	if open, _ := n.Store.OpenToOthers(); open {
		warn = ". " + backup.OpenText
	}
	return msg + skippedText(skipped, wire.MaxMessageText-len(msg)-len(warn)) + warn, nil
}

// skippedText names the inactive apps a run left out, as many as fit into
// room bytes, and counts the rest. The reasons stay in the log: an error can
// span lines (errors.Join), and the shell shows no message that is not
// wire.ValidText of at most wire.MaxMessageText (core.js, softenBackupList).
func skippedText(ids []string, room int) string {
	if len(ids) == 0 {
		return ""
	}
	slices.Sort(ids)
	head := ", inaktive App nicht gesichert: "
	if len(ids) > 1 {
		head = ", inaktive Apps nicht gesichert: "
	}
	for k := len(ids); k > 0; k-- {
		text := head + strings.Join(ids[:k], ", ")
		if k < len(ids) {
			text += fmt.Sprintf(" und %d weitere", len(ids)-k)
		}
		if len(text) <= room {
			return text
		}
	}
	if len(ids) == 1 {
		return ", 1 inaktive App nicht gesichert"
	}
	return fmt.Sprintf(", %d inaktive Apps nicht gesichert", len(ids))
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
	// A quick refusal only: an activation or an update may change the row
	// until the locks are held, so it is read again below and that row counts.
	if _, _, _, err := n.restorable(ctx, run, app); err != nil {
		return err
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
	a, idx, p, err := n.restorable(ctx, run, app)
	if err != nil {
		release()
		unlock()
		return err
	}
	bg := context.WithoutCancel(ctx)
	err = n.slot.Start(backup.Job{Kind: core.JobRestoreApp, Run: run, App: app}, n.Now, func() (string, error) {
		defer unlock()
		// Started before the app is let go: an update waiting for it would
		// otherwise set up its container beside one started from this row.
		defer release()
		err := n.restore(bg, run, idx.Node, a, p)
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

// restorable reads the row of app and the part of run, and refuses what
// RestoreApp must not do.
func (n *Node) restorable(ctx context.Context, run, app string) (dbapi.App, backup.Index, backup.Part, error) {
	a, err := n.Apps.App(ctx, app)
	if errors.Is(err, dbapi.ErrNotFound) || err == nil && a.Version == "" {
		return a, backup.Index{}, backup.Part{}, ErrNoApp
	}
	if err != nil {
		return a, backup.Index{}, backup.Part{}, err
	}
	f, idx, p, err := n.Store.OpenPart(run, backup.AppPart(app))
	if err != nil {
		return a, idx, p, fmt.Errorf("%w: %v", ErrNoRun, err)
	}
	f.Close()
	if store.Newer(p.AppVersion, a.Version) {
		return a, idx, p, ErrNewer
	}
	return a, idx, p, nil
}

func (n *Node) restore(ctx context.Context, run, node string, a dbapi.App, p backup.Part) error {
	// Decided by the row read under the locks, so an app deactivated while
	// the restore waited is refused too.
	if !a.Active {
		return ErrInactive
	}
	if err := n.Stop(ctx, a.ID); err != nil {
		return err
	}
	return n.into(a.ID, run, node, p)
}

// into puts the data of a part in place of the data of app: unpacked into
// newDir, owners mapped onto this machine, swapped.
func (n *Node) into(app, run, node string, p backup.Part) error {
	to, err := n.IDs(app)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(n.DataDir(app))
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
	sub, err := root.OpenRoot(newDir)
	if err != nil {
		return err
	}
	err = n.unpack(sub, run, node, p, Mapper(IDs{p.UID, p.GID, p.SubUID, p.SubGID}, to), n.Chown)
	sub.Close()
	if err != nil {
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

// unpack reads the part through both passes of backup.Open into dst. tar
// sees only what passed the first; a file changed between the passes ends in
// backup.ErrChanged, and the caller removes what was written.
func (n *Node) unpack(dst *os.Root, run, node string, p backup.Part, own Owner, chown bool) error {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := Unpack(pr, dst, own, chown)
		if err == nil {
			// tar stops at its end marker; the rest still goes through, so
			// the second pass reaches the tag.
			_, err = io.Copy(io.Discard, pr)
		}
		pr.CloseWithError(err)
		done <- err
	}()
	err := n.decrypt(run, node, p, pw)
	pw.CloseWithError(err)
	if uerr := <-done; err == nil {
		err = uerr
	}
	return err
}

// decrypt writes the plain text of a part to w, through both passes of
// backup.Open, with every field of its header held against the index.
func (n *Node) decrypt(run, node string, p backup.Part, w io.Writer) error {
	f, _, _, err := n.Store.OpenPart(run, p.Part)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	want := backup.Header{Version: backup.Version, Node: node, Part: p.Part, Run: run, AppVersion: p.AppVersion}
	_, err = backup.Open(f, st.Size(), n.Store.Keys(), func(h backup.Header) error {
		if !h.Same(want) {
			return backup.ErrHeader
		}
		return nil
	}, w)
	return err
}

// RecoverApp finishes or takes back a restore of app that stopped with the
// controller (Recover). node.RestoreConfig calls it before the app starts,
// and an activation before anything of the app runs on its data
// (install.Deps.Recover).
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
