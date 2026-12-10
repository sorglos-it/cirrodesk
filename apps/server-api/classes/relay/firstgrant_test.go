package relay

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/controllers"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/link"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/reason"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// The cases of U34 run on the fake clock of testing/synctest: the bound for
// the controller's first GRANT is met exactly, without a sleep of the real
// clock that could flake under -race.

// TestASilentControllerEndsAtTheFirstGrantBound (A): the controller never
// answers the OPEN. The shell gets exactly one CLOSE, E_TIMEOUT, so does the
// tunnel hop, and the line says E_TIMEOUT with the backstop of that code.
func TestASilentControllerEndsAtTheFirstGrantBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rl := newRelay()
		rl.First = 50 * time.Millisecond
		sh, hop := newShell(), newHop(wire.MaxTunnelChannels)
		fw := forwarded(t, rawOpen(t, "vendor.app", "main", "run", true), "c1")
		line := logged(rl, sh, sh.channel(t), hop, fw)
		hop.await(t, "open")
		wantLine(t, line(t), string(wire.CodeTimeout), reason.ForCode(wire.CodeTimeout))
		if answers := shellCloses(sh); len(answers) != 1 || answers[0].kind != "closecode" ||
			answers[0].code != wire.CodeTimeout {
			t.Errorf("the shell got %+v, want one CLOSE %s", answers, wire.CodeTimeout)
		}
		if e := hop.await(t, "close"); e.cl != wire.Error(wire.CodeTimeout) {
			t.Errorf("CLOSE on the tunnel %+v, want %s", e.cl, wire.CodeTimeout)
		}
	})
}

// TestAShellThatClosedBeforeTheGrantIsAnsweredAtTheBound (B): the shell closes
// before the controller's first GRANT, and the controller stays silent. Its
// CLOSE is not read before that GRANT (F2 of U34: no second reader), so the
// bound is what answers it -- with exactly one CLOSE, after which number 7 is
// free in the session table.
func TestAShellThatClosedBeforeTheGrantIsAnsweredAtTheBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rl := newRelay()
		rl.First = 50 * time.Millisecond
		sh, hop := newShell(), newHop(wire.MaxTunnelChannels)
		fw := forwarded(t, rawOpen(t, "vendor.app", "main", "run", true), "c1")
		c := sh.channel(t)
		line := logged(rl, sh, c, hop, fw)
		hop.await(t, "open")
		sh.send(t, c, closeFrame(t, 7, wire.Close{Status: wire.StatusOK}))
		wantLine(t, line(t), string(wire.CodeTimeout), reason.ForCode(wire.CodeTimeout))
		if answers := shellCloses(sh); len(answers) != 1 {
			t.Errorf("the shell got %+v, want exactly one CLOSE", answers)
		}
		if _, ok := sh.tbl.Get(c.Num); ok {
			t.Errorf("number %d is still taken in the session table", c.Num)
		}
	})
}

// TestTheBoundEndsWithTheFirstGrant (C): once the first GRANT is in, the bound
// is gone -- a forwarded channel has no idle bound (task 17). A quiet ten
// times the bound later, the channel still runs, and it ends in order when
// the controller closes.
func TestTheBoundEndsWithTheFirstGrant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rl := newRelay()
		rl.First = 50 * time.Millisecond
		sh, hop := newShell(), newHop(wire.MaxTunnelChannels)
		fw := forwarded(t, rawOpen(t, "vendor.app", "main", "run", true), "c1")
		line := logged(rl, sh, sh.channel(t), hop, fw)
		hop.await(t, "open")
		hop.send(grant(wire.MinWindow, handshake()))
		sh.await(t, "grant")
		time.Sleep(10 * rl.First)
		synctest.Wait()
		if answers := shellCloses(sh); len(answers) != 0 {
			t.Fatalf("the channel ended in its quiet after the GRANT: %+v", answers)
		}
		hop.send(closeFrame(t, 1, wire.Close{Status: wire.StatusOK}))
		wantLine(t, line(t), "ok", reason.None)
	})
}

// TestTheBoundIsOneForTheWholeWait (E): a controller that sends DATA before its
// first GRANT, again and again, does not move the bound. It is set once at
// the start; renewed per frame, these frames would hold the channel for as
// long as they came. DATA every 20 ms against a bound of 50 ms: two of them
// reach the shell before the bound, and then the channel ends.
func TestTheBoundIsOneForTheWholeWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rl := newRelay()
		rl.First = 50 * time.Millisecond
		sh, hop := newShell(), newHop(wire.MaxTunnelChannels)
		fw := forwarded(t, rawOpen(t, "vendor.app", "main", "run", true), "c1")
		line := logged(rl, sh, sh.channel(t), hop, fw)
		hop.await(t, "open")
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			for range 10 {
				time.Sleep(20 * time.Millisecond)
				hop.send(wire.Frame{Type: wire.TypeData, Channel: 1, Payload: []byte("x")})
			}
		}()
		wantLine(t, line(t), string(wire.CodeTimeout), reason.ForCode(wire.CodeTimeout))
		// The frames after the bound find no reader; the sender ends inside
		// the bubble all the same.
		<-sent
		n := 0
		for _, e := range sh.events() {
			if e.kind == "data" {
				n++
			}
		}
		if n != 2 {
			t.Errorf("%d DATA frames reached the shell before the bound, want 2", n)
		}
	})
}

// TestTheFirstGrantBoundByDefault (D): without First the bound is
// FirstGrantWait, met to the tick on the fake clock, and FirstGrantWait is a
// length no other clock of this package or of its neighbours has (see the
// comment on the constants: two clocks of one length make two codes a race).
func TestTheFirstGrantBoundByDefault(t *testing.T) {
	for _, other := range []time.Duration{GrantWait, CloseDrain, CallTimeout,
		wire.E2EFirstTimeout * time.Second, link.FirstFrameTimeout, controllers.IdleTimeout} {
		if FirstGrantWait == other {
			t.Errorf("FirstGrantWait is %v, the length of another clock", other)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		rl := newRelay()
		sh, hop := newShell(), newHop(wire.MaxTunnelChannels)
		fw := forwarded(t, rawOpen(t, "vendor.app", "main", "run", true), "c1")
		start := time.Now()
		done := make(chan time.Duration, 1)
		go func() {
			_ = rl.ForwardRaw(context.Background(), sh, sh.channel(t), hop, fw)
			done <- time.Since(start)
		}()
		// The shell's CLOSE goes out before endHop waits Drain for the
		// controller's, so the time of the channel is the bound plus Drain.
		if got, want := <-done, FirstGrantWait+rl.Drain; got != want {
			t.Errorf("the channel ended after %v, want %v", got, want)
		}
	})
}
