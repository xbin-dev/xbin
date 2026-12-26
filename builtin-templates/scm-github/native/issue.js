// native/issue.js — one issue: what it says, what was said, and an answer.
import { html, nothing, native } from '/vendor/xb-native.js';
import { s, paint, back, mark, loadView, leave, setState } from './state.js';
import { itemKey } from '../model/inbox.js';
import { readable } from '../model/pull.js';
import { write } from './write.js';
import { conversation, waitingFor, QUOTE } from './pull.js';

export function issue(e) {
  const v = s.views[itemKey(e)];
  if (!v) return waitingFor(e);
  const open = v.state === 'open', err = s.errs[itemKey(e)];
  return html`
    <screen title=${`#${v.number}`} subtitle=${v.repo} style="scroll" refreshable @refresh=${() => loadView(e)}>
      <toolbar><menu icon="ellipsis" label="More">
        ${v.can.close ? html`<button icon="check-circle" @tap=${() => setState(e, 'closed', 'completed')}>Close as done</button>
          <button icon="xmark" @tap=${() => setState(e, 'closed', 'not_planned')}>Close as not planned</button>` : nothing}
        ${v.can.reopen ? html`<button icon="refresh" @tap=${() => setState(e, 'open')}>Reopen</button>` : nothing}
        <button icon="mail" @tap=${() => { mark(e, true); back(); }}>Mark as unread</button>
        <divider/>
        <button icon="external" @tap=${() => leave(v.url)}>Open on GitHub</button>
        <button icon="share" @tap=${() => native.share({ url: v.url, text: v.title })}>Share…</button>
      </menu></toolbar>
      <toolbar place="bottom">
        <text style="caption" tone="muted">${open ? '' : 'Closed'}</text>
        <button icon="chat" style="filled" @tap=${() => write(e, { kind: 'comment' })}>Comment</button>
      </toolbar>
      <text style="title3" selectable>${v.title}</text>
      <row avatar=${{ name: v.author.login }} title=${v.author.login} titleLines="1" detailAt=${v.updated} detailPlace="title"
        chips=${[open ? { text: 'Open', tone: 'ok' } : { text: 'Closed', tone: 'accent' }, ...(v.labels ?? []).map((t) => ({ text: t }))]}/>
      ${err ? html`<notice tone="danger" text=${err} @dismiss=${() => { delete s.errs[itemKey(e)]; paint(); }}/>` : nothing}
      ${v.body ? html`<section><markdown source=${readable(v.body)} selectable selectionMenu=${QUOTE} @selection=${(x) => write(e, { kind: 'comment', quote: x.text })}/></section>` : nothing}
      ${conversation(e, v)}
    </screen>`;
}
