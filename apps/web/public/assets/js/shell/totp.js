// The second factor of the person signed in: TOTP switched on with a key
// typed into an authenticator app, and off again with a code of it.
//
// EVERY USER REACHES THIS, not only an admin: it is their own factor, and the
// three actions are no admin actions (core: totp-begin, -confirm, -off). So it
// hangs off the start menu like the way out, and not off "Benutzer & Rechte",
// which only an admin opens.
//
// NO QR CODE IN v1 (decided 06.12.2026): the key in groups of four to type
// in, and the otpauth:// address to copy. Both are put on the page as text
// and never as markup - they came from the API.
//
// The secret stands on screen only between begin and confirm. Whatever comes
// next - the factor on, a wrong code, the window closed - builds the panel
// anew, and the key goes with it.
import { el, button, text, clear, field } from "./dom.js";
import { t } from "./lang.js";
import { askConfirm, needConfirm } from "./confirm.js";
import * as core from "../contracts/core.js";
import * as task from "../contracts/task.js";
import { proofBytes } from "../contracts/proof.js";
import { CODES } from "../contracts/wire.js";
import { validTOTP } from "../contracts/text.js";
import { TOTP_DIGITS } from "../contracts/session.js";

const act = (name) => core.lookup(core.APP_DESKTOP, core.SERVICE_API, name);

// groups writes the key in fours, the way an authenticator app takes it typed
// in; the spaces are for the eye, every app ignores them.
export function groups(secret) {
  return (String(secret).match(/.{1,4}/g) ?? []).join(" ");
}

// Stop is a refusal this window decided itself, with the key of its sentence.
class Stop extends Error {
  constructor(key) {
    super(key);
    this.key = key;
  }
}

// Closed is an answer that came back after the window went; the catch that
// gets it writes into a panel nobody sees, which is harmless.
class Closed extends Error {}

class TOTP {
  constructor(win, ctx) {
    this.ctx = ctx ?? null;
    this.link = ctx?.link ?? null;
    this.abort = new AbortController();
    this.root = el("div", "pad app totpapp");
    this.msg = el("p", "note info");
    this.msg.setAttribute("role", "status");
    this.body = el("div", "totpbody");
    this.root.append(this.msg, this.body);
    win.body.append(this.root);
    this.load();
  }

  destroy() {
    this.abort.abort();
    clear(this.body);
  }

  say(level, txt) {
    this.msg.className = "note " + level;
    // An error is read out at once, everything else when there is a pause.
    this.msg.setAttribute("role", level === "error" ? "alert" : "status");
    text(this.msg, txt);
  }

  async load() {
    clear(this.body);
    let me;
    try {
      me = await this.send(core.ACT_ME, null, false);
    } catch (e) {
      this.say("error", this.why(e, core.ACT_ME));
      return;
    }
    if (me.totp) this.showOn();
    else this.showOff();
  }

  showOff() {
    clear(this.body);
    const go = button("go", t("totp.on.go"), null);
    go.addEventListener("click", () => this.begin(go));
    this.body.append(el("p", null, t("totp.state.off")), go);
  }

  async begin(go) {
    go.disabled = true;
    let r;
    try {
      r = await this.send(core.ACT_TOTP_BEGIN, null);
    } catch (e) {
      go.disabled = false;
      this.say("error", this.why(e, core.ACT_TOTP_BEGIN));
      return;
    }
    this.say("info", "");
    this.showSetup(r);
  }

  showSetup({ secret, uri }) {
    clear(this.body);
    const key = el("p", "mono totpkey", groups(secret));
    const addr = field(t("totp.uri"), "text");
    addr.input.readOnly = true;
    addr.input.value = uri;
    addr.input.className = "mono totpuri";
    const copy = button("b", t("totp.copy"), null);
    copy.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(uri);
        this.say("info", t("totp.copied"));
      } catch {
        // No clipboard for this page (no permission, no secure context): the
        // address is selected, so Ctrl+C is all that is left to do.
        addr.input.select();
        this.say("warn", t("totp.nocopy"));
      }
    });
    const code = this.codeField();
    const ok = button("go", t("totp.confirm"), null);
    ok.addEventListener("click", () => this.confirm(code.input, ok));
    this.body.append(el("p", null, t("totp.setup.hint")), el("p", "fieldname", t("totp.key")), key,
      addr.box, copy, code.box, ok);
    code.input.focus();
  }

  async confirm(input, ok) {
    const code = input.value.trim();
    if (!validTOTP(code)) {
      this.say("error", t("totp.badcode", { n: TOTP_DIGITS }));
      return;
    }
    ok.disabled = true;
    try {
      await this.send(core.ACT_TOTP_CONFIRM, { code });
    } catch (e) {
      // E_FORBIDDEN is also the answer when another session switched the
      // factor on in between (reason.FactorOn): only a fresh "on" says so.
      if (e?.code === CODES.FORBIDDEN && await this.factorNow() === true) {
        this.say("info", t("totp.movedon"));
        this.showOn();
        return;
      }
      this.say("error", this.why(e, core.ACT_TOTP_CONFIRM));
      // The API spends the begun secret on every confirm, right or wrong: a
      // second try needs a new key, so the old one leaves the screen.
      if (e?.code === CODES.FORBIDDEN || e?.code === CODES.NOTFOUND) this.showOff();
      else ok.disabled = false;
      return;
    }
    this.say("info", t("totp.done.on"));
    this.showOn();
  }

  showOn() {
    clear(this.body);
    const code = this.codeField();
    const off = button("b", t("totp.off.go"), null);
    off.addEventListener("click", () => this.off(code.input, off));
    this.body.append(el("p", null, t("totp.state.on")), code.box, off);
  }

  async off(input, btn) {
    const code = input.value.trim();
    if (!validTOTP(code)) {
      this.say("error", t("totp.badcode", { n: TOTP_DIGITS }));
      return;
    }
    btn.disabled = true;
    try {
      await this.send(core.ACT_TOTP_OFF, { code });
    } catch (e) {
      input.value = "";
      if (e?.code === CODES.FORBIDDEN && await this.factorNow() === false) {
        this.say("info", t("totp.moved"));
        this.showOff();
        return;
      }
      btn.disabled = false;
      this.say("error", this.why(e, core.ACT_TOTP_OFF));
      return;
    }
    this.say("info", t("totp.done.off"));
    this.showOff();
  }

  // factorNow asks me again after a refused confirm or off: E_FORBIDDEN is
  // also the answer when another session switched the factor on or off in
  // between (reason.FactorOn, reason.FactorMoved), and that sentence never
  // reaches the shell. It answers true or false only from a fresh answer of
  // the API, and null when there is none; a caller that gets null keeps the
  // refusal a wrong code.
  async factorNow() {
    try {
      const on = (await this.send(core.ACT_ME, null, false)).totp;
      return typeof on === "boolean" ? on : null;
    } catch {
      return null;
    }
  }

  codeField() {
    const f = field(t("totp.code", { n: TOTP_DIGITS }), "text");
    f.input.autocomplete = "one-time-code";
    f.input.inputMode = "numeric";
    f.input.maxLength = TOTP_DIGITS;
    return f;
  }

  // send carries one action and, where the trust list asks for it, the
  // person's confirmation over the task: the three TOTP actions change
  // something (core: changes), so a role at level hardcore has to confirm
  // them, and task.Check answers E_CONFIRM otherwise. With a task the OPEN
  // carries no params of its own, only the signed ones count - the rule
  // apps/store.js keeps.
  async send(name, params, changes = true) {
    const action = act(name);
    let opts = null;
    let body = params === null ? null : core.encodeParams(action, params);
    if (changes) {
      const s = this.ctx?.session ?? null;
      const { list } = this.ctx?.trust?.current?.() ?? {};
      // No list, no decision: a shell that cannot read the policy must not
      // decide that nothing needs confirming.
      if (!list) throw new Stop("totp.notrust");
      if (needConfirm(list, s?.user, {
        app: action.app, action: action.name, node: "",
        root: action.root === true, critical: core.critical(action, params), changes: action.changes === true,
      })) {
        opts = await this.signed(action, body, list, s);
        body = null;
      }
    }
    const answer = await this.link.call(action.app, action.service, action.name, body, opts);
    // An answer to a closed window is dropped: a begin that comes back late
    // would otherwise put the key into a panel nobody sees, and keep it there.
    if (this.abort.signal.aborted) throw new Closed();
    return core.parseResult(action, answer);
  }

  async signed(action, body, list, s) {
    let built, taskBytes;
    try {
      built = task.buildTask({
        inst: s.inst, certHash: s.certHash, node: "",
        app: action.app, service: action.service, action: action.name,
        params: body, now: Math.floor(Date.now() / 1000),
      });
      taskBytes = task.envelopeBytes(await task.signTask(s.signKey, built.bytes));
    } catch {
      throw new Stop("totp.nosign");
    }
    // The bytes of the task, not a sentence about it: what is confirmed is
    // what runs.
    const p = await askConfirm(built.bytes, { list, user: s.user, signal: this.abort.signal });
    if (p === null) throw new Stop("totp.nochange");
    try {
      return { taskBytes, confirmBytes: proofBytes(p) };
    } catch {
      throw new Stop("totp.nosign");
    }
  }

  // why turns a refusal into one sentence of this window. The API's own words
  // (reason.FactorOn, reason.FactorLocked) never reach the shell for these
  // codes - net/channel.js keeps a server's sentence only for E_INTERNAL - so
  // the code and the action decide, and the sentence is the shell's.
  why(e, name) {
    if (e instanceof Stop) return t(e.key);
    if (e?.code === CODES.FORBIDDEN) return t(name === core.ACT_TOTP_BEGIN ? "totp.already" : "totp.wrong");
    if (e?.code === CODES.NOTFOUND && name === core.ACT_TOTP_CONFIRM) return t("totp.expired");
    // reason.FactorBusy: the API holds a bounded number of begun setups.
    if (e?.code === CODES.LIMIT && name === core.ACT_TOTP_BEGIN) return t("totp.busy");
    if (e?.name === "ChannelError") return e.message;
    return String(e?.message ?? "").startsWith("core: ") ? t("totp.unreadable") : t("totp.failed");
  }
}

export function totpApp(win, ctx) {
  const app = new TOTP(win, ctx);
  return () => app.destroy();
}
