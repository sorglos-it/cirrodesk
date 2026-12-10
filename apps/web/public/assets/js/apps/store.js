// The app store: where apps come from, what is installed, what is new, and
// how a package of one's own gets onto this installation.
//
// It is the first app anybody opens, so it is the one place where "usable
// without being explained" is not a nicety. Five tabs, one thing on each,
// and every message says what to DO - never what went wrong inside.
//
// THE ONE RULE THIS FILE IS BUILT ON: whatever the shell acts on, the shell
// checked itself.
//
//   - A catalog counts once the key of ITS store, taken out of the verified
//     trust list, has signed it (catalog.verifyCatalog). The API hands the
//     document over and vouches for nothing.
//   - An upload counts once the shell's own reading of the file
//     (pack.packageUI) matches what came back. core.UploadResult is compared,
//     never believed.
//   - A task carries the numbers the shell computed and no others, and it is
//     signed before it leaves (task.buildTask, task.signTask).
//   - A standing approval carries a key out of the trust list or out of the
//     initial setup. core.UpdateInfo.key is shown to nobody and used for
//     nothing - see approvalKey.
//
// Every name, every version and every address here comes from outside and
// goes on screen through dom.js, which writes text nodes and nothing else.
import { el, button, text, clear } from "../shell/dom.js";
import { askConfirm, askSignature, needConfirm } from "../shell/confirm.js";
import * as core from "../contracts/core.js";
import * as catalog from "../contracts/catalog.js";
import * as task from "../contracts/task.js";
import * as trust from "../contracts/trust.js";
import { b64encode, equal, utf8 } from "../contracts/b64.js";
import { packageUI } from "../contracts/pack.js";
import { proofBytes } from "../contracts/proof.js";
import { PURPOSE_TRUST_LIST } from "../contracts/sign.js";
import { APPS, NODES } from "../shell/changed.js";
import { freshness } from "../shell/stale.js";
import { CODES } from "../contracts/wire.js";
import { language, t } from "../shell/lang.js";

const EMPTY = new Uint8Array(0);

// A store the verified trust list does not carry. It is NOT a bad catalog:
// nothing was checked at all, because there is no key to check against, and
// the person can do something about it that they can do about nothing else -
// put the store in the list.
class Untrusted extends Error {}

// The actions this app uses, looked up ONCE out of the frozen table. A row
// that is no row of the contract answers null here and would fail loudly at
// the first call, rather than opening a channel for an action nobody wrote.
const A = {
  __proto__: null,
  sources: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_SOURCES),
  refresh: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_REFRESH),
  catalog: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_CATALOG),
  installed: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_INSTALLED),
  upload: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_UPLOAD),
  license: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_LICENSE),
  installKey: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_INSTALL_KEY),
  updates: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_UPDATES),
  setUpdate: core.lookup(core.APP_STORE, core.SERVICE_API, core.ACT_SET_UPDATE),
  nodes: core.lookup(core.APP_USERS, core.SERVICE_API, core.ACT_NODES),
  trust: core.lookup(core.APP_USERS, core.SERVICE_API, core.ACT_TRUST),
  activate: core.lookup(core.APP_STORE, core.SERVICE_CONTROLLER, core.ACT_ACTIVATE),
  uninstall: core.lookup(core.APP_STORE, core.SERVICE_CONTROLLER, core.ACT_UNINSTALL),
  deactivate: core.lookup(core.APP_STORE, core.SERVICE_CONTROLLER, core.ACT_DEACTIVATE),
  deleteData: core.lookup(core.APP_STORE, core.SERVICE_CONTROLLER, core.ACT_DELETE_DATA),
  install: core.lookup(core.APP_STORE, core.SERVICE_CONTROLLER, core.ACT_INSTALL),
  migrate: core.lookup(core.APP_STORE, core.SERVICE_CONTROLLER, core.ACT_MIGRATE),
};

// The five tabs, in the order the brief names them. t("store.tab.apps") is the one the
// window opens on, because that is what somebody came here for; the sources
// are for the administrator and stand first only in reading order.
const TABS = [["quellen", "store.tab.sources"], ["apps", "store.tab.apps"], ["installiert", "store.tab.installed"],
  ["hochladen", "store.tab.upload"], ["updates", "store.tab.updates"]];
const TAB_APPS = 1;

// What a right MEANS, in words somebody can judge. "network" and "root" are
// the contract's names and say nothing to the person who has to allow them.
const NEED_TEXT = {
  __proto__: null,
  [catalog.NEED_NETWORK]: "store.need.network",
  [catalog.NEED_ROOT]: "store.need.root",
};

// The parts of CirroDesk by their name on screen. An app stands here under its id,
// which is all an update row carries.
const PART_TEXT = {
  __proto__: null,
  [trust.AUTO_WEB]: "store.part.web",
  [trust.AUTO_API]: "store.part.api",
  [trust.AUTO_CONTROLLER]: "store.part.controller",
  [trust.AUTO_SYSTEM]: "store.part.system",
};

const STATE_TEXT = {
  __proto__: null,
  [catalog.UPDATE_AVAILABLE]: "store.upd.available",
  [catalog.UPDATE_DOWNLOADED]: "store.upd.downloaded",
  [catalog.UPDATE_INSTALLING]: "store.upd.installing",
  [catalog.UPDATE_INSTALLED]: "store.upd.installed",
  [catalog.UPDATE_ROLLEDBACK]: "store.upd.rolledback",
  [catalog.UPDATE_FAILED]: "store.upd.failed",
  [catalog.UPDATE_REJECTED]: "store.upd.rejected",
  [catalog.UPDATE_NEEDSGRANTS]: "store.upd.needsgrants",
  [core.UPDATE_NEEDSMIGRATION]: "store.upd.needsmigration",
};

const APP_STATE_TEXT = {
  __proto__: null,
  ok: "store.app.ok",
  unreachable: "store.app.unreachable",
  unlicensed: "store.app.unlicensed",
};

const MODES = [[catalog.MODE_AUTO, "store.mode.auto"], [catalog.MODE_SEMI, "store.mode.semi"],
  [catalog.MODE_NOTIFY, "store.mode.notify"]];

// What the controller has to be for an app with services to run on it.
const ROLE_SERVICES = "services";

// How long a removal may stay silent before the person is told it is still
// running (rootTask). It only shows a sentence and ends nothing: the API waits
// up to core.RemoveWait for the controller (U49), and so does this window.
const STILL_RUNNING_MS = 5000;

// sizeText says how much data an app left, or "" where nobody knows. keptData
// is bytes: the controller measures the whole data directory (DataDirOf) when an
// uninstall keeps the data, answers it in core.UninstallResult{keptData}, and the
// API writes the number into the row. 0 (an answer of {}) means "not measured
// or nothing kept" and is never shown as a size: the sentences that carry a
// size have a twin that carries none (.nosize).
function sizeText(n) {
  if (!(n > 0)) return "";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let k = 0;
  while (n >= 1024 && k < units.length - 1) {
    n /= 1024;
    k++;
  }
  return n.toLocaleString(language(), { maximumFractionDigits: 1 }) + " " + units[k];
}

// storeApp builds the store into the window's body and hands back the
// function that tidies up when the window closes.
export function storeApp(win, ctx) {
  const s = new Store(win, ctx ?? {});
  s.build();
  s.select(TAB_APPS);
  return () => s.stop();
}

class Store {
  constructor(win, ctx) {
    this.win = win;
    this.ctx = ctx;
    // Every question the store asks a person hangs on this: closing the
    // window takes the question with it, so a dialog can never outlive the
    // app that asked it.
    this.abort = new AbortController();
    this.cache = { __proto__: null };
    this.turn = 0;
    // The app whose kept data the row is asking about (drawInstalled), "" if none.
    this.asking = "";
    // The apps whose removal is running (rootTask): their rows keep every
    // button off until the answer, so a second press cannot sign a second task
    // that the controller would only refuse while the first one runs.
    this.removing = new Set();
    // Where the keyboard lands after the next drawing (see refocus), "" if nowhere.
    this.want = "";
    this.at = TAB_APPS;
    this.source = "";
    // The cd-api version whose migrations ran by click in this window
    // (migrateFirst).
    this.migrated = "";
    // What the window takes down with it. A listener that outlived its window
    // would draw into a body nobody can see, and a store opened and closed ten
    // times would leave ten of them behind.
    this.off = [];
    // THE RECHNER LIST IS THE SCREEN POINT 61 WAS WRITTEN FOR: a server was
    // taken in under "Benutzer und Rechte" and showed up here only after
    // Ctrl+F5. The nodes come from core.ActNodes, which is an answer of the
    // API and not part of the trust list, so no trust hint covers them - the
    // surface that takes a server in says so instead (shell/changed.js).
    const ch = ctx?.changed ?? null;
    if (ch !== null) {
      this.off.push(ch.on(NODES, () => this.reload()));
      this.off.push(ch.on(APPS, () => this.reload()));
    }
  }

  stop() {
    this.abort.abort();
    this.fresh?.stop();
    for (const off of this.off) off();
    this.off = [];
  }

  // reload throws the answers away and draws the open tab again. The cache is
  // what makes a tab change free; after something changed it is exactly what
  // must not be believed any more.
  reload() {
    this.cache = { __proto__: null };
    return this.render();
  }

  // refreshNow is the button of stale.js: the API fetches every store now (A25,
  // at most once a minute on its side) and the screen is drawn from what that
  // found. A failed fetch must not leave the button dead, so the screen is
  // read again either way.
  async refreshNow() {
    try {
      await this.ask(A.refresh, null);
    } catch {
      // the draw below says what is wrong, in its own words
    }
    return this.reload();
  }

  // ---- the frame ---------------------------------------------------------
  build() {
    const box = el("div", "store app");
    const bar = el("div", "tabs");
    // A tablist is walked with the arrows and is ONE stop on the way through
    // with Tab. The word is written here, so the behaviour is written below
    // (key): a role that promises what it does not do is worse than no role.
    bar.setAttribute("role", "tablist");
    bar.setAttribute("aria-label", t("store.tabs"));
    this.panel = el("div", "storepanel");
    this.panel.id = "storepanel-" + this.win.id;
    this.panel.setAttribute("role", "tabpanel");
    // The panel is a tab stop of its own: what the arrows selected has to be
    // reachable without a mouse, and the panel scrolls.
    this.panel.tabIndex = 0;
    this.tabs = TABS.map(([key, name], i) => {
      const b = button("tab", t(name), null);
      b.id = "storetab-" + this.win.id + "-" + key;
      b.setAttribute("role", "tab");
      b.setAttribute("aria-controls", this.panel.id);
      b.addEventListener("click", () => this.select(i));
      bar.append(b);
      return b;
    });
    bar.addEventListener("keydown", (e) => this.key(e));
    // Since when this screen has been standing, and the one button that asks
    // again. The store is built from answers of the API that another admin can
    // change, and no message of the link says so: a screen that can be old must
    // not look fresh (shell/stale.js).
    this.fresh = freshness(() => this.reload(), () => this.refreshNow());
    box.append(bar, this.fresh.el, this.panel);
    clear(this.win.body);
    this.win.body.append(box);
  }

  select(i) {
    this.at = Math.max(0, Math.min(this.tabs.length - 1, i));
    this.tabs.forEach((b, n) => {
      const on = n === this.at;
      b.setAttribute("aria-selected", on ? "true" : "false");
      b.classList.toggle("on", on);
      // Exactly one tab carries the one tabindex of the list; the others are
      // reached with the arrows, as the role promises.
      b.tabIndex = on ? 0 : -1;
    });
    this.panel.setAttribute("aria-labelledby", this.tabs[this.at].id);
    this.render();
  }

  key(e) {
    const how = { __proto__: null, ArrowRight: 1, ArrowLeft: -1, Home: "first", End: "last" }[e.key];
    if (how === undefined) return;
    e.preventDefault();
    const n = how === "first" ? 0
      : how === "last" ? this.tabs.length - 1
        : (this.at + how + this.tabs.length) % this.tabs.length;
    this.select(n);
    this.tabs[this.at].focus();
  }

  // render fills the panel. The turn number is what keeps two quick clicks
  // from painting each other over: only the newest one may write.
  async render() {
    const n = ++this.turn;
    clear(this.panel);
    this.panel.append(el("p", "muted", t("store.wait")));
    const draw = [this.drawSources, this.drawApps, this.drawInstalled, this.drawUpload, this.drawUpdates][this.at];
    let parts;
    try {
      parts = await draw.call(this);
    } catch {
      // Why an answer was no good is nothing the person can act on, and
      // saying more would describe the inside of the server.
      parts = [el("p", "fail", t("store.broken"))];
    }
    if (n !== this.turn || this.abort.signal.aborted) return;
    clear(this.panel);
    this.panel.append(...parts);
    this.refocus();
    this.fresh?.done();
  }

  // The panel is drawn anew, so the button that was pressed is gone and the
  // keyboard would start again at the top of the page. A handler that knows
  // where a person should land says so with this.want (a data-focus value);
  // "list" and anything that is not on the page any more land on the first
  // button of the list, or on the panel itself when the list is empty.
  refocus() {
    const want = this.want;
    this.want = "";
    if (!want) return;
    const to = [...this.panel.querySelectorAll("[data-focus]")].find((b) => b.dataset.focus === want)
      ?? this.panel.querySelector(".rows button");
    if (to) {
      to.focus();
    } else {
      this.panel.tabIndex = -1;
      this.panel.focus();
    }
  }

  say(level, txt) {
    this.ctx.notice?.(level, txt);
  }

  // ---- asking the API -----------------------------------------------------
  //
  // The params are written HERE, by the contract's own writer, and the bytes
  // are what travel: a caller that handed an object over and let something
  // else write it would sign one document and send another.
  //
  // THE ONE PLACE THAT TOUCHES THE LINK, and the one that changes when the
  // login lands and a real net/link.js Link arrives in place of the stand-in.
  // What it becomes is decided by the action's own flow column
  // (core.ACTIONS), not by a name written here:
  //
  //   FLOW_CALL, FLOW_TRANSFER  -> channel.call(link, action,
  //                                  {params, taskBytes, confirmBytes})
  //   FLOW_IN                   -> channel.sendIn(link, action,
  //                                  {params, taskBytes, confirmBytes, stream,
  //                                   onProgress})
  //
  // Those are net/channel.js as it stands since Task 17, member for member -
  // the option bag below is its, which is why it is the bag this hands over.
  // net/testlink.js has a shortcut of the same NAME that takes params as an
  // object and drops the bag; it is the tests' convenience and not the
  // interface this will use.
  async ask(action, params, opts) {
    const bytes = params === null || params === undefined ? null : core.encodeParams(action, params);
    const answer = await this.ctx.link.call(action.app, action.service, action.name, bytes, opts ?? null);
    return core.parseResult(action, answer);
  }

  async need(name, action) {
    if (this.cache[name] === undefined) this.cache[name] = await this.ask(action, null);
    return this.cache[name];
  }

  // ---- Quellen ------------------------------------------------------------
  async drawSources() {
    const rows = await this.need("sources", A.sources);
    const out = [head(t("store.tab.sources")), el("p", "muted", t("store.src.lead"))];
    const box = el("div", "rows");
    for (const s of rows) {
      const r = el("div", "row srcrow");
      const main = el("div", "rowmain");
      main.append(el("b", null, s.name), el("span", "muted", s.url));
      r.append(main, el("div", "rowside", s.checked > 0 ? t("store.src.checked", { when: when(s.checked) }) : t("store.src.never")));
      // The error the API sends is its own wording and may name anything at
      // all. What is shown is the one sentence the person can act on.
      if (s.error !== "") r.append(el("p", "warnline", t("store.src.silent")));
      box.append(r);
    }
    if (rows.length === 0) box.append(el("p", "muted", t("store.src.none")));
    out.push(box);
    return out;
  }

  // ---- Apps ---------------------------------------------------------------
  async drawApps() {
    const sources = await this.need("sources", A.sources);
    const out = [head(t("store.tab.apps"))];
    if (sources.length === 0) {
      out.push(el("p", "fail", t("store.apps.nosource")));
      return out;
    }
    if (!sources.some((s) => s.id === this.source)) this.source = sources[0].id;
    if (sources.length > 1) {
      const sel = el("select", "source");
      sel.setAttribute("aria-label", t("store.apps.source"));
      for (const s of sources) {
        const o = el("option", null, s.name);
        o.value = s.id;
        if (s.id === this.source) o.selected = true;
        sel.append(o);
      }
      sel.addEventListener("change", () => {
        this.source = sel.value;
        this.render();
      });
      out.push(field(t("store.apps.source"), sel));
    }
    const src = sources.find((s) => s.id === this.source);
    let apps;
    try {
      apps = await this.catalogOf(src);
    } catch (e) {
      out.push(el("p", "fail", t(catalogFault(e))));
      return out;
    }
    const box = el("div", "rows");
    for (const e of apps) {
      // The newest version is the last one: a catalog's versions ascend, and
      // verifyCatalog refused it if they did not.
      const v = e.versions[e.versions.length - 1];
      const r = el("div", "row approw");
      const main = el("div", "rowmain");
      main.append(el("b", null, e.name), el("span", "muted", e.publisher + " · " + v.version));
      if (e.description !== "") main.append(el("span", "desc", e.description));
      const side = el("div", "rowside");
      if (e.price === null) {
        const b = button("b", t("store.apps.install"), t("store.apps.install.for", { name: e.name }));
        b.addEventListener("click", () => this.openInstall(r, {
          app: e.id, name: e.name, version: v.version, sha256: v.sha256, ui: v.ui,
          store: src.id, needs: v.needs,
        }));
        side.append(b);
      } else {
        side.append(el("span", "muted", money(e.price)));
        const b = button("b", t("store.apps.buy"), t("store.apps.buy.for", { name: e.name }));
        b.addEventListener("click", () => this.openBuy(r, e));
        side.append(b);
      }
      r.append(main, side);
      box.append(r);
    }
    if (apps.length === 0) box.append(el("p", "muted", t("store.apps.none")));
    out.push(box);
    return out;
  }

  // catalogOf fetches the catalog of src and checks it against the key THAT
  // STORE has in the verified trust list. A store the list does not carry is
  // a store nobody vouches for, and its catalog is refused the same way a
  // forged signature is - there is no key to tell the two apart with.
  async catalogOf(src) {
    const { list } = this.ctx.trust?.current?.() ?? {};
    const stores = Array.isArray(list?.stores) ? list.stores : [];
    const st = stores.find((s) => s.id === src.id);
    if (st === undefined) throw new Untrusted("store: not in the trust list");
    const res = await this.ask(A.catalog, { store: src.id });
    // src.seq is the newest version this installation has seen of this
    // store, so an older catalog is a replay and says so (catalog.Rollback).
    const c = await catalog.verifyCatalog(res.catalog, st, src.seq);
    return c.apps;
  }

  // openBuy shows what the shop asks for. CirroDesk opens no shop and takes no
  // money: the person buys where they buy, and brings the licence back.
  async openBuy(row, entry) {
    for (const old of row.parentNode.querySelectorAll(".buy, .installbox")) old.remove();
    const box = el("div", "buy");
    let key;
    try {
      key = await this.ask(A.installKey, null);
    } catch {
      this.say("error", t("store.lic.nokey"));
      return;
    }
    if (this.abort.signal.aborted) return;
    const keyText = b64encode(key.key);
    box.append(el("p", null, t("store.lic.asks")));
    box.append(pair(t("store.lic.installation"), key.installation), pair(t("store.lic.key"), keyText));
    const copy = button("b", t("store.lic.copy"), t("store.lic.copy.both"));
    copy.addEventListener("click", () => this.copy(t("store.lic.installation") + ": " + key.installation + "\n" + t("store.lic.key") + ": " + keyText));
    box.append(copy);
    box.append(el("p", "muted", t("store.lic.shop", { shop: entry.price.shop })));
    box.append(el("p", null, t("store.lic.pickfile")));
    const lab = el("label", "filelab");
    const pick = el("input", null);
    pick.type = "file";
    lab.append(el("span", null, t("store.lic.pick")), pick);
    pick.addEventListener("change", () => this.sendLicense(pick));
    box.append(lab);
    row.after(box);
  }

  async sendLicense(pick) {
    const file = pick.files?.[0];
    if (!file) return;
    if (file.size > catalog.MAX_LICENSE) {
      this.say("warn", t("store.lic.toolarge"));
      return;
    }
    try {
      const res = await this.ask(A.license, null, { stream: file.stream() });
      this.say("info", res.state === "valid" ? t("store.lic.valid") : t("store.lic.taken"));
    } catch {
      this.say("error", t("store.lic.refused"));
    }
  }

  async copy(what) {
    try {
      await navigator.clipboard.writeText(what);
      this.say("info", t("store.copied"));
    } catch {
      this.say("warn", t("store.nocopy"));
    }
  }

  // ---- Installiert --------------------------------------------------------
  async drawInstalled() {
    const rows = await this.need("installed", A.installed);
    const out = [head(t("store.tab.installed"))];
    const box = el("div", "rows");
    for (const i of rows) {
      const r = el("div", "row instrow");
      r.dataset.app = i.id;
      const main = el("div", "rowmain");
      // A row with no version is not an app any more: it is what uninstalling
      // with keepData left behind (the API says so with version ""). It can
      // be neither switched off nor removed - only its data can go.
      const kept = i.version === "";
      const size = sizeText(i.keptData);
      main.append(el("b", null, i.id), el("span", "muted", (kept
        ? (size === "" ? t("store.inst.dataonly.nosize") : t("store.inst.dataonly", { size })) : i.version)
        + " · " + i.node));
      if (!kept) {
        main.append(el("span", null, (i.active ? "" : t("store.inst.off") + " · ") + (APP_STATE_TEXT[i.state] ? t(APP_STATE_TEXT[i.state]) : "")));
      }
      const side = el("div", "rowside");
      if (kept && this.asking === i.id) {
        // THE QUESTION STANDS IN THE ROW and is no dialog of the browser:
        // what is deleted here has no way back, and the size is the one
        // thing that tells the person which data this is.
        const q = el("p", null, size === "" ? t("store.inst.wipe.ask.nosize", { name: i.id })
          : t("store.inst.wipe.ask", { name: i.id, size }));
        q.setAttribute("role", "alert");
        const yes = button("b", t("store.inst.wipe.yes"), t("store.inst.wipe.yes.for", { name: i.id }));
        yes.addEventListener("click", () => this.wipe(i));
        const no = button("b", t("store.inst.wipe.no"));
        no.dataset.focus = "no:" + i.id;
        no.addEventListener("click", () => {
          this.asking = "";
          this.want = "wipe:" + i.id;
          this.render();
        });
        side.append(q, yes, no);
      } else if (kept) {
        const w = button("b", t("store.inst.wipe"), t("store.inst.wipe.for", { name: i.id }));
        w.dataset.focus = "wipe:" + i.id;
        w.addEventListener("click", () => {
          this.asking = i.id;
          // The one thing that cannot be undone is the one to stay away from:
          // the key that is pressed next (Enter, Space) must mean "no".
          this.want = "no:" + i.id;
          this.render();
        });
        side.append(w);
      } else {
        if (i.active) {
          const d = button("b", t("store.inst.deactivate"), t("store.inst.deactivate.for", { name: i.id }));
          d.addEventListener("click", () => this.deactivate(i));
          side.append(d);
        }
        const b = button("b", t("store.inst.remove"), t("store.inst.remove.for", { name: i.id }));
        b.dataset.focus = "remove:" + i.id;
        b.addEventListener("click", () => this.remove(i));
        side.append(b);
      }
      if (this.removing.has(i.id)) for (const x of side.querySelectorAll("button")) x.disabled = true;
      r.append(main, side);
      box.append(r);
    }
    if (rows.length === 0) box.append(el("p", "muted", t("store.inst.none")));
    out.push(box);
    return out;
  }

  async remove(i) {
    // keepData false, so the app's data goes with it: that is what makes
    // this a "critical" task (core.critical), and the policy of the trust
    // list decides whether it has to be confirmed.
    const ok = await this.rootTask(A.uninstall, { app: i.id, keepData: false }, i.node,
      t("store.inst.removed"), undefined, i.id);
    if (ok) {
      this.cache.installed = undefined;
      this.ctx.changed?.tell(APPS);
      this.want = "list";
      this.render();
    }
  }

  // deactivate switches an app off and keeps its data (the controller sets
  // active=false and leaves the directory where it is), so unlike remove() it
  // is not "critical" and needs nothing but the signature of the task.
  async deactivate(i) {
    const ok = await this.rootTask(A.deactivate, { app: i.id }, i.node, t("store.inst.deactivated"),
      undefined, i.id);
    if (ok) {
      this.cache.installed = undefined;
      this.ctx.changed?.tell(APPS);
      // The button that was pressed is gone; the one beside it stays.
      this.want = "remove:" + i.id;
      this.render();
    }
  }

  // wipe deletes the data an uninstall kept. The question was asked in the
  // row before this runs; a refusal leaves the row where it was, with its
  // question gone, so a second press is a new question and never a repeat.
  async wipe(i) {
    this.asking = "";
    const ok = await this.rootTask(A.deleteData, { app: i.id }, i.node, t("store.inst.wiped"),
      undefined, i.id);
    if (ok) this.cache.installed = undefined;
    // Gone: the list starts again at its first button. Refused: the row is
    // still there and its button is where it was.
    this.want = ok ? "list" : "wipe:" + i.id;
    this.render();
  }

  // ---- Hochladen ----------------------------------------------------------
  async drawUpload() {
    const out = [head(t("store.tab.upload")), el("p", "muted", t("store.up.lead"))];
    const lab = el("label", "filelab");
    const pick = el("input", null);
    pick.type = "file";
    lab.append(el("span", null, t("store.up.pick")), pick);
    const facts = el("div", "upfacts");
    facts.hidden = true;
    const zone = el("div", "upzone");
    pick.addEventListener("change", () => this.weigh(pick, facts, zone));
    out.push(lab, facts, zone);
    return out;
  }

  // weigh reads the package the person chose, shows what the SHELL made of
  // it, sends it and compares. Nothing can be activated before the two
  // agree.
  async weigh(pick, facts, zone) {
    clear(zone);
    clear(facts);
    facts.hidden = true;
    const file = pick.files?.[0];
    if (!file) return;
    let mine;
    try {
      // Whatever the shell signs it computes itself. The API's answer is only
      // compared, never trusted (shared/README.md, rule "Selbst rechnen").
      mine = await packageUI(file.stream());
    } catch {
      zone.append(el("p", "upfail", t("store.up.notcd")));
      return;
    }
    if (this.abort.signal.aborted) return;
    facts.hidden = false;
    facts.append(
      pair(t("store.up.app"), mine.manifest.name + " (" + mine.manifest.id + ")"),
      pair(t("store.up.version"), mine.manifest.version),
      pair(t("store.up.sum"), b64encode(mine.packageSha256)),
      pair(t("store.up.uisum"), b64encode(mine.sha256)),
    );
    // Signed, and confirmed where the trust list asks for it, BEFORE a byte
    // goes out: upload is critical whatever its params, and the API refuses
    // it unsigned with E_CONFIRM. The node is "": it runs on the API.
    const signed = await this.signedTask(A.upload, null, "");
    if (signed === null) return;
    const sending = el("p", "muted", t("store.up.sending"));
    zone.append(sending);
    let theirs;
    try {
      theirs = await this.ask(A.upload, null, {
        ...signed,
        stream: file.stream(),
        onProgress: (n) => text(sending, t("store.up.progress", { kb: Math.round(n / 1024) })),
      });
    } catch {
      clear(zone);
      zone.append(el("p", "upfail", t("store.up.lost")));
      return;
    }
    if (this.abort.signal.aborted) return;
    clear(zone);
    if (!equal(mine.packageSha256, theirs.sha256) || !equal(mine.sha256, theirs.ui)
      || mine.manifest.id !== theirs.id || mine.manifest.version !== theirs.version) {
      zone.append(el("p", "upfail", t("store.up.swapped")));
      return;
    }
    zone.append(await this.installBox({
      app: mine.manifest.id, name: mine.manifest.name, version: mine.manifest.version,
      sha256: mine.packageSha256, ui: mine.sha256, store: core.LOCAL_STORE,
      needs: mine.manifest.needs,
    }));
  }

  // openInstall puts the same box under a row of the Apps tab. The values in
  // it come out of the catalog the shell verified, not out of a fresh answer.
  async openInstall(row, spec) {
    for (const old of row.parentNode.querySelectorAll(".buy, .installbox")) old.remove();
    const box = await this.installBox(spec);
    if (!this.abort.signal.aborted) row.after(box);
  }

  // installBox is the one place an activation is set up, for a package that
  // was uploaded and for one out of a catalog alike: the rights to allow and
  // the machine to run it on.
  async installBox(spec) {
    const box = el("div", "installbox");
    const ticks = [];
    if (spec.needs.length > 0) {
      box.append(el("p", null, t("store.act.rights")));
      for (const n of spec.needs) {
        const lab = el("label", "tick");
        const cb = el("input", null);
        cb.type = "checkbox";
        // The box is inside its label, so the words beside it ARE its name -
        // no id to keep in step, and a screen reader reads the right thing.
        lab.append(cb, el("span", null, (NEED_TEXT[n] ? t(NEED_TEXT[n]) : n)));
        box.append(lab);
        ticks.push(cb);
      }
    }
    let nodes = [];
    try {
      nodes = await this.need("nodes", A.nodes);
    } catch (e) {
      // WHICH ANGABE, where the contract can say it. "The machines could not
      // be loaded" names nothing the person can act on, and the one case that
      // really happened - a controller whose version the release had stamped
      // 0.0.0-dev - is not helped by opening the window again, because the
      // version stays the same (docs/vertraege-v1.2.md, point 71). The field
      // name comes out of the contract's own table, never off the wire.
      const bad = core.refusedField(e);
      box.append(el("p", "fail", bad === ""
        ? t("store.act.nodesfailed")
        : t("store.act.unreadable", { what: bad })));
      return box;
    }
    // Only a controller that is up and carries the services role can run an
    // app. Offering any other is offering a machine the task would die on;
    // the rows of API servers and databases (A8a) are no target at all.
    const usable = nodes.filter((n) => n.kind === trust.NODE_CONTROLLER && n.online
      && n.roles.includes(ROLE_SERVICES));
    if (usable.length === 0) {
      box.append(el("p", "fail", t("store.act.nonode")));
      return box;
    }
    const sel = el("select", "target");
    sel.setAttribute("aria-label", t("store.act.node"));
    for (const n of usable) {
      const o = el("option", null, n.node);
      o.value = n.node;
      sel.append(o);
    }
    box.append(field(t("store.act.node"), sel));
    const go = button("b on", t("store.act.go"), null);
    go.addEventListener("click", async () => {
      if (ticks.some((c) => !c.checked)) {
        this.say("warn", t("store.act.allrights"));
        return;
      }
      go.disabled = true;
      // grants IS needs: the app gets what its manifest asks for, whole, or
      // it is not activated at all. There is no half-allowed app.
      const ok = await this.rootTask(A.activate, {
        app: spec.app, version: spec.version, sha256: spec.sha256, ui: spec.ui,
        store: spec.store, grants: spec.needs,
      }, sel.value, t("store.act.done"));
      go.disabled = false;
      if (ok) {
        this.cache.installed = undefined;
        // THE MENU, not just this panel. An app that was just set up belongs
        // on the desktop, and until this line the start menu went on showing
        // the list from before the activation.
        this.ctx.changed?.tell(APPS);
      }
    });
    box.append(go);
    return box;
  }

  // ---- Updates ------------------------------------------------------------
  async drawUpdates() {
    // The row of the migration node is no update of its own: it is what an
    // update of cd-api by click signs into its migrate task first
    // (migrateFirst), so it stands on the page only through that button.
    const rows = (await this.need("updates", A.updates)).filter((u) => u.migrate !== true);
    const out = [head(t("store.tab.updates")), el("p", "muted", t("store.upd.lead"))];
    const box = el("div", "rows");
    for (const u of rows) {
      const name = (PART_TEXT[u.target] ? t(PART_TEXT[u.target]) : u.target);
      const r = el("div", "row uprow");
      const main = el("div", "rowmain");
      main.append(el("b", null, name));
      main.append(el("span", "muted", u.available !== "" && u.installed !== ""
        ? u.installed + " → " + u.available
        : u.installed || "—"));
      if (u.state !== "") main.append(el("span", null, STATE_TEXT[u.state] ? t(STATE_TEXT[u.state]) : ""));
      const side = el("div", "rowside");
      const sel = el("select", "mode");
      sel.setAttribute("aria-label", t("store.upd.for", { name }));
      for (const [v, k] of MODES) {
        const o = el("option", null, t(k));
        o.value = v;
        if (u.mode === v) o.selected = true;
        sel.append(o);
      }
      sel.addEventListener("change", () => this.setMode(u, sel));
      side.append(sel);
      if (u.state === catalog.UPDATE_DOWNLOADED) {
        const b = button("b on", t("store.upd.now"), t("store.upd.now.for", { name }));
        b.addEventListener("click", () => this.installUpdate(u));
        side.append(b);
      } else if (u.state === catalog.UPDATE_NEEDSGRANTS) {
        // NOT an update button: nothing is wrong with this version, the app
        // may simply not yet do what it now needs. So the offer is the
        // activation, where those rights are allowed one by one.
        const b = button("b", t("store.upd.withrights"), null);
        b.addEventListener("click", () => this.regrant(u, r));
        side.append(b);
      }
      r.append(main, side);
      box.append(r);
    }
    if (rows.length === 0) box.append(el("p", "muted", t("store.upd.none")));
    out.push(box);
    return out;
  }

  async installUpdate(u) {
    // For the system there is nothing to name: the controller runs apt, and
    // a version or a checksum beside it would be a promise nobody can keep
    // (core.KIND_INSTALL refuses both). Every other target is named by the
    // row - the controller installs only a file that fits the task AND the
    // signed release or catalog entry, so a wrong value can make an update
    // fail and never make a wrong one succeed.
    const params = u.target === trust.AUTO_SYSTEM
      ? { target: u.target, version: "", sha256: EMPTY }
      : { target: u.target, version: u.available, sha256: u.sha256 };
    if (u.target === trust.AUTO_API && !(await this.migrateFirst(u))) return;
    const ok = await this.rootTask(A.install, params, u.node,
      t("store.upd.started"));
    if (ok) {
      this.cache.updates = undefined;
      this.ctx.changed?.tell(APPS);
      this.render();
    }
  }

  // migrateFirst plays the migrations of a new cd-api in before it is
  // installed (P7 (a)): a new API must not meet an old schema. On MariaDB the
  // API names the controller that does it by a row of its own (core:
  // migrate), and the task to it carries that row's version and checksum -
  // the file lying ready THERE, of that server's architecture. Without such a
  // row there is nothing to do: on SQLite the new API migrates its file when
  // it opens it, and on MariaDB without a migration node the API marks the
  // cd-api rows needsmigration, which have no button. A row that is there but
  // not ready for this very version stops the install, and so does a migrate
  // that did not end ok. Once a version is migrated, a second API of the same
  // version is not asked to confirm it again.
  async migrateFirst(u) {
    if (this.migrated === u.available) return true;
    let rows;
    try {
      rows = await this.need("updates", A.updates);
    } catch {
      this.say("error", t("store.failed.again"));
      return false;
    }
    const m = rows.find((r) => r.migrate === true && r.target === trust.AUTO_API);
    if (m === undefined) return true;
    if (m.state !== catalog.UPDATE_DOWNLOADED || m.available !== u.available) {
      this.say("warn", t("store.upd.nomigrate"));
      return false;
    }
    // A refusal here must not read like the update itself was refused: the
    // person clicked "update", the database step failed, and nothing of the
    // API has been touched yet.
    const ok = await this.rootTask(A.migrate, { target: m.target, version: m.available, sha256: m.sha256 },
      m.node, t("store.upd.migrated"), "store.upd.migratefailed");
    if (ok) this.migrated = u.available;
    return ok;
  }

  // regrant offers the activation of the new version. Its checksums come out
  // of the store's signed catalog and never out of the update row: the row
  // is an answer of the API, the catalog is a document the store signed.
  async regrant(u, row) {
    let sources, installed;
    try {
      sources = await this.need("sources", A.sources);
      installed = await this.need("installed", A.installed);
    } catch {
      this.say("error", t("store.failed.again"));
      return;
    }
    const app = installed.find((i) => i.id === u.target);
    const src = sources.find((s) => s.id === app?.store);
    if (src === undefined) {
      this.say("warn", t("store.upd.notstore"));
      return;
    }
    let apps;
    try {
      apps = await this.catalogOf(src);
    } catch (e) {
      this.say("error", t(catalogFault(e)));
      return;
    }
    const e = apps.find((x) => x.id === u.target);
    const v = e?.versions.find((x) => x.version === u.available);
    if (v === undefined) {
      this.say("warn", t("store.upd.notincat"));
      return;
    }
    for (const old of row.parentNode.querySelectorAll(".installbox")) old.remove();
    const box = await this.installBox({
      app: e.id, name: e.name, version: v.version, sha256: v.sha256, ui: v.ui,
      store: src.id, needs: v.needs,
    });
    if (!this.abort.signal.aborted) row.after(box);
  }

  // setMode changes how a target takes its updates. t("store.mode.auto") is the one
  // that needs more than a setting: the installation has to say in its trust
  // list whose signature it will then accept unattended.
  async setMode(u, sel) {
    const mode = sel.value;
    if (mode === catalog.MODE_AUTO && !(await this.standingYes(u.target))) {
      // Nothing was approved, so nothing is switched: the box goes back to
      // what is really in force.
      sel.value = u.mode;
      return;
    }
    try {
      await this.ask(A.setUpdate, { target: u.target, mode, window: u.window });
    } catch {
      sel.value = u.mode;
      this.say("error", t("store.save.failed"));
      return;
    }
    u.mode = mode;
    this.say("info", t("store.saved"));
  }

  // standingYes writes the next version of the trust list with the standing
  // approval in it, and has the admin sign it.
  async standingYes(target) {
    const cur = this.ctx.trust?.current?.();
    const s = this.ctx.session;
    if (!cur?.list || !s) {
      this.say("error", t("store.needlogin"));
      return false;
    }
    let installed;
    try {
      installed = await this.need("installed", A.installed);
    } catch {
      this.say("error", t("store.failed.again"));
      return false;
    }
    const key = approvalKey(target, cur.list, this.ctx.releaseKey, installed);
    if (key === undefined) {
      this.say("warn", t("store.grant.nokey"));
      return false;
    }
    // The hash the version in force was CHECKED with, not one taken again
    // from its bytes: current() carries it because trust.open and
    // trust.advance computed it over the very bytes they read. A second
    // hashing here would be a second reading of the same thing, and the chain
    // would be built on the reading nobody verified.
    const prev = cur.hash instanceof Uint8Array ? cur.hash : await trust.hash(cur.signed);
    let payload;
    try {
      payload = trust.encodeList(nextList(cur.list, prev, target, key));
    } catch {
      this.say("error", t("store.failed.again"));
      return false;
    }
    const p = await askSignature(PURPOSE_TRUST_LIST, payload, "list",
      { list: cur.list, user: s.user, signal: this.abort.signal });
    if (p === null) {
      this.say("info", t("store.nochange"));
      return false;
    }
    try {
      // The same check the API and every controller will run on this version:
      // the chain from the one in force to this one, signature and all. If
      // the shell cannot convince itself, nobody else is asked to be
      // convinced either - and a version that was signed and refused
      // afterwards has already left the signature behind.
      await trust.advance({ list: cur.list, hash: prev }, [{ payload, proof: p }]);
    } catch {
      this.say("error", t("store.grant.invalid"));
      return false;
    }
    let seq;
    try {
      seq = (await this.ask(A.trust, null, { stream: oneChunk(signedBytes(payload, p)) })).seq;
    } catch {
      this.say("error", t("store.grant.refused"));
      return false;
    }
    // THE ANSWER IS NOT A RECEIPT TO THROW AWAY, and Fixrunde 1 found what it
    // costs to treat it as one. cd.users/api/trust answers with the number
    // of the version that now stands (core: TrustResult, S({seq: uint})), and
    // the version in force HERE does not move by itself: the API keeps what
    // it was sent, the browser follows the chain over GET /api/v1/trust.
    //
    // The next standing approval is built on current(). A current() still
    // standing at the old version would chain the next one to the same prev
    // and give it the same number - two versions at one seq, which is a FORK
    // of the trust list. That is the root everything else hangs from.
    //
    // What refresh does with this number, measured against the real
    // TrustStore and not taken on trust (store.spec.js, "refresh does with
    // the number what the store depends on"): a number that is not higher
    // than the version in force changes nothing and asks nobody; a higher one
    // follows the chain and answers with the number then in force.
    let now = 0;
    try {
      now = await this.ctx.trust?.refresh?.(seq);
    } catch {
      // A broken chain, a dead connection, a list already out of force: all
      // of them mean the same here - this shell is not on that version.
      now = 0;
    }
    if (!Number.isSafeInteger(now) || now < seq) {
      // The approval itself IS stored; only this browser did not get there.
      // So nothing more is written, and the sentence says the one thing that
      // fixes it. Writing a second version from here would be the fork.
      this.say("warn", t("store.grant.reload"));
      return false;
    }
    return true;
  }

  // ---- signing a root task ------------------------------------------------
  //
  // The task carries the parameters the shell computed, and it is signed
  // before anything leaves. Where the trust list asks for it, the user signs
  // the very same bytes a second time with their own key; the API refuses the
  // task without that signature, and the shell must not send one it knows
  // will be refused.
  //
  // WHAT THE CONTRACT SAYS ABOUT A CONFIRMATION. wire.encodeOpen (and
  // wire.parseOpen behind it) takes `confirm` only together with `task`: "if
  // (confirm !== null) { if (task === null) return false }". A confirmation
  // alone is refused - but a task is allowed on an action of service `api`
  // too, with node "", and the API checks it like any other (task.Check). Until
  // 20.11.2026 this note read the rule as "an action of service api CANNOT BE
  // CONFIRMED AT ALL", and the upload went out unsigned; see signedTask.
  // cd.store/api/set-update still goes out without a task: it is not critical,
  // so only a role at level `hardcore` would be asked, and nothing asks yet.
  // `refused` names the sentence for a refusal that has none of its own
  // (E_FORBIDDEN keeps store.node.noroot): migrateFirst needs one that says the
  // install did not start.
  //
  // `removing` names the app of a removal (uninstall, deactivate,
  // delete-data), "" for every other task. A removal may take minutes: the
  // controller runs it to its end and the API waits up to core.RemoveWait for
  // the answer (U49). So its row is locked until the answer, a sentence says
  // after a few seconds that it is still running, and an answer that never
  // came (E_TIMEOUT, or the connection gone) does not say "refused, try
  // again": the removal may well be going on, and a repeat is only needed if
  // the app is still there once it is over.
  async rootTask(action, params, node, done, refused = "store.node.refused", removing = "") {
    const signed = await this.signedTask(action, params, node);
    if (signed === null) return false;
    let slow = 0;
    if (removing !== "") {
      this.removing.add(removing);
      this.lockRow(removing, true);
      slow = setTimeout(() => this.say("info", t("store.inst.stillrunning")), STILL_RUNNING_MS);
    }
    try {
      // With a task the OPEN carries no params of its own: only the signed
      // ones count.
      await this.ask(action, null, signed);
    } catch (e) {
      // ONE REFUSAL HAS A SENTENCE OF ITS OWN: E_FORBIDDEN is what a root task
      // gets on a server where the person holds no system rights (Go:
      // shared/task, MayRoot; rights.check answers it). "Bitte es noch einmal
      // versuchen." sends the person into a repeat that cannot work, and that
      // is what it cost on the real Debian machine on 18.10.2026 -- a refusal
      // for want of rights reads exactly like a server having a bad day. The
      // code is read, never a text of the other side; every other code keeps
      // the general sentence below.
      if (e?.code === CODES.FORBIDDEN) {
        this.say("error", t("store.node.noroot"));
        return false;
      }
      if (removing !== "" && (e?.code === CODES.TIMEOUT || e?.code === CODES.UNREACHABLE)) {
        // The list is read anew next time: what it shows may be over.
        this.cache.installed = undefined;
        this.say("error", t("store.inst.maybestill"));
        return false;
      }
      // THE SENTENCE OF THE SERVER, WHERE IT HAS ONE, and it is marked as
      // his. This shell's own sentence says what happened and what to try;
      // for a general code (wire.isGeneral - E_INTERNAL) it is all there is,
      // and the server may have sent the only line that says what to DO: a
      // controller whose file system cannot encrypt a directory names the
      // file systems to use. Until this line nothing of this shell ever read
      // close.message, so that sentence reached nobody (measured
      // 18.10.2026).
      //
      // "Der Rechner sagt:" is not decoration. These are words from the
      // other end of the line, shown in the person's own window, and a
      // person has to be able to tell them from the shell's own. They are
      // put in as text and never as markup (desktop.notice over text()).
      this.say("error", t(refused) +
        (serverSays(e) === "" ? "" : " " + t("store.node.says", { text: serverSays(e) })));
      return false;
    } finally {
      if (removing !== "") {
        clearTimeout(slow);
        this.removing.delete(removing);
        this.lockRow(removing, false);
      }
    }
    this.say("info", done);
    return true;
  }

  // lockRow switches the buttons of the row of app off or on again, at once
  // and without drawing the list anew (drawInstalled keeps them off while
  // this.removing names the app).
  lockRow(app, off) {
    for (const r of this.panel.querySelectorAll(".instrow")) {
      if (r.dataset.app !== app) continue;
      for (const x of r.querySelectorAll("button")) x.disabled = off;
    }
  }

  // signedTask signs the action and, where the trust list asks for it, gets
  // the person's confirmation over the very same bytes. It answers
  // {taskBytes, confirmBytes} for the option bag of net/channel.js, or null
  // when it has already told the person why nothing goes out. It stands apart
  // from rootTask because the upload needs it too, and the upload is no root
  // task.
  async signedTask(action, params, node) {
    const s = this.ctx.session;
    if (!s) {
      this.say("error", t("store.needlogin"));
      return null;
    }
    let built, taskBytes;
    try {
      built = task.buildTask({
        inst: s.inst, certHash: s.certHash, node,
        app: action.app, service: action.service, action: action.name,
        params: core.encodeParams(action, params),
        now: Math.floor(Date.now() / 1000),
      });
      taskBytes = task.envelopeBytes(await task.signTask(s.signKey, built.bytes));
    } catch {
      this.say("error", t("store.nosign"));
      return null;
    }
    let confirmBytes = null;
    const { list } = this.ctx.trust?.current?.() ?? {};
    // No list, no decision: the policy of what has to be confirmed lives in
    // it, and a shell that cannot read the policy must not decide that
    // nothing needs confirming. Nothing is sent - the safer of the two, and
    // the API would refuse it a moment later anyway.
    if (!list) {
      this.say("error", t("store.notrust"));
      return null;
    }
    if (needConfirm(list, s.user, {
      app: action.app, action: action.name, node,
      root: action.root === true, critical: core.critical(action, params),
      changes: action.changes === true,
    })) {
      // The bytes of the task, not a sentence about it: what is confirmed is
      // what runs.
      const p = await askConfirm(built.bytes, { list, user: s.user, signal: this.abort.signal });
      if (p === null) {
        this.say("info", t("store.nochange"));
        return null;
      }
      try {
        confirmBytes = proofBytes(p);
      } catch {
        this.say("error", t("store.confirm.short"));
        return null;
      }
    }
    return { taskBytes, confirmBytes };
  }
}

// catalogFault is the key of the sentence for a catalog that could not be
// read, for the Apps tab and for the update row alike - the update row said
// "nicht echt" for every one of these until 20.11.2026.
//
// FOUR different things go wrong here and each gets its own sentence, because
// each has a different thing to DO about it: a store nobody has vouched for
// yet, a store whose catalog this installation has not fetched yet, a store
// replaying an old catalog, and an answer nobody signed for. One sentence for
// all four would tell the person nothing they could act on.
//
// The empty case is the one that was missing, and it was the loudest: until
// the hourly round has run once there is no catalog row, so cd.store/catalog
// answers E_NOTFOUND (appstore.CodeFor over dbapi.ErrNotFound) -- and that
// answer used to fall through to "nicht echt", which tells a verified, healthy
// store's administrator that they are being attacked and leaves them nothing
// to do. Waiting is the thing to do, so the sentence says so (V1.2 point 65).
//
// E_NOTFOUND on THIS action can only mean "this API has nothing under that
// name yet" -- the missing row, or an API too old to carry the action at all.
// Neither is a forgery, and both are mended by waiting or by looking at the
// source list, so one sentence covers both. An ID the trust list does not name
// never gets here: it is refused before the request (Untrusted), and the API
// answers it E_UNREACHABLE.
function catalogFault(e) {
  if (e instanceof Untrusted) return "store.apps.untrusted";
  if (e?.code === CODES.NOTFOUND) return "store.apps.notfetched";
  if (e instanceof catalog.Rollback) return "store.apps.old";
  return "store.apps.fake";
}

// serverSays is the sentence the other side sent along, or "". It reads
// ChannelError.serverText and asks nothing else: that field is empty unless
// the code is a general one and the contract let the text through
// (net/channel.ChannelError), so the decision which sentences may be shown
// stays in ONE place and not in every caller that shows an error.
function serverSays(e) {
  const t = e?.serverText;
  return typeof t === "string" ? t : "";
}

// ---- the key of a standing approval ---------------------------------------

// approvalKey answers with the key a standing approval is written down with,
// or undefined where there is none to write.
//
// A key for a standing approval never comes from the API: for an CirroDesk part the
// release key of version 1 or of the approvals already in the list, for an
// app the key of its store out of the verified trust list. core.UpdateInfo
// carries a key as well, and it is never read - an API that could name the
// key of its own updates could hand itself an update nobody signed for.
function approvalKey(target, list, releaseKey, installed) {
  // The system's packages come from the distribution: there is no store
  // signature to compare against, so the entry carries no key at all
  // (trust.validateList wants exactly none here).
  if (target === trust.AUTO_SYSTEM) return EMPTY;
  if (target === trust.AUTO_WEB || target === trust.AUTO_API || target === trust.AUTO_CONTROLLER) {
    const already = list.auto.find((a) => a.key.length === 32);
    if (already !== undefined) return already.key;
    return releaseKey instanceof Uint8Array && releaseKey.length === 32 ? releaseKey : undefined;
  }
  const app = installed.find((i) => i.id === target);
  const st = list.stores.find((s) => s.id === app?.store);
  return st === undefined ? undefined : st.key;
}

// nextList is the version of the list that carries the new approval: one
// higher, chained to the one in force by its hash, and its auto entries
// sorted by target, which is what trust.validateList asks of them.
function nextList(list, prev, target, key) {
  const auto = [...list.auto.filter((a) => a.target !== target), { target, key }]
    .sort((a, b) => (a.target < b.target ? -1 : a.target > b.target ? 1 : 0));
  return { ...list, seq: list.seq + 1, prev, issued: Math.floor(Date.now() / 1000), auto };
}

// ---- documents the shell writes -------------------------------------------
//
// Each of the three is read back with the contract that reads one from
// outside before it is handed over. What leaves the shell is then what every
// verifier will decode out of exactly these bytes - the same reason
// task.buildTask and wire.encodeOpen read their own work back.

// envelopeBytes and proofBytes used to stand here. They are contracts/task.js
// and contracts/proof.js now: net/world.js signs a task for an app's own
// channel since 23.10.2026 and needs the same two encoders, and an encoder
// that a signature hangs on has one home.

function signedBytes(payload, p) {
  const proof = { kind: p.kind, kid: p.kid, sig: b64encode(p.sig) };
  if (p.authData.length > 0) proof.authData = b64encode(p.authData);
  if (p.clientData.length > 0) proof.clientData = b64encode(p.clientData);
  const b = utf8(JSON.stringify({ payload: b64encode(payload), proof }));
  trust.parseSigned(b);
  return b;
}

// oneChunk turns bytes into the stream the link sends. A Blob is what a file
// is too, so the upload and this take one and the same road out.
const oneChunk = (bytes) => new Blob([bytes]).stream();

// ---- small pieces of surface ----------------------------------------------

const head = (t) => el("h2", "h", t);

// pair is a name and a value side by side: the value is text from outside
// and goes in as text.
function pair(k, v) {
  const row = el("div", "kv");
  row.append(el("span", "k", k), el("span", "v", v));
  return row;
}

// field puts a label in front of a control. The control already carries its
// own name for a screen reader, so the label is there for the eye.
function field(name, control) {
  const row = el("div", "fieldrow");
  row.append(el("span", "k", name), control);
  return row;
}

const when = (unix) => new Date(unix * 1000).toLocaleString(language(),
  { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" });

// money writes a price the way the person's browser writes prices. A
// currency the engine does not know still comes out readable, which is why
// the fallback is the plain number and the three letters. Exported for
// shell/store-lang.spec.js, which asks it in every language directly.
export function money(price) {
  const amount = price.amount / 100;
  let s;
  try {
    s = new Intl.NumberFormat(language(), { style: "currency", currency: price.currency }).format(amount);
  } catch {
    s = amount.toFixed(2) + " " + price.currency;
  }
  if (price.model === catalog.PRICE_SUBSCRIPTION) {
    s += t(price.period === catalog.PERIOD_YEAR ? "store.price.year" : "store.price.month");
  }
  return s + (price.per === catalog.PER_USER ? t("store.price.peruser") : "");
}
