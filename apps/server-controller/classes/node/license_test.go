package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	cbackup "github.com/sorglos-it/cirrodesk/apps/server-controller/classes/backup"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/chain"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/license"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/serve"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/trust/trusttest"
	"github.com/sorglos-it/cirrodesk/shared/tunnel"
)

// day is a day in seconds; licClock is the time of every case below.
const (
	day      = int64(86400)
	licClock = int64(1_900_000_000)
)

// licStand is a restoreStand with real, signed licences: Licensed is
// license.Allowed over the stand's state and a verified trust list, for the
// round and for Restore alike, as wireUp wires it.
type licStand struct {
	*restoreStand
	list   *trust.List
	locks  *cbackup.Locks
	lic    *Licenses
	logs   *safeBuffer
	mu     sync.Mutex
	hung   []string // apps Hangup was called for
	ended  []string // containers EndCgroup was called for
	issued int64    // issue time of the last licence put, so each is newer
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func (s *safeBuffer) count(sub string) int { return strings.Count(s.String(), sub) }

func newLicStand(t *testing.T) *licStand {
	t.Helper()
	s := &licStand{restoreStand: newRestoreStand(t), list: trusttest.Genesis(trusttest.NewSigner(1)),
		locks: new(cbackup.Locks), logs: &safeBuffer{}, issued: licClock - 1000*day}
	log := slog.New(slog.NewTextHandler(s.logs, nil))
	s.cfg.Log = log
	s.cfg.Licensed = func(ctx context.Context, a dbapi.App) (bool, error) {
		if err := s.licErr[a.ID]; err != nil {
			return false, err
		}
		return license.Allowed(ctx, s.st, s.list, s.list.Installation, a, licClock)
	}
	s.lic = &Licenses{State: s.st, Engine: s.eng, Licensed: s.cfg.Licensed, Guard: s.locks.Try,
		Hangup: func(app string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.hung = append(s.hung, app)
		},
		EndCgroup: func(name string) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.ended = append(s.ended, name)
			return nil
		},
		Start: func(ctx context.Context, log *slog.Logger, a dbapi.App) bool { return s.cfg.one(ctx, log, a) },
		Log:   log}
	return s
}

// licence keeps a signed licence for app that runs out at expires (0: never),
// newer than every one kept before it.
func (s *licStand) licence(app string, expires int64) {
	s.t.Helper()
	s.issued++
	_, priv := trusttest.NodeKeys(0xB1)
	fill := func(b byte, n int) enc.Bytes { return bytes.Repeat([]byte{b}, n) }
	l := store.License{ID: "lic-1", Store: trust.StoreGlobal, App: app, Installation: s.list.Installation,
		InstallKey: fill(0x11, 32), Per: store.PerSite, Issued: s.issued, Expires: expires,
		Key: &store.WrappedKey{Ephemeral: fill(0x22, 32), Nonce: fill(0x33, 12), Sealed: fill(0x44, 48)}}
	b, err := json.Marshal(l)
	if err != nil {
		s.t.Fatal(err)
	}
	env, err := sign.Sign(priv, sign.PurposeLicense, b)
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := license.Keep(context.Background(), s.st, s.list, s.list.Installation, app,
		trust.StoreGlobal, env, licClock); err != nil {
		s.t.Fatalf("the licence was not kept: %v", err)
	}
}

func (s *licStand) running(app string, up bool) {
	s.eng.mu.Lock()
	defer s.eng.mu.Unlock()
	s.eng.up[runtime.UserName(app)] = up
}

func (s *licStand) stops(app string) int { return countOf(s.eng.log(), "stop "+runtime.UserName(app)) }
func (s *licStand) starts(app string) int {
	return countOf(s.eng.log(), "start "+runtime.UserName(app))
}

func countOf(calls []string, want string) int {
	n := 0
	for _, c := range calls {
		if c == want {
			n++
		}
	}
	return n
}

func (s *licStand) wishes() int {
	s.lic.mu.Lock()
	defer s.lic.mu.Unlock()
	return len(s.lic.wish)
}

// A valid licence and one in its grace leave the app running (A32 a, b).
func TestALicenceRoundLeavesValidAndGraceAlone(t *testing.T) {
	for name, expires := range map[string]int64{
		"no end":   0,
		"valid":    licClock + day,
		"in grace": licClock - day,
	} {
		t.Run(name, func(t *testing.T) {
			s := newLicStand(t)
			s.put(firstApp, true, true)
			s.licence(firstApp, expires)
			s.running(firstApp, true)
			s.lic.Round(context.Background())
			if n := s.stops(firstApp); n != 0 || len(s.hung) != 0 || len(s.ended) != 0 {
				t.Fatalf("stopped %d times, hung up %v, ended %v", n, s.hung, s.ended)
			}
		})
	}
}

// A licence past its grace stops a running app: its channels end first, then
// the container and what is left in its cgroup. The row stays active and the
// data are not touched (A32 c). One line says so, with nothing of the licence.
func TestALicenceRoundStopsAnAppPastItsGrace(t *testing.T) {
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.put(secondApp, true, true)
	s.licence(firstApp, licClock-30*day)
	s.running(firstApp, true)
	s.running(secondApp, true)
	s.lic.Round(context.Background())
	name := runtime.UserName(firstApp)
	if n := s.stops(firstApp); n != 1 {
		t.Fatalf("stopped %d times, want 1", n)
	}
	if n := s.stops(secondApp); n != 0 {
		t.Fatalf("the app without a licence was stopped %d times", n)
	}
	if !slices.Equal(s.hung, []string{firstApp}) || !slices.Equal(s.ended, []string{name}) {
		t.Fatalf("hung up %v and ended %v, want %s and %s", s.hung, s.ended, firstApp, name)
	}
	a, err := s.st.App(context.Background(), firstApp)
	if err != nil || !a.Active {
		t.Fatalf("the row is %+v, %v, want it active", a, err)
	}
	if len(s.unlocked) != 0 {
		t.Fatalf("the round touched the data: %v", s.unlocked)
	}
	if n := s.logs.count("an app was stopped, its licence has run out"); n != 1 {
		t.Fatalf("%d stop lines, want 1:\n%s", n, s.logs)
	}
	if out := s.logs.String(); strings.Contains(out, "lic-1") || strings.Contains(out, s.list.Installation) {
		t.Fatalf("the log carries something of the licence:\n%s", out)
	}
	// A container that is no longer running is not stopped again.
	s.running(firstApp, false)
	s.lic.Round(context.Background())
	if n := s.stops(firstApp); n != 1 {
		t.Fatalf("stopped %d times after the second round, want 1", n)
	}
}

// A guard that is held leaves the app for the next round (A32 d).
func TestALicenceRoundWaitsForTheGuard(t *testing.T) {
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.licence(firstApp, licClock-30*day)
	s.running(firstApp, true)
	release, ok := s.locks.Try(firstApp)
	if !ok {
		t.Fatal("no guard")
	}
	s.lic.Round(context.Background())
	if n := s.stops(firstApp); n != 0 || len(s.hung) != 0 {
		t.Fatalf("stopped %d times and hung up %v under a held guard", n, s.hung)
	}
	release()
	s.lic.Round(context.Background())
	if n := s.stops(firstApp); n != 1 {
		t.Fatalf("stopped %d times in the next round, want 1", n)
	}
}

// A licence that cannot be read leaves a running app running, with one line
// per app and round (A32 e).
func TestALicenceRoundLeavesAnUnreadableLicenceRunning(t *testing.T) {
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.licence(firstApp, licClock-30*day)
	s.running(firstApp, true)
	s.licErr[firstApp] = errors.New("state: disk")
	s.lic.Round(context.Background())
	s.lic.Round(context.Background())
	if n := s.stops(firstApp); n != 0 || len(s.hung) != 0 {
		t.Fatalf("stopped %d times and hung up %v", n, s.hung)
	}
	if n := s.logs.count("the licence of an app could not be read, it is left as it is"); n != 2 {
		t.Fatalf("%d lines in two rounds, want 2", n)
	}
}

// A renewal that finds the guard held stays wished for and is started once
// the guard is free (A32 k), exactly once.
func TestARenewalWaitsForTheGuard(t *testing.T) {
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.licence(firstApp, licClock-30*day)
	s.running(firstApp, true)
	s.lic.Round(context.Background())
	s.running(firstApp, false)
	s.licence(firstApp, 0)
	release, _ := s.locks.Try(firstApp)
	s.lic.Want(firstApp)
	s.lic.Serve(context.Background())
	if n := s.starts(firstApp); n != 0 || s.wishes() != 1 {
		t.Fatalf("started %d times under a held guard, %d wishes left, want 0 and 1", n, s.wishes())
	}
	if n := s.logs.count("it is started in the next licence round"); n != 1 {
		t.Fatalf("%d busy lines, want 1", n)
	}
	release()
	s.lic.Serve(context.Background())
	s.lic.Serve(context.Background())
	if n := s.starts(firstApp); n != 1 || len(s.ran) != 1 || s.wishes() != 0 {
		t.Fatalf("started %d times, %d start actions, %d wishes left; want 1, 1, 0", n, len(s.ran), s.wishes())
	}
	if n := s.logs.count("an app was started again, its licence is valid"); n != 1 {
		t.Fatalf("%d start lines, want 1", n)
	}
}

// After a restart Restore left an app with a licence past its grace off and
// its data locked. A renewal unlocks them and starts the app once (A32 l).
func TestARenewalAfterARestartUnlocksAndStartsOnce(t *testing.T) {
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.licence(firstApp, licClock-30*day)
	if err := Restore(context.Background(), s.cfg); err != nil {
		t.Fatal(err)
	}
	if n := s.starts(firstApp); n != 0 || len(s.unlocked) != 0 {
		t.Fatalf("Restore started %d times and unlocked %v", n, s.unlocked)
	}
	s.licence(firstApp, 0)
	s.lic.Want(firstApp)
	s.lic.Want(firstApp)
	s.lic.Serve(context.Background())
	s.lic.Serve(context.Background())
	if !slices.Equal(s.unlocked, []string{firstApp}) {
		t.Fatalf("unlocked %v, want [%s]", s.unlocked, firstApp)
	}
	if n := s.starts(firstApp); n != 1 || len(s.ran) != 1 {
		t.Fatalf("started %d times with %d start actions, want 1 and 1", n, len(s.ran))
	}
}

// A renewal while the round holds the guard is started in the next round,
// through Run and its beat (A32 m).
func TestARenewalDuringARoundStartsInTheNextOne(t *testing.T) {
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.licence(firstApp, licClock-30*day)
	s.licence(firstApp, 0)
	s.lic.Every = 20 * time.Millisecond
	release, _ := s.locks.Try(firstApp)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.lic.Run(ctx) }()
	defer func() { cancel(); <-done }()
	s.lic.Want(firstApp)
	for deadline := time.Now().Add(5 * time.Second); s.logs.count("it is started in the next licence round") == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the wish was never looked at")
		}
		time.Sleep(time.Millisecond)
	}
	release()
	for deadline := time.Now().Add(5 * time.Second); s.starts(firstApp) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the wish was lost: no start in the rounds after the guard came free")
		}
		time.Sleep(time.Millisecond)
	}
	// Some more beats: the wish is gone, nothing starts twice.
	time.Sleep(100 * time.Millisecond)
	if n := s.starts(firstApp); n != 1 {
		t.Fatalf("started %d times, want 1", n)
	}
}

// A wish for an app that is gone, no longer active, may not run or already
// runs is dropped without a start.
func TestAWishThatCannotBeServedIsDropped(t *testing.T) {
	for name, set := range map[string]func(s *licStand){
		"inactive": func(s *licStand) { s.put(firstApp, false, true) },
		"gone":     func(s *licStand) {},
		"expired":  func(s *licStand) { s.put(firstApp, true, true); s.licence(firstApp, licClock-30*day) },
		"running":  func(s *licStand) { s.put(firstApp, true, true); s.running(firstApp, true) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newLicStand(t)
			set(s)
			s.lic.Want(firstApp)
			s.lic.Serve(context.Background())
			if n := s.starts(firstApp); n != 0 || len(s.ran) != 0 || s.wishes() != 0 {
				t.Fatalf("started %d times, %d actions, %d wishes left", n, len(s.ran), s.wishes())
			}
		})
	}
}

// A new trust list hands the apps a round stopped back to the wishes, so a
// licence that may now run starts the app without a renewal being told.
func TestANewTrustListLooksAgainAtTheStoppedApps(t *testing.T) {
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.licence(firstApp, licClock-30*day)
	s.running(firstApp, true)
	s.lic.Round(context.Background())
	s.running(firstApp, false)
	s.licence(firstApp, 0)
	s.lic.Relist()
	s.lic.Serve(context.Background())
	if n := s.starts(firstApp); n != 1 {
		t.Fatalf("started %d times, want 1", n)
	}
	// Started is no longer stopped: the next list wishes for nothing.
	s.lic.Relist()
	if s.wishes() != 0 {
		t.Fatalf("%d wishes after a second list, want 0", s.wishes())
	}
}

// More apps than tunnel.MaxStatusApps: a round asks no more than that, and
// the next starts where it stopped, so every app gets its turn.
func TestALicenceRoundTurnsThroughEveryApp(t *testing.T) {
	s := newLicStand(t)
	total := tunnel.MaxStatusApps + 44
	for i := range total {
		s.put(fmt.Sprintf("org.sorglos.a%03d", i), true, false)
	}
	var asked []string
	s.lic.Licensed = func(_ context.Context, a dbapi.App) (bool, error) {
		asked = append(asked, a.ID)
		return true, nil
	}
	s.lic.Round(context.Background())
	if len(asked) != tunnel.MaxStatusApps {
		t.Fatalf("the first round asked %d, want %d", len(asked), tunnel.MaxStatusApps)
	}
	s.lic.Round(context.Background())
	seen := map[string]bool{}
	for _, a := range asked {
		seen[a] = true
	}
	if len(seen) != total {
		t.Fatalf("two rounds asked %d different apps, want all %d", len(seen), total)
	}
}

// The round asks the licence again under the guard, and that answer counts:
// a renewal that arrived since stops nothing, and neither does a licence
// that can no longer be read there - "unreadable stops nothing" holds at
// both questions.
func TestALicenceRoundAsksAgainUnderTheGuard(t *testing.T) {
	for name, second := range map[string]error{"renewed": nil, "unreadable": errors.New("state: disk")} {
		t.Run(name, func(t *testing.T) {
			s := newLicStand(t)
			s.put(firstApp, true, true)
			s.running(firstApp, true)
			asked := 0
			s.lic.Licensed = func(context.Context, dbapi.App) (bool, error) {
				asked++
				if asked == 1 {
					return false, nil
				}
				return second == nil, second
			}
			s.lic.Round(context.Background())
			if n := s.stops(firstApp); n != 0 || len(s.hung) != 0 || asked != 2 {
				t.Fatalf("stopped %d times, hung up %v, asked %d times; want 0, none, 2", n, s.hung, asked)
			}
		})
	}
}

// wireUp hands the licence round everything it needs, with the hangup of the
// server: a round that is not wired is no enforcement at all.
func TestWireUpWiresTheLicenceRound(t *testing.T) {
	st := newState(t)
	cfg := &config.Controller{
		Node: "ctl-1", Name: "srv-1", Roles: []string{tunnel.RoleServices},
		NoiseKey: config.NewSecret(make([]byte, 32)), DBKey: config.NewSecret(make([]byte, 64)),
		APIs: []config.APIRef{{URL: "wss://one.example:8443/tunnel"}},
	}
	key, err := staticKey(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := wireUp("1.2.3", cfg, key, st, chain.New(st, trust.Anchor{Seq: 1}))
	l := c.Licenses
	if l == nil {
		t.Fatal("no licence round")
	}
	if l.State != st || l.Engine == nil || l.Licensed == nil || l.Guard == nil || l.Hangup == nil || l.Start == nil {
		t.Fatalf("the licence round is half wired: %+v", l)
	}
	// The two hooks of the server that was built: a renewal is wished for,
	// and a new trust list hands the apps a round stopped back.
	srv, ok := c.APIs[0].Handler.(*serve.Server)
	if !ok {
		t.Fatalf("the handler is a %T", c.APIs[0].Handler)
	}
	trustChanged, relicensed := srv.Hooks()
	if trustChanged == nil || relicensed == nil {
		t.Fatal("the server tells nobody of a renewal or a new trust list")
	}
	l.stopped = map[string]bool{firstApp: true}
	trustChanged()
	relicensed(secondApp)
	if !l.wish[firstApp] || !l.wish[secondApp] || len(l.wish) != 2 {
		t.Fatalf("wishes %v, want %s from the trust list and %s from the renewal", l.wish, firstApp, secondApp)
	}
}

// A start that fails after a renewal - the data stayed locked, or the
// container did not start - keeps the wish and the app among the stopped
// ones, says so, and the next round starts the app once the start can work.
func TestAStartThatFailedKeepsTheWish(t *testing.T) {
	name := runtime.UserName(firstApp)
	for _, c := range []struct {
		name   string
		break_ func(s *licStand) (mend func())
		said   string // the line of the start itself
		starts int    // Engine.Start calls in the end, the failed one included
	}{
		{"locked data", func(s *licStand) func() {
			s.unlock[firstApp] = errors.New("keyring: no key")
			return func() { delete(s.unlock, firstApp) }
		}, "the data of an app stayed locked, it stays off", 1},
		{"container did not start", func(s *licStand) func() {
			s.eng.failOn[name] = errors.New("podman: exit 125")
			return func() { delete(s.eng.failOn, name) }
		}, "the container of an app did not start", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newLicStand(t)
			s.put(firstApp, true, true)
			s.licence(firstApp, licClock-30*day)
			s.running(firstApp, true)
			s.lic.Round(context.Background())
			s.running(firstApp, false)
			s.licence(firstApp, 0)
			mend := c.break_(s)
			s.lic.Want(firstApp)
			s.lic.Serve(context.Background())
			if len(s.ran) != 0 || s.wishes() != 1 || !s.lic.stopped[firstApp] {
				t.Fatalf("%d start actions, %d wishes, stopped %v; want 0, 1 and the app", len(s.ran), s.wishes(), s.lic.stopped)
			}
			if n := s.logs.count("did not come up, it is tried again in the next licence round"); n != 1 {
				t.Fatalf("%d lines for the failed start, want 1", n)
			}
			// What the start itself says goes to the log of the round as well.
			if n := s.logs.count(c.said); n != 1 {
				t.Fatalf("%d lines %q in the log of the round, want 1", n, c.said)
			}
			mend()
			s.lic.Round(context.Background())
			s.lic.Serve(context.Background())
			if n := s.starts(firstApp); n != c.starts || len(s.ran) != 1 || s.wishes() != 0 || len(s.lic.stopped) != 0 {
				t.Fatalf("Engine.Start %d times, %d start actions, %d wishes, stopped %v; want %d, 1, 0, none",
					n, len(s.ran), s.wishes(), s.lic.stopped, c.starts)
			}
		})
	}
}

// Run turns the licence round beside the tunnels: a renewal wished for while
// it runs starts the app, and Run still comes back when its context ends.
func TestRunTurnsTheLicenceRound(t *testing.T) {
	r := newRunStand(t)
	s := newLicStand(t)
	s.put(firstApp, true, true)
	s.licence(firstApp, 0)
	s.lic.Every = 20 * time.Millisecond
	r.cfg.Licenses = s.lic
	cancel, done := r.start()
	s.lic.Want(firstApp)
	for deadline := time.Now().Add(5 * time.Second); s.starts(firstApp) == 0; {
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("Run started no licence round")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := answerOf(t, done); err != nil {
		t.Fatalf("Run = %v", err)
	}
}
