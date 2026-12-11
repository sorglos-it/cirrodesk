import { expect } from "@playwright/test";

// A list of apps of our own, for the cases where the honest list of the
// mock's world is not the point.
//
// The list goes to the mock API through its test door (`apps=custom`), and
// the mock answers cd.desktop/apps with exactly these bytes over the real
// session. Nothing on the page is replaced: the desktop asks the way it
// always does and core.parseResult reads the answer the way it always does,
// so a case written with this measures the real path and not a shortcut
// around it. Until A31 step 5b the page got shell/fake-link.js from here
// instead; that route is gone.

// app fills in every field core.DesktopApp wants, so a case has to name only
// what it is about.
export function app(o) {
  return {
    id: "de.example.x", name: "X", version: "1.0.0", icon: "", entry: "",
    width: 400, height: 300, actions: [], state: "ok", core: false, node: "", ...o,
  };
}

// TERM is the one honest app the hostile cases keep beside the bad ones: it
// is how a case tells "the desktop refused the whole list" from "the desktop
// is broken". It is a row of a list and nothing more here: no entry, so a
// window opened on it shows the frame's refusal and not a terminal. That is
// enough for what these cases measure: names, icons, titles and taskbar
// entries.
export const TERM = app({ id: "org.sorglos.terminal", name: "Terminal", width: 600, height: 360 });

// serveApps hands the list to the mock for the NEXT login, so it goes after
// page.goto (the door is on the page's origin) and before signIn. With
// { now: true } it is the list of the session that already stands instead,
// and the desktop sees it the next time it loads its list. A string is sent
// as it is. It answers what the door said, so a case can measure a refusal
// of the door itself ({ expectOk: false }).
export async function serveApps(page, apps, { now = false, expectOk = true } = {}) {
  const got = await page.evaluate(async ({ body, now }) => {
    const res = await fetch("/api/v1/mock?apps=custom" + (now ? "&now=1" : ""), {
      method: "POST", cache: "no-store", body,
    });
    return { ok: res.ok, code: res.ok ? "" : (await res.json()).code };
  }, { body: typeof apps === "string" ? apps : JSON.stringify(apps), now });
  if (expectOk) expect(got.ok, "the mock took the list: " + got.code).toBe(true);
  return got;
}
