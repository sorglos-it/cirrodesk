package node

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	goruntime "runtime"
	"slices"
	"time"

	cbackup "github.com/sorglos-it/cirrodesk/apps/server-controller/classes/backup"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/chain"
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
	if open, err := s.OpenToOthers(); err == nil && open {
		slog.Warn("the backup folder may be written by its group or others, who could remove or replace runs", "dir", cbackup.Dir)
	}
	n := wireBackup(s, version, cfg, st, engine, node, start)
	if err := n.Clean(); err != nil {
		slog.Warn("what a stopped backup left could not be removed", "dir", cbackup.Tmp, "err", err)
	}
	return n
}

// wireBackup is the backup of this controller on the store s: apart from
// backupNode so a case sees what a backup really packs.
func wireBackup(s *sbackup.Store, version string, cfg *config.Controller, st *state.Store, engine ctrlrt.Engine,
	node func() string, start func(ctx context.Context, a dbapi.App)) *cbackup.Node {
	n := &cbackup.Node{
		Store: s, Node: node, Program: "cd-controller " + version, Apps: st,
		StateBackup: func(target string) error {
			return state.Backup(config.DB{Driver: config.DriverSQLite, Path: cfg.DB, Key: cfg.DBKey}, target)
		},
		IDs: func(app string) (cbackup.IDs, error) {
			u, g, su, sg, err := ctrlrt.IDsOf(app)
			return cbackup.IDs{UID: u, GID: g, SubUID: su, SubGID: sg}, err
		},
		DataDir: appData,
		Stop: func(ctx context.Context, app string) error {
			name := ctrlrt.UserName(app)
			up, err := engine.Running(ctx, name)
			if err != nil || !up {
				return err
			}
			return engine.Stop(ctx, name)
		},
		Start: start,
		// The key a boot gives an active app (RestoreConfig, rc.Unlock).
		Unlock: func(ctx context.Context, app string) error {
			return ctrlrt.UnlockData(ctx, app, cfg.DBKey.Bytes())
		},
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
	return n
}

// appData is what a backup packs and a restore swaps: only the folder the
// container gets as /data is the app's (#302); the rest of the data directory
// is the home of its user with podman's store, which a restore must never put
// back.
func appData(app string) string { return ctrlrt.DataDirOf(app) + "/" + ctrlrt.DataSub }

const (
	usageSicherung = "Aufruf: cd-controller sicherung\n" +
		"Schreibt eine Sicherung dieses Servers nach " + cbackup.Dir + "; der Controller darf dabei weiterlaufen."
	usageRestore = "Aufruf: cd-controller restore <Lauf>\n" +
		"Der Lauf ist der Name eines Ordners in " + cbackup.Dir + ", etwa 2026-12-06T121000Z. Der Controller muss gestoppt sein."
	msgNoFolder = "Der Sicherungsordner " + cbackup.Dir + " fehlt oder ist nicht lesbar. Bitte den Server mit ulh einrichten."
)

// sicherung writes one run and waits for it: the nightly timer of ulh calls it,
// beside the running controller (the folder's lock keeps the two apart).
func sicherung(version, cfgPath string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, usageSicherung)
		return 2
	}
	ctx, stop := stopOnSignal()
	defer stop()
	cfg, err := config.LoadController(cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, msgNoConfig)
		return 1
	}
	st, err := openState(cfg)
	if err != nil {
		fmt.Fprintln(stderr, msgNoState)
		return 1
	}
	defer st.Close()
	node := cfg.Node
	if key, err := staticKey(cfg); err == nil {
		k := chain.New(st, cfg.Anchor)
		if k.Load(ctx) == nil {
			if id := k.NodeID(key.Public); id != "" {
				node = id
			}
		}
	}
	n := backupNode(version, cfg, st, ctrlrt.NewPodman(podmanOf(cfg)), func() string { return node }, nil)
	if n == nil {
		fmt.Fprintln(stderr, msgNoFolder)
		return 1
	}
	run, msg, err := n.Run(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "Die Sicherung ist fehlgeschlagen: %s\n", sbackup.Say(err))
		return 1
	}
	fmt.Fprintf(stdout, "Sicherung %s geschrieben: %s.\n", run, msg)
	return 0
}

// restoreRun puts a whole run back on this machine, with the controller
// stopped (design A22, section 5).
func restoreRun(version, cfgPath string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || !sbackup.ValidRun(args[0]) {
		fmt.Fprintln(stderr, usageRestore)
		return 2
	}
	ctx, stop := stopOnSignal()
	defer stop()
	cfg, err := config.LoadController(cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, msgNoConfig)
		return 1
	}
	unlock, err := lockRun(cfg.DB)
	if err != nil {
		if errors.Is(err, errRunning) {
			fmt.Fprintln(stderr, msgRunning+" Für das Zurückspielen muss er gestoppt sein.")
			return 1
		}
		fmt.Fprintln(stderr, msgNoState)
		return 1
	}
	defer unlock()
	// No state.db yet: the node of every header comes from the index of the
	// run, and Apps is asked only of the state.db that is put back.
	n := backupNode(version, cfg, nil, ctrlrt.NewPodman(podmanOf(cfg)), func() string { return cfg.Node }, nil)
	if n == nil {
		fmt.Fprintln(stderr, msgNoFolder)
		return 1
	}
	m := cbackup.Machine{
		StateFile: cfg.DB,
		OpenApps: func() (cbackup.Apps, func(), error) {
			st, err := openState(cfg)
			if err != nil {
				return nil, nil, err
			}
			return st, func() { st.Close() }, nil
		},
		Ensure: func(ctx context.Context, app string) error {
			u, err := ctrlrt.EnsureUser(ctx, app)
			if err != nil {
				return err
			}
			_, err = ctrlrt.EnsureData(ctx, app, u, cfg.DBKey.Bytes())
			return err
		},
	}
	if slices.Contains(cfg.Roles, tunnel.RoleDB) {
		m.MariaDB = func(ctx context.Context, dir string) error {
			return dbcli.Restore(ctx, dir, stdout, stderr)
		}
	}
	if err := n.RestoreMachine(ctx, args[0], m, stdout); err != nil {
		fmt.Fprintf(stderr, "Das Zurückspielen ist fehlgeschlagen: %s\n", sbackup.Say(err))
		return 1
	}
	return 0
}
