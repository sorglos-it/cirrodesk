package link

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// pingPeer dials a link whose peer counts the pings it receives and either
// answers them or swallows them, and reads the whole time: the library answers
// a ping only inside a reader, which is also what the shell's socket does.
func pingPeer(t *testing.T, o Options, pong bool) (*Link, *websocket.Conn, *atomic.Int32, func()) {
	t.Helper()
	var pings atomic.Int32
	l, _, conn, _, done := dialFull(t, o, true, func(d *websocket.DialOptions) {
		d.OnPingReceived = func(context.Context, []byte) bool {
			pings.Add(1)
			return pong
		}
	})
	go func() {
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	return l, conn, &pings, done
}

// readLink reads the link until it ends, like the owner of a link does; the pong
// of a ping is read by that reader and by nothing else.
func readLink(l *Link) {
	go func() {
		for {
			if _, err := l.Read(ctx); err != nil {
				return
			}
		}
	}()
}

// TestAPingComesInTheInterval holds the reason for the whole feature: Apache
// ends a proxied WebSocket that carries no byte, so a session that is left
// alone must carry one by itself.
func TestAPingComesInTheInterval(t *testing.T) {
	l, _, pings, done := pingPeer(t, Options{PingEvery: 50 * time.Millisecond}, true)
	defer done()
	readLink(l)
	time.Sleep(520 * time.Millisecond)
	if n := pings.Load(); n < 5 || n > 11 {
		t.Fatalf("%d pings in 520 ms at one every 50 ms, want about ten", n)
	}
	if l.ended.Load() {
		t.Fatal("a link whose peer answers every ping ended")
	}
}

// TestNoPingWithoutAnInterval holds that the tunnel, which sets no interval,
// gets none: the controller pings on its own and a second clock on that link
// is one the project does not want.
func TestNoPingWithoutAnInterval(t *testing.T) {
	l, _, pings, done := pingPeer(t, Options{}, true)
	defer done()
	readLink(l)
	time.Sleep(300 * time.Millisecond)
	if n := pings.Load(); n != 0 {
		t.Fatalf("%d pings on a link with no interval", n)
	}
}

// TestNoPongEndsTheLinkAtWriteWaitAndNotBefore holds the stability rule: a ping
// that gets no pong is no proof of a dead line before the clock that already
// judges a link dead (WriteWait) has run out.
func TestNoPongEndsTheLinkAtWriteWaitAndNotBefore(t *testing.T) {
	const wait = 400 * time.Millisecond
	l, _, pings, done := pingPeer(t, Options{PingEvery: 20 * time.Millisecond, WriteWait: wait}, false)
	defer done()
	readLink(l)
	start := time.Now()
	for !l.ended.Load() {
		if time.Since(start) > 3*time.Second {
			t.Fatalf("a peer that never answers kept the link for %v", time.Since(start))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := time.Since(start); got < wait-50*time.Millisecond {
		t.Fatalf("the link ended after %v, before WriteWait (%v) was over", got, wait)
	}
	if n := pings.Load(); n != 1 {
		t.Fatalf("the peer saw %d pings, want exactly one (one at a time, none while a pong is owed)", n)
	}
}

// TestFramesAndPingsDoNotGetInEachOthersWay holds that a ping every 2 ms costs
// the frames nothing: all of them arrive in order, in both directions, and the
// reader never hands a control frame up as one.
func TestFramesAndPingsDoNotGetInEachOthersWay(t *testing.T) {
	const n = 50
	l, tr, conn, _, done := dialFull(t, Options{PingEvery: 2 * time.Millisecond}, true, nil)
	defer done()
	got := make(chan wire.Frame, n)
	go func() {
		for {
			f, err := l.Read(ctx)
			if err != nil {
				return
			}
			got <- wire.Frame{Type: f.Type, Channel: f.Channel, Payload: append([]byte(nil), f.Payload...)}
		}
	}()
	for i := range n {
		raw, err := wire.Frame{Type: wire.TypeData, Channel: uint32(i + 1), Payload: []byte("up")}.Encode()
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		sealed, err := tr.Seal(raw)
		if err != nil {
			t.Fatalf("seal: %v", err)
		}
		if err := conn.Write(ctx, websocket.MessageBinary, sealed); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		time.Sleep(time.Millisecond)
	}
	for i := range n {
		select {
		case f := <-got:
			if f.Channel != uint32(i+1) || string(f.Payload) != "up" {
				t.Fatalf("frame %d: %+v", i, f)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("frame %d never arrived", i)
		}
	}
	for i := range n {
		if err := l.Write(ctx, wire.Frame{Type: wire.TypeData, Channel: uint32(i + 1), Payload: []byte("down")}); err != nil {
			t.Fatalf("link write %d: %v", i, err)
		}
	}
	for i := range n {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, msg, err := conn.Read(rctx)
		cancel()
		if err != nil {
			t.Fatalf("peer read %d: %v", i, err)
		}
		plain, err := tr.Open(msg)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		f, err := wire.Decode(plain)
		if err != nil || f.Channel != uint32(i+1) || string(f.Payload) != "down" {
			t.Fatalf("down frame %d: %+v %v", i, f, err)
		}
	}
}

// TestThePingStopsWithTheLink holds that every end of a link ends its ping loop:
// a loop that outlived its link would be a goroutine and a ticker per session
// for as long as the process runs.
func TestThePingStopsWithTheLink(t *testing.T) {
	ends := map[string]func(*Link){
		"drop":  func(l *Link) { l.drop() },
		"fail":  func(l *Link) { l.fail("test") },
		"close": func(l *Link) { _ = l.Close(websocket.StatusNormalClosure, "") },
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			// An hour between pings: no tick ever comes, so the only thing that can
			// end the loop is the end of the link itself. With a short interval the
			// loop ends on its own at the next tick, because the ping of a dead
			// link fails -- and the mutant that forgets to stop it goes unseen.
			// No reader either: the reader of a link ends it with drop() after a
			// failed read, which would stop the loop through the back door.
			l, _, _, done := pingPeer(t, Options{PingEvery: time.Hour}, true)
			defer done()
			time.Sleep(30 * time.Millisecond)
			select {
			case <-l.live.Done():
				t.Fatal("the ping loop ended before the link did")
			default:
			}
			end(l)
			select {
			case <-l.live.Done():
			case <-time.After(time.Second):
				t.Fatalf("the ping loop is still running after %s", name)
			}
		})
	}
}

// TestPingIntervalStaysInsideItsBounds holds the numbers the measurement of
// 07.12.2026 and the clocks of this path leave: well under the smaller limit of
// Apache (65 s, three pings fit), under WriteWait, and none of the lengths
// that already run a clock here -- two clocks of one length race each other.
func TestPingIntervalStaysInsideItsBounds(t *testing.T) {
	if 3*PingInterval >= 65*time.Second {
		t.Fatalf("PingInterval %v: three pings do not fit into the 65 s of Apache", PingInterval)
	}
	if PingInterval >= WriteWait {
		t.Fatalf("PingInterval %v is not under WriteWait %v", PingInterval, WriteWait)
	}
	for _, taken := range []time.Duration{
		HandshakeTimeout, FirstFrameTimeout, WriteWait, CloseWait,
		15 * time.Second, 25 * time.Second, 50 * time.Second, 65 * time.Second, 90 * time.Second,
		1800 * time.Second,
	} {
		if PingInterval == taken {
			t.Fatalf("PingInterval %v is the length of a clock that already runs on this path", taken)
		}
	}
}

// stalledLink returns a link whose peer takes nothing: frames of the largest
// size go out until the socket buffers are full and the writer is stuck inside
// Write holding the write lock of the library -- a browser that takes a large
// output slowly, over Apache. The caller gets it once the writer has stood still
// for half a second.
func stalledLink(t *testing.T, o Options) *Link {
	t.Helper()
	l, _, _, _, done := dialFull(t, o, true, nil)
	t.Cleanup(done)
	var sent atomic.Int64
	go func() {
		f := wire.Frame{Type: wire.TypeData, Channel: 1, Payload: make([]byte, 60000)}
		for {
			if err := l.Write(ctx, f); err != nil {
				return
			}
			sent.Add(1)
		}
	}()
	last, since := int64(-1), time.Now()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if n := sent.Load(); n != last {
			last, since = n, time.Now()
		} else if time.Since(since) > 500*time.Millisecond && n > 0 {
			return l
		}
	}
	t.Fatal("the writer never stalled: the socket buffers did not fill")
	return nil
}

// TestAPingDoesNotEndALinkThatIsStuckInAWrite holds the finding of the review of
// U50 (Z1). The library gives every ping five seconds of its own, so a ping that
// waits behind a stalled write fails after five seconds -- and a link whose
// ping failed was dropped, long before WriteWait would have said so. Without
// the ping the link stood the whole time.
func TestAPingDoesNotEndALinkThatIsStuckInAWrite(t *testing.T) {
	t.Parallel()
	l := stalledLink(t, Options{PingEvery: 100 * time.Millisecond, WriteWait: time.Minute})
	time.Sleep(6500 * time.Millisecond)
	if l.ended.Load() {
		t.Fatal("a link stuck in a write was ended by its ping, long before WriteWait")
	}
}

// TestAPingThatCannotBeWrittenIsNoProofOfADeadLink holds the second half: even
// where a ping does get behind a stalled writer (the window between the check
// of the loop and a writer that starts after it), the failure to write it is not
// the ending of the link. Only a pong that stays out for WriteWait is.
func TestAPingThatCannotBeWrittenIsNoProofOfADeadLink(t *testing.T) {
	t.Parallel()
	// An hour between ticks: only the direct call below pings.
	l := stalledLink(t, Options{PingEvery: time.Hour, WriteWait: time.Minute})
	start := time.Now()
	if l.ping() {
		t.Fatal("a ping that could not be written ended the loop")
	}
	if took := time.Since(start); took < 4*time.Second {
		t.Fatalf("the ping failed after %v: it did not wait behind the stalled writer", took)
	}
	if l.ended.Load() {
		t.Fatal("a ping that could not be written ended the link")
	}
}

// TestALinkThatWritesNeedsNoPing holds the first half of the fix for Z1: the
// loop pings a link only when it is quiet, and a writer that is stuck, or one
// that has just finished, is not quiet.
func TestALinkThatWritesNeedsNoPing(t *testing.T) {
	t.Parallel()
	l, _, _, _, done := dialFull(t, Options{PingEvery: time.Hour}, true, nil)
	defer done()
	if !l.quiet(50 * time.Millisecond) {
		t.Fatal("a link that never wrote is not quiet")
	}
	if err := l.Write(ctx, wire.Frame{Type: wire.TypeData, Channel: 1, Payload: []byte("x")}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if l.quiet(time.Hour) {
		t.Fatal("a link that has just written is quiet")
	}
	time.Sleep(80 * time.Millisecond)
	if !l.quiet(50 * time.Millisecond) {
		t.Fatal("a link that wrote 80 ms ago is not quiet for 50 ms")
	}

	s := stalledLink(t, Options{PingEvery: time.Hour, WriteWait: time.Minute})
	if s.quiet(time.Nanosecond) {
		t.Fatal("a link whose writer is stuck is quiet")
	}
}
