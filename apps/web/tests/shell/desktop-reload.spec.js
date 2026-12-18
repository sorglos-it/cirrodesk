import { test, expect, expectDesktop, skipWithoutLogin, enterDesktop, tellMock, askMock } from "../fixtures/page.js";

// The list of apps comes back, and what stands on the screen stays where it
// is unless the list is another one.
//
// load() asks for the apps on every return to the window, and the press of a
// mouse button in a window that did not have the focus IS such a return. The
// answer is there about 40 ms later; a person holds the button for 80 to
// 150. Dock and tiles built anew in those milliseconds are not the ones the
// button comes up on, so the click is no click: the first one into the dock
// after work in an app went nowhere. These cases hold the button down across
// the answer, which is the one way to see it without a slow machine.
test.beforeEach(async ({ shell }) => {
  await skipWithoutLogin(shell);
  await enterDesktop(shell, new Set());
  await expectDesktop(shell);
});

// askAgain makes the shell ask for the list once more and waits until the
// answer has been given. The shell asks at most once in 1.5 s, so the event
// is sent until the mock has seen the question.
//
// The wait after it is the one place that sleeps: when the list is the same
// nothing on the screen moves, so there is nothing to wait FOR; the answer is
// over the link within a few milliseconds of the mock sending it, and a case
// that stops short of it turns green for the wrong reason - which the
// mutants of this file are there to catch. If a slow CI machine ever makes
// this too tight, this is the number to raise.
async function askAgain(shell) {
  const before = Number(await askMock(shell, "lists"));
  await expect.poll(async () => {
    await shell.evaluate(() => window.dispatchEvent(new Event("focus")));
    return Number(await askMock(shell, "lists")) > before;
  }).toBe(true);
  await shell.waitForTimeout(300);
}

test("a click that starts on a dock button and ends on it opens the app although the list came back in between", async ({ shell }) => {
  await shell.locator("#dock").getByRole("button", { name: "App-Store", exact: true }).hover();
  await shell.mouse.down();
  await askAgain(shell);
  await shell.mouse.up();
  await expect(shell.locator(".win", { hasText: "App-Store" })).toBeVisible();
});

test("a click that starts on a tile of the start menu and ends on it opens the app although the list came back in between", async ({ shell }) => {
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "App-Store", exact: true }).hover();
  await shell.mouse.down();
  await askAgain(shell);
  await shell.mouse.up();
  await expect(shell.locator(".win", { hasText: "App-Store" })).toBeVisible();
});

test("the same list leaves the dock buttons and the tiles as they are", async ({ shell }) => {
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.evaluate(() => {
    for (const n of document.querySelectorAll("#dock .dapp, #smlist .smitem")) n.dataset.before = "1";
  });
  await askAgain(shell);
  expect(await shell.evaluate(() => [...document.querySelectorAll("#dock .dapp, #smlist .smitem")]
    .filter((n) => n.dataset.before === undefined).length)).toBe(0);
});

test("a list that changed is built anew: the dock and the menu show the app that was installed", async ({ shell }) => {
  const dock = shell.locator("#dock .dapp");
  const was = await dock.count();
  await tellMock(shell, "list=more");
  await askAgain(shell);
  await expect(dock).toHaveCount(was + 1);
  await expect(shell.locator("#dock").getByRole("button", { name: "Neu installiert", exact: true })).toHaveCount(1);
  await shell.getByRole("button", { name: "Start" }).click();
  await expect(shell.getByRole("menuitem", { name: "Neu installiert", exact: true })).toHaveCount(1);
});
