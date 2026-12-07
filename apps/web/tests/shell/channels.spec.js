import { test, expect, skipWithoutLogin } from "../fixtures/page.js";

// The mock API runs beside the web server (playwright.config.js) and answers
// with the same modules the shell uses.
//
// Every case here needs a Noise session, and a Noise session needs X25519 and
// Ed25519. Playwright's WebKit has neither, so the whole file skips there -
// MEASURED by doing the work a login does, never decided by the engine's name.
// No case here opens a desktop - they call net/testlink.js connectForTest() in
// the page. That builds a session the way a login does, down to
// proof.publicFromSeed (testlink.js:54), so the capability a login needs is the
// capability these need, and skipWithoutLogin is the right question. Measured on
// Firefox: connectForTest() answers OperationError there.
test.beforeEach(async ({ shell }) => {
  await skipWithoutLogin(shell);
});

test("a call channel returns its result", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    const me = await link.call("cd.desktop", "api", "me", null);
    link.close();
    return me;
  });
  expect(out.name).toBe("anna");
});

test("the shell never opens more channels than MaxSessionChannels", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const w = await import("/assets/js/contracts/wire.js");
    const link = await connectForTest();
    const open = [];
    for (let i = 0; i < w.MAX_SESSION_CHANNELS; i++) open.push(await link.openRaw("cd.desktop", "api", "apps"));
    let refused = false;
    try { await link.openRaw("cd.desktop", "api", "apps"); } catch { refused = true; }
    const count = link.channelCount();
    for (const c of open) c.close("ok");
    link.close();
    return { refused, count };
  });
  expect(out).toEqual({ refused: true, count: 64 });
});

// A number is free only once a CLOSE went each way (shared/README.md,
// "Schließen"): right after its own CLOSE the shell still counts the channel
// and refuses the next one itself, and the API's answer gives the number back.
// Event by event, no clock: the close and the next open run in ONE turn of the
// event loop, so no answer can have arrived in between - openNumber decides
// before the open's first await. The mock answers each frame in the order it
// came, and the link reads them in that order, so once a call sent after the
// CLOSE has its result, the answer to the CLOSE has been read as well.
test("a closed number is free only once the API answered its CLOSE", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const w = await import("/assets/js/contracts/wire.js");
    const link = await connectForTest();
    const open = [];
    for (let i = 0; i < w.MAX_SESSION_CHANNELS; i++) open.push(await link.openRaw("cd.desktop", "api", "apps"));
    const closed = open.pop().close("ok");
    const early = { count: link.channelCount(), code: "opened" };
    const next = link.openRaw("cd.desktop", "api", "apps").then((ch) => { open.push(ch); return "opened"; }, (e) => e.code);
    early.code = await next;
    await closed;
    const first = open.shift();
    await first.end();
    await first.result(w.MAX_CALL_RESULT);
    const late = { count: link.channelCount(), code: "opened" };
    try {
      open.push(await link.openRaw("cd.desktop", "api", "apps"));
    } catch (e) {
      late.code = e.code;
    }
    for (const c of open) c.close("ok");
    link.close();
    return { early, late };
  });
  // 64 counted, the closing one among them, and the shell itself said no.
  expect(out.early).toEqual({ count: 64, code: "E_LIMIT" });
  // The answer to the CLOSE and the finished call gave two numbers back.
  expect(out.late).toEqual({ count: 62, code: "opened" });
});

test("a result over MaxCallResult closes the channel with E_TOOLARGE", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    try {
      // The mock API sends 9 MiB for this action on purpose.
      await link.call("cd.users", "api", "log", { limit: 500, beforeTime: 1 });
      return "none";
    } catch (e) {
      return e.code;
    } finally {
      link.close();
    }
  });
  expect(out).toBe("E_TOOLARGE");
});

test("an end-to-end channel carries data the API cannot read", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    const seen = [];
    ch.onData((d) => seen.push(new TextDecoder().decode(d)));
    await ch.write(new TextEncoder().encode("cp -r\n"));
    await ch.end();
    const status = await ch.done();
    link.close();
    return { seen: seen.join(""), status: status.status, plaintextSeenByAPI: await link.mockSawPlaintext() };
  });
  expect(out.seen).toContain("cp -r");
  expect(out.status).toBe("ok");
  expect(out.plaintextSeenByAPI).toBe(false);
});

test("a result counts only when the channel ends with ok", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    try {
      // The mock API sends data and then closes with E_EXIT.
      await link.call("cd.store", "api", "sources", null, { failAfterData: true });
      return "none";
    } catch (e) {
      return e.code;
    } finally {
      link.close();
    }
  });
  expect(out).toBe("E_EXIT");
});

// THE TWO CASES BELOW ARE THE NONCE. An end-to-end channel seals inside
// itself, and until this was fixed nothing serialised that: shell/appframe.js
// doSend is a synchronous postMessage handler that calls
// Promise.resolve(s.write(b)) with no queue behind it, so two "send" messages
// of one app - or a "send" and an "end" - put two seals into ONE cipher state
// at once. CipherState.seal read this.n for the IV BEFORE its await and
// raised it AFTER, so both calls took the same number: one key, one IV, two
// plaintexts, which is the single failure AES-GCM does not survive. net/link.js
// says all of this in its own head and solves it for the transport of the
// LINK; the transport INSIDE a channel was not covered.
test("two overlapping writes on an end-to-end channel never take one nonce twice", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    // The nonce every seal is ENTERED with, written down at the door. A
    // number that shows up twice here IS the reuse, not a symptom of it.
    const inner = ch.transport;
    const realSeal = inner.seal.bind(inner);
    const used = [];
    inner.seal = (plain) => {
      used.push(inner.sendState.n);
      return realSeal(plain);
    };
    const enc = new TextEncoder();
    // No awaiting in between: this is the shape appframe's doSend produces.
    await Promise.all([ch.write(enc.encode("AAAA")), ch.write(enc.encode("BBBB"))]);
    link.close();
    return { count: used.length, distinct: new Set(used).size };
  });
  expect(out.count).toBe(2);
  expect(out.distinct).toBe(2);
});

test("two overlapping writes arrive unfalsified and in order", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    const seen = [];
    ch.onData((d) => seen.push(new TextDecoder().decode(d)));
    const enc = new TextEncoder();
    let status = "none", failed = null;
    try {
      await Promise.all([ch.write(enc.encode("AAAA")), ch.write(enc.encode("BBBB"))]);
      await ch.end();
      status = (await ch.done()).status;
    } catch (e) {
      // A reused nonce does not decrypt on the other side: the service ends
      // the channel instead of echoing, and that arrives here as a throw.
      failed = e && e.code ? e.code : String(e);
    }
    link.close();
    return { seen: seen.join(""), status, failed };
  });
  expect(out.failed).toBe(null);
  // The service is an echo, so both lines come back - and a Noise transport
  // reads in nonce order, so they come back in the order they were written.
  expect(out.seen).toBe("AAAABBBB");
  expect(out.status).toBe("ok");
});

// The service ends first: its inner END, EOF and CLOSE are out while the
// client's own EOF is still under way to it, and the client's CLOSE answer
// follows behind. The contract has the mock drop that EOF without an answer, as
// it drops everything for a channel after its own CLOSE; a mock that forgot the
// channel when its service ended took the EOF for a protocol error and shut the
// whole link, and the client - which fails every channel the moment the socket
// closes - reported "unreachable" for an answer that had already arrived. The
// mock takes the EOF 300 ms late here (holdEOF), so the order that a loaded
// machine produces now and then is the order of every run, and a second channel
// on the same link shows that the link is still standing.
test("a frame still under way when the service says CLOSE does not take the link down", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    const enc = new TextEncoder();
    const echo = async (text) => {
      await link.tellMock({ holdEOF: 300 });
      const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
      await ch.write(enc.encode(text));
      await ch.end();
      return new TextDecoder().decode(await ch.result(1 << 16));
    };
    let first = null, second = null, failed = null;
    try {
      first = await echo("AAAA");
      second = await echo("BBBB");
    } catch (e) {
      failed = e && e.code ? e.code : String(e);
    }
    link.close();
    return { first, second, failed };
  });
  expect(out.failed).toBe(null);
  expect(out.first).toBe("AAAA");
  expect(out.second).toBe("BBBB");
});

// THE SOCKET CLOSES BEHIND THE LAST FRAME. An API that is updated or restarted
// closes right after what it was still sending, and the client reads one
// message at a time: when the close event comes, the answer - a CLOSE "ok"
// among it - may be in hand and not yet read. The link used to fail every
// channel at that moment, so an action that had succeeded came out as
// "unreachable". The mock closes behind the service's end (closeAfter "end").
test("an answer that came before the socket closed is still delivered, and nothing is sent after the close", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    const ws = link.link.ws;
    const realSend = ws.send.bind(ws);
    let closed = false, sentAfterClose = 0;
    ws.send = (b) => { if (closed) sentAfterClose++; return realSend(b); };
    ws.addEventListener("close", () => { closed = true; });
    await link.tellMock({ closeAfter: "end" });
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    const seen = [];
    ch.onData((d) => seen.push(new TextDecoder().decode(d)));
    // Reading slowed to 150 ms a message, so that the close event is sure to
    // find the answer still in the inbox.
    const t = link.link.transport;
    const realOpen = t.open.bind(t);
    t.open = async (m) => { await new Promise((r) => setTimeout(r, 150)); return realOpen(m); };
    let status = "none", failed = null;
    try {
      await ch.write(new TextEncoder().encode("AAAA"));
      await ch.end();
      status = (await ch.done()).status;
    } catch (e) {
      failed = e && e.code ? e.code : String(e);
    }
    const wasClosed = closed;
    // done() is settled by the end of the service, a message or two before
    // the CLOSE that the pump still has to answer. The link ends itself once
    // it has read the last message it had.
    for (let i = 0; i < 100 && !link.link.dead; i++) await new Promise((r) => setTimeout(r, 20));
    const dead = link.link.dead;
    link.close();
    return { seen: seen.join(""), status, failed, wasClosed, sentAfterClose, dead };
  });
  expect(out.failed).toBe(null);
  expect(out.seen).toBe("AAAA");
  expect(out.status).toBe("ok");
  expect(out.wasClosed, "the socket really was closed before the answer was read").toBe(true);
  expect(out.dead, "the link ended once everything it had was read").toBe(true);
  // The pump answers a CLOSE with a CLOSE; with the socket gone that goes
  // nowhere, and the link must not even try.
  expect(out.sentAfterClose).toBe(0);
});

test("a socket that closes in the middle of a channel fails it with E_UNREACHABLE and does not hang", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    await link.tellMock({ closeAfter: "data" });
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    const seen = [];
    ch.onData((d) => seen.push(new TextDecoder().decode(d)));
    // Reading slowed to 150 ms a message, so that the close event is sure to
    // find the answer still in the inbox.
    const t = link.link.transport;
    const realOpen = t.open.bind(t);
    t.open = async (m) => { await new Promise((r) => setTimeout(r, 150)); return realOpen(m); };
    let failed = null;
    try {
      await ch.write(new TextEncoder().encode("AAAA"));
      await ch.done();
    } catch (e) {
      failed = e && e.code ? e.code : String(e);
    }
    link.close();
    return { seen: seen.join(""), failed };
  });
  // What had arrived was read first, and the channel that never got its end
  // is the one that fails.
  expect(out.seen).toBe("AAAA");
  expect(out.failed).toBe("E_UNREACHABLE");
});

// THE GRANT THE PUMP WOULD SEND. Reading a DATA frame tops the window up once
// half of it is used, and that top-up is a GRANT on the wire. With the socket
// gone it cannot be sent and costs nothing - the channel it belongs to is a
// real, open one whose data is still being delivered - so Link.send drops it
// without an error. The window is set so that the echo of 150 bytes is the
// frame that tops it up.
test("a grant the closed socket cannot carry is dropped, and the answer still arrives", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    await link.tellMock({ closeAfter: "end" });
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    ch.recvWindow = 240;
    ch.recvLeft = 240;
    const t = link.link.transport;
    const realOpen = t.open.bind(t);
    t.open = async (m) => { await new Promise((r) => setTimeout(r, 150)); return realOpen(m); };
    let result = null, failed = null;
    try {
      await ch.write(new TextEncoder().encode("A".repeat(150)));
      await ch.end();
      result = (await ch.result(1 << 16)).length;
    } catch (e) {
      failed = e && e.code ? e.code : String(e);
    }
    link.close();
    return { result, failed };
  });
  expect(out.failed).toBe(null);
  expect(out.result).toBe(150);
});

// WHAT STILL ANSWERS AFTER THE END. The socket closes in the middle of an open
// channel and the link is still reading what it had. From then on a send is
// answered by Link.afterEnd: a GRANT for a number the link holds is dropped
// quietly (the pump's own top-up); a GRANT for a number held nowhere is the
// shell's own fault and says so; what the app sends - DATA, EOF - is refused
// like on a dead link, never swallowed, because an app that wrote after the end
// has to hear that its bytes did not arrive.
test("after the socket has closed a send is dropped only for a grant the link holds", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const wire = await import("/assets/js/contracts/wire.js");
    const link = await connectForTest();
    const ws = link.link.ws;
    let closed = false;
    ws.addEventListener("close", () => { closed = true; });
    await link.tellMock({ closeAfter: "data" });
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    // Reading slowed, so the link is still draining when it is asked.
    const t = link.link.transport;
    const realOpen = t.open.bind(t);
    t.open = async (m) => { await new Promise((r) => setTimeout(r, 400)); return realOpen(m); };
    const code = async (p) => {
      try { await p; return null; } catch (e) { return e && e.code ? e.code : String(e); }
    };
    await ch.write(new TextEncoder().encode("AAAA"));
    for (let i = 0; i < 100 && !closed; i++) await new Promise((r) => setTimeout(r, 10));
    const grant = (number) => ({ type: wire.TYPE_GRANT, channel: number, payload: wire.grant(4096, null) });
    const res = {
      closed,
      ended: link.link.ended,
      dead: link.link.dead,
      known: await code(link.link.send(grant(ch.number))),
      unknown: await code(link.link.send(grant(4242))),
      write: await code(ch.write(new TextEncoder().encode("BBBB"))),
      end: await code(ch.end()),
    };
    link.close();
    return res;
  });
  expect(out.closed).toBe(true);
  expect(out.ended, "the link has noted the end").toBe(true);
  expect(out.dead, "and is still reading what it had").toBe(false);
  expect(out.known).toBe(null);
  expect(out.unknown).toBe("E_INTERNAL");
  expect(out.write).toBe("E_UNREACHABLE");
  expect(out.end).toBe("E_UNREACHABLE");
});

// W2. Channel.take() put every piece into this.chunks for a result() that
// never comes on a stream, and nothing took them out again: a terminal that
// prints for an hour kept every byte of it in the tab. There is no number to
// invent here - a stream is unbounded by nature, and a total bound would cut
// off exactly the session the stream is for. The fault is the collecting, so
// the rule is that whoever reads does not have to collect. MAX_CALL_RESULT
// stays where it is, on result().
test("a channel with a listener does not keep what it has handed over", async ({ shell }) => {
  const out = await shell.evaluate(async () => {
    const { connectForTest } = await import("/assets/js/net/testlink.js");
    const link = await connectForTest();
    const ch = await link.openE2E("org.sorglos.terminal", "terminal", "shell", { cols: 80, rows: 24 });
    const seen = [];
    ch.onData((d) => seen.push(new TextDecoder().decode(d)));
    const enc = new TextEncoder();
    // Five lines, the same five the task report measured.
    for (const line of ["one", "two", "three", "four", "five"]) {
      await ch.write(enc.encode(line));
    }
    for (let i = 0; i < 300 && seen.length < 5; i++) await new Promise((r) => setTimeout(r, 10));
    const held = ch.chunks.length, total = ch.total, limit = ch.limit;
    link.close();
    return { got: seen.join(""), seen: seen.length, held, total, limit: String(limit) };
  });
  // All five arrived, so all five were handed over.
  expect(out.seen).toBe(5);
  expect(out.got).toBe("onetwothreefourfive");
  // And none of them is still being held for a caller who never asks.
  expect(out.held).toBe(0);
  // The accounting is untouched: total still counts every byte, and a stream
  // still has no limit of its own - that is result()'s job, not take()'s.
  expect(out.total).toBe(19);
  expect(out.limit).toBe("Infinity");
});
