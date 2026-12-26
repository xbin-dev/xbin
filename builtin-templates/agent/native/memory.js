// native/memory.js — a conversation's memory blocks as rows: a key and how
// what it says begins; a tap opens one in place, with the caret in it, and
// leaving it (another row, Back, Done) saves it, as on the web. A change and a
// delete can be taken back. The web's half: conv-panel.js.
//
//   memoryScreens   {memory}, for native/tools.js's stack
import { html, repeat, nothing } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { ctx } from './ui.js';
import { act, again, asks, can, failed, load, may, offerUndo, refreshRun, runTitle, waiting } from './screen-kit.js';

const text = (v) => (typeof v === 'string' ? v : JSON.stringify(v, null, 2));

function memoryTpl(s) {
  load(s, async () => { s.memory = await actions.memory(s.run); });
  const entries = Object.entries(s.memory || {}).sort(([a], [b]) => a.localeCompare(b, undefined, { numeric: true })), writer = may(s.run), rich = can('row', 5);
  const put = async (key, value) => { await actions.setMemory(s.run, key, value); s.memory = { ...s.memory, [key]: value }; refreshRun(); };
  const gone = async (key) => { await actions.deleteMemory(s.run, key); const { [key]: _, ...rest } = s.memory; s.memory = rest; refreshRun(); };
  // leave: what was typed into the open one is saved; an empty new one is forgotten
  const leave = act(s, async () => {
    const o = s.at;
    s.at = null;
    if (!o) return;
    const key = o.fresh ? String(o.key || '').trim() : o.key;
    if (!key || (o.fresh && !o.value.trim())) return;
    if (!o.fresh && o.value === text(s.memory[key])) return;
    const had = Object.prototype.hasOwnProperty.call(s.memory || {}, key), was = had ? s.memory[key] : null;
    await put(key, o.value);
    offerUndo(s, had ? 'Saved' : `Added ${key}`, () => (had ? put(key, was) : gone(key)), 'check');
  });
  s.flush = () => { leave(); }; // Back saves it too (native/main.js)
  const open = (key) => () => { const go = () => { s.at = { key, value: text(s.memory[key]), n: (s.opens = (s.opens || 0) + 1) }; ctx.paint(); }; if (s.at) leave().then(go); else go(); };
  const remove = (key) => act(s, async () => {
    const was = s.memory[key];
    if (s.at && s.at.key === key) s.at = null;
    await gone(key);
    offerUndo(s, `Deleted ${key}`, () => put(key, was), 'trash');
  });
  const o = s.at, fresh = o && o.fresh, taken = fresh && o.key && Object.prototype.hasOwnProperty.call(s.memory || {}, o.key.trim());
  const press = can('actions', 3) ? 'press' : nothing, plain = can('field', 3);
  const value = () => html`<field kind="multiline" ?plain=${plain} minLines=${plain ? 2 : nothing} maxLines=${plain ? 0 : nothing} value=${o.value} focus=${fresh ? nothing : `m-${o.n}`} placeholder="What to remember" @input=${(e) => { o.value = e.value; }}/>`;
  const row = ([k, v]) => {
    if (o && !fresh && o.key === k) {
      return html`<row title=${k} mono="title" icon="database">${value()}</row>`;
    }
    const said = text(v);
    return html`<row title=${k} mono="title" icon="database" subtitle=${said || 'empty'} subtitleLines=${can('row', 3) ? 4 : nothing} @tap=${writer ? open(k) : nothing}>
      ${writer ? html`<actions full menu=${press}><button icon="trash" role="destructive" confirm=${asks({ title: `Delete ${k}?`, label: 'Delete', destructive: true })} @tap=${remove(k)}>Delete</button>
        <button icon="copy" copy=${said}>Copy</button></actions>`
        : html`<actions menu=${press}><button icon="copy" copy=${said}>Copy</button></actions>`}
    </row>`;
  };
  const add = () => { const go = () => { s.at = { fresh: true, key: '', value: '', n: (s.opens = (s.opens || 0) + 1) }; ctx.paint(); }; if (s.at) leave().then(go); else go(); };
  return html`<screen title="Memory" subtitle=${runTitle(s.run)} style="list" refreshable @refresh=${again(s)}>
    ${writer ? html`<toolbar>${o ? html`<button role="primary" shortcut="cmd+s" @tap=${leave}>Done</button>` : html`<button icon="plus" @tap=${add}>Add</button>`}</toolbar>` : nothing}
    ${failed(s, again(s))}
    ${!s.memory ? (s.err ? nothing : waiting(4)) : html`
      ${fresh ? html`<section>
        <field label="Key" ?inline=${plain} align=${plain ? 'start' : nothing} ?plain=${plain} value=${o.key} capitalize="none" correct=${false} submit="next" focus=${`k-${o.n}`} error=${taken ? 'There is one already: this replaces it' : nothing}
          @input=${(e) => { const was = !!taken; o.key = e.value; if (Object.prototype.hasOwnProperty.call(s.memory || {}, e.value.trim()) !== was) ctx.paint(); }}/>
        ${value()}
      </section>` : nothing}
      <list style=${rich ? 'plain' : nothing}>${entries.length ? repeat(entries, ([k]) => k, row)
        : fresh ? nothing : html`<empty icon="database" title="Nothing kept yet">${writer && can('empty', 2) ? html`<button icon="plus" @tap=${add}>Add</button>` : nothing}</empty>`}</list>`}
  </screen>`;
}

export const memoryScreens = { memory: memoryTpl };
