// native/media.js — the images an agent looked at (D398), in the app: what
// a call's opened card shows of them, and Recent media: the conversation's
// as square thumbnails, newest first, and a tap one large, with the newer and
// the older a swipe away, what is known of it under it, and the call that
// looked at it (the web's page-media.js and xbind's chat kit; the rules:
// model/media.js).
//
// A picture is the version the call showed (`v=`): a small copy in the cards
// and the grid (D417; fmt=auto, tens of KB; the app's grid loads what is on
// the screen), the file itself in the large view — over that small copy until
// it is there (`low`) — whose tap opens the app's own viewer (`image
// preview`: zoom, share, save). An app of `image` revision 2 is told a
// picture's size (`w`, `h`), so its box doesn't move when it arrives. An
// `image` can't say why it drew nothing, so the large view asks the route
// once and says it. An app without `files` or `pager` has the grid of images
// and the Newer and Older buttons there were.
//
//   sizeChip(b)      the chip of a call that showed pictures (null: none)
//   shotsTpl(b)      an opened card's pictures
//   openMedia(run)   push the gallery; mediaCount(run) how many it has
//   openPicture(img) push one picture by itself, large (a session file's, in an app without a viewer: native/files.js)
//   mediaScreens     {media, shot, pic}, for native/tools.js's stack
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ctx, push, picture, raw, base, guard } from './ui.js';
import { WORDS, PATH_ONLY, imagesOf, mediaItems, sizeOf, factsOf, standingWords } from '../model/media.js';
import { nameOf } from '../model/harness.js';
import { homeFetch } from '../model/home-api.js';
import { PREVIEW } from '../model/shown.js';
import { folds } from './caps.js';

const can = (name, n = 1) => { try { return !!native.supports?.(name, n); } catch { return false; } };

// How wide a preview is asked for: a card's and a file's box takes the screen's width; a cell of the gallery is half of
// a phone's or a third of an iPad's. The app asks for every cell it is given at once (its grid isn't lazy), so the
// gallery gives a step of them at a time, 400 to 550 KB: "Load older" shows the next.
export const CARD = PREVIEW;
const small = () => native.width === 'compact';
const cellWidth = () => (small() ? 256 : PREVIEW), step = () => (small() ? 40 : 15);
/** side(n): one side of a picture as its `image` is told it — left out where it isn't known, or the app wouldn't take it. */
export const side = (n) => (n > 0 && can('image', 2) ? n : nothing);
/**
 * tall(img, height): the height an `image` is asked at — none for a picture
 * at least as wide as it is high whose size the app takes: its box is then of
 * the picture's own shape, as wide as there is room, with no bars around it.
 * (A card's, on a wide screen, stays as low as it was.)
 */
export const tall = (img, height) => (side(img.w) !== nothing && img.w >= img.h && img.h > 0 && (small() || height !== 'l') ? nothing : height);
/** largeTpl(img, w, alt): the picture itself, over the preview it was opened from (w: that one's width). */
const largeTpl = (img, w, alt) => html`<image src=${picture(img)} low=${can('image', 2) ? picture(img, w) : nothing} w=${side(img.w)} h=${side(img.h)} alt=${alt} height=${tall(img, 'xl')} preview/>`;

/** sizeChip(b): what the card's line says of its pictures. */
export function sizeChip(b) {
  const list = b.images || [];
  if (!list.length) return null;
  const text = list.length > 1 ? `${list.length} images` : sizeOf(list[0]);
  return text ? { text } : null;
}

const titleNow = () => (folds() ? 'Pictures' : WORDS.button); // (as what leads to it says: native/details.js, else the ⋯)
const facts = (list) => html`<stack axis="h" gap="m" wrap>${list.filter(Boolean).map((x) => html`<text style="caption" tone="muted">${x}</text>`)}</stack>`;

// (one line of them: 'As the agent saw it' goes on in small letters after what is before it)
const line = (words) => words.filter(Boolean).map((w, i) => (i ? w.replace(/^[A-Z](?=[a-z ])/, (c) => c.toLowerCase()) : w)).join(', ');

/** shotsTpl(b): an opened card's pictures, each with its facts; a tap shows it large. */
export function shotsTpl(b) {
  return imagesOf(b).map((img, i) => (img.standing === 'path' ? html`<text style="footnote" tone="muted">${PATH_ONLY}</text>`
    : html`<image src=${picture(img, CARD)} w=${side(img.w)} h=${side(img.h)} alt=${img.path} height=${tall(img, 'l')} @tap=${img.standing === 'unseen' ? nothing : () => push({ kind: 'shot', run: ctx.app.sel, key: `${b.id}:${i}`, w: CARD })}/>
      <text style="caption" tone="muted">${line([...factsOf(img), standingWords(img.standing)])}</text>`));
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
  ctx.app.session.loadChildren(ctx.app.session.blocks(run));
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
  const shown = list.slice(0, s.n ||= step()), held = list.length > shown.length;
  const v = ctx.app.session.current(), older = !!(v && v.run.id === s.run && v.hasOlder);
  if (can('files')) return gridTpl(s, { all, list, both, own, sub, older });
  const cell = (it) => html`<stack gap="xs">
    ${it.img.standing === 'path' ? html`<text style="footnote" tone="muted">${PATH_ONLY}</text>`
      : html`<image src=${picture(it.img, cellWidth())} w=${side(it.img.w)} h=${side(it.img.h)} alt=${said(it)} height=${tall(it.img, 'm')} @tap=${() => push({ kind: 'shot', run: s.run, key: it.key, w: cellWidth() })}/>`}
    <text style="footnote" lines=${2}>${it.name}</text>
    ${facts([it.who, time(it.at), it.img.standing === 'now' ? WORDS.now : ''])}
  </stack>`;
  return html`<screen title=${titleNow()} subtitle=${all.length === 1 ? '1 image' : `${all.length} images`} style="scroll">
    ${both ? html`<picker label="Whose" style="segmented" value=${s.filter} options=${[['all', WORDS.all, all.length], ['own', WORDS.own, own], ['sub', WORDS.sub, sub]].map(([value, w, n]) => ({ value, label: `${w} ${n}` }))}
      @change=${(e) => { s.filter = e.value; ctx.paint(); }}/>` : nothing}
    ${!list.length ? html`<empty icon="photo" title=${WORDS.noneHere}/>`
      : can('grid') ? html`<grid columns=${small() ? 2 : 3} gap="m">${repeat(shown, (x) => x.key, cell)}</grid>` : repeat(shown, (x) => x.key, cell)}
    ${held || older ? html`${held ? nothing : html`<text style="footnote" tone="muted">${WORDS.notAll}</text>`}
      <button ?busy=${!!s.busy} @tap=${guard(async () => { s.n += step(); if (held) return; s.busy = true; ctx.paint(); try { await ctx.app.session.loadOlder(s.run); } finally { s.busy = false; } })}>${WORDS.older}</button>` : nothing}
  </screen>`;
}

// gridTpl: the gallery where the app has `files`: square thumbnails, loaded as they come on the screen; what only a path is known of, as rows under them
function gridTpl(s, { all, list, both, own, sub, older }) {
  const pics = list.filter((x) => x.img.standing !== 'path'), named = list.filter((x) => x.img.standing === 'path');
  const items = pics.map((x) => ({ id: x.key, name: base(x.img.path), mime: x.img.mime || 'image/png', ...(x.img.bytes > 0 ? { size: x.img.bytes } : {}), src: picture(x.img), low: picture(x.img, cellWidth()),
    ...(x.img.w > 0 && x.img.h > 0 ? { w: x.img.w, h: x.img.h } : {}) }));
  const more = guard(async () => { s.busy = true; ctx.paint(); try { await ctx.app.session.loadOlder(s.run); } finally { s.busy = false; } });
  return html`<screen title=${titleNow()} subtitle=${all.length === 1 ? '1 image' : `${all.length} images`} style="scroll">
    ${both ? html`<picker style=${can('picker', 4) ? 'chips' : 'segmented'} value=${s.filter} options=${[['all', WORDS.all, all.length], ['own', WORDS.own, own], ['sub', WORDS.sub, sub]].map(([value, label, n]) => ({ value, label, badge: String(n) }))}
      @change=${(e) => { s.filter = e.value; ctx.paint(); }}/>` : nothing}
    ${!list.length ? html`<empty icon="photo" title=${WORDS.noneHere}/>` : nothing}
    ${items.length ? html`<files style="grid" files=${items} @open=${(e) => push({ kind: 'shot', run: s.run, key: e.id, w: cellWidth(), filter: s.filter })}/>` : nothing}
    ${named.length ? html`<section title=${WORDS.path}>${repeat(named, (x) => x.key, (x) => html`<row title=${x.name} mono="title" icon="photo" subtitle=${x.who} detailAt=${x.at ? x.at * 1000 : nothing}/>`)}</section>` : nothing}
    ${older ? html`<button icon="history" ?busy=${!!s.busy} @tap=${more}>${WORDS.older}</button>` : nothing}
  </screen>`;
}

// why the picture isn't there, asked once for each shown (an image has no word of its own for it)
function probe(s, it) {
  if (s.asked === it.key) return;
  s.asked = it.key;
  s.why = '';
  homeFetch(picture(it.img, 64)).then((r) => {
    const why = r.ok || r.status === 415 || r.status === 422 ? '' : r.status === 410 ? WORDS.goneVersion : r.status === 404 ? WORDS.gone : WORDS.bad;
    if (why && s.asked === it.key) { s.why = why; ctx.paint(); }
  }, () => {});
}

function shotTpl(s) {
  const list = itemsOf(s.run).filter((x) => x.img.standing !== 'path'), i = list.findIndex((x) => x.key === s.key), it = list[i];
  if (!it) return html`<screen title=${titleNow()} style="scroll"><empty icon="photo" title=${WORDS.noneHere}/></screen>`;
  probe(s, it);
  if (can('pager')) return pagesTpl(s, list.filter((x) => !s.filter || s.filter === 'all' || x.sub === (s.filter === 'sub')), it);
  const go = (d) => () => { s.key = list[i + d].key; ctx.paint(); };
  return html`<screen title=${it.name} subtitle=${list.length > 1 ? WORDS.of(i + 1, list.length) : nothing} style="scroll">
    ${s.why ? html`<notice tone="info" text=${s.why}/>` : largeTpl(it.img, s.w || CARD, said(it))}
    ${facts([...factsOf(it.img), time(it.at) && `read ${time(it.at)} by ${it.who}`])}
    <text style="footnote">${standingWords(it.img.standing)}</text>
    ${list.length > 1 ? html`<stack axis="h" gap="s">
      <button icon="back" ?disabled=${i <= 0} @tap=${go(-1)}>${WORDS.newerImage}</button>
      <button icon="forward" ?disabled=${i >= list.length - 1} @tap=${go(1)}>${WORDS.olderImage}</button>
    </stack>` : nothing}
  </screen>`;
}

// pagesTpl: one picture a page, the newer one a swipe back, the older one a swipe on; only the pages beside the one in front hold their picture
function pagesTpl(s, list, it) {
  const i = list.indexOf(it);
  const page = (x, k) => (Math.abs(k - i) > 1 ? html`<stack/>` : html`<stack gap="s">
    ${s.why && x === it ? html`<notice tone="info" text=${s.why}/>` : html`<image src=${picture(x.img)} low=${can('image', 2) ? picture(x.img, s.w || CARD) : nothing} w=${side(x.img.w)} h=${side(x.img.h)} alt=${said(x)} height=${tall(x.img, 'xl')} preview/>`}
    <stack axis="h" gap="m" wrap>${x.at ? html`<time at=${x.at * 1000} format="relative" style="footnote" tone="muted"/>` : nothing}
      ${[x.who, ...factsOf(x.img)].map((w) => html`<text style="footnote" tone="muted">${w}</text>`)}</stack>
    ${x.img.standing === 'now' ? html`<text style="footnote" tone="warn">${standingWords(x.img.standing)}</text>` : nothing}
  </stack>`);
  return html`<screen title=${base(it.img.path)} subtitle=${list.length > 1 ? WORDS.of(i + 1, list.length) : nothing} style="scroll">
    <toolbar>
      <button icon="share" @tap=${guard(() => native.share({ file: picture(it.img) }))}>Share</button>
      <button icon="wrench" @tap=${() => push({ kind: 'call', run: s.run, id: it.id })}>The call</button>
    </toolbar>
    <pager selected=${s.key} dots=${list.length <= 10 && list.length > 1} @change=${(e) => { s.key = e.key; ctx.paint(); }}>${repeat(list, (x) => x.key, page)}</pager>
  </screen>`;
}

/** openPicture(img): a session file's picture, large. */
export const openPicture = (img) => push({ kind: 'pic', run: img.run, path: img.path, img });
const picTpl = (s) => html`<screen title=${base(s.path)} subtitle=${factsOf(s.img).join(', ')} style="scroll">
  <toolbar><button icon="share" @tap=${() => native.share({ file: raw(s.run, s.path) })}>Share</button></toolbar>
  ${largeTpl(s.img, CARD, s.path)}
</screen>`;

export const mediaScreens = { media: mediaTpl, shot: shotTpl, pic: picTpl };
