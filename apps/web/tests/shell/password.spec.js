// The rule for a new password (auth/password.js, U19): at least twelve code
// points of the NFC form, and not the login name in any case or normal form.
// The rule is asked in the page, where the forms ask it, so what is measured
// is the engine's own normalize and its own string iteration.
import { test, expect, skipWithoutShell } from "../fixtures/page.js";

async function problems(shell, pairs) {
  return shell.evaluate(async (pairs) => {
    const { passwordProblem } = await import("/assets/js/auth/password.js");
    return pairs.map(([pw, name]) => passwordProblem(pw, name));
  }, pairs);
}

test("eleven characters are too few, twelve are enough", async ({ shell }) => {
  await skipWithoutShell(shell);
  expect(await problems(shell, [["a".repeat(11), "anna"], ["a".repeat(12), "anna"]]))
    .toEqual(["short", ""]);
});

// An "e" with a combining accent is two code points and one
// character; the key is derived from the NFC form, so it counts once.
test("a combining accent counts with its letter, as the key is derived", async ({ shell }) => {
  await skipWithoutShell(shell);
  const e = "e\u0301";
  expect(await problems(shell, [[e.repeat(11), "anna"], [e.repeat(12), "anna"]]))
    .toEqual(["short", ""]);
});

// One code point, two UTF-16 units: eleven of them are 22 units of .length
// and still eleven characters.
test("an emoji is one character, not two", async ({ shell }) => {
  await skipWithoutShell(shell);
  const smile = "\u{1F600}";
  expect(await problems(shell, [[smile.repeat(11), "anna"], [smile.repeat(12), "anna"]]))
    .toEqual(["short", ""]);
});

test("the login name is refused in another spelling too", async ({ shell }) => {
  await skipWithoutShell(shell);
  expect(await problems(shell, [
    ["thomas-weirich", "thomas-weirich"],
    ["Thomas-Weirich", "thomas-weirich"],
    ["THOMAS-WEIRICH", "thomas-weirich"],
    // The name in NFC, the password typed in NFD.
    ["Rene\u0301-mu\u0308ller-1", "ren\u00e9-m\u00fcller-1"],
    // And the other way round: the name in NFD, the password in NFC.
    ["Ren\u00e9-M\u00fcller-1", "rene\u0301-mu\u0308ller-1"],
    // Close is not equal: one more character is a password of its own.
    ["thomas-weirich!", "thomas-weirich"],
  ])).toEqual(["name", "name", "name", "name", "name", ""]);
});

test("both refusals are said in all five languages", async ({ shell }) => {
  await skipWithoutShell(shell);
  const got = await shell.evaluate(async () => {
    const { LANGS } = await import("/assets/js/shell/lang.js");
    const out = {};
    for (const l of LANGS) {
      const base = await (await fetch(`/assets/lang/${l}.json`, { cache: "no-store" })).json();
      const sh = await (await fetch(`/assets/lang/${l}-shell.json`, { cache: "no-store" })).json();
      out[l] = [base["password.short"], base["password.name"], sh["boot.totphint"]];
    }
    return out;
  });
  expect(Object.keys(got)).toHaveLength(5);
  for (const [l, [short, name, hint]] of Object.entries(got)) {
    expect(short, l).toContain("{min}");
    expect(name, l).toBeTruthy();
    expect(hint, l).toContain("TOTP");
  }
});
