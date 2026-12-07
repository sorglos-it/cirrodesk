// What this controller does about a licence while it runs: an app whose
// licence ran out past its grace is stopped, and an app whose licence was
// renewed is started again. Restore (restore.go) does the same at the start;
// this is the half for the time between two starts.

package node

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/install"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// LicenseEvery is how often a round looks at the licences of the apps. A
// licence runs out on a day and has a grace of days (store.License.State), so
// a quarter of an hour late costs nobody anything, and a round asks the
// engine about every app whose licence ran out.
const LicenseEvery = 15 * time.Minute

// Licenses is the licence round of a running controller, and the set of
// apps waiting to be started again (Want).
//
// A round decides with the same function Restore asks (Licensed, which is
// license.Allowed in operation), so an app is off after a round exactly when
// a restart of this controller would have left it off. The one difference is
// "could not be read": Restore leaves such an app off because nothing says it
// may run, but a round leaves a RUNNING one running, because nothing says it
// may not, and stopping a paid app over a database hiccup is the worse
// mistake. The round says so in one line per app and round and looks again
// at the next.
//
// The licence is asked twice on the way to a stop: once without the guard,
// to find the apps at all, and once under it, after the row was read again.
// The first is cheap and the second is the one that counts - an activation
// or a renewal may have come in between.
type Licenses struct {
	State  *state.Store
	Engine runtime.Engine
	// Licensed is the function of Restore (RestoreConfig.Licensed).
	Licensed func(ctx context.Context, a dbapi.App) (bool, error)
	// Guard is the one lock per app (appGuard). A stop or start that finds
	// it held waits for the next round.
	Guard func(app string) (func(), bool)
	// Hangup ends every channel open to an app with E_LICENSE
	// (serve.Server.EndUnlicensed). nil: no channel is ended here, and a
	// channel to a stopped container ends with its container.
	Hangup func(app string)
	// EndCgroup ends what is left in the cgroup of a container after its
	// stop. nil: install.Host.EndCgroup, which the removals use.
	EndCgroup func(name string) error
	// Start brings an app up the way Restore does (RestoreConfig.one):
	// unlock, recover, start, start action, writing to log. It answers
	// whether the container runs at the end.
	Start func(ctx context.Context, log *slog.Logger, a dbapi.App) bool
	// Every is the beat of the rounds. 0: LicenseEvery.
	Every time.Duration
	Log   *slog.Logger // nil: slog.Default()

	mu sync.Mutex
	// wish is the apps whose licence turned from "may not" into "may" and
	// which are not started yet. A set and not a buffered channel: a renewal
	// that found a full buffer would be lost, and a paid app stayed off
	// until the next restart.
	wish map[string]bool
	// stopped is the apps a round of this process stopped. Relist hands them
	// to wish again when the trust list changes, because a licence that did
	// not verify against the old list may against the new one.
	stopped map[string]bool
	signal  chan struct{}
	// next is where the next round starts, see Round. Only the goroutine of
	// Run, or a case calling Round, touches it, never two at once.
	next int
}

// Want asks for app to be started, if it is active, may run and is not
// running. It does nothing slow (serve.Deps.Relicensed): the start happens in
// the goroutine of Run.
func (l *Licenses) Want(app string) {
	l.mu.Lock()
	if l.wish == nil {
		l.wish = map[string]bool{}
	}
	l.wish[app] = true
	l.mu.Unlock()
	l.poke()
}

// Relist hands every app a round of this process stopped back to Want. It is
// meant for serve.Deps.TrustChanged and does nothing slow either.
func (l *Licenses) Relist() {
	l.mu.Lock()
	for app := range l.stopped {
		if l.wish == nil {
			l.wish = map[string]bool{}
		}
		l.wish[app] = true
	}
	n := len(l.stopped)
	l.mu.Unlock()
	if n > 0 {
		l.poke()
	}
}

func (l *Licenses) poke() {
	select {
	case l.sig() <- struct{}{}:
	default:
	}
}

func (l *Licenses) sig() chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.signal == nil {
		l.signal = make(chan struct{}, 1)
	}
	return l.signal
}

// Run turns rounds until ctx ends: a round and the open wishes every Every,
// the open wishes alone whenever Want or Relist was called.
func (l *Licenses) Run(ctx context.Context) {
	every := l.Every
	if every <= 0 {
		every = LicenseEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	sig := l.sig()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			l.Round(ctx)
			l.Serve(ctx)
		case <-sig:
			l.Serve(ctx)
		}
	}
}

// Round stops the apps whose licence ran out past its grace.
//
// A node may hold more apps than tunnel.MaxStatusApps (store.MaxApps is far
// above it), and a round looks at no more than that: an app whose licence ran
// out costs a question to the engine every round. So every round starts where
// the last one stopped, and every app gets its turn within a few rounds.
func (l *Licenses) Round(ctx context.Context) {
	apps, err := l.State.Apps(ctx)
	if err != nil {
		l.log().Warn("the licence round could not read the apps of this server", "err", err)
		return
	}
	n := len(apps)
	if n == 0 {
		return
	}
	start := l.next % n
	take := min(n, tunnel.MaxStatusApps)
	l.next = (start + take) % n
	for i := range take {
		if ctx.Err() != nil {
			return
		}
		a := apps[(start+i)%n]
		if !runs(a) {
			continue
		}
		ok, err := l.Licensed(ctx, a)
		if err != nil {
			l.log().Warn("the licence of an app could not be read, it is left as it is", "app", a.ID, "err", err)
			continue
		}
		if !ok {
			l.stop(ctx, a.ID)
		}
	}
}

// runs is whether a row is an app this controller runs a container for, as
// Restore picks them.
func runs(a dbapi.App) bool {
	return !wire.CoreApp(a.ID) && a.Version != "" && a.Active
}

// stop stops one app under its guard, after looking at its row and its
// licence again. A guard that is held leaves it for the next round. The row
// stays active and the data stay where and as they are: a renewal starts the
// app again (Serve), and so would a restart once the licence is valid.
func (l *Licenses) stop(ctx context.Context, app string) {
	release, ok := l.Guard(app)
	if !ok {
		return
	}
	defer release()
	a, err := l.State.App(ctx, app)
	if err != nil || !runs(a) {
		return
	}
	if ok, err := l.Licensed(ctx, a); err != nil || ok {
		return
	}
	// Before the stop, so a channel ends with E_LICENSE and not with whatever
	// its program says when the container goes away under it.
	if l.Hangup != nil {
		l.Hangup(app)
	}
	name := runtime.UserName(app)
	up, err := l.Engine.Running(ctx, name)
	if err != nil {
		l.log().Warn("the engine does not say whether an app with a licence that has run out runs", "app", app, "err", err)
		return
	}
	if !up {
		return
	}
	if err := l.Engine.Stop(ctx, name); err != nil {
		l.log().Warn("an app whose licence has run out could not be stopped", "app", app, "err", err)
		return
	}
	if err := l.endCgroup(name); err != nil {
		l.log().Warn("tasks of an app whose licence has run out are still running", "app", app, "err", err)
	}
	l.mu.Lock()
	if l.stopped == nil {
		l.stopped = map[string]bool{}
	}
	l.stopped[app] = true
	l.mu.Unlock()
	l.log().Warn("an app was stopped, its licence has run out", "app", app)
}

func (l *Licenses) endCgroup(name string) error {
	if l.EndCgroup != nil {
		return l.EndCgroup(name)
	}
	return install.Host{}.EndCgroup(name)
}

// Serve starts the apps that were wished for. A wish whose guard is held, or
// whose row, licence or container could not be read, stays for the next
// round; one whose app is no longer active, may not run or already runs is
// dropped.
func (l *Licenses) Serve(ctx context.Context) {
	l.mu.Lock()
	apps := make([]string, 0, len(l.wish))
	for app := range l.wish {
		apps = append(apps, app)
	}
	l.mu.Unlock()
	for _, app := range apps {
		if ctx.Err() != nil {
			return
		}
		if l.serveOne(ctx, app) {
			l.mu.Lock()
			delete(l.wish, app)
			l.mu.Unlock()
		}
	}
}

// serveOne answers whether the wish for app is done with.
func (l *Licenses) serveOne(ctx context.Context, app string) bool {
	release, ok := l.Guard(app)
	if !ok {
		l.log().Info("an app with a valid licence is busy, it is started in the next licence round", "app", app)
		return false
	}
	defer release()
	a, err := l.State.App(ctx, app)
	switch {
	case errors.Is(err, dbapi.ErrNotFound), err == nil && !runs(a):
		l.forget(app)
		return true
	case err != nil:
		return false
	}
	ok, err = l.Licensed(ctx, a)
	if err != nil {
		return false
	}
	if !ok {
		return true
	}
	up, err := l.Engine.Running(ctx, runtime.UserName(app))
	if err != nil {
		return false
	}
	// A start that failed - data that stayed locked, a container that did
	// not come up - keeps the wish: dropping it would leave an app with a
	// valid licence off until the next start of this controller.
	if !up && !l.Start(ctx, l.log(), a) {
		l.log().Warn("an app with a valid licence did not come up, it is tried again in the next licence round", "app", app)
		return false
	}
	l.forget(app)
	if !up {
		l.log().Info("an app was started again, its licence is valid", "app", app)
	}
	return true
}

func (l *Licenses) forget(app string) {
	l.mu.Lock()
	delete(l.stopped, app)
	l.mu.Unlock()
}

func (l *Licenses) log() *slog.Logger {
	if l.Log != nil {
		return l.Log
	}
	return slog.Default()
}
