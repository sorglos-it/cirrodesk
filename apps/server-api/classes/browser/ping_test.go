package browser

import (
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/link"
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
