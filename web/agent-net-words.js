/**
 * agent-net-words.js — the network of a tile agent's start, as xbin's
 * approval sheet and a plan's review say it (/vendor/agent-net-words.js;
 * docs/protocol/delegation.md §What the person is shown). Pure.
 */

/**
 * networkWords(s): what a start's session reaches, by xbind's word of what
 * it gets on all of its tiles (net, netLabel) — no internet only where it is
 * offline. One an older xbind filed names none: the default there.
 */
export const networkWords = (s) => {
  const label = String(s.netLabel || '');
  return s.net === 'none' ? 'Its model only. No internet.' : label ? label[0].toUpperCase() + label.slice(1) : s.net ? `Network: ${s.net}` : "The tile's default network";
};
