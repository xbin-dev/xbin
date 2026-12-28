/**
 * chat/asks.js — what an agent asks a person, drawn (/vendor/chat/asks.js):
 * a permission request with the agent's own options, a plan's approval, a
 * question as a form, as a page to open, or as words the next message
 * answers, and the card that says the agent is signed out (the host fills
 * it with its sign-in). Template functions of (block, ctx); the words and
 * the rules are /vendor/chat/ask.js's.
 *
 * Who may answer is the host's to say (ChatCtx.can, .role, .readonly): a
 * reader who may not is shown the request without its buttons. An option
 * that raises what the agent does without asking (`explicit`) is only
 * offered to who may raise, drawn as a caution, and confirmed before it is
 * sent (ChatCtx.confirm). What a person types into a card — a form's
 * values, a word with a rejection — is kept in the host's bag for the block
 * (ChatCtx.state), so it outlives the row leaving a window.
 *
 * The question's form is an element, <bx-chat-form> (light DOM: it wears
 * the stylesheet of the root it sits in, css.js), so typing into it draws
 * the form again and nothing else.
 */
import { html, nothing, LitElement } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { md } from '/vendor/chat/md.js';
import { cached } from '/vendor/chat/blocks.js';
import { permission, decisions, permAnswer, optionConfirm, question, formContent, missingRequired } from '/vendor/chat/ask.js';
import { headline, commandOf, rawText } from '/vendor/chat/tools.js';
import { commandView, contentView, diffsView, prettyView, placeView } from '/vendor/chat/cards.js';
import { groupState, allowAnswer, denyAnswer, groupWords, allowLabel, settledWords } from '/vendor/chat/permgroup.js';

// ---- who, and what they typed ------------------------------------------------------------

/** canOf(ctx): what the reader may do with a request — {answer, raise} — from ctx.can, else its role; nothing once it is read-only. */
export function canOf(ctx) {
  if (!ctx || ctx.readonly || ctx.ended) return { answer: false, raise: false };
  const role = ctx.role || 'owner';
  const can = ctx.can || {};
  return { answer: can.answer ?? role !== 'viewer', raise: can.raise ?? role === 'owner' };
}

/** bagOf(ctx, block): the bag the host keeps for a block's widgets (ChatCtx.state), else one the kit keeps on ctx by key. */
export function bagOf(ctx, b) {
  if (ctx.state) return ctx.state(b);
  const bags = ctx.$bags || (ctx.$bags = new Map());
  let bag = bags.get(b.k);
  if (!bag) {
    if (bags.size > 64) bags.delete(bags.keys().next().value);
    bags.set(b.k, (bag = {}));
  }
  return bag;
}

const whoOf = (by) => (by === 'auto' ? 'a session rule' : by === 'cancel' ? 'cancel' : String(by || '').replace('user:', ''));
const nameOf = (ctx) => ctx.agentName || 'the agent';
// a reader who may not answer is told so — unless nobody can any more (the session is over)
const viewOnly = (ctx) => (ctx.ended ? nothing : html`<div class="bxc-note">view only — someone who may answer here does</div>`);

// an answer on its way: the bag says so until the host's promise settles (the buttons wait)
async function send(b, ctx, fn) {
  const bag = bagOf(ctx, b);
  if (bag.busy) return;
  bag.busy = true;
  ctx.repaint();
  try { await fn(); } finally { bag.busy = false; ctx.repaint(); }
}

// choose an option: an explicit one is confirmed first
async function choose(b, ctx, o, feedback = '') {
  if (o.explicit) {
    const ask = ctx.confirm || ((text) => window.confirm(text));
    if (!(await ask(optionConfirm(nameOf(ctx), o)))) return;
  }
  await send(b, ctx, () => ctx.permit(b, permAnswer(o, feedback)));
}

const optionButton = (b, ctx, o, primary, busy, feedback) => html`<button class="${o.reject ? 'bxc-deny' : o.explicit ? 'bxc-explicit' : primary ? 'bxc-primary' : ''}"
  data-option=${o.id || o.decision || ''} data-kind=${o.kind || o.decision || ''} title=${o.title || nothing} ?disabled=${busy}
  @click=${() => choose(b, ctx, o, feedback ? feedback() : '')}>${o.explicit ? html`<bx-icon name="warning"></bx-icon>` : nothing}${o.name}</button>`;

// the same places on every approval (D250): a rejection — the quiet secondary — on the left, the primary allow on the
// right, the agent's other options between them in its order
const placed = (opts, first) => [...opts.filter((o) => o.reject), ...opts.filter((o) => !o.reject && o !== first), ...(first ? [first] : [])];

const noteOf = (b, ctx) => { const n = ctx.note ? ctx.note(b) : ''; return n ? html`<div class="bxc-note bxc-err">${n}</div>` : nothing; };
const hiddenNote = (card, ctx) => (card.hidden ? html`<div class="bxc-note">${card.hidden === 1 ? 'One option' : `${card.hidden} options`} that would stop ${nameOf(ctx)} asking — only the owner may pick ${card.hidden === 1 ? 'it' : 'them'}.</div>` : nothing);

// ---- a permission request -----------------------------------------------------------------

/**
 * permView(b, ctx): a perm block — the plan's card for a plan approval,
 * else the call's headline, what exactly would run, and the agent's own
 * options; once answered, who answered and how.
 */
export function permView(b, ctx) {
  if (b.plan) return planApprovalView(b, ctx);
  // several requests wait at once: one approval, drawn where the first of them waits (ChatCtx.permGroup)
  const group = !b.by && ctx.permGroup ? ctx.permGroup(b) : null;
  if (group && group.length > 1 && group.some((l) => l.pid === b.pid)) {
    return group[0].pid === b.pid ? permGroupView(group, ctx)
      : html`<div class="bxc-pgin bxc-muted" data-pid=${b.pid || ''} data-grouped>waits in the approval above</div>`;
  }
  const tool = b.tool || {};
  const call = { kind: tool.kind, title: tool.title, name: tool.name, rawInput: tool.rawInput, id: b.callId };
  const cmd = tool.command || commandOf(call);
  // what is asked for, in a line: the request's own title, else the call's headline (an agent may title its
  // request with the command itself: then the command below says it)
  const heading = b.title && b.title.trim() !== cmd.trim() ? b.title : headline(call, { reading: false });
  if (b.by) {
    const opt = (b.options || []).find((o) => o.optionId === b.optionId);
    const verb = b.by === 'cancel' ? 'cancelled' : opt && /reject/.test(opt.kind || '') ? 'denied' : 'allowed';
    return html`<div class="bxc-perm bxc-settled" data-pid=${b.pid || ''}><div class="bxc-q">${heading || (b.calls || []).join(', ')}</div><div class="bxc-settled-by">${verb} by ${settledWords(b) || whoOf(b.by)}</div></div>`;
  }
  const can = canOf(ctx);
  const rec = ctx.callOf ? ctx.callOf(b) : null; // the call it is about, when the host holds its record
  const card = permission(b, { name: nameOf(ctx), can, diffs: rec ? rec.diffs : null, scopedOnly: !!ctx.sessionRules, where: ctx.sessionRules ? 'in this session' : 'in this conversation' });
  const opts = card.options.length ? card.options : (b.options || []).length ? [] : decisions(b);
  const first = opts.find((o) => !o.reject && !o.explicit);
  const bag = bagOf(ctx, b);
  const busy = !!bag.busy;
  const calls = b.calls || [];
  const shown = heading && heading !== cmd && !calls.length ? heading : '';
  const ownDiff = (tool.content || []).some((it) => it && it.type === 'diff');
  // a word with a rejection, where the host can send one
  const word = ctx.rejectWord && opts.some((o) => o.reject);
  return html`<div class="bxc-perm" data-pid=${b.pid || ''}>
    <div class="bxc-q">${shown ? html`<span class="bxc-facts bxc-wrap"><b><bx-icon name="warning"></bx-icon>${card.lead}</b><span class="bxc-ptitle">${shown}</span>${placeView(b, ctx)}</span>` : html`<b><bx-icon name="warning"></bx-icon>${card.lead}</b> ${placeView(b, ctx)}`}
      ${card.label && card.label !== shown ? html`<div class="bxc-desc">${card.label}</div>` : nothing}</div>
    ${calls.length ? html`<ul class="bxc-calls">${calls.map((c) => html`<li class="bxc-mono">${c}</li>`)}</ul>` : nothing}
    ${cmd ? commandView(cmd, ctx) : card.raw ? html`<pre class="bxc-cmd">${card.raw}</pre><div class="bxc-metarow"><span></span>${prettyView(() => tool.rawInput, `Asks to run: ${heading || tool.name || 'a tool'}`)}</div>` : nothing}
    <div class="bxc-pbody">${contentView(tool.content, b, ctx, heading)}${!ownDiff && rec && rec.diffs && rec.diffs.length ? diffsView(b, rec.diffs, ctx) : nothing}</div>
    ${card.description ? html`<div class="bxc-desc">${card.description}</div>` : nothing}
    ${can.answer ? html`${word ? html`<input class="bxc-txt bxc-word" placeholder=${`optional — tell ${nameOf(ctx)} why (sent with a rejection)`}
        .value=${bag.feedback || ''} @input=${(e) => { bag.feedback = e.target.value; }}>` : nothing}
      <div class="bxc-btns">${placed(opts, first).map((o) => optionButton(b, ctx, o, o === first, busy, word && o.reject ? () => { const fb = bag.feedback || ''; bag.feedback = ''; return fb; } : null))}</div>
      ${card.rule ? html`<div class="bxc-rulenote">${card.rule}.</div>` : nothing}
      ${hiddenNote(card, ctx)}${noteOf(b, ctx)}` : viewOnly(ctx)}
  </div>`;
}

// ---- several requests at once ---------------------------------------------------------------

// what the group keeps between draws, per host (ChatCtx): when each line was first shown, the person's ticks, what each
// armed control stood for (/vendor/chat/permgroup.js groupState) — never in the host's bag of a block, which may evict it:
// a tick the person took away must never come back by itself
const groups = new WeakMap();
const groupOf = (ctx) => {
  let st = groups.get(ctx);
  if (!st) groups.set(ctx, (st = { open: {} }));
  st.settledAt = ctx.settledAt ? ctx.settledAt() : 0; // the person's attention back: every control waits again
  return st;
};

// a control that allows something answers only the person's own click — the host's guard (ChatCtx.mayAllow: armed, on a
// window that has their attention, nothing drawn over it), else at least a real click — and never Enter
const mayClick = (ctx, e) => (ctx.mayAllow ? ctx.mayAllow(e) : !!e && e.isTrusted);
const noEnter = (e) => { if (e.key === 'Enter') e.preventDefault(); };

// answer some of the group's lines, one by one, oldest first, each with how(line) (the first answer wins: one answered
// meanwhile — by another client, by a rule — just fails and the rest go on)
async function answerLines(lines, pids, how, verdict, ctx, st) {
  if (st.busy) return;
  st.busy = true; ctx.repaint();
  try {
    for (const pid of pids) {
      const b = lines.find((l) => l.pid === pid);
      const a = b && how(b);
      if (a) await ctx.permit(b, { ...a, verdict, feedback: '' });
    }
  } finally { st.busy = false; ctx.repaint(); }
}

/**
 * permGroupView(lines, ctx): the requests of a session that wait at once
 * (two or more, oldest first — /vendor/chat/permgroup.js permGroup), as
 * one approval: how many, and where; a line each in a single approval's
 * words (ticked but a warned one, its own Deny, its detail a click away,
 * one that came later marked new); one Allow for the ticked ones, one
 * "Always allow ‹what›" per rule lines share, Deny for what was shown. The
 * host draws it where the first of them waits (ChatCtx.permGroup).
 */
export function permGroupView(lines, ctx) {
  const st = groupOf(ctx);
  const now = performance.now();
  // a new group (none waited at once a moment ago) starts afresh
  if (st.lines && !lines.some((l) => st.lines.includes(l.pid))) { for (const k of ['seen', 'ticks', 'standing', 'first', 'allowKey', 'allowAt']) delete st[k]; st.open = {}; }
  st.lines = lines.map((l) => l.pid);
  const s = groupState(lines, st, now);
  if (s.armsAt != null && st.timerAt !== s.armsAt) { // draw again when the next control arms
    clearTimeout(st.timer); st.timerAt = s.armsAt;
    st.timer = setTimeout(() => { st.timerAt = null; ctx.repaint(); }, Math.max(0, s.armsAt - now) + 5);
  }
  const can = canOf(ctx), busy = !!st.busy;
  const name = nameOf(ctx);
  const allow = (e) => { if (!mayClick(ctx, e)) return; const at = groupState(lines, st, performance.now()); if (at.allow.armed) answerLines(lines, at.allow.pids, allowAnswer, 'allow', ctx, st); };
  const denyAll = () => { const at = groupState(lines, st, performance.now()); answerLines(lines, at.deny.pids, denyAnswer, 'reject', ctx, st); };
  const always = (e, a) => {
    if (!mayClick(ctx, e)) return;
    const at = groupState(lines, st, performance.now()).standing.find((x) => x.key === a.key);
    if (at && at.armed) answerLines(lines, [at.via.pid], () => ({ optionId: at.via.optionId }), 'allow', ctx, st);
  };
  const lineAlways = (e, r) => {
    if (!mayClick(ctx, e)) return;
    const at = groupState(lines, st, performance.now()).rows.find((x) => x.pid === r.pid);
    if (at && at.armed && at.always) answerLines(lines, [r.pid], () => ({ optionId: at.always.optionId }), 'allow', ctx, st);
  };
  const tick = (r, on) => { st.ticks[r.pid] = on; ctx.repaint(); };
  const toggle = (r) => { st.open[r.pid] = !st.open[r.pid]; ctx.repaint(); };
  const where = ctx.where ? ctx.where() : '';
  return html`<div class="bxc-perm bxc-pgroup" data-pid=${lines[0].pid} data-count=${lines.length} role="group" aria-label=${groupWords(lines.length, name, where)}>
    <div class="bxc-q"><b><bx-icon name="warning"></bx-icon>${groupWords(lines.length, name)}</b>${where ? html`<span class="bxc-pgwhere bxc-mono">${where}</span>` : nothing}</div>
    <ul class="bxc-pglines">${s.rows.map((r) => html`<li class="bxc-pgline ${r.late ? 'bxc-pglate' : ''}" ?data-caution=${!!r.caution} data-pid=${r.pid} data-armed=${r.armed ? 'yes' : 'no'} ?data-late=${r.late} ?data-ticked=${r.ticked}>
      <div class="bxc-pgrow">
        <input type="checkbox" .checked=${r.ticked} ?disabled=${!can.answer || busy} aria-label=${`${r.verb}: ${r.what}`} @change=${(e) => tick(r, e.target.checked)}>
        ${r.late ? html`<span class="bxc-pgnew" title="arrived after this approval was shown">new</span>` : nothing}
        <span class="bxc-pgverb">${r.verb}</span><span class="bxc-pgwhat bxc-mono" title=${r.what}>${r.what}</span>${placeView(r.b, ctx)}
        ${r.caution ? html`<bx-icon class="bxc-pgwarnic" name="warning" title=${r.caution}></bx-icon>` : nothing}
        <button class="bxc-pgmore" aria-expanded=${st.open[r.pid] ? 'true' : 'false'} title="what exactly it would do" @click=${() => toggle(r)}><bx-icon name=${st.open[r.pid] ? 'chevron-down' : 'chevron-right'}></bx-icon></button>
        ${can.answer ? html`<button class="bxc-deny" data-deny ?disabled=${busy} @click=${() => answerLines(lines, [r.pid], denyAnswer, 'reject', ctx, st)}>Deny</button>` : nothing}
      </div>
      ${r.caution ? html`<div class="bxc-pgcaution">${r.caution}</div>` : nothing}
      ${st.open[r.pid] ? lineDetail(r, ctx, can, busy, lineAlways) : nothing}
    </li>`)}</ul>
    ${can.answer ? html`<div class="bxc-btns bxc-pgbtns">
        <button class="bxc-deny" data-group-deny ?disabled=${busy || !s.deny.count} title="deny every request listed here — one that has only just appeared is left waiting" @click=${denyAll}>${s.deny.count === lines.length || !s.deny.count ? 'Deny all' : `Deny ${s.deny.count}`}</button>
        ${s.standing.map((a) => html`<button data-always=${a.key} data-armed=${a.armed ? 'yes' : 'no'} aria-disabled=${a.armed ? 'false' : 'true'} ?disabled=${busy}
          title=${`answers these ${a.count} and every later ${a.words} in this session without asking (xbind's session rule)`} @keydown=${noEnter} @click=${(e) => always(e, a)}>Always allow ${a.words}<span class="bxc-pgcount">${a.count}</span></button>`)}
        <button class="bxc-primary" data-group-allow data-armed=${s.allow.armed ? 'yes' : 'no'} aria-disabled=${s.allow.armed ? 'false' : 'true'} ?disabled=${busy}
          @keydown=${noEnter} @click=${allow}>${allowLabel(s.allow)}</button>
      </div>
      ${s.unticked ? html`<div class="bxc-note" data-unticked>${s.unticked === 1 ? 'One unticked request stays waiting' : `${s.unticked} unticked requests stay waiting`}: tick ${s.unticked === 1 ? 'it' : 'them'} or deny ${s.unticked === 1 ? 'it' : 'them'} on ${s.unticked === 1 ? 'its line' : 'their lines'}.</div>` : nothing}
      ${noteOf(lines[0], ctx)}` : viewOnly(ctx)}
  </div>`;
}

// a line opened: what exactly it would do — the command or the call's input, its preview, the agent's words — and its
// own "always" when it has one
function lineDetail(r, ctx, can, busy, lineAlways) {
  const b = r.b, tool = b.tool || {};
  const cmd = tool.command || commandOf({ kind: tool.kind, title: tool.title, name: tool.name, rawInput: tool.rawInput, id: b.callId });
  const card = permission(b, { name: nameOf(ctx), can, scopedOnly: !!ctx.sessionRules, where: ctx.sessionRules ? 'in this session' : 'in this conversation' });
  return html`<div class="bxc-pgdetail">
    ${cmd ? commandView(cmd, ctx) : card.raw ? html`<pre class="bxc-cmd">${card.raw}</pre>` : nothing}
    <div class="bxc-pbody">${contentView(tool.content, b, ctx, r.what)}</div>
    ${card.description && !r.caution ? html`<div class="bxc-desc">${card.description}</div>` : nothing}
    ${can.answer && r.always ? html`<div class="bxc-btns"><button data-line-always=${r.pid} data-armed=${r.armed ? 'yes' : 'no'} aria-disabled=${r.armed ? 'false' : 'true'} ?disabled=${busy}
      @keydown=${noEnter} @click=${(e) => lineAlways(e, r)}>${r.always.name}</button></div>${card.rule ? html`<div class="bxc-rulenote">${card.rule}.</div>` : nothing}` : nothing}
  </div>`;
}


// the plan approval (Claude's ExitPlanMode "Ready to code?", Codex's
// "Implement this plan?"): the plan as markdown, every choice the agent
// offers with its full label (they are modes — "clear context (37% used)",
// "bypass permissions" — not "remember this"), and, beside "keep planning",
// a box for what should change (the host sends it the way its agent takes it)
function planApprovalView(b, ctx) {
  const tool = b.tool || {};
  const heading = b.title || tool.title || 'Approve the plan?';
  const planMd = html`<div class="bxc-md bxc-plan-md" .innerHTML=${cached(b, 'plan', () => md(b.plan.text || '*(the agent sent no plan text)*'))}></div>`;
  if (b.by) {
    const opt = (b.options || []).find((o) => o.optionId === b.optionId);
    const kept = b.by === 'cancel' || !opt || /reject/.test(opt.kind || '');
    return html`<div class="bxc-perm bxc-plan-card bxc-settled" data-pid=${b.pid || ''}>
      <div class="bxc-q"><b>${kept ? 'Kept planning' : 'Plan approved'}</b>${opt && !kept ? html` — ${opt.name}` : nothing} <span class="bxc-settled-by">by ${whoOf(b.by)}</span></div>
      <details><summary class="bxc-muted">the plan</summary>${planMd}</details></div>`;
  }
  const can = canOf(ctx);
  const card = permission(b, { name: nameOf(ctx), can });
  const allows = card.options.filter((o) => !o.reject), rejects = card.options.filter((o) => o.reject);
  const first = allows.find((o) => !o.explicit);
  const bag = bagOf(ctx, b);
  return html`<div class="bxc-perm bxc-plan-card" data-pid=${b.pid || ''}>
    <div class="bxc-q"><b>${heading}</b>${card.planPath ? html`<div class="bxc-desc bxc-mono">${card.planPath}</div>` : nothing}</div>
    ${planMd}
    ${can.answer ? html`<div class="bxc-btns bxc-col">${allows.map((o) => optionButton(b, ctx, o, o === first, !!bag.busy))}</div>
      ${rejects.length ? html`<div class="bxc-reject">
        <textarea rows="2" placeholder=${ctx.feedbackHint || `Tell ${nameOf(ctx)} what to change (optional)`}
          .value=${bag.feedback || ''} @input=${(e) => { bag.feedback = e.target.value; }}></textarea>
        ${rejects.map((o) => optionButton(b, ctx, o, false, !!bag.busy, () => { const fb = bag.feedback || ''; bag.feedback = ''; return fb; }))}
      </div>` : nothing}
      ${hiddenNote(card, ctx)}${noteOf(b, ctx)}` : viewOnly(ctx)}
  </div>`;
}

// ---- a question ---------------------------------------------------------------------------

/**
 * askView(b, ctx): an ask block — a form (<bx-chat-form>), a page to open
 * with Done / Skip, or only its message (the next message answers it);
 * once answered, what was said and by whom.
 */
export function askView(b, ctx) {
  const q = question(b);
  const can = canOf(ctx);
  // who asks, then the question in the agent's own words
  const lead = (words) => html`<div class="bxc-q"><b><bx-icon name="question"></bx-icon>${words}</b></div>`;
  const message = () => (b.message ? html`<div class="bxc-qmsg bxc-md" .innerHTML=${cached(b, 'q', () => md(b.message))}></div>` : nothing);
  if (q.mode === 'url') {
    if (b.action) {
      const verb = b.action === 'accept' ? 'opened' : b.action === 'complete' ? 'done' : b.action === 'decline' ? 'skipped' : 'cancelled';
      return html`<div class="bxc-perm bxc-ask bxc-settled" data-eid=${b.eid || ''}>${b.message ? message() : lead('A page to open')}<div class="bxc-settled-by">${verb} by ${whoOf(b.by)}</div></div>`;
    }
    const busy = !!bagOf(ctx, b).busy;
    return html`<div class="bxc-perm bxc-ask" data-eid=${b.eid || ''} data-mode="url">
      ${lead(`${nameOf(ctx)} asks you to open a page`)}${message()}
      <div class="bxc-field">${q.url ? html`<a class="bxc-mono" href=${q.url} target="_blank" rel="noopener noreferrer">${q.url}</a>` : html`<span class="bxc-mono">${q.text}</span>`}</div>
      ${can.answer ? html`<div class="bxc-btns">
        <button class="bxc-primary" data-answer="accept" ?disabled=${busy} @click=${() => send(b, ctx, () => ctx.answer(b, { action: 'accept', content: {} }))}>Done</button>
        <button class="bxc-deny" data-answer="decline" ?disabled=${busy} @click=${() => send(b, ctx, () => ctx.answer(b, { action: 'decline' }))}>Skip</button>
      </div>${noteOf(b, ctx)}` : viewOnly(ctx)}
    </div>`;
  }
  if (q.mode === 'text') {
    return html`<div class="bxc-perm bxc-ask ${b.action ? 'bxc-settled' : ''}" data-eid=${b.eid || ''} data-mode="text">${b.action ? nothing : lead(`${nameOf(ctx)} asks`)}${message()}
      ${b.action ? html`<div class="bxc-settled-by">answered by ${whoOf(b.by)}</div>` : can.answer ? html`<div class="bxc-note">Your next message answers it.</div>` : viewOnly(ctx)}</div>`;
  }
  if (b.action) {
    const c = b.content || {};
    const verb = b.action === 'accept' ? 'answered' : b.action === 'decline' ? 'skipped' : 'cancelled';
    return html`<div class="bxc-perm bxc-ask bxc-settled" data-eid=${b.eid || ''}>${b.message ? message() : lead('A question')}
      ${b.action === 'accept' ? html`<ul class="bxc-answers">${q.fields.map((f) => answerLine(f, c))}</ul>` : nothing}
      <div class="bxc-settled-by">${verb} by ${whoOf(b.by)}</div></div>`;
  }
  return html`<div class="bxc-perm bxc-ask" data-eid=${b.eid || ''} data-mode="form">
    ${lead(`${nameOf(ctx)} asks`)}${message()}
    <bx-chat-form .block=${b} .ctx=${ctx} .fields=${q.fields} .readonly=${!can.answer}></bx-chat-form>
    ${noteOf(b, ctx)}
  </div>`;
}

function answerLine(f, c) {
  const v = c[f.key];
  const o = f.other ? c[f.other] : undefined;
  const shown = [Array.isArray(v) ? v.join(', ') : v, o].filter((x) => x != null && x !== '').join(' — ');
  return shown ? html`<li><span class="bxc-muted">${f.title || f.description || f.key}:</span> ${shown}</li>` : nothing;
}

/**
 * <bx-chat-form>: a question's form — each field with its choices (radios
 * or checkboxes, an option's description beside it), its "Other" box, a
 * field starting at its schema's default; Submit answers (the required
 * ones first), Skip declines — each in the block's own words when it has
 * them (`submit`, `skip`; `skip: ''` draws no Skip). Properties: block (the ask block), ctx,
 * fields (ask.js formFields), readonly. Its values live in the host's bag
 * for the block.
 */
export class BxChatForm extends LitElement {
  static properties = { block: { attribute: false }, ctx: { attribute: false }, fields: { attribute: false }, readonly: { type: Boolean }, _err: { state: true } };

  constructor() { super(); this.block = null; this.ctx = null; this.fields = []; this.readonly = false; this._err = ''; }

  createRenderRoot() { return this; } // light DOM: the stylesheet of the root it sits in

  get _bag() { const bag = bagOf(this.ctx, this.block); bag.vals ||= {}; return bag; }

  _set(key, value) { this._bag.vals[key] = value; this._err = ''; this.requestUpdate(); }

  /** values(): what the form would answer now. */
  values() { return formContent(this.fields || [], this._bag.vals); }

  async submit() {
    const content = this.values();
    const miss = missingRequired(this.fields || [], content);
    if (miss.length) { this._err = `Answer ${miss.join(', ')} first.`; return false; }
    return this._send({ action: 'accept', content });
  }

  skip() { return this._send({ action: 'decline' }); }

  async _send(answer) {
    const bag = this._bag;
    if (bag.busy) return false;
    bag.busy = true; this._err = ''; this.requestUpdate();
    try { return await this.ctx.answer(this.block, answer); } finally { bag.busy = false; this.requestUpdate(); }
  }

  render() {
    if (!this.block || !this.ctx) return nothing;
    const bag = this._bag, off = this.readonly || !!bag.busy;
    return html`${(this.fields || []).map((f) => this._field(f, bag.vals, off))}
      ${this._err ? html`<div class="bxc-note bxc-err">${this._err}</div>` : nothing}
      ${this.readonly ? viewOnly(this.ctx) : html`<div class="bxc-btns">
        <button class="bxc-primary" data-answer="accept" ?disabled=${off} @click=${() => this.submit()}>${this.block.submit || 'Submit'}</button>
        ${this.block.skip === '' ? nothing : html`<button class="bxc-deny" data-answer="decline" ?disabled=${off} @click=${() => this.skip()}>${this.block.skip || 'Skip'}</button>`}
      </div>`}`;
  }

  _field(f, vals, off) {
    const opt = (o, input) => html`<label class="bxc-opt">${input}<span><b>${o.title}</b>${o.description ? html` <span class="bxc-od">${o.description}</span>` : nothing}</span></label>`;
    const now = vals[f.key] ?? f.dflt; // untouched, a field shows its schema's default (formContent answers it)
    const name = `${this.block.k}-${f.key}`;
    let body;
    if (f.kind === 'radio') {
      body = f.options.map((o) => opt(o, html`<input type="radio" name=${name} ?disabled=${off} .checked=${now === o.value} @change=${() => this._set(f.key, o.value)}>`));
    } else if (f.kind === 'check') {
      const cur = Array.isArray(now) ? now : [];
      body = f.options.map((o) => opt(o, html`<input type="checkbox" ?disabled=${off} .checked=${cur.includes(o.value)}
        @change=${(e) => this._set(f.key, e.target.checked ? [...cur.filter((x) => x !== o.value), o.value] : cur.filter((x) => x !== o.value))}>`));
    } else if (f.kind === 'bool') {
      body = html`<label class="bxc-opt"><input type="checkbox" ?disabled=${off} .checked=${now === true} @change=${(e) => this._set(f.key, e.target.checked)}><span>yes</span></label>`;
    } else {
      body = html`<input class="bxc-txt" type=${f.kind === 'number' ? 'number' : 'text'} ?disabled=${off} .value=${now ?? ''} @input=${(e) => this._set(f.key, e.target.value)}>`;
    }
    return html`<div class="bxc-field" data-field=${f.key}>
      ${f.title ? html`<div class="bxc-fh">${f.title}${f.required ? ' *' : ''}</div>` : nothing}
      ${f.description ? html`<div class="bxc-fd">${f.description}</div>` : nothing}
      <div class="bxc-opts">${body}</div>
      ${f.other ? html`<input class="bxc-txt bxc-other" type="text" ?disabled=${off} placeholder=${f.otherHint || 'Other…'} .value=${vals[f.other] ?? ''} @input=${(e) => this._set(f.other, e.target.value)}>` : nothing}
    </div>`;
  }
}
if (!customElements.get('bx-chat-form')) customElements.define('bx-chat-form', BxChatForm);

// ---- signed out ---------------------------------------------------------------------------

/**
 * signinView(b, ctx): a signin block — the agent is signed out and a turn
 * waits for that. The kit says so; how to sign in is the host's
 * (ChatCtx.signin: its guided flow, its buttons), drawn inside the card.
 */
export function signinView(b, ctx) {
  const own = ctx.signin ? ctx.signin(b) : null;
  return html`<div class="bxc-signin" data-provider=${b.provider || ''}>
    <span class="bxc-q"><bx-icon name="warning"></bx-icon>Not signed in to ${b.provider || nameOf(ctx)}.</span>
    ${own ?? (b.command ? html`<span class="bxc-muted bxc-mono">${b.command}</span>` : nothing)}
  </div>`;
}
