package browser

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/link"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/session"
)

// TestASessionLinkIsPinged holds that Socket asks for the ping: Apache ends a
// quiet proxied connection (link.PingInterval has the measurement), and a shell
// that is left alone is quiet by nature.
func TestASessionLinkIsPinged(t *testing.T) {
	h := newServer(t)
	h.Srv.PingEvery = 40 * time.Millisecond
	p := dialSession(t, h)
	// The peer reads all the time, as a browser does; that reader answers pings.
	go func() {
		for {
			if _, _, err := p.ws.Read(ctx); err != nil {
				return
			}
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for h.Pings.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("%d pings in 5 s on a session link", h.Pings.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestTheServerPingsEveryPingIntervalByDefault holds the default, so that a
// server nobody configured does not run without the ping.
func TestTheServerPingsEveryPingIntervalByDefault(t *testing.T) {
	if got := (&Server{}).pingEvery(); got != link.PingInterval {
		t.Fatalf("default %v, want link.PingInterval %v", got, link.PingInterval)
	}
	if got := (&Server{PingEvery: time.Second}).pingEvery(); got != time.Second {
		t.Fatalf("set value %v, want 1s", got)
	}
}

// TestPingsDoNotKeepASessionPastItsIdleTime holds that the ping is no activity
// of the person: the idle time of a session (idleTimeout) is measured by the
// requests it makes, and a pong is not one. A shell that is left alone has to
// be logged out in the end, whatever the line under it does to stay open.
func TestPingsDoNotKeepASessionPastItsIdleTime(t *testing.T) {
	h := newServer(t)
	var clock atomic.Int64
	clock.Store(testNow)
	h.Srv.S.Now = func() int64 { return clock.Load() }
	h.Srv.PingEvery = 20 * time.Millisecond
	p := dialSession(t, h)
	go func() {
		for {
			if _, _, err := p.ws.Read(ctx); err != nil {
				return
			}
		}
	}()
	waitPings := func(n int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for h.Pings.Load() < n {
			if time.Now().After(deadline) {
				t.Fatalf("%d pings, want %d", h.Pings.Load(), n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	waitPings(3)
	// The idle time of the installation passes, by the clock of the session
	// store, and the pings go on.
	clock.Store(testNow + h.Srv.S.Cfg.IdleTimeout + 1)
	after := h.Pings.Load()
	waitPings(after + 5)
	raw, err := enc.B64.DecodeString(p.cookie)
	if err != nil {
		t.Fatalf("cookie: %v", err)
	}
	row, err := h.Srv.S.DB.SessionGet(ctx, session.TokenHash(raw))
	if err != nil {
		t.Fatalf("session row: %v", err)
	}
	if row.Seen != testNow {
		t.Fatalf("Seen moved to %d while only pings ran (login at %d)", row.Seen, testNow)
	}
	w, r := socketRequest(p.cookie)
	h.Socket(w, r)
	if w.Code != 401 {
		t.Fatalf("a request after the idle time was answered %d, want 401", w.Code)
	}
}
