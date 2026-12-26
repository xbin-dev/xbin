// native/harness-ask.js — a coding harness asking and driven, in the native
// view (D147 §4.2.4, §4.2.5, §4.2.9, §4.2.10, §4.3.4, §4.3.12), the
// web's harness-ask.js and harness-controls.js in the chat family:
//   end       its permission request as an `approval` with the harness's own
//             options (reject first when it defaults to no; an option that
//             raises it to a bypass mode only for the owner, marked ⚠, and
//             confirmed by a second approval), the call and a `diff` preview,
//             the rule as its note, feedback with a rejection; a plan
//             approval with the plan as `markdown` above it; a question as a
//             `question` from the schema (url mode: the page as a link, then
//             Submit when done)
//   controls  in the composer's own row (native/head.js): the Model picker,
//             Mode (a menu: the adapter's modes, a bypass one confirmed and the
//             owner's only, the config options but the model — effort… — and
//             your Auto / Always approve) and Account (in a person's own
//             partition: the saved sign-in it uses — "using Work" — and a
//             switch to another, the default or the sandbox's own: D179)
//   main      Coding agent settings → your setting per harness, and your
//             Coding-agent sign-ins (native/harness-signins.js) (a screen)
//   composer  the placeholder while a turn runs, the harness's slash
//             commands, Interrupt and send, a steered message said
// The `end` seam answers only for a harness run parked on a permission or a
// question (the login park is the sign-in module's). Words:
// model/harness-ask.js.
import { html, nothing } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ui, ctx, guard, push, clip, fail, clearer } from './ui.js';
import { isHarness, harnessOf, nameOf } from '../model/harness.js';
import {
  permission, question, nativeSchema, nativeContent, patchOf, controls, settingOf, slashCommands,
  steerWords, steerTrack, ownerOf, modeConfirm, optionConfirm, alwaysWords, docked,
} from '../model/harness-ask.js';
import { barredWhy } from '../model/harness-homes.js';
import { accountOf } from '../model/harness-signins.js';
import { openSignins } from './harness-signins.js';
import { pickTpl } from './pick.js';
import { folds } from './caps.js';
import { answer as decided, cameUp } from './dock.js';

const confirming = new Map(); // park → the explicit option picked, until confirmed or not
const track = steerTrack();
let noteT = null;

const who = (v) => ({ owner: ownerOf(v, ctx.app.me), talk: ctx.app.rules.access(v).talk, name: nameOf(v.run.harness) });

// the call's tool row (its acp carries the backend's patches), searched in the held blocks
function acpOf(blocks, callId) {
  for (const b of blocks || []) {
    if (b.k === 'tool' && b.id === 'c' + callId) return b.acp || null;
    if (b.kids) { const a = acpOf(b.kids, callId); if (a) return a; }
  }
  return null;
}

// permit/answer never throw: a refusal (the ask is gone: 409) is said as the screen's notice
async function permit(runId, body) {
  const ok = await ctx.app.harness.permit(runId, body);
  if (!ok) fail(ctx.app.session.ui.approveNote(runId) || 'the verdict was not sent');
}
async function answer(runId, action, content, park) {
  const ok = await ctx.app.harness.answer(runId, action, content, park);
  if (!ok) fail(ctx.app.session.ui.approveNote(runId) || 'the answer was not sent');
}

ext.register({
  end(v, s) {
    const r = v.run;
    const ps = r.pendingState || {};
    if (folds() || !isHarness(r) || r.status !== 'waiting_input' || !ps.harness) return null; // (docked: waits)
    const w = who(v);
    if (ps.kind === 'approval') return approvalTpl(r, permission(ps, { ...w, acp: acpOf(s.blocks, ps.harness.callId) }), w);
    if (ps.kind === 'question') return questionTpl(r, question(ps), w);
    return null;
  },

  // waits: the same requests docked over the composer (D425) — a subagent's too: w.r is the run that asks
  waits(w, v) {
    if (!w.ps.harness) return null;
    const x = { owner: ownerOf(v, ctx.app.me), talk: ctx.app.rules.access(v).talk, name: nameOf(w.r.harness) };
    if (w.kind === 'permission') return dockedPermit(w, x);
    if (w.kind === 'question') return dockedQuestion(w, x);
    return null;
  },

  // main: Coding agent settings → your setting per harness (the main ⋯ menu: a phone's home bar
  // already holds the class, model, sandbox and Who answers pickers)
  main(before) {
    const app = ctx.app;
    app.harness.ensure();
    return app.harness.catalog.harnesses.some((h) => h.available)
      ? html`<button icon="agent" @tap=${() => { before(); push({ kind: 'harness-settings' }); }}>Coding agent settings</button>` : null;
  },

  controls(v, { fold = false } = {}) {
    const app = ctx.app;
    if (!v) return null;
    const h = harnessOf(v);
    if (!h) return null;
    app.harness.ensure();
    return controlsTpl(v, h, fold);
  },

  composer(v) {
    const h = v ? harnessOf(v) : null;
    if (!h) return null;
    const app = ctx.app;
    const w = steerWords(v, { native: true });
    const notes = h.steering ? track(v, app.session.shown().blocks, Date.now()) : track(null);
    clearTimeout(noteT);
    if (notes.length) noteT = setTimeout(() => ctx.paint(), Math.max(50, Math.min(...notes.map((n) => n.until)) - Date.now() + 20));
    return {
      // (the kit's words name the button beside it, an older xbind's by the name it had: its label says that itself)
      ...(w ? { placeholder: w.placeholder.replace(/ \((?:Interrupt and send sends it now|Send now interrupts)\)$/, '') } : {}),
      slash: app.rules.access(v).talk ? slashCommands(h) : [],
      // (in the box there is something to send first, and a steered message is in the conversation)
      tpl: folds() ? () => (w && w.busy && String(ui.draft || '').trim() ? html`<button icon="bolt" @tap=${sendNow}>Interrupt and send</button>` : nothing) : () => html`${w && w.busy ? html`<button icon="bolt" @tap=${sendNow}>Interrupt and send</button>` : nothing}
        ${notes.map((n) => html`<button icon="check" @tap=${() => {}}>${'steered: ' + clip(n.text, 40)}</button>`)}`,
    };
  },

  screen(s) {
    return s.kind === 'harness-settings' ? settingsScreen() : null;
  },
});

// --- docked (D425) -----------------------------------------------------------------------

const KIND_ICON = { execute: 'terminal', edit: 'pencil', delete: 'trash', move: 'arrow-right', fetch: 'globe', read: 'file', search: 'search', switch_mode: 'list-checks' };
const patchText = (d) => (d.text != null ? d.text : `${d.path}\n${patchOf(d)}`);

// a permission: the coding agent's own answers under all of what it would do. What raises it past asking is confirmed
// on the same place; a plan stands over its answers, and turning it down can say why.
function dockedPermit(w, x) {
  const p = permission(w.ps, { ...x, acp: acpOf(ctx.app.session.blocks(w.run) || [], w.ps.harness.callId) });
  if (!p) return null;
  const pick = confirming.get(p.park);
  if (pick) {
    return html`<approval title=${`${pick.name}?`} icon="warning" text=${optionConfirm(x.name, pick)}
      options=${[{ id: 'yes', label: pick.name, kind: 'allow_once' }, { id: 'no', label: 'Back', kind: 'reject_once' }]}
      @choose=${(e) => {
        if (e.id === 'yes') decided(w, () => { confirming.delete(p.park); return sent(ctx.app.harness.permit(w.run, { option: pick.id, park: p.park }), w.run); });
        else { confirming.delete(p.park); cameUp(w); ctx.paint(); }
      }}/>`;
  }
  const choose = (e) => {
    const o = p.options.find((y) => y.id === e.id);
    if (!o) return;
    if (o.explicit) { confirming.set(p.park, o); cameUp(w); ctx.paint(); return; }
    const fb = o.reject && e.feedback ? String(e.feedback).trim() : '';
    decided(w, () => sent(ctx.app.harness.permit(w.run, { option: o.id, park: p.park, ...(fb ? { feedback: fb } : {}) }), w.run));
  };
  const kind = (w.ps.harness.tool || {}).kind;
  const code = [p.command ? `$ ${p.command}` : '', p.raw || '', ...(p.preview || []).map(patchText)].filter(Boolean).join('\n\n');
  const note = x.talk ? [alwaysWords(w.ps, p), p.hidden ? `Only the owner may stop ${x.name} asking` : ''].filter(Boolean).join('. ') : 'Someone who may write here answers it.';
  return html`${p.plan && p.planText ? html`<card title="Plan" icon="list-checks"><markdown source=${p.planText}/></card>` : nothing}
    <approval title=${p.plan ? 'Go ahead with this plan?' : p.title || p.label || p.lead} icon=${p.plan ? 'list-checks' : KIND_ICON[kind] || 'shield'} text=${(!p.plan && [p.title && p.label !== p.title ? p.label : '', p.description].filter(Boolean).join('\n')) || nothing}
      code=${(!p.plan && code) || nothing} options=${x.talk ? p.options.map((o) => ({ id: o.id, label: o.name, kind: o.kind })) : []} note=${note || nothing}
      ?feedback=${x.talk && p.plan} @choose=${choose}/>`;
}
// permit and answer say whether they went; a refusal is an error the dock takes back
const sent = async (call, run) => { if (!await call) throw new Error(ctx.app.session.ui.approveNote(run) || 'The answer was not sent.'); };

function dockedQuestion(w, x) {
  const q = question(w.ps);
  if (!q) return null;
  if (!x.talk) return html`<notice tone="info" title=${q.message || `${x.name} asks`} text="Someone who may write here answers it."/>`;
  const reply = (action, content) => decided(w, () => sent(ctx.app.harness.answer(w.run, action, content, q.park), w.run));
  if (q.mode === 'url') {
    return html`<notice tone="info" title=${q.message || `${x.name} asks you to open a page`} text=${q.text || q.url}>
      <button icon="external" style="filled" @tap=${() => Promise.resolve(globalThis.xbin?.native?.open?.(q.url)).catch(() => fail(`Open ${q.url} in your browser.`))}>Open</button>
      <button @tap=${() => reply('accept', {})}>Done</button><button @tap=${() => reply('decline')}>Skip</button></notice>`;
  }
  const d = docked(q);
  return html`<question title=${q.message || `${x.name} asks`} style="rows" ?paged=${q.fields.length > 1} schema=${d.schema} other=${d.other || nothing}
    @submit=${(e) => reply('accept', d.content(e.content))} @skip=${() => reply('decline')}/>`;
}

// --- a permission request, a plan approval ----------------------------------------------

function approvalTpl(r, p, w) {
  if (!p) return null;
  const pick = confirming.get(p.park);
  if (pick) {
    return html`<approval title=${`Allow “${pick.name}”?`} text=${optionConfirm(w.name, pick)}
      options=${[{ id: 'yes', label: pick.name, kind: 'allow_once' }, { id: 'no', label: 'Back', kind: 'reject_once' }]}
      @choose=${guard(async (e) => { confirming.delete(p.park); if (e.id === 'yes') await permit(r.id, { option: pick.id, park: p.park }); })}/>`;
  }
  const text = [p.plan ? '' : p.label, p.command ? '$ ' + p.command : '', p.raw, p.description,
    p.hidden ? `${p.hidden === 1 ? 'One option' : `${p.hidden} options`} that would stop ${w.name} asking: only the owner may pick them.` : '',
    w.talk ? '' : 'View only: someone who may write here answers it.'].filter(Boolean).join('\n');
  const choose = guard(async (e) => {
    const o = p.options.find((x) => x.id === e.id);
    if (!o) return;
    if (o.explicit) { confirming.set(p.park, o); return; }
    const fb = o.reject && e.feedback ? String(e.feedback).trim() : '';
    await permit(r.id, { option: o.id, park: p.park, ...(fb ? { feedback: fb } : {}) });
  });
  return html`${p.plan && p.planText ? html`<markdown source=${p.planText}/>` : nothing}
    ${(p.preview || []).map((d) => (d.text != null ? html`<text mono text=${d.text}/>`
      : html`<diff files=${[{ path: d.path, status: 'modified', add: d.add, del: d.del }]} patch=${patchOf(d)}/>`))}
    <approval title=${p.title ? `${p.lead}: ${p.title}` : p.lead} text=${text}
      options=${w.talk ? p.options.map((o) => ({ id: o.id, label: o.name, kind: o.kind })) : []}
      note=${p.rule || nothing} ?feedback=${w.talk && (p.plan || !!p.reject)} @choose=${choose}/>`;
}

// --- a question ------------------------------------------------------------------------------

function questionTpl(r, q, w) {
  if (!q) return null;
  if (!w.talk) return html`<notice tone="info" title=${`${w.name} asks`} text=${q.message || 'a question'}/>`;
  const decline = guard(() => answer(r.id, 'decline', undefined, q.park));
  if (q.mode === 'url') {
    const open = (e) => Promise.resolve(globalThis.xbin?.native?.open?.(e.href)).catch(() => fail(`Open ${e.href} in your browser.`));
    return html`${q.url ? html`<markdown source=${`[${q.url}](${q.url})`} @link=${open}/>` : nothing}
      <question title=${q.message || `${w.name} asks you to open a page`}
        schema=${{ type: 'object', description: `Open ${q.text || 'the page'}, then Submit when you are done.`, properties: {} }}
        @submit=${guard(() => answer(r.id, 'accept', {}, q.park))} @skip=${decline}/>`;
  }
  return html`<question title=${q.message || `${w.name} asks`} schema=${nativeSchema(q.fields)}
    @submit=${guard((e) => answer(r.id, 'accept', nativeContent(q.fields, e.content), q.park))} @skip=${decline}/>`;
}

// --- mode, options, your setting ----------------------------------------------------------

function controlsTpl(v, h, fold = false) {
  const app = ctx.app;
  const entry = app.harness.find(h.provider);
  const w = who(v);
  const c = controls(h, entry, { ...w, talk: w.talk && !barredWhy(v.run) }); // one in the shared space: shown, not switched (model/harness-homes.js)
  const id = v.run.id;
  const s = entry ? settingOf(entry, app.harness.setting(entry.id)) : null;
  const set = (o, value) => (value !== o.value ? app.harness.setOptionOf(id, o.id, value) : null);
  // the model is a picker of its own (as the built-in's is); the other options fold into the Mode menu
  const model = c.talk ? c.options.find((o) => o.category === 'model') : null;
  const rest = c.talk ? c.options.filter((o) => o !== model) : [];
  // the account (D179, a person's own partition): "using Work", and a switch
  // to another saved sign-in, the default or the sandbox's own — the
  // coding agent resumes this conversation with it. One that can't be
  // switched to (refused, expired, none may go into this sandbox, a turn at
  // work) is shown, not selectable, with why; the one in use says so (D361)
  if (h.signin) app.harness.ensureSignins();
  const acc = c.talk ? accountOf(h, app.harness.signins) : { shown: false };
  const lead = acc.shown ? acc.busy || (acc.savedWhy ? `No saved sign-in goes in here: ${acc.savedWhy}` : '') : '';
  const inUse = (ch) => (ch.why || ch.inUse ? ` (${[ch.why, ch.inUse ? 'in use' : ''].filter(Boolean).join(', ')})` : '');
  return html`${model ? pickTpl({ label: model.name, icon: 'cpu', fold, value: String(model.value),
      options: model.choices.map((ch) => ({ value: String(ch.value), label: ch.name })),
      change: guard((e) => {
        const ch = model.choices.find((x) => String(x.value) === String(e.value));
        return ch ? set(model, ch.value) : null;
      }) }) : nothing}
    <menu icon="gear" label=${fold ? `Mode: ${c.mode.name || '—'}` : c.mode.name || 'Mode'}>
      ${c.modes.filter((m) => m.allowed || m.current).map((m) => html`<button icon=${m.current ? 'check' : m.explicit ? 'warning' : nothing}
        confirm=${m.explicit && !m.current ? { title: modeConfirm(c.name, m), label: 'Switch', destructive: true } : nothing}
        @tap=${guard(() => (m.current ? null : app.harness.setMode(id, m.id)))}>${m.name}</button>`)}
      ${rest.map((o) => html`<divider/>${o.choices.map((ch) => html`<button icon=${ch.value === o.value ? 'check' : nothing}
        @tap=${guard(() => set(o, ch.value))}>${`${o.name}: ${ch.name}`}</button>`)}`)}
      ${s ? html`<divider/>${s.choices.filter((x) => !x.disabled).map((x) => html`<button icon=${s.value === x.value ? 'check' : nothing}
        @tap=${guard(() => (s.value === x.value ? null : app.harness.setSetting(s.provider, x.value)))}>${`New ones: ${x.label}`}</button>`)}` : nothing}
    </menu>
    ${acc.shown ? html`<menu icon="key" label=${fold ? `Account: ${acc.label || '—'}` : acc.label || 'Account'}>
      ${lead ? html`<button disabled>${lead}</button><divider/>` : nothing}
      ${acc.choices.map((ch) => html`<button icon=${ch.current ? 'check' : nothing} ?disabled=${ch.disabled && !ch.current}
        @tap=${guard(() => (ch.current || ch.disabled ? null : app.harness.pickSignin(id, ch.value)))}>${ch.label + inUse(ch)}</button>`)}
      ${acc.warn ? html`<divider/><button icon="warning" @tap=${openSignins}>${acc.warn}</button>` : nothing}
      <divider/><button icon="key" @tap=${openSignins}>Saved sign-ins…</button>
    </menu>` : nothing}`;
}

function settingsScreen() {
  const app = ctx.app;
  app.harness.ensure();
  const list = app.harness.catalog.harnesses.filter((h) => h.available || app.harness.modes[h.id]);
  return html`<screen title="Coding agent settings" style="form">
    <section title="New conversations start with" tip=${{ text: 'Your new conversations with a coding agent, and the ones the agent starts for you. An open one’s mode is in its composer.', doc: '/docs/agent-settings.md#coding-agents' }}>
      ${list.length ? list.map((h) => {
        const s = settingOf(h, app.harness.setting(h.id));
        return s.canAuto
          ? html`<picker label=${s.name} style="segmented" value=${s.value} options=${s.choices.map((x) => ({ value: x.value, label: x.label }))}
              @change=${guard((e) => app.harness.setSetting(h.id, e.value))}/>`
          : html`<row title=${s.name} detail="Always approve"/>`;
      }) : html`<row title="No coding agent is available" subtitle=${app.harness.error || 'No sandbox manager offers one'}/>`}
    </section>
    <section>
      <row title="Coding-agent sign-ins" icon="key" nav @tap=${openSignins}/>
    </section>
    ${ui.err ? html`<section><notice tone="danger" text=${ui.err}/></section>` : nothing}
  </screen>`;
}

// sendNow: the composer's text, interrupting the running turn (the web's ⌘/Ctrl+Enter).
const sendNow = guard(async () => {
  const text = String(ui.draft || '');
  if (!text.trim()) { fail('Write the message first.'); return; }
  await ctx.app.send(text, clearer(), { interrupt: true });
});

// A coding agent's card in its parent's chat draws its child's park with
// these (native/harness-child.js): r is the child's run, so the answer is the child's.
export { approvalTpl as permissionTpl, questionTpl };
