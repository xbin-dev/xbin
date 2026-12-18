/**
 * agent-signin.js — <bx-agent-signin>, xbin's one sign-in for coding
 * agents (D178, D230; docs/agent-signins.md). Three faces of one element:
 *
 *   the card (default) — where a coding agent says it is signed out, on a
 *     card that needs a sign-in, in a launcher. "Sign in" runs the guided
 *     sign-in xbind hosts (POST /api/xbin/agent/signins/guided): a link to
 *     open, the code the page shows, Finish — and the sign-in is saved with
 *     xbind, named, the default, used for your sessions on every tile where
 *     that is safe. Beside it: paste a key instead, and "sign in on this
 *     tile only" — the CLI's own sign-in in a terminal session of its own
 *     on the tile (D178: its login stays in your $HOME there), which is
 *     also what the card does where nothing can be saved.
 *   the list (view="manage") — your saved sign-ins per coding agent: what
 *     each is, when it was used, rename, make default, remove, add one;
 *     for workspace admins the switch and who has sign-ins. With `bare`,
 *     without its own heading: the settings window's Sign-ins (D341).
 *   a button (view="button") — "Sign-ins…", which opens the list.
 *   a name (view="name", sid) — one saved sign-in's label, inline: how
 *     the chrome names the sign-in on an approval, from your own list.
 *   the trust card (view="trust", harness, component) — "I trust this
 *     tile's source": on a tile whose source isn't only yours, your saved
 *     sign-in waits for your answer. Whose tile it is and who can change
 *     it (xbind's words), what trusting means, and two choices of equal
 *     weight; "Trust this tile" answers only your own click, a moment after
 *     it appears, never Enter. Events bx-signin-trusted {trust},
 *     bx-signin-declined {tile}. It draws nothing where nothing is asked.
 *
 * No secret is ever shown: the guided sign-in's token never leaves xbind,
 * and a pasted key goes from its field into one request.
 *
 * Properties: harness (the coding agent's id), provider (its name),
 * component (the tile — for "this tile only" and for whether a saved
 * sign-in would be used there), spec (the provider's D178 `signin`, for
 * the tile's own flow), view, session (the agent session the card signs in
 * for: the tile's own sign-in runs in that session's home, D267) and
 * device (the status's login.device: the session's adapter can run its
 * device-code sign-in — Codex's "Sign in with ChatGPT", offered first; the
 * page and the code come in xbind's answer to this person alone and are
 * drawn from nothing else: agent-signin-device.js), by-agent (the person's
 * workspace agent started it: a saved sign-in goes
 * in only by the person's act here — "Use my … sign-in in this session",
 * or "Sign in and use it in this session", armed like Allow). Events,
 * bubbling and composed: bx-signin-done {saved?} — signed in; `saved` is
 * the sign-in xbind keeps, absent after the tile's own flow; bx-signin-use
 * {signin, name} — the person chose that saved sign-in for this session
 * (by-agent; trusted first where the tile asks); bx-signin-terminal
 * {fallback} — the person asked for a terminal; bx-signins-changed — the
 * list changed.
 */
import { LitElement, html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { SigninReader, typedLine, cleanCode } from '/vendor/signin-scan.js';
import { SIGNIN_PURPOSE } from '/vendor/term-sessions.js';
import { signinsApi, harnessOf, whyNot, nextStep, trustWords, ACCESS_TOKEN_WHO } from '/vendor/agent-signins.js';
import { ArmedButtons } from '/vendor/agent-armed.js';
import { signinCss, manageView, manageInit } from '/vendor/agent-signin-list.js';
import { deviceApi, deviceBox, DEVICE } from '/vendor/agent-signin-device.js';

const enc = new TextEncoder();
const COLS = 1000; // the CLI's terminal: wide enough that no URL wraps
const REATTACH = 3; // a dropped socket reattaches this many times

export class BxAgentSignin extends LitElement {
  static properties = {
    spec: { attribute: false },
    device: { attribute: false }, // the session's device-code sign-in (the status's login.device: Codex's "Sign in with ChatGPT")
    provider: { type: String },
    harness: { type: String },
    component: { type: String },
    view: { type: String, reflect: true }, // '' (the card) | manage | button | name (one sign-in's label, by sid) | trust ("I trust this tile's source")
    bare: { type: Boolean, reflect: true }, // the list without its own heading: a section of the settings window (D341)
    homeNote: { type: String, attribute: 'home-note' }, // said before a sign-in on this tile that writes to the session's home (homeLoginNote, D255)
    session: { type: String }, // the agent session this card signs in for: the tile's own sign-in takes its home (/ws/term?for=)
    byAgent: { type: Boolean, attribute: 'by-agent' }, // its person's workspace agent started that session (D267)
    _use: { state: true }, // a saved sign-in's id chosen for this session that waits for the trust card's answer
    _trusting: { state: true }, // the trust card: '' | 'busy' | an error's words
    _trustAll: { state: true }, // …everyone who can change the tile is shown (more than three: before it can be trusted)
    sid: { type: String },
    // idle → starting → waiting (the link is up) → checking (a code sent) →
    // done | failed | ended | old (no link: an old CLI) | error; paste: the key's form
    _phase: { state: true },
    _how: { state: true }, // which sign-in runs: 'saved' (xbind's) | 'tile' (the CLI's own, D178)
    _st: { state: true }, // what the CLI said: the tile flow's scan, or the saved flow's {url, code}
    _msg: { state: true },
    _copied: { state: true },
    _data: { state: true }, // GET /agent/signins (null until it answered; false when it can't be had)
    _saved: { state: true }, // the sign-in a flow just saved
    _m: { state: true }, // the list's own state (agent-signin-list.js)
    _open: { state: true }, // the list is open over the card or the button
  };

  static styles = signinCss;

  constructor() {
    super();
    this._phase = 'idle';
    this._how = '';
    this._st = null;
    this._msg = '';
    this._copied = false;
    this._data = null;
    this._saved = null;
    this._m = manageInit();
    this._open = false;
    this._ws = null;
    this._id = '';
    this._flow = '';
    this.api = signinsApi();
    this._trusting = '';
    this._trustAll = false;
    this._use = '';
    this._armed = new ArmedButtons(this); // "Trust this tile", "Use my … sign-in in this session": the person's deliberate click, never Enter
  }

  connectedCallback() {
    super.connectedCallback();
    if (this.view !== 'button') this.reload(); // a button reads when it is opened
    if (!this.view && this.device && this.session) this._devicePickUp(); // a device sign-in of theirs under way (a reload)
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._stop(true); // (a device sign-in goes on: the session opens on it, or the card picks it up again)
    this._dialogKeys(false);
  }

  updated(changed) {
    if (changed.has('component') && changed.get('component') !== undefined) this.reload();
    // the code field takes the focus once the link is up: paste, Enter
    if (changed.has('_phase') && this._phase === 'waiting' && this._st?.code) this.renderRoot?.querySelector('input.code')?.focus();
    if (changed.has('_phase') && this._phase === 'paste') this.renderRoot?.querySelector('input.secret')?.focus();
    if (changed.has('_open')) this._dialogKeys(this._open);
  }

  /** openList(adding): the list over the page — with the add form of that coding agent open (D361's menu: Add a sign-in…, Sign-ins…). */
  async openList(adding = '') {
    this._open = true;
    await this.reload();
    if (adding) this._m = { ...this._m, adding };
  }

  /** reload(): read the saved sign-ins again (and a flow of yours under way). */
  async reload() {
    try {
      this._data = await this.api.list(this.component || '');
    } catch (e) {
      this._data = false; // an older xbind, or no store: the tile's own flow is all there is
      return;
    }
    const mine = (this._data.flows || []).find((f) => f.harness === this.harness);
    if (mine && this._phase === 'idle' && !this.view) { // a flow of yours is still open (a reload): pick it up
      this._how = 'saved';
      this._flow = mine.id;
      this._st = { url: mine.url, code: mine.paste };
      this._phase = 'waiting';
    }
  }

  get _harness() { return this._data ? harnessOf(this._data, this.harness) : null; }

  // can a sign-in be saved for this coding agent at all?
  get _canSave() { return !!this._harness && !whyNot(this._data); }

  // would a session on this tile get it (the rule's answer; null: not asked)
  get _here() { return this._harness?.here || null; }

  // ---- the saved sign-in: xbind runs the CLI ----

  /** startSaved(name?): start xbind's guided sign-in (or pick up yours). */
  async startSaved(name) {
    this._stop();
    this._how = 'saved';
    this._phase = 'starting';
    this._msg = '';
    this._copied = false;
    this._st = null;
    this._saved = null;
    try {
      // a default its coding agent refused, or one expired: the new one takes its place as the default (D267)
      const { flow } = await this.api.guided(this.harness, name || '', !!this._stale);
      if (this._phase !== 'starting' || this._how !== 'saved') { this.api.cancel(flow.id).catch(() => { }); return; }
      this._flow = flow.id;
      this._st = { url: flow.url, code: flow.paste };
      this._phase = 'waiting';
    } catch (e) { this._fail(e); }
  }

  _fail(e) {
    this._flow = '';
    this._phase = 'failed';
    this._msg = [e.message || String(e), nextStep(e)].filter(Boolean).join(' ');
  }

  async _finishSaved(code) {
    this._phase = 'checking';
    this._msg = '';
    try {
      const { signin } = await this.api.code(this._flow, code);
      this._done(signin);
    } catch (e) {
      if (e.status === 409 && this._flow) { // malformed: the CLI asks again
        this._phase = 'waiting';
        this._msg = 'That is not the whole code: copy it again from the sign-in page.';
        return;
      }
      this._fail(e);
    }
  }

  _done(signin) {
    this._flow = '';
    this._saved = signin || null;
    this._phase = 'done';
    const r = this.reload();
    this.dispatchEvent(new CustomEvent('bx-signin-done', { detail: { saved: signin || null, here: this._here }, bubbles: true, composed: true }));
    this.dispatchEvent(new CustomEvent('bx-signins-changed', { bubbles: true, composed: true }));
    if (signin && this.byAgent) r.then(() => this._useSaved(signin)); // "Sign in and use it in this session": the person's act, carried on
  }

  // ---- a session the person's workspace agent started (D267): a saved sign-in goes in by their act here ----

  // the saved default that would serve: not expired, not refused by its coding agent (null: none)
  get _usable() {
    const sg = (this._harness?.signins || []).find((x) => x.default);
    return sg && !sg.refusedAt && !(sg.expiresAt && sg.expiresAt < Date.now()) ? sg : null;
  }

  // the default that can't serve any more (refused, expired): a new one replaces it as the default
  get _stale() {
    const sg = (this._harness?.signins || []).find((x) => x.default);
    return sg && (sg.refusedAt || (sg.expiresAt && sg.expiresAt < Date.now())) ? sg : null;
  }

  // may a saved sign-in go into a session of the person's on this tile at all — now, or once they trust it
  get _mayUse() { const h = this._here; return !h || h.inject || !!(h.trust && h.trust.allowed); }

  _useClick(e, sg) { if (this._armed.may(e)) this._useSaved(sg); }

  _signInUse(e) { if (this._armed.may(e)) this.startSaved(); }

  // this saved sign-in, for this session: where the tile asks for the person's trust, the trust card first
  _useSaved(sg) {
    const h = this._here;
    if (h && !h.inject && h.trust && h.trust.allowed) { this._use = sg.id; this._useName = sg.name; return; }
    if (h && !h.inject) { this._phase = 'failed'; this._how = 'saved'; this._msg = `Your saved sign-in ${sg.name} can't go into this session: ${h.why}.`; return; }
    this._use = '';
    this.dispatchEvent(new CustomEvent('bx-signin-use', { detail: { signin: sg.id, name: sg.name }, bubbles: true, composed: true }));
  }

  // ---- paste a key ----

  _pasteForm() { this._stop(); this._how = 'saved'; this._phase = 'paste'; this._msg = ''; }

  async _paste(e) {
    e?.preventDefault();
    const f = this.renderRoot?.querySelector('form.paste');
    const secret = (f?.querySelector('input.secret')?.value || '').trim();
    const name = (f?.querySelector('input.name')?.value || '').trim();
    if (!secret) { this._msg = 'Paste the key or token first.'; return; }
    this._phase = 'checking';
    this._msg = '';
    try {
      const { signin } = await this.api.paste(this.harness, secret, name, false);
      this._done(signin);
    } catch (err) {
      this._phase = 'paste';
      this._msg = [err.message, nextStep(err)].filter(Boolean).join(' ');
    }
  }

  // ---- the tile's own sign-in (D178): the CLI in a terminal session of its own ----

  /** start(): the tile's own sign-in — a fresh session, a fresh sign-in. */
  start() {
    this._stop();
    this._how = 'tile';
    this._reader = new SigninReader(this.spec || {});
    this._st = this._reader.state;
    this._phase = 'starting';
    this._msg = '';
    this._copied = false;
    this._id = '';
    this._exited = false;
    this._typed = false;
    this._tries = 0;
    this._sentAt = -1; // the invalid-code count when a code was sent
    this._dial('');
  }

  _dial(session) {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    // (for: the agent session it signs in for — its login lands in the home that session mounts, D267)
    const q = session ? `session=${encodeURIComponent(session)}` : `cwd=${encodeURIComponent(this.component || '')}&gpu=none&api=0&purpose=${SIGNIN_PURPOSE}${this.session ? `&for=${encodeURIComponent(this.session)}` : ''}`;
    let ws;
    try { ws = new WebSocket(`${proto}//${location.host}/ws/term?${q}`); } catch (e) { this._over(String(e.message || e)); return; }
    ws.binaryType = 'arraybuffer';
    this._ws = ws;
    let opened = false;
    ws.onopen = () => { opened = true; ws.send(JSON.stringify({ op: 'resize', cols: COLS, rows: 40 })); };
    ws.onmessage = (m) => { if (ws === this._ws) this._frame(m, ws); };
    ws.onclose = () => {
      if (ws !== this._ws) return;
      this._ws = null;
      if (this._exited) return;
      // a drop: the session lives on — reattach, and its scrollback replays
      if (this._id && opened && this._tries < REATTACH) {
        this._tries++;
        setTimeout(() => { if (this.isConnected && !this._ws && !this._exited && this._phase !== 'idle') { this._reader.reset(); this._dial(this._id); } }, 400 * this._tries);
        return;
      }
      this._over(opened ? 'The sign-in lost its terminal.' : 'Could not open a terminal on this tile for the sign-in.');
    };
  }

  _frame(m, ws) {
    if (typeof m.data !== 'string') { this._read(new Uint8Array(m.data)); return; }
    let ctl;
    try { ctl = JSON.parse(m.data); } catch { return; }
    if (ctl.op === 'session' && ctl.id) {
      if (!this._id) this._id = ctl.id;
      if (!this._typed) { this._typed = true; ws.send(enc.encode(typedLine(this.spec))); }
    } else if (ctl.op === 'exit') {
      this._exited = true;
      this._over('');
    }
  }

  _read(bytes) {
    const st = this._reader.push(bytes);
    this._st = st;
    if (st.done) {
      if (this._phase !== 'done') {
        this._phase = 'done';
        this.dispatchEvent(new CustomEvent('bx-signin-done', { detail: { saved: null }, bubbles: true, composed: true }));
      }
      return;
    }
    if (st.failed) { this._phase = 'failed'; this._msg = st.failed; return; }
    if (this._phase === 'checking' && st.invalid > this._sentAt) {
      this._phase = 'waiting';
      this._msg = 'That is not the whole code: copy it again from the sign-in page.';
    }
    // a link from the text shows once the CLI asks for the code (all of it is out then)
    if (this._phase === 'starting' && st.url && (st.link || st.code)) this._phase = 'waiting';
  }

  // the CLI is gone (an exit frame) or out of reach (why)
  _over(why) {
    const st = this._st || {};
    if (this._phase === 'done' || st.done) this._phase = 'done';
    else if (st.failed) { this._phase = 'failed'; this._msg = st.failed; }
    else if (why) { this._phase = 'error'; this._msg = why; }
    else if (!st.url) { this._phase = 'old'; this._msg = st.last || ''; }
    else { this._phase = 'ended'; this._msg = st.last || ''; }
    const ws = this._ws;
    this._ws = null;
    if (ws) { ws.onclose = null; ws.close(); }
  }

  // stop: whatever runs ends — the socket and its session (unless the CLI
  // is ending it), xbind's flow
  _stop(keepDevice = false) {
    const ws = this._ws, id = this._id, flow = this._flow;
    this._ws = null;
    this._flow = '';
    this._id = '';
    if (ws) { ws.onclose = null; ws.close(); }
    if (id && !this._exited && this._phase !== 'done') fetch(`/ws/term?session=${encodeURIComponent(id)}`, { method: 'DELETE' }).catch(() => { });
    if (flow && this._phase !== 'done') this.api.cancel(flow).catch(() => { });
    clearTimeout(this._devPoll);
    if (!keepDevice && this._dev && this._how === 'device' && (this._phase === 'starting' || this._phase === 'waiting')) this._dev.cancel().catch(() => { });
    this._dev = null;
    this._exited = true;
  }

  _cancel() { this._stop(); this._phase = 'idle'; this._msg = ''; }

  // ---- the session's device-code sign-in (Codex: "Sign in with ChatGPT") ----

  async _startDevice() {
    this._stop();
    this._exited = false;
    this._how = 'device';
    this._phase = 'starting';
    this._msg = '';
    this._copied = false;
    this._st = null;
    this._dev = deviceApi(this.session);
    try { this._deviceState(await this._dev.start()); } catch (e) { this._phase = 'failed'; this._msg = DEVICE.failed(e.message); }
  }

  async _devicePickUp() {
    try {
      const st = await deviceApi(this.session).state();
      if (st.state === 'waiting' && st.device && this._phase === 'idle') { this._how = 'device'; this._dev = deviceApi(this.session); this._deviceState(st); }
    } catch { /* an older xbind, or none: nothing to pick up */ }
  }

  // xbind's answer: waiting (the code shown, read again every 2 s until it ends), done, failed
  _deviceState(st) {
    if (this._how !== 'device') return;
    clearTimeout(this._devPoll);
    if (st.state === 'waiting') {
      if (st.device) this._st = { ...st.device };
      this._phase = this._st ? 'waiting' : 'starting';
      this._devPoll = setTimeout(() => this._dev?.state().then((s) => this._deviceState(s), () => this._deviceState(st)), 2000);
    } else if (st.state === 'done') {
      this._st = null;
      this._phase = 'done';
      this.dispatchEvent(new CustomEvent('bx-signin-done', { detail: { saved: null, device: true }, bubbles: true, composed: true }));
    } else {
      this._st = null;
      this._phase = 'failed';
      this._msg = st.state === 'failed' ? (st.refused && this.device?.enable ? this.device.enable : DEVICE.failed(st.error)) : DEVICE.cancelled;
    }
  }

  async _copyCode(code) {
    try { await navigator.clipboard.writeText(code); this._copied = 'code'; } catch { this._msg = 'Copying was refused here: select the code and copy it with the keyboard.'; }
  }

  _finish(e) {
    e?.preventDefault();
    const input = this.renderRoot?.querySelector('input.code');
    const code = cleanCode(input?.value);
    if (!code) return;
    if (this._how === 'saved') { if (this._flow) { input.value = ''; this._finishSaved(code); } return; }
    if (!this._ws || this._ws.readyState !== WebSocket.OPEN) return;
    this._sentAt = this._st.invalid;
    this._ws.send(enc.encode(code + '\r'));
    input.value = '';
    this._phase = 'checking';
    this._msg = '';
  }

  async _copy() {
    const url = this._st?.url;
    if (!url) return;
    try { await navigator.clipboard.writeText(url); this._copied = true; } catch {
      const el = this.renderRoot?.querySelector('input.url');
      el?.focus(); el?.select(); // the link, selected: copy it by hand
      this._msg = 'Copying was refused here: the link is selected, copy it with the keyboard.';
    }
  }

  // today's way: a shell tab that runs the login (the fallback for an old CLI)
  _terminal(fallback) {
    this._stop();
    this._phase = 'idle';
    this.dispatchEvent(new CustomEvent('bx-signin-terminal', { detail: { fallback: !!fallback }, bubbles: true, composed: true }));
  }

  // the card's main button: xbind's sign-in where one can be saved and
  // would be used on this tile, else the tile's own, else a pasted key
  get _primary() {
    if (this.device && this.session) return 'device'; // the session's own sign-in, one click: what the person most likely wants
    const guided = this._canSave && this._harness?.guided;
    if (guided && (!this._here || this._here.inject || (this._here.trust && this._here.trust.allowed))) return 'saved';
    if (this.spec) return 'tile';
    if (guided) return 'saved';
    return this._canSave ? 'paste' : '';
  }

  _go() { if (this._primary === 'device') this._startDevice(); else if (this._primary === 'saved') this.startSaved(); else if (this._primary === 'tile') this.start(); else if (this._primary === 'paste') this._pasteForm(); }

  _status() {
    const name = this.provider || this._harness?.name || 'the agent', m = this._msg;
    switch (this._phase) {
      case 'idle': return ['', `Not signed in to ${name}.`];
      case 'starting': return ['', DEVICE.starting(name)];
      case 'waiting': return [m ? 'bad' : '', m || (this._how === 'device' ? DEVICE.waiting : 'Open the sign-in page and sign in there, then paste the code it shows and press Finish.')];
      case 'paste': return [m ? 'bad' : '', m || `Paste ${this._keyWords()}. It is sealed with the workspace vault and never shown again.`];
      case 'checking': return ['', this._how === 'saved' && !this._flow ? 'Saving…' : 'Checking the code…'];
      case 'done': return ['ok', this._saved ? `Saved as ${this._saved.name}. ${this._usedWords()}` : this._how === 'device' ? DEVICE.done(name) : `Signed in to ${name}.`];
      case 'failed': return ['bad', this._how === 'saved' || this._how === 'device' ? m : `The sign-in failed: ${m}`];
      case 'ended': return ['bad', `The sign-in ended before it finished${m ? `: ${m}` : '.'}`];
      case 'old': return ['bad', `This ${name} can't sign in here without a terminal${m ? ` (${m})` : ''}.`];
      default: return ['bad', m || 'The sign-in could not start.'];
    }
  }

  _keyWords() {
    const labels = (this._harness?.keys || []).map((k) => k.label);
    return labels.length ? `your ${labels.join(', or ')}` : 'the key';
  }

  // where a saved sign-in is used, in one sentence — and whether here
  _usedWords() {
    const here = this._here;
    if (this.byAgent && this._mayUse) return here && !here.inject ? '' : 'It goes into this session now.';
    if (here && here.trust && here.trust.allowed) return "xbin asks whether you trust this tile's source before it is used here.";
    if (here && !here.inject) return `It isn't used on this tile: ${here.why}.`;
    return "xbind uses it for your coding agents — on a tile that isn't only yours, once you trust it.";
  }

  // the line under the status while idle: what the main button will do, or
  // why nothing can be saved
  _hint() {
    if (this._primary === 'device') return DEVICE.where(this.provider || this._harness?.name || 'The agent');
    if (!this._data || !this._harness) return '';
    const not = whyNot(this._data);
    if (not) return not;
    const here = this._here, stale = this._stale;
    const was = stale ? (stale.refusedAt ? `${this.provider || this._harness.name} refused your saved sign-in ${stale.name} when a session last used it: sign in again — the new one becomes your default. ` : `Your saved sign-in ${stale.name} expired: sign in again. `) : '';
    if (this.session && this._mayUse && (this.byAgent || this._usable)) return `${was}${here && here.trust && !here.inject ? "On this tile xbin asks first whether you trust its source." : ''}`.trim();
    if (here && here.trust && here.trust.allowed) return "A sign-in saved with xbind is used on this tile once you trust its source — xbin asks after you sign in.";
    if (here && !here.inject) return `A sign-in saved with xbind isn't used on this tile: ${here.why}.`;
    if (this._primary === 'saved') return `xbind keeps the sign-in sealed and uses it for your coding agents — on a tile that isn't only yours, once you trust it.${this._data.unisolated ? ' This workspace runs without sandboxes (a development workspace): everything it runs could read it.' : ''}`;
    return '';
  }

  _card() {
    const p = this._phase, st = this._st || {}, name = this.provider || this._harness?.name || 'the agent';
    const live = p === 'waiting' || (p === 'checking' && (this._how === 'tile' || !!this._flow));
    const pasting = p === 'paste' || (p === 'checking' && this._how === 'saved' && !this._flow);
    const [cls, line] = this._status();
    const primary = this._primary, hint = p === 'idle' ? this._hint() : '';
    const guided = this._canSave && this._harness?.guided;
    const canPaste = this._canSave && (this._harness?.keys || []).length > 0;
    const retry = () => (this._how === 'device' ? this._startDevice() : this._how === 'saved' ? this.startSaved() : this.start());
    const label = primary === 'device' ? this.device.label || 'Sign in' : primary === 'tile' && this._canSave ? 'Sign in on this tile' : primary === 'paste' ? 'Paste a key' : 'Sign in';
    // a session this card signs in for (D267): a usable saved sign-in is offered first — never a new one minted beside
    // it ("Sign in again instead" is the secondary path); on one the person's workspace agent started, signing in here
    // puts it in too. Their act here, armed like Allow
    const mine = !!this.session && this._canSave && this._mayUse, use = mine ? this._usable : null;
    return html`<div class="box" data-phase=${p} data-how=${this._how} data-by-agent=${this.byAgent ? 'true' : nothing}>
      <div class="row">
        <span class="msg">${p === 'done' ? nothing : html`<bx-icon name="warning"></bx-icon>`}<b>Sign in to ${name}</b></span>
        ${p === 'idle' && use ? html`<button class="go use" data-armed=${`use|${use.id}`} aria-disabled="true" @click=${(e) => this._useClick(e, use)} @keydown=${this._armed.key}>Use my ${use.name} sign-in in this session</button>`
          : p === 'idle' && mine && this.byAgent && guided ? html`<button class="go start" data-armed="signin-use" aria-disabled="true" @click=${(e) => this._signInUse(e)} @keydown=${this._armed.key}>Sign in and use it in this session</button>`
          : p === 'idle' && primary ? html`<button class="go start" @click=${() => this._go()}>${label}</button>` : nothing}
        ${p === 'failed' || p === 'ended' || p === 'error' ? html`<button class="go retry" @click=${retry}>Try again</button>` : nothing}
        ${p === 'old' ? html`<button class="go fallback" @click=${() => this._terminal(true)}>Sign in in a terminal</button>` : nothing}
      </div>
      ${live && this._how === 'device' ? deviceBox(this) : live ? html`
        <div class="row">
          <a class="go open" href=${st.url} target="_blank" rel="noopener noreferrer">Open sign-in page<bx-icon name="popout"></bx-icon></a>
          <button class="copy" @click=${() => this._copy()}><bx-icon name=${this._copied ? 'check' : 'copy'}></bx-icon>${this._copied ? 'Copied' : 'Copy link'}</button>
          <input class="url" readonly aria-label="the sign-in link" .value=${st.url} @focus=${(e) => e.target.select()}>
        </div>
        <div class="row"><form @submit=${(e) => this._finish(e)}>
          <input class="code" autocomplete="off" spellcheck="false" aria-label="the code from the sign-in page"
            placeholder=${st.code ? 'Paste the code the page shows' : 'Waiting for the CLI to ask for the code…'} ?disabled=${!st.code || p === 'checking'}
            @keydown=${(e) => { if (e.key === 'Escape') { e.stopPropagation(); this._cancel(); } }}>
          <button class="finish" type="submit" ?disabled=${!st.code || p === 'checking'}>Finish</button>
        </form></div>` : nothing}
      ${pasting ? html`
        <form class="paste" @submit=${(e) => this._paste(e)} @keydown=${(e) => { if (e.key === 'Escape') { e.stopPropagation(); this._cancel(); } }}>
          <div class="row">
            <input class="secret" type="password" autocomplete="off" spellcheck="false" aria-label=${this._keyWords()} placeholder="Paste the key or token" ?disabled=${p === 'checking'}>
          </div>
          <div class="row">
            <input class="name" autocomplete="off" maxlength="40" aria-label="a name for this sign-in" placeholder="Name it (optional), e.g. Work" ?disabled=${p === 'checking'}>
            <button class="go save" type="submit" ?disabled=${p === 'checking'}>Save</button>
          </div>
          ${(this._harness?.keys || []).some((k) => k.kind === 'access-token') ? html`<div class="hint" data-access-token>${ACCESS_TOKEN_WHO}</div>` : nothing}
        </form>` : nothing}
      ${this.byAgent && p !== 'done' ? html`<div class="hint" data-agent-started>Your workspace agent started this session and reads what it prints: a sign-in goes into it only when you choose it here. A brief you approved for it that it couldn't take signed out is sent once it is signed in.</div>` : nothing}
      <div class="status ${cls}" role="status">${cls === 'ok' ? html`<bx-icon name="ok"></bx-icon>` : cls === 'bad' ? html`<bx-icon name="error"></bx-icon>` : nothing}${line}</div>
      ${this.homeNote && p !== 'done' && (this._how === 'tile' || (p === 'idle' && primary === 'tile')) ? html`<div class="hint" data-home-login>${this.homeNote}</div>` : nothing}
      ${hint ? html`<div class="hint">${hint}</div>` : nothing}
      ${p === 'done' && this._saved && this._here && !this._here.inject && this.spec ? html`<div class="row"><button class="go tile-now" @click=${() => this.start()}>Sign in on this tile</button></div>` : nothing}
      ${p === 'done' ? nothing : html`<div class="row links">
        ${p === 'idle' && primary === 'tile' && guided ? html`<button class="link save-other" @click=${() => this.startSaved()}>Save a sign-in for my other tiles</button>` : nothing}
        ${p === 'idle' && use && guided ? html`<button class="link save-other" @click=${() => this.startSaved()}>Sign in again instead</button>` : nothing}
        ${p === 'idle' && canPaste && primary !== 'paste' ? html`<button class="link paste-instead" @click=${() => this._pasteForm()}>Paste a key instead</button>` : nothing}
        ${p === 'idle' && primary === 'saved' && this.spec ? html`<button class="link tile-only" @click=${() => this.start()} title="the CLI's own sign-in: its login stays in your home on this workspace">Sign in on this tile only</button>` : nothing}
        ${(this.spec || this.device) && (p === 'idle' || this._how === 'tile' || this._how === 'device') ? html`<button class="link terminal" @click=${() => this._terminal(false)}>Use a terminal instead</button>` : nothing}
        ${p === 'starting' || live || pasting ? html`<button class="link cancel" @click=${() => this._cancel()}>Cancel</button>` : nothing}
        ${p === 'idle' && this._data && this._data.available ? html`<button class="link manage" @click=${() => { this._open = true; }}>Saved sign-ins…</button>` : nothing}
      </div>`}
    </div>`;
  }

  _dialog() {
    return html`<div class="scrim" @click=${(e) => { if (e.target === e.currentTarget) this._close(); }}>
      <div class="dialog" role="dialog" aria-modal="true" aria-label="Saved coding-agent sign-ins" tabindex="-1">${manageView(this, () => this._close())}</div>
    </div>`;
  }

  // the list over the page: Escape closes it wherever the focus is (a field
  // inside that takes Escape itself stops it there), and it takes the focus
  _dialogKeys(on) {
    if (!this._onKey) this._onKey = (e) => { if (e.key === 'Escape' && this._open) this._close(); };
    window.removeEventListener('keydown', this._onKey);
    if (on) { window.addEventListener('keydown', this._onKey); this.renderRoot?.querySelector('.dialog')?.focus(); }
  }

  _close() { this._open = false; this.updateComplete.then(() => this.renderRoot?.querySelector('button.manage, button.open-list')?.focus()); }

  // ---- "I trust this tile's source" (view="trust", D230) ----

  // what the card asks: xbind's question for this tile and coding agent —
  // null when there is none (the tile is the person's alone, they trust it
  // already, or they have no sign-in saved for this coding agent)
  get _ask() {
    const h = this._harness, t = this._here?.trust;
    return h && t && (h.signins || []).length && !whyNot(this._data) ? t : null;
  }

  async _trust(e) {
    const t = this._ask;
    // everyone who could change the tile has been shown (never "and 4 more"), and the click is the person's own on the armed button
    if (!t || trustWords(t, '', '', this._trustAll).more > 0 || !this._armed.may(e) || this._trusting === 'busy') return;
    this._trusting = 'busy';
    try {
      const { trust } = await this.api.trust(this.component || '', t.basis); // for the question as it was shown: its basis
      this._trusting = '';
      await this.reload();
      if (this._use) { // trusted for the saved sign-in the person chose for this session (D267): it goes in now
        const use = { id: this._use, name: this._useName };
        this._use = '';
        this.dispatchEvent(new CustomEvent('bx-signins-changed', { bubbles: true, composed: true }));
        this._useSaved(use);
        return;
      }
      this.dispatchEvent(new CustomEvent('bx-signin-trusted', { detail: { trust }, bubbles: true, composed: true }));
      this.dispatchEvent(new CustomEvent('bx-signins-changed', { bubbles: true, composed: true }));
    } catch (err) {
      // 409 {changed}: the tile is no longer what the card showed — the question as it stands now is drawn (its basis is
      // another, so the button waits again: agent-armed.js) and nothing was trusted
      this._trusting = err.status === 409 && err.data && err.data.reload ? err.message // (a page older than xbind: it says to reload)
        : err.status === 409 && err.data && err.data.changed ? 'This tile changed while you were deciding — who owns it or who can change it. Look again.' : err.message || String(err);
      this._trustAll = false;
      await this.reload();
    }
  }

  _without() {
    if (this._use) { this._use = ''; return; } // back to the card: nothing goes into this session
    this.dispatchEvent(new CustomEvent('bx-signin-declined', { detail: { tile: this.component || '' }, bubbles: true, composed: true }));
  }

  // the card: whose tile it is and who can change it — by account id, the
  // display name beside it, every one of them before it can be trusted —
  // what trusting means, and two choices of equal weight: neither is the
  // default, neither is pre-selected, and Enter picks neither
  _trustCard() {
    const t = this._ask;
    if (!t) return nothing;
    const name = this.provider || this._harness?.name || 'coding agent';
    const w = trustWords(t, name, this._here?.without || '', this._trustAll);
    const busy = this._trusting === 'busy';
    return html`<div class="box trust" role="group" aria-label=${w.title} data-trust=${t.tile} data-basis=${t.basis || ''} data-allowed=${t.allowed ? 'true' : 'false'}>
      <div class="row"><span class="msg"><bx-icon name="shield"></bx-icon><b>${w.title}</b></span></div>
      <div class="whose" data-whose>${w.whose}${w.more > 0 ? html` <button class="link show-all" @click=${() => { this._trustAll = true; }}>${w.showAll}</button>` : nothing}</div>
      <div class="risk" data-risk>${w.risk}</div>
      ${w.forbidden ? html`<div class="status bad" data-forbidden><bx-icon name="lock"></bx-icon>${w.forbidden}</div>` : nothing}
      <div class="choices">
        ${t.allowed ? html`<button class="choice trust-yes" data-armed=${`${t.basis}|${this._trustAll ? 'all' : ''}`} aria-disabled="true" ?disabled=${busy || w.more > 0}
          title=${w.more > 0 ? 'Show everyone who can change this tile first' : ''} @click=${(e) => this._trust(e)} @keydown=${this._armed.key}>${w.trust}</button>` : nothing}
        <button class="choice trust-no" ?disabled=${busy} @click=${() => this._without()}>${w.without}</button>
      </div>
      <div class="hint" data-then>${w.more > 0 ? html`<span data-show-first>Show everyone who can change this tile before you trust it. </span>` : nothing}${w.then}</div>
      ${this._trusting && !busy ? html`<div class="status bad" role="alert"><bx-icon name="error"></bx-icon>${this._trusting}</div>` : nothing}
    </div>`;
  }

  render() {
    if (this.view === 'trust') return this._data ? this._trustCard() : nothing;
    if (!this.view && this._use && this._ask) return this._trustCard(); // the sign-in chosen for this session waits for the person's trust first
    if (this.view === 'name') { // a saved sign-in's label, for xbin's own chrome to name it on an approval
      const sg = (this._data ? this._data.harnesses : []).flatMap((h) => h.signins).find((x) => x.id === this.sid);
      return html`<b class="label" data-known=${sg ? 'true' : 'false'}>${sg ? sg.name : this._data === null ? '…' : '(no longer saved)'}</b>`;
    }
    if (this.view === 'manage') return manageView(this, null);
    if (this.view === 'list') return this._open ? this._dialog() : nothing; // the list alone, opened by its host (openList)
    if (this.view === 'button') {
      return html`<button class="open-list" @click=${() => { this._open = true; this.reload(); }} title="the coding-agent sign-ins xbind keeps for you">Sign-ins…</button>${this._open ? this._dialog() : nothing}`;
    }
    return html`${this._card()}${this._open ? this._dialog() : nothing}`;
  }

  // the harness's handle (hack/ui-harness): read what the element shows, act
  // as a person would
  testApi() {
    const s = this;
    const q = (sel) => s.renderRoot?.querySelector(sel);
    return {
      get phase() { return s._phase; },
      get how() { return s._how; },
      get url() { return s._st?.url || ''; },
      get code() { return !!s._st?.code; },
      get status() { return s._status()[1]; },
      get hint() { return s._phase === 'idle' ? s._hint() : ''; },
      get primary() { return s._primary; },
      get session() { return s._id; },
      get saved() { return s._saved; },
      get data() { return s._data; },
      get open() { return s._open || s.view === 'manage'; },
      get list() { return s._m; },
      get ask() { return s._ask; }, // the trust card's question (null: nothing asked); answering it takes a person's click
      get trusting() { return s._trusting; },
      get use() { return s._use; }, // a saved sign-in chosen for this session that waits for the trust card (D267)
      get byAgent() { return !!s.byAgent; },
      get usable() { return s._usable; }, // the saved default this card offers first (null: none that would serve)
      // the device-code sign-in (Codex's "Sign in with ChatGPT"): what the card drew from xbind's answer
      get device() { const b = q('[data-device-wait]'); return s._how === 'device' ? { link: q('a.go.open')?.getAttribute('href') || '', plain: q('[data-unrecognised]')?.textContent || '', code: q('output.devcode')?.textContent || '', working: !!b?.classList.contains('bx-working'), lifetime: q('[data-device-lifetime]')?.textContent || '', warn: q('[data-device-warn]')?.textContent || '', unrecognised: q('[data-unrecognised-why]')?.textContent || '' } : null; },
      get label() { return q('button.go.start')?.textContent.trim() || ''; },
      start: () => s.start(), // the tile's own sign-in (D178)
      startSaved: (name) => s.startSaved(name), // xbind's guided sign-in
      go: () => s._go(), // the card's main button
      finish(code) { const i = q('input.code'); if (i) i.value = code; s._finish(); },
      pasteForm: () => s._pasteForm(),
      paste(secret, name) { const f = q('form.paste'); if (!f) return; f.querySelector('input.secret').value = secret; f.querySelector('input.name').value = name || ''; s._paste(); },
      cancel: () => s._cancel(),
      openList: () => { s._open = true; return s.reload(); },
      closeList: () => s._close(),
      reload: () => s.reload(),
    };
  }
}

customElements.define('bx-agent-signin', BxAgentSignin);
