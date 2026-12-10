// Package link carries the two links of the API: the session to a browser and
// the tunnel to a controller. Both are a WebSocket with Noise_KK inside: the
// first binary message is Noise message 1 of the other side, the second is the
// API's message 2, both without a payload and exactly wire.HandshakeSize bytes.
// After that every binary message is one Noise transport message whose
// plaintext is exactly one frame. A text message, a frame that does not decode
// or a failed decryption ends the link (package wire).
package link

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/flynn/noise"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/guard"
	"github.com/sorglos-it/cirrodesk/shared/noisep"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// ErrLink reports a message that breaks the rules of the link. Accept answers
// it for a Noise message 2 it cannot have the library produce as well, which
// takes a fault inside that library: in Noise_KK that message always ends the
// handshake and hands over both cipher states. A message 2 that cannot be sent
// is a different thing and gives the real error back.
var ErrLink = errors.New("link: malformed message")

// ErrOrigins reports a list of allowed origins that Accept will not work with.
// It names the entry by its number, never the value, and it stands before the
// upgrade: a misconfigured server does not become a WebSocket at all.
var ErrOrigins = errors.New("link: unusable origin")

// randReader is the source of the ephemeral Noise keys.
var randReader = rand.Reader

// The two deadlines of a link. Both are policy, not protocol: no byte on the
// line depends on them, so a change here is no change to a contract.
const (
	// HandshakeTimeout bounds the whole Noise handshake, from the connection
	// being ours to the finished transport. Nothing else bounds it: Hijack
	// takes the server's own deadlines off the connection (net/http), and the
	// request context only ends when the handler returns, so a client that
	// upgrades and then says nothing would hold a goroutine and a file handle
	// for good, before any login. The price: a human on a very bad line can
	// be cut off after ten seconds.
	//
	// Measured is the half that reads message 1. For the half that writes
	// message 2 the deadline is in the code and unmeasured: a message of
	// wire.HandshakeSize bytes blocks no socket, so the only way to make that
	// write run out of time is to
	// let the clock expire between the read and the write — a case that races a
	// timer, green on one machine and red on the next. A named gap is worth more
	// than a case that teaches the next reader to explain away a red run.
	HandshakeTimeout = 10 * time.Second

	// CloseWait bounds how long a refused peer may take to answer the close
	// frame. A peer that just broke the rules of the link has earned less
	// patience than one that ends a link in order, which Close still gives the
	// library's own wait: measured, a refusal held the reader five seconds
	// before this, so whoever opens many refused links held a reader for each
	// of them that long. Five is what that wait costs in practice, not its
	// ceiling — closeBounded says what the ceiling is.
	CloseWait = 1 * time.Second

	// FirstFrameTimeout bounds the window from the finished Noise connection to
	// the first frame the link hands up. It closes the hole the handshake
	// deadline leaves one step later: whoever carries Noise message 1 can
	// replay it (see shared/noisep), so a connection can be had without a key —
	// measured, the same recorded bytes got a link twice — and after that only
	// this window stands between a replay and a goroutine plus a file handle
	// held for good. An honest client sends its first frame at once; whoever
	// says nothing after the handshake cannot form frames at all. Nothing
	// bounds the quiet time after that first frame: a session that is logged in
	// may sit still for as long as the browser keeps the socket open.
	//
	// It is wall clock from Accept, so it bounds the caller as well as the peer:
	// measured with a window of 100 ms, a caller that was busy for 300 ms lost a
	// frame that was already on the line, and the link with it. Whoever wires a
	// link up therefore starts reading at once — the window is no grace period
	// for the handler.
	FirstFrameTimeout = 30 * time.Second

	// WriteWait bounds one write once the lock of the writers is ours: the
	// seal and the write of that one frame (Write). The caller's context does
	// not bound it, because a frame that is sealed has to leave or the link has
	// to end (U42).
	//
	// It may not cut a slow line that is alive sooner than one is cut today,
	// so it is longer than every clock that already judges a link dead: a
	// tunnel that hears nothing for controllers.IdleTimeout (90 s, three
	// pings of the controller) ends at its read, and Apache, in front of
	// every session, gives up a quiet proxied connection: after timeout=65 of
	// the balancer (apps/server-controller/templates/apache-apis.conf.tmpl)
	// with Apache 2.4.52, after the LARGER of that and its own Timeout (300 s
	// on Debian and Ubuntu) with 2.4.58 -- measured in CI on 07.12.2026, see
	// PingInterval. A session has no clock of its own after its first frame
	// (FirstFrameTimeout), which is why PingInterval keeps that line from
	// being quiet. The controller bounds its own writes with 30 s
	// (WriteTimeout in apps/server-controller/classes/link), so a tunnel never
	// waits on this one. 120 s is none of those lengths -- two clocks of one
	// length race each other (package relay) -- and nothing measured says a
	// shorter one meets no living line: stability first, fast detection
	// second.
	WriteWait = 120 * time.Second

	// PingInterval is how often a session link is pinged (Options.PingEvery;
	// browser.Server sets it, the tunnel does not -- the controller pings on its
	// own, see tunnel.PingInterval). The ping is a WebSocket control frame
	// (RFC 6455, 5.5.2): the library answers it inside the peer's reader and
	// hands it to nobody, so it is no Frame, no Noise message, and it does not
	// touch the session's idle time.
	//
	// Why a ping at all: Apache ends a proxied WebSocket that has carried no byte
	// in either direction. Measured in CI (07.12.2026, the shipped vhost and
	// balancer template, TLS 1.3 to the back end, silence of 70 s and 310 s):
	// Ubuntu 22.04, Apache 2.4.52, drops after 65,05 s; Ubuntu 24.04, Apache
	// 2.4.58, after 300,10 s (it takes the larger of Timeout and the member's
	// timeout, where 2.4.52 takes the smaller). With a ping of the back end every
	// 30 s both held for 310 s, and with Timeout 3 s a ping every 1 s and every
	// 2,5 s held. Without the ping a shell that is left alone dies with
	// E_UNREACHABLE for no reason a person can see. The numbers are in
	// docs/messung-apache-stille.md, the script that made them is
	// tools/apache-stille.sh, and TestAQuietLinkBehindApacheLivesOnlyWithAPing
	// holds the reason against a real Apache on every run.
	//
	// 20 s because it is well under the smaller of the two limits (three pings
	// fit into 65 s, so two may be lost) and because it is none of the lengths
	// that already run a clock on this path: 10 (handshake), 15, 25, 30, 50, 65
	// (Apache), 90, 120 (WriteWait) -- two clocks of one length race each other
	// (package relay). It costs three small frames a minute and session.
	//
	// A ping that gets no pong is not a dead line before WriteWait is over: that
	// is the clock that already judges a link dead, and stability comes before
	// fast detection. A line Apache has ended answers faster than that, with a
	// read that fails.
	PingInterval = 20 * time.Second
)

// Options describe one link.
type Options struct {
	Subprotocol string      // session.Subprotocol or tunnel.Subprotocol
	Prologue    string      // noisep.PrologueSession or noisep.PrologueTunnel
	Static      noise.DHKey // the API's key pair for this link
	Peer        []byte      // the other side's static public key
	// Origins are the allowed Origin values (scheme://host). They are added to,
	// not instead of, two things the library always lets through: an Origin
	// equal to the request host, which authenticateOrigin compares before it
	// looks at any pattern, and a request with no Origin header at all, which
	// the same function allows before it looks at anything — that is how a
	// controller reaches the tunnel. So an empty list allows nothing but
	// those two, and a non-empty one cannot take them away. CheckOrigins reads
	// the list before the upgrade.
	//
	// trust.ValidOrigin is deliberately NOT used here, and the reason that
	// carries is the bare host form: the library matches a value without "://"
	// against the host alone and documents that as its normal case, while
	// ValidOrigin takes nothing but "https://" and a host — measured, it says
	// false to "cd.example" and to "cd.example:8443". It also refuses
	// http://localhost:8101, which would take a development machine with it,
	// although no contract path can carry that value here today: config.API has
	// no field for origins, the API never reads web.json, and the only source
	// this package can see is trust.List.RP.Origins, over which
	// trust.List.validateUsers already runs ValidOrigin
	// — those are the passkey origins, so that
	// check guards another list, not this one. Adding it here would refuse the
	// form the library asks for and buy nothing, so do not "fix" it. What is
	// left for this package is the one thing no grammar can see, that the values
	// end up in a matcher: CheckOrigins.
	Origins []string
	// Handshake is the time the whole Noise handshake may take, from the
	// connection being ours to the finished transport; zero or less means
	// HandshakeTimeout. A test sets it to milliseconds instead of waiting.
	Handshake time.Duration
	// FirstFrame is the time from the finished handshake to the first frame;
	// zero or less means FirstFrameTimeout.
	FirstFrame time.Duration
	// WriteWait is the time one sealed frame may take to reach the socket;
	// zero or less means the constant WriteWait. A test sets it to
	// milliseconds instead of waiting.
	WriteWait time.Duration
	// PingEvery is the time between two WebSocket pings; zero or less means no
	// ping at all (the tunnel), and a session link gets PingInterval from
	// browser.Server. A ping needs a reader running beside it, because the pong
	// is read by the reader: the owner of a link reads it all the time anyway.
	// A test sets it to milliseconds instead of waiting.
	PingEvery time.Duration
}

// CheckOrigins reads the list of allowed origins. It is exported so that
// whoever fills Options can run it once at startup, because Accept runs it per
// request: measured, a list with one dead entry beside a good one answers a
// request that carries no Origin header — one the library would have allowed —
// with no upgrade at all, and it does so at the first request rather than at
// boot. Refusing is the right half to keep (an allow-list that half works is
// worse than none), so the remedy is to ask at startup.
//
// The library takes every value as a path.Match pattern, so three kinds of entry
// are refused, each measured against that matcher: an empty one, which matches
// nothing and says nothing; one with a wildcard, because a list of allowed
// origins that a "*" or a "?" fits is no list ("*" matches the origin host
// evil.example.com); and one that does not match itself, which is every value
// the matcher cannot read and every bracketed IPv6 host, since brackets are a
// character class there — such an entry would quietly never let anyone through.
// The count follows the contract, which gives a trust list at most
// trust.MaxOrigins of them.
func CheckOrigins(origins []string) error {
	if len(origins) > trust.MaxOrigins {
		return fmt.Errorf("%w: %d entries", ErrOrigins, len(origins))
	}
	for i, o := range origins {
		if o == "" || strings.ContainsAny(o, "*?") {
			return fmt.Errorf("%w: entry %d", ErrOrigins, i)
		}
		// The library lowercases both sides before it matches, so the
		// self-test reads the value exactly as the matcher will.
		if ok, err := path.Match(strings.ToLower(o), strings.ToLower(o)); err != nil || !ok {
			return fmt.Errorf("%w: entry %d", ErrOrigins, i)
		}
	}
	return nil
}

// handshake is the deadline for this link's handshake.
func (o Options) handshake() time.Duration {
	if o.Handshake <= 0 {
		return HandshakeTimeout
	}
	return o.Handshake
}

// firstFrame is the deadline for this link's first frame.
func (o Options) firstFrame() time.Duration {
	if o.FirstFrame <= 0 {
		return FirstFrameTimeout
	}
	return o.FirstFrame
}

// writeWait is the deadline for one write of this link.
func (o Options) writeWait() time.Duration {
	if o.WriteWait <= 0 {
		return WriteWait
	}
	return o.WriteWait
}

// Link is one open link.
type Link struct {
	conn *websocket.Conn
	tr   *noisep.Transport

	// first is when the first frame is due, zero once one has arrived. Only
	// the reader touches it, and a link has exactly one reader.
	first time.Time

	// ended says that a broken rule or a failed read has already closed the
	// link, so Close has nothing left to do. Close may come from another
	// goroutine than the reader, so this is atomic.
	ended atomic.Bool

	// One writer at a time: several goroutines relay onto one link, and a
	// Noise transport message must not be split or interleaved. Sealing is
	// inside the lock as well, because each message takes the next nonce of
	// the cipher state: sealed in one order and sent in another, they would
	// not decrypt.
	//
	// It is a sync.Mutex, so the wait for it heeds no context: neither the
	// caller's nor WriteWait. What bounds it is the holder's WriteWait, and
	// once a write has ended the link every writer behind it fails at once
	// (net.ErrClosed from the library).
	wmu sync.Mutex

	// wait is how long one sealed frame may take to reach the socket
	// (Options.WriteWait).
	wait time.Duration

	// live ends with the link, whichever way it ends (drop, fail, Close), and
	// stops the ping loop with it. Nil for a link that never pings.
	live context.Context
	stop context.CancelFunc

	// writing counts the writers that are inside Write (queued for the lock or
	// writing), wrote is when the last one finished, in Unix nanoseconds. The
	// ping loop reads both and leaves a link alone that carries bytes of ours:
	// Apache sees those, and a ping behind a stalled write could only fail.
	writing atomic.Int32
	wrote   atomic.Int64
}

// Accept upgrades the request and runs the Noise handshake as responder.
func Accept(w http.ResponseWriter, r *http.Request, o Options) (*Link, error) {
	// Before the upgrade, so a list that is not a list never guards anything.
	// Nothing is written to w on this way out; the caller answers the request.
	if err := CheckOrigins(o.Origins); err != nil {
		return nil, err
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:   []string{o.Subprotocol},
		OriginPatterns: o.Origins,
	})
	if err != nil {
		return nil, err
	}
	// A client that did not ask for our subprotocol speaks something else.
	if conn.Subprotocol() != o.Subprotocol {
		closeBounded(conn, websocket.StatusPolicyViolation, "subprotocol")
		return nil, ErrLink
	}
	// The clock on the handshake starts here, where the connection becomes
	// ours; r.Context() alone would only end with the handler.
	hctx, cancel := context.WithTimeout(r.Context(), o.handshake())
	defer cancel()
	// One frame at most, plus the Noise tag: nothing larger is ever valid, and
	// the limit keeps a flood from filling memory before it is refused.
	conn.SetReadLimit(wire.MaxFrame + noisep.TagSize)
	hs, err := noisep.Handshake(false, []byte(o.Prologue), o.Static, o.Peer, randReader)
	if err != nil {
		closeBounded(conn, websocket.StatusInternalError, "handshake")
		return nil, err
	}
	// One word for every way the handshake can end, the deadline included: a
	// close frame never says how far the other side got.
	kind, msg1, err := conn.Read(hctx)
	if err != nil || kind != websocket.MessageBinary || len(msg1) != wire.HandshakeSize {
		closeBounded(conn, websocket.StatusPolicyViolation, "handshake")
		return nil, ErrLink
	}
	payload, _, _, err := hs.ReadMessage(nil, msg1)
	if err != nil || len(payload) != 0 {
		// Messages 1 and 2 carry no payload in all three uses of noisep.
		closeBounded(conn, websocket.StatusPolicyViolation, "handshake")
		return nil, ErrLink
	}
	msg2, cs1, cs2, err := hs.WriteMessage(nil, nil)
	if err != nil || cs1 == nil || cs2 == nil {
		closeBounded(conn, websocket.StatusInternalError, "handshake")
		return nil, ErrLink
	}
	if err := conn.Write(hctx, websocket.MessageBinary, msg2); err != nil {
		closeBounded(conn, websocket.StatusInternalError, "handshake")
		return nil, err
	}
	l := &Link{conn: conn, tr: noisep.NewTransport(false, cs1, cs2),
		first: time.Now().Add(o.firstFrame()), wait: o.writeWait()}
	if o.PingEvery > 0 {
		l.live, l.stop = context.WithCancel(context.Background())
		go l.keepAlive(o.PingEvery)
	}
	return l, nil
}

// keepAlive pings the peer every `every` until the link ends. One ping at a
// time: the loop waits for the pong (at most WriteWait, the clock that already
// judges a link dead) before the next tick is taken.
//
// A link that is writing, or wrote within the last interval, gets no ping: its
// bytes keep Apache's clock going, and a ping behind a write that the peer is
// slow to take could only fail -- the library gives a ping five seconds of its
// own (writeControl), far short of WriteWait, and a write that stalls past them
// closes the whole connection (setupWriteTimeout). A ping must never be what
// ends a link that WriteWait would still have held. What is left is the window
// between this check and a writer that starts just after it.
func (l *Link) keepAlive(every time.Duration) {
	defer func() { _ = guard.Hit(recover(), "link.keepAlive", 0) }()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-l.live.Done():
			return
		case <-t.C:
		}
		if !l.quiet(every) {
			continue
		}
		if l.ping() {
			return
		}
	}
}

// quiet says that no writer is inside Write and none finished within `every`:
// only then does the link need a ping to carry a byte.
func (l *Link) quiet(every time.Duration) bool {
	return l.writing.Load() == 0 && time.Since(time.Unix(0, l.wrote.Load())) >= every
}

// ping sends one ping and waits for the pong, and says whether the loop is over.
//
// Only a pong that stays out for WriteWait ends the link (without a close frame,
// exactly like a failed read: nobody is left to read one). A ping that could not
// be WRITTEN proves nothing: the wait for the write lock behind a stalled writer
// ran out, and the link still stands until WriteWait says otherwise -- the next
// tick tries again. A link the library has closed is over without our help:
// its reader says so, and calling drop on a link that Close is ending would
// wait for that close.
func (l *Link) ping() (done bool) {
	pctx, cancel := context.WithTimeout(l.live, l.wait)
	defer cancel()
	err := l.conn.Ping(pctx)
	switch {
	case err == nil:
		return false
	case l.live.Err() != nil:
		// The link is ending on its own way.
		return true
	case errors.Is(err, net.ErrClosed):
		return true
	case pctx.Err() != nil:
		l.drop()
		return true
	}
	return false
}

// halt stops the ping loop; the link has ended or is ending.
func (l *Link) halt() {
	if l.stop != nil {
		l.stop()
	}
}

// Read returns the next frame; every failure ends the link — a broken rule of
// the link and a read the library could not finish alike. Exactly one goroutine
// reads a link: the nonce of the cipher state fixes the order of the messages,
// so a second reader would decrypt out of turn. A ctx that ends a Read ends the
// link with it, so it is no poll timer.
func (l *Link) Read(ctx context.Context) (wire.Frame, error) {
	if !l.first.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, l.first)
		defer cancel()
	}
	kind, msg, err := l.conn.Read(ctx)
	if err != nil {
		// For a message over the read limit the library writes its close frame
		// in writeError and leaves the connection standing, and after any
		// broken read the place in the stream is unknown. Measured without this
		// line: the caller held a link that could no longer write and paid
		// 5,0008 s in Close to be rid of the socket.
		l.drop()
		return wire.Frame{}, err
	}
	if kind != websocket.MessageBinary {
		l.fail("binary only")
		return wire.Frame{}, ErrLink
	}
	plain, err := l.tr.Open(msg)
	if err != nil {
		l.fail("decrypt")
		return wire.Frame{}, ErrLink
	}
	f, err := wire.Decode(plain)
	if err != nil {
		l.fail("frame")
		return wire.Frame{}, ErrLink
	}
	l.first = time.Time{}
	return f, nil
}

// Write seals and sends one frame. Its second error cannot be reached today and
// is kept anyway: Encode allows wire.MaxPayload bytes, so the largest frame is
// wire.MaxFrame, and that is exactly noisep.MaxPlaintext, the most Seal takes. The two limits come from two packages, and only their equality makes
// the branch dead — nothing in this file would notice if one of them moved.
//
// What a caller may rely on: an error of Encode or Seal leaves the link
// standing, and every other error means the link has ended. Callers lean on
// that (browser.Session.SendGrant, controllers.Tunnel.SendClose: a CLOSE that
// did not go out is noted nowhere, which is only harmless because its link is
// gone).
//
// ctx is the caller's, and it does not decide whether a sealed frame leaves
// (U42). Sealing spends a nonce; a frame that then does not reach the socket
// leaves a gap the peer cannot decrypt past, so it ends the link of every
// channel and not the one whose caller gave up. The library is no help there:
// a write whose context ends picks at random between the end and its own lock,
// and either spends the nonce for nothing or closes the connection
// (vendor/github.com/coder/websocket, mu.lock and setupWriteTimeout). So the
// write runs on the link's own deadline, WriteWait from the moment the lock is
// ours, with the caller's values but without its end, and a write that fails
// all the same ends the link here -- on purpose, before a frame after the gap
// can go out. A caller whose context ended waits at most WriteWait longer than
// it did.
func (l *Link) Write(ctx context.Context, f wire.Frame) error {
	raw, err := f.Encode()
	if err != nil {
		return err
	}
	l.writing.Add(1)
	defer func() {
		l.wrote.Store(time.Now().UnixNano())
		l.writing.Add(-1)
	}()
	l.wmu.Lock()
	defer l.wmu.Unlock()
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.wait)
	defer cancel()
	sealed, err := l.tr.Seal(raw)
	if err != nil {
		return err
	}
	if err := l.conn.Write(wctx, websocket.MessageBinary, sealed); err != nil {
		l.drop()
		return err
	}
	return nil
}

// Close ends the link in order and waits for the peer's answer to the close
// frame, which a refusal does not: CloseWait says why. Once a broken rule or a
// failed read has ended the link, Close has nothing left to do and says so at
// once: measured before that, the plain `defer l.Close(…)` of a caller paid
// 3,9995 s on top of the second that Read had already paid, because the second
// close finds closing already swapped and waits in waitGoroutines for the
// goroutine of the first.
func (l *Link) Close(code websocket.StatusCode, reason string) error {
	// After the close, not before: a ping that is in the middle of its write
	// would be cut off by halt and the library would drop the connection hard,
	// and the close frame with its code and reason would never go out.
	defer l.halt()
	if l.ended.Load() {
		return nil
	}
	return l.conn.Close(code, reason)
}

// fail ends the link on a broken message; the reason is fixed text, never
// anything from the message.
func (l *Link) fail(reason string) {
	defer l.halt() // after the close frame, see Close
	if l.ended.Swap(true) {
		return
	}
	closeBounded(l.conn, websocket.StatusProtocolError, reason)
}

// drop ends the link without a close frame: after a read the library could not
// finish there is nothing left to say that it has not said itself, and nobody to
// wait for. CloseNow is the only way that really drops the socket, and the swap
// keeps it from meeting a close of ours that is already in flight — it would
// then wait in waitGoroutines instead of dropping anything, for as long as that
// function's own timer allows.
func (l *Link) drop() {
	l.halt()
	if l.ended.Swap(true) {
		return
	}
	_ = l.conn.CloseNow()
}

// closeBounded sends the close frame and gives the peer at most CloseWait to
// answer it. The frame is worth sending — a browser learns that it was refused
// and not that the network died — but the answer is not worth waiting five
// seconds for from someone who just broke the rules. The wait runs in its own
// goroutine because websocket.Close takes no context and the library hands out
// no way to drop the connection at the bound: closing is swapped once, so a
// CloseNow after it only waits again, and the step that drops the socket is
// unexported (vendor/github.com/coder/websocket/close.go). That goroutine ends
// on its own, but not inside five seconds: writeClose and waitCloseHandshake
// each take five, with waitGoroutines on top. The reader is free after CloseWait
// either way.
func closeBounded(conn *websocket.Conn, code websocket.StatusCode, reason string) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		// No channel of a browser is behind this (hence 0) and no round comes
		// after it either: this goroutine exists to put ONE close frame on a
		// socket that is being given up anyway. So a panic in the library's
		// close path has nothing left to repair -- what it must not do is end
		// the process, and the deferred close(done) above still runs, so the
		// caller comes back at once instead of waiting out CloseWait.
		defer func() { _ = guard.Hit(recover(), "link.closeBounded", 0) }()
		_ = conn.Close(code, reason)
	}()
	t := time.NewTimer(CloseWait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}
