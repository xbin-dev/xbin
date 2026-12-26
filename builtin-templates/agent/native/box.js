// native/box.js — the message box of the template's own view (D426): one box
// over the transcript's end, and everything in it — what the next message is
// about and what is queued as chips, the files, the words, and in its row
// what it goes to: the model, the effort, the sandbox, a coding agent's mode,
// how full the context is once that matters. The mic where Send is while it
// is empty. Quick replies stand above it when the agent asked something a tap
// can answer, or the person stopped it.
//
// An app from before the box draws native/chat.js's composer.
import { html, nothing } from '/vendor/xb-native.js';
import { ctx, fail, guard, clip, draftKey, draftOf, setDraft, clearer } from './ui.js';
import { MAX_ATTACH, fmtBytes } from '../model/actions.js';
import { steerWords } from '../model/harness-ask.js';
import { wasStopped, GO_ON } from '../model/waits.js';
import { repliesOf, chipWords } from '../model/quote.js';
import { controlsTpl } from './head.js';
import { hostedComposer } from './hosted.js';
import { slashOf, typed } from './commands.js';
import { caret, takeCaret, quoteAt, dropQuote, said } from './said.js';

const Q = 'queued:', QUOTE = 'quote';

/** boxTpl(v, t, {extra, last, waits, focus}): v null: a new conversation's. last: the agent's last words, for their quick replies. */
export function boxTpl(v, t, { extra = [], last = '', waits = 0, focus = '' } = {}) {
  const app = ctx.app, c = v ? hostedComposer(app.rules.composer(v, app.HOME), v) : app.rules.composer(v, app.HOME);
  const xs = ctx.ext.composer(v, t) || [];
  const agent = xs.flatMap((x) => x.slash || []), talk = !v || app.rules.access(v).talk;
  const place = v ? v.run.id : 'home', key = draftKey(), draft = draftOf(key);
  const files = app.attach.here(place).map((a) => ({ id: String(a.key), name: a.err ? `${a.name}: ${a.err}` : a.name, mime: a.type || '', ...(a.state === 'up' ? { progress: 0 } : {}) }));
  const queued = v ? app.session.queued() : [], qw = steerWords(v, { native: true }), about = quoteAt(key);
  const chips = [...(about ? [{ id: QUOTE, label: chipWords(about), icon: 'quote' }] : []),
    ...queued.map((q) => ({ id: Q + q.id, label: `${qw ? cap(qw.label) : 'Queued'}: ${clip(q.text || 'files', 32)}`, icon: 'clock' }))];
  const slash = slashOf(v, agent, c.disabled);
  const replies = !v || !talk || c.disabled || c.busy || waits || draft || about ? []
    : wasStopped(v) ? [{ id: GO_ON, label: 'Go on' }] : repliesOf(v.run.status === 'waiting_input' ? v.run.result : last).map((r) => ({ id: r.label, label: r.label }));
  // (short, as the box is one line: what a message does to a request that waits, else whom it is for)
  const ps = (v && v.run.status === 'waiting_input' && v.run.pendingState) || {};
  const placeholder = c.disabled || !v ? c.placeholder : ps.kind === 'approval' ? 'Or say what to do instead' : ps.kind === 'question' ? 'Or answer in words' : c.busy ? 'Steer it…' : c.placeholder;
  const send = (text) => typed(v, text, key, agent) || app.send(said(text, key), () => { clearer(key)(); dropQuote(key); });
  return html`<composer style="box" ?dictate=${talk && !c.disabled} value=${draft} placeholder=${placeholder} ?busy=${c.busy} ?disabled=${c.disabled} focus=${[focus, caret()].filter(Boolean).join('-') || nothing}
      attachments=${files} slash=${slash.length ? slash : nothing} upload=${talk ? app.uploadTarget() : nothing} context=${chips.length ? chips : nothing} replies=${replies.length ? replies : nothing}
      @input=${(e) => setDraft(e.value, key)} @send=${(e) => send(e.value)} @stop=${stop} @reply=${(e) => app.send(e.id)}
      @context=${(e) => (e.id === QUOTE ? takeCaret() : takeBack(e.id.slice(Q.length), queued, key))}
      @remove-context=${(e) => (e.id === QUOTE ? dropQuote(key) : guard(() => app.session.removeQueued(Number(e.id.slice(Q.length)) || e.id.slice(Q.length)))())}
      @uploaded=${uploaded(place)} @remove=${(e) => app.attach.remove(+e.id)}>
    ${v && !talk ? nothing : controlsTpl(v, extra)}
    ${xs.map((x) => (x.tpl ? x.tpl() : nothing))}
  </composer>`;
}
const cap = (s) => String(s || '').replace(/^./, (x) => x.toUpperCase());

// a queued message tapped: back in the box, to be changed and sent again
const takeBack = guard(async (id, queued, key) => {
  const q = queued.find((x) => String(x.id) === id);
  await ctx.app.session.removeQueued(q ? q.id : id);
  if (q && q.text) setDraft([q.text, draftOf(key)].filter(Boolean).join('\n\n'), key);
  takeCaret();
});

// Stop interrupts the run; what was still queued comes back into the box.
const stop = guard(async () => {
  const k = draftKey(), text = await ctx.app.stop();
  if (text) setDraft([text, draftOf(k)].filter(Boolean).join('\n\n'), k);
});

/** uploaded(place): the app put a picked file where the box said (PUT /runs/{id}/upload; before a conversation is there, its draft) and hands over the answer: a chip of the place it was picked in. */
export const uploaded = (place) => (e) => {
  const r = e.response || {}, a = ctx.app.attach;
  if (r.path) { a.uploaded({ name: e.name, size: r.bytes || 0, type: r.mime || '', path: r.path, at: place }); return; }
  // over the cap (413): a chip that holds Send until it is removed; any other failure is said
  if (!/413|too large|over 16/i.test(JSON.stringify(r))) { fail(`${e.name}: ${r.error || 'upload failed'}`); return; }
  a.items.push({ key: ++a.seq, name: e.name, size: MAX_ATTACH + 1, type: '', state: 'bad', err: `too large (max ${fmtBytes(MAX_ATTACH)})`, at: place });
  a.changed();
};
