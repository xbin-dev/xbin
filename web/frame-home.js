/**
 * frame-home.js — which home a person's sessions have on the tile in this
 * window (D255; docs/agent-signins.md "Your home on a tile that isn't only
 * yours"): the question before their first session there, and the status
 * bar's home chip with its way to change the answer. `f` is the BxFrame.
 *
 * askHome(f) runs before a session starts (bx-frame _startKind): it reads
 * GET /agent/signins/home?tile= and, where there is no answer yet (ask),
 * draws <bx-home-choice> over the window — the tile's facts, "Use a fresh
 * home here", "Trust this tile" (warned, armed), Cancel — and sends the
 * person's pick (PUT /agent/signins/home) before the session starts. The
 * session then says it asked (home: "ask"): a start that finds no answer
 * after all (the tile changed meanwhile) is refused by xbind, never
 * started on a home nobody chose.
 *
 * aboutHome(f) is the chip's click: what the session's home is, and the
 * changes the person may make — Trust this tile (warned, armed), Use a
 * fresh home here (on a tile they trust: it ends the sessions with their
 * real home), Forget this tile's home — in the same sheet, its about view.
 * A session on several tiles has a fresh home for those of them that others
 * can change: its dialog lists them, as the question at its start did, and
 * trusts them all at once (aboutSet; home-several.js has the words).
 */
import { html, nothing } from 'lit';
import '/vendor/bx-home-choice.js';
import { signinsApi, homeWords, homeAboutWords, isFresh, fmtBytes } from '/vendor/agent-signins.js';
import { isSeveral, shortNames } from '/vendor/several.js';
import { keepOut, homeSetTip, homeSetAboutWords } from '/vendor/home-several.js';

const CHANGED = 'This tile changed while you were deciding — who owns it or who can change it. Look again.';

/**
 * askHome(f) → true: the session may start and says it asked (answered, or
 * nothing to ask); false: the person cancelled — start nothing; null: this
 * window can't ask (the route is refused here) — start as a client that
 * doesn't ask, which xbind gives the fresh home. still(): the start is still
 * wanted; one that was dropped while xbind was asked starts nothing, and
 * where none is left nothing is asked. tiles: a session on several of them
 * (or null) — asked once, for all it has to be asked for. talk: it is a
 * running conversation's, in the person's own home: the sheet says what a
 * fresh one means for it.
 */
export function askHome(f, still = () => true, tiles = null, talk = false) {
  // one question at a time: a second start while it is open waits for the same answer — or, on other tiles, for its turn
  const of = (tiles || [f.src]).join('\n');
  if (f._homeAskP && f._homeAskOf !== of) return f._homeAskP.then(() => (still() ? askHome(f, still, tiles, talk) : false), () => askHome(f, still, tiles, talk));
  if (!f._homeAskP) { f._homeWants = []; f._homeAskOf = of; f._homeAskP = (tiles ? askSet(f, tiles, talk) : ask(f, talk)).finally(() => { f._homeAskP = null; }); }
  f._homeWants.push(still);
  return f._homeAskP.then((a) => (still() ? a : false));
}

async function ask(f, talk) {
  const api = signinsApi();
  let view;
  try { view = await api.home(f.src); } catch { return null; }
  const home = (view && view.home) || {};
  if (!home.ask || !home.trust) return true;
  if (!f._homeWants.some((still) => still())) return false;
  if (!f._termOpen) f._toggleTerm(null, true); // the question is asked in the window: open it (a start from outside it — the shell's menu)
  let q = home.trust, error = '';
  for (;;) {
    const choice = await new Promise((resolve) => { f._homeAsk = { question: talk ? { ...q, talk } : q, error, resolve }; });
    f._homeAsk = null;
    if (!choice) return false;
    try {
      await api.chooseHome(f.src, choice, q.basis);
      return true;
    } catch (err) {
      if (err.status === 409 && err.data && err.data.changed && err.data.trust && !err.data.reload) {
        q = err.data.trust; error = CHANGED; // drawn again, the trust button waits again (its basis changed)
      } else {
        error = err.message || String(err);
      }
    }
  }
}

// homesOf(tiles): each tile's home for the person now, in their order
const homesOf = async (tiles) => (await Promise.all(tiles.map((t) => signinsApi().home(t)))).map((v) => (v && v.home) || {});
const setChanged = (err) => (err.status === 409 && err.data && err.data.changed && !err.data.reload ? CHANGED : err.message || String(err));

// ask for a session on several tiles, by xbind's own rule for one: their real home where each tile is theirs alone or
// trusted; one tile they answered "a fresh home here" for settles it, and so does nobody to ask about. The answer goes to
// each tile it was about.
async function askSet(f, tiles, talk) {
  const api = signinsApi(), names = shortNames(tiles);
  const about = (homes) => {
    if (!homes.some((h) => h.ask) || homes.some((h) => isFresh(h) && h.choice === 'fresh')) return null;
    const qs = keepOut(homes, names);
    return qs.length ? { several: qs, basis: qs.map((q) => q.basis || '').join(' ') } : null;
  };
  let q, error = '';
  try { q = about(await homesOf(tiles)); } catch { return null; }
  if (!q) return true;
  if (!f._homeWants.some((still) => still())) return false;
  if (!f._termOpen) f._toggleTerm(null, true);
  for (;;) {
    const choice = await new Promise((resolve) => { f._homeAsk = { question: talk ? { ...q, talk } : q, error, resolve }; });
    f._homeAsk = null;
    if (!choice) return false;
    try {
      for (const t of q.several) await api.chooseHome(t.tile, choice, t.basis);
      return true;
    } catch (err) {
      error = setChanged(err);
      try { q = about(await homesOf(tiles)) || q; } catch { /* asked again as it was shown */ }
    }
  }
}

/**
 * homeRefused(f, key, ev): a tab's start that said it asked was refused —
 * xbind found no answer after all (its 409 needsHome: the tile changed
 * between the question and the start, or the answer was forgotten). The
 * window asks again, over the tab, and the tab starts again
 * (ev.detail.retry); Cancel closes the tab. ev.detail.sure: the refusal
 * said so (an agent tab's POST); a terminal's refused handshake can't
 * tell why, so where there is nothing to ask now it is left to the tab
 * (ev.detail.fail: as any refused start).
 */
export async function homeRefused(f, key, ev) {
  ev.preventDefault();
  const { retry, fail, sure } = ev.detail || {}, tiles = f._sessions.find((t) => t.key === key)?.tiles || null;
  if (tiles) { // (askSet says true where there is nothing to ask: only a refusal that said so starts again on that, once)
    const again = (f._homeAgain ??= new Set()), once = !again.has(key);
    again.add(key);
    const asked = await askHome(f, undefined, tiles);
    if (asked === false) f._closeTerm(key, true); else if (asked && sure && once) retry(); else fail();
    return;
  }
  let view;
  try { view = await signinsApi().home(f.src); } catch { fail(); return; }
  const home = (view && view.home) || {};
  if (!home.ask || !home.trust) { if (sure) retry(); else fail(); return; } // (answered meanwhile, in another window)
  const asked = await askHome(f);
  if (asked === false) { f._closeTerm(key, true); return; }
  if (asked) retry(); else fail();
}

/** homeSheet(f): the question while it is asked — or the chip's dialog while it is open (rendered in the window's pop). */
export function homeSheet(f) {
  const a = f._homeAsk;
  if (a) {
    return html`<bx-home-choice .question=${a.question} error=${a.error || ''}
      @bx-home-choice=${(e) => a.resolve(e.detail.choice)}></bx-home-choice>`;
  }
  const b = f._homeAbout;
  return b ? html`<bx-home-choice .about=${b.words} basis=${b.basis || ''} error=${b.error || ''}
    @bx-home-choice=${(e) => b.resolve(e.detail.choice)}></bx-home-choice>` : nothing;
}

/**
 * homeChip(f, cur): the status bar's word on the session's home — a quiet
 * link to the docs when it is the person's own tile; a button, which opens
 * aboutHome, on a fresh home or a tile they trust (there is something to
 * change there).
 */
export function homeChip(f, cur) {
  if (!cur.home) return nothing;
  const w = isSeveral(cur) ? { ...homeWords(cur.home), ...homeSetTip(cur.home) } : homeWords(cur.home);
  if (!isFresh(cur.home) && !cur.home.trusted) {
    return html`<a class=${'home' + (w.tone ? ' ' + w.tone : '')} data-home="own" href=${w.docs} target="_blank" rel="noopener" title=${w.tip}><bx-icon name="home"></bx-icon><span class="lbl">${w.text}</span></a>`;
  }
  const mode = isFresh(cur.home) ? 'fresh' : 'trusted';
  return html`<button class=${'home ' + mode} data-home=${mode} title=${w.tip + ' Click to change it.'} aria-label=${w.long}
      @click=${() => aboutHome(f)}><bx-icon name="home"></bx-icon><span class="lbl">${f._narrow || f._barFold ? w.short : w.text}</span></button>`;
}

// aboutHome(f): the chip's dialog, for the tile as it stands now (GET
// /agent/signins/home): what the session's home is, and the changes — each
// the person's own click, in <bx-home-choice>'s about view, laid out as the
// question is (the tile's rows, one line per fact); the one that trusts is
// warned and armed (not Enter, not a script's click, not before the person
// could read it), for the question as shown (its basis). Nothing is copied
// either way. On several tiles: one on a fresh home is aboutSet's; for one
// with the real home it is about the first of them the person trusts — a
// fresh home on that one is a fresh home for all.
export async function aboutHome(f) {
  const api = signinsApi();
  const title = 'Your home on this tile';
  const fail = (err) => f._ask({ title, error: err.message || String(err), buttons: [{ label: 'Close', value: null }] });
  const cur = f._sessions[f._active];
  if (isSeveral(cur) && isFresh(cur.home)) return aboutSet(f, api, cur);
  let home, tile = f.src;
  try {
    if (isSeveral(cur)) {
      const homes = await homesOf(cur.tiles), i = Math.max(0, homes.findIndex((h) => h.trusted));
      home = homes[i]; tile = cur.tiles[i];
    } else home = (await api.home(tile)).home || {};
  } catch (err) { await fail(err); return; }
  const was = cur && cur.home; // this session's own, fixed at its start
  const shown = isFresh(home) && was && was.netInstead ? { ...home, confined: was.confined, netInstead: was.netInstead } : home;
  const row = home.fresh;
  const words = homeAboutWords(shown, was, tile, row);
  if (!f._termOpen) f._toggleTerm(null, true); // drawn in the window
  const choice = await new Promise((resolve) => { f._homeAbout = { words, basis: home.trust?.basis || '', resolve }; });
  f._homeAbout = null;
  if (choice === 'forget') return forgetHome(f, api, row);
  if (choice === 'fresh') return toFresh(f, api, tile);
  if (choice !== 'trust') return;
  try {
    await api.chooseHome(tile, 'trust', home.trust.basis); // for the question as it was shown: its basis
    await f._ask({ title, message: homeWords(shown).trusted, buttons: [{ label: 'OK', value: 'ok', primary: true }] });
  } catch (err) {
    await f._ask({ title, error: err.status === 409 && err.data && err.data.changed && !err.data.reload ? CHANGED : (err.message || String(err)),
      buttons: [{ label: 'Close', value: null }] });
  }
}

// the chip's dialog of a session on several tiles that has a fresh home: every tile that keeps the person's home out, and
// one press that trusts them all. One that was refused shows what is left to trust, and why.
async function aboutSet(f, api, cur) {
  const title = 'Your home on these tiles';
  let error = '';
  for (;;) {
    let words;
    try { words = homeSetAboutWords(await homesOf(cur.tiles), cur.home, cur.tiles); } catch (err) {
      await f._ask({ title, error: error || err.message || String(err), buttons: [{ label: 'Close', value: null }] });
      return;
    }
    if (!f._termOpen) f._toggleTerm(null, true);
    const choice = await new Promise((resolve) => { f._homeAbout = { words, basis: words.basis, error, resolve }; });
    f._homeAbout = null;
    if (choice === 'forget') return forgetHome(f, api, words.row);
    if (choice !== 'trust') return;
    try {
      for (const q of words.ask) await api.chooseHome(q.tile, 'trust', q.basis);
      await f._ask({ title, message: words.trusted, buttons: [{ label: 'OK', value: 'ok', primary: true }] });
      return;
    } catch (err) { error = setChanged(err); }
  }
}

// back from trust to a fresh home: the sessions with the real home there end — said first
async function toFresh(f, api, tile) {
  const real = f._sessions.filter((s) => !s.ended && !s.history && s.home && !isFresh(s.home)).length;
  const ends = real > 0 ? ` Your ${real === 1 ? 'session' : `${real} sessions`} here with your real home ${real === 1 ? 'is' : 'are'} ended — this one too.` : '';
  if (!(await f._confirm('Use a fresh home here?', `Nothing from your home will be visible to this tile, and xbin stops using your saved sign-in here.${ends} You can trust the tile again later.`, 'Use a fresh home here'))) return;
  try { await api.chooseHome(tile, 'fresh'); } catch (err) { await f._ask({ title: 'Your home on this tile', error: err.message || String(err), buttons: [{ label: 'Close', value: null }] }); }
}

async function forgetHome(f, api, row) {
  if (!row) return;
  const size = fmtBytes(row.bytes);
  if (!(await f._confirm("Forget this tile's home?", `What you set up in ${row.tile}'s home${size ? ` (${size})` : ''} is deleted, and your sessions on it are ended. Your real home is not touched.`, 'Forget'))) return;
  try { await api.forgetHome(row.id); } catch (err) { await f._ask({ title: 'Your home on this tile', error: err.message || String(err), buttons: [{ label: 'Close', value: null }] }); }
}
