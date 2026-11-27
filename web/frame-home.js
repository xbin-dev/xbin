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
 * changes the person may make — Trust this tile (armed), Use a fresh home
 * here (on a tile they trust: it ends the sessions with their real home),
 * Forget this tile's home.
 */
import { html, nothing } from 'lit';
import '/vendor/bx-home-choice.js';
import { signinsApi, homeWords, isFresh, fmtBytes } from '/vendor/agent-signins.js';

const CHANGED = 'This tile changed while you were deciding — who owns it or who can change it. Look again.';

/**
 * askHome(f) → true: the session may start and says it asked (answered, or
 * nothing to ask); false: the person cancelled — start nothing; null: this
 * window can't ask (the route is refused here) — start as a client that
 * doesn't ask, which xbind gives the fresh home.
 */
export function askHome(f) {
  // one question at a time: a second start while it is open waits for the same answer
  if (!f._homeAskP) f._homeAskP = ask(f).finally(() => { f._homeAskP = null; });
  return f._homeAskP;
}

async function ask(f) {
  const api = signinsApi();
  let view;
  try { view = await api.home(f.src); } catch { return null; }
  const home = (view && view.home) || {};
  if (!home.ask || !home.trust) return true;
  if (!f._termOpen) f._toggleTerm(); // the question is asked in the window: open it (a start from outside it — the shell's menu)
  let q = home.trust, error = '';
  for (;;) {
    const choice = await new Promise((resolve) => { f._homeAsk = { question: q, error, resolve }; });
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

/** homeSheet(f): the question, while it is asked (rendered in the window's pop). */
export function homeSheet(f) {
  const a = f._homeAsk;
  return a ? html`<bx-home-choice .question=${a.question} error=${a.error || ''}
    @bx-home-choice=${(e) => a.resolve(e.detail.choice)}></bx-home-choice>` : nothing;
}

/**
 * homeChip(f, cur): the status bar's word on the session's home — a quiet
 * link to the docs when it is the person's own tile; a button, which opens
 * aboutHome, on a fresh home or a tile they trust (there is something to
 * change there).
 */
export function homeChip(f, cur) {
  if (!cur.home) return nothing;
  const w = homeWords(cur.home);
  if (!isFresh(cur.home) && !cur.home.trusted) {
    return html`<a class=${'home' + (w.tone ? ' ' + w.tone : '')} data-home="own" href=${w.docs} target="_blank" rel="noopener" title=${w.title}><bx-icon name="home"></bx-icon><span class="lbl">${w.text}</span></a>`;
  }
  const mode = isFresh(cur.home) ? 'fresh' : 'trusted';
  return html`<button class=${'home ' + mode} data-home=${mode} title=${w.title + ' Click to change it.'} aria-label=${w.long}
      @click=${() => aboutHome(f)}><bx-icon name="home"></bx-icon><span class="lbl">${f._narrow ? w.short : w.text}</span></button>`;
}

// aboutHome(f): the chip's dialog, for the tile as it stands now (GET
// /agent/signins/home): what the session's home is, why, and the changes —
// each the person's own click in xbin's dialog; the one that trusts is an
// armed button (bx-dialog's `armed`: not Enter, not a script's click, not
// before the person could read it). Nothing is copied either way.
export async function aboutHome(f) {
  const api = signinsApi();
  const title = 'Your home on this tile';
  const fail = (err) => f._ask({ title, error: err.message || String(err), buttons: [{ label: 'Close', value: null }] });
  let home;
  try { home = (await api.home(f.src)).home || {}; } catch (err) { await fail(err); return; }
  const cur = f._sessions[f._active];
  const was = cur && cur.home; // this session's own, fixed at its start
  const w = homeWords(isFresh(home) && was && was.netInstead ? { ...home, confined: was.confined, netInstead: was.netInstead } : home);
  const message = [...w.about];
  if (was && isFresh(was) && !isFresh(home)) message.push('This session started on this tile\'s fresh home and stays on it; new sessions here have your real home.');
  if (was && !isFresh(was) && isFresh(home)) message.push('This session has your real home: it started before. New sessions here have the fresh home.');
  message.push(`More: ${w.docs}`);
  const row = home.fresh;
  const r = await f._ask({ title: w.long, message: message.join('\n\n'), buttons: [
    { label: 'Close', value: null },
    ...(row ? [{ label: w.change.forget || "Forget this tile's home", value: 'forget', danger: true }] : []),
    ...(w.change.toFresh ? [{ label: w.change.toFresh, value: 'fresh' }] : []),
    // the person's deliberate click, as on the question's sheet: armed a moment after it shows, for the question as shown (its basis)
    ...(w.change.trust ? [{ label: w.change.trust, value: 'trust', armed: home.trust.basis }] : []),
  ] });
  if (r?.button === 'forget') return forgetHome(f, api, row);
  if (r?.button === 'fresh') return toFresh(f, api);
  if (r?.button !== 'trust') return;
  try {
    await api.chooseHome(f.src, 'trust', home.trust.basis); // for the question as it was shown: its basis
    await f._ask({ title, message: w.trusted, buttons: [{ label: 'OK', value: 'ok', primary: true }] });
  } catch (err) {
    await f._ask({ title, error: err.status === 409 && err.data && err.data.changed && !err.data.reload ? CHANGED : (err.message || String(err)),
      buttons: [{ label: 'Close', value: null }] });
  }
}

// back from trust to a fresh home: the sessions with the real home there end — said first
async function toFresh(f, api) {
  const real = f._sessions.filter((s) => !s.ended && !s.history && s.home && !isFresh(s.home)).length;
  const ends = real > 0 ? ` Your ${real === 1 ? 'session' : `${real} sessions`} here with your real home ${real === 1 ? 'is' : 'are'} ended — this one too.` : '';
  if (!(await f._confirm('Use a fresh home here?', `Nothing from your home will be visible to this tile, and xbin stops using your saved sign-in here.${ends} You can trust the tile again later.`, 'Use a fresh home here'))) return;
  try { await api.chooseHome(f.src, 'fresh'); } catch (err) { await f._ask({ title: 'Your home on this tile', error: err.message || String(err), buttons: [{ label: 'Close', value: null }] }); }
}

async function forgetHome(f, api, row) {
  if (!row) return;
  const size = fmtBytes(row.bytes);
  if (!(await f._confirm("Forget this tile's home?", `What you set up in ${row.tile}'s home${size ? ` (${size})` : ''} is deleted, and your sessions on it are ended. Your real home is not touched.`, 'Forget'))) return;
  try { await api.forgetHome(row.id); } catch (err) { await f._ask({ title: 'Your home on this tile', error: err.message || String(err), buttons: [{ label: 'Close', value: null }] }); }
}
