import { test, expect, expectDesktop, skipWithoutLogin, enterDesktop, sendNotice }
  from "../fixtures/page.js";

// The desktop: windows, taskbar, start menu, light and dark.
//
// SINCE TASK 18 the beforeEach really does log anna in: the mask, the client
// certificate, the proof by her password key, the cookie of the mock API and
// the Noise session. SINCE A31 the apps come from that session too - the mock
// answers with the desktop's app list and sends notices down the link - for
// every case but the few named below.
// STILL ON THE STAND-IN, by name (A31). The rest of this file runs on the real
// session. These need what the mock cannot answer yet: a signed interface for
// the Terminal's window (step 5 - without it the frame's own refusal is a
// second alert in the window), and the Store's catalog (step 7).
const STAND_IN = new Set([
  "tighter and airier change the font and the padding, and are kept",
  "an app's message covers its own window and nothing else",
  "a minimized window comes back up for a message of its own",
  "a message that tries to be markup is text in the window too",
]);

test.beforeEach(async ({ shell }) => {
  // shell/main.js needs Ed25519 and X25519 before it builds anything, and the
  // WebKit Playwright brings has neither. There is no desktop to test there,
  // and faking the two keys would test a shell nobody runs. What WebKit does
  // instead is asserted by shell/boot.spec.js, which runs everywhere.
  await skipWithoutLogin(shell);
  await enterDesktop(shell, STAND_IN);
  await expectDesktop(shell);
});

test("the start menu lists only the apps this user may use", async ({ shell }) => {
  await shell.getByRole("button", { name: "Start" }).click();
  await expect(shell.getByRole("menuitem", { name: "App-Store" })).toBeVisible();
  await expect(shell.getByRole("menuitem", { name: "Terminal" })).toBeVisible();
  // bernd has no right on the terminal; the mock API leaves it out for him.
  await expect(shell.getByRole("menuitem", { name: "Geheim" })).toHaveCount(0);
});

test("a window opens, moves, maximizes and closes", async ({ shell }) => {
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal" }).click();
  const win = shell.locator(".win", { hasText: "Terminal" });
  await expect(win).toBeVisible();
  const before = await win.boundingBox();
  // The brief drags to (before.x + 120, before.y + 80), which is an absolute
  // point on the page: with a window 300 wide the pointer grabs the title bar
  // at its middle, 150 to the right of before.x, so that point lies 30 to the
  // LEFT of where the drag began and the window would move the wrong way. The
  // 120, the 80 and the 80 of the assertion are the brief's; what changed is
  // that they now count from the grip, which is what a drag of "120 to the
  // right" means.
  const bar = shell.locator(".win .titlebar", { hasText: "Terminal" });
  const grip = await bar.boundingBox();
  await bar.hover();
  await shell.mouse.down();
  await shell.mouse.move(grip.x + grip.width / 2 + 120, grip.y + grip.height / 2 + 80);
  await shell.mouse.up();
  const after = await win.boundingBox();
  expect(Math.round(after.x - before.x)).toBeGreaterThan(80);
  await win.getByRole("button", { name: "Maximieren" }).click();
  await expect(win).toHaveClass(/max/);
  await win.getByRole("button", { name: "Schließen" }).click();
  await expect(win).toHaveCount(0);
});

// docs/gestaltung.md point 7: the machine's setting is the DEFAULT, and the
// person may overrule it. Three cases, and the first of them is the one that
// used to be missing - until this the shell came up dark on a light machine
// and stayed dark for good.
//
// The fixture's machine is set to light (playwright.config.js). "Follows the
// machine" is read as the ABSENCE of data-theme: that is the one state in
// which the stylesheet's prefers-color-scheme rule bites, so the absence is
// the mechanism and not a detail of it.
test("nothing chosen means the machine decides", async ({ shell }) => {
  await expect(shell.locator("html")).not.toHaveAttribute("data-theme", /.*/);
  // And it is really light that is drawn, not just an attribute that is gone:
  // --page-bg of the light block is #eeeeee.
  expect(await shell.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue("--page-bg").trim()))
    .toBe("#eeeeee");
  // The start menu marks that choice, and only that one.
  await shell.getByRole("button", { name: "Start" }).click();
  await expect(shell.locator("#smlook .row button[data-theme].on")).toHaveCount(1);
  await expect(shell.locator('#smlook .row button[data-theme="system"]')).toHaveClass(/on/);
});

test("a chosen design overrules the machine and is kept", async ({ shell }) => {
  await shell.getByRole("button", { name: "Design wechseln" }).click();
  await expect(shell.locator("html")).toHaveAttribute("data-theme", "dark");
  await shell.reload();
  await enterDesktop(shell, STAND_IN);
  await expect(shell.locator("html")).toHaveAttribute("data-theme", "dark");
  // On a light machine, and it stays dark: that is what "overrules" means.
  expect(await shell.evaluate(() => matchMedia("(prefers-color-scheme: light)").matches)).toBe(true);
  await expect(shell.locator("html")).toHaveAttribute("data-theme", "dark");
});

test("the choice can be handed back to the machine", async ({ shell }) => {
  await shell.getByRole("button", { name: "Design wechseln" }).click();
  await expect(shell.locator("html")).toHaveAttribute("data-theme", "dark");
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("button", { name: "Wie das System", exact: true }).click();
  await expect(shell.locator("html")).not.toHaveAttribute("data-theme", /.*/);
  // Kept as a choice of its own: a reload comes back following the machine
  // and not back on the dark that was stored before it.
  await shell.reload();
  await enterDesktop(shell, STAND_IN);
  await expect(shell.locator("html")).not.toHaveAttribute("data-theme", /.*/);
});

test("the shell follows the machine changing its mind, without being reloaded", async ({ shell }) => {
  // The decision book forbids "please reload". Nothing is pressed here and
  // nothing is reloaded: the machine is turned to dark and the page has to be
  // dark afterwards. --page-bg of the dark block is #1e1e1e.
  await expect(shell.locator("html")).not.toHaveAttribute("data-theme", /.*/);
  await shell.emulateMedia({ colorScheme: "dark" });
  expect(await shell.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue("--page-bg").trim()))
    .toBe("#1e1e1e");
  await shell.emulateMedia({ colorScheme: "light" });
  expect(await shell.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue("--page-bg").trim()))
    .toBe("#eeeeee");
});

// docs/gestaltung.md point 5: the spacing and the font size are the person's
// own setting, in three named steps, and the default is the density that was
// measured. The numbers are read off the DRAWN page - getComputedStyle - and
// not out of the stylesheet: what a person calls "tighter" is what the browser
// put on the screen.
test("the density is the measured one until somebody changes it", async ({ shell }) => {
  await expect(shell.locator("html")).not.toHaveAttribute("data-density", /.*/);
  expect(await shell.evaluate(() => getComputedStyle(document.body).fontSize)).toBe("14px");
  await shell.getByRole("button", { name: "Start" }).click();
  await expect(shell.locator("#smlook .row button[data-density].on")).toHaveCount(1);
  await expect(shell.locator('#smlook .row button[data-density="normal"]')).toHaveClass(/on/);
});

test("tighter and airier change the font and the padding, and are kept", async ({ shell }) => {
  // One row of the Store is the thing the spec measures the density by: its
  // padding is the "9 to 11 pixels" of today. Read before and after.
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "App-Store", exact: true }).click();
  const row = () => shell.locator(".store .row").first().evaluate((e) => {
    const c = getComputedStyle(e);
    return { pad: c.paddingTop, font: getComputedStyle(document.body).fontSize };
  });
  await expect(shell.locator(".store .row").first()).toBeVisible();
  expect(await row()).toEqual({ pad: "10px", font: "14px" });

  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("button", { name: "Eng", exact: true }).click();
  await expect(shell.locator("html")).toHaveAttribute("data-density", "eng");
  expect(await row()).toEqual({ pad: "7px", font: "12.5px" });

  await shell.getByRole("button", { name: "Luftig", exact: true }).click();
  await expect(shell.locator("html")).toHaveAttribute("data-density", "luftig");
  expect(await row()).toEqual({ pad: "13px", font: "15.5px" });

  // Kept over a reload, like the design and the colour.
  await shell.reload();
  await enterDesktop(shell, STAND_IN);
  await expectDesktop(shell);
  await expect(shell.locator("html")).toHaveAttribute("data-density", "luftig");
  expect(await shell.evaluate(() => getComputedStyle(document.body).fontSize)).toBe("15.5px");

  // And back: "Wie heute" writes no attribute at all, so the sizes of :root
  // are what is drawn - there is no second copy of those three numbers.
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("button", { name: "Wie heute", exact: true }).click();
  await expect(shell.locator("html")).not.toHaveAttribute("data-density", /.*/);
  await shell.reload();
  await enterDesktop(shell, STAND_IN);
  await expectDesktop(shell);
  await expect(shell.locator("html")).not.toHaveAttribute("data-density", /.*/);
  expect(await shell.evaluate(() => getComputedStyle(document.body).fontSize)).toBe("14px");
});

test("no density makes a window too small to close", async ({ shell }) => {
  // THE PRICE OF THE SETTING, guarded. --win-min-w/h is measured against the
  // three buttons of the title bar; a step that shrank it would be a step
  // that makes a window impossible to get rid of. No step touches it.
  const min = () => shell.evaluate(() => {
    const c = getComputedStyle(document.documentElement);
    return [c.getPropertyValue("--win-min-w").trim(), c.getPropertyValue("--win-min-h").trim()];
  });
  expect(await min()).toEqual(["240px", "150px"]);
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("button", { name: "Eng", exact: true }).click();
  expect(await min()).toEqual(["240px", "150px"]);
  await shell.getByRole("button", { name: "Luftig", exact: true }).click();
  expect(await min()).toEqual(["240px", "150px"]);
});

test("a name from outside is never HTML", async ({ shell }) => {
  // The mock API names one app "<img src=x onerror=alert(1)>Böse".
  await shell.getByRole("button", { name: "Start" }).click();
  const item = shell.getByRole("menuitem", { name: /Böse/ });
  await expect(item).toBeVisible();
  expect(await item.evaluate((e) => e.querySelectorAll("img").length)).toBe(0);
});

test("a notice from the API is shown as text", async ({ shell }) => {
  expect(await sendNotice(shell, "warn", "Update für cd-web bereit.")).toEqual({ ok: true, code: "" });
  await expect(shell.getByRole("status")).toHaveText("Update für cd-web bereit.");
});

// docs/gestaltung.md point 4: a message that belongs to an app is a popup,
// centred, over THAT app's window - and the strip at the bottom edge is left
// for what no app owns. The reason is in the sheet: "hustet der Store, läuft
// die Uhr daneben weiter und bleibt anklickbar".
test("an app's message covers its own window and nothing else", async ({ shell }) => {
  for (const name of ["Terminal", "App-Store"]) {
    await shell.getByRole("button", { name: "Start" }).click();
    await shell.getByRole("menuitem", { name, exact: true }).click();
  }
  const term = shell.locator(".win").filter({ has: shell.locator(".titlebar .t", { hasText: "Terminal" }) });
  const store = shell.locator(".win").filter({ has: shell.locator(".titlebar .t", { hasText: "App-Store" }) });
  await expect(term).toBeVisible();
  await expect(store).toBeVisible();

  await shell.evaluate(() => window.__cdSendNotice(
    "error", "Das hat der Rechner nicht angenommen.", "org.sorglos.terminal"));

  // In the Terminal's window, and in no other.
  await expect(term.locator("[role=alert]")).toHaveText("Das hat der Rechner nicht angenommen.");
  await expect(store.locator(".winback")).toHaveCount(0);
  // NOT in the strip: that is the half that used to still the whole desktop.
  await expect(shell.locator(".status")).toHaveText("");
  // It covers that window only - its veil is inside the window's box.
  expect(await shell.evaluate(() => {
    const wins = [...document.querySelectorAll(".win")];
    const w = wins.find((x) => x.querySelector(".winback"));
    const a = w.getBoundingClientRect(), b = w.querySelector(".winback").getBoundingClientRect();
    return b.left >= a.left - 1 && b.right <= a.right + 1
      && b.top >= a.top - 1 && b.bottom <= a.bottom + 1;
  })).toBe(true);

  // And the window beside it is still usable, which is the whole decision.
  // Driven from the TASKBAR, not from the windows themselves: they open
  // cascaded and overlap, so a click on a title bar measures which window
  // lies on top and not whether the neighbour still answers.
  // The Terminal first, because the Store opened last and still has the focus:
  // its taskbar button would minimise it rather than raise it.
  await shell.getByRole("button", { name: "Fenster Terminal" }).click();
  await expect(term).toHaveClass(/focus/);
  await shell.getByRole("button", { name: "Fenster App-Store" }).click();
  await expect(store).toHaveClass(/focus/);
  await expect(store.locator(".winback")).toHaveCount(0);

  // One button takes the message away. The Terminal is brought to the front
  // first - the popup is part of ITS window, so raising the neighbour put it
  // behind, which is "it covers only its own window" seen from the other
  // side.
  await shell.getByRole("button", { name: "Fenster Terminal" }).click();
  await expect(term).toHaveClass(/focus/);
  await term.getByRole("button", { name: "Meldung schließen" }).click();
  await expect(term.locator(".winback")).toHaveCount(0);
  await expect(term).toHaveCount(1);
});

test("a message that belongs to no app stays in the strip", async ({ shell }) => {
  // The other half of point 4, and the control beside the case above: the
  // strip is what is LEFT, not what was replaced. A notice of the
  // installation itself carries no app and goes there.
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal", exact: true }).click();
  const term = shell.locator(".win");
  await expect(term).toBeVisible();
  expect(await sendNotice(shell, "warn", "Update für cd-web bereit.")).toEqual({ ok: true, code: "" });
  await expect(shell.getByRole("status")).toHaveText("Update für cd-web bereit.");
  await expect(term.locator(".winback")).toHaveCount(0);
});

test("a message for an app with no window open stays in the strip", async ({ shell }) => {
  // An app that is named but has no window is not a window to write into.
  // There would be nothing to show the message on, and dropping it would be
  // losing it.
  expect(await sendNotice(shell, "error", "Das hat der Rechner nicht angenommen.", "org.sorglos.terminal"))
    .toEqual({ ok: true, code: "" });
  await expect(shell.getByRole("status")).toHaveText("Das hat der Rechner nicht angenommen.");
  await expect(shell.locator(".winback")).toHaveCount(0);
});

// The test door of the mock has a bound of its own: 32 notices down one
// session, and the 33rd is refused with E_LIMIT. A door without a bound is a
// door a runaway case can flood the shell through.
test("the mock sends at most 32 notices down one session", async ({ shell }) => {
  for (let i = 1; i <= 32; i++) {
    expect(await sendNotice(shell, "info", `Hinweis ${i}`)).toEqual({ ok: true, code: "" });
  }
  await expect(shell.getByRole("status")).toHaveText("Hinweis 32");
  expect(await sendNotice(shell, "info", "Hinweis 33")).toEqual({ ok: false, code: "E_LIMIT" });
  await expect(shell.getByRole("status")).toHaveText("Hinweis 32");
});

// The door's other bound: a notice over 1024 bytes is refused, and the refusal
// has to ARRIVE. Until U29 the mock dropped the socket on the oversized body,
// and the caller got a network error instead of E_TOOLARGE.
test("the mock refuses a notice over 1024 bytes with E_TOOLARGE", async ({ shell }) => {
  expect(await sendNotice(shell, "info", "x".repeat(1100))).toEqual({ ok: false, code: "E_TOOLARGE" });
  expect(await sendNotice(shell, "info", "Danach")).toEqual({ ok: true, code: "" });
  await expect(shell.getByRole("status")).toHaveText("Danach");
});

test("a minimized window comes back up for a message of its own", async ({ shell }) => {
  // A popup inside a window that is not on the screen is a message nobody
  // reads. The person is being told something about this app.
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal", exact: true }).click();
  const term = shell.locator(".win");
  await term.getByRole("button", { name: "Minimieren" }).click();
  await expect(term).toBeHidden();
  await shell.evaluate(() => window.__cdSendNotice(
    "error", "Das hat der Rechner nicht angenommen.", "org.sorglos.terminal"));
  await expect(term).toBeVisible();
  await expect(term.locator("[role=alert]")).toHaveText("Das hat der Rechner nicht angenommen.");
});

test("a message that tries to be markup is text in the window too", async ({ shell }) => {
  // The rule of the decision book, at the new place: foreign text goes into
  // the page AS TEXT. It was measured for the strip; the popup is a second
  // way in and gets the same case.
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal", exact: true }).click();
  const term = shell.locator(".win");
  await shell.evaluate(() => window.__cdSendNotice(
    "error", "<img src=x onerror=alert(9)><b>fett</b>", "org.sorglos.terminal"));
  await expect(term.locator("[role=alert]")).toHaveText("<img src=x onerror=alert(9)><b>fett</b>");
  expect(await term.locator(".winback img, .winback script, .winback b, .winback svg").count()).toBe(0);
});

test("an app the API calls unreachable opens no window", async ({ shell }) => {
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Fotos" }).click();
  await expect(shell.getByRole("status")).toHaveText("Fotos ist nicht erreichbar.");
  await expect(shell.locator(".win")).toHaveCount(0);
});

test("the taskbar brings a minimized window back", async ({ shell }) => {
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal" }).click();
  const win = shell.locator(".win", { hasText: "Terminal" });
  await expect(win).toBeVisible();
  await win.getByRole("button", { name: "Minimieren" }).click();
  await expect(win).toBeHidden();
  await shell.getByRole("button", { name: "Fenster Terminal" }).click();
  await expect(win).toBeVisible();
});
