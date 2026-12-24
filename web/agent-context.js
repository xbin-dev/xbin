/**
 * agent-context.js — the Agent tab's context, in its status row: a ring
 * (/vendor/chat/gauge.js, D414) whose tip has the figures, and what the
 * session has cost where its coding agent says so.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/chat/tip.js';
import { ring, figures } from '/vendor/chat/gauge.js';
import { usageBadge } from '/vendor/chat/blocks.js';

/** contextView(usage): usage is the Transcript's {used, size, cost?}; nothing where it says nothing. */
export function contextView(usage) {
  const u = usageBadge(usage);
  if (!u) return nothing;
  const g = { used: Number(usage.used) || 0, of: Number(usage.size) || 0, label: 'Context' };
  const cost = u.parts.find((p) => p !== `ctx ${u.pct}%` && !/ tokens$/.test(p));
  return html`<span class="bxc-usage bxc-facts" data-pct=${u.pct ?? ''} data-tip=${`Context: ${figures(g)}`} data-tip-doc="/docs/workspace-agent.md#context">${g.of || g.used ? ring(g) : nothing}${cost ? html`<span>${cost}</span>` : nothing}</span>`;
}
