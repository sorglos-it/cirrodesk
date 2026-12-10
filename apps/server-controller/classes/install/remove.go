// Taking an app back: deactivate, uninstall and delete-data (task 17).
//
// All three are root tasks an admin signed, and every one of them reads the
// app out of that task, never out of the OPEN, and every path out of
// runtime.DataDirOf and the row - nothing a peer sends names a directory.
//
// THE RULE OF THE ORDER, for all three: no failure may leave data without a
// row, and no row without its system user. So the row says "inactive" before
// anything stops, the data goes before the row, and the user goes last - and
// every one of these calls can be repeated from wherever the last one stopped
// and ends the same way (the API forgets its own row only after an ok, so a
// repeat is how a failure is finished).
//
// All three hold the app (Deps.Guard) for their whole length, the same lock an
// activation, an update, a restore and the start of a container by an app
// channel take. Held by somebody else, they change nothing and answer ErrBusy.
package install

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
)

// ErrNotFound says there is no installed app of that ID on this controller. A
// caller maps it to wire.CodeNotFound (E_NOTFOUND).
var ErrNotFound = errors.New("install: no such app on this controller")

// Deactivate stops an app and deletes nothing: the row stays with everything in
// it but Active, so activating it again needs neither the package nor the
// grants a second time.
//
// The row is written FIRST. An app channel starts a stopped container again
// (serve.ensure) as long as the row says the app is active, so a stop before
// the row would be undone by the next channel; with the row first, access
// refuses every new channel at once (access.Check, "!app.Active"). What a
// failure after the row leaves is a container no row allows any more, and a
// repeat stops it.
//
// Deactivating an app that is already inactive stops and ends it again and
// answers ok. An app this controller has no installed row of is ErrNotFound:
// there is nothing to deactivate, and a row that only keeps data (Version "")
// is no installed app.
func (m *Manager) Deactivate(ctx context.Context, d access.Decision) ([]byte, error) {
	app, _, err := m.removal(d, core.ActDeactivate)
	if err != nil {
		return nil, err
	}
	release, err := m.take(app)
	if err != nil {
		return nil, err
	}
	defer release()
	row, err := m.d.State.App(ctx, app)
	if errors.Is(err, dbapi.ErrNotFound) || (err == nil && row.Version == "") {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, m.gone(app, core.ActDeactivate, stepRow, err)
	}
	if err := m.inactive(ctx, row); err != nil {
		return nil, m.gone(app, core.ActDeactivate, stepRow, err)
	}
	m.hangup(app)
	if err := m.halt(ctx, app); err != nil {
		return nil, m.gone(app, core.ActDeactivate, stepContainer, err)
	}
	return emptyResult, nil
}

// Uninstall takes an app off this controller. The licence stays in every case:
// it was bought and signed for this installation alone, and nothing here could
// make another one (state.Store has no delete for it on purpose).
//
// With KeepData the system user and the data directory stay, and the row stays
// as the record of them: no version, no manifest, nothing of what was
// installed, and KeptData measured anew. The user stays BECAUSE the data does:
// a directory whose owner is gone belongs to a number the next user to get it
// would inherit (runtime.DropUser).
//
// Without KeepData it ends as DeleteData does: data, row, user, in that order.
//
// An app this controller has no row of answers ok, and without KeepData it
// takes what is left under its data directory and its user all the same: a
// repeat after a failure between the row and the user finds exactly that.
// With KeepData and no row there is nothing to keep a record of, and nothing is
// touched.
func (m *Manager) Uninstall(ctx context.Context, d access.Decision) ([]byte, error) {
	app, keep, err := m.removal(d, core.ActUninstall)
	if err != nil {
		return nil, err
	}
	release, err := m.take(app)
	if err != nil {
		return nil, err
	}
	defer release()
	row, err := m.d.State.App(ctx, app)
	found := err == nil
	if err != nil && !errors.Is(err, dbapi.ErrNotFound) {
		return nil, m.gone(app, core.ActUninstall, stepRow, err)
	}
	if found {
		if err := m.inactive(ctx, row); err != nil {
			return nil, m.gone(app, core.ActUninstall, stepRow, err)
		}
	}
	m.hangup(app)
	if err := m.halt(ctx, app); err != nil {
		return nil, m.gone(app, core.ActUninstall, stepContainer, err)
	}
	name := runtime.UserName(app)
	// Borne and not fatal, as in setUp: a container that is not there is an
	// error of the engine (runtime.Engine.Remove), and an app without services
	// never had one.
	_ = m.d.Engine.Remove(ctx, name)
	m.dropImage(ctx, app, name, row, found)
	if err := m.d.Sys.DropRun(name); err != nil {
		return nil, m.gone(app, core.ActUninstall, stepRun, err)
	}
	if !keep {
		if err := m.purge(ctx, app, core.ActUninstall); err != nil {
			return nil, err
		}
		return emptyResult, nil
	}
	if !found {
		return emptyResult, nil
	}
	// The size is a report on what stays, not a step of the removal: one
	// that cannot be measured is said, and the uninstall stands with 0, not
	// measured, in the row and in the answer (core.UninstallResult).
	size, err := m.d.Sys.KeptSize(ctx, app)
	if err != nil {
		m.log().Warn("the size of the data an uninstalled app keeps could not be measured",
			"app", app, "reason", reasonFor(err))
		size = 0
	}
	// Only what says where the data lies and whose it is; everything that
	// described the version that is gone is cleared, as the API does with its
	// own row (core.InstalledApp: "empty if only kept data remains").
	if err := m.d.State.PutApp(ctx, dbapi.App{ID: row.ID, Store: row.Store, Node: row.Node,
		KeptData: size, Updated: m.d.Now()}); err != nil {
		return nil, m.gone(app, core.ActUninstall, stepRow, err)
	}
	return keptResult(size), nil
}

// keptResult is the answer of an uninstall that keeps the data: its size, or
// {} where that is 0 (core.UninstallResult, omitzero).
func keptResult(size int64) []byte {
	b, err := json.Marshal(core.UninstallResult{KeptData: size})
	if err != nil {
		return emptyResult
	}
	return b
}

// dropImage takes the image the row names (dbapi.App.Image) out of the store
// of the app's user.
//
// WHERE IT STANDS in Uninstall, and why there: after Engine.Remove, because
// podman refuses to remove an image a container still uses; before DropRun,
// because podman finds the store of the user only through its runtime
// directory (Podman.run, XDG_RUNTIME_DIR), which DropRun takes away. That it
// also comes before KeptSize follows from DropRun, and it is why an image
// that went is not in the size: KeptSize counts the whole data directory,
// podman's store in it too, so an image that stayed is counted.
//
// A failure does not fail the uninstall, as with dropOld in activate.go: what
// is left lies in the data directory of the app, and DropData takes it now or
// DeleteData later. It is said with the image and the reason, not swallowed. A
// row from before P5 names no image; that is said too, since nothing else
// would.
func (m *Manager) dropImage(ctx context.Context, app, name string, row dbapi.App, found bool) {
	if !found || row.Version == "" {
		return
	}
	if row.Image == "" {
		m.log().Warn("the image of an uninstalled app was left in the store of its user",
			"app", app)
		return
	}
	if err := m.d.Engine.RemoveImage(ctx, name, row.Image); err != nil {
		m.log().Warn("the image of an uninstalled app could not be removed and stays in the store of its user",
			"app", app, "image", row.Image, "reason", reasonFor(err))
	}
}

// DeleteData takes the kept data of an uninstalled app away, its row and its
// system user with it. It is refused (ErrForbidden) for an app that is still
// installed - that is Uninstall's - and for one whose container still runs.
//
// No row is ok, and what is left under its data directory and its user go all
// the same, for the reason Uninstall gives.
func (m *Manager) DeleteData(ctx context.Context, d access.Decision) ([]byte, error) {
	app, _, err := m.removal(d, core.ActDeleteData)
	if err != nil {
		return nil, err
	}
	release, err := m.take(app)
	if err != nil {
		return nil, err
	}
	defer release()
	row, err := m.d.State.App(ctx, app)
	if err != nil && !errors.Is(err, dbapi.ErrNotFound) {
		return nil, m.gone(app, core.ActDeleteData, stepRow, err)
	}
	if err == nil && row.Version != "" {
		return nil, ErrForbidden
	}
	if running, err := m.d.Engine.Running(ctx, runtime.UserName(app)); err == nil && running {
		return nil, ErrForbidden
	}
	// What an earlier life of the container left in its cgroup ends before
	// anything is deleted, as in halt: a Running that cannot answer (after a
	// boot) said nothing about it. Failing here, nothing is gone yet.
	if err := m.d.Sys.EndCgroup(runtime.UserName(app)); err != nil {
		return nil, m.gone(app, core.ActDeleteData, stepContainer, err)
	}
	if err := m.purge(ctx, app, core.ActDeleteData); err != nil {
		return nil, err
	}
	return emptyResult, nil
}

// purge takes data, row and user, in that order: a failure after the data
// leaves the row and the user, a failure after the row leaves a user with
// nothing, and neither is data without a row or a row without a user.
func (m *Manager) purge(ctx context.Context, app, act string) error {
	if err := m.d.Sys.DropData(ctx, app); err != nil {
		return m.gone(app, act, stepData, err)
	}
	if err := m.d.State.DeleteApp(ctx, app); err != nil && !errors.Is(err, dbapi.ErrNotFound) {
		return m.gone(app, act, stepRow, err)
	}
	if err := m.d.Sys.DropUser(ctx, app); err != nil {
		return m.gone(app, act, stepUser, err)
	}
	return nil
}

// removal is the wall in front of all three: the Manager wired, a signed task,
// and its parameters. keep is UninstallParams.KeepData and false for the other
// two.
func (m *Manager) removal(d access.Decision, act string) (app string, keep bool, err error) {
	if m == nil || m.d.State == nil || m.d.Engine == nil || m.d.Sys == nil || m.d.Now == nil {
		return "", false, ErrInternal
	}
	if d.Task == nil {
		return "", false, ErrForbidden
	}
	a, ok := core.Lookup(core.AppStore, core.ServiceController, act)
	if !ok {
		return "", false, ErrInternal
	}
	params, err := core.ParseParams(a, d.Task.Params)
	if err != nil {
		return "", false, errors.Join(ErrVerify, err)
	}
	switch p := params.(type) {
	case *core.AppParams:
		return p.App, false, nil
	case *core.UninstallParams:
		return p.App, p.KeepData, nil
	}
	return "", false, ErrInternal
}

// take holds the app (Deps.Guard), or answers ErrBusy while somebody else does.
func (m *Manager) take(app string) (func(), error) {
	if m.d.Guard == nil {
		return func() {}, nil
	}
	release, ok := m.d.Guard(app)
	if !ok {
		return nil, ErrBusy
	}
	return release, nil
}

// inactive writes the row as inactive, unless it says so already.
func (m *Manager) inactive(ctx context.Context, row dbapi.App) error {
	if !row.Active {
		return nil
	}
	row.Active, row.Updated = false, m.d.Now()
	return m.d.State.PutApp(ctx, row)
}

// hangup ends every channel still open to the app (Deps.Hangup).
func (m *Manager) hangup(app string) {
	if m.d.Hangup != nil {
		m.d.Hangup(app)
	}
}

// halt stops the container and then ends the cgroup of the app.
//
// Stop first, because it gives the services their grace to write out what
// they hold (runtime.StopGrace); the cgroup after it, because it ends what
// podman does not know of - the orphans of an earlier life of this
// controller (runtime.KillCgroup) - and takes the directory away.
//
// Where podman did not stop the app - a Stop that failed, a Running that
// could not answer (after a boot the runtime directory is gone and podman
// with it) - the cgroup gives the grace instead (U47): SIGTERM to its tasks
// and a wait of up to runtime.StopGrace (runtime.TermCgroup), and then the
// kill. None of it needs an answer of podman: the cgroup is a directory of
// this program. Before U47 a failed Stop was the answer and the cgroup was
// left alone, because a kill without grace can cost an app its data. With
// the grace over the cgroup that reason is gone, and a podman that hangs no
// longer leaves the processes of an app the admin took back running. Only an
// EndCgroup that fails - a task that survives cgroup.kill - stops the removal.
// The warning comes only where tasks were there: the cgroup after a boot is
// empty, and that is said by nobody.
//
// Known and not handled here: after a cgroup.kill podman's own record says
// running until its next stop, which fails (125, "conmon exited
// prematurely") and only then sets it to exited. So the rm of an uninstall
// right after this fails once, and so does the Stop of the next Activate; a
// second try goes through. Tasks that go on SIGTERM leave podman's record
// right. Measured on 07.12.2026 in WSL with podman 5.4.2.
func (m *Manager) halt(ctx context.Context, app string) error {
	name := runtime.UserName(app)
	running, err := m.d.Engine.Running(ctx, name)
	if err == nil && running {
		err = m.d.Engine.Stop(ctx, name)
	}
	if err != nil {
		if n, terr := m.d.Sys.TermCgroup(name); n > 0 || terr != nil {
			m.log().Warn("podman did not stop the app; its tasks got SIGTERM over its cgroup, and what stayed is killed",
				"app", app, "tasks", n, "reason", reasonFor(errors.Join(err, terr)))
		}
	}
	return m.d.Sys.EndCgroup(name)
}

// gone writes the one line of a removal that stopped, and hands the error back.
// Warn and not Error: nothing is taken back, and a repeat of the same task goes
// on from here.
func (m *Manager) gone(app, act string, at step, err error) error {
	m.log().Warn("an app was not taken back completely; the same task again goes on from here",
		"app", app, "action", act, "step", string(at), "reason", reasonFor(err))
	return err
}
