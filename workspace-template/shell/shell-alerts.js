// shell-alerts.js — the workspace's warning banners (/api/xbin/alerts) and
// the person's dismissals (D188's store, /vendor/bx-dismiss.js):
//
//   - a banner is one line in the page's flow (never over the top bar or
//     the tabs); its message opens to its full text on a click;
//   - every banner has Dismiss: the server's own route when the alert
//     carries one (a workspace-wide acknowledgement), else the person's
//     dismissal — hidden for them on all their devices, shown again when
//     its words change (alertKey), still listed in the admin console;
//   - the settings' Notifications section (shell-settings.js, D341):
//     what the person dismissed, a count of each kind, and "Show dismissed
//     (N)", which brings back everything: banners, grant requests,
//     interfaces to bind, limit prompts and the Agent tab's notices (the
//     strip itself has no restore line, so it can vanish entirely). The
//     kinds are bx-dismiss.js KINDS: one this file has no words for is
//     counted and brought back all the same;
//   - a banner about a cap (D203: out of memory, at the disk quota, a
//     sandbox refused) carries `action`, decorated for this person by
//     xbind: its +25 / +50 / +100 % raises — the ones they may approve and
//     that fit are buttons (each POST /api/xbin/limits, source "raise"), the
//     others greyed with the reason (the title; the open banner lists them).
//     Someone who may approve none reads who to ask;
//   - a banner of the LLM connector's (D226: nothing set up, a quota
//     reached — an admin's shell alone gets them) links xbind's own page,
//     /xbin/llm, beside its words;
//   - the push plane's (D396: phone notifications off while phones are
//     registered — an admin's shell alone gets it) carries Turn on: one
//     click, PUT /api/xbin/push/config {} with the person's own session,
//     then a toast and the banners read again (it goes once push is on).
//     Its words name /xbin/devices for a shell without the button.
//
// The shell keeps three fields: `_dismissed` (the stored dismissals, null
// until read), `_alertOpen` (the keys of banners shown in full) and
// `_alertBusy` (the banner whose raise is on its way).
import { html, nothing } from 'lit';
import { alertKey, split, dismiss, KINDS } from '/vendor/bx-dismiss.js';
import { dismissalStore } from '/vendor/bx-requests.js';
import { meta, fmt, choiceLabel, choiceState, primaryChoice, askWho, raiseBody, limitsCall } from '/vendor/limits-kit.js';

const level = (l) => (l === 'crit' ? { icon: 'error', word: 'Critical' } : { icon: 'warning', word: 'Warning' });

// loadDismissals(shell): follow the person's dismissals — the page's one
// store (/vendor/bx-requests.js), read on start and again when another tab
// or device changes them; every change on the page goes through its one
// save chain (#11), the decision prompts' too.
export function loadDismissals(s) {
  return dismissalStore().subscribe((d) => { s._dismissed = d; s.requestUpdate(); });
}

// an alert about a cap (D203): its raise offer, or null
const raiseOf = (a) => (a?.action?.action === 'raise-limit' ? a.action : null);

function dismissAlert(s, a) {
  // a cap's hit is cleared by an approver, as the person (the session, not the shell's frame)
  if (a.dismiss && raiseOf(a)) { fetch('/api/xbin' + a.dismiss, { method: 'POST' }).catch(() => {}).finally(() => s._loadAlerts()); return; }
  if (a.dismiss) { s._loadAlerts(a.dismiss); return; } // the server's own acknowledgement
  const key = alertKey(a);
  dismissalStore().change((d) => dismiss(d, 'alerts', key)); // at once, then stored
}

function toggleOpen(s, key) {
  const open = new Set(s._alertOpen || []);
  if (open.has(key)) open.delete(key); else open.add(key);
  s._alertOpen = open;
  s.requestUpdate();
}

// raise(shell, alert, choice): the person approves one of a cap alert's
// raises (their own session: xbind judges it again); the banner goes once
// the hit is cleared, and a toast says what happened.
async function raise(s, a, c) {
  const act = raiseOf(a), what = act.tile || act.scope;
  s._alertBusy = alertKey(a); s.requestUpdate();
  const r = await limitsCall(undefined, 'POST', '/limits', raiseBody(act, act.kind, c.value, 'raise'));
  s._alertBusy = null;
  s._pushToast('limits', r.ok ? { level: 'ok', message: `${what}: ${meta(act.kind).label} raised to ${fmt(act.kind, c.value)}` }
    : { level: 'error', message: `${what}: ${r.error}` });
  s._loadAlerts();
}

// actionTpl(shell, alert): a cap alert's raise buttons, or who to ask.
function actionTpl(s, a) {
  const act = raiseOf(a);
  if (!act) return nothing;
  const choices = act.choices ?? [];
  if (!choices.some((c) => c.approvable)) {
    return html`<span class="aask" title=${`who can raise it: ${(act.approvers ?? []).join(', ') || 'workspace-admin'}`}>Ask ${askWho(act.approvers)}</span>`;
  }
  const prim = primaryChoice(choices), busy = s._alertBusy === alertKey(a), label = meta(act.kind).label;
  return html`<span class="achoices" role="group" aria-label=${`raise ${label}`}>${choices.map((c) => {
    const st = choiceState(c);
    return html`<button type="button" class="achoice ${c === prim ? 'primary' : ''}" data-pct=${c.pct} ?disabled=${!st.live || busy}
      title=${st.live ? `raise ${act.tile || act.scope}'s ${label} to ${fmt(act.kind, c.value)}` : st.why} @click=${() => raise(s, a, c)}>${choiceLabel(c, act.kind)}</button>`;
  })}</span>`;
}

// llmTpl(alert): the LLM connector's banners (D226) open its page.
const LLM_OPEN = { 'llm-setup': 'set up…', 'llm-quota': 'quotas…', llm: 'prices…' };
const llmTpl = (a) => (Object.hasOwn(LLM_OPEN, a?.kind ?? '') ? html`<a class="aopen" data-llm-page href="/xbin/llm" target="_blank" rel="noopener"
  title="the LLM connector's page: providers, quotas, usage">${LLM_OPEN[a.kind]}</a>` : nothing);

// turnPushOn(shell, alert): push off while phones are registered (D396) — Turn on in the banner, as raise()
// acts for a cap's: the person's own session (the shell document's cookie, never a frame token), xbind judges
// it; a toast says what happened, and the banner goes with its cause.
async function turnPushOn(s, a) {
  s._alertBusy = alertKey(a); s.requestUpdate();
  let r = null, body = {};
  try {
    r = await fetch('/api/xbin/push/config', { method: 'PUT', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    body = (await r.json().catch(() => ({}))) ?? {};
  } catch (e) { body = { error: `xbind didn't answer: ${e.message}` }; }
  s._alertBusy = null;
  s._pushToast('push', r && r.ok ? { level: 'ok', message: 'Phone notifications are on for this workspace.' }
    : { level: 'error', message: body.error || `error ${r ? r.status : 0}` });
  s._loadAlerts();
}

// pushTpl(shell, alert): the push-off banner's Turn on (no link: its words name the page).
function pushTpl(s, a) {
  if (a?.kind !== 'push-off') return nothing;
  const busy = s._alertBusy === alertKey(a);
  return html`<span class="achoices"><button type="button" class="achoice primary" data-push-on ?disabled=${busy}
    title="turn phone notifications on for this workspace" @click=${() => turnPushOn(s, a)}>${busy ? 'Turning on…' : 'Turn on'}</button></span>`;
}

// the greyed raises' reasons, under an open banner
function whysTpl(a) {
  const act = raiseOf(a);
  const grey = (act?.choices ?? []).filter((c) => c.approvable && !choiceState(c).live);
  return grey.length ? html`<div class="awhys">${grey.map((c) => html`<div>${choiceLabel(c, act.kind)}: ${choiceState(c).why}</div>`)}</div>` : nothing;
}

// alertsTpl(shell): the banners still shown.
export function alertsTpl(s) {
  const { shown } = split(s._alerts, s._dismissed, 'alerts', alertKey);
  if (!shown.length) return nothing;
  return html`<div class="alerts">${shown.map((a) => {
    const key = alertKey(a), open = !!s._alertOpen?.has(key), l = level(a.level);
    return html`<div class="alert ${a.level} ${open ? 'open' : ''} ${raiseOf(a) ? 'act' : ''}" role="alert" data-kind=${a.kind ?? ''}>
      <bx-icon class="ico" name=${l.icon}></bx-icon><span class="lvl">${l.word}</span>
      <button type="button" class="msg" aria-expanded=${open ? 'true' : 'false'} title=${open ? 'show one line' : 'show it all'}
        @click=${() => toggleOpen(s, key)}>${a.message}</button>
      ${actionTpl(s, a)}${llmTpl(a)}${pushTpl(s, a)}
      <button type="button" class="dismiss" title=${a.dismiss ? 'dismiss it for the workspace' : 'hide it for you, on all your devices — it shows again if it changes'}
        @click=${() => dismissAlert(s, a)}>Dismiss</button>
      ${open ? whysTpl(a) : nothing}
    </div>`;
  })}</div>`;
}

// dismissedCount(shell): what the person has dismissed, every kind.
export function dismissedCount(s) {
  const d = s._dismissed;
  return d ? KINDS.reduce((n, k) => n + Object.keys(d[k] || {}).length, 0) : 0;
}

// restoreAll(d) → d with every kind of dismissal shown again (KINDS: the
// new ones too); what else the pref holds is kept.
export const restoreAll = (d) => Object.fromEntries(Object.entries(d).map(([k, v]) => [k, KINDS.includes(k) ? {} : v]));

// dismissedRow(shell): the way back — nothing when there is nothing dismissed.
export function dismissedRow(s) {
  const n = dismissedCount(s);
  if (!n) return nothing;
  return html`<button type="button" class="restore-all" data-restore-all
    title="show the warnings, grant requests, interfaces to bind, limit prompts and agent notices you dismissed again"
    @click=${() => dismissalStore().change(restoreAll)}>Show dismissed (${n})</button>`;
}

// the kinds a person dismisses, as the count chips say them (notices: xbin's
// informational lines in the Agent tab)
const KIND_WORDS = { alerts: ['warning', 'warnings'], grants: ['grant request', 'grant requests'], bindings: ['interface to bind', 'interfaces to bind'], limits: ['limit prompt', 'limit prompts'],
  notices: ['agent notice', 'agent notices'] };

// notificationsRows(shell): the settings' Notifications section — a row:
// what dismissing does, a chip for each kind's count, the way back.
export function notificationsRows(s) {
  const d = s._dismissed || {}, n = dismissedCount(s);
  const chips = KINDS.map((k) => [k, Object.keys(d[k] || {}).length]).filter(([, c]) => c);
  return html`<div class="bxs-row" data-setting="dismissed">
    <div class="bxs-label"><span class="bxs-name" id="nt-dis">Dismissed prompts</span>
      <span class="bxs-about">Warnings and prompts you dismiss stay hidden on all your devices until their words change. This brings them all back.</span></div>
    <div class="bxs-ctl" role="group" aria-labelledby="nt-dis">${n ? html`${chips.map(([k, c]) => html`<span class="bxs-chip" data-kind=${k}>${c} ${(KIND_WORDS[k] || [k, k])[c === 1 ? 0 : 1]}</span>`)}${dismissedRow(s)}`
      : html`<span class="bxs-note" data-none>Nothing dismissed</span>`}</div></div>`;
}
