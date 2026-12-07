package browser

import (
	"context"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// TestAChannelWhoseContextEndedKeepsTheSession is U42 at the session: a
// dispatcher that sends with a context that already ended -- the relay's
// pump does, once the shell closed its channel (relay, setPass) -- costs that
// one frame's race at most and never the session. Before U42 the write either
// spent the nonce of a frame that did not leave, so the browser could not open
// the next frame of ANY channel, or the library closed the whole link
// (package link, TestAWriteWhoseCallerGaveUpKeepsTheLink). Measured at the
// link; this case holds that a Session passes the context on and nothing of
// its own undoes it.
func TestAChannelWhoseContextEndedKeepsTheSession(t *testing.T) {
	h := newServer(t)
	c := dialSession(t, h)
	c.writeOpen(t, 1, openOf())
	one := firstOpened(t, h)
	c.writeOpen(t, 2, openOf())
	two := firstOpened(t, h)
	for range 2 {
		if f := c.read(t); f.Type != wire.TypeGrant {
			t.Fatalf("frame %+v", f)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := one.s.SendData(gone, one.c, []byte("late")); err != nil {
		t.Fatalf("the frame of a channel whose caller gave up: %v", err)
	}
	if err := two.s.SendData(ctx, two.c, []byte("next")); err != nil {
		t.Fatalf("the other channel after it: %v", err)
	}
	for _, want := range []struct {
		num  uint32
		data string
	}{{1, "late"}, {2, "next"}} {
		if f := c.read(t); f.Type != wire.TypeData || f.Channel != want.num || string(f.Payload) != want.data {
			t.Fatalf("frame %+v, want DATA %q on %d", f, want.data, want.num)
		}
	}
	// The session still reads and answers: a third channel opens.
	c.writeOpen(t, 3, openOf())
	firstOpened(t, h)
	if f := c.read(t); f.Type != wire.TypeGrant || f.Channel != 3 {
		t.Fatalf("frame %+v", f)
	}
}
