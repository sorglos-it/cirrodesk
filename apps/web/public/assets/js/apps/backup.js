// Sicherung: the backups of this installation (A22). Every machine backs
// itself up into its own fixed folder; this window shows what is there, starts
// a run and puts the data of one app back. Getting a whole machine back is no
// action of this window: it runs on that machine's command line, because then
// there is no API to ask, so the window only names the command.
//
// A surface of the shell and no app behind a frame, like the store: it signs
// root tasks with the session key, and that key never goes behind a frame.
//
// Everything that comes from a machine - node names, run names, parts, the
// message of a job, a sentence the server sent - goes on screen through
// dom.js, which writes text nodes and nothing else.
import { el, button, clear } from "../shell/dom.js";
import { askConfirm, needConfirm } from "../shell/confirm.js";
import * as core from "../contracts/core.js";
import * as task from "../contracts/task.js";
import { proofBytes } from "../contracts/proof.js";
import { CODES } from "../contracts/wire.js";
import { language, t } from "../shell/lang.js";

const A = {
  __proto__: null,
  nodes: core.lookup(core.APP_USERS, core.SERVICE_API, core.ACT_NODES),
  apiList: core.lookup(core.APP_BACKUP, core.SERVICE_API, core.ACT_LIST),
  apiBackup: core.lookup(core.APP_BACKUP, core.SERVICE_API, core.ACT_BACKUP),
  list: core.lookup(core.APP_BACKUP, core.SERVICE_CONTROLLER, core.ACT_LIST),
  backup: core.lookup(core.APP_BACKUP, core.SERVICE_CONTROLLER, core.ACT_BACKUP),
  restore: core.lookup(core.APP_BACKUP, core.SERVICE_CONTROLLER, core.ACT_RESTORE_APP),
};

// How long a running job waits before its machine is asked again. A fixed
// pause, never less than a second: the job runs on the machine whether or not
// anybody watches, so asking faster tells nobody anything sooner.
export const POLL_MS = 2000;

const JOB_STATE = { __proto__: null, running: "backup.job.running", ok: "backup.job.ok", error: "backup.job.error" };
const JOB_KIND = { __proto__: null, backup: "backup.job.backup", "restore-app": "backup.job.restore" };

export function backupApp(win, ctx) {
  const b = new Backup(win, ctx ?? {});
  b.build();
  b.load();
  return () => b.stop();
}

class Backup {
  constructor(win, ctx) {
    this.win = win;
    this.ctx = ctx;
    // Closing the window takes every question, every answer still on its way
    // and every timer with it.
    this.abort = new AbortController();
    this.timers = new Set();
    // The timer of the next ask, one per machine: a second refresh while one
    // is waiting (a restore answered during a running job) must not start a
    // second chain of asking.
    this.polls = new Map();
    // One machine per section: "" is the API this session talks to, every
    // other key a controller's node.
    this.state = new Map();
    // The app whose data a run is asked about, as "node|run|app", "" if none.
    this.asking = "";
    this.want = "";
  }

  stop() {
    this.abort.abort();
    for (const id of this.timers) clearTimeout(id);
    this.timers.clear();
  }

  build() {
    this.panel = el("div", "backup app pad");
    this.panel.tabIndex = -1;
    clear(this.win.body);
    this.win.body.append(this.panel);
  }

  say(level, txt) {
    this.ctx.notice?.(level, txt);
  }

  async ask(action, params, opts) {
    const bytes = params === null || params === undefined ? null : core.encodeParams(action, params);
    const answer = await this.ctx.link.call(action.app, action.service, action.name, bytes, opts ?? null);
    return core.parseResult(action, answer);
  }

  // load asks the API for its own runs and for the machines there are. A
  // controller is asked for its list only where that needs no confirmation:
  // at a level that confirms every root task, the window would otherwise ask
  // for a passkey once per machine before it has shown anything.
  async load() {
    this.state.set("", { kind: "api", node: "", list: null, fault: "", busy: true });
    this.render();
    this.refresh("");
    let nodes = [];
    try {
      nodes = await this.ask(A.nodes, null);
    } catch {
      this.say("warn", t("backup.nonodes"));
    }
    if (this.abort.signal.aborted) return;
    for (const n of nodes) {
      if (n.kind !== "controller") continue;
      this.state.set(n.node, { kind: "controller", node: n.node, online: n.online, list: null, fault: "", busy: false });
      if (n.online && !this.confirmsList(n.node)) this.refresh(n.node);
    }
    this.render();
  }

  confirmsList(node) {
    const s = this.ctx.session;
    const { list } = this.ctx.trust?.current?.() ?? {};
    if (!s || !list) return true;
    return needConfirm(list, s.user, { app: A.list.app, action: A.list.name, node, root: true, critical: false, changes: false });
  }

  // refresh asks one machine for its list again. A job still running is
  // asked about again after POLL_MS, as long as the window is open and the
  // asking needs nobody's confirmation.
  async refresh(node) {
    const m = this.state.get(node);
    if (m === undefined || this.abort.signal.aborted) return;
    m.busy = true;
    this.disarm(node);
    try {
      m.list = node === "" ? await this.ask(A.apiList, null) : await this.askRoot(A.list, null, node);
      m.fault = "";
    } catch (e) {
      m.list = null;
      m.fault = node === "" && e?.code === CODES.NOTFOUND ? "backup.api.none" : this.faultOf(e);
      m.said = serverSays(e);
    }
    m.busy = false;
    if (this.abort.signal.aborted) return;
    this.render();
    if (m.list?.job?.state === core.JOB_RUNNING && (node === "" || !this.confirmsList(node))) {
      // Two refreshes of one machine can be in flight at once (a restore
      // answered during a running job asks again while the poll's own ask is
      // still out): both come back here, and the clearing at the top of refresh
      // saw no timer yet. Without this the first timer stays in this.timers,
      // out of this.polls, and asks on for as long as the job runs.
      this.disarm(node);
      const id = setTimeout(() => {
        this.timers.delete(id);
        this.polls.delete(node);
        this.refresh(node);
      }, POLL_MS);
      this.timers.add(id);
      this.polls.set(node, id);
    }
  }

  // disarm takes back the timer of the next ask of one machine, if there is one.
  disarm(node) {
    const waiting = this.polls.get(node);
    clearTimeout(waiting);
    this.timers.delete(waiting);
    this.polls.delete(node);
  }

  // faultOf is the window's own sentence for a refusal. The code decides,
  // never the text of the other side; E_INTERNAL is the one code whose
  // sentence of the server is shown beside it (wire.isGeneral).
  faultOf(e) {
    if (e instanceof NoTask) return e.key;
    if (e?.code === CODES.FORBIDDEN) return "backup.forbidden";
    // Held and full are two codes since U48: the one passes by itself, the
    // other needs room made.
    if (e?.code === CODES.BUSY) return "backup.busy";
    if (e?.code === CODES.LIMIT) return "backup.space";
    if (e?.code === CODES.NOTFOUND) return "backup.notfound";
    if (e?.code === CODES.CONFIRM) return "backup.confirm";
    if (typeof e?.code === "string") return "backup.failed";
    return "backup.broken";
  }

  // askRoot signs a root task for node and gets the person's confirmation
  // where the trust list asks for one (the same way as store.js signedTask).
  // It throws a NoTask where nothing went out, and the link's error where the
  // machine said no.
  async askRoot(action, params, node) {
    const s = this.ctx.session;
    const { list } = this.ctx.trust?.current?.() ?? {};
    if (!s || !list) throw new NoTask("backup.needlogin");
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
      throw new NoTask("backup.nosign");
    }
    let confirmBytes = null;
    if (needConfirm(list, s.user, {
      app: action.app, action: action.name, node,
      root: action.root === true, critical: core.critical(action, params), changes: action.changes === true,
    })) {
      const p = await askConfirm(built.bytes, { list, user: s.user, signal: this.abort.signal });
      if (p === null) throw new NoTask("backup.nochange");
      confirmBytes = proofBytes(p);
    }
    return this.ask(action, null, { taskBytes, confirmBytes });
  }

  // start begins a run on one machine. The answer comes at once; the list
  // says how it ended.
  async start(node) {
    try {
      const r = node === "" ? await this.ask(A.apiBackup, null) : await this.askRoot(A.backup, null, node);
      this.say("info", t("backup.started", { run: r.run }));
    } catch (e) {
      this.tell(e);
    }
    this.want = "start:" + node;
    this.refresh(node);
  }

  async restore(node, run, app) {
    this.asking = "";
    try {
      await this.askRoot(A.restore, { run, app }, node);
      this.say("info", t("backup.restoring", { app }));
    } catch (e) {
      this.tell(e);
    }
    this.want = "restore:" + node + "|" + run + "|" + app;
    this.refresh(node);
  }

  // tell says why an action did not happen: the window's own sentence, and
  // the server's beside it where the contract lets one through.
  tell(e) {
    if (e instanceof NoTask) {
      this.say(e.key === "backup.nochange" ? "info" : "error", t(e.key));
      return;
    }
    const said = serverSays(e);
    this.say("error", t(this.faultOf(e)) + (said === "" ? "" : " " + t("backup.says", { text: said })));
  }

  // ---- drawing -------------------------------------------------------------

  render() {
    if (this.abort.signal.aborted) return;
    clear(this.panel);
    this.panel.append(el("h2", null, t("backup.title")), el("p", "muted", t("backup.lead")));
    for (const m of this.state.values()) this.panel.append(this.section(m));
    this.refocus();
  }

  refocus() {
    const want = this.want;
    this.want = "";
    if (!want) return;
    const to = [...this.panel.querySelectorAll("[data-focus]")].find((b) => b.dataset.focus === want && !b.disabled);
    (to ?? this.panel).focus();
  }

  section(m) {
    const box = el("section", "bkmachine");
    const name = m.kind === "api" ? t("backup.api") : m.node;
    box.append(el("h3", null, name));
    if (m.kind === "controller" && !m.online) {
      box.append(el("p", "muted", t("backup.offline")));
      return box;
    }
    if (m.fault !== "") {
      box.append(el("p", "fail", t(m.fault) + (m.said ? " " + t("backup.says", { text: m.said }) : "")));
      // A machine that refused for want of rights or has no backup of its own
      // gets a sentence and no button: pressing one would only be refused
      // again.
      if (m.fault === "backup.forbidden" || m.fault === "backup.api.none") return box;
    }
    if (m.list === null) {
      if (m.busy) {
        box.append(el("p", "muted", t("backup.wait")));
        return box;
      }
      const show = button("b", t("backup.show"), t("backup.show.for", { name }));
      show.dataset.focus = "show:" + m.node;
      show.addEventListener("click", () => {
        this.want = "start:" + m.node;
        this.refresh(m.node);
      });
      box.append(show);
      return box;
    }
    const l = m.list;
    box.append(el("p", "muted", t("backup.facts", { key: l.keyId, free: sizeText(l.free) })));
    if (l.sameDevice) box.append(el("p", "warn", t("backup.samedevice")));
    if (l.job !== null) box.append(this.job(l.job));
    const go = button("b", t("backup.start"), t("backup.start.for", { name }));
    go.dataset.focus = "start:" + m.node;
    go.disabled = l.job?.state === core.JOB_RUNNING;
    go.addEventListener("click", () => this.start(m.node));
    box.append(go);
    if (l.runs.length === 0) box.append(el("p", "muted", t("backup.none")));
    const rows = el("div", "rows");
    for (const r of l.runs) rows.append(this.run(m, r));
    box.append(rows);
    return box;
  }

  job(j) {
    const what = t(JOB_KIND[j.kind]) + (j.app === "" ? "" : " " + j.app) + " · " + j.run + " · " + t(JOB_STATE[j.state]);
    const p = el("p", j.state === core.JOB_ERROR ? "fail bkjob" : "bkjob", what);
    p.setAttribute("role", "status");
    if (j.message !== "") p.append(el("span", "muted", " " + j.message));
    return p;
  }

  run(m, r) {
    const row = el("div", "row bkrun");
    const main = el("div", "rowmain");
    main.append(el("b", null, r.run), el("span", "muted", r.program));
    const parts = el("ul", "bkparts");
    for (const p of r.parts) {
      const li = el("li", null, p.part + (p.appVersion ? " " + p.appVersion : "") + " · " + sizeText(p.size));
      const app = core.appOfPart(p.part);
      if (app !== "" && m.kind === "controller") li.append(this.restoreButtons(m, r.run, app));
      parts.append(li);
    }
    main.append(parts);
    // The whole machine goes back on its own command line; this only names
    // the command.
    main.append(el("p", "muted", t("backup.whole", {
      cmd: (m.kind === "api" ? "cd-api restore " : "cd-controller restore ") + r.run,
    })));
    row.append(main);
    return row;
  }

  restoreButtons(m, run, app) {
    const key = m.node + "|" + run + "|" + app;
    const side = el("span", "rowside");
    if (this.asking === key) {
      // THE QUESTION STANDS IN THE ROW: the app's data of now is replaced by
      // the data of that run, and nothing brings the data of now back.
      const q = el("span", null, t("backup.restore.ask", { app, run }));
      q.setAttribute("role", "alert");
      const yes = button("b", t("backup.restore.yes"), t("backup.restore.yes.for", { app, run }));
      yes.addEventListener("click", () => this.restore(m.node, run, app));
      const no = button("b", t("backup.restore.no"));
      no.dataset.focus = "no:" + key;
      no.addEventListener("click", () => {
        this.asking = "";
        this.want = "restore:" + key;
        this.render();
      });
      side.append(q, yes, no);
      return side;
    }
    const b = button("b", t("backup.restore"), t("backup.restore.for", { app, run }));
    b.dataset.focus = "restore:" + key;
    b.addEventListener("click", () => {
      this.asking = key;
      // The key pressed next (Enter, Space) must mean "no".
      this.want = "no:" + key;
      this.render();
    });
    side.append(b);
    return side;
  }
}

// NoTask: nothing went out, and the key says why.
class NoTask extends Error {
  constructor(key) {
    super(key);
    this.key = key;
  }
}

function serverSays(e) {
  const s = e?.serverText;
  return typeof s === "string" ? s : "";
}

function sizeText(n) {
  if (!(n > 0)) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let k = 0;
  while (n >= 1024 && k < units.length - 1) {
    n /= 1024;
    k++;
  }
  return n.toLocaleString(language(), { maximumFractionDigits: 1 }) + " " + units[k];
}
