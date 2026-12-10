package serve

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/install"
	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/runtime"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// testGuard is the lock of one app the way appGuard hands it out: a try that
// never blocks. free makes every try succeed, so a case can let a waiting
// channel go when it has seen what it wanted.
type testGuard struct {
	mu   sync.Mutex
	held bool
	free bool
}

func (g *testGuard) try(string) (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.free {
		return func() {}, true
	}
	if g.held {
		return nil, false
	}
	g.held = true
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.held = false
	}, true
}

func (g *testGuard) let() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.free = true
}

// slowEngine is appEngine with a start that takes a while, the cold start of
// a container.
type slowEngine struct {
	*appEngine
	take time.Duration
}

func (e *slowEngine) Start(ctx context.Context, name string, l runtime.Limits) error {
	time.Sleep(e.take)
	return e.appEngine.Start(ctx, name, l)
}

type ensured struct {
	cl     *wire.Close
	reason string
	at     time.Duration
}

// ensureAt runs ensure in a goroutine of its own and hands back when it came
// back, counted from begin.
func ensureAt(ctx context.Context, s *Server, begin time.Time) <-chan ensured {
	out := make(chan ensured, 1)
	go func() {
		cl, reason := s.ensure(ctx, testApp, "cd-terminal-wait", runtime.Limits{})
		out <- ensured{cl, reason, time.Since(begin)}
	}()
	return out
}

// Two windows of the same app open one right after the other: the second
// waits while the first starts the container, then finds it running and
// starts nothing. Before U55 it ended E_BUSY.
func TestAChannelWaitsWhileAnotherStartsTheContainer(t *testing.T) {
	envHere(t)
	w := newWorld(t)
	g := &testGuard{}
	// 3.02 s and not a round number, so the free guard falls between two polls
	// and a poll that came late would show.
	eng := &slowEngine{appEngine: &appEngine{}, take: 3*time.Second + 20*time.Millisecond}
	w.rebuild(func(d *Deps) {
		d.Guard = g.try
		d.Engine = eng
	})
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		first := ensureAt(t.Context(), w.srv, begin)
		synctest.Wait()
		second := ensureAt(t.Context(), w.srv, begin)
		one, two := <-first, <-second
		for _, r := range []ensured{one, two} {
			if r.cl != nil {
				t.Errorf("ensure = %v (%q), want the container", r.cl, r.reason)
			}
		}
		// The point of U55: the second window opens right after the start of
		// the first, and not at the end of chanWait (P399-1). 100 ms is two
		// polls; a fixed number, so that a slower poll shows here too.
		if two.at < eng.take || two.at > eng.take+100*time.Millisecond {
			t.Errorf("the second channel came back after %v, want within 100ms of the first start (%v)",
				two.at, eng.take)
		}
		if n := eng.starts.Load(); n != 1 {
			t.Errorf("the container was started %d times, want once", n)
		}
	})
}

// A step that holds the app longer than chanWait - a restore, a removal - ends
// the waiting channel E_BUSY with ReasonHeld, after chanWait and not before.
func TestAChannelWaitsNoLongerThanChanWait(t *testing.T) {
	envHere(t)
	w := newWorld(t)
	g := &testGuard{held: true}
	w.rebuild(func(d *Deps) { d.Guard = g.try })
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		got := ensureAt(t.Context(), w.srv, begin)
		time.Sleep(chanWait - time.Millisecond)
		synctest.Wait()
		select {
		case r := <-got:
			t.Fatalf("ensure came back after %v, before chanWait (%v)", r.at, chanWait)
		default:
		}
		time.Sleep(2 * time.Millisecond)
		synctest.Wait()
		var r ensured
		select {
		case r = <-got:
		default:
			// Let it go, or the bubble never ends.
			g.let()
			r = <-got
			t.Fatalf("ensure still waited after chanWait (%v); came back after %v", chanWait, r.at)
		}
		if r.at != chanWait {
			t.Errorf("ensure came back after %v, want %v", r.at, chanWait)
		}
		// The length is the contract's (shared/README.md, "Belegt"), and it is
		// held here so that a change of it shows in a test as well.
		if chanWait != 12*time.Second {
			t.Errorf("chanWait = %v, but the contract says 12 s", chanWait)
		}
		if r.cl == nil || r.cl.Code != wire.CodeBusy || r.reason != ReasonHeld {
			t.Errorf("ensure = %v (%q), want %s with %q", r.cl, r.reason, wire.CodeBusy, ReasonHeld)
		}
		if n := w.eng.starts.Load(); n != 0 {
			t.Errorf("the container was started %d times while held", n)
		}
	})
}

// A channel that ends while it waits - a removal hung it up (Server.hangup,
// whose Channel.Close ends the context), or the shell went - stops waiting at
// once and starts nothing.
func TestAChannelThatEndsStopsWaiting(t *testing.T) {
	envHere(t)
	w := newWorld(t)
	g := &testGuard{held: true}
	w.rebuild(func(d *Deps) { d.Guard = g.try })
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		begin := time.Now()
		got := ensureAt(ctx, w.srv, begin)
		time.Sleep(time.Second)
		cancel()
		synctest.Wait()
		var r ensured
		select {
		case r = <-got:
		default:
			g.let()
			r = <-got
			t.Fatalf("ensure kept waiting after its channel ended; came back after %v", r.at)
		}
		if r.at != time.Second {
			t.Errorf("ensure came back after %v, want at once (1s)", r.at)
		}
		if r.cl == nil || r.reason != ReasonCut {
			t.Errorf("ensure = %v (%q), want the line %q", r.cl, r.reason, ReasonCut)
		}
		if n := w.eng.starts.Load(); n != 0 {
			t.Errorf("the container was started %d times after the channel ended", n)
		}
	})
}

// hangEngine is a podman that hangs in the call named by hang until its
// context ends.
type hangEngine struct {
	*appEngine
	hang string
}

func (e *hangEngine) Running(ctx context.Context, name string) (bool, error) {
	if e.hang == "Running" {
		<-ctx.Done()
		return false, ctx.Err()
	}
	return e.appEngine.Running(ctx, name)
}

func (e *hangEngine) Start(ctx context.Context, name string, l runtime.Limits) error {
	if e.hang == "Start" {
		<-ctx.Done()
		return ctx.Err()
	}
	return e.appEngine.Start(ctx, name, l)
}

// The podman ps and the start under the guard have the bound the same calls
// of a removal have (install.StepWait): a podman that hangs ends the channel
// E_UNREACHABLE after it and gives the app back, instead of holding it, and
// every activation, removal and restore of it, for as long as the channel
// lives (U55). The channel's own context stays in: one that ends - a removal
// hung it up, the shell went - cuts the call short and starts nothing
// (P399-2).
func TestAHangingPodmanGivesTheAppBackAfterStepWait(t *testing.T) {
	for _, hang := range []string{"Running", "Start"} {
		for _, end := range []struct {
			name string
			at   time.Duration // when the channel ends; 0 for never
			want time.Duration
		}{
			{"after StepWait", 0, install.StepWait},
			{"when the channel ends", time.Second, time.Second},
		} {
			t.Run(hang+" "+end.name, func(t *testing.T) {
				envHere(t)
				w := newWorld(t)
				g := &testGuard{}
				eng := &hangEngine{appEngine: &appEngine{}, hang: hang}
				w.rebuild(func(d *Deps) {
					d.Guard = g.try
					d.Engine = eng
				})
				synctest.Test(t, func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					got := ensureAt(ctx, w.srv, time.Now())
					if end.at > 0 {
						time.Sleep(end.at)
						cancel()
					} else {
						time.Sleep(install.StepWait)
					}
					time.Sleep(time.Millisecond)
					synctest.Wait()
					var r ensured
					select {
					case r = <-got:
					default:
						cancel()
						r = <-got
						t.Fatalf("ensure still hung after %v; came back after %v", end.want, r.at)
					}
					if r.at != end.want {
						t.Errorf("ensure came back after %v, want %v", r.at, end.want)
					}
					if r.cl == nil || r.cl.Code != wire.CodeUnreachable || r.reason != ReasonContainer {
						t.Errorf("ensure = %v (%q), want %s with %q", r.cl, r.reason,
							wire.CodeUnreachable, ReasonContainer)
					}
					if n := eng.starts.Load(); n != 0 {
						t.Errorf("the container was started %d times", n)
					}
					if release, ok := g.try(testApp); !ok {
						t.Error("the guard is still held after ensure came back")
					} else {
						release()
					}
				})
			})
		}
	}
}
