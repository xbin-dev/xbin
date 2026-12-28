/**
 * <bx-terminal> — xterm.js wired to xbind's /ws/term PTY sessions, or to any
 * endpoint speaking the same terminal wire (`src`).
 *
 * Attributes/properties:
 *   src      — a WebSocket endpoint on the terminal wire (docs/protocol.md §The
 *              terminal wire) to connect to instead of xbind's /ws/term:
 *              typically a sandbox manager's …/sbx/sandboxes/{id}/tty?cwd=
 *              through the page's bound interface (docs/sandbox-manager.md).
 *              A path on this host is dialled with the page's credential —
 *              in a tile its frame token (xbin.ws), in chrome the session
 *              cookie. cwd/net/gpu/api/vm don't apply. A drop reconnects
 *              with backoff (a manager's route reattaches to the same
 *              session); a clean close or an exit frame ends it (bx-exit).
 *              Changing it starts over. Also a property. docs/elements.md.
 *   cwd      — component path to open the shell in (new session)
 *   net      — network scope for a new session: org | personal | internet | host | none;
 *              omit it for the tile's default (the org network on org-owned
 *              tiles with network sets, else internet — D54). The server may
 *              clamp the request; the attribute then mirrors what it granted.
 *   session  — existing session id to reattach (set automatically after
 *              connect; survives element re-creation if you persist it)
 *   vm       — "1": open the session in a VM sandbox (a Firecracker microVM,
 *              root in its own kernel; D89). Changing it
 *              restarts the session, like net/gpu/api.
 *   deployment — the tile deployment a new session calls (its target);
 *              omit it for the server's default (the primary, D127p).
 *              Changing it restarts the session; the server's echo is
 *              mirrored back without a restart, as net's is.
 *   tiles    — a new session on several tiles: all of them, one a line, cwd's
 *              first. Changing it on a terminal without a session starts one.
 *   for      — an agent session of the person's on the same tile that this
 *              new shell runs a coding agent's sign-in for: xbind gives the
 *              shell the home that session mounts (only ever the narrower;
 *              D267). Read when the session starts.
 *
 * Events: 'bx-session' (detail: {id, net, scopes:[{id,label,desc}], label,
 * netNote, vm, deployment, asked, api, partition?}) once the server assigns a
 * session — `scopes` is exactly what this user may pick on this tile, `netNote`
 * explains a clamp, `deployment` is the target the server echoed ('' for a
 * session that follows the primary) and `asked` the one this connection
 * requested, `api` whether it has the tile API (when the server says),
 * `partition` what it acts in on a partitioned tile (user:<id> | global).
 * Methods: note(text) writes a grey notice line (held while a full-screen
 * program owns the screen); end(text) ends the session with a red line.
 * Wire protocol: docs/protocol.md §/ws/term.
 *
 * xterm.js ships as UMD, loaded lazily into the main document; bx-terminal
 * renders into its shadow root with xterm's stylesheet linked inside it.
 *
 * Predictive echo (D70): typed characters are drawn at once as an overlay
 * (a layer over xterm's screen, positioned by its cell metrics) and
 * confirmed or removed when the server acks the input — mosh's algorithm, in
 * /vendor/term-predict.js; when a program hides the cursor (Ink apps such as
 * Claude Code, most TUIs) the engine learns where typed text lands from the
 * echo instead (D71). Per-browser mode in localStorage['bx-term-predict']:
 * auto (on when the RTT is over 100 ms), on, off. The settings menu shows the RTT.
 *
 * Colours and type (D184): the settings menu's palette is per browser
 * (localStorage['bx-term-theme'], web/term-palettes.js). "Workspace (follows
 * the theme)", every terminal's until the person picks another, is built from
 * the --bx-term-* tokens at this element and rebuilt when the person's
 * appearance changes (onAppearance, /vendor/bx-theme.js), so an open terminal
 * changes with the shell. The face is the --bx-mono token (Atkinson
 * Hyperlegible Mono; what it has no glyph for, a border or an arrow, the
 * stack's next face draws in the same cell), loaded before xterm measures
 * its cells; the size is the person's pick, else
 * the density's --bx-term-size. Bold is weight, never a brighter colour.
 */
import { Predictor, srttUpdate } from '/vendor/term-predict.js';
import { srcTarget, reattachSrc, canReattach, endedByClose, RETRIES, LIVED, backoff, exitWords } from '/vendor/term-src.js';
import { sandboxed } from '/vendor/bx-kit.js';
import { wireLinks, joinedLinksAt, rowOf } from '/vendor/term-links.js';
import { TERM_THEMES, THEME_LABELS, themeName, paletteFor } from '/vendor/term-palettes.js';
import { token, onAppearance } from '/vendor/bx-theme.js';
import { termShadowHTML, loadXterm, fontsLoaded } from '/vendor/term-chrome.js';
import { refusalPath, refusalOf } from '/vendor/sesslimits-kit.js';
import { tilesWord, refusedTile } from '/vendor/several.js';

// A sandboxed tile frame (<bx-terminal src> in a tile) has no localStorage:
// reading it throws there — the defaults then.
const stored = (k) => { try { return localStorage.getItem(k); } catch { return null; } };

// The size the person picked (the menu's stepper, ctrl+scroll), or null:
// then the density's --bx-term-size (sizeOf).
function savedFontSize() {
  const n = Number(stored('bx-term-fontsize') ?? NaN);
  return n >= 7 && n <= 28 ? n : null;
}
// sizeOf(el): the --bx-term-size token at el (13 compact, 14 comfortable;
// 13 where a document has no theme.css).
function sizeOf(el) {
  const n = parseFloat(token('--bx-term-size', el));
  return n >= 7 && n <= 28 ? n : 13;
}

// The palette the person picked (web/term-palettes.js), shared across
// terminals via localStorage; 'default' follows the workspace's theme.
const savedTheme = () => themeName(stored('bx-term-theme'));

const enc = new TextEncoder();
const PREDICT_MODES = ['auto', 'on', 'off'];
function savedPredict() {
  const v = stored('bx-term-predict');
  return PREDICT_MODES.includes(v) ? v : 'auto';
}

export class BxTerminal extends HTMLElement {
  #term; #fit; #ws; #ro; #closed = false; #retries = 0; #opened = false; #reattachFails = 0; #host; #ranInit = false;
  #serverNet = null; #notedSession = null; // effective scope per the server; the session we printed its notes for
  #serverDep = ''; #serverApi = null; #asked = ''; #restartMsg = null; // the echoed target and API, the target this connection asked for, a pending restart
  #onPref; #onStorage; #onAmbient; #gen = 0; // connection epoch: only the latest socket drives the term
  // predictive echo (D70): the engine, our count of input frames sent on this
  // socket, whether this xbind acks them, the smoothed RTT, the live
  // decoration markers, the last rendered overlay, and the harness's ack hold
  #pred = new Predictor(); #seq = 0; #echoAck = false; #srtt = null; #layer = null; #overlay = []; #hold = null;
  #pingTimer = null; #nullCell = null; #parked = 0; // the deferred teardown (disconnectedCallback)
  #note = null; // a notice held while a full-screen program owns the alternate buffer (note())
  #openedAt = 0; #failed = 0; // src mode: when this socket opened; handshakes in a row that never opened
  #homeAsks = 0; // new-session starts its window asked about again (#homeRefused)
  #at = { dial: 0, session: 0, ran: 0 }; // when (performance.now()) it last dialled, its session frame came, a run was typed — testApi().timing
  // #baseFont is the user's chosen terminal font size; #ambient is the workspace
  // zoom applied by an ancestor (bx-shell). xterm's actual fontSize is their
  // product, and the host counter-zooms by 1/#ambient — so the terminal looks
  // the same size as if it were zoomed, but xterm sees net-zoom-1 and its mouse
  // math stays exact (its canvas cell metrics ignore CSS zoom; its pointer
  // coords don't — the mismatch drifts selection/right-click, worse the further
  // from the top-left). See _applySettings in bx-shell.
  #baseFont = savedFontSize() ?? 13; #ambient = 1; // #start reads the density's size (sizeOf) before xterm opens
  // the xterm theme in force (resolved once per change: #redraw reads it on
  // every write), and the subscriptions to the person's appearance and fonts
  #theme = null; #offLook = null; #onFonts = null;

  connectedCallback() {
    // NB: do NOT force `display: block` here. The host (bx-frame) hides inactive
    // tabs with an inline `display: none`, and an inline `display: block` set
    // here would override it — so on reload, when several restored terminals
    // connect at once, they'd ALL show (stacked in the column) until each tab is
    // clicked and re-rendered. `:host { display: block }` in the shadow CSS is
    // the standalone default and (being a shadow rule) never overrides the
    // host's inline display.
    // moved, not removed (D202): back before the teardown ran — the session carries on as it was
    if (this.#parked) { clearTimeout(this.#parked); this.#parked = 0; return; }
    this.style.height = this.style.height || '100%';
    // the markup and styles, xterm's stylesheet among them: term-chrome.js
    if (!this.shadowRoot) this.attachShadow({ mode: 'open' }).innerHTML = termShadowHTML();
    this.#host = this.shadowRoot.querySelector('.host');
    this.#wireSettings();
    this.#start();
  }

  // The teardown waits for the task to end: an element moved in the DOM (a
  // disconnect and a connect in one go — a host re-parenting it) keeps its
  // socket, its screen and its scrollback (D202); one removed for good ends.
  disconnectedCallback() {
    clearTimeout(this.#parked);
    this.#parked = setTimeout(() => { this.#parked = 0; if (!this.isConnected) this.#teardown(); }, 0);
  }
  #teardown() {
    this.#closed = true;
    this.#ro?.disconnect();
    this.#ws?.close();
    clearInterval(this.#pingTimer);
    this.#term?.dispose();
    if (this.#onPref) window.removeEventListener('bx-term-pref', this.#onPref);
    if (this.#onStorage) window.removeEventListener('storage', this.#onStorage);
    if (this.#onAmbient) window.removeEventListener('bx-ambient-zoom', this.#onAmbient);
    this.#offLook?.(); this.#offLook = null;
    if (this.#onFonts) document.fonts?.removeEventListener?.('loadingdone', this.#onFonts);
  }

  // --- settings (theme + font size) ---------------------------------------

  // #themeObj resolves a palette's name to an xterm theme object; 'default'
  // is the workspace's, read from the --bx-term-* tokens at this element.
  #themeObj(name = savedTheme()) {
    return paletteFor(name, (t) => token(t, this));
  }

  #applyTheme(name = savedTheme()) {
    name = themeName(name);
    const theme = this.#theme = this.#themeObj(name);
    if (this.#term) this.#term.options.theme = theme;
    if (this.#host) this.#host.style.background = theme.background;
    const sel = this.shadowRoot?.querySelector('.theme');
    if (sel && sel.value !== name) sel.value = name;
    this.#redraw();
  }

  // #followLook: the person's appearance changed (the shell's theme or
  // density, the system's light/dark): the workspace palette and the
  // density's size are read again; a palette or a size the person picked stays.
  #followLook() {
    if (savedTheme() === 'default') this.#applyTheme('default');
    if (savedFontSize() === null) {
      const n = sizeOf(this);
      if (n !== this.#baseFont) { this.#baseFont = n; this.#applyFont(); }
      const fsv = this.shadowRoot?.querySelector('.fsv');
      if (fsv) fsv.textContent = String(this.#baseFont);
    }
  }

  // #remeasure: a face that loaded after xterm measured its cells (a slow
  // link past fontsLoaded's wait): xterm measures again only when a font
  // option changes, so the family is set again (a leading space is the same
  // CSS family list), then the grid refits.
  #remeasure() {
    const t = this.#term;
    if (!t) return;
    const f = t.options.fontFamily;
    t.options.fontFamily = f.startsWith(' ') ? f.trimStart() : ` ${f}`;
    try { this.#fit.fit(); } catch { }
    this.#redraw();
  }

  // The user's font size is the BASE; xterm renders at base × ambient zoom (the
  // host counter-zooms so the net is 1). Changing either re-applies the product.
  #setFontSize(next) {
    next = Math.max(7, Math.min(28, next));
    if (next === this.#baseFont) return;
    this.#baseFont = next;
    try { localStorage.setItem('bx-term-fontsize', String(next)); } catch { }
    this.#applyFont();
  }

  #applyFont() {
    if (!this.#term) return;
    const eff = Math.max(7, Math.min(44, Math.round(this.#baseFont * this.#ambient)));
    if (this.#term.options.fontSize !== eff) this.#term.options.fontSize = eff;
    try { this.#fit.fit(); } catch { }
    this.#redraw(); // decorations are sized when made
  }

  // #applyAmbient counters an ancestor's CSS zoom so xterm renders at net-zoom-1
  // (exact mouse math) while staying the same visual size, via a larger font.
  #applyAmbient(z) {
    z = Number(z) > 0 ? Number(z) : 1;
    this.#ambient = z;
    this.style.zoom = Math.abs(z - 1) < 0.01 ? '' : String(1 / z);
    this.#applyFont();
  }

  // #syncAmbient re-detects the ancestor zoom and re-applies only if it changed
  // (so it's safe to call from the ResizeObserver — applying zoom resizes us,
  // which would otherwise loop).
  #syncAmbient() {
    const z = this.#detectAmbient();
    if (Math.abs(z - this.#ambient) > 0.005) this.#applyAmbient(z);
  }

  // #detectAmbient computes the cumulative CSS `zoom` an ANCESTOR applies to
  // this terminal, crossing shadow-DOM boundaries and excluding our own
  // counter-zoom. Self-contained on purpose: the terminal ships with xbind but
  // the shell that zooms it is workspace-owned, so relying on the shell to
  // announce its zoom would leave the fix half-applied on an un-updated
  // workspace. (Verified against Chromium; see scratch zoom tests.)
  #detectAmbient() {
    let z = 1, n = this;
    for (;;) {
      let parent = n.assignedSlot || n.parentNode;
      if (parent && parent.nodeType === 11) parent = parent.host; // ShadowRoot → host
      if (!parent || parent.nodeType !== 1) break;                // reached the document
      n = parent;
      const zz = parseFloat(getComputedStyle(n).zoom);
      if (zz > 0) z *= zz;
    }
    return z > 0 ? z : 1;
  }

  // #wireSettings builds the gear menu and syncs prefs across terminals: a
  // change here broadcasts (same document) and rides localStorage (other tabs).
  #wireSettings() {
    const root = this.shadowRoot;
    const gear = root.querySelector('.gear');
    const menu = root.querySelector('.tmenu');
    const sel = root.querySelector('.theme');
    const fsv = root.querySelector('.fsv');
    if (!gear || !menu || !sel) return;

    for (const key of Object.keys(TERM_THEMES)) {
      const o = document.createElement('option');
      o.value = key;
      o.textContent = THEME_LABELS[key] || key;
      sel.appendChild(o);
    }
    sel.value = savedTheme();
    const fontNow = () => this.#baseFont; // the user's size, not the zoom-scaled effective one
    const showFs = () => { fsv.textContent = String(fontNow()); };
    showFs();
    const psel = root.querySelector('.predict');
    psel.value = savedPredict();
    this.#pred.setMode(psel.value);
    psel.addEventListener('change', () => this.#setPredict(psel.value));
    root.querySelector('.lag').addEventListener('click', (e) => { e.stopPropagation(); gear.click(); });

    const onDoc = (e) => {
      if (!e.composedPath().includes(menu) && !e.composedPath().includes(gear)) close();
    };
    const close = () => {
      menu.hidden = true;
      gear.classList.remove('open');
      gear.setAttribute('aria-expanded', 'false');
      document.removeEventListener('pointerdown', onDoc, true);
    };
    gear.addEventListener('click', (e) => {
      e.stopPropagation();
      if (menu.hidden) {
        sel.value = savedTheme();
        showFs();
        psel.value = this.#pred.mode;
        this.#status();
        menu.hidden = false;
        gear.classList.add('open');
        gear.setAttribute('aria-expanded', 'true');
        document.addEventListener('pointerdown', onDoc, true);
      } else {
        close();
      }
    });
    sel.addEventListener('change', () => {
      const name = sel.value;
      try { localStorage.setItem('bx-term-theme', name); } catch { }
      this.#applyTheme(name);
      window.dispatchEvent(new CustomEvent('bx-term-pref', { detail: { theme: name } }));
    });
    root.querySelectorAll('.step').forEach((b) => b.addEventListener('click', () => {
      this.#setFontSize(fontNow() + Number(b.dataset.d));
      showFs();
      window.dispatchEvent(new CustomEvent('bx-term-pref', { detail: { fontSize: this.#baseFont } }));
    }));

    // Live-sync from another terminal in this document, or another tab.
    this.#onPref = (e) => {
      if (e.detail?.theme) this.#applyTheme(e.detail.theme);
      if (e.detail?.fontSize) this.#setFontSize(e.detail.fontSize);
      if (e.detail?.predict) this.#setPredict(e.detail.predict, false);
      showFs();
    };
    window.addEventListener('bx-term-pref', this.#onPref);
    this.#onStorage = (e) => {
      if (e.key === 'bx-term-theme') this.#applyTheme(savedTheme());
      if (e.key === 'bx-term-fontsize') {
        const n = savedFontSize();
        if (n === null) this.#followLook(); else this.#setFontSize(n);
        showFs();
      }
      if (e.key === 'bx-term-predict') this.#setPredict(savedPredict(), false);
    };
    window.addEventListener('storage', this.#onStorage);
    // the person's appearance (D184): the workspace palette and the density's size follow it
    this.#offLook?.();
    this.#offLook = onAppearance(() => this.#followLook());
  }

  // --- predictive echo (D70) ----------------------------------------------

  #setPredict(mode, broadcast = true) {
    if (!PREDICT_MODES.includes(mode)) return;
    if (broadcast) {
      try { localStorage.setItem('bx-term-predict', mode); } catch { }
      window.dispatchEvent(new CustomEvent('bx-term-pref', { detail: { predict: mode } }));
    }
    this.#pred.setMode(mode);
    const psel = this.shadowRoot?.querySelector('.predict');
    if (psel && psel.value !== mode) psel.value = mode;
    this.#status();
    this.#redraw();
  }

  #rttText() { return this.#srtt == null ? 'RTT —' : `RTT ${Math.round(this.#srtt)} ms`; }
  #status() {
    const el = this.shadowRoot?.querySelector('.pstat');
    if (!el) return;
    el.textContent = !this.#echoAck ? (this.#ws ? (this.getAttribute('src') ? 'not offered by this terminal' : 'not supported by this xbind') : 'connecting…')
      : `${this.#rttText()}${this.#pred.shown() ? ', predicting' : ''}`;
  }

  // The engine's view of the screen: xterm's active buffer (the alternate one
  // too — full-screen programs), screen rows.
  #fb() {
    const t = this.#term, b = t?.buffer.active;
    if (!b) return null;
    const nc = this.#nullCell ??= b.getNullCell();
    const cell = (r, c) => b.getLine(b.baseY + r)?.getCell(c, nc);
    return {
      rows: t.rows, cols: t.cols, cursor: { row: b.cursorY, col: b.cursorX },
      charAt: (r, c) => cell(r, c)?.getChars() ?? '',
      widthAt: (r, c) => cell(r, c)?.getWidth() ?? 1,
      lineAt: (r) => b.getLine(b.baseY + r)?.translateToString(false) ?? '',
    };
  }

  // #redraw validates the predictions against the screen and rebuilds the
  // overlay: one span per run of predicted cells (opaque, in the terminal's
  // colours, underlined when the link is slow) and one for the predicted
  // cursor, placed by the DOM renderer's cell metrics (.xterm-rows is exactly
  // cols × rows cells). Hidden while the user has scrolled back.
  #redraw() {
    const term = this.#term;
    if (!term?.element) return;
    const fb = this.#fb();
    if (fb) this.#pred.cull(fb, performance.now());
    const r = fb ? this.#pred.render(fb) : { cells: [], cursor: null };
    this.#overlay = r.cells;
    const scr = term.element.querySelector('.xterm-screen'), rows = scr?.querySelector('.xterm-rows');
    if (!scr || !rows) return;
    let layer = this.#layer;
    if (!layer || layer.parentNode !== scr) { layer = this.#layer = document.createElement('div'); layer.className = 'pov'; scr.appendChild(layer); }
    const b = term.buffer.active;
    layer.hidden = b.viewportY !== b.baseY;
    const cs = getComputedStyle(rows);
    const cw = parseFloat(cs.width) / term.cols, chh = parseFloat(cs.height) / term.rows;
    const theme = this.#theme ??= this.#themeObj();
    const bg = theme.background, fg = theme.foreground || cs.color;
    this.style.setProperty('--bxp-fg', fg);
    const spans = [];
    const put = (row, col, text, style) => {
      const el = document.createElement('span');
      Object.assign(el.style, { left: `${col * cw}px`, top: `${row * chh}px`, width: `${text.length * cw}px`, height: `${chh}px`, lineHeight: `${chh}px`,
        fontFamily: cs.fontFamily, fontSize: cs.fontSize, letterSpacing: cs.letterSpacing, ...style });
      el.textContent = text;
      spans.push(el);
    };
    for (const c of r.cells) put(c.row, c.col, c.text, { background: bg, color: fg, textDecoration: c.underline ? 'underline' : 'none' });
    if (r.cursor) {
      const run = r.cells.find((c) => c.row === r.cursor.row && c.col <= r.cursor.col && r.cursor.col < c.col + c.text.length);
      const ch = run ? run.text[r.cursor.col - run.col] : (fb.charAt(r.cursor.row, r.cursor.col) || ' ');
      put(r.cursor.row, r.cursor.col, ch, { background: theme.cursor || fg, color: theme.cursorAccent || bg });
    }
    layer.replaceChildren(...spans);
    this.classList.toggle('pcur', !!r.cursor);
    const lag = this.shadowRoot.querySelector('.lag');
    if (lag) {
      lag.hidden = !(this.#pred.shown() && (this.#pred.srttTrigger || this.#pred.glitchTrigger > 0));
      const t = lag.querySelector('.lagt'), words = this.#rttText().slice(4);
      if (t && t.textContent !== words) t.textContent = words;
    }
  }

  // An ack is applied through xterm's write queue: term.write is asynchronous,
  // and the ack must be judged against a screen that includes every output
  // frame that preceded it on the wire.
  #onAck(n) {
    if (this.#hold) { this.#hold.n = n; return; }
    this.#applyAck(n);
  }
  #applyAck(n) {
    const gen = this.#gen;
    this.#term.write('', () => {
      if (gen !== this.#gen) return; // a newer socket renumbered everything
      this.#pred.setLateAck(n);
      this.#redraw();
    });
  }

  #ping() {
    if (this.#ws?.readyState === WebSocket.OPEN && this.#echoAck) this.#ws.send(JSON.stringify({ op: 'ping', t: performance.now() }));
  }
  #onPong(t) {
    const r = performance.now() - Number(t);
    if (!(r >= 0 && r < 60000)) return;
    this.#srtt = srttUpdate(this.#srtt, r);
    this.#pred.setSrtt(this.#srtt);
    this.#status();
    this.#redraw();
  }

  // Switching network scope can't hot-reload (the netns/relay is fixed at
  // spawn), so a live change to `net` restarts the session: drop the current
  // session id and reconnect, which asks xbind for a fresh shell in the new
  // scope. (The caller is expected to have already ended the old session.)
  static get observedAttributes() { return ['net', 'gpu', 'api', 'vm', 'deployment', 'tiles', 'src']; }
  attributeChangedCallback(name, oldV, newV) {
    // another src is another terminal: start over there (after an exit too)
    if (name === 'src') {
      if (oldV === newV || !this.#term || !this.isConnected) return;
      this.#closed = false;
      this.#restart(newV ? 'connecting…' : '');
      return;
    }
    if (!this.#term) return;
    // An absent target is the primary: its appearing or going is a change.
    if (name === 'deployment' || name === 'tiles' ? (oldV || '') === (newV || '') : oldV === null || oldV === newV) return;
    if (name === 'tiles' && this.getAttribute('session')) return; // (what a listing says of the live one)
    // The server reports the EFFECTIVE scope, target and API in its session
    // frame (it may clamp what was asked — D54 — or fall back — D127p);
    // mirroring that into the attribute must not respawn the shell we just got.
    if (name === 'net' && newV === this.#serverNet) return;
    if (name === 'deployment' && (newV || '') === this.#serverDep) return;
    if (name === 'api' && newV === this.#serverApi) return;
    const msg = name === 'gpu' ? `switching GPU → ${newV}…`
      : name === 'vm' ? (newV === '1' ? 'starting a VM…' : 'leaving the VM…')
      : name === 'api' ? `${newV === '0' ? 'disabling' : 'enabling'} tile API…`
      : name === 'deployment' ? `switching the target → ${newV || 'the primary'}…`
      : name === 'tiles' ? `restarting on ${tilesWord(Math.max(1, (newV || '').split('\n').length))}…`
        : `switching network → ${newV === 'org' || newV === 'personal' ? newV + ' network' : newV}…`;
    // One render may change several (the target and the API, the VM and the
    // network): one restart, named by the last.
    const pending = this.#restartMsg !== null;
    this.#restartMsg = msg;
    if (!pending) queueMicrotask(() => { const m = this.#restartMsg; this.#restartMsg = null; if (!this.#closed) this.#restart(m); });
  }

  // src: the terminal-wire endpoint this terminal dials instead of /ws/term
  // (docs/elements.md); '' = xbind's /ws/term.
  get src() { return this.getAttribute('src') || ''; }
  set src(v) { if (v) this.setAttribute('src', String(v)); else this.removeAttribute('src'); }

  // restartFresh drops the current session and reconnects a brand-new one — used
  // after the persistent sandbox layer is reset out from under it.
  restartFresh() { if (this.#term) this.#restart('resetting sandbox…'); }

  #restart(msg) {
    this.removeAttribute('session');
    this.#retries = 0; this.#failed = 0; // a fresh start: its own retries (another src after one gave up)
    if (msg) this.#term.write(`\r\n\x1b[90m[${msg}]\x1b[0m\r\n`);
    const old = this.#ws;
    this.#ws = null;
    if (old) { old.onclose = null; old.close(); }
    this.#connect();
  }

  async #start() {
    await loadXterm();
    // xterm measures its scrollbar once, when it opens (the thin 6px bar,
    // D123): let the shadow root's xterm.css apply first, or it reads 0 and
    // assumes 15px (a link that already failed never fires again: capped)
    const css = this.shadowRoot.querySelector('link[rel="stylesheet"]');
    if (css && !css.sheet) await new Promise((r) => { css.addEventListener('load', r, { once: true }); css.addEventListener('error', r, { once: true }); setTimeout(r, 2000); });
    if (this.#closed) return;
    this.#baseFont = savedFontSize() ?? sizeOf(this);
    this.#ambient = this.#detectAmbient();
    const fontSize = Math.max(7, Math.min(44, Math.round(this.#baseFont * this.#ambient)));
    // the face: the --bx-mono token as .host resolves it (its fallback where
    // a document has no theme.css), loaded before xterm measures a cell
    const fontFamily = getComputedStyle(this.#host).fontFamily;
    await fontsLoaded(fontFamily, fontSize);
    if (this.#closed) return;
    this.#theme = this.#themeObj();
    this.#term = new window.Terminal({
      fontSize, fontFamily,
      // bold is weight (700), never a brighter colour (D184, product-ui §7)
      fontWeight: 400, fontWeightBold: 700, drawBoldTextInBrightColors: false,
      // the palette the person picked in the settings menu, or the
      // workspace's from the --bx-term-* tokens (web/term-palettes.js)
      theme: this.#theme,
      scrollback: 4000,
    });
    this.#fit = new window.FitAddon.FitAddon();
    this.#term.loadAddon(this.#fit);
    // URLs a CLI prints (an agent's sign-in link, a dev-server address) open
    // in one click, whole however it drew them: OSC 8, rows it broke, OSC 52
    // copy (term-links.js, D178).
    wireLinks(this.#term, { focused: () => this.shadowRoot?.activeElement === this.#term?.textarea });
    // Ctrl+W is word-erase (WERASE, 0x17) in a shell, but the browser default
    // closes the tab — pre-empt that so the keystroke reaches the pty. Same
    // for Ctrl+Shift+W (close window). Returning true lets xterm still emit
    // the control byte; we only cancel the browser's default. Best-effort:
    // some browsers reserve these regardless, but Chromium/Firefox honor it
    // while the terminal has focus.
    this.#term.attachCustomKeyEventHandler((e) => {
      if (e.type === 'keydown' && e.ctrlKey && !e.altKey && !e.metaKey &&
          (e.key === 'w' || e.key === 'W')) {
        e.preventDefault();
      }
      return true;
    });
    this.#term.open(this.#host);
    this.#host.style.background = this.#theme.background; // the padding around the screen, in the palette's bg
    this.#applyAmbient(this.#ambient); // counter the ancestor zoom + fit
    // the terminal's face arriving after the wait above: measure the cells again
    const face = fontFamily.split(',')[0].replace(/["']/g, '').trim();
    this.#onFonts = (e) => {
      if (!this.#closed && [...(e.fontfaces || [])].some((f) => f.family.replace(/["']/g, '').trim() === face)) this.#remeasure();
    };
    document.fonts?.addEventListener?.('loadingdone', this.#onFonts);
    // Follow the workspace font-size setting: it zooms the whole shell, but the
    // terminal counters that and re-scales via its font so xterm's mouse math
    // stays exact (see #applyAmbient). The ResizeObserver re-detects on any
    // layout change (a zoom change reflows us), so this works even on a
    // workspace whose shell predates the bx-ambient-zoom event; the event is
    // just a faster, jitter-free trigger when the shell does emit it.
    this.#onAmbient = () => this.#syncAmbient();
    window.addEventListener('bx-ambient-zoom', this.#onAmbient);
    this.#ro = new ResizeObserver(() => { this.#syncAmbient(); try { this.#fit.fit(); } catch { } });
    this.#ro.observe(this);
    // ctrl+scroll = font size (shared preference across all terminals).
    this.#host.addEventListener('wheel', (e) => {
      if (!e.ctrlKey) return;
      e.preventDefault();
      const next = this.#baseFont + (e.deltaY < 0 ? 1 : -1);
      if (next === this.#baseFont) return;
      this.#setFontSize(next);
      window.dispatchEvent(new CustomEvent('bx-term-pref', { detail: { fontSize: this.#baseFont } }));
    }, { passive: false });
    this.#term.onData((d) => {
      if (this.#ws?.readyState !== WebSocket.OPEN) return;
      // predict first (the prediction expires with the frame about to be sent), then send
      const fb = this.#echoAck ? this.#fb() : null;
      if (fb) this.#pred.newUserData(d, fb, performance.now());
      this.#seq++;
      this.#ws.send(enc.encode(d));
      this.#pred.setLocalFrameSent(this.#seq);
      if (fb) this.#redraw();
    });
    this.#term.onResize(({ cols, rows }) => {
      if (this.#ws?.readyState === WebSocket.OPEN) {
        this.#ws.send(JSON.stringify({ op: 'resize', cols, rows }));
      }
      this.#redraw();
    });
    this.#term.onWriteParsed(() => this.#redraw()); // the screen changed: judge and redraw the overlay
    this.#term.onScroll(() => this.#redraw());      // scrolled back: the overlay hides
    this.#term.buffer.onBufferChange(() => { this.#pred.reset(); this.#redraw(); this.#flushNote(); });
    // A program hiding the cursor (DECTCEM off) switches the engine to anchor
    // mode; showing it, or a full reset, switches back. Only the flag flips
    // here — the onWriteParsed redraw follows the same parse.
    const dectcem = (hidden) => (ps) => { if (ps.some((p) => p === 25)) this.#pred.setCursorHidden(hidden); return false; };
    this.#term.parser.registerCsiHandler({ prefix: '?', final: 'l' }, dectcem(true));
    this.#term.parser.registerCsiHandler({ prefix: '?', final: 'h' }, dectcem(false));
    this.#term.parser.registerEscHandler({ final: 'c' }, () => { this.#pred.setCursorHidden(false); return false; });
    this.#connect();
    this.#flushNote();
  }

  // note(text): a grey line from the terminal window, framed like the net
  // note — the tile's live reload state changed (frame-deploy.js). Written at
  // once on the normal buffer; while a full-screen program (vim, less, a TUI)
  // holds the alternate buffer only the latest note is kept, and written when
  // it exits, so no screen is ever corrupted. Control characters are dropped.
  note(text) {
    this.#note = `\r\n\x1b[90m[${String(text).replace(/[\x00-\x1f\x7f]/g, '')}]\x1b[0m\r\n`;
    this.#flushNote();
  }
  #flushNote() {
    if (!this.#note || !this.#term || this.#term.buffer.active.type !== 'normal') return;
    this.#term.write(this.#note);
    this.#note = null;
  }

  // end(text): the terminal window ends this session — the target it asked
  // for came back without the server's echo (frame-deploy.js): a red line,
  // the socket closed, the session ended server-side, no reconnect.
  end(text) {
    this.#closed = true;
    this.#term?.write(`\r\n\x1b[31m[${String(text).replace(/[\x00-\x1f\x7f]/g, '')}]\x1b[0m\r\n`);
    const id = this.getAttribute('session'), ws = this.#ws;
    this.#ws = null;
    if (ws) { ws.onclose = null; ws.close(); }
    if (id) fetch(`/ws/term?session=${encodeURIComponent(id)}`, { method: 'DELETE' }).catch(() => { });
  }

  #connect() {
    this.#opened = false;
    // Claim a new epoch. Any earlier socket (e.g. one the server just killed on
    // a base-image reset) is now stale: its onclose must not schedule a
    // reconnect, and its late frames must not be written to the term — otherwise
    // two sockets end up on one session and every byte (incl. keystroke echo)
    // is doubled.
    const gen = ++this.#gen;
    this.#at.dial = performance.now();
    // input frames are numbered per socket (the server counts what it receives)
    this.#seq = 0; this.#echoAck = false; this.#pred.reset(); this.#pred.setLocalFrameSent(0); this.#pred.setLateAck(0);
    clearInterval(this.#pingTimer); this.#pingTimer = null;
    this.#status();
    const src = this.getAttribute('src');
    this.#asked = ''; // a src terminal names no target; #dialTerm sets it
    const ws = src ? this.#dialSrc(src) : this.#dialTerm();
    if (!ws) return;
    ws.binaryType = 'arraybuffer';
    this.#ws = ws;

    ws.onopen = () => {
      if (gen !== this.#gen) { ws.close(); return; } // superseded before it opened
      if (!src) this.#retries = 0; // src: only once it stayed open (#closedSrc)
      this.#opened = true;
      this.#openedAt = performance.now();
      this.#failed = 0;
      this.#reattachFails = 0;
      const { cols, rows } = this.#term;
      ws.send(JSON.stringify({ op: 'resize', cols, rows }));
      this.#term.focus();
    };
    ws.onmessage = (m) => this.#onFrame(m, ws, gen, src);
    ws.onclose = (ev) => {
      if (this.#closed || gen !== this.#gen) return; // stale socket (superseded) → don't reconnect
      if (src) { this.#closedSrc(ev, gen); return; }
      const reattaching = !!this.getAttribute('session');
      // A reattach whose handshake never succeeded almost always means the
      // session is gone (xbind 404s an unknown id — e.g. a stale id restored
      // from a previous page, or after a daemon restart). After a couple of
      // tries, start a fresh session instead of retrying a dead id forever.
      if (reattaching && !this.#opened && ++this.#reattachFails >= 2) {
        this.#restart('previous session gone — starting fresh…');
        return;
      }
      // Otherwise reattach by session id with backoff (xbind keeps the PTY).
      if (!reattaching && !this.#opened) { this.#refusedStart(gen); return; } // a new session xbind refused: a limit (D320), the home (D255), or else
      if (reattaching && this.#retries < 8) {
        const wait = Math.min(500 * 2 ** this.#retries++, 10000);
        this.#term.write(`\r\n\x1b[90m[reconnecting…]\x1b[0m\r\n`);
        setTimeout(() => { if (!this.#closed && gen === this.#gen) this.#connect(); }, wait);
      } else {
        this.#term.write('\r\n\x1b[31m[disconnected]\x1b[0m\r\n');
      }
    };
  }

  // #homeRefused: a new session's handshake was refused, and the start said
  // its window asked which home it has (home="ask"): xbind refuses that
  // start when it finds no answer after all (409 needsHome, D255), which a
  // browser's WebSocket can't see. The window looks (bx-home-refused): it
  // asks again and calls retry, or calls fail where there is nothing to ask
  // (the refusal was something else). → false: no window took it.
  #homeRefused(gen) {
    const live = () => !this.#closed && gen === this.#gen;
    const retry = () => { if (live()) { this.#homeAsks++; this.#connect(); } };
    const fail = () => { if (live()) this.#term.write('\r\n\x1b[31m[disconnected]\x1b[0m\r\n'); };
    const ev = new CustomEvent('bx-home-refused', { bubbles: true, composed: true, cancelable: true, detail: { sure: false, retry, fail } });
    this.dispatchEvent(ev);
    if (!ev.defaultPrevented) return false;
    this.#term.write('\r\n\x1b[90m[not started: xbin asks again which home this session has]\x1b[0m\r\n');
    return true;
  }

  // #refusedStart: a new session's handshake was refused, and a browser's
  // WebSocket can't read why. A limit on open sessions (D320: which limit,
  // whose, what to do) is asked for first (GET /limits/sessions/mine?tile=)
  // and said; else a start whose window asked which home it has goes to the
  // window (#homeRefused); else it reads as before.
  #refusedStart(gen) {
    const live = () => !this.#closed && gen === this.#gen;
    const cwd = this.getAttribute('cwd') || '', tiles = (this.getAttribute('tiles') || '').split('\n').filter(Boolean);
    const ask = (u) => fetch(u, { credentials: 'same-origin' }).then((r) => (r.ok ? r.json() : null), () => null).catch(() => null);
    // (on several tiles, the one it can't have: the list of tiles says which)
    Promise.all([ask(refusalPath(cwd)), tiles.length ? ask(`/api/xbin/term/sessions/tiles?cwd=${encodeURIComponent(cwd)}`) : null])
      .then(([mine, list]) => {
        if (!live()) return;
        const why = (refusalOf(mine) || refusedTile(list, tiles)).replace(/[\x00-\x1f\x7f]/g, '');
        if (why) { this.#term.write(`\r\n\x1b[31m[not started: ${why}]\x1b[0m\r\n`); return; }
        if (this.getAttribute('home') === 'ask' && this.#homeAsks < 2 && this.#homeRefused(gen)) return;
        this.#term.write('\r\n\x1b[31m[disconnected]\x1b[0m\r\n');
      });
  }

  // #dialTerm opens xbind's /ws/term: a reattach by session id, or a new
  // session with the scope attributes.
  #dialTerm() {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    this.#asked = this.getAttribute('session') ? '' : this.getAttribute('deployment') || ''; // a reattach asks for nothing
    const q = this.getAttribute('session')
      ? `session=${encodeURIComponent(this.getAttribute('session'))}`
      : `cwd=${encodeURIComponent(this.getAttribute('cwd') || '')}` +
        (this.getAttribute('tiles') || '').split('\n').filter(Boolean).map((t) => `&tiles=${encodeURIComponent(t)}`).join('') +
        // net is sent only when chosen; absent = the server's default for this
        // tile (the org network on org-owned tiles, D54).
        (this.getAttribute('net') ? `&net=${encodeURIComponent(this.getAttribute('net'))}` : '') +
        `&gpu=${encodeURIComponent(this.getAttribute('gpu') || 'none')}` +
        // the target is sent only when chosen; absent = the server's default (D127p)
        (this.#asked ? `&deployment=${encodeURIComponent(this.#asked)}` : '') +
        `&api=${this.getAttribute('api') === '0' ? '0' : '1'}` +
        (this.getAttribute('vm') === '1' ? '&vm=1' : '') +
        // home="ask": the window asked its person which home first (D255) — a start with no answer is refused, never fresh unsaid
        (this.getAttribute('home') === 'ask' ? '&home=ask' : '') +
        // for: the agent session of the person's this shell runs a sign-in for — xbind gives it that session's home (D267)
        (this.getAttribute('for') ? `&for=${encodeURIComponent(this.getAttribute('for'))}` : '');
    return new WebSocket(`${proto}//${location.host}/ws/term?${q}`);
  }

  // #dialSrc opens src (or, with a session to go back to, where it
  // reattaches): a path on this host with the page's credential — the frame
  // token in a sandboxed tile (xbin.ws), the session cookie in chrome — any
  // other ws(s) URL as it is.
  #dialSrc(src) {
    const t = srcTarget(reattachSrc(src, this.getAttribute('session')), document.baseURI);
    try {
      if (!t) throw new Error(`not a terminal address: ${src}`);
      if (t.url) return new WebSocket(t.url);
      const x = globalThis.xbin;
      if (sandboxed() && x && x.ws) return x.ws(t.path);
      return new WebSocket(`${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}${t.path}`);
    } catch (e) {
      this.#term.write(`\r\n\x1b[31m[${e.message}]\x1b[0m\r\n`);
      return null;
    }
  }

  // #closedSrc: a src socket closed without an exit frame. A clean close ends
  // the terminal; a drop reconnects with backoff — to the same session where
  // src names its sessions — starting over only once a socket stayed open
  // LIVED ms. A handshake that never opened (refused: the page can't see
  // why, or unreachable) is retried once; a reattach that fails twice starts
  // a fresh session instead.
  #closedSrc(ev, gen) {
    const src = this.getAttribute('src');
    if (this.#opened && endedByClose(ev.code)) { this.#ended('connection closed'); return; }
    if (this.#opened && performance.now() - this.#openedAt >= LIVED) this.#retries = 0;
    const reattaching = !!this.getAttribute('session') && canReattach(src);
    if (!this.#opened) {
      if (reattaching && ++this.#reattachFails >= 2) { this.#restart('previous session gone — starting fresh…'); return; }
      if (!reattaching && ++this.#failed >= 2) {
        this.#term.write('\r\n\x1b[31m[could not open the terminal — refused, or out of reach]\x1b[0m\r\n');
        return;
      }
    }
    if (this.#retries >= RETRIES) { this.#term.write('\r\n\x1b[31m[disconnected]\x1b[0m\r\n'); return; }
    const wait = backoff(this.#retries++);
    if (this.#opened) this.#term.write(`\r\n\x1b[90m[reconnecting…]\x1b[0m\r\n`);
    setTimeout(() => { if (!this.#closed && gen === this.#gen) this.#connect(); }, wait);
  }

  // #ended: the session is over (an exit frame, a clean close) — say so, and
  // let the host decide (bx-exit).
  #ended(words, detail = {}) {
    this.#closed = true;
    clearInterval(this.#pingTimer);
    if (this.getAttribute('src')) this.#term.write(`\r\n\x1b[90m[${words}]\x1b[0m\r\n`);
    this.dispatchEvent(new CustomEvent('bx-exit', { bubbles: true, detail }));
  }

  // #onFrame handles one message from the server (either wire flavour).
  #onFrame(m, ws, gen, src) {
    if (gen !== this.#gen) { ws.close(); return; } // a stale socket must not drive the term
    if (typeof m.data === 'string') {
      let ctl; try { ctl = JSON.parse(m.data); } catch { return; }
      if (ctl.op === 'session') {
        this.#at.session = performance.now();
        this.setAttribute('session', ctl.id);
        // a one-shot command to run on first connect (e.g. a sign-in), typed
        // into the pty so its output (a clickable URL) is right there
        if (!this.#ranInit) {
          const run = this.getAttribute('run');
          // binary, as typed input is: a text frame is control JSON, and
          // anything else in one is dropped (internal/termwire)
          if (run) { this.#ranInit = true; this.#at.ran = performance.now(); try { this.#ws?.send(enc.encode(run + '\n')); } catch { } }
        }
        if (ctl.net) { this.#serverNet = ctl.net; this.setAttribute('net', ctl.net); }
        this.#serverDep = ctl.deployment || '';
        this.#serverApi = typeof ctl.api === 'boolean' ? (ctl.api ? '1' : '0') : null;
        // A clamp note ("host networking is admin-only — using the org
        // network"), the session's own target note ("this terminal calls
        // apps/crm+dev") and a partitioned tile's partition note are worth
        // one gray line each, once per session; the pickers show the rest.
        if ((ctl.netNote || ctl.targetNote || ctl.partitionNote) && ctl.id !== this.#notedSession) {
          this.#notedSession = ctl.id;
          for (const n of [ctl.netNote, ctl.targetNote, ctl.partitionNote]) if (n) this.#term.write(`\r\n\x1b[90m[${n}]\x1b[0m\r\n`);
        }
        this.dispatchEvent(new CustomEvent('bx-session', {
          detail: { id: ctl.id, net: ctl.net, scopes: ctl.scopes, label: ctl.label, netNote: ctl.netNote, baseOutdated: !!ctl.baseOutdated, vm: !!ctl.vm,
            deployment: this.#serverDep, asked: this.#asked, ...(this.#serverApi ? { api: ctl.api } : {}), ...(ctl.partition ? { partition: ctl.partition } : {}) },
          bubbles: true }));
        // this xbind acks input and answers pings: measure the link, keep measuring
        this.#echoAck = !!ctl.echoAck;
        this.#status();
        if (this.#echoAck) {
          this.#ping();
          this.#pingTimer = setInterval(() => { if (document.visibilityState === 'visible') this.#ping(); }, 5000);
        }
      } else if (ctl.op === 'ack') {
        if (typeof ctl.n === 'number') this.#onAck(ctl.n);
      } else if (ctl.op === 'pong') {
        this.#onPong(ctl.t);
      } else if (ctl.op === 'exit') {
        // Shell exited — the session is gone server-side. Let the host close
        // this terminal (its tab/window), like a real terminal emulator; a
        // src terminal says how it ended (its host may keep it open).
        if (src) { this.#ended(exitWords(ctl), { code: ctl.code ?? null, signal: ctl.signal || '' }); return; }
        this.#closed = true;
        this.dispatchEvent(new CustomEvent('bx-exit', { bubbles: true }));
      }
      return;
    }
    this.#term.write(new Uint8Array(m.data));
  }

  // testApi: stable names for the UI harness (hack/ui-harness), which may not
  // touch private state. Reads and writes existing state; nothing here is
  // used by the element itself.
  testApi() {
    const t = this;
    return {
      get rtt() { return t.#srtt; },
      get echoAck() { return t.#echoAck; },
      get mode() { return t.#pred.mode; },
      setPredict: (m) => t.#setPredict(m),
      get predicting() { return t.#pred.shown(); },
      get pending() { return t.#pred.pending(); },
      get overlay() { return t.#overlay; },
      get cursorHidden() { return t.#pred.cursorHidden; },
      get anchor() { return t.#pred.anchor; },
      get cursor() { const b = t.#term?.buffer.active; return b ? { row: b.cursorY, col: b.cursorX } : null; },
      screenLine: (row) => { const b = t.#term?.buffer.active; return b?.getLine(b.baseY + row)?.translateToString(true) ?? ''; },
      // the whole buffer (scrollback too) as text, a line per logical line
      // (a row the terminal wrapped joins the one before); the grid; the socket's state
      text: () => {
        const b = t.#term?.buffer.active, out = [];
        for (let i = 0; b && i < b.length; i++) {
          const l = b.getLine(i);
          if (l?.isWrapped && out.length) out[out.length - 1] += l.translateToString(true);
          else out.push(l?.translateToString(true) ?? '');
        }
        return out.join('\n');
      },
      get size() { return t.#term ? { cols: t.#term.cols, rows: t.#term.rows } : null; },
      // when it dialled, its socket opened, its session frame came and a run was typed (performance.now(), 0: not yet) — a pass says them when it fails
      get timing() { return { dial: t.#at.dial, open: t.#openedAt, sessionFrame: t.#at.session, ran: t.#at.ran, now: performance.now(), opened: t.#opened, id: t.getAttribute('session') || '', run: t.getAttribute('run') || '' }; },
      get open() { return t.#ws?.readyState === WebSocket.OPEN; },
      // hold acks (the newest is applied on release): a local PTY echoes
      // within a millisecond, so this is how a pass sees a prediction pending
      holdAcks(on) {
        if (on) { t.#hold ??= { n: null }; return; }
        const n = t.#hold?.n; t.#hold = null;
        if (n != null) t.#applyAck(n);
      },
      ping: () => t.#ping(),
      // links (term-links.js): the joined URLs on screen row `row`, a cell's
      // centre in client pixels (a pass hovers and clicks it), the OSC 8 handler
      links: (row) => { const b = t.#term?.buffer.active; return b ? joinedLinksAt((j) => rowOf(t.#term, j), t.#term.cols, b.baseY + row) : []; },
      cellPoint: (row, col) => { const r = t.#term?.element?.querySelector('.xterm-screen')?.getBoundingClientRect(); return r ? { x: r.left + (col + 0.5) * r.width / t.#term.cols, y: r.top + (row + 0.5) * r.height / t.#term.rows } : null; },
      get linkHandler() { return !!t.#term?.options.linkHandler; },
      // the look in force (D184): the palette's name ('default': the
      // workspace's, from the --bx-term-* tokens), xterm's theme, face and size
      get look() { const o = t.#term?.options; return o ? { name: savedTheme(), theme: { ...o.theme }, fontFamily: o.fontFamily, fontSize: o.fontSize } : null; },
    };
  }
}

customElements.define('bx-terminal', BxTerminal);
