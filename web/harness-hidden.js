/**
 * harness-hidden.js — "Shown to me" off (D340): the coding agents a person
 * hid from what they are offered (`harnesses.<id>.hidden` of their agent
 * preferences, docs/protocol/agents.md), as the launchers honour it — the
 * tile window's cards and `+` menu, the Agent tab, the workspace agent's
 * Preferences and approvals. A hidden coding agent is left out of the
 * offer and kept under one "Hidden by you", which also leads to the
 * setting; starting it still works, and a session running on it goes on.
 *
 * Where it is read: the page's one preferences store (agent-prefs.js), which
 * every launcher loads already — GET /agent/providers marks a row `hidden`
 * for the same person, and is the answer while the store hasn't been read.
 * Both are the person's own session's: a launcher in the shell's document
 * is. Under view-as neither says anything, and nothing is hidden.
 */
import { agentPrefs } from '/vendor/agent-prefs.js';

const EVENT = 'bx-agent-prefs';

/** isHidden(row): the person hid this coding agent (a row of GET /agent/providers). */
export function isHidden(row) {
  if (!row || !row.id) return false;
  const cur = agentPrefs().current;
  if (cur) return !!(cur.harnesses && cur.harnesses[row.id] && cur.harnesses[row.id].hidden);
  return !!row.hidden;
}

/** splitHidden(rows, keep): {shown, hidden} — `keep` (an id: the one already picked) is never folded away. */
export function splitHidden(rows, keep = '') {
  const shown = [], hidden = [];
  for (const r of rows || []) (isHidden(r) && r.id !== keep ? hidden : shown).push(r);
  return { shown, hidden };
}

/** HIDDEN: the words. */
export const HIDDEN = {
  fold: 'Hidden by you',
  settings: 'Coding agents settings',
  title: 'You hid these from what you are offered: Settings, Coding agents, Shown to me',
  line: (names) => `Hidden by you: ${names.join(', ')}.`,
};

/**
 * openHarnessSettings(section): the settings window on that section — the
 * shell opens it (it takes the cancelable window event bx-open-settings
 * {section}); anywhere else, or an older shell, /xbin/settings#<section> in
 * a new tab.
 */
export function openHarnessSettings(section = 'coding-agents') {
  const ev = new CustomEvent('bx-open-settings', { cancelable: true, detail: { section } });
  window.dispatchEvent(ev);
  if (!ev.defaultPrevented) window.open(`/xbin/settings#${encodeURIComponent(section)}`, '_blank', 'noopener');
}

/** announcePrefs(prefs): the person's preferences changed here (the settings section): launchers draw again. */
export function announcePrefs(prefs) { window.dispatchEvent(new CustomEvent(EVENT, { detail: { prefs } })); }

/** onPrefsChanged(cb) → off: cb on every announcePrefs of the page. */
export function onPrefsChanged(cb) {
  window.addEventListener(EVENT, cb);
  return () => window.removeEventListener(EVENT, cb);
}
