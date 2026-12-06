package node

import (
	"context"
	"io"
	"log/slog"
	"os"
	goruntime "runtime"
	"slices"
	"time"

	cbackup "github.com/sorglos-it/cirrodesk/apps/server-controller/classes/backup"
	ctrlrt "github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/state"
	"github.com/sorglos-it/cirrodesk/apps/server-db/classes/dbcli"
	sbackup "github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
)

// backupNode is the backup of this controller (classes/backup, A22), or nil
// where its folder is not there: ulh makes cbackup.Dir, and a controller
// without it serves no cd.backup and says so once.
//
// The keys come from the dbKey of this server, which already opens state.db
// and the data of the apps: a second key would be a second one to lose
// (design A22, section 3).
func backupNode(version string, cfg *config.Controller, st *state.Store, engine ctrlrt.Engine,
	node func() string, start func(ctx context.Context, a dbapi.App)) *cbackup.Node {
	k, err := sbackup.Derive(cfg.DBKey.Bytes())
	if err != nil {
		slog.Warn("no backup keys can be made from the key of this server, cd.backup is not served", "err", err)
		return nil
	}
	s, err := sbackup.OpenStore(cbackup.Dir, k)
	if err != nil {
		slog.Info("this controller has no folder for its backups, cd.backup is not served",
			"dir", cbackup.Dir, "err", err)
		return nil
	}
	n := &cbackup.Node{
		Store: s, Node: node, Program: "cd-controller " + version, Apps: st,
		StateBackup: func(target string) error {
			return state.Backup(config.DB{Driver: config.DriverSQLite, Path: cfg.DB, Key: cfg.DBKey}, target)
		},
		IDs: func(app string) (cbackup.IDs, error) {
			u, g, su, sg, err := ctrlrt.IDsOf(app)
			return cbackup.IDs{UID: u, GID: g, SubUID: su, SubGID: sg}, err
		},
		DataDir: ctrlrt.DataDirOf,
		Stop: func(ctx context.Context, app string) error {
			name := ctrlrt.UserName(app)
			up, err := engine.Running(ctx, name)
			if err != nil || !up {
				return err
			}
			return engine.Stop(ctx, name)
		},
		Start:    start,
		Chown:    goruntime.GOOS == "linux" && os.Geteuid() == 0,
		Locks:    &cbackup.Locks{},
		Tmp:      cbackup.Tmp,
		DataRoot: config.DataDir,
		Now:      time.Now,
	}
	if slices.Contains(cfg.Roles, tunnel.RoleDB) {
		// shortcut: mariabackup's own output is not kept; its exit status is
		// in the error. Keep a tail of stderr if an admin needs more.
		n.MariaDB = func(ctx context.Context, dir string) error {
			return dbcli.Backup(ctx, dir, io.Discard, io.Discard)
		}
	}
	if err := n.Clean(); err != nil {
		slog.Warn("what a stopped backup left could not be removed", "dir", cbackup.Tmp, "err", err)
	}
	return n
}
