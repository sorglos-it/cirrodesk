package serve

import (
	"context"
	"errors"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	cbackup "github.com/sorglos-it/cirrodesk/apps/server-controller/classes/backup"
	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// Backuper carries out the core app cd.backup on this controller
// (classes/backup.Node). Every one of its actions is a root task, so access
// has checked the signed task before any of this runs.
type Backuper interface {
	Backup(ctx context.Context) (string, error)
	List(ctx context.Context) (core.BackupList, error)
	RestoreApp(ctx context.Context, run, app string) error
}

var (
	backupKey     = name{core.AppBackup, core.ServiceController, core.ActBackup}
	backupListKey = name{core.AppBackup, core.ServiceController, core.ActList}
	restoreAppKey = name{core.AppBackup, core.ServiceController, core.ActRestoreApp}
)

func (s *Server) backup(ctx context.Context, _ *trust.List, _ access.Decision, _ []byte) (any, *wire.Close) {
	run, err := s.d.Backup.Backup(ctx)
	if err != nil {
		return nil, s.backupCode(err)
	}
	return core.BackupStarted{Run: run}, nil
}

func (s *Server) backupList(ctx context.Context, _ *trust.List, _ access.Decision, _ []byte) (any, *wire.Close) {
	l, err := s.d.Backup.List(ctx)
	if err != nil {
		return nil, s.backupCode(err)
	}
	return l, nil
}

func (s *Server) restoreApp(ctx context.Context, _ *trust.List, d access.Decision, _ []byte) (any, *wire.Close) {
	a, ok := core.Lookup(core.AppBackup, core.ServiceController, core.ActRestoreApp)
	if !ok || !d.Core || d.Action.Name != a.Name || d.Action.App != a.App {
		return nil, refuse(wire.CodeInternal)
	}
	params, err := core.ParseParams(a, d.Params())
	if err != nil {
		return nil, refuse(wire.CodeVerify)
	}
	p, ok := params.(*core.RestoreAppParams)
	if !ok {
		return nil, refuse(wire.CodeInternal)
	}
	if err := s.d.Backup.RestoreApp(ctx, p.Run, p.App); err != nil {
		return nil, s.backupCode(err)
	}
	return core.BackupStarted{Run: p.Run}, nil
}

// backupCode maps what a backup answered. Busy and full say so in the close;
// the job itself writes its reason into the list.
func (s *Server) backupCode(err error) *wire.Close {
	var cl wire.Close
	switch {
	case errors.Is(err, backup.ErrBusy):
		// Held, not full: E_BUSY, so the window can say which (U48), and to
		// every peer (P8, decision of 06.12.2026).
		cl = wire.Error(wire.CodeBusy)
		cl.Message = "Auf diesem Rechner hält gerade ein anderer Schritt die App oder die Sicherungen."
	case errors.Is(err, backup.ErrSpace):
		// Full stays E_LIMIT: waiting does not free the folder.
		cl = wire.Error(wire.CodeLimit)
		cl.Message = "Im Sicherungsordner ist nicht genug Platz frei."
	case errors.Is(err, cbackup.ErrNewer):
		cl = wire.Error(wire.CodeForbidden)
		cl.Message = "Die Sicherung stammt von einer neueren Fassung der App als der installierten."
	case errors.Is(err, backup.ErrMoved):
		// E_INTERNAL is the one code whose sentence the shell shows beside
		// its own (wire.js, GENERAL); the contract has none for a folder.
		cl = wire.Error(wire.CodeInternal)
		cl.Message = backup.MovedText
	case errors.Is(err, cbackup.ErrNoApp), errors.Is(err, cbackup.ErrNoRun):
		cl = wire.Error(wire.CodeNotFound)
	default:
		s.log().Warn("a backup action of this controller failed", "err", err)
		cl = wire.Error(wire.CodeInternal)
	}
	return &cl
}
