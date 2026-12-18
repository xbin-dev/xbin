// shell/agent-follow.js — what the shell does once the person's own Apply in
// xbin's review has closed (the dock's bx-agent-created {tiles, screens?}):
// the tiles the plan created open on the screen in view (D281), and the
// screen its lines made or arranged is shown (D362). Plain helpers over the
// shell element (passed in, with the openers it uses), so
// hack/agent-follow.test.mjs runs them under node.
//
// The screen shows once this tab's layout holds what xbind wrote: the tab
// reads its layout again itself — once nothing is being edited here
// (layout-sync.js's rule; a minute at most) — and that read carries its
// writer id, so xbind knows this tab has seen the lines and its saves after
// it stand (D363). A tile a screen line of the same Apply places is not also
// opened on the screen in view: it is on the screen shown. Only this page's
// own Apply comes here (the dock's word); a line applied later by itself,
// or an Apply made elsewhere, moves nothing — the screen is among the tabs
// when the layout reloads, as in a shell from before this.
import { editing } from './layout-sync.js';

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const WAIT = 250, TRIES = 240; // (a minute)

// refOf(ref): a screen line's ref ("me/<id>", "org/<org>/<id>") as {own, id}; null for the workspace default (no tab of its own) or anything else
export function refOf(ref) {
  const m = /^me\/([^/]+)$/.exec(ref || '');
  if (m) return { own: true, id: m[1] };
  const o = /^org\/[^/]+\/([^/]+)$/.exec(ref || '');
  return o ? { own: false, id: o[1] } : null;
}

// screensOf(detail): the event's screens, as the dock sent them: [{ref, tiles}]
export function screensOf(d) {
  return (Array.isArray(d?.screens) ? d.screens : []).filter((s) => s && typeof s.ref === 'string')
    .map((s) => ({ ref: s.ref, tiles: (Array.isArray(s.tiles) ? s.tiles : []).filter((p) => typeof p === 'string') }));
}

// unplaced(detail): the created tiles no screen line of the Apply places — what opens on the screen in view
export function unplaced(d) {
  const placed = new Set(screensOf(d).flatMap((s) => s.tiles));
  return (Array.isArray(d?.tiles) ? d.tiles : []).filter((p) => !placed.has(p));
}

// reread(s): the layout (and the shared screens) read again once nothing is edited here and this tab's last save has
// landed (a read served before it would bring back what it changed, and the save that shows the screen would keep
// that), the screen in view kept → read or not
export async function reread(s, { wait = sleep, doc } = {}) {
  for (let i = 0; i < TRIES && editing(s, doc); i++) await wait(WAIT);
  if (editing(s, doc)) return false;
  await s._saving;
  if (editing(s, doc)) return false; // (an edit began meanwhile: the screen is among the tabs when the layout reloads)
  const active = s._active;
  await Promise.all([s._loadLayout(), s._loadShared?.()]);
  if (s._screens.some((x) => x.id === active) || (s._orgScreens ?? []).some((x) => x.id === active)) s._active = active;
  s.requestUpdate?.();
  return true;
}

// showScreen(s, refs, openMobile): the last web screen of refs the shell holds, made the one in view (as a click on its
// tab); else the last phone screen, open in the mobile editor → {own, id, phone} shown, or null
export function showScreen(s, refs, openMobile) {
  const rs = refs.map(refOf).filter(Boolean).reverse();
  const web = rs.find((r) => (r.own ? s._screens : s._orgScreens ?? []).some((x) => x.id === r.id));
  if (web) { if (web.own) s._openScreen(web.id); else s._openOrgScreen(web.id); return { ...web, phone: false }; }
  const phone = rs.find((r) => ((r.own ? s._mobileScreens : s._orgMobile) ?? []).some((x) => x.id === r.id));
  if (phone && openMobile) { openMobile(s, phone.id); return { ...phone, phone: true }; }
  return null;
}

// followApply(s, detail, {openCreated, openMobile}): the tiles first (on the screen in view, after the read when a
// screen is to show, so their save is one of a tab that has seen the lines), then the screen → what showScreen did
export async function followApply(s, d, { openCreated, openMobile, wait, doc } = {}) {
  const screens = screensOf(d), tiles = unplaced(d);
  if (!screens.length) { await openCreated?.(s, tiles); return null; }
  const read = await reread(s, { wait, doc });
  await openCreated?.(s, tiles);
  return read ? showScreen(s, screens.map((x) => x.ref), openMobile) : null;
}
