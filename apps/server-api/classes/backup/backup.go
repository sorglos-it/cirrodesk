// Package backup is the backup of an API with its own SQLite database (A22):
// one part, api.cdb, in a run of shared/backup under Dir. An API on MariaDB
// has nothing of its own to back up - the database servers back the cluster
// up (cd-controller sicherung with role db).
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
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	sbackup "github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/core"
)

const (
	// Dir is the folder of the runs; ulh makes it.
	Dir = "/var/backups/cd/api"
	// Tmp is where the copy of the database lies until it is packed: on this
	// machine, root only, emptied after every run. Not the controller's, which
	// may run on the same machine and empties its own.
	Tmp = "/var/lib/cd/api-backup-tmp"
)

var (
	// ErrNoRun: the run is not there, not complete, or holds no api.cdb.
	ErrNoRun = errors.New("backup: the backup is not there")
	// ErrDBThere: a database of another content is in place. It is never
	// overwritten: it may be a living API's.
	ErrDBThere = errors.New("backup: a database of another content is already in place")
	// ErrJournal: a journal of SQLite lies where the database is put back.
	ErrJournal = errors.New("backup: a journal of another database lies beside it; move it away first")
)

// Node is the backup of this API.
type Node struct {
	Store   *sbackup.Store
	Node    string // the API's node (config.API.Node)
	Program string // "cd-api <version>"
	DBFile  string // the SQLite file (config.API.DB.Path)
	// Copy copies the running database to target (dbopen.Backup).
	Copy     func(ctx context.Context, target string) error
	Tmp      string
	DataRoot string // config.DataDir: a folder on the same device says so
	Now      func() time.Time

	slot sbackup.Slot
}

// Backup starts a run in the background and answers its name.
func (n *Node) Backup(ctx context.Context) (string, error) {
	run, unlock, err := n.begin()
	if err != nil {
		return "", err
	}
	bg := context.WithoutCancel(ctx)
	err = n.slot.Start(sbackup.Job{Kind: core.JobBackup, Run: run}, n.Now, func() (string, error) {
		defer unlock()
		return n.write(bg, run)
	})
	if err != nil {
		unlock()
	}
	return run, err
}

// Run writes a run and returns when it is complete (cd-api sicherung).
func (n *Node) Run(ctx context.Context) (run, msg string, err error) {
	run, unlock, err := n.begin()
	if err != nil {
		return "", "", err
	}
	defer unlock()
	msg, err = n.write(ctx, run)
	return run, msg, err
}

func (n *Node) begin() (string, func(), error) {
	st, err := os.Stat(n.DBFile)
	if err != nil {
		return "", nil, err
	}
	if err := n.Store.Room(st.Size()); err != nil {
		return "", nil, err
	}
	unlock, err := n.Store.Lock()
	if err != nil {
		return "", nil, err
	}
	return sbackup.RunName(n.Now()), unlock, nil
}

func (n *Node) write(ctx context.Context, run string) (msg string, err error) {
	if err := os.RemoveAll(n.Tmp); err != nil {
		return "", err
	}
	if err := os.MkdirAll(n.Tmp, 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(n.Tmp)
	file := filepath.Join(n.Tmp, "api.db")
	if err := n.Copy(ctx, file); err != nil {
		return "", err
	}
	r, err := n.Store.Begin(run)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			r.Abort()
		}
	}()
	if err := r.Part(sbackup.Header{Node: n.Node, Part: sbackup.PartAPI}, sbackup.Part{}, func(w io.Writer) error {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	}); err != nil {
		return "", err
	}
	if err := r.Readme(readme(run, n.Node, n.Program)); err != nil {
		return "", err
	}
	if err := r.Finish(n.Node, n.Program); err != nil {
		return "", err
	}
	gone, err := n.Store.Prune(n.Now())
	if err != nil {
		return "", fmt.Errorf("die Sicherung %s ist vollständig, ältere ließen sich nicht aufräumen: %w", run, err)
	}
	msg = "Datenbank gesichert"
	if len(gone) > 0 {
		msg += fmt.Sprintf(", %d ältere Sicherungen gelöscht", len(gone))
	}
	return msg, nil
}

// maxListed bounds the runs a list answers (wire.MaxCallResult).
const maxListed = 64

// List answers the runs and the job of this API.
func (n *Node) List(context.Context) (core.BackupList, error) {
	idx, err := n.Store.Complete()
	if err != nil {
		return core.BackupList{}, err
	}
	free, err := n.Store.Free(n.Store.Dir())
	if err != nil {
		return core.BackupList{}, err
	}
	same, _ := sbackup.SameDevice(n.Store.Dir(), n.DataRoot)
	l := core.BackupList{KeyID: n.Store.Keys().ID(), Free: free, SameDevice: same, Runs: []core.BackupRun{}}
	if j, ok := n.slot.Last(); ok {
		l.Job = &j
	}
	for _, i := range idx[:min(len(idx), maxListed)] {
		r := core.BackupRun{Run: i.Run, Program: i.Program, Parts: []core.BackupPart{}}
		for _, p := range i.Parts {
			r.Parts = append(r.Parts, core.BackupPart{Part: p.Part, Size: p.Size})
		}
		l.Runs = append(l.Runs, r)
	}
	return l, nil
}

// Restore puts the database of run in place, where none is (cd-api restore,
// the API stopped). Run again with the same one in place, it changes nothing.
func (n *Node) Restore(run string, out io.Writer) error {
	f, idx, p, err := n.Store.OpenPart(run, sbackup.PartAPI)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoRun, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	want := sbackup.Header{Version: sbackup.Version, Node: idx.Node, Part: p.Part, Run: run}
	// shortcut: in memory; an API's own SQLite is a small installation's.
	// Stream through a file if that ever changes.
	var b bytes.Buffer
	if _, err := sbackup.Open(f, st.Size(), n.Store.Keys(), func(h sbackup.Header) error {
		if !h.Same(want) {
			return sbackup.ErrHeader
		}
		return nil
	}, &b); err != nil {
		return err
	}
	old, err := os.ReadFile(n.DBFile)
	switch {
	case err == nil && bytes.Equal(old, b.Bytes()):
		fmt.Fprintln(out, "Die Datenbank ist schon die der Sicherung.")
		return nil
	case err == nil:
		return fmt.Errorf("%w: %s", ErrDBThere, n.DBFile)
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	// SQLite would apply a journal left of another database to the one put
	// back. It is refused, not removed: it may hold the last writes of that one.
	for _, j := range []string{n.DBFile + "-wal", n.DBFile + "-shm"} {
		if _, err := os.Lstat(j); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrJournal, j)
		}
	}
	if err := put(n.DBFile, b.Bytes()); err != nil {
		return err
	}
	fmt.Fprintf(out, "Datenbank nach %s zurückgelegt. Die API kann starten.\n", n.DBFile)
	return nil
}

// put writes b to file through a temporary file, on the disk before it gets
// the name and the name on the disk before it returns: a crash leaves the old
// state or the whole new file.
func put(file string, b []byte) error {
	tmp := file + ".zurueck"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	d, err := os.Open(filepath.Dir(file))
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, os.ErrInvalid) && !errors.Is(err, fs.ErrPermission) {
		return err // Windows cannot sync a folder; it is no target
	}
	return nil
}

func readme(run, node, program string) string {
	return fmt.Sprintf(`CirroDesk-Sicherung %s der API %s, geschrieben von %s.

api.cdb ist die eigene SQLite-Datenbank dieser API, verschlüsselt und gegen
Änderung geschützt. Der Schlüssel kommt aus db.key in /etc/cd/api.json. Ohne
diese Datei öffnet sich keine Sicherung - sie gehört getrennt verwahrt.

Zurück, ohne Oberfläche:
1. Die alte /etc/cd/api.json hinlegen, dann CirroDesk installieren.
2. Diesen Ordner nach /var/backups/cd/api/ kopieren.
3. Bei gestoppter API, ohne Datenbankdatei:  cd-api restore %s
4. API starten.
`, run, node, program, run)
}

// ErrNotSQLite: this API keeps its data in MariaDB, which the database servers
// back up; it has nothing of its own.
var ErrNotSQLite = errors.New("backup: this API has no database of its own to back up")

// Of is the backup of the API of cfg, with its folder at Dir. The keys come
// from db.key, which already opens the database: a second key would be a
// second one to lose (design A22, section 3).
func Of(cfg *config.API, version string) (*Node, error) {
	if cfg.DB.Driver != config.DriverSQLite {
		return nil, ErrNotSQLite
	}
	k, err := sbackup.Derive(cfg.DB.Key.Bytes())
	if err != nil {
		return nil, err
	}
	s, err := sbackup.OpenStore(Dir, k)
	if err != nil {
		return nil, err
	}
	db := cfg.DB
	return &Node{Store: s, Node: cfg.Node, Program: "cd-api " + version, DBFile: db.Path,
		Copy:     func(ctx context.Context, target string) error { return dbopen.Backup(ctx, db, target) },
		Tmp:      Tmp,
		DataRoot: config.DataDir,
		Now:      time.Now,
	}, nil
}
