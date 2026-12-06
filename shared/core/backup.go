package core

import "github.com/sorglos-it/cirrodesk/shared/backup"

// The core app cd.backup (A22, docs/superpowers/specs/2026-12-06-sicherung-oberflaeche.md):
// every machine backs itself up into a fixed folder, and the shell starts a run,
// reads the list of runs and gets the data of one app back. The whole way back
// for a lost machine is no action: it runs on the command line of the machine
// (cd-controller restore, cd-api restore), because then there is no API to ask.
const (
	AppBackup = "cd.backup"

	ActBackup     = "backup"
	ActRestoreApp = "restore-app"
)

// Kinds and states of a BackupJob.
const (
	JobBackup     = ActBackup
	JobRestoreApp = ActRestoreApp

	JobRunning = "running"
	JobOK      = "ok"
	JobError   = "error"
)

// backupActions are added to the table of core.go. On a controller every one of
// them is a root task: it runs as root and writes into the fixed folder of this
// machine, and the shell opens nothing on a controller but root tasks
// (ShellOpens). restore-app is critical whatever its params say (Critical).
var backupActions = []Action{
	// App, Service, Name, Admin, Root, Changes, Flow, Params, MaxIn
	{AppBackup, ServiceController, ActBackup, true, true, true, FlowCall, nil, 0},
	{AppBackup, ServiceController, ActList, true, true, false, FlowCall, nil, 0},
	{AppBackup, ServiceController, ActRestoreApp, true, true, true, FlowCall, newParams[RestoreAppParams](), 0},
	{AppBackup, ServiceAPI, ActBackup, true, false, true, FlowCall, nil, 0},
	{AppBackup, ServiceAPI, ActList, true, false, false, FlowCall, nil, 0},
}

func init() { actions = append(actions, backupActions...) }

// RestoreAppParams name the run and the app whose data cd.backup/controller/restore-app
// puts back. Run is only the name of a run (backup.ValidRun), never a path.
type RestoreAppParams struct {
	Run string `json:"run"`
	App string `json:"app"`
}

func (p *RestoreAppParams) Validate() error { return check(backup.ValidRun(p.Run) && validApp(p.App)) }

// BackupStarted answers cd.backup/*/backup: the run that started. The work goes
// on after the answer; cd.backup/*/list says how it ended.
type BackupStarted struct {
	Run string `json:"run"`
}

// BackupList answers cd.backup/*/list for one machine.
type BackupList struct {
	// KeyID is the ID of the keys of this machine (backup.Keys.ID). A run whose
	// index carries another one is not listed: it opens with another key.
	KeyID string `json:"keyId"`
	// SameDevice says the folder lies on the device of the data it backs up:
	// a broken disk takes both.
	SameDevice bool `json:"sameDevice,omitzero"`
	// Free is what the device of the folder has free, in bytes.
	Free int64 `json:"free"`
	// Job is the last job of this machine since its program started, the one
	// running included; absent if there was none.
	Job  *BackupJob  `json:"job,omitzero"`
	Runs []BackupRun `json:"runs"` // complete runs, newest first
}

// BackupJob is a backup or a restore-app of one machine.
type BackupJob struct {
	Kind    string `json:"kind"` // JobBackup, JobRestoreApp
	Run     string `json:"run"`
	App     string `json:"app,omitzero"`
	State   string `json:"state"` // JobRunning, JobOK, JobError
	Message string `json:"message,omitzero"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended,omitzero"`
}

// BackupRun is a complete run: its index was written last and its tag matches.
type BackupRun struct {
	Run     string       `json:"run"`
	Program string       `json:"program"`
	Parts   []BackupPart `json:"parts"`
}

// BackupPart is one part of a run.
type BackupPart struct {
	Part       string `json:"part"` // backup.PartState, backup.AppPart(...), ...
	Size       int64  `json:"size"`
	AppVersion string `json:"appVersion,omitzero"`
}
