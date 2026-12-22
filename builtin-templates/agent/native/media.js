// native/media.js — the images an agent looked at (D398), in the app: what
// a call's opened card shows of them, one of them large with the newer and
// the older beside it, and Recent media, the gallery of a conversation's
// (the web's page-media.js and xbind's chat kit; the rules: model/media.js).
//
// Drawn with the vocabulary there is. A picture is the version the call
// showed (`v=`), a sized copy in the cards and the grid, the file itself in
// the large view, whose tap opens the app's own viewer (`image preview`:
// zoom, share, save). Two things the vocabulary can't do: a `toolcard`'s
// line holds words only (its chips), so the picture's size is a chip and the
// thumbnail is inside the card; and an `image` can't say why it drew
// nothing, so the large view asks the route once and says it.
//
//   sizeChip(b)      the chip of a call that showed pictures (null: none)
//   shotsTpl(b)      an opened card's pictures
//   openMedia(run)   push the gallery; mediaCount(run) how many it has
//   mediaScreens     {media, shot}, for native/tools.js's stack
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ctx, push, thumb, raw, guard } from './ui.js';
import { WORDS, PATH_ONLY, imagesOf, mediaItems, sizeOf, factsOf, standingWords } from '../model/media.js';
import { nameOf } from '../model/harness.js';
import { homeFetch } from '../model/home-api.js';

const can = (name, n = 1) => { try { return !!native.supports?.(name, n); } catch { return false; } };

// a picture's address: a copy at most w pixels wide (a WebP isn't scaled there), or the file — of the version shown
const src = (img, w = 0) => (w && img.mime !== 'image/webp' ? thumb(img.run, img.path, w) : raw(img.run, img.path)) + (img.version ? `&v=${img.version}${img.sha ? `&sha=${img.sha}` : ''}` : '');

/** sizeChip(b): what the card's line says of its pictures. */
export function sizeChip(b) {
  const list = b.images || [];
  if (!list.length) return null;
  const text = list.length > 1 ? `${list.length} images` : sizeOf(list[0]);
  return text ? { text } : null;
}

const facts = (list) => html`<stack axis="h" gap="m" wrap>${list.filter(Boolean).map((x) => html`<text style="caption" tone="muted">${x}</text>`)}</stack>`;

/** shotsTpl(b): an opened card's pictures, each with its facts; a tap shows it large. */
export function shotsTpl(b) {
  return imagesOf(b).map((img, i) => (img.standing === 'path' ? html`<text style="footnote" tone="muted">${PATH_ONLY}</text>`
    : html`<image src=${src(img, 1024)} alt=${img.path} height="l" @tap=${img.standing === 'unseen' ? nothing : () => push({ kind: 'shot', run: ctx.app.sel, key: `${b.id}:${i}` })}/>
      <text style="caption" tone="muted">${[...factsOf(img), standingWords(img.standing)].join(', ')}</text>`));
}

// --- the conversation's images ----------------------------------------------------------------

const whoOf = (v) => (v.run.engine === 'harness' ? nameOf(v.run.harness) : v.run.kind === 'subagent' || v.run.parentId ? v.run.title || 'The agent' : 'The agent');
let last = { blocks: null, run: 0, items: [] }; // (the fold hands the same list back until something changed)
function itemsOf(run) {
  const s = ctx.app.session, v = s.current();
  if (!v || v.run.id !== run) return last.run === run ? last.items : [];
  const blocks = s.blocks(run);
  if (blocks !== last.blocks || last.run !== run) last = { blocks, run, items: mediaItems(blocks, whoOf(v)) };
  return last.items;
}
/** mediaCount(run): how many images are held of the open conversation. */
export const mediaCount = (run) => itemsOf(run).length;

/** openMedia(run): Recent media, over the conversation. */
export function openMedia(run) {
  push({ kind: 'media', run, filter: 'all' });
  // the subagents whose steps are not held yet: read, as opening their cards reads them
  for (const b of (ctx.app.session.blocks(run) || []).filter((x) => x.k === 'agent' && x.childId && !x.blocks).slice(-20)) ctx.app.session.loadChild(b.childId);
}

const time = (at) => {
  if (!at) return '';
  const d = new Date(at * 1000), t = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
  return d.toDateString() === new Date().toDateString() ? t : `${d.toLocaleDateString([], { month: 'short', day: 'numeric' })} ${t}`;
};
const said = (it) => [it.name, sizeOf(it.img), time(it.at) && `read ${time(it.at)} by ${it.who}`, standingWords(it.img.standing)].filter(Boolean).join(', ');

function mediaTpl(s) {
  const all = itemsOf(s.run), sub = all.filter((x) => x.sub).length, own = all.length - sub, both = own > 0 && sub > 0;
  const list = !both || s.filter === 'all' ? all : all.filter((x) => x.sub === (s.filter === 'sub'));
  const v = ctx.app.session.current(), older = !!(v && v.run.id === s.run && v.hasOlder);
  const cell = (it) => html`<stack gap="xs">
    ${it.img.standing === 'path' ? html`<text style="footnote" tone="muted">${PATH_ONLY}</text>`
      : html`<image src=${src(it.img, 480)} alt=${said(it)} height="m" @tap=${() => push({ kind: 'shot', run: s.run, key: it.key })}/>`}
    <text style="footnote" lines=${2}>${it.name}</text>
    ${facts([it.who, time(it.at), it.img.standing === 'now' ? WORDS.now : ''])}
  </stack>`;
  return html`<screen title=${WORDS.button} subtitle=${all.length === 1 ? '1 image' : `${all.length} images`} style="scroll">
    ${both ? html`<picker label="Whose" style="segmented" value=${s.filter} options=${[['all', WORDS.all, all.length], ['own', WORDS.own, own], ['sub', WORDS.sub, sub]].map(([value, w, n]) => ({ value, label: `${w} ${n}` }))}
      @change=${(e) => { s.filter = e.value; ctx.paint(); }}/>` : nothing}
    ${!list.length ? html`<empty icon="photo" title=${WORDS.noneHere}/>`
      : can('grid') ? html`<grid columns=${native.width === 'compact' ? 2 : 3} gap="m">${repeat(list, (x) => x.key, cell)}</grid>` : repeat(list, (x) => x.key, cell)}
    ${older ? html`<text style="footnote" tone="muted">${WORDS.notAll}</text>
      <button ?busy=${!!s.busy} @tap=${guard(async () => { s.busy = true; ctx.paint(); try { await ctx.app.session.loadOlder(s.run); } finally { s.busy = false; } })}>${WORDS.older}</button>` : nothing}
  </screen>`;
}

// why the picture isn't there, asked once for each shown (an image has no word of its own for it)
function probe(s, it) {
  if (s.asked === it.key) return;
  s.asked = it.key;
  s.why = '';
  homeFetch(src(it.img, 16)).then((r) => {
    const why = r.ok || r.status === 415 || r.status === 422 ? '' : r.status === 410 ? WORDS.goneVersion : r.status === 404 ? WORDS.gone : WORDS.bad;
    if (why && s.asked === it.key) { s.why = why; ctx.paint(); }
  }, () => {});
}

function shotTpl(s) {
  const list = itemsOf(s.run).filter((x) => x.img.standing !== 'path'), i = list.findIndex((x) => x.key === s.key), it = list[i];
  if (!it) return html`<screen title=${WORDS.button} style="scroll"><empty icon="photo" title=${WORDS.noneHere}/></screen>`;
  probe(s, it);
  const go = (d) => () => { s.key = list[i + d].key; ctx.paint(); };
  return html`<screen title=${it.name} subtitle=${list.length > 1 ? WORDS.of(i + 1, list.length) : nothing} style="scroll">
    ${s.why ? html`<notice tone="info" text=${s.why}/>` : html`<image src=${src(it.img)} alt=${said(it)} height="xl" preview/>`}
    ${facts([...factsOf(it.img), time(it.at) && `read ${time(it.at)} by ${it.who}`])}
    <text style="footnote">${standingWords(it.img.standing)}</text>
    ${list.length > 1 ? html`<stack axis="h" gap="s">
      <button icon="back" ?disabled=${i <= 0} @tap=${go(-1)}>${WORDS.newerImage}</button>
      <button icon="forward" ?disabled=${i >= list.length - 1} @tap=${go(1)}>${WORDS.olderImage}</button>
    </stack>` : nothing}
  </screen>`;
}

export const mediaScreens = { media: mediaTpl, shot: shotTpl };
