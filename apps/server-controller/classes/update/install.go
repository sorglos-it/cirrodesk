// Installing an update that lies ready, and taking it back.
//
// Stage (stage.go) put a file on this disk and wrote down what the signed
// release or catalogue said about it (state.Staged). This file is the step
// that makes that file the running program - and the step that undoes it.
//
// Two things decide the shape of everything below.
//
// The first is that the channel may carry NO user (core.WithoutUser on
// install). Then nothing of the request is signed, so nothing of the request
// decides: version and checksum are held against the row Stage wrote, a
// standing approval of the trust list has to cover the target, and the new
// version has to be newer than the installed one. With a signed task the
// params come out of the task; the same walls still run, because a task
// signed by an admin says what to install, not what the disk holds.
//
// The second is that the program on the disk must never be half changed. No
// step writes the name of a running program: the new programs are unpacked
// from the release archive to temporary names, each old program is LINKED to
// its .prev name, and each swap is one os.Rename over the existing name. So wherever a program was running, the
// name it runs under holds one COMPLETE program at every instant of an install
// and of a rollback - the old one or the new one - never a fragment. There is
// no state in which half of the install and half of the rollback hold, because
// there is only one line that changes which program runs and a rename is not
// divisible (TestInstallKeepsOneWholeProgramAtEveryStep).
//
// The one exception is the FIRST install of a part, where no program was
// running: until the rename there is nothing under that name, and if the new
// one does not come up there is nothing to go back to either. That case
// answers ErrNothing from the rollback and says so rather than claiming
// something was restored (TestInstallOfAFirstPartHasNothingToRollBackTo).
package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/access"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/install"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
)

var (
	// ErrNothing says no update lies ready for this target, or none that
	// could be taken back. It is not a refusal of the peer and not a broken
	// file: there is nothing to do. The caller is serve/update.go, wired by
	// serve.New, and the answer it gives is wire.CodeNotFound - held by a
	// case (serve/update_test.go, "nothing lies ready"). This said
	// wire.CodeVerify until 12.10.2026; the reason the code is the right one
	// stands at serve/update.go func code: nothing was refused, there is
	// simply no file lying ready for that target.
	ErrNothing = errors.New("update: nothing lies ready for this target")
	// ErrNeedsGrants says the new version needs rights the app was not
	// granted. It travels joined with ErrForbidden - the install does not
	// happen - and is a state of its own in the report, so the shell offers
	// the activation instead of an error (store.UpdateNeedsGrants).
	ErrNeedsGrants = errors.New("update: the new version needs rights this app was not granted")
	// ErrHealth says the program that was put in place did not come up: it
	// names another version than the one staged, or its service did not stay
	// running. It is the one error that triggers a rollback.
	ErrHealth = errors.New("update: the installed version did not come up")
)

// aliveDefault is how long the restarted service has to stay up before the
// install counts as done. The brief names 30 seconds; a case may set its own
// (Deps.Alive), so one case leaves it alone and holds its order of magnitude
// (TestInstallDefaultAliveIsThirtySeconds).
const aliveDefault = 30 * time.Second

// Services starts and watches the systemd units of the CirroDesk parts. It is an
// interface because none of it can run where this is written: systemctl needs
// root and a running systemd. Systemd is the one of operation.
type Services interface {
	Restart(ctx context.Context, unit string) error
	Running(ctx context.Context, unit string) (bool, error)
	// Invocation is the InvocationID of the unit: systemd gives every start
	// of a unit a new one, an automatic restart (Restart=on-failure)
	// included. Empty is an answer here and not an error; healthy refuses it.
	Invocation(ctx context.Context, unit string) (string, error)
}

// Systemd is the Services of operation: /usr/bin/systemctl with an argument
// list, never a shell (CLAUDE.md, "Programme ohne Shell starten"). NOT
// measured: the cases run against a stand-in, so these methods are written
// and compiled, not executed. What systemctl itself answers to the commands
// they run was measured by hand in a WSL with systemd 257 (healthy).
type Systemd struct {
	// Bin is systemctl; empty is /usr/bin/systemctl.
	Bin string
}

func (s Systemd) bin() string {
	if s.Bin != "" {
		return s.Bin
	}
	return "/usr/bin/systemctl"
}

// Restart restarts the unit.
func (s Systemd) Restart(ctx context.Context, unit string) error {
	return exec.CommandContext(ctx, s.bin(), "restart", unit).Run()
}

// Running asks systemctl whether the unit is active. Only the word "active"
// counts: systemctl says "activating" while a unit is coming up and "failed"
// after it died, and neither of those is a service that runs. is-active ends
// with code 3 for a unit that is not active, which is an answer and not a
// failure - so the text decides and the code only where there is no text.
func (s Systemd) Running(ctx context.Context, unit string) (bool, error) {
	out, err := exec.CommandContext(ctx, s.bin(), "is-active", unit).Output()
	if err != nil && len(out) == 0 {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "active", nil
}

// Invocation asks systemctl for the InvocationID of the unit. For a unit
// systemd does not know, show ends with code 0 and prints nothing (measured
// with systemd 257), so an empty answer is passed on as it is and the caller
// decides about it.
func (s Systemd) Invocation(ctx context.Context, unit string) (string, error) {
	out, err := exec.CommandContext(ctx, s.bin(), "show", "-p", "InvocationID", "--value", unit).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// VersionOf is the Deps.Health of operation: it runs the program itself with
// "-version" and gives the single line it prints. No shell, an argument list,
// and the output bounded - a program that was just put in place is the one
// thing of an install that may be broken, so nothing of what it says is
// believed beyond its first line.
//
// NOT measured: running a freshly installed cd program needs that program,
// which this machine does not have. The cases drive Deps.Health directly.
func VersionOf(ctx context.Context, file string) (string, error) {
	out, err := exec.CommandContext(ctx, file, "-version").Output()
	if err != nil {
		return "", err
	}
	// The first line, and at most as much of it as a version can be: a
	// program that prints a megabyte must not grow this string.
	line := out
	if i := bytes.IndexAny(line, "\r\n"); i >= 0 {
		line = line[:i]
	}
	if len(line) > maxVersionLine {
		line = line[:maxVersionLine]
	}
	return strings.TrimSpace(string(line)), nil
}

// maxVersionLine bounds what a program may say about its own version. A
// release version is at most 20 bytes (store.ValidVersion: three numbers of up
// to six digits), and this is well over it so that a program naming something
// longer is seen to name something else rather than being cut to fit.
const maxVersionLine = 64

// AppInstaller sets a staged app package up, the way an activation does, with
// the grants of the app cut down to the needs of the new version. It is an
// interface for the same reason install.System is one - containers, system
// users and encrypted directories need root - and for a second one: Needs has
// to answer BEFORE anything is changed, because an update whose needs the app
// was not granted is refused and not installed (store.UpdateNeedsGrants).
//
// Its operation half is *install.Manager (install/update.go): install.Accept
// cannot be used on a staged file - it reads a transfer header and the signed
// catalogue envelope, and staging keeps neither - so the unpacking half of an
// acceptance was named (install.unpackApp) and is walked by both. There is no
// second unpacker and no second copy of a checked value; why the other way,
// carrying the catalogue's ui hash and needs in state.Staged, was dropped is
// written where the decision is carried out (install/update.go).
type AppInstaller interface {
	// Needs reads the needs of the manifest in the staged package file. It
	// changes nothing on this machine.
	Needs(ctx context.Context, file string) ([]string, error)
	// Update sets the package up and writes the row of the app. It reads the
	// manifest again and refuses unless Needs names what it finds there, so
	// the grants held below answer for the container that is really built.
	Update(ctx context.Context, in install.AppUpdate) error
}

// knownParts is every CirroDesk part this file has a branch for. A part added to the
// contract without a branch here is caught by a case
// (TestInstallHandlesEveryCDPart), not by a server.
var knownParts = []string{trust.AutoWeb, trust.AutoAPI, trust.AutoController}

// unitOf is the systemd unit of a CirroDesk part, and false for a part that has
// none: cd-web is files under a document root, which Apache serves and which
// no unit owns.
func unitOf(target string) (string, bool) {
	switch target {
	case trust.AutoAPI:
		return config.ServiceAPI, true
	case trust.AutoController:
		return config.ServiceController, true
	default:
		return "", false
	}
}

// Install installs what lies ready for the target of this channel.
//
// The order, and every wall in it stands before anything on this machine is
// touched:
//
//	1 the dependencies and the params - of the signed task where one came, of
//	  the OPEN otherwise
//	2 the row Stage wrote; without one in state store.UpdateDownloaded nothing
//	  lies ready (ErrNothing)
//	3 version and checksum of the params against that row, EXACTLY, because
//	  the params of a channel without a user are not signed
//	4 without a user: a standing approval for target and signer, and a newer
//	  version (core.Unattended)
//	5 never backwards - also for a signed task (store.Newer)
//	6 an app: the key of its OWN store against the one that signed the staged
//	  file, and the needs of the new version among the grants of the
//	  activation
//	6b a CirroDesk part, in place of 6 - the two are the two branches of one
//	  fork: the roles of THIS server have to run that part (runs), so that
//	  nobody can tell an API server to become a web server
//	-- only now is anything on this machine changed -------------------------
//	7 the part is put in place and its service restarted, or the app is set
//	  up; a part that does not come up healthy is taken back (Rollback)
//	8 every stage reports store.UpdateReport
func (m *Manager) Install(ctx context.Context, d access.Decision) ([]byte, error) {
	if err := m.wired(); err != nil {
		return nil, err
	}
	p, err := m.installParams(d)
	if err != nil {
		// No report: a report has to name a target store.ParseUpdateReport
		// takes, and without the params there is none to name (stage.go).
		return nil, err
	}
	out, err := m.install(ctx, d, p)
	if err != nil {
		m.report(p.Target, p.Version, stateOf(err), message(err))
		return nil, err
	}
	return out, nil
}

// wired reports whether this Manager can install at all. It is the same answer
// for every call, because none of it can be brought about by a peer.
func (m *Manager) wired() error {
	if m == nil || m.d.State == nil || m.d.List == nil || m.d.Report == nil || m.d.Now == nil ||
		m.d.BinDir == "" || m.d.Services == nil || m.d.Health == nil || len(m.d.Roles) == 0 {
		return ErrInternal
	}
	return nil
}

// stateOf is the state the report carries for a failed install. A refused
// update is store.UpdateRejected; one the app may not have is
// store.UpdateNeedsGrants, a state of its own because nothing is wrong with
// the update; everything else failed on this machine.
func stateOf(err error) string {
	switch {
	case errors.Is(err, ErrNeedsGrants):
		return store.UpdateNeedsGrants
	// Before the three below, which this one travels joined with when a
	// rollback had nothing to go back to: the nearest wall is the one that
	// stopped the update, and a version that did not come up is a failure of
	// this machine and not a refusal.
	case errors.Is(err, ErrHealth), errors.Is(err, ErrDisk):
		return store.UpdateFailed
	case errors.Is(err, ErrVerify), errors.Is(err, ErrForbidden), errors.Is(err, ErrNothing):
		return store.UpdateRejected
	default:
		return store.UpdateFailed
	}
}

// installParams reads the params of this channel through the contract's own
// parser. With a task they are the task's, without one the OPEN's
// (access.Decision.Params); which of the two it was decides nothing here,
// because the row Stage wrote is held against them either way.
func (m *Manager) installParams(d access.Decision) (*core.InstallParams, error) {
	a, ok := core.Lookup(core.AppStore, core.ServiceController, core.ActInstall)
	if !ok {
		return nil, ErrInternal
	}
	// A decision for another action reaching this method is this program
	// wired wrong, not a peer's doing: the params below are read as this
	// action's, so they have to be this action's.
	if !d.Core || d.Action.App != a.App || d.Action.Service != a.Service || d.Action.Name != a.Name {
		return nil, ErrInternal
	}
	params, err := core.ParseParams(a, d.Params())
	if err != nil {
		return nil, errors.Join(ErrVerify, err)
	}
	p, ok := params.(*core.InstallParams)
	if !ok {
		return nil, ErrInternal
	}
	// trust.AutoSystem is task 21 (apt), not this call. It is refused here
	// and not left to fall through: for it p.Version and p.SHA256 are empty
	// (core.InstallParams.Validate), so every comparison below would compare
	// nothing with nothing.
	if p.Target == trust.AutoSystem {
		return nil, ErrForbidden
	}
	return p, nil
}

// install is Install without the report, so that every way out of it is
// reported in one place.
func (m *Manager) install(ctx context.Context, d access.Decision, p *core.InstallParams) ([]byte, error) {
	st, err := m.d.State.Staged(ctx, p.Target)
	switch {
	case err == nil:
	case errors.Is(err, dbapi.ErrNotFound):
		return nil, ErrNothing
	default:
		return nil, err
	}
	// The file has to be one that was checked and not yet installed: a row in
	// any other state names a file that is not ready to be installed, and a
	// row without a file names nothing at all.
	if st.State != store.UpdateDownloaded || st.File == "" {
		return nil, ErrNothing
	}
	// EXACTLY the staged version and checksum. This is the wall that makes an
	// install without a user safe at all: the params are not signed, the row
	// is what a verified signature produced.
	if p.Version != st.Version || !bytes.Equal(p.SHA256, st.SHA256) {
		return nil, ErrVerify
	}

	installed, err := m.installedVersion(ctx, p.Target)
	if err != nil {
		return nil, err
	}
	// Without a user: a standing approval for this target AND this signer,
	// and a newer version. Unattended sees neither the app's row nor the
	// catalogue, so its yes is the approval and the version alone.
	if d.User == "" && !core.Unattended(p, m.d.List, st.Signer, installed) {
		return nil, ErrForbidden
	}
	// Never backwards, and this line runs for a signed task as well: an admin
	// may sign anything, and an older program is not an update. It is a
	// second floor under Unattended for the channel without a user, and the
	// ONLY wall of its kind for the channel with a task
	// (TestInstallNeverGoesBackwards names which of the two answers).
	//
	// An empty installed version means nothing of this part is installed at
	// all, and then every version is newer. store.Newer does NOT say that -
	// it answers false for a version that is no version, and "" is none - so
	// the case is guarded here. core.Unattended makes the same comparison
	// with store.Newer and therefore refuses an install without a user when
	// the installed version is unknown. That is intended (decided 15.11.2026):
	// were "" older, a lost record - a reset database - would let any older
	// signed version in without a human.
	if installed != "" && !store.Newer(st.Version, installed) {
		return nil, errors.Join(ErrForbidden, store.ErrRollback)
	}

	if slices.Contains(knownParts, p.Target) {
		if !m.runs(p.Target) {
			return nil, ErrForbidden
		}
		return emptyResult, m.installPart(ctx, p.Target, st)
	}
	return emptyResult, m.installApp(ctx, st)
}

// runs reports whether a CirroDesk part belongs on THIS server, out of the roles
// this server carries (Deps.Roles, config.Controller.Roles).
//
// tunnel.Components is the mapping, and it is the one the API's rollout picks
// its nodes with as well (apps/server-api/classes/updates/rollout.go,
// nodesFor). So this is not a second table that could drift from the sending
// side: there is one function, and both sides ask it. What the roles of this
// server are is likewise held in one place - the configuration - and carried,
// not re-derived.
//
// It is asked only for the three parts of knownParts, because only those are
// installed here as programs. An app is not asked, and does not go unchecked
// either: an app that wants containers is refused against the same roles
// where its container is built (install/activate.go and install/update.go,
// tunnel.RoleServices) - and install/update.go is in the path this file takes
// (installApp -> Apps.Update).
//
// NOT covered, and named rather than claimed: the role of a server with
// RoleDB. The API lays the cd-api FILE ready on such a node so that it can
// play the migrations in, and laying ready is Stage - this wall sits at the
// install and does not touch that.
func (m *Manager) runs(part string) bool {
	return slices.Contains(tunnel.Components(m.d.Roles), part)
}

// installedVersion is the version of the target running on this server: out of
// the parts this controller wrote down (state.Store.Components) for a CirroDesk
// part, out of the row of the app otherwise. An empty answer means nothing of
// it is installed, and store.Newer takes every version as newer than "".
func (m *Manager) installedVersion(ctx context.Context, target string) (string, error) {
	if cdPart(target) {
		parts, err := m.components(ctx)
		if err != nil {
			return "", err
		}
		if v := parts[target]; v != "" {
			return v, nil
		}
		if target == trust.AutoWeb {
			return m.webVersion(), nil
		}
		// Nothing written down yet, and that is every part ulh put in place:
		// only a successful install here writes the list. The program that
		// runs knows its version, so it is asked - otherwise "" would make an
		// unattended round refuse every node (S8) or, read as "older", let it
		// put an older program over a newer one. A program that is not there
		// or does not answer leaves "", and then a human decides.
		if v, err := m.d.Health(ctx, m.partFile(target)); err == nil {
			return v, nil
		}
		return "", nil
	}
	a, err := m.d.State.App(ctx, target)
	switch {
	case err == nil:
		return a.Version, nil
	case errors.Is(err, dbapi.ErrNotFound):
		// An update is an update of something; an app this controller does
		// not run is not installed by this call - the same answer Stage
		// gives for one.
		return "", ErrForbidden
	default:
		return "", err
	}
}

// webVersion is the version the tree under WebRoot names in its VERSION file,
// which cd-store packs under ui/ and unpack strips to WebRoot/VERSION. A file
// that is missing, too long or no version is "" - unknown, and then a human
// decides.
func (m *Manager) webVersion() string {
	if m.d.WebRoot == "" {
		return ""
	}
	f, err := os.Open(m.d.WebRoot + "/VERSION")
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 65))
	if err != nil || len(b) > 64 {
		return ""
	}
	v := strings.TrimSpace(string(b))
	if !store.ValidVersion(v) {
		return ""
	}
	return v
}

// components are the installed CirroDesk parts, with nothing written yet answered as
// an empty list rather than as an error.
func (m *Manager) components(ctx context.Context) (map[string]string, error) {
	parts, err := m.d.State.Components(ctx)
	switch {
	case err == nil:
		if parts == nil {
			parts = map[string]string{}
		}
		return parts, nil
	case errors.Is(err, dbapi.ErrNotFound):
		return map[string]string{}, nil
	default:
		return nil, err
	}
}

// installApp checks what only this controller knows about the app - the store
// it was activated from and the rights it was granted - and then hands the
// staged file to the installer.
func (m *Manager) installApp(ctx context.Context, st state.Staged) error {
	if m.d.Apps == nil {
		return ErrInternal
	}
	a, err := m.d.State.App(ctx, st.Target)
	if err != nil {
		// Not found was answered above (installedVersion), so anything here
		// is this server's own trouble.
		return err
	}
	// The store comes out of this controller's OWN row of the app, and the
	// key of that store has to be the one whose signature the staged file was
	// accepted under. Stage held the row against the header of the transfer;
	// this holds it against the signature that was actually verified, so a
	// file signed by another store's key is refused here even though it was
	// staged - which is what happens when the trust list changes between the
	// two calls.
	if a.Store == "" {
		return ErrVerify
	}
	i := slices.IndexFunc(m.d.List.Stores, func(s trust.Store) bool { return s.ID == a.Store })
	if i < 0 || len(st.Signer) == 0 || !bytes.Equal(m.d.List.Stores[i].Key, st.Signer) {
		return ErrVerify
	}
	needs, err := m.d.Apps.Needs(ctx, st.File)
	if err != nil {
		return err
	}
	// The grants are the ones this controller wrote into its own database
	// when the app was activated, never a value an API sends it: an API that
	// has been taken over can then not widen what an app may do
	// (store.Granted).
	if !store.Granted(needs, a.Grants) {
		return errors.Join(ErrForbidden, ErrNeedsGrants)
	}
	m.report(st.Target, st.Version, store.UpdateInstalling, "")
	if err := m.d.Apps.Update(ctx, install.AppUpdate{App: st.Target, Version: st.Version,
		SHA256: st.SHA256, File: st.File, Needs: needs}); err != nil {
		return err
	}
	if err := m.mark(ctx, st, store.UpdateInstalled); err != nil {
		return err
	}
	m.report(st.Target, st.Version, store.UpdateInstalled, "")
	return nil
}

// report sends one stage of an update to the API.
func (m *Manager) report(target, version, st, msg string) {
	m.d.Report.Update(store.UpdateReport{Target: target, Version: version, State: st, Message: msg})
}

// mark writes the state of the staged row. It is the one thing about an
// install that survives a restart of this program, and that is what it is
// for: a controller that restarts into its own new version finds
// store.UpdateInstalling here and knows it has to confirm or take back
// (Resume).
func (m *Manager) mark(ctx context.Context, st state.Staged, s string) error {
	st.State = s
	st.Time = m.d.Now()
	return m.d.State.PutStaged(ctx, st)
}

// partFile is where a CirroDesk part runs from.
func (m *Manager) partFile(target string) string { return m.d.BinDir + "/" + target }

// alive is how long the service has to stay up after the restart.
func (m *Manager) alive() time.Duration {
	if m.d.Alive > 0 {
		return m.d.Alive
	}
	return aliveDefault
}

// installedFiles are the programs of a part's release archive that this
// controller puts in place, the part's own program first: that one has the
// unit and answers the health check. cd-db rides in the cd-api archive for the
// database nodes, which ulh serves (S9); it is not installed here, because
// tunnel.Components gives the role db no part to run.
func installedFiles(target string) []string {
	switch target {
	case trust.AutoAPI:
		return []string{"cd-api", "cd-store"}
	case trust.AutoController:
		return []string{"cd-controller"}
	default:
		return nil
	}
}

// installPart puts a CirroDesk part in place and makes sure it came up.
//
// The staged file is the part's release archive (store.WalkRelease). The
// steps that touch the disk are in this order on purpose:
//
//	a every program of the archive is unpacked to a TEMPORARY name under
//	  BinDir - never the name of a program, so nothing can start a file that
//	  is still being written, and under BinDir and not StageDir because the
//	  swap below has to be a rename inside one directory and the two need not
//	  be one filesystem
//	b each old program is LINKED to <file>.prev - a link and not a move, so
//	  the name that runs never stops existing
//	c one os.Rename per program of its temporary name over <file>; for each
//	  name the whole of the change, and not divisible
//
// Then the service is restarted, the new program is asked for its version, and
// it has to be running still after Alive. Anything that fails from (c) on is
// taken back by Rollback, every program of the part; anything that fails
// before it changed nothing.
func (m *Manager) installPart(ctx context.Context, target string, st state.Staged) error {
	if target == trust.AutoWeb {
		return m.installWeb(ctx, st)
	}
	unit, ok := unitOf(target)
	if !ok {
		// A part of knownParts without a branch here. It cannot be reached
		// from outside - the contract knows three parts and all three have
		// one - and a case holds that (TestInstallHandlesEveryCDPart).
		return ErrInternal
	}
	if err := os.MkdirAll(m.d.BinDir, 0o755); err != nil {
		return asDisk(err)
	}
	tmps, err := unpackPart(st.File, target, m.d.BinDir, st.SHA256)
	if err != nil {
		return err
	}
	names := installedFiles(target)
	swapped := 0
	defer func() {
		// What was not renamed into place is a temporary file, and so is a
		// program of the archive this server does not install (cd-db).
		for _, n := range names[swapped:] {
			os.Remove(tmps[n])
		}
		for n, p := range tmps {
			if !slices.Contains(names, n) {
				os.Remove(p)
			}
		}
	}()
	for _, n := range names {
		file := m.partFile(n)
		// A .prev of an earlier install is not a second chance, it is the
		// wrong program: the one to go back to is the one that runs now.
		if err := os.Remove(file + ".prev"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return asDisk(err)
		}
		// Not found is the first install of this program on this server:
		// there is nothing to go back to, and that is no error. A failure
		// after the swap then answers ErrNothing from Rollback, which is
		// reported as it is - nothing is claimed to have been restored.
		if err := os.Link(file, file+".prev"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return asDisk(err)
		}
	}

	// Before the swap, because a controller that installs ITSELF does not
	// come back into this call: the marker and the report have to be out
	// first, and the marker is what Resume reads on the next start.
	if err := m.mark(ctx, st, store.UpdateInstalling); err != nil {
		return err
	}
	m.report(target, st.Version, store.UpdateInstalling, "")

	for _, n := range names {
		// 0700 while it lay unpacked (unpackPart); now it is started by its unit.
		err := os.Chmod(tmps[n], 0o755)
		if err == nil {
			err = os.Rename(tmps[n], m.partFile(n))
		}
		if err != nil {
			if swapped == 0 {
				return asDisk(err)
			}
			// Part of the part is new: back to the old programs, all of
			// them, rather than a cd-api beside the cd-store of another
			// release.
			return m.rolledBack(ctx, target, st, asDisk(err))
		}
		swapped++
	}

	if target == trust.AutoController {
		// This program is the one being replaced. The restart does not return
		// here and nothing after it would run; whether the new version is
		// good is decided by Resume on the next start, out of the marker
		// written above. A restart that FAILS does return, and then the old
		// program is still the one running - so it is taken back at once.
		if err := m.d.Services.Restart(ctx, unit); err != nil {
			return m.rolledBack(ctx, target, st, err)
		}
		return nil
	}
	if err := m.healthy(ctx, target, unit, st.Version); err != nil {
		return m.rolledBack(ctx, target, st, err)
	}
	return m.confirm(ctx, target, st)
}

// healthy restarts the unit and makes sure the new program is the one that
// answers: it has to name the staged version, and the service has to be up
// still after Alive - in the same start of the unit as right after the
// restart. A version the program does not confirm is not this update,
// whatever the file is called.
//
// "active" after Alive alone is not enough. The units run with
// Restart=on-failure and RestartSec=5, and a program that dies after a
// moment is "active" again for a while after every automatic restart:
// measured with systemd 257, a unit dying after 0.3 s gave 12 of 150 samples
// "active" over 15 s. So one sample confirmed a crash loop that often. Every
// start gets a new InvocationID (4 IDs in the same run, every one of them
// seen while "active"), so an ID that changed during Alive is a restart that
// nobody here asked for. An ID that cannot be read, or is empty, proves
// nothing and counts as not healthy.
func (m *Manager) healthy(ctx context.Context, target, unit, version string) error {
	if err := m.d.Services.Restart(ctx, unit); err != nil {
		return errors.Join(ErrHealth, err)
	}
	before, err := m.invocation(ctx, unit)
	if err != nil {
		return err
	}
	got, err := m.d.Health(ctx, m.partFile(target))
	if err != nil {
		return errors.Join(ErrHealth, err)
	}
	if got != version {
		return ErrHealth
	}
	m.sleep(m.alive())
	running, err := m.d.Services.Running(ctx, unit)
	if err != nil {
		return errors.Join(ErrHealth, err)
	}
	if !running {
		return ErrHealth
	}
	after, err := m.invocation(ctx, unit)
	if err != nil {
		return err
	}
	if after != before {
		return errors.Join(ErrHealth, errRestarted)
	}
	return nil
}

// errRestarted says the unit was started again by systemd during Alive.
var errRestarted = errors.New("update: the unit was restarted while it had to stay up")

// errNoInvocation says systemctl named no InvocationID for the unit.
var errNoInvocation = errors.New("update: systemd names no invocation of the unit")

// invocation is the InvocationID of the unit, or ErrHealth when there is none
// to compare.
func (m *Manager) invocation(ctx context.Context, unit string) (string, error) {
	id, err := m.d.Services.Invocation(ctx, unit)
	if err != nil {
		return "", errors.Join(ErrHealth, err)
	}
	if !validInvocation(id) {
		return "", errors.Join(ErrHealth, errNoInvocation)
	}
	return id, nil
}

// validInvocation holds the form systemctl prints an InvocationID in: an
// sd_id128, 32 lowercase hex digits (measured with systemd 257). Anything
// else - nothing, several lines, an error text on stdout, a cut ID - is no
// ID, and the same one of it before and after Alive would prove nothing.
func validInvocation(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// sleep waits. Deps.Sleep lets a case run without the wait; nil is the real
// clock. The one case that leaves Deps.Alive alone holds the default
// (TestInstallDefaultAliveIsThirtySeconds), so the value nothing overrides is
// not the one value nothing checks.
func (m *Manager) sleep(d time.Duration) {
	if m.d.Sleep != nil {
		m.d.Sleep(d)
		return
	}
	time.Sleep(d)
}

// confirm writes down that this part now runs in this version and reports it.
func (m *Manager) confirm(ctx context.Context, target string, st state.Staged) error {
	if err := m.putComponent(ctx, target, st.Version); err != nil {
		return err
	}
	if err := m.mark(ctx, st, store.UpdateInstalled); err != nil {
		return err
	}
	m.report(target, st.Version, store.UpdateInstalled, "")
	return nil
}

// rolledBack takes the install back and keeps the reason: a rollback that
// works is still a failed update, so the caller sees the error of the install,
// and the report of the rollback says store.UpdateRolledBack.
func (m *Manager) rolledBack(ctx context.Context, target string, st state.Staged, cause error) error {
	if err := m.Rollback(ctx, target); err != nil {
		// Both went wrong, and that is the state an admin has to hear about:
		// the new program is in place and did not come up. ErrNothing among
		// them says there was no previous program to go back to - the first
		// install of this part - and that is reported as it is rather than
		// swallowed.
		return errors.Join(cause, err)
	}
	// A failure here loses only the marker, and the error of the install is
	// the one that matters: the program that runs is the old one again, which
	// is what the row would have said.
	_ = m.mark(ctx, st, store.UpdateRolledBack)
	return cause
}

// Rollback puts the program that ran before target's update back and starts
// its service again.
//
// It is the same single rename the install is: <file>.prev over <file>. So
// there is no instant at which half of the install and half of the rollback
// hold - before the rename the new program is in place, after it the old one
// is, and in between there is one indivisible step.
//
// Without a .prev there is nothing to go back to and ErrNothing says so. That
// is the honest answer for the first install of a part and for a second
// rollback: the one program to go back to is the one that ran, and after a
// rollback that is the one in place.
func (m *Manager) Rollback(ctx context.Context, target string) error {
	if err := m.wired(); err != nil {
		return err
	}
	if !slices.Contains(knownParts, target) {
		// An app is not a file this call swaps: its container, its user and
		// its data are set up by the installer, and taking that back is that
		// installer's own undo (install.setUp).
		return ErrForbidden
	}
	if target == trust.AutoWeb {
		return m.rollbackWeb(ctx)
	}
	unit, ok := unitOf(target)
	if !ok {
		return ErrInternal
	}
	file := m.partFile(target)
	if _, err := os.Lstat(file + ".prev"); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNothing
		}
		return asDisk(err)
	}
	// The part's own program has a .prev, so this is no first install. A
	// program of the part without one was new with the update, and going
	// back takes it away again.
	// One program that will not go back does not stop the others, so as much
	// of the old release as can be is back. If cd-api itself fails, the new
	// cd-api stays beside the old cd-store. That does no harm as long as
	// nothing starts them: there is no restart on a failure, and the running
	// cd-api is the one already in memory. The first failure is the one
	// reported.
	var first error
	for _, n := range installedFiles(target) {
		f := m.partFile(n)
		err := os.Rename(f+".prev", f)
		if errors.Is(err, fs.ErrNotExist) && n != target {
			err = os.Remove(f)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) && first == nil {
			first = err
		}
	}
	if first != nil {
		return asDisk(first)
	}
	if err := m.d.Services.Restart(ctx, unit); err != nil {
		return err
	}
	// The version of the program that is back, asked of the program itself
	// and not read off any row: what runs is what answers.
	version, err := m.d.Health(ctx, file)
	if err != nil {
		return err
	}
	if err := m.putComponent(ctx, target, version); err != nil {
		return err
	}
	m.report(target, version, store.UpdateRolledBack,
		"Zurückgenommen: Die neue Fassung startete nicht, die vorige läuft wieder.")
	return nil
}

// putComponent writes one part's installed version, or takes it out of the
// list when the program names none: a version that is no release version is
// not kept (state.validComponents), and a part whose version is unknown must
// not keep the one of the update that failed.
func (m *Manager) putComponent(ctx context.Context, target, version string) error {
	parts, err := m.components(ctx)
	if err != nil {
		return err
	}
	if store.ValidVersion(version) {
		parts[target] = version
	} else {
		delete(parts, target)
	}
	return m.d.State.PutComponents(ctx, parts)
}

// Resume decides an install that a restart of this program interrupted. It is
// MEANT to run at every start of the controller, before anything else uses the
// updater - and nothing calls it yet, because no main.go wires these packages
// up (docs/STAND.md: api task 24). So what is measured here is what Resume
// does when it is called, not that it is.
//
// The marker is the whole of it: a row of this part in store.UpdateInstalling
// means the program that wrote it restarted itself into the new version and
// never got to confirm. If the program now running names that version, it came
// up and the install is confirmed. If it names another, the update is taken
// back.
func (m *Manager) Resume(ctx context.Context) error {
	if err := m.wired(); err != nil {
		return err
	}
	st, err := m.d.State.Staged(ctx, trust.AutoController)
	switch {
	case err == nil:
	case errors.Is(err, dbapi.ErrNotFound):
		return nil
	default:
		return err
	}
	if st.State != store.UpdateInstalling {
		return nil
	}
	got, err := m.d.Health(ctx, m.partFile(trust.AutoController))
	if err != nil {
		return err
	}
	if got == st.Version {
		return m.confirm(ctx, trust.AutoController, st)
	}
	// ErrNothing here means the update was the first install of this part, so
	// there is no earlier program: the marker is still set to rolled back,
	// because this version is not confirmed and must not be tried again.
	if err := m.Rollback(ctx, trust.AutoController); err != nil && !errors.Is(err, ErrNothing) {
		return err
	}
	if err := m.mark(ctx, st, store.UpdateRolledBack); err != nil {
		return err
	}
	m.report(trust.AutoController, st.Version, store.UpdateRolledBack,
		"Zurückgenommen: Nach dem Neustart lief die neue Fassung nicht.")
	return nil
}

// installWeb unpacks the web interface into config.WebRoot and keeps the stand
// before it as <WebRoot>.prev.
//
// Unlike a part this is a directory, and two directories cannot be swapped by
// one rename. So there IS an instant in which WebRoot does not exist, between
// the two renames below, and a request in that instant is answered with 404.
// That gap is measured and named here rather than claimed away; it cannot be
// closed without a symbolic link, which this installation does not use. What
// cannot happen is a WebRoot holding half of each stand: the new one is
// unpacked beside it in full and then moved as a whole
// (TestInstallWebMovesAWholeTreeOrNone).
func (m *Manager) installWeb(ctx context.Context, st state.Staged) error {
	if m.d.WebRoot == "" {
		return ErrInternal
	}
	next := m.d.WebRoot + ".next"
	prev := m.d.WebRoot + ".prev"
	if err := os.RemoveAll(next); err != nil {
		return asDisk(err)
	}
	if err := m.unpack(st.File, next); err != nil {
		os.RemoveAll(next)
		return err
	}
	if err := m.mark(ctx, st, store.UpdateInstalling); err != nil {
		os.RemoveAll(next)
		return err
	}
	m.report(trust.AutoWeb, st.Version, store.UpdateInstalling, "")
	if err := os.RemoveAll(prev); err != nil {
		return asDisk(err)
	}
	if err := os.Rename(m.d.WebRoot, prev); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return asDisk(err)
	}
	if err := os.Rename(next, m.d.WebRoot); err != nil {
		// The document root is gone and the new one did not get there. The
		// stand before it is whole under .prev, so it goes back at once
		// rather than being left for an admin to find.
		_ = os.Rename(prev, m.d.WebRoot)
		return asDisk(err)
	}
	return m.confirm(ctx, trust.AutoWeb, st)
}

// rollbackWeb puts the stand before the last web update back. The same gap as
// in installWeb applies and for the same reason.
func (m *Manager) rollbackWeb(ctx context.Context) error {
	if m.d.WebRoot == "" {
		return ErrInternal
	}
	prev := m.d.WebRoot + ".prev"
	if _, err := os.Lstat(prev); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNothing
		}
		return asDisk(err)
	}
	gone := m.d.WebRoot + ".gone"
	if err := os.RemoveAll(gone); err != nil {
		return asDisk(err)
	}
	if err := os.Rename(m.d.WebRoot, gone); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return asDisk(err)
	}
	if err := os.Rename(prev, m.d.WebRoot); err != nil {
		_ = os.Rename(gone, m.d.WebRoot)
		return asDisk(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		return asDisk(err)
	}
	// Which version lies there now is not known: the stand before the update
	// is a directory of files and names no version anywhere this call reads.
	// So the part is taken out of the list rather than given a version that
	// was guessed.
	if err := m.putComponent(ctx, trust.AutoWeb, ""); err != nil {
		return err
	}
	m.report(trust.AutoWeb, "", store.UpdateRolledBack,
		"Zurückgenommen: Der vorige Stand des Webinterface liegt wieder.")
	return nil
}

// unpack writes the files of a web release into dir. The rules of package
// store hold: no absolute path, no "..", no link, no sparse file and bounded
// sizes - store.WalkUI is that check, and nothing here repeats it.
//
// BLOCKED, and the report of task 20 says it too: NOTHING in shared/ says what
// a release file of cd-web is. config.WebRoot is named in no other file of
// this repo, and the only safe unpack the contract offers for a surface is
// store.WalkUI, whose names have to be rooted at "ui/" (store.uiName). So this
// build takes a cd-web release file to be such a tar and strips that one
// prefix. If the release of cd-web is to be a plain tar instead, shared/
// needs the function that unpacks one safely - this package must not grow a
// second unpacker of its own (CLAUDE.md).
func (m *Manager) unpack(file, dir string) error {
	f, err := os.Open(file)
	if err != nil {
		return asDisk(err)
	}
	defer f.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return asDisk(err)
	}
	// A failure of the disk and a refused archive must not get the same
	// answer, and store.WalkUI gives one error for both: so the disk's own
	// error is kept here and decides.
	var diskErr error
	if err := store.WalkUI(f, func(e store.PackFile, body io.Reader) error {
		// The path came through store.WalkUI, so it is rooted at "ui/", is
		// relative and has no step upwards; the prefix is what the document
		// root replaces. It is joined with slashes only, so nothing of a
		// platform's own spelling gets in.
		rel, ok := strings.CutPrefix(e.Path, "ui/")
		if !ok || rel == "" {
			// store.WalkUI hands out nothing else, so this is unreachable
			// from outside; it is here because the line above depends on it.
			return store.ErrPackage
		}
		path := dir + "/" + rel
		if i := strings.LastIndexByte(rel, '/'); i > 0 {
			if err := os.MkdirAll(dir+"/"+rel[:i], 0o755); err != nil {
				diskErr = err
				return err
			}
		}
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			diskErr = err
			return err
		}
		if _, err := io.Copy(out, body); err != nil {
			out.Close()
			diskErr = err
			return err
		}
		if err := out.Close(); err != nil {
			diskErr = err
			return err
		}
		return nil
	}); err != nil {
		if diskErr != nil {
			return asDisk(diskErr)
		}
		// The archive is not the one that was signed, or is no archive.
		return errors.Join(ErrVerify, err)
	}
	return nil
}

// fileWriter keeps the file's own write error apart from the archive's read
// error; io.Copy gives back either, and only the first is a disk failure.
type fileWriter struct {
	f   *os.File
	err error
}

func (w *fileWriter) Write(p []byte) (int, error) {
	n, err := w.f.Write(p)
	if err != nil {
		w.err = err
	}
	return n, err
}

// unpackPart unpacks the staged release archive of part (store.WalkRelease)
// into dir, every program under a temporary name "unpack-*" of its own, mode
// 0600 until the sum has passed and 0700 after, and returns the program names
// with their paths. Temporary and never
// the name of a program, for the same reason a staged file gets its name by a
// rename (stage.go): nothing may be able to start a file that is still being
// written. On any error nothing of it is left in dir.
//
// sum is the SHA-256 of the whole release file as the stage checked it
// (state.Staged.SHA256). It is computed in the SAME reading that unpacks, up
// to the last byte behind the tar's end blocks, so the file cannot change
// between a check and the unpack.
//
// It is the one unpacker of a program part on this server: install takes the
// programs it puts in place out of it, and the migrations of the role db run
// cd-api out of it as well.
func unpackPart(file, part, dir string, sum []byte) (map[string]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, asDisk(err)
	}
	defer f.Close()
	return unpackFrom(f, part, dir, sum)
}

// fileReader keeps the release file's own read error, as fileWriter keeps the
// write error: the tar reader turns it into a refused archive and the read
// behind the end blocks did not, so one EIO got two answers.
type fileReader struct {
	r   io.Reader
	err error
}

func (fr *fileReader) Read(p []byte) (int, error) {
	n, err := fr.r.Read(p)
	if err != nil && err != io.EOF {
		fr.err = err
	}
	return n, err
}

// unpackFrom is unpackPart on the opened release file src.
func unpackFrom(src io.Reader, part, dir string, sum []byte) (map[string]string, error) {
	fr := &fileReader{r: src}
	h := sha256.New()
	r := io.TeeReader(fr, h)
	out := map[string]string{}
	// A failure of the disk and a refused archive must not get the same
	// answer; the disk's own error is kept and decides (as in unpack).
	var diskErr error
	err := store.WalkRelease(r, part, func(name string, _ int64, body io.Reader) error {
		w, err := os.CreateTemp(dir, "unpack-")
		if err != nil {
			diskErr = err
			return err
		}
		out[name] = w.Name()
		fw := &fileWriter{f: w}
		if _, err := io.Copy(fw, body); err != nil {
			w.Close()
			// A short archive fails the read, not the disk: that is ErrVerify.
			diskErr = fw.err
			return err
		}
		// Still 0600 from CreateTemp: nothing is executable before the sum
		// over the whole file has passed.
		if err := w.Close(); err != nil {
			diskErr = err
			return err
		}
		return nil
	})
	if err == nil {
		// The tar reader stops at the end blocks; what lies behind is part of
		// the file the checksum covers.
		if _, err = io.Copy(io.Discard, r); err == nil && (len(sum) == 0 || !bytes.Equal(h.Sum(nil), sum)) {
			err = ErrVerify
		}
	}
	if err == nil {
		// Root runs it from here (the migrations); nobody else needs to.
		for _, p := range out {
			if err = os.Chmod(p, 0o700); err != nil {
				diskErr = err
				break
			}
		}
	}
	// A read error of the file is the disk's, wherever in the file it came.
	if diskErr == nil {
		diskErr = fr.err
	}
	if err != nil {
		for _, p := range out {
			os.Remove(p)
		}
		if diskErr != nil {
			return nil, asDisk(diskErr)
		}
		// The archive is not the one that was signed, or is no archive.
		return nil, errors.Join(ErrVerify, err)
	}
	return out, nil
}
