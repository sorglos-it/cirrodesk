// org.sorglos.terminal - the terminal, inside the frame every app gets.
//
// WHAT IS HERE AND WHAT IS NOT. This is the face of the app. Behind it stands
// the service "virtuelles Terminal" of the controller
// (apps/server-controller/classes/terminal/), which runs a shell on a pseudo
// terminal inside the app's own container, with TERM=xterm-256color.
//
// WHAT IS STILL NOT MEASURED ANYWHERE: that the real service answers at all,
// and how its output is split on the way here. Both need a Linux machine with
// the controller running; what the cases in tests/shell/terminal.spec.js hold
// is that the bytes this file sends are the bytes terminal.go reads, and that
// the screen below draws what an xterm would for the sequences fed to it.
//
// RAW KEYS, NOT A LINE FIELD (decided 24.10.2026, docs/thomas-entscheidet.md
// question 27). Every key goes to the pseudo terminal the moment it is
// pressed, and nothing is drawn here that the service did not send back. Two
// things follow, and they are the reason for the decision: a program that asks
// for a password switches the echo off and the password is on no screen, and
// a program that takes the whole screen (vi, less, top) gets the keys it reads.
// Under the line field a sudo password stood in plain sight in an input box.
//
// THE KEYBOARD GOES INTO A TEXTAREA NOBODY SEES. It is the one element the
// browser hands composed text to - dead keys, AltGr, an input method, a
// paste - so what it receives is taken out the moment it arrives and sent. It
// never holds more than the keys of one event.
//
// THE SCREEN IS A SMALL EMULATOR OF OUR OWN, not xterm.js: that would be new
// third-party code for the coordinator to clear, and the part a shell, a
// password prompt and vi need is the handful of sequences below. What it does
// not do is named where it would be done (the shortcut: lines).
//
// EVERY FRAME TOWARDS THE SERVICE CARRIES ITS OWN LENGTH: one byte kind, two
// bytes length big endian, then the payload. serve.shellInput hands the inner
// messages on as one byte STREAM, so without the length a keys frame has no
// end. The way back carries no frames: the output of the shell travels raw.
//
// EVERY BYTE FROM THE SERVICE IS TEXT. It lands on textContent and nowhere
// else, so a service that answers with "<img src=x onerror=...>" has written
// those characters on the screen and nothing more. Colours are class names
// out of a fixed list, never a value the service sent.
//
// A CLASSIC SCRIPT, NOT A MODULE: the frame's CSP runs scripts only from data:
// addresses the shell writes in.
(() => {
  "use strict";

  const enc = new TextEncoder();

  // What the person is told, in the shell's language (cd.lang). One sentence
  // each, and none says anything about the inside of a server.
  const TEXTS = {
    de: {
      connecting: "Verbindung wird aufgebaut …",
      ready: "Jede Taste geht direkt an das Terminal, auch Tab und Esc. Strg+D auf leerer Zeile beendet die Sitzung.",
      ended: "Die Verbindung ist beendet. Zum Weiterarbeiten das Fenster schließen und neu öffnen.",
      cut: "Die Verbindung wurde abgeschnitten.",
      again: "Zum Weiterarbeiten das Fenster schließen und neu öffnen.",
      idle: "Nach langer Untätigkeit beendet.",
      busy: "Die App ist gerade belegt: Ein anderer Schritt hält sie.",
      input: "Eingabe",
      bar: "Sondertasten", ctrlc: "Strg+C",
      up: "Pfeil hoch", down: "Pfeil runter", left: "Pfeil links", right: "Pfeil rechts",
    },
    en: {
      connecting: "Connecting …",
      ready: "Every key goes straight to the terminal, Tab and Esc included. Ctrl+D on an empty line ends the session.",
      ended: "The connection has ended. To carry on, close the window and open it again.",
      cut: "The connection was cut off.",
      again: "To carry on, close the window and open it again.",
      idle: "Ended after a long time without activity.",
      busy: "The app is busy: another step is holding it.",
      input: "Input",
      bar: "Special keys", ctrlc: "Ctrl+C",
      up: "Arrow up", down: "Arrow down", left: "Arrow left", right: "Arrow right",
    },
    fr: {
      connecting: "Connexion en cours …",
      ready: "Chaque touche va directement au terminal, Tab et Échap compris. Ctrl+D sur une ligne vide termine la session.",
      ended: "La connexion est terminée. Pour continuer, veuillez fermer la fenêtre et la rouvrir.",
      cut: "La connexion a été coupée.",
      again: "Pour continuer, veuillez fermer la fenêtre et la rouvrir.",
      idle: "Terminé après une longue période d'inactivité.",
      busy: "L'app est occupée : une autre opération la retient.",
      input: "Saisie",
      bar: "Touches spéciales", ctrlc: "Ctrl+C",
      up: "Flèche haut", down: "Flèche bas", left: "Flèche gauche", right: "Flèche droite",
    },
    it: {
      connecting: "Connessione in corso …",
      ready: "Ogni tasto va direttamente al terminale, anche Tab ed Esc. Ctrl+D su una riga vuota termina la sessione.",
      ended: "La connessione è terminata. Per continuare, chiudi la finestra e riaprila.",
      cut: "La connessione è stata interrotta.",
      again: "Per continuare, chiudi la finestra e riaprila.",
      idle: "Terminato dopo un lungo periodo di inattività.",
      busy: "L'app è occupata: un'altra operazione la sta usando.",
      input: "Immissione",
      bar: "Tasti speciali", ctrlc: "Ctrl+C",
      up: "Freccia su", down: "Freccia giù", left: "Freccia sinistra", right: "Freccia destra",
    },
    es: {
      connecting: "Conectando …",
      ready: "Cada tecla va directamente al terminal, también Tab y Esc. Ctrl+D en una línea vacía termina la sesión.",
      ended: "La conexión ha terminado. Para continuar, cierre la ventana y vuelva a abrirla.",
      cut: "La conexión se ha cortado.",
      again: "Para continuar, cierre la ventana y vuelva a abrirla.",
      idle: "Finalizado tras mucho tiempo sin actividad.",
      busy: "La app está ocupada: otro paso la está usando.",
      input: "Entrada",
      bar: "Teclas especiales", ctrlc: "Ctrl+C",
      up: "Flecha arriba", down: "Flecha abajo", left: "Flecha izquierda", right: "Flecha derecha",
    },
  };
  const T = TEXTS[cd.lang] || TEXTS.en;

  // The shell's sentence beside CUT is the shell's own text (shell/appframe.js,
  // whyOpenFailed), bounded so a sentence that ran away cannot push the page
  // apart.
  const MAX_SAID = 200;

  // The size of a terminal nobody resized, for a box that has no size yet.
  const COLS = 80;
  const ROWS = 24;
  // How many lines that scrolled off the top stay readable above the screen.
  // A DECISION, not a measurement: a shell that prints for an hour must not
  // grow the page for an hour.
  const MAX_BACK = 1000;
  // A control sequence longer than this, or with more parameters, is none any
  // program sends; it is dropped instead of collected. A parameter is clamped
  // to MAX_PARAM, and every count it gives is clamped again to the screen, so
  // "ESC [ 99999999 L" costs one screen of work and no more.
  const MAX_SEQ = 64;
  const MAX_PARAMS = 16;
  const MAX_PARAM = 65535;

  // FRAMES, read off apps/server-controller/classes/terminal/terminal.go: a
  // keys frame holds 1..MAX_KEYS bytes - zero is no frame and the service ends
  // the run over one - and a size frame exactly four, cols and rows as uint16,
  // each 1..MAX_DIM.
  const KIND_KEYS = 1;
  const KIND_RESIZE = 2;
  const MAX_KEYS = 16 << 10;
  const MAX_DIM = 2000;

  function el(tag, cls, txt) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (txt !== undefined && txt !== null) e.textContent = String(txt);
    return e;
  }

  const box = el("div", "term");
  // role="log" says what this is to a reader: lines are added at the end and
  // stay. aria-live as well, because not every reader maps the role to one.
  const out = el("div", "out");
  out.setAttribute("role", "log");
  out.setAttribute("aria-live", "polite");
  const input = el("textarea", "keys");
  input.autocomplete = "off";
  input.spellcheck = false;
  input.setAttribute("autocapitalize", "off");
  input.setAttribute("autocorrect", "off");
  input.setAttribute("aria-label", T.input);
  // Nothing may be typed before there is a channel to type into.
  input.disabled = true;
  // A row of the keys a soft keyboard does not have, for touch screens only
  // (app.css shows it for a coarse pointer). A button takes no focus - its
  // mousedown is cancelled - so the soft keyboard stays open, and the keys
  // reach the shell as the physical ones would.
  const bar = el("div", "bar");
  bar.setAttribute("role", "group");
  bar.setAttribute("aria-label", T.bar);
  for (const [text, name, keys] of [
    ["Esc", "Esc", () => "\x1b"], ["Tab", "Tab", () => "\t"], [T.ctrlc, T.ctrlc, () => "\x03"],
    ["←", T.left, () => cursorKey("D")], ["↑", T.up, () => cursorKey("A")],
    ["↓", T.down, () => cursorKey("B")], ["→", T.right, () => cursorKey("C")],
  ]) {
    const b = el("button", null, text);
    b.type = "button";
    b.setAttribute("aria-label", name);
    b.addEventListener("mousedown", (e) => e.preventDefault());
    b.addEventListener("click", () => {
      if (!input.disabled) send(keys());
    });
    bar.append(b);
  }
  const hint = el("p", "hint", T.connecting);
  box.append(input, out, bar, hint);
  document.body.append(box);

  // putCursor gives the keyboard to the terminal. It ASKS AND THEN LOOKS, and
  // asks again next frame when the focus did not arrive: on WebKit (measured
  // 9.11.2026) a focus() made in the first 100 to 600 ms after the shell wrote
  // this document is refused outright, and nothing fires when that ends. It
  // ends on a condition, not a moment: it stops when the field HAS the focus,
  // and the moment anything else holds it, so it never takes the keyboard from
  // a control the person chose. Nowhere is the body, the root or nothing.
  //
  // IT ASKS ONLY WHILE THIS FRAME HAS THE KEYBOARD (document.hasFocus()). A
  // frame whose interface came late finds the shell's start menu or another
  // window holding the keyboard, and then this document's own activeElement
  // is the body too - which the check above reads as "nowhere" and takes the
  // keyboard from the menu (the space bar went into the terminal, CI runs
  // 48781550549 and 48829173973, firefox). hasFocus() is false exactly then,
  // in all three engines, and true in the refused first 100 to 600 ms of
  // WebKit (measured 11.12.2026), so the loop above keeps running there. A
  // frame that does not have the keyboard waits for the focus event of its
  // window, which comes when the shell calls frame.focus() or the person
  // clicks into it, and asks again then.
  const putCursor = () => {
    if (input.disabled) return;
    if (!document.hasFocus()) return;
    const a = document.activeElement;
    if (a === input) return;
    if (a !== null && a !== document.body && a !== document.documentElement) return;
    input.focus();
    // Only while the cursor has not arrived. A frame asked for AFTER it did
    // arrives late on a busy machine - measured on WebKit with the frame
    // delayed 400 ms - finds this document's own activeElement back at the
    // body, because the shell has moved the keyboard to one of its menus in
    // between, and takes the keyboard back from it.
    if (document.activeElement !== input) requestAnimationFrame(putCursor);
  };
  window.addEventListener("focus", putCursor);

  // A click into the screen gives the keyboard back - unless it ended a
  // selection, which the person means to copy.
  box.addEventListener("mouseup", () => {
    if (!input.disabled && String(window.getSelection() ?? "") === "") input.focus();
  });

  function say(text) {
    hint.textContent = text;
  }

  // fail is the one thing on this page that interrupts, and it is built when
  // there is something to say: an alert that stands there empty is announced
  // by nobody.
  let failed = false;
  function fail(text) {
    if (failed) return;
    failed = true;
    const p = el("p", "fail", text);
    p.setAttribute("role", "alert");
    box.append(p);
  }

  // ---- the screen ------------------------------------------------------------
  //
  // A grid of rows x cols cells; a row is { c: characters, a: attributes,
  // d: needs drawing }. The DOM holds the lines that scrolled away, then one
  // div per row of the screen (divs). A row that scrolls off the top of the
  // whole main screen keeps its div, which from then on is history.

  // Attributes as bits: foreground and background as 0 (default) or 1 + one
  // of the 16 colours, then bold, underline, inverse, and the cursor.
  const FG = 0x1f;
  const BG_SHIFT = 5;
  const BG = FG << BG_SHIFT;
  const BOLD = 1 << 10;
  const UNDER = 1 << 11;
  const INVERSE = 1 << 12;
  const CURSOR = 1 << 13;

  let cols = COLS;
  let rows = ROWS;
  let screen = [];
  const divs = [];
  let cx = 0;
  let cy = 0;
  // The cursor stands behind the last column: the next character wraps first.
  let wrapNext = false;
  let attr = 0;
  let top = 0;
  let bot = ROWS - 1;
  let appCursor = false;
  let showCursor = true;
  let autowrap = true;
  // The main screen while a program holds the alternate one (vi, less).
  let alt = null;
  let saved = { cx: 0, cy: 0, attr: 0 };
  // Where the cursor was drawn last: { row, x }, or null.
  let drawn = null;

  const blankRow = () => ({ c: new Array(cols).fill(" "), a: new Array(cols).fill(0), d: true });

  function clear(row, from, to) {
    for (let i = Math.max(0, from); i < Math.min(cols, to); i++) {
      row.c[i] = " ";
      // Erased cells keep the background in force, as an xterm's do.
      row.a[i] = attr & BG;
    }
    row.d = true;
  }

  // scrollUp moves the rows from..bot up by n. keep says the row leaving at
  // the top is history: true only for the whole main screen.
  function scrollUp(n, from, keep) {
    for (let k = 0; k < n; k++) {
      const [row] = screen.splice(from, 1);
      const [div] = divs.splice(from, 1);
      if (!keep) div.remove();
      else if (row.d || (drawn !== null && drawn.row === row)) draw(row, div, -1);
      const fresh = blankRow();
      clear(fresh, 0, cols);
      screen.splice(bot, 0, fresh);
      const d = el("div");
      divs.splice(bot, 0, d);
      out.insertBefore(d, divs[bot + 1] ?? null);
    }
    if (keep) {
      for (let extra = out.childElementCount - rows - MAX_BACK; extra > 0; extra--) out.firstElementChild.remove();
    }
  }

  // scrollDown moves the rows from..bot down by n; what falls off bot is gone.
  function scrollDown(n, from) {
    for (let k = 0; k < n; k++) {
      screen.splice(bot, 1);
      divs.splice(bot, 1)[0].remove();
      const fresh = blankRow();
      clear(fresh, 0, cols);
      screen.splice(from, 0, fresh);
      const d = el("div");
      out.insertBefore(d, divs[from] ?? null);
      divs.splice(from, 0, d);
    }
  }

  function lineFeed() {
    if (cy === bot) scrollUp(1, top, top === 0 && alt === null);
    else if (cy < rows - 1) cy++;
  }

  function put(ch) {
    if (wrapNext) {
      cx = 0;
      lineFeed();
    }
    wrapNext = false;
    const row = screen[cy];
    // shortcut: every code point takes one cell. Wide (CJK, emoji) and
    // combining characters are drawn but misplace the cursor; upgrade with a
    // width table if somebody works in them.
    row.c[cx] = ch;
    row.a[cx] = attr;
    row.d = true;
    if (cx === cols - 1) wrapNext = autowrap;
    else cx++;
  }

  const clampX = (x) => Math.min(cols - 1, Math.max(0, x));
  const clampY = (y) => Math.min(rows - 1, Math.max(0, y));

  function useAlt(on) {
    if (on && alt === null) {
      alt = { screen, cx, cy, attr };
      screen = [];
      for (let i = 0; i < rows; i++) screen.push(blankRow());
    } else if (!on && alt !== null) {
      ({ screen, cx, cy, attr } = alt);
      alt = null;
    }
    for (const row of screen) row.d = true;
    wrapNext = false;
  }

  function sgr(ps) {
    if (ps.length === 0) ps = [0];
    for (let i = 0; i < ps.length; i++) {
      const n = ps[i];
      if (n === 0) attr = 0;
      else if (n === 1) attr |= BOLD;
      else if (n === 4) attr |= UNDER;
      else if (n === 7) attr |= INVERSE;
      else if (n === 22) attr &= ~BOLD;
      else if (n === 24) attr &= ~UNDER;
      else if (n === 27) attr &= ~INVERSE;
      else if (n >= 30 && n <= 37) attr = (attr & ~FG) | (n - 29);
      else if (n === 39) attr &= ~FG;
      else if (n >= 40 && n <= 47) attr = (attr & ~BG) | ((n - 39) << BG_SHIFT);
      else if (n === 49) attr &= ~BG;
      else if (n >= 90 && n <= 97) attr = (attr & ~FG) | (n - 81);
      else if (n >= 100 && n <= 107) attr = (attr & ~BG) | ((n - 91) << BG_SHIFT);
      else if (n === 38 || n === 48) {
        // shortcut: of 256 colours the first 16 are shown and the rest is the
        // default, and true colour is skipped; upgrade with a palette if a
        // program people use here needs it.
        if (ps[i + 1] === 5) {
          // Past 15 the default and not the colour before: that one would be
          // a colour the program never asked for.
          const c = ps[i + 2];
          const k = c >= 0 && c < 16 ? c + 1 : 0;
          attr = n === 38 ? (attr & ~FG) | k : (attr & ~BG) | (k << BG_SHIFT);
          i += 2;
        } else if (ps[i + 1] === 2) {
          i += 4;
        }
      }
    }
  }

  function csi(prefix, ps, f) {
    const n = ps[0] > 0 ? ps[0] : 1;
    wrapNext = false;
    switch (f) {
      case "A": cy = Math.max(cy >= top ? top : 0, cy - n); break;
      case "B": case "e": cy = Math.min(cy <= bot ? bot : rows - 1, cy + n); break;
      case "C": case "a": cx = clampX(cx + n); break;
      case "D": cx = clampX(cx - n); break;
      case "E": cy = Math.min(cy <= bot ? bot : rows - 1, cy + n); cx = 0; break;
      case "F": cy = Math.max(cy >= top ? top : 0, cy - n); cx = 0; break;
      case "G": case "`": cx = clampX(n - 1); break;
      case "d": cy = clampY(n - 1); break;
      case "H": case "f": cy = clampY(n - 1); cx = clampX((ps[1] > 0 ? ps[1] : 1) - 1); break;
      case "J": {
        const m = ps[0] || 0;
        if (m === 0) {
          clear(screen[cy], cx, cols);
          for (let y = cy + 1; y < rows; y++) clear(screen[y], 0, cols);
        } else if (m === 1) {
          for (let y = 0; y < cy; y++) clear(screen[y], 0, cols);
          clear(screen[cy], 0, cx + 1);
        } else {
          for (let y = 0; y < rows; y++) clear(screen[y], 0, cols);
        }
        break;
      }
      case "K": {
        const m = ps[0] || 0;
        if (m === 0) clear(screen[cy], cx, cols);
        else if (m === 1) clear(screen[cy], 0, cx + 1);
        else clear(screen[cy], 0, cols);
        break;
      }
      case "L": if (cy >= top && cy <= bot) scrollDown(Math.min(n, bot - cy + 1), cy); break;
      case "M": if (cy >= top && cy <= bot) scrollUp(Math.min(n, bot - cy + 1), cy, false); break;
      case "S": scrollUp(Math.min(n, bot - top + 1), top, false); break;
      case "T": scrollDown(Math.min(n, bot - top + 1), top); break;
      case "P": case "@": {
        const row = screen[cy];
        const k = Math.min(n, cols - cx);
        const blanks = new Array(k).fill(" ");
        const bgs = new Array(k).fill(attr & BG);
        if (f === "P") {
          row.c.splice(cx, k);
          row.a.splice(cx, k);
          row.c.push(...blanks);
          row.a.push(...bgs);
        } else {
          row.c.splice(cx, 0, ...blanks);
          row.a.splice(cx, 0, ...bgs);
          row.c.length = cols;
          row.a.length = cols;
        }
        row.d = true;
        break;
      }
      case "X": clear(screen[cy], cx, cx + n); break;
      case "r": {
        const t = (ps[0] > 0 ? ps[0] : 1) - 1;
        const b = (ps[1] > 0 ? ps[1] : rows) - 1;
        if (t < b && b < rows) {
          top = t;
          bot = b;
        } else {
          top = 0;
          bot = rows - 1;
        }
        cx = 0;
        cy = 0;
        break;
      }
      case "m": if (prefix === "") sgr(ps); break;
      case "h": case "l": {
        if (prefix !== "?") break;
        const on = f === "h";
        for (const p of ps) {
          if (p === 1) appCursor = on;
          else if (p === 7) autowrap = on;
          else if (p === 25) showCursor = on;
          else if (p === 47 || p === 1047) useAlt(on);
          else if (p === 1049) {
            if (on) saved = { cx, cy, attr };
            useAlt(on);
            if (!on) ({ cx, cy, attr } = saved);
          }
        }
        break;
      }
      case "s": saved = { cx, cy, attr }; break;
      case "u": ({ cx, cy, attr } = saved); break;
      // Questions a program asks the terminal: where the cursor is, and what
      // kind of terminal this is. Some programs wait for the answer. These
      // three are the ONLY answers, each of a fixed form made of numbers this
      // page counted itself: an answer that wrote back text the other side
      // chose (the window title of CSI 21 t, DECRQSS) would be keys a program
      // could type into the shell on the person's behalf.
      case "n":
        if (ps[0] === 6) send(`\x1b[${cy + 1};${cx + 1}R`);
        else if (ps[0] === 5) send("\x1b[0n");
        break;
      case "c": if (prefix === "" && !(ps[0] > 0)) send("\x1b[?1;2c"); break;
      default: break;
    }
  }

  // The parser, one code point at a time. Its state survives between pieces
  // of output: a sequence may be cut anywhere by the wire.
  const GROUND = 0;
  const ESC = 1;
  const CSI = 2;
  const OSC = 3;
  const OSC_ESC = 4;
  const SKIP = 5;
  let state = GROUND;
  let seq = "";

  function feed(text) {
    for (const ch of text) {
      const code = ch.codePointAt(0);
      if (state === GROUND) {
        if (code >= 0x20 && code !== 0x7f) put(ch);
        else if (code === 0x1b) state = ESC;
        else if (code === 0x0d) { cx = 0; wrapNext = false; }
        else if (code === 0x0a || code === 0x0b || code === 0x0c) { lineFeed(); wrapNext = false; }
        else if (code === 0x08) { if (cx > 0) cx--; wrapNext = false; }
        else if (code === 0x09) { cx = Math.min(cols - 1, (Math.floor(cx / 8) + 1) * 8); wrapNext = false; }
        // BEL and the rest of the C0 set draw nothing.
      } else if (state === ESC) {
        state = GROUND;
        if (ch === "[") { state = CSI; seq = ""; }
        // OSC (title, colours, the clipboard of OSC 52, the links of OSC 8)
        // and the strings DCS, SOS, PM and APC are swallowed whole: nothing of
        // them is kept, so there is no buffer to bound and nothing a program
        // could make this page say or do.
        else if ("]PX^_".includes(ch)) state = OSC;
        else if ("()*+#".includes(ch)) state = SKIP;
        else if (ch === "7") saved = { cx, cy, attr };
        else if (ch === "8") ({ cx, cy, attr } = saved);
        else if (ch === "D") lineFeed();
        else if (ch === "E") { cx = 0; lineFeed(); }
        else if (ch === "M") {
          if (cy === top) scrollDown(1, top);
          else if (cy > 0) cy--;
        } else if (ch === "c") reset();
        // "=" and ">" (keypad modes) and anything else change nothing here.
      } else if (state === CSI) {
        if (code >= 0x40 && code <= 0x7e) {
          state = GROUND;
          const prefix = /^[?>=<]/.test(seq) ? seq[0] : "";
          const body = seq.slice(prefix.length).replace(/[ -/]+$/, "");
          const ps = body === "" ? [] : body.split(/[;:]/).map((p) => (p === "" ? 0 : Math.min(MAX_PARAM, Number(p))));
          if (/^[0-9;:]*$/.test(body) && ps.length <= MAX_PARAMS) csi(prefix, ps, ch);
        } else if (code === 0x1b) {
          // ESC cancels the sequence and starts the next one, as in the VT
          // state machine: dropping it too would draw the rest of the next
          // sequence as text.
          state = ESC;
        } else if (seq.length >= MAX_SEQ || code < 0x20) {
          // A broken sequence is dropped and the screen goes on with what
          // follows.
          state = GROUND;
        } else {
          seq += ch;
        }
      } else if (state === OSC) {
        if (code === 0x07) state = GROUND;
        else if (code === 0x1b) state = OSC_ESC;
      } else if (state === OSC_ESC) {
        state = ch === "\\" ? GROUND : OSC;
      } else {
        state = GROUND;
      }
    }
    schedule();
  }

  function reset() {
    attr = 0;
    appCursor = false;
    showCursor = true;
    autowrap = true;
    if (alt !== null) useAlt(false);
    top = 0;
    bot = rows - 1;
    cx = 0;
    cy = 0;
    wrapNext = false;
    for (const row of screen) clear(row, 0, cols);
  }

  // resize gives the grid a new size. Rows that no longer fit above the cursor
  // scroll into the history, as they would have scrolled.
  //
  // shortcut: columns are cut or padded, not re-flowed as an xterm does;
  // upgrade if a narrowed window that cuts long lines bothers anybody.
  function resize(c, r) {
    const fit = (row) => {
      for (const k of ["c", "a"]) {
        row[k].length = Math.min(row[k].length, c);
        while (row[k].length < c) row[k].push(k === "c" ? " " : 0);
      }
      row.d = true;
    };
    for (const row of screen) fit(row);
    if (alt !== null) for (const row of alt.screen) fit(row);
    cols = c;
    const drop = Math.max(0, cy - (r - 1));
    if (drop > 0) {
      bot = rows - 1;
      scrollUp(drop, 0, alt === null);
      cy -= drop;
    }
    while (screen.length > r) {
      screen.pop();
      divs.pop().remove();
    }
    while (screen.length < r) {
      screen.push(blankRow());
      const d = el("div");
      divs.push(d);
      out.append(d);
    }
    if (alt !== null) {
      alt.screen.length = Math.min(alt.screen.length, r);
      while (alt.screen.length < r) alt.screen.push(blankRow());
      alt.cy = Math.min(alt.cy, r - 1);
      alt.cx = Math.min(alt.cx, c - 1);
    }
    // The saved cursor too (ESC 7, CSI s, ?1049): restored into a screen that
    // has fewer rows, it would point past the last one, and from then on
    // nothing would be drawn (review of #296, B1).
    saved.cy = Math.min(saved.cy, r - 1);
    saved.cx = Math.min(saved.cx, c - 1);
    rows = r;
    top = 0;
    bot = r - 1;
    cx = clampX(cx);
    cy = clampY(cy);
    wrapNext = false;
    schedule();
  }

  // ---- drawing ---------------------------------------------------------------

  // classOf turns attributes into class names out of a fixed list - the only
  // way a choice of the service reaches the page.
  function classOf(a) {
    let f = a & FG;
    let b = (a & BG) >> BG_SHIFT;
    const cls = [];
    if (a & INVERSE) {
      [f, b] = [b, f];
      cls.push(f === 0 ? "fi" : "f" + (f - 1), b === 0 ? "bi" : "b" + (b - 1));
    } else {
      if (f > 0) cls.push("f" + (f - 1));
      if (b > 0) cls.push("b" + (b - 1));
    }
    if (a & BOLD) cls.push("bo");
    if (a & UNDER) cls.push("ul");
    if (a & CURSOR) cls.push("cur");
    return cls.join(" ");
  }

  // draw writes one row into its div: plain text where nothing is set, a span
  // per run of equal attributes where something is. textContent only.
  function draw(row, div, curX) {
    row.d = false;
    const parts = [];
    let run = "";
    let runA = -1;
    for (let i = 0; i < cols; i++) {
      const a = row.a[i] | (i === curX ? CURSOR : 0);
      if (a !== runA && run !== "") {
        parts.push([runA, run]);
        run = "";
      }
      runA = a;
      run += row.c[i];
    }
    if (run !== "") parts.push([runA, run]);
    div.replaceChildren(...parts.map(([a, text]) => (a === 0 ? document.createTextNode(text) : el("span", classOf(a), text))));
  }

  let pending = false;
  function schedule() {
    if (pending) return;
    pending = true;
    requestAnimationFrame(render);
  }

  function render() {
    pending = false;
    const want = showCursor && !input.disabled ? { row: screen[cy], x: cx } : null;
    if (drawn !== null) drawn.row.d = true;
    if (want !== null) want.row.d = true;
    for (let y = 0; y < rows; y++) {
      if (screen[y].d) draw(screen[y], divs[y], want !== null && want.row === screen[y] ? want.x : -1);
    }
    drawn = want;
    out.scrollTop = out.scrollHeight;
  }

  // ---- the channel -----------------------------------------------------------

  // The size of the output in characters, measured in the box on the screen.
  // The probe is visibility:hidden, which keeps it out of the accessibility
  // tree of a live region.
  function size() {
    const probe = el("span", null, "0".repeat(10));
    probe.style.cssText = "position:absolute;visibility:hidden;white-space:pre";
    out.append(probe);
    const w = probe.getBoundingClientRect().width / 10;
    probe.remove();
    const cs = getComputedStyle(out);
    const lineHeight = parseFloat(cs.lineHeight);
    const width = out.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
    const height = out.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
    const c = w > 0 ? Math.floor(width / w) : 0;
    const r = lineHeight > 0 ? Math.floor(height / lineHeight) : 0;
    return { cols: dim(c, COLS), rows: dim(r, ROWS) };
  }

  // dim brings one measured number into the range a size frame can carry:
  // above MAX_DIM the service ENDS THE RUN over the frame.
  function dim(n, fallback) {
    if (!(n > 0)) return fallback;
    return n > MAX_DIM ? MAX_DIM : n;
  }

  function frame(kind, payload) {
    const f = new Uint8Array(3 + payload.length);
    f[0] = kind;
    f[1] = (payload.length >> 8) & 0xff;
    f[2] = payload.length & 0xff;
    f.set(payload, 3);
    return f;
  }

  function sizeFrame(s) {
    return frame(KIND_RESIZE, new Uint8Array([s.cols >> 8, s.cols & 0xff, s.rows >> 8, s.rows & 0xff]));
  }

  // One channel for the whole window, closed by the shell when the window
  // closes.
  let stream = null;
  // Every write goes through this one chain, in the order it was made: a frame
  // that overtook another would put a size into the middle of a paste.
  let tail = Promise.resolve();
  let told = null;

  function push(bytes) {
    if (stream === null) return;
    tail = tail.then(() => (stream === null ? undefined : stream.write(bytes))).catch(() => {
      // What became of the channel arrives in onClose.
    });
  }

  // send hands keys to the shell, cut into frames the service accepts. Empty
  // is nothing: an empty keys frame ends the run.
  function send(text) {
    const bytes = enc.encode(text);
    for (let at = 0; at < bytes.length; at += MAX_KEYS) {
      push(frame(KIND_KEYS, bytes.subarray(at, Math.min(at + MAX_KEYS, bytes.length))));
    }
  }

  // tellSize is the ONLY way the service learns how wide the window is:
  // terminal.go reads no parameters. The grid here takes the same size first,
  // so what the shell lays out and what is drawn agree.
  function tellSize() {
    const now = size();
    if (told !== null && told.cols === now.cols && told.rows === now.rows) return;
    told = now;
    resize(now.cols, now.rows);
    push(sizeFrame(now));
  }

  // The grid stands before anything can arrive.
  const first = size();
  resize(first.cols, first.rows);

  // ONE decoder for the whole channel: a character of two or three bytes can be
  // split between two pieces of the wire.
  const decoder = new TextDecoder();

  cd.open("terminal", "shell", first).then((s) => {
    stream = s;
    // The listeners stand before anything can arrive: a close nobody listens
    // for is a window that waits for ever.
    s.onData = (data) => {
      let text = "";
      try {
        text = decoder.decode(data, { stream: true });
      } catch {
        return;
      }
      if (text !== "") feed(text);
    };
    s.onClose = (status, said, code) => {
      stream = null;
      input.disabled = true;
      schedule();
      // THE RESULT COUNTS ONLY WITH "ok". Anything else is a conversation that
      // broke off - except E_IDLE: the service ended the shell itself because
      // nothing came or went for a long time (terminal.go, exitOf). Nothing
      // was cut, and no alarm has to announce it.
      if (status === "ok") say(T.ended);
      else if (code === "E_IDLE") say(T.idle + " " + T.again);
      // E_BUSY: another step holds the app, and its container was never
      // started (U52). Nothing was cut either.
      else if (code === "E_BUSY") say(T.busy + " " + T.again);
      else {
        say(T.again);
        fail(reason(said));
      }
    };
    // The size before anything else: a shell that laid its first line out for
    // eighty columns into a window of two hundred has already written the
    // wrong thing.
    tellSize();
    input.disabled = false;
    say(T.ready);
    schedule();
    putCursor();
  }, () => {
    // cd.open does not reject today - a refusal arrives as a close. This is
    // here for the day it does.
    say(T.again);
    fail(T.cut);
  });

  // reason is CUT, with the shell's sentence behind it where there is one.
  function reason(said) {
    if (typeof said !== "string") return T.cut;
    const t = said.trim().slice(0, MAX_SAID);
    if (t === "" || t === T.cut) return T.cut;
    return T.cut + " " + t;
  }

  // ---- the keys --------------------------------------------------------------

  // What an xterm sends for the keys that are no character. The cursor keys
  // and Home/End switch to ESC O when a program asked for application cursor
  // keys, as vi and less do.
  const SPECIAL = {
    Enter: "\r", Backspace: "\x7f", Tab: "\t", Escape: "\x1b",
    Insert: "\x1b[2~", Delete: "\x1b[3~", PageUp: "\x1b[5~", PageDown: "\x1b[6~",
    F1: "\x1bOP", F2: "\x1bOQ", F3: "\x1bOR", F4: "\x1bOS",
    F5: "\x1b[15~", F6: "\x1b[17~", F7: "\x1b[18~", F8: "\x1b[19~",
    F9: "\x1b[20~", F10: "\x1b[21~", F11: "\x1b[23~", F12: "\x1b[24~",
  };
  function cursorKey(k) {
    return (appCursor ? "\x1bO" : "\x1b[") + k;
  }
  const CURSOR_KEYS = { ArrowUp: "A", ArrowDown: "B", ArrowRight: "C", ArrowLeft: "D", Home: "H", End: "F" };

  // keyOf is what one keydown sends, or null when the browser should go on
  // with it: text, which arrives in the input event, and the browser's own
  // shortcuts.
  //
  // shortcut: Alt is not sent as Meta (ESC before the key), because Option on
  // a Mac composes characters and AltGr on Windows is Ctrl+Alt; and Ctrl or
  // Shift with a cursor key send the plain key. Upgrade if a program people
  // use here needs them.
  function keyOf(e) {
    if (e.metaKey) return null;
    if (e.key === "Tab" && e.shiftKey && !e.ctrlKey && !e.altKey) return "\x1b[Z";
    if (e.ctrlKey && !e.altKey && e.key.length === 1) {
      const k = e.key.toLowerCase();
      // With text selected, Ctrl+C copies, as everywhere else on the page.
      if (k === "c" && String(window.getSelection() ?? "") !== "") return null;
      // Ctrl+V pastes; the paste arrives as text in the input event.
      if (k === "v") return null;
      if (e.key === "?") return "\x7f";
      if (e.key === " " || e.key === "@") return "\x00";
      const code = e.key.toUpperCase().charCodeAt(0);
      if (code >= 0x40 && code <= 0x5f) return String.fromCharCode(code - 0x40);
      return null;
    }
    if (e.ctrlKey || e.altKey) return null;
    if (Object.hasOwn(CURSOR_KEYS, e.key)) return cursorKey(CURSOR_KEYS[e.key]);
    if (Object.hasOwn(SPECIAL, e.key)) return SPECIAL[e.key];
    return null;
  }

  input.addEventListener("keydown", (e) => {
    // A key that is part of a composition belongs to the input method.
    if (e.isComposing || e.keyCode === 229) return;
    const k = keyOf(e);
    if (k === null) return;
    e.preventDefault();
    send(k);
  });

  // Text: typed, composed, pasted. Taken out of the field the moment it is
  // there, so the field never shows what was typed. A pasted line break is the
  // Enter key, as in an xterm; every other control character is taken out, so
  // a paste is text and never keys - an ESC in a copied page would otherwise
  // drive vi or a shell's line editor. There is no bracketed paste here
  // (CSI ? 2004 h is not followed), so no paste can break out of one either.
  // The C1 set (U+0080 to U+009F) goes too: U+009B is a CSI of its own.
  const flush = () => {
    const text = input.value;
    input.value = "";
    const clean = text.replace(/\r?\n/g, "\r").replace(/[\x00-\x08\x0a-\x0c\x0e-\x1f\x7f-\x9f]/g, "");
    if (clean !== "") send(clean);
  };
  // A soft keyboard often sends no keydown for Backspace and Enter (keyCode
  // 229), and the field is always empty, so there is nothing to delete: the
  // intent arrives as beforeinput, and becomes the key.
  input.addEventListener("beforeinput", (e) => {
    const k = e.inputType === "deleteContentBackward" ? "\x7f"
      : e.inputType === "insertLineBreak" || e.inputType === "insertParagraph" ? "\r" : null;
    if (k === null) return;
    e.preventDefault();
    send(k);
  });
  input.addEventListener("input", (e) => {
    if (!e.isComposing) flush();
  });
  input.addEventListener("compositionend", flush);

  // A window that changed size tells the service once the changing has
  // stopped: a drag sends a resize event per animation frame.
  let settle = 0;
  window.addEventListener("resize", () => {
    clearTimeout(settle);
    settle = setTimeout(tellSize, 80);
  });

  const paint = (theme, accent) => {
    document.documentElement.dataset.theme = theme === "light" ? "light" : "dark";
    if (/^#[0-9a-fA-F]{3,8}$/.test(String(accent))) {
      document.documentElement.style.setProperty("--accent", accent);
    }
  };
  paint(cd.theme, cd.accent);
  cd.onTheme(paint);
})();
