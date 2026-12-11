import { spawn } from "node:child_process";
import { request } from "node:http";
import { connect, createServer } from "node:net";
import { setTimeout as sleep } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { test, expect } from "@playwright/test";
import { QUIET_MS, quietBound } from "./api.js";

// proxy() in mock/api.js hands everything that is not /api/ to php -S and the
// answer back to the browser. Held here without a browser, against a stand-in
// for php -S that answers one way per path and then breaks off the way a
// server can:
//
//   /short   announces 500 bytes, sends a few, then FIN
//   /nobody  announces 500 bytes, sends none, then FIN
//   /reset   sends the head and a few bytes, then RST
//   /ok      a whole answer, and so is every /ok-<name>
//   /slow    a whole answer, 450 ms late
//   /never?… and every path that ends in ?never
//            take the request and never answer (a path below /assets/ must
//            be a real file, or the mock answers 404 itself and never asks)
//
// MEASURED before the fix: /short and /nobody left the browser's answer open
// for good (pipe() never ends it once Node has dropped the cut answer without
// an "error" listener), and with /nobody not even the head had gone out - a
// page.goto waits its 30 s on that. /reset took the whole mock down: the
// request's "error" came after the head and writeHead(502) threw.
//
// This does NOT explain the WebKit goto timeout of run 47700200556: php -S
// sends "/" without a length, so only a reset could cut it, and the mock lived
// on there. It is what the proxy does with a broken answer, and nothing more.

const MOCK = fileURLToPath(new URL("./api.js", import.meta.url));
const HEAD = "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Type: text/html\r\n";

// arrived resolves when the stand-in has a request for /never: the mock has
// passed it on, so whatever the client does next happens while PHP is silent.
let arrived = () => {};

function standIn() {
  const server = createServer((s) => {
    s.on("error", () => {});
    s.once("data", (chunk) => {
      const path = chunk.toString("latin1").split(" ")[1];
      if (path.startsWith("/never?") || path.endsWith("?never")) { arrived(); return; }
      const bare = path.split("?")[0];
      if (bare === "/slow") { setTimeout(() => s.end(HEAD + "Content-Length: 2\r\n\r\nok"), 450); return; }
      if (bare === "/ok" || bare.startsWith("/ok-")) { s.end(HEAD + "Content-Length: 2\r\n\r\nok"); return; }
      s.write(HEAD + "Content-Length: 500\r\n\r\n" + (path === "/nobody" ? "" : "<!doctype html>"));
      setTimeout(() => (path === "/reset" ? s.resetAndDestroy() : s.end()), 50);
    });
  });
  return new Promise((ok) => server.listen(0, "127.0.0.1", () => ok(server)));
}

async function freePort() {
  const s = await standIn();
  const { port } = s.address();
  await new Promise((ok) => s.close(ok));
  return port;
}

// get answers "hang" if nothing ended within the bound, "error" if the answer
// broke off, else the status and body.
function get(port, path, headers = {}) {
  return new Promise((done) => {
    const t = setTimeout(() => { r.destroy(); done("hang"); }, 3000);
    const end = (v) => { clearTimeout(t); done(v); };
    const r = request({ host: "127.0.0.1", port, path, headers }, (res) => {
      let body = "";
      res.on("data", (c) => { body += c; });
      res.on("end", () => end(res.complete ? `${res.statusCode} ${body}` : "error"));
      res.on("error", () => end("error"));
    });
    r.on("error", () => end("error"));
    r.end();
  });
}

async function startMock(phpPort, env = {}, sink = (c) => { stderr += c; }) {
  const port = await freePort();
  const child = spawn(process.execPath, [MOCK], {
    env: { ...process.env, CD_MOCK_PORT: String(port), CD_PHP_PORT: String(phpPort), ...env },
    stdio: ["ignore", "pipe", "pipe"],
  });
  child.stderr.setEncoding("utf8");
  child.stderr.on("data", sink);
  await new Promise((ok, fail) => {
    child.stdout.on("data", (c) => { if (String(c).includes("mock api on")) ok(); });
    child.once("exit", () => fail(new Error("the mock did not start")));
  });
  return { port, child };
}

let php, mock;
let stderr = "";
test.beforeAll(async () => {
  php = await standIn();
  mock = await startMock(php.address().port);
});
test.afterAll(async () => {
  mock?.child.kill();
  await new Promise((ok) => php.close(ok));
});

// lineFor waits for the U28 trace line of one path (see the last case) and
// gives it back without the time it was written.
function lineFor(path) {
  const find = () => stderr.split("\n").find((l) => l.includes(` GET ${path} `));
  return new Promise((ok) => {
    const look = () => {
      const l = find();
      if (l !== undefined) { mock.child.stderr.off("data", look); ok(l.replace(/^\S+ /, "")); }
    };
    mock.child.stderr.on("data", look);
    look();
  });
}

// The fields of the trace that tell the places of U28 apart, held where they
// are set: PHP's head came, PHP's answer broke (Node calls a cut answer
// ECONNRESET as well as a reset), and whether a byte went to the client. Taken
// from what these cases wrote, not assumed: /short and /reset 136 bytes (head
// and the first piece), /nobody 0 - its head was never flushed.
const T = String.raw`\d\d:\d\d:\d\d\.\d{3}`;
const WROTE = { "/short": "[1-9]\\d*", "/nobody": "0", "/reset": "[1-9]\\d*" };
function traced(path) {
  return new RegExp(`^proxy: closed without finish GET ${path} req ${T} php-head ${T}`
    + ` php-end - php-error ECONNRESET bytesWritten ${WROTE[path]}$`);
}

for (const path of ["/short", "/nobody"]) {
  test(`an answer cut short (${path}) breaks off at once instead of hanging`, async () => {
    const t0 = Date.now();
    expect(await get(mock.port, path)).toBe("error");
    expect(Date.now() - t0, "well before any test timeout").toBeLessThan(2000);
    expect(await lineFor(path)).toMatch(traced(path));
  });
}

test("a reset after the head leaves the mock standing for the next request", async () => {
  expect(await get(mock.port, "/reset")).toBe("error");
  expect(mock.child.exitCode, "the mock is still running").toBe(null);
  expect(await get(mock.port, "/ok")).toBe("200 ok");
  expect(await lineFor("/reset")).toMatch(traced("/reset"));
});

// giveUp sends a request, waits until the stand-in for PHP holds it, and hangs
// up while PHP is still silent.
async function giveUp(path) {
  const there = new Promise((ok) => { arrived = ok; });
  const r = request({ host: "127.0.0.1", port: mock.port, path });
  r.on("error", () => {});
  r.end();
  await there;
  r.destroy();
}

// U28: an answer to the browser that closes without "finish" leaves one line
// in stderr, which is the job log - for every path but the font, which a
// browser lets go of all the time (12 of 17 lines in a green run).
// The font given up on and the clean request go first, so a line either wrote
// would stand in the pipe BEFORE the one for /never: once that one is here,
// every line written before it is here too - shown by order, not by waiting
// for a silence. The /ok round trip in between is what puts the font's close
// in front: the mock has handled the hang-up before it answers the next
// request.
test("an answer the client gave up on leaves exactly one line, a whole one none", async () => {
  const from = stderr.length;
  await giveUp("/assets/vendor/inter/InterVariable.woff2?never");
  expect(await get(mock.port, "/ok")).toBe("200 ok");
  const line = lineFor("/never");
  await giveUp("/never?secret=1");
  await line;
  const lines = stderr.split("\n");
  expect(lines.filter((l) => l.includes(" GET /ok ")), "a whole answer writes nothing").toEqual([]);
  expect(lines.filter((l) => l.includes("/inter/")), "the font writes nothing").toEqual([]);
  const never = stderr.slice(from).split("\n").filter((l) => l.includes("/never"));
  expect(never).toHaveLength(1);
  expect(never[0]).toMatch(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z proxy: closed without finish GET \/never req \d\d:\d\d:\d\d\.\d{3} php-head - php-end - php-error - bytesWritten \d+$/);
});

// The filter is as narrow as it says: only the font's own folder is spared.
// A language file (what a green run still writes), a module of
// /assets/vendor/ (noble-hashes is imported on demand, the kind of load the
// U28 hangs were) and a .woff2 outside the font's folder each leave their
// line. Shown by order again: the marker comes last, so once its line is
// here, the ones before it are here too or never come.
const SPARED_NOT = ["/assets/lang/de-desk.json", "/assets/vendor/noble-hashes/_blake.js", "/fonts/other.woff2"];
test("only the font's folder is spared: a language file, a vendor module and another .woff2 leave their line", async () => {
  for (const path of SPARED_NOT) await giveUp(`${path}?never`);
  expect(await get(mock.port, "/ok")).toBe("200 ok");
  const mark = lineFor("/mark");
  await giveUp("/mark?never");
  await mark;
  const lines = stderr.split("\n");
  for (const path of SPARED_NOT) {
    expect(lines.filter((l) => l.includes(` GET ${path} `)), path).toHaveLength(1);
  }
});

// post sends `size` bytes to path and gives back the status and the code of
// the CLOSE JSON, or "" where the answer has none.
function post(path, size) {
  return new Promise((done, fail) => {
    const r = request({ host: "127.0.0.1", port: mock.port, path, method: "POST",
      headers: { "Content-Type": "application/json" } }, (res) => {
      let body = "";
      res.on("data", (c) => { body += c; });
      res.on("end", () => {
        let code = "";
        try { code = JSON.parse(body).code ?? ""; } catch { /* no JSON: no code */ }
        done({ status: res.statusCode, code });
      });
    });
    r.on("error", fail);
    r.end(Buffer.alloc(size, 0x20));
  });
}

// session.MaxRequest of shared/session, written out and not taken from
// contracts/session.js: no case holds that copy against Go, so this number is
// the one anchor that turns red when the mock's bound moves on its own.
const MAX_REQUEST = 64 << 10;

// K377-1: a body over session.MaxRequest is E_TOOLARGE with 413 at the setup
// and at both login steps, which is what the API's httpapi.Body answers there
// - not the E_INTERNAL of a failure the mock could not name. A body of exactly
// MaxRequest bytes is still taken, as httpapi.Body takes it ("len(b) >
// session.MaxRequest"); what the path then makes of the spaces is its own
// business. The test door makes the installation fresh first, or the setup
// would be 404 before it ever read a byte.
test("a body over MaxRequest is E_TOOLARGE at the setup and at both login steps", async () => {
  expect((await post("/api/v1/mock?setup=1", 0)).status).toBeLessThan(300);
  for (const path of ["/api/v1/setup", "/api/v1/login/start", "/api/v1/login/finish"]) {
    const at = await post(path, MAX_REQUEST);
    expect(at.status, `${path} at the bound`).not.toBe(413);
    expect(at.code, `${path} at the bound`).not.toBe("E_TOOLARGE");
    expect(await post(path, MAX_REQUEST + 1), path).toEqual({ status: 413, code: "E_TOOLARGE" });
  }
});

// The mark is what makes E_TOOLARGE, not any failure: anything else that ends
// up in route()'s catch stays E_INTERNAL. A read that breaks off cannot show
// it - Node answers such a request 400 itself before the catch is reached
// (measured) - so this takes the test door that adds a passkey, which already
// parses its body: one space is no JSON.
test("any other failure behind a body stays E_INTERNAL", async () => {
  expect(await post("/api/v1/mock?addkey=anna", 1)).toEqual({ status: 500, code: "E_INTERNAL" });
});

// ------------------------------------------------- U28: silence and sockets

// The bound is read strictly: a typo falls back to 20 s instead of a bound
// that would write a line before every request.
test("CD_MOCK_QUIET_MS takes only a positive whole number", () => {
  expect(quietBound("300")).toBe(300);
  expect(quietBound("1")).toBe(1);
  for (const bad of [undefined, "", "0", "-5", "1.5", "300ms", " 300", "1e3", "0300", "9999999999"]) {
    expect(quietBound(bad), String(bad)).toBe(QUIET_MS);
  }
  expect(QUIET_MS).toBe(20000);
});

test.describe("silence", () => {
  // A mock of its own with a bound of 300 ms; the one above keeps 20 s, so its
  // cases never write these lines.
  const BOUND = 300;
  let quiet;
  let err = "";
  test.beforeAll(async () => {
    quiet = await startMock(php.address().port, { CD_MOCK_QUIET_MS: String(BOUND) }, (c) => { err += c; });
  });
  test.afterAll(() => quiet?.child.kill());

  // seen waits until a line of the quiet mock holds text, then gives back
  // every line that does, without the time it was written.
  function seen(text) {
    const all = () => err.split("\n").filter((l) => l.includes(text)).map((l) => l.replace(/^\S+ /, ""));
    return new Promise((ok) => {
      const look = () => {
        if (all().length > 0) { quiet.child.stderr.off("data", look); ok(all()); }
      };
      quiet.child.stderr.on("data", look);
      look();
    });
  }
  const html = { Accept: "text/html,application/xhtml+xml" };

  // (c): the page went out, then nothing came. The line after the silence
  // names the page with its in and out, and not its query. The request under
  // the bound before it writes nothing - shown by order: its line would stand
  // in front of the one waited for. An answer that takes longer than the bound
  // is no silence either: the clock runs from its finish, not its arrival.
  test("a silence after a page that went out names the page with in and out", async () => {
    expect(await get(quiet.port, "/slow")).toBe("200 ok");
    // The first request of a fresh mock follows no silence, only its start:
    // there is nothing before it to name. /slow answers 450 ms late, so a line
    // written at its arrival has long reached err by now.
    expect(err, "no line before the first request").not.toContain("before GET /slow");
    expect(await get(quiet.port, "/ok-under")).toBe("200 ok");
    expect(await get(quiet.port, "/ok-page?code=123456", html)).toBe("200 ok");
    expect(await get(quiet.port, "/ok-soon")).toBe("200 ok");
    await sleep(BOUND + 200);
    expect(await get(quiet.port, "/ok-after")).toBe("200 ok");
    const [line, ...more] = await seen(" before GET /ok-after;");
    expect(more).toEqual([]);
    expect(line).toMatch(new RegExp(`^mock: quiet \\d+ms before GET /ok-after; last GET /ok-soon out ${T};`
      + ` page GET /ok-page in ${T} out ${T} bytesWritten [1-9]\\d*$`));
    expect(Number(line.match(/quiet (\d+)ms/)[1])).toBeGreaterThanOrEqual(BOUND);
    expect(err, "no query in the log").not.toContain("123456");
    expect(err, "nothing under the bound").not.toMatch(/before GET \/ok-(under|page|soon);/);
  });

  // (d): the last thing before the silence is not a page - the page the line
  // names came before it.
  test("a silence names what came last, which is not the page", async () => {
    expect(await get(quiet.port, "/ok-p2", html)).toBe("200 ok");
    expect(await get(quiet.port, "/ok-other")).toBe("200 ok");
    await sleep(BOUND + 200);
    expect(await get(quiet.port, "/ok-d")).toBe("200 ok");
    const [line] = await seen(" before GET /ok-d;");
    expect(line).toMatch(new RegExp(`^mock: quiet \\d+ms before GET /ok-d; last GET /ok-other out ${T}; page GET /ok-p2 in ${T} out ${T} bytesWritten [1-9]\\d*$`));
  });

  // raw opens a socket to the quiet mock, writes text, keeps it open for ms
  // and closes it; it resolves once the mock has seen the close. Half open, so
  // a socket the mock ends first (the turned-away upgrade) still lives the ms.
  function raw(text, ms) {
    return new Promise((ok) => {
      const s = connect({ port: quiet.port, host: "127.0.0.1", allowHalfOpen: true }, () => {
        if (text !== "") s.write(text);
        setTimeout(() => s.end(), ms);
      });
      s.on("data", () => {});
      s.on("error", () => {});
      s.on("close", ok);
    });
  }

  // The second line: a connection that lived the bound and never carried a
  // request, empty or with half a head. A socket that carried a request, an
  // upgrade the mock turned away and an empty one under the bound write none -
  // they go first, so their lines would stand before the empty one's.
  test("a connection without a request writes one line, with what it read", async () => {
    await raw("GET /ok-kept HTTP/1.1\r\nHost: x\r\n\r\n", BOUND + 200);
    await raw("GET /api/v1/socket HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n", BOUND + 200);
    await raw("", 50);
    await raw("", BOUND + 200);
    const empty = await seen("connection without request");
    expect(empty).toHaveLength(1);
    expect(empty[0]).toMatch(new RegExp(`^mock: connection without request accepted ${T} closed ${T} bytesRead 0 bytesWritten 0$`));
    await raw("GET /ok-half HTTP/1.1\r\nHost: x\r\n", BOUND + 200);
    const both = await new Promise((ok) => {
      const look = () => {
        const l = err.split("\n").filter((x) => x.includes("connection without request"));
        if (l.length > 1) { quiet.child.stderr.off("data", look); ok(l); }
      };
      quiet.child.stderr.on("data", look);
      look();
    });
    expect(both).toHaveLength(2);
    // Node answers the half head itself (400) once the client ends it.
    expect(both[1]).toMatch(/ bytesRead [1-9]\d* bytesWritten \d+$/);
  });
});
