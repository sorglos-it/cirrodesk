import { test, expect, signIn, expectDesktop, skipWithoutLogin } from "../fixtures/page.js";

// S12, App-Store: the tabs are the browser's language, and so is the name a
// screen reader gives the row of tabs (it stood in German in store.js). The
// dock button is found by its place, not its name, because the app's name is
// the store's own.
for (const [locale, tabs, row] of [
  ["de-DE", ["Quellen", "Apps", "Installiert", "Hochladen", "Updates"], "App-Store"],
  ["en-US", ["Sources", "Apps", "Installed", "Upload", "Updates"], "App store"],
  ["es-ES", ["Fuentes", "Apps", "Instaladas", "Subir", "Actualizaciones"], "Tienda de apps"],
  ["fr-FR", ["Sources", "Apps", "Installées", "Téléverser", "Mises à jour"], "Boutique d'apps"],
  ["it-IT", ["Fonti", "App", "Installate", "Carica", "Aggiornamenti"], "App store"],
]) {
  test.describe(`store in ${locale}`, () => {
    test.use({ locale });
    test("the store's tabs are in this language", async ({ page }) => {
      await page.goto("/");
      await skipWithoutLogin(page);
      await signIn(page);
      await expectDesktop(page);
      await page.locator("#dock .dapp").first().click();
      await expect(page.locator(".store")).toBeVisible();
      await expect(page.getByRole("tab")).toHaveText(tabs);
      await expect(page.getByRole("tablist")).toHaveAccessibleName(row);
    });
  });
}

// S12, App-Store: what a subscription costs per month or year and per user
// is said in the browser's language; the three words stood in German in
// store.js. Asked of money() directly in all five languages, because the
// catalog of the stand-in has no subscription to show.
test("a price's period and its per user are in every language", async ({ page }) => {
  await page.goto("/");
  const got = await page.evaluate(async () => {
    const lang = await import("/assets/js/shell/lang.js");
    const { money } = await import("/assets/js/apps/store.js");
    // The shell loads its own language on boot; a load of ours that finished
    // first would be overwritten by it.
    await lang.ready;
    const out = {};
    for (const tag of ["de", "en", "fr", "it", "es"]) {
      await lang.load([tag]);
      out[tag] = [
        money({ model: "subscription", period: "month", per: "user", amount: 990, currency: "EUR" }),
        money({ model: "subscription", period: "year", per: "site", amount: 990, currency: "EUR" }),
        money({ model: "buy", period: "", per: "user", amount: 990, currency: "EUR" }),
      ];
    }
    return out;
  });
  const want = {
    de: [" im Monat je Benutzer", " im Jahr", " je Benutzer"],
    en: [" a month per user", " a year", " per user"],
    fr: [" par mois par utilisateur", " par an", " par utilisateur"],
    it: [" al mese per utente", " all'anno", " per utente"],
    es: [" al mes por usuario", " al año", " por usuario"],
  };
  for (const [tag, ends] of Object.entries(want)) {
    ends.forEach((end, i) => {
      expect(got[tag][i].endsWith(end), `${tag}: "${got[tag][i]}" ends in "${end}"`).toBe(true);
      // The amount is still in front: the word is added to the price, it
      // does not stand in for it.
      expect(got[tag][i], tag).toMatch(/9[.,]90/);
    });
  }
});

// S12, App-Store: a source's "checked" time is written in the shell's
// language too, not in a German nailed into store.js.
test.describe("store dates in en-US", () => {
  test.use({ locale: "en-US" });
  test("the source's check time has the American order", async ({ page }) => {
    await page.goto("/");
    await skipWithoutLogin(page);
    await signIn(page);
    await expectDesktop(page);
    await page.locator("#dock .dapp").first().click();
    await page.getByRole("tab", { name: "Sources", exact: true }).click();
    await expect(page.locator(".store .rowside").filter({ hasText: "2026" }).first())
      .toHaveText(/\d\d\/\d\d\/2026, \d\d:\d\d [AP]M/);
  });
});

// S12, App-Store: a price is written the way this language writes prices -
// in en-US the sign before the amount and a point before the cents.
test.describe("store prices in en-US", () => {
  test.use({ locale: "en-US" });
  test("a paid app's price has the American form", async ({ page }) => {
    await page.goto("/");
    await skipWithoutLogin(page);
    await signIn(page);
    await expectDesktop(page);
    await page.locator("#dock .dapp").first().click();
    await page.getByRole("tab", { name: "Apps", exact: true }).click();
    await expect(page.locator(".approw").filter({ hasText: "Tresor" }))
      .toContainText(/[€$£]\d+\.\d\d/);
  });
});
