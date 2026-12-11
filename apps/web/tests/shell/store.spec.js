import { readFileSync } from "node:fs";
import { test, expect } from "@playwright/test";
import { signIn, expectDesktop, skipWithoutLogin } from "../fixtures/page.js";
import { buildPackage, manifest } from "../fixtures/pkg.js";
import { vectors } from "../fixtures/vectors.js";

// WHERE THE STORE'S MESSAGES ARE READ, and why it moved: since
// docs/gestaltung.md point 4 a message that belongs to an app stands as a
// popup over THAT app's window, not in the strip at the bottom edge of the
// screen. So these cases ask for role=alert - the popup - where they used to
// ask for role=status. What they measure is unchanged: the whole sentence, in
// its order, and never as markup.
// The app store: the first app anybody opens, and the one that decides what
// runs on this installation afterwards.
//
// What every case here is really about is the same sentence: WHATEVER THE
// SHELL ACTS ON, IT CHECKED ITSELF. A catalog counts once its store's key out
// of the verified trust list has signed it; an upload counts once the shell's
// own arithmetic over the file matches what came back; a task carries the
// numbers the shell computed and no others; a standing approval carries the
// key of the list and never the one the answer suggested.
//
// The bytes come from shell/fake-link.js, the stand-in that goes with Task 17.
// It answers with REAL bytes that go through core.parseResult and
// catalog.verifyCatalog inside the shell, so what is measured here is the
// shell's own path; only where the bytes come from changes later. Its knobs
// live on window.__cdStore and what the shell sent on window.__cdSent.
//
// A DIALOG IS A FAILURE: alert, confirm and prompt are what a name out of a
// catalog would reach for if it ever became markup.
async function store(page, world = {}) {
  page.on("dialog", (d) => {
    throw new Error("something in the page opened a " + d.type() + ": " + d.message());
  });
  await page.addInitScript((w) => { window.__cdStore = w; }, world);
  await page.goto("/");
  await skipWithoutLogin(page);
  await signIn(page);
  await expectDesktop(page);
  await page.locator("#dock").getByRole("button", { name: "App-Store", exact: true }).click();
  await expect(page.locator(".store")).toBeVisible();
}

const tab = (page, name) => page.getByRole("tab", { name, exact: true });

// sent reads back what the shell handed the link, with the contracts of the
// page and not with a parser of the test's own: a task is read by
// sign.parseEnvelope and task.parseTask, exactly as every verifier reads it.
async function sentTask(page, name) {
  return page.evaluate(async (action) => {
    const b64 = await import("/assets/js/contracts/b64.js");
    const sign = await import("/assets/js/contracts/sign.js");
    const task = await import("/assets/js/contracts/task.js");
    const rec = window.__cdSent.find((s) => s.name === action);
    if (!rec || !rec.task) return null;
    const env = sign.parseEnvelope(b64.utf8(rec.task), task.MAX_TASK);
    const t = task.parseTask(env.payload);
    return {
      app: t.app, service: t.service, action: t.action, node: t.node,
      // The one JSON.parse in this tree, and it is not input from outside:
      // these bytes came out of the shell's own task, through
      // sign.parseEnvelope and task.parseTask, and nothing is done with them
      // but comparing. core.parseParams would be the contract's own reader,
      // and it is not exported - the shell writes parameters and reads none.
      params: JSON.parse(b64.fromUtf8(t.params)),
      hasSignature: env.sig.length === 64 && env.kid.length === 22,
    };
  }, name);
}

const names = (page) => page.evaluate(() => window.__cdSent.map((s) => s.app + "/" + s.name));

// answerConfirm types the password into the question and says yes.
//
// The password is READ OUT OF THE WORLD and not written here twice: where the
// world derives the admin's key from it (knob passwordKey), a password that
// had drifted apart from it would make the signature fail and the case would
// blame the shell for the fixture.
async function answerConfirm(page) {
  const pw = await page.evaluate(async () => (await import("/assets/js/shell/fake-link.js")).PASSWORD);
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  await expect(box).toBeVisible();
  await box.locator("input[type=password]").fill(pw);
  await box.getByRole("button", { name: "Bestätigen", exact: true }).click();
  await expect(box).toHaveCount(0);
}

// ---- a real chain, for the one case that measures the real TrustStore -----
//
// The same four-version chain trustlist.spec.js measures the store against:
// shared/testdata/trust.json is the common truth of Go and JavaScript, and it
// is served over a route as the answer of GET /api/v1/trust. The mock API
// cannot stand in for it - it builds its world with keys it makes at start-up,
// so no fixed anchor ever matches it.
const CHAIN = "admin adds a user, user adds an own key, passkey admin re-signs";

function chainCase() {
  const c = vectors("trust.json").find((x) => x.name === CHAIN);
  if (c === undefined) throw new Error(`store.spec: trust.json has no case "${CHAIN}"`);
  return c;
}

// Does this engine's Web Crypto know Ed25519? Every key in the chain is one,
// so an engine without it would measure the engine and not the shell. Probed
// with a real key out of the fixture, never decided by the engine's name.
async function hasEd25519(page) {
  return page.evaluate(async (c) => {
    const { b64decode } = await import("/assets/js/contracts/b64.js");
    const payload = JSON.parse(new TextDecoder().decode(b64decode(c.chain[0].payload)));
    let pub = null;
    for (const u of payload.users) {
      for (const k of u.keys) if (k.kind === "password") pub = k.pub;
    }
    try {
      await crypto.subtle.importKey("raw", b64decode(pub), { name: "Ed25519" }, false, ["verify"]);
      return true;
    } catch {
      return false;
    }
  }, chainCase());
}

// serveChain answers GET /api/v1/trust?from=N out of the fixture chain, the
// way shared/README.md ("Vor dem WebSocket") says the API does. `visible` is
// how many versions this API owns up to; __cdVisible() raises it to all of
// them, which is what a new version looks like from outside.
async function serveChain(page, c, { visible = c.chain.length } = {}) {
  const state = { visible, from: [] };
  await page.route(/\/api\/v1\/trust\?/, async (route) => {
    const from = Number(new URL(route.request().url()).searchParams.get("from"));
    state.from.push(from);
    const at = from - c.anchor.seq;
    if (at < 0 || at > state.visible) {
      await route.fulfill({
        status: 404, contentType: "application/json; charset=utf-8",
        body: JSON.stringify({ status: "error", code: "E_NOTFOUND", message: "Nicht gefunden." }),
      });
      return;
    }
    if (at === state.visible) { await route.fulfill({ status: 204 }); return; }
    const versions = c.chain.slice(at, state.visible);
    await route.fulfill({
      status: 200, contentType: "application/json; charset=utf-8",
      body: JSON.stringify({ versions, more: false }),
    });
  });
  await page.exposeFunction("__cdVisible", () => { state.visible = c.chain.length; });
  await page.exposeFunction("__cdAsked", () => state.from.slice());
  await page.exposeFunction("__cdForget", () => { state.from = []; });
  return state;
}

// ---------------------------------------------------------------- 1. catalog

test("the Apps tab shows an app only out of a catalog its store really signed", async ({ page }) => {
  await store(page);
  await tab(page, "Apps").click();
  // Three: the Terminal stands in the store's catalog because it is an app a
  // person activates, checked against a checksum that catalog signed.
  await expect(page.locator(".approw")).toHaveCount(3);
  await expect(page.locator(".approw").first()).toContainText("Notizen");
  await expect(page.locator(".storepanel")).not.toContainText("Der Katalog dieses Stores ist nicht echt.");
});

// The two sentences that must not be the same one. Point 65 of V1.2 is the
// measurement behind this pair: on a freshly installed plant the catalog was
// REAL (sign.Verify -> nil, the same key id on both sides) and the store still
// said "nicht echt", because the row the hourly round writes was not there yet
// and the empty case fell into the else branch meant for a forgery. A person
// who reads "nicht echt" has nothing to do; a person who reads "noch nicht
// geholt" has: wait, or look at Quellen.
//
// Both halves are measured HERE, one after the other in one run, because
// either alone proves nothing: a case that only shows the new sentence would
// also pass if the shell said it for a forged catalog too, and a case that
// only shows the old one would also pass if nothing had changed at all.
const NOT_FETCHED = "Der Katalog dieses Stores ist noch nicht geholt.";
const NOT_REAL = "Der Katalog dieses Stores ist nicht echt.";

test("an unfetched catalog says so, and a forged one still says it is not real", async ({ page }) => {
  // 1. no row yet: the API answers E_NOTFOUND (appstore.CodeFor over
  //    dbapi.ErrNotFound) and the store says what there is to do about it.
  await store(page, { noCatalog: true });
  await tab(page, "Apps").click();
  await expect(page.locator(".storepanel")).toContainText(NOT_FETCHED);
  await expect(page.locator(".storepanel")).not.toContainText(NOT_REAL);
  await expect(page.locator(".approw")).toHaveCount(0);

  // 2. the same shell, the same tab, a catalog signed by a key that is not
  //    the store's: the old sentence, unchanged. The else branch keeps what
  //    it names.
  await store(page, { foreignCatalog: true });
  await tab(page, "Apps").click();
  await expect(page.locator(".storepanel")).toContainText(NOT_REAL);
  await expect(page.locator(".storepanel")).not.toContainText(NOT_FETCHED);
  await expect(page.locator(".approw")).toHaveCount(0);
});

test("a catalog under a foreign signature shows the sentence and not one app", async ({ page }) => {
  // The store's entry in the trust list stays as it is; only the key that
  // signed the catalog is another one. That is the whole attack: an answer
  // from the API that looks like a catalog and was not signed by the store.
  await store(page, { foreignCatalog: true });
  await tab(page, "Apps").click();
  await expect(page.locator(".storepanel")).toContainText("Der Katalog dieses Stores ist nicht echt.");
  await expect(page.locator(".approw")).toHaveCount(0);
});

// ------------------------------------------------------------- 2. upload

// A package the shell has to weigh itself: manifest.json and one ui file.
const PKG = buildPackage(manifest({}));

test("the upload shows the checksum, the version and the UI checksum the shell computed", async ({ page }) => {
  await store(page);
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream", buffer: Buffer.from(PKG),
  });
  // The upload is critical, so the question comes before the bytes move.
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  // The three numbers on screen are the ones pack.packageUI computed in this
  // page out of these very bytes - computed a second time here, out of the
  // same file, and compared.
  const mine = await page.evaluate(async (bytes) => {
    const pack = await import("/assets/js/contracts/pack.js");
    const b64 = await import("/assets/js/contracts/b64.js");
    const u = await pack.packageUI(new Blob([new Uint8Array(bytes)]).stream());
    return {
      id: u.manifest.id, version: u.manifest.version,
      sha256: b64.b64encode(u.packageSha256), ui: b64.b64encode(u.sha256),
    };
  }, Array.from(PKG));
  await expect(page.locator(".upfacts")).toContainText(mine.version);
  await expect(page.locator(".upfacts")).toContainText(mine.sha256);
  await expect(page.locator(".upfacts")).toContainText(mine.ui);
  await expect(page.locator(".store").getByRole("button", { name: "Aktivieren" })).toBeVisible();
});

test("an answer that names another package breaks the upload off and activates nothing", async ({ page }) => {
  // The API answers with a checksum of its own. Nothing else is changed, so
  // what refuses here is the comparison and not the reader.
  await store(page, { uploadTwist: { sha256: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAM" } });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream", buffer: Buffer.from(PKG),
  });
  await answerConfirm(page);
  await expect(page.locator(".upfail"))
    .toHaveText("Die Anlage hat ein anderes Paket bekommen, als geschickt wurde.");
  await expect(page.locator(".store").getByRole("button", { name: "Aktivieren" })).toHaveCount(0);
  expect(await names(page)).not.toContain("cd.store/activate");
});

// THE UPLOAD IS SIGNED AND CONFIRMED, and until 20.11.2026 it was neither.
// auth/setup.js gives the admin role level critical, cd.store/api/upload is
// critical (core.critical), so the trust list asks the person again, and the
// API refuses an OPEN without a task and a confirmation with E_CONFIRM
// (shared/task/task.go Check). Every case of the upload was green anyway,
// because the stand-in put the admin's role at level "off", where nobody is
// ever asked (docs/befunde-17-18-10-2026.md). Two holes that hid each other.
test("the upload carries a signed task, and the person's confirmation with it", async ({ page }) => {
  await store(page, { passwordKey: true });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream", buffer: Buffer.from(PKG),
  });
  await answerConfirm(page);
  await expect(page.locator(".store").getByRole("button", { name: "Aktivieren" })).toBeVisible();
  // SERVICE api AND NO NODE: the upload runs on the API, which checks the
  // task against node "" (task.Input.Node). A task is allowed there; what
  // wire.encodeOpen refuses is a confirmation WITHOUT one.
  const t = await sentTask(page, "upload");
  expect(t).toMatchObject({ app: "cd.store", service: "api", action: "upload", node: "", hasSignature: true });
  // The confirmation travelled on the same OPEN. It is read back through
  // wire.encodeOpen/parseOpen - the reader the API runs, which refuses a
  // confirmation that is no proof and one without a task beside it.
  const ok = await page.evaluate(async () => {
    const b64 = await import("/assets/js/contracts/b64.js");
    const wire = await import("/assets/js/contracts/wire.js");
    const core = await import("/assets/js/contracts/core.js");
    const action = core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_UPLOAD);
    const rec = window.__cdSent.find((s) => s.name === "upload");
    if (!rec || !rec.confirm) return { there: false, kind: "", critical: core.critical(action, null) };
    const open = wire.parseOpen(wire.encodeOpen({
      app: action.app, service: action.service, action: action.name,
      params: null, window: wire.DEFAULT_WINDOW, e2e: null,
      taskBytes: b64.utf8(rec.task), confirmBytes: b64.utf8(rec.confirm),
    }));
    return { there: true, kind: open.confirm.kind, critical: core.critical(action, null) };
  });
  expect(ok).toEqual({ there: true, kind: "password", critical: true });
});

// Asked BEFORE a byte goes out: a person who says no has sent nothing. The
// stand-in records a refused OPEN too, so "nothing" means not even a try.
test("saying no to the question sends no package", async ({ page }) => {
  await store(page);
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream", buffer: Buffer.from(PKG),
  });
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  await expect(box).toBeVisible();
  await box.getByRole("button", { name: "Abbrechen", exact: true }).click();
  await expect(box).toHaveCount(0);
  await expect(page.getByRole("alert")).toContainText("Nichts geändert.");
  expect(await names(page)).not.toContain("cd.store/upload");
  await expect(page.locator(".store").getByRole("button", { name: "Aktivieren" })).toHaveCount(0);
});

// ------------------------------------------------------- 3. activate signs

test("the activate task carries the shell's own checksums and the manifest's needs", async ({ page }) => {
  await store(page);
  await tab(page, "Hochladen").click();
  const pkg = buildPackage(manifest({ needs: ["network"] }));
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream", buffer: Buffer.from(pkg),
  });
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  // Every right the manifest asks for has to be allowed by hand; the box is
  // named after the right, so nobody has to know which box means what.
  await page.locator(".store").getByRole("checkbox", { name: /Netz/ }).check();
  await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
  // A SECOND QUESTION, about a second document: an activation that grants a
  // right is critical (core.critical reads grants.length > 0).
  await answerConfirm(page);
  await expect.poll(() => names(page)).toContain("cd.store/activate");
  const t = await sentTask(page, "activate");
  const mine = await page.evaluate(async (bytes) => {
    const pack = await import("/assets/js/contracts/pack.js");
    const b64 = await import("/assets/js/contracts/b64.js");
    const u = await pack.packageUI(new Blob([new Uint8Array(bytes)]).stream());
    return { sha256: b64.b64encode(u.packageSha256), ui: b64.b64encode(u.sha256) };
  }, Array.from(pkg));
  expect(t.app).toBe("cd.store");
  expect(t.service).toBe("controller");
  expect(t.action).toBe("activate");
  expect(t.hasSignature).toBe(true);
  expect(t.params).toEqual({
    app: "de.example.notizen", version: "1.2.0",
    sha256: mine.sha256, ui: mine.ui, store: "local", grants: ["network"],
  });
});

test("a right the admin did not allow stops the activation", async ({ page }) => {
  await store(page);
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd",
    mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({ needs: ["network"] }))),
  });
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  // The box stays empty on purpose.
  await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
  await expect(page.getByRole("alert")).toContainText("Bitte alle Rechte erlauben");
  expect(await names(page)).not.toContain("cd.store/activate");
});

// ------------------------------------------- 3b what the machine itself said
// A refusal of an activation showed ONE sentence for every reason there is:
// "Das hat der Rechner nicht angenommen. Bitte es noch einmal versuchen."
// The catch did not even give the error a name, so whatever the controller
// said was dropped here.
//
// It matters most where the code says least. A controller that answers
// E_INTERNAL because its data disk cannot encrypt knows what the person has to
// do - use ext4 or f2fs - and "Bitte es noch einmal versuchen." is wrong twice
// over: it asks for a repeat of what cannot work, and it buries the one line
// that says why.
//
// IT IS THE SENTENCE BESIDE THE SHELL'S OWN, NOT INSTEAD OF IT, and marked as
// the server's. An earlier draft of this case showed the server's line ALONE
// and held that "Bitte es noch einmal versuchen." must then be gone. That is
// the other of the two decisions that were open, and it was not taken: the
// shell's own sentence says who refused and what this screen did, the person
// must be able to tell words from the other end of the line from the window's
// own, and dropping a wording on a server's say-so is the more generous of the
// two - the house rule reads the other way. So "Der Rechner sagt:" leads the
// server's line in, and nothing of the shell's is given up for it.
//
// The error here comes from the stand-in, built as the real ChannelError of
// net/channel.js - so the guard that decides WHETHER a sentence may be shown
// really runs. That the sentence survives the frame at all is measured where
// the frame is: shell/closemessage.spec.js.
test("a refusal shows the words of the machine, marked as the machine's",
  async ({ page }) => {
    const said = "Bitte ext4 oder f2fs mit aktivierter Verschlüsselung verwenden.";
    await store(page, { refuseActivate: said });
    await tab(page, "Hochladen").click();
    await page.locator(".store input[type=file]").setInputFiles({
      name: "notizen.cd", mimeType: "application/octet-stream",
      buffer: Buffer.from(buildPackage(manifest({ needs: ["network"] }))),
    });
    await answerConfirm(page);
    await expect(page.locator(".upfacts")).toBeVisible();
    await page.locator(".store").getByRole("checkbox", { name: /Netz/ }).check();
    await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
    await answerConfirm(page);
    // Whole and in this order: the shell's own first, then whose words follow,
    // then the words.
    await expect(page.getByRole("alert")).toHaveText(
      "Das hat der Rechner nicht angenommen. Bitte es noch einmal versuchen. "
      + "Der Rechner sagt: " + said,
    );
  });

test("a sentence under a code that says what to do never reaches the screen", async ({ page }) => {
  // THE GUARD, AT THE SCREEN. E_VERIFY says "Unterschrift ungültig.", which
  // names what is wrong, so a server may not put its words beside it - and the
  // screen must not have a second way in. The stand-in hands the same sentence
  // under that code, and nothing of it arrives.
  const said = "Bitte ext4 oder f2fs mit aktivierter Verschlüsselung verwenden.";
  await store(page, { refuseActivate: said, refuseActivateCode: "E_VERIFY" });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({ needs: [] }))),
  });
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
  await expect(page.getByRole("alert"))
    .toHaveText("Das hat der Rechner nicht angenommen. Bitte es noch einmal versuchen.");
  await expect(page.getByRole("alert")).not.toContainText("Der Rechner sagt");
  await expect(page.getByRole("alert")).not.toContainText("f2fs");
});

test("a refusal for want of system rights says so, and where they are given", async ({ page }) => {
  // E_FORBIDDEN is what a root task gets on a server where the person holds no
  // system rights, and "Bitte es noch einmal versuchen." sends him into a
  // repeat that cannot work (measured on the real Debian machine, 18.10.2026).
  // The case above is the other half: every other code keeps the general
  // sentence, so this one cannot pass by blaming the rights for everything.
  // The stand-in's sentence must not show either: E_FORBIDDEN is no general
  // code, so the real ChannelError keeps no text of the other side.
  await store(page, { refuseActivate: "ignored", refuseActivateCode: "E_FORBIDDEN" });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({ needs: [] }))),
  });
  // The upload is signed and confirmed since #257, as in the case above.
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
  await expect(page.getByRole("alert")).toHaveText(
    "Auf diesem Server fehlen dafür die Systemrechte. Vergeben werden sie in "
    + "„Benutzer und Rechte“, Reiter „Server“, mit „Systemrechte ändern“.",
  );
});

// noFscryptText is the controller's own sentence, READ OUT OF THE GO SOURCE
// and not copied here. It is the one occasion this whole change exists for -- a
// controller whose data disk cannot encrypt a directory names the file systems
// that work (apps/server-controller/classes/runtime/data.go, NoFscryptText; the
// controller puts it in its CLOSE under E_INTERNAL in serve/activate.go) -- and
// a copy in this file would go on passing after somebody reworded the German.
// Two lines joined by + in Go, so both halves are picked up.
function noFscryptText() {
  const src = readFileSync(new URL("../../../../apps/server-controller/classes/runtime/data.go", import.meta.url), "utf8");
  const at = src.indexOf("const NoFscryptText =");
  if (at < 0) throw new Error("NoFscryptText is not in runtime/data.go any more");
  const parts = [...src.slice(at, src.indexOf("\n\n", at)).matchAll(/"((?:[^"\\]|\\.)*)"/g)].map((m) => m[1]);
  if (parts.length === 0) throw new Error("NoFscryptText has no text in runtime/data.go");
  return parts.join("");
}

test("the sentence of a disk that cannot encrypt arrives on the screen", async ({ page }) => {
  // THE OCCASION, end to end on this side of the line: the controller's own
  // words, under the code it really sends, in the window the person is looking
  // at. Before this change nothing of this shell read close.message, so this
  // sentence reached nobody and the person was told "Interner Fehler." and to
  // try again - on a kernel where every activation ends the same way.
  const said = noFscryptText();
  expect(said).toContain("ext4");
  await store(page, { refuseActivate: said });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({ needs: [] }))),
  });
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
  await expect(page.getByRole("alert")).toHaveText(
    "Das hat der Rechner nicht angenommen. Bitte es noch einmal versuchen. "
    + "Der Rechner sagt: " + said,
  );
});

test("the words of the machine go on the screen as text, never as markup", async ({ page }) => {
  // These are characters from the other end of the line, in the person's own
  // window. A dialog is already a failure in this file (store(), above); this
  // one holds the other half: the sentence is READ OUT as it came, and no tag
  // of it became an element.
  const said = "<b>ext4</b> & f2fs <img src=x onerror=alert(1)>";
  await store(page, { refuseActivate: said });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({ needs: [] }))),
  });
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
  await expect(page.getByRole("alert")).toContainText("Der Rechner sagt: " + said);
  expect(await page.locator("[role=alert] b, [role=alert] img").count()).toBe(0);
});

test("a refusal with nothing to say keeps the sentence the shell has", async ({ page }) => {
  // The control beside it: almost every close carries the code's own standard
  // sentence (Go: wire.Error), and net/channel.js hands none of those on. Then
  // there is nothing to show but the shell's own words, and they stay.
  await store(page, { refuseActivate: "" });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd", mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({ needs: [] }))),
  });
  await answerConfirm(page);
  await expect(page.locator(".upfacts")).toBeVisible();
  await page.locator(".store").getByRole("button", { name: "Aktivieren" }).click();
  // It went through, because an empty knob is no refusal - the control that
  // the knob is what makes the case above fail, and not the upload.
  await expect(page.getByRole("alert")).toContainText("Die App ist eingerichtet.");
});

// ---------------------------------------------------------------- 4. target

test("the target list offers only controllers that are online and run services", async ({ page }) => {
  await store(page, {
    nodes: [
      { node: "pi-1", kind: "controller", online: true, roles: ["services"], version: "1.0.0", arch: "arm64" },
      { node: "pi-2", kind: "controller", online: false, roles: ["services"], version: "1.0.0", arch: "arm64" },
      { node: "api-1", kind: "controller", online: true, roles: ["api"], version: "1.0.0", arch: "amd64" },
      { node: "pi-3", kind: "controller", online: true, roles: ["services", "db"], version: "1.0.0", arch: "arm64" },
      // A row of another kind is no target even with the role (A8a).
      { node: "api-2", kind: "api", online: true, roles: ["services"] },
    ],
  });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd",
    mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({
      services: [{ name: "dienst", command: ["/usr/bin/dienst"] }],
      ui: null,
    }))),
  });
  await answerConfirm(page);
  // WAITED FOR THE SELECT, NOT FOR .upfacts: the numbers of the file stand on
  // screen before anything is sent, and the box comes only after the question
  // and the answer - a list read a moment too early is an empty one.
  await expect(page.locator(".store select.target")).toBeVisible();
  const opts = page.locator(".store select.target option");
  expect(await opts.allTextContents()).toEqual(["pi-1", "pi-3"]);
});

test("a controller whose version is unreadable is still offered as a target", async ({ page }) => {
  // The release binaries that went out stamped 0.0.0-dev
  // (docs/vertraege-v1.2.md, point 71). version is shown and nothing else, so
  // it is emptied and the machine stays offerable - a machine that runs
  // services does not stop running them because a word in a column cannot be
  // read.
  await store(page, {
    nodes: [
      { node: "pi-1", kind: "controller", online: true, roles: ["services"], version: "0.0.0-dev", arch: "arm64" },
      { node: "pi-2", kind: "controller", online: true, roles: ["services"], version: "1.0.0", arch: "arm64" },
    ],
  });
  await tab(page, "Hochladen").click();
  await page.locator(".store input[type=file]").setInputFiles({
    name: "notizen.cd",
    mimeType: "application/octet-stream",
    buffer: Buffer.from(buildPackage(manifest({
      services: [{ name: "dienst", command: ["/usr/bin/dienst"] }],
      ui: null,
    }))),
  });
  await answerConfirm(page);
  await expect(page.locator(".store select.target")).toBeVisible();
  const opts = page.locator(".store select.target option");
  expect(await opts.allTextContents()).toEqual(["pi-1", "pi-2"]);
  await expect(page.locator(".installbox p.fail")).toHaveCount(0);
});

test("a role the contract does not know throws the list away, and the box names the field",
  async ({ page }) => {
    // roles decide whether an app may run on that machine at all, so an
    // unreadable one is not softened: the whole answer goes. What changes is
    // the sentence - it names the field instead of asking for the window to be
    // opened again, which would have changed nothing.
    await store(page, {
      nodes: [
        { node: "pi-1", kind: "controller", online: true, roles: ["dienste"], version: "1.0.0", arch: "arm64" },
      ],
    });
    await tab(page, "Hochladen").click();
    await page.locator(".store input[type=file]").setInputFiles({
      name: "notizen.cd",
      mimeType: "application/octet-stream",
      buffer: Buffer.from(buildPackage(manifest({
        services: [{ name: "dienst", command: ["/usr/bin/dienst"] }],
        ui: null,
      }))),
    });
    await answerConfirm(page);
    await expect(page.locator(".upfacts")).toBeVisible();
    await expect(page.locator(".installbox p.fail")).toHaveText(
      "Eine Angabe dieses Servers ist unlesbar (roles).");
    expect(await page.locator(".store select.target").count()).toBe(0);
  });

// ---------------------------------------------------------------- 5. updates

test("a downloaded update installs on one click, with a signed root task", async ({ page }) => {
  const sha = "BgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgY";
  await store(page, {
    updates: [{
      target: "cd-web", node: "web-1", installed: "1.0.0", available: "1.1.0",
      sha256: sha, key: "", mode: "semi", window: "", state: "downloaded",
    }],
  });
  await tab(page, "Updates").click();
  await page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" }).click();
  await expect.poll(() => names(page)).toContain("cd.store/install");
  const t = await sentTask(page, "install");
  expect(t.action).toBe("install");
  expect(t.node).toBe("web-1");
  expect(t.hasSignature).toBe(true);
  expect(t.params).toEqual({ target: "cd-web", version: "1.1.0", sha256: sha });
});

// On MariaDB a new cd-api must not meet an old schema (P7 (a)): the API names
// the controller that plays the migrations in by a row of its own, and a
// click on the cd-api update signs migrate for THAT row first - its node, its
// version, the checksum of the file lying ready there - and install only once
// the migration ended ok.
const API_SHA = "BgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgY";
const DB_SHA = "BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc";
function apiRows(migrateState = "downloaded") {
  return [
    { target: "cd-api", node: "api-1", installed: "1.0.0", available: "1.1.0",
      sha256: API_SHA, key: "", mode: "semi", window: "", state: "downloaded" },
    { target: "cd-api", node: "db-1", installed: "", available: "1.1.0",
      sha256: migrateState === "downloaded" ? DB_SHA : "", key: "", mode: "semi", window: "",
      state: migrateState, migrate: true },
  ];
}

test("a cd-api update migrates on the migration node first, then installs", async ({ page }) => {
  await store(page, { updates: apiRows() });
  await tab(page, "Updates").click();
  // The migration row is no update of its own: one row, one button.
  await expect(page.locator(".store .uprow")).toHaveCount(1);
  await page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" }).click();
  await expect.poll(() => names(page)).toContain("cd.store/install");
  expect((await names(page)).filter((n) => n === "cd.store/migrate" || n === "cd.store/install"))
    .toEqual(["cd.store/migrate", "cd.store/install"]);
  const m = await sentTask(page, "migrate");
  expect(m.node).toBe("db-1");
  expect(m.hasSignature).toBe(true);
  expect(m.params).toEqual({ target: "cd-api", version: "1.1.0", sha256: DB_SHA });
  const i = await sentTask(page, "install");
  expect(i.node).toBe("api-1");
  expect(i.params).toEqual({ target: "cd-api", version: "1.1.0", sha256: API_SHA });
});

// SQLite has no migration node, so the API sends no row with migrate: true
// (shared/README.md, "Updates per Klick"): the click installs cd-api at once,
// with no migrate in front of it and no sentence about a database server.
// The MariaDB case without a node is "needsmigration" below, and has no button.
test("a cd-api update without a migration row installs at once", async ({ page }) => {
  await store(page, { updates: [apiRows()[0]] });
  await tab(page, "Updates").click();
  await page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" }).click();
  await expect.poll(() => names(page)).toContain("cd.store/install");
  expect(await names(page)).not.toContain("cd.store/migrate");
  const i = await sentTask(page, "install");
  expect(i.node).toBe("api-1");
  expect(i.params).toEqual({ target: "cd-api", version: "1.1.0", sha256: API_SHA });
  await expect(page.getByText("Der Datenbankserver hat diese Fassung noch nicht bereit.", { exact: false }))
    .toHaveCount(0);
});

test("a migration that did not run through installs no API", async ({ page }) => {
  await store(page, { updates: apiRows(), refuseMigrate: "E_INTERNAL" });
  await tab(page, "Updates").click();
  await page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" }).click();
  await expect.poll(() => names(page)).toContain("cd.store/migrate");
  // Its own sentence: "Das hat der Rechner nicht angenommen" read like the
  // update itself was refused, and the person could not tell that the API was
  // never touched.
  await expect(page.getByRole("alert")).toHaveText(
    "Die Datenbank konnte nicht auf den neuen Stand gebracht werden. " +
    "Die neue Fassung wurde nicht installiert. Bitte es noch einmal versuchen.");
  expect(await names(page)).not.toContain("cd.store/install");
});

test("a migration node without this version ready stops the update with a sentence", async ({ page }) => {
  await store(page, { updates: apiRows("available") });
  await tab(page, "Updates").click();
  await page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" }).click();
  await expect(page.getByText(
    "Der Datenbankserver hat diese Fassung noch nicht bereit. Bitte es später noch einmal versuchen.")).toBeVisible();
  const sent = await names(page);
  expect(sent).not.toContain("cd.store/migrate");
  expect(sent).not.toContain("cd.store/install");
});

test("cd-api waiting for the migration node has no update button", async ({ page }) => {
  await store(page, {
    updates: [{ target: "cd-api", node: "api-1", installed: "1.0.0", available: "1.1.0",
      sha256: "", key: "", mode: "semi", window: "", state: "needsmigration" }],
  });
  await tab(page, "Updates").click();
  await expect(page.locator(".store .uprow")).toContainText("Wartet auf den Datenbankserver");
  await expect(page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" })).toHaveCount(0);
});

test("with confirmation, migrate and install are each confirmed", async ({ page }) => {
  await store(page, { level: "root", updates: apiRows() });
  await tab(page, "Updates").click();
  await page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" }).click();
  await answerConfirm(page);
  await expect.poll(() => names(page)).toContain("cd.store/migrate");
  expect(await names(page)).not.toContain("cd.store/install");
  await answerConfirm(page);
  await expect.poll(() => names(page)).toContain("cd.store/install");
});

test("an update that wants new rights offers the activation and no update button", async ({ page }) => {
  await store(page, {
    updates: [{
      target: "org.sorglos.terminal", node: "pi-1", installed: "1.0.0", available: "1.1.0",
      sha256: "BgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgY", key: "", mode: "notify",
      window: "", state: "needsgrants",
    }],
  });
  await tab(page, "Updates").click();
  await expect(page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" })).toHaveCount(0);
  await expect(page.locator(".store")
    .getByRole("button", { name: "Neue Version mit neuen Rechten aktivieren" })).toHaveCount(1);
});

test("an update with new rights says the catalog is not fetched yet, not that it is forged",
  async ({ page }) => {
    // The update row reads the store's catalog for the checksums of the new
    // version, and its catch said "Der Katalog dieses Stores ist nicht echt."
    // for every failure there is - also for the catalog this API has simply
    // not fetched yet (E_NOTFOUND), which the Apps tab has told apart since
    // V1.2 point 65. Both places now take their sentence from catalogFault.
    await store(page, {
      noCatalog: true,
      updates: [{
        target: "org.sorglos.terminal", node: "pi-1", installed: "1.0.0", available: "1.1.0",
        sha256: "BgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgY", key: "", mode: "notify",
        window: "", state: "needsgrants",
      }],
    });
    await tab(page, "Updates").click();
    await page.locator(".store")
      .getByRole("button", { name: "Neue Version mit neuen Rechten aktivieren" }).click();
    // The catalog was really asked for: what is measured is the answer to it.
    await expect.poll(() => names(page)).toContain("cd.store/catalog");
    await expect(page.getByRole("alert")).toHaveText(
      "Der Katalog dieses Stores ist noch nicht geholt. CirroDesk sieht stündlich nach; "
      + "unter Quellen steht, wann es das letzte Mal geklappt hat.",
    );
  });

// ----------------------------------------------------------- 6. standing yes

test("a standing approval takes its key from the trust list, never from the answer", async ({ page }) => {
  // The answer carries a key of its own - 32 bytes of 0xEE - and it is the
  // one key that may never end up in the list.
  const liar = "7u7u7u7u7u7u7u7u7u7u7u7u7u7u7u7u7u7u7u7u7u4";
  await store(page, {
    // A version of the trust list is checked by the shell against the list in
    // force before it is sent (trust.advance in standingYes), so the admin's
    // key has to be one somebody can really sign with.
    passwordKey: true,
    updates: [
      {
        target: "cd-api", node: "api-1", installed: "1.0.0", available: "1.1.0",
        sha256: "", key: liar, mode: "notify", window: "", state: "available",
      },
      {
        target: "org.sorglos.terminal", node: "pi-1", installed: "1.0.0", available: "1.1.0",
        sha256: "", key: liar, mode: "notify", window: "", state: "available",
      },
    ],
  });
  await tab(page, "Updates").click();
  // Both rows go to "automatisch": a CirroDesk part, which takes the release key,
  // and an app, which takes the key of its store. A standing approval is a
  // new version of the trust list, so the admin signs each one.
  await page.locator(".store select.mode").first().selectOption("auto");
  await answerConfirm(page);
  await expect.poll(() => names(page)).toContain("cd.users/trust");
  await page.locator(".store select.mode").nth(1).selectOption("auto");
  await answerConfirm(page);
  await expect.poll(async () => (await names(page)).filter((n) => n === "cd.users/trust").length).toBe(2);

  // The new versions are read back with the contract, out of the bytes the
  // shell really sent.
  const auto = await page.evaluate(async () => {
    const b64 = await import("/assets/js/contracts/b64.js");
    const trust = await import("/assets/js/contracts/trust.js");
    const recs = window.__cdSent.filter((s) => s.name === "trust");
    const out = [];
    for (const r of recs) {
      const signed = trust.parseSigned(b64.b64decode(r.body));
      const l = await trust.parseList(signed.payload);
      out.push({
        seq: l.seq,
        prev: b64.b64encode(l.prev),
        hash: b64.b64encode(await trust.hash(signed)),
        auto: l.auto.map((a) => ({ target: a.target, key: b64.b64encode(a.key) })),
      });
    }
    return { rows: out, store: window.__cdStoreKey, release: window.__cdReleaseKey, liar: window.__cdLiarKey };
  });
  const last = auto.rows[auto.rows.length - 1].auto;
  const byTarget = Object.fromEntries(last.map((a) => [a.target, a.key]));
  expect(byTarget["cd-api"]).toBe(auto.release);
  expect(byTarget["org.sorglos.terminal"]).toBe(auto.store);
  for (const a of last) expect(a.key).not.toBe(auto.liar);
  // And the setting itself went to the API as well.
  expect(await names(page)).toContain("cd.store/set-update");

  // THE CHAIN, AND NOT TWICE THE SAME NUMBER. Fixrunde 1 found what the lines
  // above alone let through: the store threw the answer away, the version in
  // force never moved, and the second approval was built on the same prev as
  // the first - two versions at one seq, a fork of the root everything hangs
  // from. The assertions above did not see it, because the LAST of two forks
  // still carries its own key correctly.
  expect(auto.rows.map((r) => r.seq)).toEqual([2, 3]);
  expect(auto.rows[1].prev).toBe(auto.rows[0].hash);
  // And the second version keeps the first approval instead of losing it,
  // which a version built on the older list would.
  expect(auto.rows[0].auto.map((a) => a.target)).toEqual(["cd-api"]);
  expect(last.map((a) => a.target)).toEqual(["cd-api", "org.sorglos.terminal"]);
});

test("two standing approvals in a row are a chain the contract itself accepts", async ({ page }) => {
  // The strongest way to say the same thing, and the one that would hold
  // without the stand-in: hand BOTH versions to trust.advance, the very
  // function the API and every controller run on them. It checks the
  // signature against the keys of the version before, seq = seq + 1 and
  // prev = the hash of that version. A fork fails it on the second version.
  //
  // For that the admin's key has to be a key somebody can really sign with,
  // so this world derives it from the password with proof.deriveSeed, exactly
  // as the shell does when it asks for the password again. One Argon2id at
  // start-up is what the knob costs.
  await store(page, {
    passwordKey: true,
    updates: [
      { target: "cd-api", node: "api-1", installed: "1.0.0", available: "1.1.0",
        sha256: "", key: "", mode: "notify", window: "", state: "available" },
      { target: "org.sorglos.terminal", node: "pi-1", installed: "1.0.0", available: "1.1.0",
        sha256: "", key: "", mode: "notify", window: "", state: "available" },
    ],
  });
  await tab(page, "Updates").click();
  await page.locator(".store select.mode").first().selectOption("auto");
  await answerConfirm(page);
  await expect.poll(() => names(page)).toContain("cd.users/trust");
  await page.locator(".store select.mode").nth(1).selectOption("auto");
  await answerConfirm(page);
  await expect.poll(async () => (await names(page)).filter((n) => n === "cd.users/trust").length).toBe(2);

  const got = await page.evaluate(async () => {
    const b64 = await import("/assets/js/contracts/b64.js");
    const trust = await import("/assets/js/contracts/trust.js");
    // Version 1 of the world THIS shell started from. Asking fakeWorld()
    // again would build another world - another store key, another version 1 -
    // and clear the record of what was sent on the way.
    const start = window.__cdListFirst;
    const chain = window.__cdSent.filter((s) => s.name === "trust")
      .map((r) => trust.parseSigned(b64.b64decode(r.body)));
    try {
      const end = await trust.advance({ list: start.list, hash: start.hash }, chain);
      return { ok: true, seq: end.list.seq, auto: end.list.auto.map((a) => a.target) };
    } catch (e) {
      return { ok: false, why: String(e.message) };
    }
  });
  expect(got).toEqual({ ok: true, seq: 3, auto: ["cd-api", "org.sorglos.terminal"] });
});

test("a version the shell cannot convince itself of is never sent", async ({ page }) => {
  // No knob, so the admin's key in this world is a key nobody can sign with:
  // the proof the shell builds over the new version does not verify against
  // the list in force. trust.advance - the very check the API and every
  // controller run - refuses it, and the shell refuses it first. A version
  // that was signed and turned away afterwards has already left the signature
  // behind.
  await store(page, {
    updates: [{
      target: "cd-api", node: "api-1", installed: "1.0.0", available: "1.1.0",
      sha256: "", key: "", mode: "notify", window: "", state: "available",
    }],
  });
  await tab(page, "Updates").click();
  await page.locator(".store select.mode").first().selectOption("auto");
  await answerConfirm(page);
  await expect(page.getByRole("alert")).toContainText("keine gültige Vertrauensliste");
  expect(await names(page)).not.toContain("cd.users/trust");
  // And the setting is not switched either: what is on screen is what is in
  // force.
  await expect(page.locator(".store select.mode").first()).toHaveValue("notify");
  expect(await names(page)).not.toContain("cd.store/set-update");
});

test("refresh does with the number what the store depends on", async ({ page }) => {
  // MEASURED AGAINST THE REAL TrustStore, not taken from a suggestion: the
  // line in standingYes hands the seq of the answer to trust.refresh and then
  // requires the version in force to have reached it. This is what that call
  // really does, over the real class, the real fetch and a real chain out of
  // shared/testdata/trust.json.
  await page.goto("/");
  test.skip(!(await hasEd25519(page)),
    "no Ed25519 in this engine's Web Crypto: no version of any chain here can be verified");
  const c = chainCase();
  const state = await serveChain(page, c, { visible: 1 });
  const got = await page.evaluate(async (raw) => {
    const { b64decode } = await import("/assets/js/contracts/b64.js");
    const { TrustStore } = await import("/assets/js/shell/trustlist.js");
    const s = new TrustStore();
    const start = await s.bootstrap({ seq: raw.seq, hash: b64decode(raw.hash) });
    // A hint that is not higher than the version in force: nothing moves and
    // nobody is asked. That is the case the store hits when the API answers
    // with a number this browser already has.
    await window.__cdForget();
    const same = await s.refresh(start);
    const older = await s.refresh(1);
    const askedAfterSame = (await window.__cdAsked()).length;
    // Now the API owns up to the versions the store has just written, and the
    // hint names the newest of them: the chain is followed and the answer is
    // the number that is then in force.
    await window.__cdVisible();
    const moved = await s.refresh(4);
    return { start, same, older, askedAfterSame, moved, inForce: s.current().list.seq };
  }, { seq: c.anchor.seq, hash: c.anchor.hash });
  expect(got.start).toBe(1);
  // Not higher than what is in force: the number in force comes back, and
  // no request was made for either of the two.
  expect(got.same).toBe(1);
  expect(got.older).toBe(1);
  expect(got.askedAfterSame).toBe(0);
  // Higher: the list really moved, and the answer is the new number.
  expect(got.moved).toBe(4);
  expect(got.inForce).toBe(4);
  expect(state.from.length).toBeGreaterThan(0);
});

// ------------------------------------------------------------ 7. paid apps

test("a paid app shows the installation and the key, and takes a licence file", async ({ page }) => {
  await store(page);
  await tab(page, "Apps").click();
  await page.locator(".approw").filter({ hasText: "Tresor" }).getByRole("button", { name: "Kaufen" }).click();
  await expect(page.locator(".buy")).toBeVisible();
  const shown = await page.locator(".buy").textContent();
  const key = await page.evaluate(() => window.__cdInstallKey);
  expect(shown).toContain(key.installation);
  expect(shown).toContain(key.key);
  await expect(page.locator(".buy").getByRole("button", { name: "Kopieren" })).toBeVisible();
  await page.locator(".buy input[type=file]").setInputFiles({
    name: "lizenz.cdlic", mimeType: "application/octet-stream", buffer: Buffer.from("LIZENZ-BYTES"),
  });
  await expect.poll(() => names(page)).toContain("cd.store/license");
  const body = await page.evaluate(() => window.__cdSent.find((s) => s.name === "license").body);
  expect(Buffer.from(body, "base64").toString("utf8")).toBe("LIZENZ-BYTES");
});

// ----------------------------------------------- confirming what was signed

test("a policy that asks for a confirmation stops the task until it is given", async ({ page }) => {
  // The role of this admin is at level "root", so every root task needs the
  // user to sign the task bytes a second time (trust.needsConfirm).
  await store(page, {
    level: "root",
    updates: [{
      target: "cd-web", node: "web-1", installed: "1.0.0", available: "1.1.0",
      sha256: "BgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgYGBgY", key: "", mode: "semi",
      window: "", state: "downloaded",
    }],
  });
  await tab(page, "Updates").click();
  await page.locator(".store").getByRole("button", { name: "Jetzt aktualisieren" }).click();
  await expect(page.getByRole("dialog", { name: "Bitte bestätigen" })).toBeVisible();
  // Nothing goes out while the question is open.
  expect(await names(page)).not.toContain("cd.store/install");
  await page.getByRole("dialog").getByRole("button", { name: "Abbrechen" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(await names(page)).not.toContain("cd.store/install");
});

// ------------------------------------------------------- the shell as a whole

test("the store is reachable with the keyboard alone", async ({ page }) => {
  await store(page);
  // The window opens on "Apps", and that is the one tab a keyboard can reach
  // with Tab - the others are behind the arrows, which is what the role
  // promises. So the walk starts where the keyboard really starts.
  await expect(page.getByRole("tab", { name: "Apps", exact: true })).toHaveAttribute("aria-selected", "true");
  await page.getByRole("tab", { name: "Apps", exact: true }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("tab", { name: "Installiert", exact: true }))
    .toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("End");
  await expect(page.getByRole("tab", { name: "Updates", exact: true })).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Home");
  await expect(page.getByRole("tab", { name: "Quellen", exact: true })).toHaveAttribute("aria-selected", "true");
  // Every tab but the selected one is out of the Tab order.
  const stops = await page.locator('.store [role="tab"][tabindex="0"]').count();
  expect(stops).toBe(1);
});

test("a name out of the catalog stays text, and nothing of it runs", async ({ page }) => {
  await store(page, { evilName: true });
  await tab(page, "Apps").click();
  await expect(page.locator(".approw").first()).toContainText("<img src=x onerror=alert(1)>Böse");
  expect(await page.locator(".store img, .store script, .store svg, .store iframe").count()).toBe(0);
});

// A25: the button asks the API to fetch every store now. The screen is drawn
// from what that found, and a window coming back into view only reads again.
test("\"Jetzt nachsehen\" asks the API to fetch the stores, and then draws again", async ({ page }) => {
  await store(page);
  await tab(page, "Apps").click();
  await expect(page.locator(".approw")).toHaveCount(3);
  expect(await names(page)).not.toContain("cd.store/refresh");
  await page.locator(".store .standgo").click();
  await expect.poll(() => names(page)).toContain("cd.store/refresh");
  // refresh comes before the sources that are read afterwards
  const seq = await names(page);
  const at = seq.lastIndexOf("cd.store/refresh");
  expect(seq.slice(at)).toContain("cd.store/sources");
  await expect(page.locator(".approw")).toHaveCount(3);
});

// ------------------------------------------- switching off and deleting data
//
// Two buttons on the "Installiert" tab, both ROOT TASKS the shell signs like
// the uninstall. What the stand-in answers (shell/fake-link.js) follows the
// rules the controller is given: deactivate keeps the row and its data and
// only turns it off, delete-data takes away a row that has no version - what
// an uninstall with keepData left - and refuses an installed app.

// The row the stand-in has by default carries no size (0: not measured, or
// nothing kept; the controller measures it on uninstall with keepData); the
// knob gives one to the cases that want a size in the question.
const SIZED = { keptData: 3 * 1024 * 1024 };
const installedTab = async (page, world = {}) => {
  await store(page, world);
  await tab(page, "Installiert").click();
  await expect(page.locator(".instrow").first()).toBeVisible();
};
const rowOf = (page, id) => page.locator(".instrow", { hasText: id });

test("an active app can be switched off, and its row stays with its data", async ({ page }) => {
  await installedTab(page);
  const row = rowOf(page, "org.sorglos.terminal");
  // Only an app that is on has the button; the one that is off has none.
  await expect(rowOf(page, "de.example.fotos").getByRole("button", { name: /deaktivieren/ })).toHaveCount(0);
  await row.getByRole("button", { name: "org.sorglos.terminal deaktivieren" }).click();
  await expect.poll(() => names(page)).toContain("cd.store/deactivate");
  const t = await sentTask(page, "deactivate");
  expect(t.app).toBe("cd.store");
  expect(t.service).toBe("controller");
  expect(t.action).toBe("deactivate");
  expect(t.node).toBe("pi-1");
  expect(t.hasSignature).toBe(true);
  expect(t.params).toEqual({ app: "org.sorglos.terminal" });
  await expect(page.getByRole("alert")).toContainText("Die App ist deaktiviert. Ihre Daten bleiben erhalten.");
  // Drawn again from what the controller left: still there, now off, no button.
  await expect(row).toContainText("Ausgeschaltet");
  await expect(row.getByRole("button", { name: /deaktivieren/ })).toHaveCount(0);
  await expect(row.getByRole("button", { name: /entfernen|Entfernen|Remove/ })).toHaveCount(1);
});

test("a refused deactivation says why and leaves the app on", async ({ page }) => {
  await installedTab(page, { refuseRoot: "E_FORBIDDEN" });
  const row = rowOf(page, "org.sorglos.terminal");
  await row.getByRole("button", { name: "org.sorglos.terminal deaktivieren" }).click();
  await expect(page.getByRole("alert")).toContainText("Systemrechte");
  await expect(row).not.toContainText("Ausgeschaltet");
  await expect(row.getByRole("button", { name: /deaktivieren/ })).toHaveCount(1);
});

// ------------------------------------------------ a removal that takes long
//
// U49: the controller runs a removal to its end, and the API waits up to
// core.RemoveWait for the answer. The shell has no clock of its own on the
// channel, so these cases measure what the person SEES meanwhile: a sentence
// after a few seconds and a row whose buttons stay off, and, for an answer
// that never came, a sentence that does not send them into a repeat.
const STILL = "Der Rechner arbeitet noch daran.";
const MAYBE = "Vom Rechner kam keine Antwort. Er ist vielleicht noch dabei";

// The hint is a timer, and a timer outlives its answer unless it is cleared:
// a removal that answers at once must not say "still running" afterwards,
// over the answer it already gave.
test("a removal that answers at once never says it is still running", async ({ page }) => {
  await installedTab(page);
  const row = rowOf(page, "org.sorglos.terminal");
  await row.getByRole("button", { name: "org.sorglos.terminal deaktivieren" }).click();
  await expect(page.getByRole("alert")).toContainText("Die App ist deaktiviert.");
  // Past STILL_RUNNING_MS (5 s) with room.
  await page.waitForTimeout(6500);
  await expect(page.getByRole("alert").filter({ hasText: STILL })).toHaveCount(0);
  await expect(page.getByRole("alert")).toContainText("Die App ist deaktiviert.");
});

test("a removal that takes long says so and keeps its row locked", async ({ page }) => {
  await installedTab(page, { slowRoot: 6500 });
  const row = rowOf(page, "org.sorglos.terminal");
  const off = row.getByRole("button", { name: "org.sorglos.terminal deaktivieren" });
  await off.click();
  // Locked at once, and every button of the row with it.
  await expect(off).toBeDisabled();
  await expect(row.getByRole("button", { name: /entfernen|Entfernen|Remove/ })).toBeDisabled();
  await expect(page.getByRole("alert")).toContainText(STILL, { timeout: 6000 });
  // The answer comes after all, and it is the answer that is shown.
  await expect(page.getByRole("alert")).toContainText("Die App ist deaktiviert.", { timeout: 10000 });
  await expect(row).toContainText("Ausgeschaltet");
});

test("an uninstall that takes long keeps its row locked until the answer", async ({ page }) => {
  await installedTab(page, { slowRoot: 6500 });
  const row = rowOf(page, "org.sorglos.terminal");
  await row.getByRole("button", { name: /entfernen|Entfernen|Remove/ }).click();
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  if (await box.isVisible().catch(() => false)) await answerConfirm(page);
  await expect(row.getByRole("button").first()).toBeDisabled();
  await expect(page.getByRole("alert")).toContainText(STILL, { timeout: 6000 });
});

for (const code of ["E_TIMEOUT", "E_UNREACHABLE"]) {
  test(`a removal without an answer (${code}) says it may still be running`, async ({ page }) => {
    await installedTab(page, { refuseRoot: code });
    const row = rowOf(page, "org.sorglos.terminal");
    await row.getByRole("button", { name: "org.sorglos.terminal deaktivieren" }).click();
    await expect(page.getByRole("alert").filter({ hasText: MAYBE })).toBeVisible();
    await expect(page.getByRole("alert").filter({ hasText: "Bitte es noch einmal versuchen" })).toHaveCount(0);
    // The row is free again: the answer is in, whatever it was.
    await expect(row.getByRole("button", { name: "org.sorglos.terminal deaktivieren" })).toBeEnabled();
  });
}

test("a deletion of kept data without an answer says it may still be running", async ({ page }) => {
  await installedTab(page, { ...SIZED, refuseRoot: "E_TIMEOUT" });
  const row = rowOf(page, "de.example.alt");
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" }).click();
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt endgültig löschen" }).click();
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  if (await box.isVisible().catch(() => false)) await answerConfirm(page);
  await expect(page.getByRole("alert").filter({ hasText: MAYBE })).toBeVisible();
});

test("kept data is a row of its own with one button, and the question names the size", async ({ page }) => {
  await installedTab(page, SIZED);
  const row = rowOf(page, "de.example.alt");
  await expect(row).toContainText("Nur noch aufgehobene Daten (3 MiB)");
  // Nothing else can be done with a row that is no app any more.
  await expect(row.getByRole("button")).toHaveCount(1);
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" }).click();
  await expect(row.getByRole("alert")).toContainText("(3 MiB)");
  await expect(row.getByRole("alert")).toContainText("endgültig gelöscht");
  // Asking sends nothing, and the question is no dialog of the browser.
  expect(await names(page)).not.toContain("cd.store/delete-data");
});

test("a question that is answered with no sends nothing and the row is as it was", async ({ page }) => {
  await installedTab(page, SIZED);
  const row = rowOf(page, "de.example.alt");
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" }).click();
  await row.getByRole("button", { name: "Abbrechen", exact: true }).click();
  await expect(row.getByRole("alert")).toHaveCount(0);
  await expect(row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" })).toBeVisible();
  expect(await names(page)).not.toContain("cd.store/delete-data");
});

test("kept data is deleted for good after the question, with a signed root task", async ({ page }) => {
  await installedTab(page, SIZED);
  const row = rowOf(page, "de.example.alt");
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" }).click();
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt endgültig löschen" }).click();
  // Critical, so the trust list may ask once more - only when it does.
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  if (await box.isVisible().catch(() => false)) await answerConfirm(page);
  await expect.poll(() => names(page)).toContain("cd.store/delete-data");
  const t = await sentTask(page, "delete-data");
  expect(t.app).toBe("cd.store");
  expect(t.service).toBe("controller");
  expect(t.action).toBe("delete-data");
  expect(t.node).toBe("pi-2");
  expect(t.hasSignature).toBe(true);
  expect(t.params).toEqual({ app: "de.example.alt" });
  await expect(page.getByRole("alert")).toContainText("Die aufgehobenen Daten sind gelöscht.");
  // The controller took the row away, and the list is read again.
  await expect(rowOf(page, "de.example.alt")).toHaveCount(0);
});

test("a refused deletion leaves the data in place and says why", async ({ page }) => {
  await installedTab(page, { keptData: 0, refuseRoot: "E_FORBIDDEN" });
  const row = rowOf(page, "de.example.alt");
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" }).click();
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt endgültig löschen" }).click();
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  if (await box.isVisible().catch(() => false)) await answerConfirm(page);
  await expect(page.getByRole("alert")).toContainText("Systemrechte");
  // The row is still there, the question is gone, and a second press is a new question.
  await expect(row).toBeVisible();
  await expect(row.getByRole("alert")).toHaveCount(0);
  await expect(row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" })).toBeVisible();
});

test("a size nobody measured gives a sentence with no size, and an installed app has no delete button", async ({ page }) => {
  await installedTab(page);
  const row = rowOf(page, "de.example.alt");
  await expect(row).toContainText("Nur noch aufgehobene Daten · pi-2");
  await row.getByRole("button", { name: "Aufgehobene Daten von de.example.alt löschen" }).click();
  await expect(row.getByRole("alert")).toHaveText(
    "Die aufgehobenen Daten von de.example.alt werden endgültig gelöscht. Das lässt sich nicht rückgängig machen.");
  await expect(row.getByRole("alert")).not.toContainText("MiB");
  await expect(rowOf(page, "org.sorglos.terminal").getByRole("button", { name: /Aufgehobene Daten/ })).toHaveCount(0);
});

// The button belongs to a row with no version, not to a row with kept bytes: an
// installed app that has bytes counted is still an app and gets the app buttons.
test("an installed app with kept bytes counted is no kept-data row", async ({ page }) => {
  await installedTab(page, { installed: [
    { id: "org.sorglos.terminal", version: "1.0.0", store: "local", node: "pi-1", active: true,
      state: "ok", license: "none", keptData: 5 * 1024 * 1024 },
  ] });
  const row = rowOf(page, "org.sorglos.terminal");
  await expect(row.getByRole("button", { name: /Aufgehobene Daten/ })).toHaveCount(0);
  await expect(row).not.toContainText("Nur noch aufgehobene Daten");
  await expect(row.getByRole("button", { name: /deaktivieren/ })).toHaveCount(1);
  await expect(row.getByRole("button", { name: /entfernen|Entfernen|Remove/ })).toHaveCount(1);
});

// The panel is drawn anew after every press, so the pressed button is gone and
// the keyboard would start at the top again. These walk the same paths with the
// keys only, and say where the focus is after each step.
const WIPE = "Aufgehobene Daten von de.example.alt löschen";
const WIPE_YES = "Aufgehobene Daten von de.example.alt endgültig löschen";

test("the keyboard lands on Cancel when the question opens, and back on the button after it", async ({ page }) => {
  await installedTab(page, SIZED);
  const row = rowOf(page, "de.example.alt");
  await row.getByRole("button", { name: WIPE }).focus();
  await page.keyboard.press("Enter");
  // Cancel, not the deletion: a second Enter must never be the one that deletes.
  await expect(row.getByRole("button", { name: "Abbrechen", exact: true })).toBeFocused();
  await page.keyboard.press("Enter");
  expect(await names(page)).not.toContain("cd.store/delete-data");
  await expect(row.getByRole("button", { name: WIPE })).toBeFocused();
});

test("after the data is deleted the keyboard is on the list again, not on the page", async ({ page }) => {
  await installedTab(page, SIZED);
  const row = rowOf(page, "de.example.alt");
  await row.getByRole("button", { name: WIPE }).focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Shift+Tab");
  await expect(row.getByRole("button", { name: WIPE_YES })).toBeFocused();
  await page.keyboard.press("Enter");
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  if (await box.isVisible().catch(() => false)) await answerConfirm(page);
  await expect(rowOf(page, "de.example.alt")).toHaveCount(0);
  await expect(page.locator(".rows button").first()).toBeFocused();
});

test("a refused deletion leaves the keyboard on the row's button", async ({ page }) => {
  await installedTab(page, { keptData: 0, refuseRoot: "E_FORBIDDEN" });
  const row = rowOf(page, "de.example.alt");
  await row.getByRole("button", { name: WIPE }).focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Enter");
  const box = page.getByRole("dialog", { name: "Bitte bestätigen" });
  if (await box.isVisible().catch(() => false)) await answerConfirm(page);
  await expect(page.getByRole("alert")).toContainText("Systemrechte");
  await expect(row.getByRole("button", { name: WIPE })).toBeFocused();
});

test("after switching an app off the keyboard stays in its row", async ({ page }) => {
  await installedTab(page);
  const row = rowOf(page, "org.sorglos.terminal");
  await row.getByRole("button", { name: "org.sorglos.terminal deaktivieren" }).focus();
  await page.keyboard.press("Enter");
  await expect(row).toContainText("Ausgeschaltet");
  await expect(row.getByRole("button", { name: /entfernen|Entfernen|Remove/ })).toBeFocused();
});
