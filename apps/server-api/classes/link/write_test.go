package link

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sorglos-it/cirrodesk/shared/noisep"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// readFrame reads and opens one message of the peer's side.
func readFrame(t *testing.T, tr *noisep.Transport, msg []byte) wire.Frame {
	t.Helper()
	plain, err := tr.Open(msg)
	if err != nil {
		t.Fatalf("open: %v -- a nonce went missing between two frames", err)
	}
	f, err := wire.Decode(plain)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return f
}

// TestAWriteWhoseCallerGaveUpKeepsTheLink is U42, case A. A context that has
// already ended is what a relay hands a write when the shell closed a channel
// in the same moment the controller sent on it (relay, setPass and pump). That
// is one channel ending, and it may cost that channel's frame at most -- never
// the link of every other channel.
//
// Before U42 it cost the link either way, measured in the library
// (vendor/github.com/coder/websocket): the lock of the write picks between the
// ended context and itself at random, and losing spent the nonce of a sealed
// frame that never left, so the browser could not open the next one; winning
// armed context.AfterFunc on that context, which closed the connection at once.
func TestAWriteWhoseCallerGaveUpKeepsTheLink(t *testing.T) {
	l, tr, conn, done := dialTest(t)
	defer done()
	gone, cancel := context.WithCancel(ctx)
	cancel()
	first := wire.Frame{Type: wire.TypeData, Channel: 1, Payload: []byte("late")}
	second := wire.Frame{Type: wire.TypeData, Channel: 2, Payload: []byte("next")}
	if err := l.Write(gone, first); err != nil {
		t.Fatalf("a write sealed for a caller that gave up did not go out: %v", err)
	}
	if err := l.Write(ctx, second); err != nil {
		t.Fatalf("the link did not stand after it: %v", err)
	}
	for _, want := range []wire.Frame{first, second} {
		rctx, rcancel := context.WithTimeout(ctx, 5*time.Second)
		_, msg, err := conn.Read(rctx)
		rcancel()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if got := readFrame(t, tr, msg); got.Channel != want.Channel || string(got.Payload) != string(want.Payload) {
			t.Fatalf("got channel %d %q, want channel %d %q", got.Channel, got.Payload, want.Channel, want.Payload)
		}
	}
	// The close the library armed on the ended context runs in a goroutine of
	// its own and may come after both frames; measured, 5 of 200 runs got that
	// far before U42.
	standsAfterARoundTrip(t, l, tr, conn)
}

// standsAfterARoundTrip is a frame from the peer and one back: a close the
// library armed in a goroutine of its own during an earlier write has run by
// then, so a link still standing here was not closed behind the caller's back.
func standsAfterARoundTrip(t *testing.T, l *Link, tr *noisep.Transport, conn *websocket.Conn) {
	t.Helper()
	back, err := wire.Frame{Type: wire.TypeEOF, Channel: 3}.Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	sealed, err := tr.Seal(back)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, sealed); err != nil {
		t.Fatalf("the peer cannot write any more: %v", err)
	}
	if f, err := l.Read(ctx); err != nil || f.Channel != 3 {
		t.Fatalf("the link did not stand: %+v, %v", f, err)
	}
	next := wire.Frame{Type: wire.TypeData, Channel: 2, Payload: []byte("next")}
	if err := l.Write(ctx, next); err != nil {
		t.Fatalf("the link did not stand for one more frame: %v", err)
	}
	rctx, rcancel := context.WithTimeout(ctx, 5*time.Second)
	defer rcancel()
	_, msg, err := conn.Read(rctx)
	if err != nil {
		t.Fatalf("the peer got no more frames: %v", err)
	}
	if f := readFrame(t, tr, msg); f.Channel != 2 {
		t.Fatalf("frame %+v", f)
	}
}

// TestAWriteThatCannotFinishEndsTheLinkInBoundedTime is U42, case B, with two
// writers: a peer that stopped reading fills the socket, the write that meets
// the full socket runs out of its own deadline (Options.WriteWait), and the
// link ends then -- on purpose, so the nonce that write spent never meets the
// next frame. The second writer waits for the lock behind it and comes back
// as soon as the link is gone instead of hanging. The first writer's caller
// gives up halfway, which since U42 changes nothing: the write is bound by
// the link's deadline and not by the caller's.
func TestAWriteThatCannotFinishEndsTheLinkInBoundedTime(t *testing.T) {
	const wait = 300 * time.Millisecond
	l, _, _, raw, done := dialRaw(t, Options{Origins: []string{"https://cd.example"}, WriteWait: wait})
	defer done()
	big := wire.Frame{Type: wire.TypeData, Channel: 1, Payload: make([]byte, wire.MaxPayload)}
	small := wire.Frame{Type: wire.TypeData, Channel: 2, Payload: []byte("x")}
	caller, cancel := context.WithCancel(ctx)
	defer cancel()
	ended := make(chan error, 2)
	writer := func(c context.Context, f wire.Frame) {
		for {
			if err := l.Write(c, f); err != nil {
				ended <- err
				return
			}
		}
	}
	go writer(caller, big)
	go writer(ctx, small)
	time.AfterFunc(50*time.Millisecond, cancel)

	// The bound of the case, not of the code: filling the socket takes some
	// megabytes, and then one WriteWait ends it all.
	limit := time.After(20 * time.Second)
	for i := range 2 {
		select {
		case err := <-ended:
			if err == nil {
				t.Fatalf("writer %d ended without an error", i)
			}
		case <-limit:
			t.Fatalf("a writer still hangs: %d of 2 came back", i)
		}
	}
	if !l.ended.Load() {
		t.Fatal("the write failed after sealing and the link did not end itself")
	}
	start := time.Now()
	if err := l.Write(ctx, small); err == nil || time.Since(start) > time.Second {
		t.Fatalf("a write after the end: %v after %v", err, time.Since(start))
	}
	if _, err := drainToEOF(t, raw, 5*time.Second); err == nil {
		t.Fatal("the peer's socket still stands")
	}
}

// TestAWaitForTheLockCostsNoWriteWait holds the promise of Write that
// WriteWait runs from the moment the lock is ours (R2 in the review of U42,
// by cd-zaehler): a writer behind a slow but live holder must not spend its
// WriteWait in the queue, fail on a spent deadline after sealing and so end
// the whole link. The sleep is the quantity measured, not a wait for an
// event: twice WriteWait in the queue. A whole second and not less, because
// here two writes must succeed within WriteWait (the one that waited and the
// one in standsAfterARoundTrip), and a runner stalled under -race and load for
// longer than a short WriteWait would end the link and make the case flutter.
func TestAWaitForTheLockCostsNoWriteWait(t *testing.T) {
	const wait = 1 * time.Second
	l, tr, conn, done := dialOptions(t, Options{Origins: []string{"https://cd.example"}, WriteWait: wait})
	defer done()
	l.wmu.Lock()
	res := make(chan error, 1)
	go func() { res <- l.Write(ctx, wire.Frame{Type: wire.TypeData, Channel: 1, Payload: []byte("x")}) }()
	time.Sleep(2 * wait)
	l.wmu.Unlock()
	if err := <-res; err != nil {
		t.Fatalf("a write that waited for the lock failed: %v", err)
	}
	_, msg, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if f := readFrame(t, tr, msg); f.Channel != 1 {
		t.Fatalf("frame %+v", f)
	}
	// A write on a spent deadline that wins the library's lock still arms a
	// close on that deadline; measured, about 1 in 4 runs of R2 got this far.
	standsAfterARoundTrip(t, l, tr, conn)
}
