import { test, expect, expectDesktop, skipWithoutLogin, enterDesktop, tellMock } from "../fixtures/page.js";

// Who has the keyboard when the Terminal's interface comes late.
//
// An app runs in a frame of its own, and the frame is made when the
// interface has arrived - from a slow store or over a slow link, so after the
// person has gone on to the start menu. The Terminal puts its cursor into its
// field when its channel stands; it used to do that whenever its own document
// had nothing focused, and a frame that is NOT given the keyboard has
// nothing focused either. So it took the keyboard from the menu, and the
// space bar meant for a tile went into the terminal (CI runs 48781550549 and
// 48829173973, firefox). The door's ui=hold holds the interface until the case
// lets it come, which is what makes the late frame a thing to stand in front of.
test.beforeEach(async ({ shell }) => {
  await skipWithoutLogin(shell);
  await enterDesktop(shell, new Set());
  await expectDesktop(shell);
});

const field = (shell) => shell.frameLocator(".appframe").getByRole("textbox", { name: "Eingabe" });
const active = (shell) => shell.evaluate(() => document.activeElement.textContent || document.activeElement.tagName);

// lateTerminal opens the Terminal, puts the keyboard on the App-Store tile of
// the start menu, and only then lets the Terminal's interface come. It returns
// when the Terminal's field is enabled, which is the moment the app asks for
// its cursor (and does it once, synchronously, before the page can look).
async function lateTerminal(shell) {
  await tellMock(shell, "ui=hold");
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal", exact: true }).click();
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "App-Store", exact: true }).focus();
  await tellMock(shell, "go=1");
  await expect(field(shell)).toBeEnabled();
}

test("a terminal whose interface comes late leaves the keyboard on the tile of the start menu", async ({ shell }) => {
  await lateTerminal(shell);
  expect(await active(shell)).toBe("App-Store");
  await shell.keyboard.press(" ");
  await expect(shell.locator(".win", { hasText: "App-Store" })).toBeVisible();
});

test("a terminal that came late takes the cursor when the person comes to its window", async ({ shell }) => {
  await lateTerminal(shell);
  await shell.keyboard.press("Escape");
  await expect(shell.locator("#startmenu")).not.toHaveClass(/open/);
  await shell.locator(".win .titlebar").click();
  await expect(field(shell)).toBeFocused();
});

test("a terminal that nobody else is using puts its cursor into its field", async ({ shell }) => {
  await shell.getByRole("button", { name: "Start" }).click();
  await shell.getByRole("menuitem", { name: "Terminal", exact: true }).click();
  await expect(field(shell)).toBeFocused();
});
