import { test, expect } from "@playwright/test";
import { signIn, expectDesktop, skipWithoutLogin, enterDesktop } from "../fixtures/page.js";
import { PASSWORD, TOTP_CODE } from "../fixtures/logins.js";

// The window of the person's own second factor (shell/totp.js), against
// tests/mock/api.js on the real session (A31). The mock keeps the API's three
// rules (coreapp/desktop.go): begin refuses while TOTP is on, confirm spends
// the begun key right or wrong, and off counts wrong codes like a login. Its
// test door sets the knobs, switches the factor and says what the shell sent.

// STILL ON THE STAND-IN, by name (A31). Their role level is read from the
// verified trust list, and the mock serves only its first version; a second,
// signed one with anna at level hardcore comes with the keys of step 5.
const STAND_IN = new Set([
  "at level hardcore the code travels in a confirmed task",
  "at level hardcore saying no sends nothing",
]);
const onStandIn = () => STAND_IN.has(test.info().title);

async function tellMock(page, query) {
  const ok = await page.evaluate(async (q) =>
    (await fetch("/api/v1/mock?" + q, { method: "POST", cache: "no-store" })).ok, query);
  expect(ok, "the mock took " + query).toBe(true);
}

async function askMock(page, what) {
  return page.evaluate(async (w) =>
    (await fetch("/api/v1/mock?ask=" + w, { cache: "no-store" })).text(), what);
}

const KEY = "JBSW Y3DP EHPK 3PXP JBSW Y3DP";

// The knobs a case names, as the door's words. One it does not know is an
// error, so no case runs on a world it did not get.
const DOOR = {
  totpOn: (v) => (v === true ? "totp=on" : null),
  totpBeginHeld: (v) => (v === true ? "begin=hold" : null),
  totpBeginRefuse: (v) => "begin=" + v,
};

async function open(page, world = {}) {
  page.on("dialog", (d) => {
    throw new Error("something in the page opened a " + d.type() + ": " + d.message());
  });
  if (onStandIn()) await page.addInitScript((w) => { window.__cdStore = w; }, world);
  await page.goto("/");
  await skipWithoutLogin(page);
  if (!onStandIn()) {
    for (const [k, v] of Object.entries(world)) {
      if (DOOR[k] === undefined) throw new Error("no door for the knob " + k);
      const q = DOOR[k](v);
      if (q !== null) await tellMock(page, q);
    }
  }
  await enterDesktop(page, STAND_IN);
  await expectDesktop(page);
  await page.getByRole("button", { name: "Start" }).click();
  await page.getByRole("button", { name: "Zweiter Faktor (TOTP)", exact: true }).click();
  const win = page.locator(".totpapp");
  await expect(win).toBeVisible();
  return win;
}

const code = (page) => (onStandIn() ? page.evaluate(() => window.__cdTOTPCode) : TOTP_CODE);
const sent = async (page) => (onStandIn()
  ? page.evaluate(() => window.__cdSent
    .filter((s) => s.app === "cd.desktop" && s.name.startsWith("totp-"))
    .map((s) => s.name + (s.params ? " " + s.params : "")))
  : JSON.parse(await askMock(page, "sent")));
const factorOn = async (page) => (await askMock(page, "factor")) === "on";
const codeField = (win) => win.getByLabel("Code aus der App (6 Ziffern)");
const note = (win) => win.locator(".note");

test("switching on shows the key in fours and the address, and a code switches it on", async ({ page }) => {
  const win = await open(page);
  await expect(win).toContainText("Die Anmeldung in zwei Schritten ist aus.");
  await win.getByRole("button", { name: "Einschalten" }).click();
  await expect(win.locator(".totpkey")).toHaveText(KEY);
  const addr = win.getByLabel("Adresse für die App");
  await expect(addr).toHaveValue(/^otpauth:\/\/totp\/CirroDesk:anna\?secret=JBSWY3DPEHPK3PXPJBSWY3DP&/);
  await expect(addr).toHaveJSProperty("readOnly", true);
  // No QR code in v1: nothing on the page draws one.
  await expect(win.locator("canvas, img, svg")).toHaveCount(0);

  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Bestätigen" }).click();
  await expect(note(win)).toHaveText("Der zweite Faktor ist eingeschaltet. Ab der nächsten Anmeldung fragt CirroDesk nach dem Code.");
  await expect(win).toContainText("Die Anmeldung in zwei Schritten ist an.");
  // The key leaves the screen once it is spent.
  await expect(win.locator(".totpkey")).toHaveCount(0);
  await expect(page.getByText(KEY)).toHaveCount(0);
  expect(await sent(page)).toEqual(["totp-begin", `totp-confirm {"code":"${await code(page)}"}`]);
  expect(await factorOn(page)).toBe(true);
});

test("a begin that answers after the window closed leaves no key behind", async ({ page }) => {
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const win = await open(page, { totpBeginHeld: true });
  // The panel is kept by hand: once the window is gone it is out of the
  // document, and only this reference shows what the late answer did to it.
  await win.evaluate((el) => { window.__cdTOTPPanel = el; });
  await win.getByRole("button", { name: "Einschalten" }).click();
  // The mock has seen begin and holds its answer: no key may stand yet, or
  // the case below would measure an answer that came BEFORE the close.
  await expect.poll(() => sent(page)).toContain("totp-begin");
  await expect(win.locator(".totpkey")).toHaveCount(0);
  await page.locator(".win", { has: win }).getByRole("button", { name: "Schließen", exact: true }).click();
  await expect(win).toHaveCount(0);
  await tellMock(page, "go=1");
  await page.evaluate(() => new Promise((r) => setTimeout(r, 200)));
  expect(await page.evaluate(() => window.__cdTOTPPanel.textContent)).not.toContain("JBSW");
  await expect(page.getByText(KEY)).toHaveCount(0);
  expect(errors).toEqual([]);
});

test("a wrong code at confirm spends the key and starts over", async ({ page }) => {
  const win = await open(page);
  await win.getByRole("button", { name: "Einschalten" }).click();
  await codeField(win).fill("000000");
  await win.getByRole("button", { name: "Bestätigen" }).click();
  await expect(note(win)).toHaveText("Der Code stimmt nicht.");
  await expect(win.locator(".totpkey")).toHaveCount(0);
  await expect(win.getByRole("button", { name: "Einschalten" })).toBeVisible();
  expect(await factorOn(page)).toBe(false);
});

// A confirm that lost the race against another session's switching on gets
// E_FORBIDDEN too (reason.FactorOn), like a wrong code: the window asks me
// again and believes only a fresh "on".
test("a confirm that lost the race against an on elsewhere says so and shows it on", async ({ page }) => {
  const win = await open(page);
  await win.getByRole("button", { name: "Einschalten" }).click();
  await expect(win.locator(".totpkey")).toHaveText(KEY);
  await tellMock(page, "factor=on");
  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Bestätigen" }).click();
  await expect(note(win)).toHaveText("Der zweite Faktor wurde inzwischen anderswo eingeschaltet.");
  await expect(win).toContainText("Die Anmeldung in zwei Schritten ist an.");
  await expect(win.getByRole("button", { name: "Ausschalten" })).toBeVisible();
  await expect(win.locator(".totpkey")).toHaveCount(0);
});

// Without an answer to me the window cannot know: the refusal stays a wrong
// code, and the begun key is gone all the same.
test("a confirm refused while me cannot be read stays a wrong code", async ({ page }) => {
  const win = await open(page);
  await win.getByRole("button", { name: "Einschalten" }).click();
  await expect(win.locator(".totpkey")).toHaveText(KEY);
  await tellMock(page, "factor=on&medown=1");
  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Bestätigen" }).click();
  await expect(note(win)).toHaveText("Der Code stimmt nicht.");
  await expect(win.getByRole("button", { name: "Einschalten" })).toBeVisible();
  await expect(win.locator(".totpkey")).toHaveCount(0);
});

// The API holds a bounded number of begun setups (reason.FactorBusy) and
// answers E_LIMIT beyond it: a matter of waiting, not of the person's input.
test("a begin refused for too many setups says to try again later", async ({ page }) => {
  const win = await open(page, { totpBeginRefuse: "E_LIMIT" });
  await win.getByRole("button", { name: "Einschalten" }).click();
  await expect(note(win)).toHaveText(
    "Gerade werden zu viele zweite Faktoren eingerichtet. Bitte in einigen Minuten erneut versuchen.");
  await expect(win.getByRole("button", { name: "Einschalten" })).toBeEnabled();
  await expect(win.locator(".totpkey")).toHaveCount(0);
});

test("a code that is no code of six digits sends nothing", async ({ page }) => {
  const win = await open(page);
  await win.getByRole("button", { name: "Einschalten" }).click();
  await codeField(win).fill("12a45");
  await win.getByRole("button", { name: "Bestätigen" }).click();
  await expect(note(win)).toHaveText("Bitte den Code mit 6 Ziffern eintippen.");
  expect(await sent(page)).toEqual(["totp-begin"]);
  // The key stays: nothing was spent.
  await expect(win.locator(".totpkey")).toHaveText(KEY);
});

test("begin while the factor came on elsewhere says to switch it off first", async ({ page }) => {
  const win = await open(page);
  // The window reads "who am I" as it opens; the factor goes on elsewhere only
  // after that, or the window would just show it on (measured: webkit, 2 of 10).
  await expect(win).toContainText("Die Anmeldung in zwei Schritten ist aus.");
  await tellMock(page, "factor=on");
  await win.getByRole("button", { name: "Einschalten" }).click();
  await expect(note(win)).toHaveText(
    "Der zweite Faktor ist schon eingeschaltet. Zuerst mit einem Code ausschalten, dann neu einrichten.");
  await expect(win.locator(".totpkey")).toHaveCount(0);
});

test("a code switches the factor off", async ({ page }) => {
  const win = await open(page, { totpOn: true });
  await expect(win).toContainText("Die Anmeldung in zwei Schritten ist an.");
  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Ausschalten" }).click();
  await expect(note(win)).toHaveText("Der zweite Faktor ist ausgeschaltet.");
  await expect(win.getByRole("button", { name: "Einschalten" })).toBeVisible();
  expect(await factorOn(page)).toBe(false);
});

test("wrong codes at off change nothing, and after three even the right one is locked", async ({ page }) => {
  const win = await open(page, { totpOn: true });
  for (let i = 0; i < 3; i++) {
    await codeField(win).fill("000000");
    await win.getByRole("button", { name: "Ausschalten" }).click();
    await expect(note(win)).toHaveText("Der Code stimmt nicht.");
    // The field is emptied for the next try, and the factor stands.
    await expect(codeField(win)).toHaveValue("");
  }
  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Ausschalten" }).click();
  await expect(note(win)).toHaveText("Zu viele Fehlversuche. Bitte später erneut versuchen.");
  expect(await factorOn(page)).toBe(true);
});

// The API answers an off that lost the race against another session's off
// with E_FORBIDDEN too (reason.FactorMoved), and that sentence never reaches
// the shell: the window asks me again and believes only a fresh "off".
test("an off after the factor went off elsewhere says so and shows it off", async ({ page }) => {
  const win = await open(page, { totpOn: true });
  await expect(win).toContainText("Die Anmeldung in zwei Schritten ist an.");
  await tellMock(page, "factor=off");
  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Ausschalten" }).click();
  await expect(note(win)).toHaveText("Der zweite Faktor wurde inzwischen anderswo ausgeschaltet.");
  await expect(win.getByRole("button", { name: "Einschalten" })).toBeVisible();
  expect(await sent(page)).toEqual([`totp-off {"code":"${await code(page)}"}`]);
});

// Without an answer to me the window cannot know, and says nothing it does
// not know: the refusal stays a wrong code and the factor stays shown as on.
test("an off refused while me cannot be read stays a wrong code", async ({ page }) => {
  const win = await open(page, { totpOn: true });
  await expect(win).toContainText("Die Anmeldung in zwei Schritten ist an.");
  await tellMock(page, "factor=off&medown=1");
  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Ausschalten" }).click();
  await expect(note(win)).toHaveText("Der Code stimmt nicht.");
  await expect(win.getByRole("button", { name: "Ausschalten" })).toBeEnabled();
});

// answerConfirm types the password into the question and says yes, the same
// way shell/store.spec.js does it.
async function answerConfirm(page) {
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  await expect(box).toBeVisible();
  await box.locator("input[type=password]").fill(PASSWORD);
  await box.getByRole("button", { name: "Bestätigen", exact: true }).click();
  await expect(box).toHaveCount(0);
}

// The three actions change something (core: changes), so a role at level
// hardcore confirms them: the code travels in a signed task with the
// person's proof, and the OPEN carries no params of its own.
test("at level hardcore the code travels in a confirmed task", async ({ page }) => {
  const win = await open(page, { level: "hardcore", passwordKey: true, totpOn: true });
  await codeField(win).fill(await code(page));
  await win.getByRole("button", { name: "Ausschalten" }).click();
  await answerConfirm(page);
  await expect(note(win)).toHaveText("Der zweite Faktor ist ausgeschaltet.");
  const rec = await page.evaluate(() => window.__cdSent.find((s) => s.name === "totp-off"));
  expect(rec.params).toBe("");
  expect(rec.task).not.toBe("");
  expect(rec.confirm).not.toBe("");
});

test("at level hardcore saying no sends nothing", async ({ page }) => {
  const win = await open(page, { level: "hardcore" });
  await win.getByRole("button", { name: "Einschalten" }).click();
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  await expect(box).toBeVisible();
  await box.getByRole("button", { name: "Abbrechen", exact: true }).click();
  await expect(note(win)).toHaveText("Nicht bestätigt. Nichts wurde geändert.");
  expect(await sent(page)).toEqual([]);
});

test("the address goes to the clipboard", async ({ page, browserName, context }) => {
  test.skip(browserName !== "chromium", "only Chromium grants the clipboard to a test");
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const win = await open(page);
  await win.getByRole("button", { name: "Einschalten" }).click();
  await win.getByRole("button", { name: "Adresse kopieren" }).click();
  // The address holds the key, and the page cannot take it out of the
  // clipboard reliably: the sentence says so instead.
  await expect(note(win)).toHaveText(
    "Adresse kopiert. Sie enthält den Schlüssel, darum nach dem Einrichten bitte etwas anderes kopieren.");
  const got = await page.evaluate(() => navigator.clipboard.readText());
  expect(got).toBe(await win.getByLabel("Adresse für die App").inputValue());
});

test("the window speaks all five languages", async ({ page }) => {
  await page.goto("/");
  const got = await page.evaluate(async () => {
    const out = {};
    for (const l of ["de", "en", "fr", "it", "es"]) {
      const desk = await (await fetch(`/assets/lang/${l}-desk.json`, { cache: "no-store" })).json();
      out[l] = Object.keys(desk).filter((k) => k.startsWith("totp.")).length;
    }
    return out;
  });
  expect(got).toEqual({ de: 27, en: 27, fr: 27, it: 27, es: 27 });
});

// THE REAL WAY, without the stand-in: net/world.js and net/link.js carry the
// three actions to tests/mock/api.js, which keeps the same rules per session.
test("over the real session the factor goes on and off again", async ({ page }) => {
  await page.goto("/");
  await skipWithoutLogin(page);
  await signIn(page, { standIn: false });
  await expectDesktop(page);
  await page.getByRole("button", { name: "Start" }).click();
  await page.getByRole("button", { name: "Zweiter Faktor (TOTP)", exact: true }).click();
  const win = page.locator(".totpapp");
  await win.getByRole("button", { name: "Einschalten" }).click();
  await expect(win.locator(".totpkey")).toHaveText(KEY);
  await codeField(win).fill(TOTP_CODE);
  await win.getByRole("button", { name: "Bestätigen" }).click();
  await expect(note(win)).toHaveText("Der zweite Faktor ist eingeschaltet. Ab der nächsten Anmeldung fragt CirroDesk nach dem Code.");
  await codeField(win).fill("000000");
  await win.getByRole("button", { name: "Ausschalten" }).click();
  await expect(note(win)).toHaveText("Der Code stimmt nicht.");
  await codeField(win).fill(TOTP_CODE);
  await win.getByRole("button", { name: "Ausschalten" }).click();
  await expect(note(win)).toHaveText("Der zweite Faktor ist ausgeschaltet.");
});
