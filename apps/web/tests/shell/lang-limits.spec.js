import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { test, expect } from "@playwright/test";
import { MAX_LANG } from "../../public/assets/js/shell/lang.js";
import { decode, Budget, M, str, MAX_MEMBERS } from "../../public/assets/js/contracts/json.js";

// THE LIMITS OF A LANGUAGE FILE, held without a browser. The loader (lang.js
// fetchPart) reads at most MAX_LANG bytes and decodes with the house decoder,
// which refuses an object of more than MAX_MEMBERS keys; a file over either
// limit is dropped WHOLE and the shell falls back to the English BUILT_IN.
// Measured on Zug 23 and 24: store2 had grown to 66 keys in all five
// languages, every German store case waited for "Aktivieren" until its
// timeout, and the train ran into its 30 minutes. This case names the file in
// seconds instead.
const DIR = fileURLToPath(new URL("../../public/assets/lang/", import.meta.url));

test("every language file stays inside what the loader takes", () => {
  const names = readdirSync(DIR).filter((n) => n.endsWith(".json"));
  expect(names.length, "there are language files at all").toBeGreaterThan(10);
  for (const name of names) {
    const raw = readFileSync(DIR + name);
    expect(raw.length, `${name}: bytes`).toBeLessThanOrEqual(MAX_LANG);
    expect(Object.keys(JSON.parse(raw.toString("utf8"))).length, `${name}: keys`).toBeLessThanOrEqual(MAX_MEMBERS);
    // The loader's own decode, so a limit this case does not name still shows.
    expect(() => decode(new Uint8Array(raw), new Budget({ size: MAX_LANG }), M(str)), `${name}: decode`).not.toThrow();
  }
});
