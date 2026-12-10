import { test, expect } from "@playwright/test";
import { signIn, expectDesktop, skipWithoutLogin } from "../fixtures/page.js";

// Sicherung (cd.backup, A22): the window that lists the runs of every machine,
// starts one and puts the data of one app back.
//
// Against shell/fake-link.js, like the store: its answers are real bytes that
// go through core.parseResult inside the shell, its knobs live on
// window.__cdStore, what the shell sent on window.__cdSent and the lists it
// was asked for on window.__cdBackup.
//
// A DIALOG IS A FAILURE: alert, confirm and prompt are what a sentence of a
// server would reach for if it ever became markup.
async function backup(page, world = {}) {
  page.on("dialog", (d) => {
    throw new Error("something in the page opened a " + d.type() + ": " + d.message());
  });
  await page.addInitScript((w) => { window.__cdStore = w; }, world);
  await page.goto("/");
  await skipWithoutLogin(page);
  await signIn(page);
  await expectDesktop(page);
  await page.locator("#dock").getByRole("button", { name: "Sicherung", exact: true }).click();
  await expect(page.locator(".backup")).toBeVisible();
}

const RUN = "2026-12-06T121000Z";
const APP = "org.sorglos.terminal";
const machine = (page, name) => page.locator(".bkmachine", { has: page.getByRole("heading", { name, exact: true }) });
const notice = (page, text) => page.getByRole("alert").filter({ hasText: text });
const names = (page) => page.evaluate(() => window.__cdSent.map((s) => s.app + "/" + s.service + "/" + s.name));
const sent = (page, name) => page.evaluate((n) => window.__cdSent.filter((s) => s.name === n), name);
const lists = (page, node) => page.evaluate((n) => window.__cdBackup.lists.filter((l) => l.node === n), node);
const restoreButton = (pi) => pi.getByRole("button", { name: `Daten von ${APP} aus ${RUN} zurücklegen`, exact: true });

// The password of the one admin, read out of the world (see store.spec.js).
async function answerConfirm(page) {
  const pw = await page.evaluate(async () => (await import("/assets/js/shell/fake-link.js")).PASSWORD);
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  await expect(box).toBeVisible();
  await box.locator("input[type=password]").fill(pw);
  await box.getByRole("button", { name: "Bestätigen", exact: true }).click();
  await expect(box).toHaveCount(0);
}

test("every machine is a section: the API, the controllers, and one that is away", async ({ page }) => {
  await backup(page);
  const api = machine(page, "Diese API");
  await expect(api).toContainText(RUN);
  await expect(api).toContainText("cd-api restore " + RUN);
  // The API's own part is no app: it goes back on the command line only.
  await expect(api.getByRole("button", { name: /zurücklegen/ })).toHaveCount(0);
  const pi = machine(page, "pi-1");
  await expect(pi).toContainText("app:" + APP);
  await expect(pi).toContainText("cd-controller restore " + RUN);
  await expect(restoreButton(pi)).toBeVisible();
  await expect(machine(page, "pi-2")).toContainText("nicht verbunden");
  await expect(machine(page, "pi-2").getByRole("button")).toHaveCount(0);
  // A list of a controller is a signed root task for that node.
  const [l] = await sent(page, "list").then((all) => all.filter((s) => s.service === "controller"));
  expect(l.task).not.toBe("");
});

test("a run starts with a signed task, and a running job is asked about again until it ends", async ({ page }) => {
  await backup(page, { backupRunning: 2 });
  const pi = machine(page, "pi-1");
  const go = pi.getByRole("button", { name: "pi-1 jetzt sichern", exact: true });
  await go.click();
  await expect(notice(page, `Die Sicherung ${RUN} läuft.`)).toBeVisible();
  await expect(pi.locator(".bkjob")).toContainText("läuft");
  await expect(go).toBeDisabled();
  await expect(pi.locator(".bkjob")).toContainText("fertig", { timeout: 15_000 });
  await expect(go).toBeEnabled();
  const [t] = await sent(page, "backup");
  expect(t.service).toBe("controller");
  expect(t.task).not.toBe("");
  // A fixed pause between two lists, never under a second: the first after
  // the start, then two while running, then the one that says "ok".
  const at = (await lists(page, "pi-1")).map((l) => l.at).slice(1);
  expect(at.length).toBeGreaterThanOrEqual(3);
  for (let i = 1; i < at.length; i++) expect(at[i] - at[i - 1]).toBeGreaterThanOrEqual(1000);
});

test("closing the window ends the asking", async ({ page }) => {
  await backup(page, { backupRunning: 1000 });
  const pi = machine(page, "pi-1");
  await pi.getByRole("button", { name: "pi-1 jetzt sichern", exact: true }).click();
  await expect.poll(async () => (await lists(page, "pi-1")).length, { timeout: 15_000 }).toBeGreaterThanOrEqual(3);
  const win = page.locator(".win", { has: page.locator(".backup") });
  await win.getByRole("button", { name: "Schließen", exact: true }).click();
  await expect(page.locator(".backup")).toHaveCount(0);
  const before = (await lists(page, "pi-1")).length;
  await page.waitForTimeout(5000);
  expect((await lists(page, "pi-1")).length).toBe(before);
});

test("putting an app's data back asks first, in the row, and the keyboard lands on Cancel", async ({ page }) => {
  await backup(page);
  const pi = machine(page, "pi-1");
  await restoreButton(pi).focus();
  await page.keyboard.press("Enter");
  await expect(pi.getByRole("alert")).toContainText("ihre Daten von jetzt sind danach weg");
  // Cancel, not the restore: a second Enter must never be the one that replaces data.
  await expect(pi.getByRole("button", { name: "Abbrechen", exact: true })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(pi.getByRole("alert")).toHaveCount(0);
  await expect(restoreButton(pi)).toBeFocused();
  expect(await names(page)).not.toContain("cd.backup/controller/restore-app");
});

test("restore-app is critical: confirmed over the task, signed for its node", async ({ page }) => {
  await backup(page);
  const pi = machine(page, "pi-1");
  await restoreButton(pi).click();
  await pi.getByRole("button", { name: `Ja, Daten von ${APP} aus ${RUN} zurücklegen`, exact: true }).click();
  // At level critical, which the admin of this world has: always confirmed.
  await answerConfirm(page);
  await expect.poll(() => names(page)).toContain("cd.backup/controller/restore-app");
  const [r] = await sent(page, "restore-app");
  expect(r.confirm).not.toBe("");
  const t = await page.evaluate(async () => {
    const b64 = await import("/assets/js/contracts/b64.js");
    const sign = await import("/assets/js/contracts/sign.js");
    const task = await import("/assets/js/contracts/task.js");
    const rec = window.__cdSent.find((s) => s.name === "restore-app");
    const x = task.parseTask(sign.parseEnvelope(b64.utf8(rec.task), task.MAX_TASK).payload);
    return { node: x.node, app: x.app, action: x.action, params: b64.fromUtf8(x.params) };
  });
  expect(t).toEqual({ node: "pi-1", app: "cd.backup", action: "restore-app",
    params: JSON.stringify({ run: RUN, app: APP }) });
  await expect(notice(page, `Die Daten von ${APP} werden zurückgelegt.`)).toBeVisible();
  await expect(pi.locator(".bkjob")).toContainText("Rücksicherung " + APP);
  // Back on the button it started from.
  await expect(restoreButton(pi)).toBeFocused();
});

// Held and full are two codes since U48, and each has its own sentence: the
// one passes by waiting, the other needs room made.
for (const [code, said, other] of [
  ["E_BUSY", "läuft gerade ein anderer Schritt an dieser App oder an den Sicherungen", "nicht genug Platz"],
  ["E_LIMIT", "nicht genug Platz", "anderer Schritt"],
]) {
  test(`a machine that answers ${code} says so in the window's own words`, async ({ page }) => {
    await backup(page, { backupRefuse: code, backupSaid: "ignoriert" });
    await machine(page, "pi-1").getByRole("button", { name: "pi-1 jetzt sichern", exact: true }).click();
    const n = notice(page, said);
    await expect(n).toBeVisible();
    await expect(n).not.toContainText(other);
    // No general code: the server's own sentence does not come through.
    await expect(n).not.toContainText("ignoriert");
  });
}

// The sentence of backup.MovedText comes as E_INTERNAL, the one code whose
// sentence the shell shows - and it is shown as text, never as markup.
test("a folder mounted after the start is named by the machine's sentence, as text", async ({ page }) => {
  const said = "Der Sicherungsordner wurde nach dem Start eingehängt oder ersetzt." +
    " <img src=x onerror=window.__pwned=1>";
  await backup(page, { listRefuse: "E_INTERNAL", backupSaid: said });
  const pi = machine(page, "pi-1");
  await expect(pi.locator("p.fail")).toContainText("Der Rechner sagt: " + said);
  await expect(pi.locator("img")).toHaveCount(0);
  expect(await page.evaluate(() => window.__pwned)).toBeUndefined();
});

test("a machine that refuses for want of rights has a sentence and no dead button", async ({ page }) => {
  await backup(page, { listRefuse: "E_FORBIDDEN" });
  const pi = machine(page, "pi-1");
  await expect(pi).toContainText("Dafür fehlen die Rechte auf diesem Rechner.");
  await expect(pi.getByRole("button")).toHaveCount(0);
});

test("an API on MariaDB has nothing of its own, and says so without a button", async ({ page }) => {
  await backup(page, { apiBackupNone: true });
  const api = machine(page, "Diese API");
  await expect(api).toContainText("keine eigene Datenbank");
  await expect(api.getByRole("button")).toHaveCount(0);
});

// At level root every root task is confirmed, so the window asks a controller
// only when the person presses the button - not once per machine on opening.
test("where every root task is confirmed, a controller's list waits for the button", async ({ page }) => {
  await backup(page, { level: "root" });
  const pi = machine(page, "pi-1");
  const show = pi.getByRole("button", { name: "Sicherungen von pi-1 anzeigen", exact: true });
  await expect(show).toBeVisible();
  expect(await lists(page, "pi-1")).toEqual([]);
  await show.click();
  await answerConfirm(page);
  await expect(pi).toContainText(RUN);
});

// What a machine writes is text: a program name and the message of a job are
// printable text to the contract, and "<" is printable.
test("a job's message and a run's program are shown as text, never as markup", async ({ page }) => {
  const evil = "<img src=x onerror=window.__pwned=1>";
  await backup(page, { backupMessage: evil, backupProgram: "cd-controller " + evil });
  const pi = machine(page, "pi-1");
  await expect(pi.locator(".bkrun")).toContainText("cd-controller " + evil);
  await pi.getByRole("button", { name: "pi-1 jetzt sichern", exact: true }).click();
  await expect(pi.locator(".bkjob")).toContainText(evil);
  await expect(page.locator(".backup img")).toHaveCount(0);
  expect(await page.evaluate(() => window.__pwned)).toBeUndefined();
});

// A restore answered while a job runs refreshes the machine again; the asking
// that was already waiting must not turn into a second chain, or a machine is
// asked twice as often as the pause says for as long as the job runs.
test("a refresh during a running job keeps one chain of asking, not two", async ({ page }) => {
  await backup(page, { backupRunning: 1000 });
  const pi = machine(page, "pi-1");
  await pi.getByRole("button", { name: "pi-1 jetzt sichern", exact: true }).click();
  await expect(pi.locator(".bkjob")).toContainText("läuft");
  await restoreButton(pi).click();
  await pi.getByRole("button", { name: `Ja, Daten von ${APP} aus ${RUN} zurücklegen`, exact: true }).click();
  await answerConfirm(page);
  await expect(notice(page, `Die Daten von ${APP} werden zurückgelegt.`)).toBeVisible();
  const from = await page.evaluate(() => Date.now());
  await page.waitForTimeout(5000);
  // One chain asks at most three times in five seconds at a pause of two; two
  // chains ask at least four times.
  const n = (await lists(page, "pi-1")).filter((l) => l.at > from).length;
  expect(n).toBeGreaterThanOrEqual(2);
  expect(n).toBeLessThanOrEqual(3);
});
// Two asks of one machine can be out at once: a second click on "sichern"
// while the first list is still on its way. Both come back and both used to arm
// a timer; the first stayed in the window's set but not in its map, so it asked
// on for as long as the job ran, and the machine was asked twice as often.
//
// THE PAGE'S OWN CLOCK, NOT THE SECONDS OF THE MACHINE, AND GAPS, NOT COUNTS:
// the asks carry the page's time, and what is held is how far apart they are.
// One chain asks every 3.2 s of page time (1.2 held at the machine, 2 waiting)
// and a slow engine only makes the gaps longer; two chains ask at the SAME
// instant, whatever the load. A count over eight real seconds was false red
// under load and a surviving mutant on a slow one, and a count over a stretch of
// page time depends on how fast each engine settles between two timers.
test("two asks of one machine that overlap still leave one chain of asking", async ({ page }) => {
  await page.clock.install();
  await backup(page, { backupRunning: 1000, listDelay: 1200 });
  const pi = machine(page, "pi-1");
  const run = pi.getByRole("button", { name: "pi-1 jetzt sichern", exact: true });
  // The first list of the machine is out for 1.2 s of the page's time.
  await page.clock.runFor(1500);
  await expect(run).toBeVisible();
  await page.clock.pauseAt(new Date(Date.now() + 600_000));
  await run.dispatchEvent("click");
  await run.dispatchEvent("click");
  const t0 = await page.evaluate(() => Date.now());
  // Page time goes on in small steps until the asks of the timers are there.
  // The two asks of the clicks stand at t0 and are not counted.
  let timed = [];
  for (let step = 0; step < 120 && timed.length < 4; step++) {
    await page.clock.runFor(250);
    await page.waitForTimeout(20);
    timed = (await lists(page, "pi-1")).map((l) => l.at).filter((at) => at > t0 + 1000);
  }
  expect(timed.length, "the chain asks on while the job runs").toBeGreaterThanOrEqual(4);
  for (let k = 1; k < timed.length; k++) {
    expect(timed[k] - timed[k - 1], "ask " + k + " follows its predecessor by a whole round").toBeGreaterThanOrEqual(3000);
  }
});
