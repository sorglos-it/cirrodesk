import { test, expect, signIn, expectDesktop, skipWithoutLogin } from "../fixtures/page.js";

// The terminal - org.sorglos.terminal - in the fenced frame every app runs in.
//
// WHAT IS REAL HERE AND WHAT IS NOT, said first because it decides what these
// cases are worth. Real: the app's page, stylesheet and script come out of an
// archive whose checksum a store's signature vouches for, the shell opens a
// channel that stays open, the app writes to it and reads from it, and every
// byte that comes back goes on screen as text. Standing in: THE SERVICE. The
// controller has built it (apps/server-controller/classes/terminal/,
// "virtuelles Terminal"); it runs a shell on a pseudo terminal in the app's own
// container and answers with what the program wrote. It needs Linux, so
// shell/fake-link.js stands in - but since this task it stands in properly: it
// reads the app's frames with its own parser and echoes like a pty.
//
// SO WHAT IS NOT MEASURED ANYWHERE, and no case below pretends otherwise: that
// the real service answers at all, what `cp -r` says on the machine, how its
// output is split over the wire, and whether a real pty echo looks like the
// stand-in's.
//
// THE BRIEF'S FOUR CASES: three of them are here; its fourth was the
// calculator's, which no longer ships. What was added: the skip below, which every
// case that needs a desktop has (the brief had none, and four cases would have
// been red on an engine without Ed25519), and four more after the brief's own -
// an ending that is NOT an error, which is what lets the cut-off case fail for
// its own reason; the window closing on an open channel; the keyboard; the names
// a screen reader reads. The four at the FOOT of the file came later and are
// about the format of the channel; they have their own heading there, and so
// do the shell mechanisms that moved here from the calculator's file and the
// cases about raw keys and the screen (question 27) below them.
test.beforeEach(async ({ shell }) => {
  await skipWithoutLogin(shell);
  await signIn(shell);
  await expectDesktop(shell);
});

// winOf finds a window by the name in its title bar. NOT by any text the window
// holds: since task 25 the app store lists the Terminal among the apps of the
// store, so a window matched by its text is two windows.
const winOf = (shell, title) =>
  shell.locator(".win").filter({ has: shell.locator(".titlebar .t", { hasText: title }) });

async function terminal(shell) {
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal", exact: true }).click();
  const win = winOf(shell, "Terminal");
  await expect(win).toBeVisible();
  const frame = shell.frameLocator(".appframe");
  return { win, frame, out: frame.locator(".out"), input: frame.getByRole("textbox", { name: "Eingabe" }) };
}

// ready waits for the channel to be open. The field that takes the keys is
// disabled until it is - a command typed into a terminal that has no channel
// is a command the person thinks they sent - so this is the app's own answer
// to "are you connected".
async function ready(t) {
  await expect(t.input).toBeEnabled();
}

test("the terminal shows the output of the service", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  await t.input.fill("cp -r");
  await t.input.press("Enter");
  await expect(t.out).toContainText("cp: missing destination");
  // The line the person typed stands in front of the answer - and it is there
  // because the SERVICE sent it back, not because the app wrote it. The real
  // service runs a shell on a pseudo terminal (pty_linux.go), and a pty echoes
  // what is typed; an app that echoed as well would put every line on the
  // screen twice - and would put a password on it that the pty deliberately
  // kept quiet.
  await expect(t.out).toContainText("cp -r");
  // ONCE, and that is the fence under the sentence above: only the service
  // echoes. The answer to this line ("cp: missing destination ...") does not
  // hold the line itself, so a second "cp -r" on the screen could only come
  // from the app writing it as well - and that is what would put a password
  // there that the pty kept quiet.
  expect(await t.out.evaluate((e) => (e.textContent.match(/cp -r/g) ?? []).length)).toBe(1);
  // And the field that took the keys holds none of them: they went to the
  // shell the moment they were typed.
  await expect(t.input).toHaveValue("");
});

test("output from the service is never HTML", async ({ shell }) => {
  await shell.evaluate(() => { window.__cdTest.terminalOutput = "<img src=x onerror=alert(1)>"; });
  const t = await terminal(shell);
  await ready(t);
  await t.input.press("Enter");
  await expect(t.out).toContainText("<img src=x onerror=alert(1)>");
  expect(await t.out.locator("img").count()).toBe(0);
  // Nowhere on the page, not only in the output: a service's bytes must not
  // have become an element anywhere. The output holds rows, a row holds text
  // and the spans the app makes for colours and the cursor - each with a
  // class out of its own list and no other attribute.
  expect(await t.out.evaluate((e) => [...e.querySelectorAll("*")]
    .filter((n) => !["DIV", "SPAN"].includes(n.tagName)
      || [...n.attributes].some((a) => a.name !== "class")).length)).toBe(0);
  // The two scripts of the page are the shell's own, written in as data:
  // addresses; what an "<img ...>" out of an answer could have become is not
  // there at all.
  expect(await t.frame.locator("img, svg, iframe, object, embed").count()).toBe(0);
});

test("a cut-off stream is an error, and it says what the shell said", async ({ shell }) => {
  await shell.evaluate(() => { window.__cdTest.terminalCut = true; });
  const t = await terminal(shell);
  // TWO SENTENCES: what happened, and the reason the shell sent with it. Until
  // 23.10.2026 the second one was thrown away at three stations in a row, and
  // the person was left with the first alone (app.js, reason).
  await expect(t.frame.getByRole("alert"))
    .toHaveText("Die Verbindung wurde abgeschnitten. Dienst nicht erreichbar.");
  // And nothing more can be typed into a channel that is gone.
  await expect(t.input).toBeDisabled();
});

test("an open the shell could not make says the shell's own sentence", async ({ shell }) => {
  await shell.evaluate(() => {
    window.__cdTest.openFails = "Diese Anmeldung kann den Auftrag für diese App nicht unterschreiben. Bitte neu anmelden.";
  });
  const t = await terminal(shell);
  // THE WHOLE WAY, in one case: the open throws in the shell
  // (net/world.js), shell/appframe.js carries the sentence to the app instead
  // of replacing every failure with "Dienst nicht erreichbar."
  // (whyOpenFailed), and the app puts it on the screen behind its own
  // sentence. Measured on 23.10.2026, all three stations threw it away and the
  // person was left with the first sentence alone - and no red line anywhere,
  // because nothing had gone wrong uncaught.
  await expect(t.frame.getByRole("alert")).toHaveText(
    "Die Verbindung wurde abgeschnitten. "
    + "Diese Anmeldung kann den Auftrag für diese App nicht unterschreiben. Bitte neu anmelden.",
  );
  await expect(t.input).toBeDisabled();
});

test("a refused open says the sentence of its code, not the words of the error",
  async ({ shell }) => {
    await shell.evaluate(() => { window.__cdTest.openFailsCode = "E_CONFIRM"; });
    const t = await terminal(shell);
    // The CODE becomes the sentence - the German text of the contract
    // (wire.message) - and the words the error itself carried do not travel:
    // those are for a log, not for a window the person reads.
    await expect(t.frame.getByRole("alert"))
      .toHaveText("Die Verbindung wurde abgeschnitten. Bitte erneut bestätigen.");
    await expect(t.frame.getByRole("alert")).not.toContainText("fake-link");
  });

test("a refused open also says the reason the shell knows, over the app's window", async ({ shell }) => {
  await shell.evaluate(() => {
    window.__cdTest.openFails = "Nicht bestätigt. Die App wurde nicht geöffnet.";
  });
  const t = await terminal(shell);
  // THE REASON BELONGS TO THE SHELL, and that is the point of this case:
  // telling the app is not enough. Measured on 23.10.2026, the terminal that
  // was installed on the Debian machine had been built before there was a
  // reason to pass on, so it showed its own sentence and nothing else - while
  // the shell knew the reason all along.
  //
  // WHERE it is said moved with docs/gestaltung.md point 4: this reason
  // belongs to the Terminal, so it stands over the Terminal's own window and
  // not in the strip at the bottom edge, which is left for what no app owns.
  // The strip stays empty here, and that is asserted rather than assumed -
  // otherwise this case would pass on a shell that said it in both places.
  const win = shell.locator(".win").filter({ has: shell.locator(".titlebar .t", { hasText: "Terminal" }) });
  await expect(win.locator(".winback [role=alert]")).toHaveText(
    "Terminal: Nicht bestätigt. Die App wurde nicht geöffnet.",
  );
  await expect(shell.locator(".status")).toHaveText("");
  // AND IT WAITS FOR THE PERSON. That rule did not move with the place: an
  // error waits and the other two levels take themselves away. Measured on
  // 23.10.2026 the reason was gone before it had been read, so the popup
  // still has to be there after longer than the eight seconds those two get.
  await expect(win.locator(".winback")).toHaveCount(1);
  // The window stands and the app keeps its own sentence as well: the shell's
  // words are over it, not instead of it - one button takes them away and the
  // app's own sentence is underneath.
  await win.getByRole("button", { name: "Meldung schließen" }).click();
  await expect(win.locator(".winback")).toHaveCount(0);
  await expect(t.frame.getByRole("alert")).toContainText("Nicht bestätigt.");
});

test("an ending with no sentence says the one thing it knows", async ({ shell }) => {
  await shell.evaluate(() => {
    window.__cdTest.terminalCut = true;
    window.__cdTest.terminalSaid = "";
  });
  const t = await terminal(shell);
  // No sentence from the shell, no empty space behind the full stop: the app
  // says what it knows and nothing more.
  await expect(t.frame.getByRole("alert")).toHaveText("Die Verbindung wurde abgeschnitten.");
  await expect(t.input).toBeDisabled();
});

test("the same sentence twice is said once", async ({ shell }) => {
  await shell.evaluate(() => {
    window.__cdTest.terminalCut = true;
    window.__cdTest.terminalSaid = "Die Verbindung wurde abgeschnitten.";
  });
  const t = await terminal(shell);
  // The shell may send the very sentence this app would show on its own - a
  // code of the contract whose German text reads the same. Saying it twice is
  // one time too many (app.js, reason).
  await expect(t.frame.getByRole("alert")).toHaveText("Die Verbindung wurde abgeschnitten.");
});

test("a terminal that ended for being idle says so, and raises no alarm", async ({ shell }) => {
  // E_IDLE: the service ended the shell after a long quiet (P8). Nothing was
  // cut, so the app says what happened and how to go on - and not "Die
  // Verbindung wurde abgeschnitten.", which is what it said before the code
  // reached it. The shell's sentence is the one wire gives for E_IDLE.
  await shell.evaluate(() => {
    window.__cdTest.terminalCut = true;
    window.__cdTest.terminalSaid = "Nach langer Untätigkeit beendet.";
    window.__cdTest.terminalCode = "E_IDLE";
  });
  const t = await terminal(shell);
  await expect(t.frame.locator(".hint"))
    .toHaveText("Nach langer Untätigkeit beendet. Zum Weiterarbeiten das Fenster schließen und neu öffnen.");
  await expect(t.frame.getByRole("alert")).toHaveCount(0);
  await expect(t.frame.locator("body")).not.toContainText("abgeschnitten");
  await expect(t.input).toBeDisabled();
});

test("a terminal whose app another step holds says so, and raises no alarm", async ({ shell }) => {
  // E_BUSY: a restore, an activation or a removal holds the app, and the
  // controller started nothing (U52). Nothing was cut, so the app says what
  // is the matter and how to go on, not "abgeschnitten".
  await shell.evaluate(() => {
    window.__cdTest.terminalCut = true;
    window.__cdTest.terminalSaid = "Gerade belegt. Bitte in einem Moment erneut versuchen.";
    window.__cdTest.terminalCode = "E_BUSY";
  });
  const t = await terminal(shell);
  await expect(t.frame.locator(".hint")).toHaveText(
    "Die App ist gerade belegt: Ein anderer Schritt hält sie. Zum Weiterarbeiten das Fenster schließen und neu öffnen.");
  await expect(t.frame.getByRole("alert")).toHaveCount(0);
  await expect(t.frame.locator("body")).not.toContainText("abgeschnitten");
  await expect(t.input).toBeDisabled();
});

test("a stream that ends with ok is not an error", async ({ shell }) => {
  // The other half of the case above, and the one that makes it able to fail:
  // the app must not cry "cut" at every ending. Strg+D on an empty line goes
  // to the shell as the byte 4, the shell ends, and the stand-in answers that
  // with "ok", as the service does when its shell has exited.
  const t = await terminal(shell);
  await ready(t);
  await t.input.fill("cp -r");
  await t.input.press("Enter");
  await expect(t.out).toContainText("cp: missing destination");
  await t.input.press("Control+d");
  await expect(t.input).toBeDisabled();
  await expect(t.frame.locator(".hint")).toContainText("Die Verbindung ist beendet.");
  await expect(t.frame.getByRole("alert")).toHaveCount(0);
});

test("the window closing takes the channel with it", async ({ shell }) => {
  // A channel nobody reads any more still counts against the session's bound and
  // leaves a service running on the other side. Counted on the stand-in's own
  // number - how many of the terminal's channels the shell has closed - and not
  // on anything about the window: a case that only looked at the window would go
  // green against a shell that never closes a channel at all.
  const t = await terminal(shell);
  await ready(t);
  expect(await shell.evaluate(() => window.__cdStreamsClosed)).toBe(0);
  const opened = await shell.evaluate(() => window.__cdChannelsOpened);
  await t.win.getByRole("button", { name: "Schließen" }).click();
  await expect(t.win).toHaveCount(0);
  await expect(shell.locator(".appframe")).toHaveCount(0);
  await expect.poll(() => shell.evaluate(() => window.__cdStreamsClosed)).toBe(1);
  // And the next window opens a channel of its own instead of finding the old
  // one: the app's numbers start at one again in a document that is new.
  const again = await terminal(shell);
  await ready(again);
  expect(await shell.evaluate(() => window.__cdChannelsOpened)).toBeGreaterThan(opened);
  expect(await shell.evaluate(() => window.__cdStreamsClosed)).toBe(1);
});

test("the terminal can be worked with the keyboard alone", async ({ shell }) => {
  // The field has the focus as soon as there is a channel, so somebody who
  // never touches a mouse can type and press Enter and be done.
  const t = await terminal(shell);
  await ready(t);
  await expect(t.input).toBeFocused();
  await shell.keyboard.type("ls");
  await shell.keyboard.press("Enter");
  await expect(t.out).toContainText("ls");
  await expect(t.out).toContainText("command not found");
});

test("every control of the terminal has a name a screen reader can read", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  const nameless = await t.frame.locator("button, input, textarea").evaluateAll((cs) => cs
    .filter((c) => !(c.getAttribute("aria-label") || c.textContent || "").trim())
    .map((c) => c.className || c.tagName));
  expect(nameless).toEqual([]);
  // The output is a log: lines are added at the end and stay. A reader has to
  // be told that, and told when something arrives.
  await expect(t.out).toHaveAttribute("role", "log");
  await expect(t.out).toHaveAttribute("aria-live", "polite");
});

// ---------------------------------------------------------------------------
// THE FORMAT OF THE CHANNEL (contract point 29, decided by the controller on
// 12.10.2026 and agreed with this session). Every frame carries its own
// length: one byte kind, two bytes length big endian, then the payload. The
// reason is measured, not chosen - serve.shellInput hands the inner messages
// on as one byte STREAM, so the boundary of a message is gone by the time the
// service sees it, and a keys frame without a length has no end.
//
// WHAT THESE FOUR CASES MEASURE AND WHAT THEY DO NOT. The expected bytes below
// are written out by hand from apps/server-controller/classes/terminal/
// terminal.go on main; the stand-in in shell/fake-link.js reads them with its
// own parser, written from the same file and importing nothing of the app's.
// So what is measured is that two independent readings of the contract meet -
// NOT that the real service answers, and not that a real pty echoes. Both need
// the controller's service on a Linux machine.
const TermKeys = 1;             // terminal.KindKeys
const TermResize = 2;           // terminal.KindResize
const MAX_KEYS = 16 << 10;      // terminal.MaxKeys
const MAX_DIM = 2000;           // terminal.MaxDim

// framesOf and rawOf read the stand-in's two records: the frames it parsed and
// the bytes of every write before any parser touched them.
const framesOf = (shell) => shell.evaluate(() => window.__cdTermFrames);
const rawOf = (shell) => shell.evaluate(() => window.__cdTermRaw);

// noBadFrame is the fence under every case here: the stand-in is as strict as
// the controller (pumpIn ends the run on the first frame that is none), so a
// frame the service could not read shows up as this one entry - and the
// channel is gone.
function noBadFrame(frames) {
  expect(frames.filter((f) => f.kind === "bad")).toEqual([]);
}

test("the first thing the terminal sends is the window size, byte for byte", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  await expect.poll(async () => (await rawOf(shell)).length).toBeGreaterThan(0);
  const raw = await rawOf(shell);
  // Kind 2, length 4, then cols and rows as uint16 big endian. The size has to
  // go first and it has to go at all: terminal.go reads no params, so a size
  // frame is the ONLY way the service learns how wide the window is.
  expect(raw[0].slice(0, 3)).toEqual([TermResize, 0, 4]);
  expect(raw[0].length).toBe(7);
  const cols = (raw[0][3] << 8) | raw[0][4];
  const rows = (raw[0][5] << 8) | raw[0][6];
  expect(cols).toBeGreaterThanOrEqual(1);
  expect(rows).toBeGreaterThanOrEqual(1);
  expect(cols).toBeLessThanOrEqual(MAX_DIM);
  expect(rows).toBeLessThanOrEqual(MAX_DIM);
  // And the other side read those same bytes as one size frame, with the same
  // two numbers. Both halves are needed: the first says what went out, this
  // says that a reader of the contract gets the numbers back out of it.
  const frames = await framesOf(shell);
  noBadFrame(frames);
  expect(frames[0]).toEqual({ kind: "resize", len: 4, cols, rows });
});

test("typed text and the Enter key go out as keys frames, byte for byte", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  await t.input.fill("ls");
  await t.input.press("Enter");
  await expect(t.out).toContainText("command not found");
  const keys = (await rawOf(shell)).filter((f) => f[0] === TermKeys);
  // 1, length 2, "ls" - and then 1, length 1, the carriage return an xterm
  // sends for Enter (the pty makes it a line break). Written out as the
  // numbers they are, so the header and the payload are both nailed down by
  // one comparison: a length that counted characters, or counted the header
  // in, is a different array.
  expect(keys).toEqual([[TermKeys, 0, 2, 0x6c, 0x73], [TermKeys, 0, 1, 0x0d]]);
  noBadFrame(await framesOf(shell));
});

test("a line longer than one frame is split, and every frame keeps the bound", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  const long = "x".repeat(20000);
  await t.input.fill(long);
  await t.input.press("Enter");
  // 20000 bytes of a paste: one full frame and the rest, then Enter on its
  // own. BOTH numbers stand here - a case that only held the upper bound would
  // stay green for a sender that cut every frame to one byte.
  await expect.poll(async () => (await framesOf(shell)).filter((f) => f.kind === "keys").length).toBe(3);
  const frames = await framesOf(shell);
  noBadFrame(frames);
  const keys = frames.filter((f) => f.kind === "keys");
  expect(keys.map((f) => f.len)).toEqual([MAX_KEYS, 20000 - MAX_KEYS, 1]);
  // And an empty frame is not a frame: ParseFrame refuses n == 0 for keys, so a
  // sender that padded or flushed an empty rest would kill the channel.
  expect(keys.filter((f) => f.len === 0)).toEqual([]);
  // Nothing was lost or doubled at the seam between the two frames: the
  // stand-in echoes what it was given, the way a pty does, so the whole line
  // stands back on the screen in ONE unbroken run of 20000 - which is what a
  // cut at the wrong byte would break. The run wraps over full rows, and full
  // rows follow each other without a gap in the text of the output. (It stands there twice over: the echo,
  // and once more inside the "command not found" line. That is the stand-in's
  // doing, so the run is what is held here, not a count.)
  await expect.poll(() => t.out.evaluate((e, n) => e.textContent.includes("x".repeat(n)), 20000)).toBe(true);
});

test("a window wider than the service allows is reported as the limit", async ({ shell }) => {
  await shell.setViewportSize({ width: 1800, height: 1000 });
  const t = await terminal(shell);
  await ready(t);
  // One character made tiny, so the box really measures more columns than a
  // size frame can carry. The clamp is measured THROUGH the app's own
  // measurement, not past it with a hook - and without it the stand-in refuses
  // the frame (cols > MaxDim ends the run), which is what the real service
  // does.
  await t.out.evaluate((e) => { e.style.fontSize = "1px"; e.style.lineHeight = "1px"; });
  const before = (await framesOf(shell)).length;
  // Maximizing is how a person makes a window wide, and it is what gives the
  // frame inside a new size at all: a resize event reaches the app only when
  // ITS box changes, not when the page around it does.
  await t.win.getByRole("button", { name: "Maximieren" }).click();
  await expect.poll(async () => (await framesOf(shell)).length).toBeGreaterThan(before);
  const frames = await framesOf(shell);
  noBadFrame(frames);
  const last = frames.filter((f) => f.kind === "resize").at(-1);
  expect(last.cols).toBe(MAX_DIM);
  // The rows are NOT clamped here, and that is the other side of the same
  // fence: a sender that answered the limit for everything would pass a case
  // that only looked at the columns.
  expect(last.rows).toBeLessThan(MAX_DIM);
  expect(last.rows).toBeGreaterThanOrEqual(1);
});

// ---- shell mechanisms, measured on the terminal --------------------------
//
// These cases stood in calc.spec.js until the calculator stopped shipping.
// They are about the frame and the shell, not about any app's own work, so
// they moved to the one app that still runs in the frame.

test("the keyboard belongs to the window in front", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  await expect(t.input).toBeFocused();
  await shell.keyboard.type("5");
  // Raw keys: what reached the app is what went to the shell, key by key.
  await expect.poll(() => keysOf(shell)).toEqual(["5"]);
  // A second window takes the focus; the terminal behind it must not eat the
  // keys meant for that one. The app has a document of its own, and a document
  // that does not hold the focus is handed no keys.
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "App-Store", exact: true }).click();
  await shell.keyboard.press("7");
  // And it gets them back when it is in front again: a click into the screen
  // gives the keyboard to the terminal.
  await t.win.locator(".titlebar").click();
  await t.out.click();
  await expect(t.input).toBeFocused();
  await shell.keyboard.press("8");
  await expect.poll(() => keysOf(shell)).toEqual(["5", "8"]);
});

test("typing into the start menu's search does not reach the app", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  await expect(t.input).toBeFocused();
  await shell.keyboard.type("5");
  // The open menu takes the keyboard to its search field, and the app's
  // document is not where it is any more.
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.keyboard.type("777");
  await expect(shell.locator("#smsearch")).toHaveValue("777");
  expect(await keysOf(shell)).toEqual(["5"]);
});

test("a closed app leaves nothing of itself in the shell", async ({ shell }) => {
  // An app listens in its own document, so the number of keydown listeners on
  // the shell's window is ZERO at every moment: the shell never hears a key of
  // an app. What takes the app's listeners away is the window taking the whole
  // document with it, which is what the frame count below says.
  await shell.evaluate(() => {
    window.__keydowns = 0;
    const add = window.addEventListener.bind(window);
    const rm = window.removeEventListener.bind(window);
    window.addEventListener = (t, ...rest) => { if (t === "keydown") window.__keydowns++; return add(t, ...rest); };
    window.removeEventListener = (t, ...rest) => { if (t === "keydown") window.__keydowns--; return rm(t, ...rest); };
  });
  for (let round = 0; round < 3; round++) {
    const t = await terminal(shell);
    await ready(t);
    await expect(shell.locator(".appframe")).toHaveCount(1);
    expect(await shell.evaluate(() => window.__keydowns)).toBe(0);
    await expect(t.input).toBeFocused();
    await shell.keyboard.type(String(round));
    await expect.poll(async () => (await keysOf(shell)).at(-1)).toBe(String(round));
    await t.win.getByRole("button", { name: "Schließen" }).click();
    await expect(t.win).toHaveCount(0);
    await expect(shell.locator(".appframe")).toHaveCount(0);
    expect(await shell.evaluate(() => window.__keydowns)).toBe(0);
  }
  // And nothing is left over: a fresh window starts empty, and the key pressed
  // while no window stood reached nobody.
  await shell.keyboard.press("7");
  const again = await terminal(shell);
  await ready(again);
  await expect(again.input).toHaveValue("");
  expect(await keysOf(shell)).toEqual(["0", "1", "2"]);
});

test("the app is painted in the shell's colours, and follows when they change", async ({ shell }) => {
  // The shell writes the theme on <html> of the app's document before the first
  // paint; afterwards the app follows through cd.onTheme. The shell's own
  // document carries no design until somebody chooses (docs/gestaltung.md
  // point 7), so the frame is handed the design actually on screen, and the
  // fixture's machine is light (playwright.config.js).
  const t = await terminal(shell);
  await expect(shell.locator("html")).not.toHaveAttribute("data-theme", /.*/);
  await expect(t.frame.locator("html")).toHaveAttribute("data-theme", "light");
  await shell.getByRole("button", { name: "Design wechseln" }).click();
  await expect(shell.locator("html")).toHaveAttribute("data-theme", "dark");
  await expect(t.frame.locator("html")).toHaveAttribute("data-theme", "dark");
  // The accent is a colour no stylesheet can read out of an attribute: the
  // app writes it into a property of its own.
  const accent = await t.frame.locator("html").evaluate((h) =>
    getComputedStyle(h).getPropertyValue("--accent").trim());
  expect(accent).toMatch(/^#[0-9a-fA-F]{3,8}$/);
});

test("the app is told the shell's language", async ({ shell }) => {
  // Whatever lang.js chose is what the frame must carry - read from the shell,
  // not written down here.
  const t = await terminal(shell);
  await ready(t);
  const want = await shell.evaluate(async () => (await import("/assets/js/shell/lang.js")).language());
  expect(["de", "en", "fr", "it", "es"]).toContain(want);
  await expect(t.frame.locator("html")).toHaveAttribute("lang", want);
  expect(await t.frame.locator("html").evaluate(() => window.cd.lang)).toBe(want);
});

// ---------------------------------------------------------------------------
// RAW KEYS AND THE SCREEN (question 27, decided 24.10.2026: raw keys instead
// of a line field). What decided it is the first case: a password a program
// asks for with the echo off stands on no screen.

// keysOf is the text of every keys frame the stand-in read, in order.
const keysOf = async (shell) => (await framesOf(shell)).filter((f) => f.kind === "keys").map((f) => f.text);

test("a password the shell does not echo stands nowhere on the page", async ({ shell }) => {
  // The pty with its echo off, as sudo and passwd switch it, and an answer
  // that does not repeat the line.
  await shell.evaluate(() => {
    window.__cdTest.terminalEcho = false;
    window.__cdTest.terminalOutput = "Passwort angenommen.\n";
  });
  const t = await terminal(shell);
  await ready(t);
  // The keyboard of the page goes where the focus is, and WebKit puts it into
  // the field a frame after the channel opens (#288): typed sooner, the first
  // letters go nowhere (PR run of 668a3499: "", "im", "heim").
  await expect(t.input).toBeFocused();
  await shell.keyboard.type("geheim");
  await shell.keyboard.press("Enter");
  await expect(t.out).toContainText("Passwort angenommen.");
  // It went out - key by key, as typed ...
  expect((await keysOf(shell)).join("")).toBe("geheim\r");
  // ... and stands nowhere: not in the output, not in the field that took
  // the keys, not anywhere in the app's document. Under the line field it
  // stood in that field until Enter.
  await expect(t.out).not.toContainText("geheim");
  await expect(t.input).toHaveValue("");
  expect(await t.frame.locator("body").evaluate((b) => b.innerText.includes("geheim"))).toBe(false);
});

test("keys that are no character go out as an xterm sends them", async ({ shell }) => {
  const t = await terminal(shell);
  await ready(t);
  for (const k of ["ArrowUp", "ArrowLeft", "Home", "Delete", "PageDown", "F5", "Tab", "Shift+Tab",
    "Escape", "Backspace", "Control+c", "Control+l"]) {
    await t.input.press(k);
  }
  await expect.poll(async () => (await keysOf(shell)).length).toBe(12);
  expect(await keysOf(shell)).toEqual([
    "\x1b[A", "\x1b[D", "\x1b[H", "\x1b[3~", "\x1b[6~", "\x1b[15~", "\t", "\x1b[Z",
    "\x1b", "\x7f", "\x03", "\x0c",
  ]);
  // Tab and Esc are the shell's now: the keyboard stays with the terminal.
  await expect(t.input).toBeFocused();
});

test("a program that asks for application cursor keys gets them", async ({ shell }) => {
  // vi and less switch the cursor keys to ESC O; the app follows what the
  // program asked for, not a fixed table. The key is pressed once the marker
  // after the switch stands on the screen: feed() takes the switch before it
  // draws what follows, so then the mode holds (run 47682162613 pressed it
  // before the answer had arrived and got "\x1b[A").
  await shell.evaluate(() => { window.__cdTest.terminalOutput = "\x1b[?1hbereit"; });
  const t = await terminal(shell);
  await ready(t);
  await t.input.press("Enter");
  await expect(t.out).toContainText("bereit");
  await t.input.press("ArrowUp");
  await expect.poll(async () => (await keysOf(shell)).at(-1)).toBe("\x1bOA");
});

test("the screen draws what the shell sends, not what it was sent", async ({ shell }) => {
  // A carriage return goes back to the start of the row and overwrites; a
  // backspace goes back one; a colour is a class; an erase takes the rest of
  // the row away. A screen that appended text would show all of it.
  await shell.evaluate(() => {
    window.__cdTest.terminalOutput = "abcdef\r12\nxyz\b\bQ\n\x1b[31mrot\x1b[0m weg\x1b[3D\x1b[K\n";
  });
  const t = await terminal(shell);
  await ready(t);
  await t.input.press("Enter");
  await expect(t.out).toContainText("12cdef");
  await expect(t.out).not.toContainText("abcdef");
  await expect(t.out).toContainText("xQz");
  await expect(t.out.locator("span.f1")).toHaveText("rot");
  await expect(t.out).not.toContainText("weg");
});

test("a full-screen program leaves the screen as it found it", async ({ shell }) => {
  // vi switches to the alternate screen and back. What it drew there must not
  // stay on the screen or in the history above it.
  await shell.evaluate(() => {
    window.__cdTest.terminalOutput = "\x1b[?1049h\x1b[2J\x1b[HVI-INHALT\x1b[?1049l";
  });
  const t = await terminal(shell);
  await ready(t);
  await t.input.fill("vorher");
  await t.input.press("Enter");
  await expect(t.out).toContainText("vorher");
  await expect.poll(async () => (await keysOf(shell)).length).toBe(2);
  await expect(t.out).not.toContainText("VI-INHALT");
});

test("the terminal answers where its cursor is", async ({ shell }) => {
  // Some programs ask (ESC [ 6 n) and wait for the answer; an xterm gives it
  // as row;column, counted from one.
  await shell.evaluate(() => { window.__cdTest.terminalOutput = "\x1b[3;7H\x1b[6n"; });
  const t = await terminal(shell);
  await ready(t);
  await t.input.press("Enter");
  await expect.poll(async () => (await keysOf(shell)).at(-1)).toBe("\x1b[3;7R");
});

test("a paste is text, never keys", async ({ shell }) => {
  // A line copied from a web page can carry an ESC; sent as it is, it would
  // drive vi or the shell's line editor - and "ESC [ 2 0 1 ~" is the way out
  // of a bracketed paste. Control characters leave a paste, the C1 set too
  // (U+009B is a CSI by itself); Tab stays, and a line break is Enter.
  const t = await terminal(shell);
  await ready(t);
  await t.input.fill("echo a\x1b[201~b\x03c\tq\u009b201~\u0085\u0080\u009fd\nls");
  await expect.poll(async () => (await keysOf(shell)).join("")).toBe("echo a[201~bc\tq201~d\rls");
});

test("an ESC inside a sequence starts the next one", async ({ shell }) => {
  // As in the VT state machine: the broken sequence is dropped, the ESC is
  // kept. Dropped with it, "[32m" would stand on the screen as text.
  await shell.evaluate(() => { window.__cdTest.terminalOutput = "\x1b[31\x1b[32mgrün\x1b[0m"; });
  const t = await terminal(shell);
  await ready(t);
  await t.input.press("Enter");
  await expect(t.out.locator("span.f2")).toHaveText("grün");
  await expect(t.out).not.toContainText("[32m");
});

test("a colour past the sixteen is the default, not the one before", async ({ shell }) => {
  // Only the first 16 of 256 colours are drawn (shortcut in app.js); a higher
  // one must not leave the previous colour standing.
  await shell.evaluate(() => {
    window.__cdTest.terminalOutput = "\x1b[31;41mA\x1b[38;5;196;48;5;21mB\x1b[38;5;9mC\x1b[0m";
  });
  const t = await terminal(shell);
  await ready(t);
  await t.input.press("Enter");
  await expect(t.out.locator("span.f9")).toHaveText("C");
  await expect(t.out.locator("span.f1")).toHaveText("A");
  await expect(t.out.locator("span.b1")).toHaveText("A");
});

test("the keys a soft keyboard lacks are there on a touch screen", async ({ shell }) => {
  // The row is shown only for a coarse pointer (app.css), which the desktop
  // engines of this suite are not; its buttons are measured by what they
  // send, which is the same whoever presses them.
  const t = await terminal(shell);
  await ready(t);
  await t.frame.locator(".bar").evaluate((bar) => {
    for (const b of bar.querySelectorAll("button")) b.click();
  });
  await expect.poll(() => keysOf(shell)).toEqual(["\x1b", "\t", "\x03", "\x1b[D", "\x1b[A", "\x1b[B", "\x1b[C"]);
});

test("every colour a program may ask for can be read, in both designs", async ({ shell }) => {
  // WCAG 4.5:1 against the screen's own background, measured on what the
  // browser computed and not on the numbers in the stylesheet.
  const t = await terminal(shell);
  await ready(t);
  const worst = () => t.out.evaluate((out) => {
    const rgb = (s) => s.match(/\d+(\.\d+)?/g).slice(0, 3).map(Number);
    const lum = (c) => {
      const v = c.map((x) => x / 255).map((x) => (x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4));
      return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
    };
    const bgColor = getComputedStyle(out).backgroundColor;
    const bg = lum(rgb(bgColor));
    const low = [];
    for (let i = 0; i < 16; i++) {
      const s = document.createElement("span");
      s.className = "f" + i;
      out.append(s);
      const color = getComputedStyle(s).color;
      s.remove();
      const fg = lum(rgb(color));
      const ratio = (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05);
      if (ratio < 4.5) low.push(`f${i} ${color} on ${bgColor}: ${ratio.toFixed(2)}`);
    }
    return low;
  });
  await expect(t.frame.locator("html")).toHaveAttribute("data-theme", "light");
  expect(await worst()).toEqual([]);
  await shell.getByRole("button", { name: "Design wechseln" }).click();
  await expect(t.frame.locator("html")).toHaveAttribute("data-theme", "dark");
  expect(await worst()).toEqual([]);
});

// FUZZ: what a service writes is input from outside (CLAUDE.md, "jeder Parser
// bekommt einen Fuzz-Test"). Random answers, heavy in the characters control
// sequences are made of, are fed to one screen through the stand-in; the
// screen must throw nothing, keep its size, keep its history bounded and still
// draw the next answer. Seeded, so a red run can be run again as it was.
test("the screen survives whatever the service writes", async ({ shell }) => {
  test.setTimeout(120_000);
  const t = await terminal(shell);
  await ready(t);
  await t.out.evaluate(() => {
    window.__errs = [];
    window.addEventListener("error", (e) => window.__errs.push(String(e.message)));
  });
  const ALPHABET = ["\x1b", "\x1b", "[", "[", "]", "?", ";", ";", "0", "1", "2", "5", "9", "99999999",
    "P", "\\", "\x07", "\r", "\n", "\b", "\t", "m", "H", "J", "K", "L", "M", "r", "h", "l", "A", "B",
    "C", "D", "@", "P", "X", "S", "T", "n", "c", "s", "u", "7", "8", "x", "é", "中", "1049", "38", "48"];
  let seed = 20261206;
  const rand = () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let r = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    r ^= r + Math.imul(r ^ (r >>> 7), 61 | r);
    return ((r ^ (r >>> 14)) >>> 0) / 4294967296;
  };
  const ROUNDS = 150;
  for (let round = 0; round < ROUNDS; round++) {
    // The first round is the worst case by hand: every count the service can
    // give, as large as a parameter can be.
    const text = round === 0
      ? "\x1b[99999999L\x1b[99999999M\x1b[99999999@\x1b[99999999P\x1b[99999999X\x1b[99999999S"
        + "\x1b[99999999T\x1b[99999999;99999999H\x1b[99999999;99999999r\x1b[99999999A\x1b[Hgeschafft"
        + "\x1b[1;".repeat(40)
      : Array.from({ length: Math.floor(rand() * 300) }, () => ALPHABET[Math.floor(rand() * ALPHABET.length)]).join("");
    // Now and then the window changes size, at random and without waiting, so
    // the new grid lands somewhere in the middle of what the service writes
    // (review of #296, B1: a saved cursor outlived a smaller screen, and a
    // fuzz that never resizes cannot find that).
    if (round > 0 && rand() < 0.2) {
      await t.out.evaluate((out, px) => {
        out.style.fontSize = `${px}px`;
        window.dispatchEvent(new Event("resize"));
      }, 8 + Math.floor(rand() * 20));
    }
    await shell.evaluate((s) => { window.__cdTest.terminalOutput = s; }, text);
    const start = Date.now();
    await t.input.press("Enter");
    // Bounded in TIME, not only in memory: a parameter is cut to 65535 and
    // every count again to the screen. One sequence of each kind costs little
    // even with only the first fence; the case above, with three hundred of
    // each, is the one that needs the second. Timed by the clock (see there).
    if (round === 0) {
      await expect(t.out).toContainText("geschafft");
      expect(Date.now() - start).toBeLessThan(3000);
    }
  }
  // Whatever state the last answer left: end any string, reset, then a line
  // a shell would write. It has to be on the screen.
  await shell.evaluate(() => { window.__cdTest.terminalOutput = "\x07\x1b\\\x1bcnoch da\n"; });
  await t.input.press("Enter");
  await expect(t.out).toContainText("noch da");
  expect(await t.out.evaluate(() => window.__errs)).toEqual([]);
  // Every row of the screen as wide as the service was told (the history
  // keeps the widths it had: no reflow), and the history within its bound of
  // 1000 lines above the screen. Polled: the last resize settles 80 ms late.
  let size;
  let shape;
  await expect.poll(async () => {
    size = (await framesOf(shell)).filter((f) => f.kind === "resize").at(-1);
    shape = await t.out.evaluate((out, n) => ({
      rows: out.children.length,
      widths: [...new Set([...out.children].slice(-n).map((d) => d.textContent.length))],
    }), size.rows);
    return JSON.stringify({ widths: shape.widths, expected: [size.cols] });
  }).toMatch(/"widths":(\[\d+\]),"expected":\1}/);
  expect(shape.rows).toBeLessThanOrEqual(size.rows + 1000);
  expect(shape.rows).toBeGreaterThanOrEqual(size.rows);
  // And the service read every Enter: no frame the controller would refuse
  // went out on the way, answers included.
  noBadFrame(await framesOf(shell));
});

test("every count the service gives is cut to the screen", async ({ shell }) => {
  // The cut to 65535 alone still lets one sequence ask for 65535 rows of
  // work; three hundred of them in one answer are twenty million. Cut to the
  // screen, the same answer is a few thousand. The marker after them has to
  // stand there in a time no uncut count could meet.
  const many = ["L", "M", "S", "T", "@", "P"].map((f) => `\x1b[65535${f}`.repeat(300)).join("");
  await shell.evaluate((s) => { window.__cdTest.terminalOutput = `\x1b[2;1H${s}\x1b[Hgeschafft`; }, many);
  const t = await terminal(shell);
  await ready(t);
  // Measured by the clock and not by the timeout of expect: a frame whose
  // script is busy answers the first poll only when it is done, and that
  // late answer counts as in time (mutants, 06.12.2026: 50 s and green).
  const start = Date.now();
  await t.input.press("Enter");
  await expect(t.out).toContainText("geschafft");
  expect(Date.now() - start).toBeLessThan(3000);
  // And a cut count still leaves every row as wide as the screen: a deletion
  // or insertion of more cells than the row has would make it wider.
  const cols = (await framesOf(shell)).filter((f) => f.kind === "resize").at(-1).cols;
  expect(await t.out.evaluate((out) => [...new Set([...out.children].map((d) => d.textContent.length))]))
    .toEqual([cols]);
});

test("a count past the screen adds no more rows than the screen has", async ({ shell }) => {
  // The clock above catches an uncut count only when it is slow; this counts
  // the work itself (review of #296, B2). Scrolling by 65535 adds at most one
  // screen of history, and four such counts at most a few screens: an uncut
  // count would add 65535 rows each.
  await shell.evaluate(() => {
    window.__cdTest.terminalOutput = "\x1b[H\x1b[65535L\x1b[65535M\x1b[65535S\x1b[65535Tfertig";
  });
  const t = await terminal(shell);
  await ready(t);
  await t.out.evaluate((out) => {
    window.__added = 0;
    new MutationObserver((list) => {
      for (const m of list) window.__added += m.addedNodes.length;
    }).observe(out, { childList: true });
  });
  await t.input.press("Enter");
  await expect(t.out).toContainText("fertig");
  const rows = (await framesOf(shell)).filter((f) => f.kind === "resize").at(-1).rows;
  expect(await t.out.evaluate(() => window.__added)).toBeLessThanOrEqual(8 * rows);
});

test("a cursor saved on a larger screen comes back onto the smaller one", async ({ shell }) => {
  // Saved on the last row, then the window shrinks, then restored: without a
  // clamp the cursor stands below the screen and nothing more is drawn
  // (review of #296, B1). All three ways a program saves a cursor.
  const t = await terminal(shell);
  await ready(t);
  const ways = [["\x1b7", "\x1b8"], ["\x1b[s", "\x1b[u"], ["\x1b[?1049h", "\x1b[?1049l"]];
  for (const [i, [save, restore]] of ways.entries()) {
    await t.out.evaluate((out) => {
      out.style.fontSize = "";
      window.dispatchEvent(new Event("resize"));
    });
    await expect.poll(async () => (await framesOf(shell)).filter((f) => f.kind === "resize").at(-1).rows)
      .toBeGreaterThan(12);
    await shell.evaluate((s) => { window.__cdTest.terminalOutput = s; }, `\x1b[999;1H${save}`);
    await t.input.press("Enter");
    const big = (await framesOf(shell)).filter((f) => f.kind === "resize").at(-1).rows;
    await t.out.evaluate((out) => {
      out.style.fontSize = "26px";
      window.dispatchEvent(new Event("resize"));
    });
    await expect.poll(async () => (await framesOf(shell)).filter((f) => f.kind === "resize").at(-1).rows)
      .toBeLessThan(big);
    await shell.evaluate((s) => { window.__cdTest.terminalOutput = s; }, `${restore}noch da ${i}`);
    await t.input.press("Enter");
    await expect(t.out).toContainText(`noch da ${i}`);
  }
});

test.describe("in English", () => {
  // S12: the sentences of this app exist in all five languages, and the app
  // takes the one the shell chose (cd.lang). The fixture's browser is German;
  // this one offers English.
  test.use({ locale: "en-US" });

  test("the terminal speaks the shell's language", async ({ shell }) => {
    const t = await terminal(shell);
    await expect(t.frame.locator(".hint")).toHaveText(/^Every key goes straight to the terminal/);
    await expect(t.frame.getByRole("textbox", { name: "Input" })).toBeEnabled();
  });
});
