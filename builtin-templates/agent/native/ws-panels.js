// native/ws-panels.js — what a workspace agent's native view shows beside
// its conversation (D233), each drawn with the vocabulary's own lists and
// sheets over the store the web page shares (ws/store.js): Sessions; the
// tile agents at work; "What can it do?"; the notebook; one tool call in
// full. What the session uses — its scope, model and context — is
// native/ws-uses.js. The words are ws/words.js. Nothing here grants, pauses
// or resumes.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ui, ctx, fmtN } from './ui.js';
import { has, ico, tone, showCard } from './ws-chat.js';
import { modelName } from '/vendor/chat/model-name.js';
import { W, sessionRow, day, pageTag, pageClosed } from '../ws/words.js';
import { DOCS, TIPS } from '../ws/head-words.js';
import * as dock from '../ws/dock.js';

let st = null;
export function bind(store) { st = store; }

const close = () => { st.S.pop = ''; st.S.ses.renaming = null; ctx.paint(); };
// a sheet's two buttons where the thumb is (toolbar rev 2: the bottom bar), else in its bar
export const barTpl = (cancel, primary) => (has('toolbar', 2)
  ? html`<toolbar place="bottom">${cancel}${primary}</toolbar>`
  : html`<toolbar>${cancel}${primary}</toolbar>`);

// ---- sessions -----------------------------------------------------------------------------------

/** sessionsSheet(): Main first and always there, the others with their scope, model and status; New session, Rename, Archive; archived ones under Older. */
export function sessionsSheet() {
  const S = st.S;
  if (S.pop !== 'sessions') return nothing;
  const now = Date.now();
  const live = S.sessions.filter((x) => !x.archivedAt || x.id === S.sel);
  const old = S.sessions.filter((x) => x.archivedAt && x.id !== S.sel);
  const act = st.sessions;
  const bag = st.bag('rename');
  const row = (x) => {
    const w = sessionRow(x, now, modelName);
    if (S.ses.renaming === x.id) {
      return html`<field label="Name" value=${bag.name ?? w.name} submit="done" @input=${(e) => { bag.name = e.value; }} @submit=${() => act.rename(x.id, bag.name ?? w.name)}/>
        <button role="primary" @tap=${() => act.rename(x.id, bag.name ?? w.name)}>Save</button>
        <button role="plain" @tap=${() => act.renaming(null)}>Cancel</button>`;
    }
    // (the status leads the second line — a row's trailing `detail` is squeezed to a letter a line beside a long scope
    // on a phone)
    return html`<row title=${w.name} subtitle=${[w.status.word, ...w.scope].filter(Boolean).join(', ')}
        icon=${w.status.glyph ? ico(w.status.glyph) : nothing} tone=${tone(w.status.tone)} ?selected=${x.id === S.sel} @tap=${() => act.pick(x.id)}>
      <actions>
        <button icon="pencil" @tap=${() => { bag.name = undefined; act.renaming(x.id); }}>Rename</button>
        ${x.main ? nothing : x.archivedAt ? html`<button icon="archive" @tap=${() => act.archive(x.id, false)}>Restore</button>`
          : html`<button icon="archive" role="destructive" @tap=${() => act.archive(x.id, true)}>Archive</button>`}
      </actions>
    </row>`;
  };
  return html`<sheet open title="Sessions" detents=${['medium', 'large']} @dismiss=${close}>
    <screen title="Sessions" style="list">
      <toolbar><button icon="plus" @tap=${() => act.create()}>New session</button></toolbar>
      ${S.ses.err ? html`<notice tone="danger" text=${S.ses.err}/>` : nothing}
      <section>${repeat(live, (x) => x.id, row)}</section>
      ${old.length ? html`<section title=${`Older (${old.length})`} collapsible collapsed=${!bag.older} @toggle=${(e) => { bag.older = !e.collapsed; ctx.paint(); }}>${repeat(old, (x) => x.id, row)}</section>` : nothing}
    </screen>
  </sheet>`;
}

// ---- the tile agents at work (D313; the bar's control, ws.js) -----------------------------------------

/**
 * agentsSheet(): the session's tile agents that wait for the person or work —
 * those that wait first, each a card with its mark (D313) and its card's
 * words (ws/words.js agentCard: the tile, the coding agent, the status with
 * its running time, the last line) and two ways to it: Open — Answer when it
 * waits — (the app's own agent screen for its session: what the card's
 * button does) and Show in conversation (its card in the transcript; one on
 * an earlier page is reached by reading the earlier messages up to it).
 * Without `card`: a row each, the same words, the same two buttons.
 */
export function agentsSheet() {
  const S = st.S;
  if (S.pop !== 'agents') return nothing;
  const { list } = st.activeAgents();
  const open = (a) => { S.pop = ''; ctx.paint(); st.chrome(dock.openSession(a.session, a.tile)); };
  const item = ({ a, w }) => {
    const btns = html`<button role=${w.waits ? 'primary' : nothing} icon="external" ?disabled=${!a.session} @tap=${() => open(a)}>${w.button}</button>
      <button role="plain" @tap=${() => showCard(a)}>${W.showInConversation}</button>`;
    if (!has('card')) {
      return html`<section title=${w.title} footer=${a.session ? nothing : W.notOpenYet}>
        <row title=${w.word} subtitle=${[w.on ? `On ${w.on}` : '', w.line].filter(Boolean).join('. ') || nothing} detail=${w.harness} icon=${ico(w.glyph)} tone=${tone(w.tone)}/>${btns}</section>`;
    }
    return html`<card icon="box" title=${w.title} subtitle=${w.harness} badge=${w.word} tone=${w.waits ? 'warn' : nothing}
        note=${a.session ? (w.note || nothing) : W.notOpenYet} live=${has('card', 2) ? (w.waits ? 'needs' : 'agent') : nothing}>
      ${w.on ? html`<text style="footnote" tone="muted">${w.on}</text>` : nothing}
      ${w.line ? html`<text style="footnote">${w.line}</text>` : nothing}
      ${btns}
    </card>`;
  };
  return html`<sheet open title=${W.agentsTitle} detents=${['medium', 'large']} @dismiss=${close}>
    <screen title=${W.agentsTitle} style=${has('card') ? 'scroll' : 'list'}>
      ${repeat(list, (x) => x.a.id, item)}
    </screen>
  </sheet>`;
}

// ---- "What can it do?" ---------------------------------------------------------------------------

/** whatCanSheet(): what the agent can and can't do in this session's own numbers. With the agent's switch off (`off`): its sentence only. */
export function whatCanSheet() {
  const S = st.S;
  if (!S.whatCan) return nothing;
  const e = S.empty;
  const done = () => { S.whatCan = false; ctx.paint(); };
  return html`<sheet open title=${W.whatCanItDo} detents=${['medium', 'large']} @dismiss=${done}>
    <screen title=${W.whatCanItDo} style="list">
      ${!e ? html`<progress label="Loading…"/>` : e.off ? html`<section title=${e.heading || W.whatCanItDo} footer=${e.line || nothing}></section>` : html`
        <section title=${W.itCan}>${(e.can || []).map((x) => html`<row icon="check" tone="ok" title=${x}/>`)}</section>
        <section title=${W.itCant}>${(e.cant || []).map((x) => html`<row icon="xmark" title=${x}/>`)}</section>`}
    </screen>
  </sheet>`;
}

// ---- the notebook ("what the agent remembers") -----------------------------------------------------

/** notebookScreens(): the screens pushed for the notebook — its list, then the open page — each {key, tpl, back}. */
export function notebookScreens() {
  const S = st.S;
  if (S.view !== 'notebook') return [];
  const n = S.nb;
  const out = [{ key: 'nb', tpl: listTpl, back: () => st.notebook.close() }];
  if (n.open) out.push({ key: 'nb:' + n.open, tpl: pageTpl, back: () => st.notebook.list() });
  return out;
}

function listTpl() {
  const n = st.S.nb, act = st.notebook;
  const pages = n.pages || [];
  return html`<screen title="Notebook" style="list">
    <toolbar><button icon="plus" @tap=${() => act.add()}>Add a note</button></toolbar>
    ${n.err ? html`<notice tone="danger" text=${n.err}/>` : nothing}
    ${pages.length ? html`<section title=${`${pages.length} page${pages.length === 1 ? '' : 's'}`} tip=${{ text: TIPS.notebook, doc: DOCS.notebook }}>${repeat(pages, (p) => p.slug, (p) => {
      const c = pageClosed(p);
      const meta = [p.summary, [p.updatedBy ? `by ${p.updatedBy}` : '', day(p.updatedMs)].filter(Boolean).join(' ')].filter(Boolean).join(', ');
      return html`<row icon=${c.closed ? 'lock' : 'doc'} title=${p.title || p.slug} subtitle=${(c.closed ? c.why : meta) || nothing} badge=${pageTag(p)}
        tone=${c.closed ? 'warn' : nothing} ?disabled=${c.closed} ?nav=${!c.closed} @tap=${() => act.read(p.slug)}/>`;
    })}</section>` : html`<empty icon="doc" title="Nothing yet"/>`}
  </screen>`;
}

function pageTpl() {
  const n = st.S.nb, act = st.notebook, p = n.page;
  const fresh = n.open === '+';
  const editing = n.editing || fresh;
  const d = n.draft || (n.draft = {});
  const title = fresh ? 'Add a note' : p ? p.title || p.slug : 'Notebook';
  if (editing) {
    return html`<screen title=${title} style="form">
      <toolbar><button role="plain" ?disabled=${n.busy} @tap=${() => act.cancel()}>Cancel</button><button role="primary" ?disabled=${n.busy} ?busy=${n.busy} @tap=${() => act.save()}>Save</button></toolbar>
      ${n.err ? html`<notice tone="danger" text=${n.err}/>` : nothing}
      <section>
        <field label="Title" value=${d.title ?? (p ? p.title : '')} @input=${(e) => { d.title = e.value; }}/>
        <field kind="multiline" label="Text" value=${d.body ?? (p ? p.body || '' : '')} @input=${(e) => { d.body = e.value; }}/>
      </section>
    </screen>`;
  }
  if (!p) return html`<screen title=${title} style="scroll">${n.err ? html`<notice tone="danger" text=${n.err}/>` : html`<progress label="Loading…"/>`}</screen>`;
  const orgs = p.orgs || [];
  const meta = [p.updatedBy ? `edited by ${p.updatedBy}` : '', day(p.updatedMs), p.tile ? `about ${p.tile}${p.rev ? ' at ' + p.rev : ''}` : '', pageTag(p)].filter(Boolean).join(', ');
  return html`<screen title=${title} style="scroll">
    <toolbar>
      <button icon="pencil" @tap=${() => act.edit()}>Edit</button>
      <menu icon="ellipsis" label="More">
        <button icon="trash" role="destructive" confirm=${{ title: 'Delete this page?', message: 'The agent forgets it; its history is kept.', label: 'Delete', destructive: true }}
          @tap=${() => act.drop()}>Delete</button>
      </menu>
    </toolbar>
    ${n.err ? html`<notice tone="danger" text=${n.err}/>` : nothing}
    <text style="footnote" tone="muted">${meta}</text>
    ${orgs.length ? html`<disclosure title=${`Marked ${orgs.join(', ')}`}><text style="footnote" tone="muted">${TIPS.marks}</text></disclosure>` : nothing}
    <markdown source=${p.body || ''}/>
  </screen>`;
}

// ---- one tool call in full (a card's ↗: native/blocks.js pushes {kind: 'call'}) --------------------------

const findBlock = (blocks, id) => {
  for (const b of blocks || []) {
    if (b.id === id) return b;
    const hit = findBlock(b.kids, id) || findBlock(b.blocks, id);
    if (hit) return hit;
  }
  return null;
};

/** callScreens(): the calls opened in full over the conversation (ui.stack), each {key, tpl, back}. */
export function callScreens() {
  return ui.stack.filter((s) => s.kind === 'call').map((s, i) => ({
    key: `call:${i}:${s.id}`,
    back: () => { const j = ui.stack.indexOf(s); if (j >= 0) ui.stack.splice(j, 1); },
    tpl: () => {
      const b = findBlock(st.session.shown().blocks, s.id) || s.last;
      if (b) s.last = b;
      if (!b) return html`<screen title="Tool call" style="scroll"><empty title="Gone"/></screen>`;
      return html`<screen title=${b.headline} subtitle=${b.name} style="scroll">
        <text style="caption" tone="muted">Arguments</text>
        <code text=${b.args || '{}'} copy wrap/>
        <text style="caption" tone="muted">${`Result (${fmtN((b.result || '').length)} characters)`}</text>
        <code text=${b.result || ''} copy wrap/>
      </screen>`;
    },
  }));
}
