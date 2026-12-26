// native/pull.js — one pull request: how it stands, its checks (what failed
// first, all of them folded once green), who reviewed it, its description,
// files, what was said; and in the bar the one thing to do about it now.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { s, paint, set, push, back, mark, loadView, loadFiles, leave, act, merge, rerun, draft, review, setState } from './state.js';
import { write } from './write.js';
import { fileRow } from './files.js';
import { itemKey } from '../model/inbox.js';
import { stateOf, METHOD, mergeAsk, checksHead, CHECK, took, REVIEW, holds, nextAct, readable, fileName } from '../model/pull.js';
import { count } from '../model/inbox.js';

export const QUOTE = [{ id: 'quote', label: 'Quote', icon: 'quote' }];

// --- what a person decides ---------------------------------------------------------------
const askMerge = async (it, p, method) => {
  const m = METHOD[method];
  if (await native.choose({ ...mergeAsk(p, method), options: [{ id: 'go', label: m.short, icon: 'branch' }] })) merge(it, method);
};
async function approve(it, p) {
  const a = await native.choose({ title: `Approve #${p.number}?`, message: p.title, options: [{ id: 'approve', label: 'Approve', icon: 'check-circle' },
    { id: 'words', label: 'Approve with a comment…', icon: 'chat' }, { id: 'changes', label: 'Ask for changes…', icon: 'pencil' }] });
  if (a === 'approve') act('approve', it, () => review(it, 'approve'), `Approved #${p.number}`);
  else if (a) write(it, { kind: a === 'words' ? 'approve' : 'changes' });
}
async function close(it, p) {
  if (await native.choose({ title: `Close #${p.number} without merging?`, message: p.title, options: [{ id: 'close', label: 'Close', role: 'destructive' }] })) setState(it, 'closed');
}

function primary(it, p) {
  const n = nextAct(p, s.inbox?.login);
  const busy = !!s.busy;
  if (!n) return nothing;
  if (n.id === 'merge') {
    return html`<menu label="Merge" style="filled" role="primary" ?disabled=${busy} @tap=${() => askMerge(it, p, p.merge.default)}>
      ${p.merge.methods.map((m) => html`<button icon=${METHOD[m].icon} @tap=${() => askMerge(it, p, m)}>${METHOD[m].label}</button>`)}</menu>`;
  }
  const run = { approve: () => approve(it, p), ready: () => draft(it, false), rerun: () => rerun(it) }[n.id];
  return html`<button label=${n.label} style="filled" ?busy=${busy} @tap=${run}/>`;
}

const more = (it, p) => html`
  <menu icon="ellipsis" label="More">
    ${p.can.review ? html`<button icon="pencil" @tap=${() => write(it, { kind: 'changes' })}>Ask for changes…</button>` : nothing}
    ${p.can.ready ? html`<button icon=${p.draft ? 'eye' : 'pencil'} @tap=${() => draft(it, !p.draft)}>${p.draft ? 'Ready for review' : 'Turn into a draft'}</button>` : nothing}
    ${p.can.rerun ? html`<button icon="refresh" @tap=${() => rerun(it)}>Run failed checks again</button>` : nothing}
    <button icon="mail" @tap=${() => { mark(it, true); back(); }}>Mark as unread</button>
    <divider/>
    <button icon="external" @tap=${() => leave(p.url)}>Open on GitHub</button>
    <button icon="share" @tap=${() => native.share({ url: p.url, text: p.title })}>Share…</button>
    ${p.can.close ? html`<divider/><button icon="xmark" role="destructive" @tap=${() => close(it, p)}>Close…</button>` : nothing}
    ${p.can.reopen ? html`<divider/><button icon="refresh" @tap=${() => setState(it, 'open')}>Reopen</button>` : nothing}
  </menu>`;

// --- the parts -----------------------------------------------------------------------------
function checksSection(it, p) {
  const h = checksHead(p.checks), k = `${itemKey(it)} checks`;
  if (!h) return p.checks.error ? html`<section title="Checks"><notice tone="warn" text=${p.checks.error}/></section>` : nothing;
  const all = s.open[k] ?? h.open;
  const loud = p.checks.list.filter((c) => c.state === 'failed' || c.state === 'running' || c.state === 'queued');
  const quiet = p.checks.list.length - loud.length;
  const rows = !all ? [] : loud.length && s.open[`${k} all`] !== true ? loud : p.checks.list;
  return html`<section title="Checks">
    <row title=${h.title} icon=${h.icon} tone=${h.tone} live=${h.live ?? nothing} ?open=${all} @tap=${() => { s.open[k] = !all; paint(); }}/>
    ${repeat(rows, (c) => c.id, (c) => {
      const [icon, tone, word] = CHECK[c.state];
      return html`<row level="1" icon=${icon} tone=${tone} title=${c.name} titleLines="1" subtitle=${[c.group, c.words].filter(Boolean).join(': ') || nothing} subtitleLines="2"
        detail=${took(c) || word || nothing} nav @tap=${() => push({ kind: 'check', id: c.id })}/>`;
    })}
    ${all && loud.length && quiet && rows.length === loud.length ? html`<row level="1" icon="ellipsis" tone="muted" title=${`${quiet} more`} @tap=${() => { s.open[`${k} all`] = true; paint(); }}/>` : nothing}
  </section>`;
}

const reviewsSection = (p) => (p.people.length ? html`<section title="Reviews">
  ${repeat(p.people, (r) => r.login, (r) => {
    const [word, tone] = REVIEW[r.state] ?? [r.state, 'muted'];
    return html`<row avatar=${{ name: r.login }} title=${r.login} titleLines="1" badge=${word} badgeTone=${tone}/>`;
  })}
</section>` : nothing);

const FILES = 6;
function filesSection(it, p) {
  const k = itemKey(it), f = s.files[k], err = s.errs[`${k} files`];
  const title = `${count(p.files, 'file')}`;
  const openAt = (path) => push({ kind: 'files', path });
  if (err && !f) return html`<section title="Files"><notice tone="danger" text=${err}><button @tap=${() => loadFiles(it)}>Try again</button></notice></section>`;
  if (!f) return p.files ? html`<section title="Files" badge=${String(p.files)}><stack gap="l"><skeleton kind="row"/><skeleton kind="row"/></stack></section>` : nothing;
  if (!f.files.length) return nothing;
  return html`<section title=${title} badge=${`+${p.add} −${p.del}`} more="Read" @more=${() => openAt(f.files[0].path)}>
    ${repeat(f.files.slice(0, FILES), (x) => x.path, (x) => fileRow(x, p.thread, () => openAt(x.path)))}
    ${f.total > FILES ? html`<row icon="ellipsis" tone="muted" title=${`${f.total - FILES} more`} nav @tap=${() => set({ sheet: 'files' })}/>` : nothing}
  </section>`;
}

// said(it, c, here): one thing somebody said, with a way to answer it. One about a line says which, and a tap goes
// there; `here`: it stands under its file already.
export function said(it, c, here = false) {
  const rv = c.kind === 'review' ? REVIEW[c.state] : null;
  const where = !c.path ? null : here ? (c.line ? `Line ${c.line}` : 'An older line') : `${fileName(c.path)}${c.line ? `:${c.line}` : ''}`;
  const answer = (t) => write(it, { kind: 'comment', quote: t, ...(c.kind === 'review-comment' ? { replyTo: c.id, to: c.author.login } : {}) });
  return html`<row avatar=${{ name: c.author.login }} title=${c.author.login} titleLines="1" detailAt=${c.at} detailPlace="title"
      subtitle=${where ?? (rv ? rv[0] : nothing)} subtitleLines="1" mono=${where && !here ? 'subtitle' : nothing} @tap=${where && !here ? () => push({ kind: 'files', path: c.path }) : nothing}>
    ${c.body ? html`<markdown source=${readable(c.body)} selectable selectionMenu=${QUOTE} @selection=${(e) => answer(e.text)}/>` : nothing}
    <actions menu="press">
      <button icon="reply" tone="accent" @tap=${() => answer(c.kind === 'review-comment' ? '' : c.body)}>Reply</button>
      <button place="menu" icon="copy" copy=${c.body}>Copy</button>
      ${c.url ? html`<button place="menu" icon="external" @tap=${() => leave(c.url)}>Open on GitHub</button>` : nothing}
    </actions>
  </row>`;
}
export const conversation = (it, v) => (v.thread.length || v.earlier ? html`<section title="Conversation">
  ${v.earlier ? html`<row icon="external" tone="muted" title=${`${v.earlier} earlier on GitHub`} @tap=${() => leave(v.url)}/>` : nothing}
  ${repeat(v.thread, (c) => c.id, (c) => said(it, c))}
</section>` : nothing);

// waitingFor(it): the shape of what comes, or why it doesn't
export const waitingFor = (it) => {
  const err = s.errs[itemKey(it)];
  return html`<screen title=${`#${it.number}`} subtitle=${it.repo} style="scroll">
    ${err ? html`<notice tone="danger" text=${err}><button @tap=${() => loadView(it)}>Try again</button></notice>`
      : html`<skeleton lines="2"/><skeleton kind="row"/><skeleton lines="4"/><skeleton kind="row"/><skeleton kind="row"/>`}
  </screen>`;
};

export function pull(e) {
  const p = s.views[itemKey(e)];
  if (!p) return waitingFor(e);
  const st = stateOf(p), err = s.errs[itemKey(e)];
  const words = p.state === 'merged' ? `Merged${p.mergedBy ? ` by ${p.mergedBy}` : ''}` : holds(p) || (p.checks.state === 'pending' ? 'Checks run' : '');
  return html`
    <screen title=${`#${p.number}`} subtitle=${p.repo} style="scroll" refreshable @refresh=${() => { loadView(e); loadFiles(e); }}>
      <toolbar>${more(e, p)}</toolbar>
      <toolbar place="bottom">
        <button icon="chat" @tap=${() => write(e, { kind: 'comment' })}>Comment</button>
        <text style="caption" tone="muted">${words}</text>
        ${primary(e, p)}
      </toolbar>
      <text style="title3" selectable>${p.title}</text>
      <row avatar=${{ name: p.author.login }} title=${p.author.login} titleLines="1" subtitle=${`${p.head.ref} into ${p.base.ref}`} subtitleLines="2" mono="subtitle"
        detailAt=${p.ended || p.updated} detailPlace="title" chips=${[st, ...(p.labels ?? []).map((t) => ({ text: t }))]}/>
      ${err ? html`<notice tone="danger" text=${err} @dismiss=${() => { delete s.errs[itemKey(e)]; paint(); }}/>` : nothing}
      ${checksSection(e, p)}
      ${reviewsSection(p)}
      ${p.body ? html`<section title="Description"><markdown source=${readable(p.body)} selectable selectionMenu=${QUOTE} @selection=${(x) => write(e, { kind: 'comment', quote: x.text })}/>
        ${p.clipped ? html`<button role="plain" icon="external" @tap=${() => leave(p.url)}>The rest on GitHub</button>` : nothing}</section>` : nothing}
      ${filesSection(e, p)}
      ${conversation(e, p)}
    </screen>`;
}
