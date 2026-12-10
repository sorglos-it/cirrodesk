package coreapp

import (
	"context"
	"errors"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// Backup is the backup of this API's own SQLite (classes/backup.Node). nil:
// this API has nothing of its own to back up (MariaDB, which the database
// servers back up), and both actions end E_NOTFOUND.
type Backup interface {
	Backup(ctx context.Context) (string, error)
	List(ctx context.Context) (core.BackupList, error)
}

// registerBackup takes cd.backup/api/*. The controller actions of cd.backup
// have no handler here: the dispatcher relays them as they are.
func (d *Dispatcher) registerBackup() {
	d.Register(core.AppBackup, core.ServiceAPI, core.ActBackup, d.backupStart)
	d.Register(core.AppBackup, core.ServiceAPI, core.ActList, d.backupList)
}

func (d *Dispatcher) backupStart(ctx context.Context, _ *Call) ([]byte, error) {
	if d.Backup == nil {
		return nil, fail(wire.CodeNotFound)
	}
	run, err := d.Backup.Backup(ctx)
	if err != nil {
		return nil, backupFail(err)
	}
	return result(core.BackupStarted{Run: run})
}

func (d *Dispatcher) backupList(ctx context.Context, _ *Call) ([]byte, error) {
	if d.Backup == nil {
		return nil, fail(wire.CodeNotFound)
	}
	l, err := d.Backup.List(ctx)
	if err != nil {
		return nil, backupFail(err)
	}
	return result(l)
}

func backupFail(err error) error {
	if errors.Is(err, backup.ErrMoved) {
		return failWhy(wire.CodeInternal, reason.BackupMoved)
	}
	// Held and full are told apart, so the window can say which (U48). E_BUSY
	// goes to every peer, as E_IDLE does: the first cd release has P10 on every
	// part (P8, decision of 06.12.2026).
	if errors.Is(err, backup.ErrBusy) {
		return fail(wire.CodeBusy)
	}
	if errors.Is(err, backup.ErrSpace) {
		return fail(wire.CodeLimit)
	}
	return fail(wire.CodeInternal)
}
