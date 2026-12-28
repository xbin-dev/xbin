/**
 * xb/render-chat.js — the chat family of the reference renderer: transcript,
 * message, thinking, toolcard, question, plan, diff, activity, step (the
 * composer is render-composer.js, the dock and an approval render-dock.js,
 * the workspace agent's nodes, D233, render-agent.js; what
 * a chat between people adds to a message, D419, render-people.js). The
 * app draws these with the same components as its own
 * agent screen; here they follow a phone chat layout — assistant text full
 * width, user turns as bubbles, tool calls as foldable cards.
 *
 * Renderer-owned state (a question's draft answers,
 * whether a transcript is scrolled to the bottom) lives in cx.ui(k); the
 * tile only hears the events it listens to.
 */
import { css, live } from '/vendor/lit-all.min.js';
import { html, nothing, own, P, cls, tone, icon, spinner, str, liveClass } from '/vendor/xb/render-base.js';
import { mdBlocks, tokensOf } from '/vendor/xb/render-markdown.js';
import { worded, hitOf, selecting } from '/vendor/xb/render-select.js';
import { folded, edges, scrollAttr, scrollBase } from '/vendor/xb/render-structure.js';
import { transcriptEmpty } from '/vendor/xb/render-agent.js';
import { thinkingLine, toolLine } from '/vendor/xb/render-steps.js';
import { footOf, thinkingWords } from '/vendor/xb/steps-rules.js';
import { press } from '/vendor/xb/render-controls.js';
import { senderOf, besides, avatarTpl, quoteTpl, reactionsTpl, statusTpl, messageMenu, fileTap, chipIcon, MENU_PARTS, PEOPLE_CSS } from '/vendor/xb/render-people.js';

const fmtTime = (t) => {
  if (typeof t === 'number' && Number.isFinite(t)) return new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  return str(t);
};
const link = (n, cx) => (href) => { if (cx.on(n, 'link')) cx.emit(n, 'link', { href }); };

function transcript(n, cx) {
  const p = P(n);
  const u = cx.ui(n.k);
  const nested = cx.place === 'card';
  const onScroll = (e) => {
    const el = e.target;
    const at = el.scrollHeight - el.scrollTop - el.clientHeight < 32;
    if (at !== (u.atBottom ?? true)) { u.atBottom = at; if (cx.on(n, 'scrolled')) cx.emit(n, 'scrolled', { atBottom: at }); }
  };
  const [edgeStart, edgeEnd] = edges(n, cx);
  scrollBase(n, cx);
  const kids = (n.c || []).length > 0; // none: the empty slot (rev 3), read from its top
  // rev 5: the reader is away from the end: the way back, over it, with room under the last row so that it covers none
  const latest = kids && !nested && p.latest && typeof p.latest === 'object' ? p.latest : null;
  const more = latest && Number(latest.count) > 0 ? Math.round(Number(latest.count)) : 0;
  return html`<xb-transcript data-k=${n.k} class=${cls('transcript', p.follow && kids && 'follow', nested && 'nested', cx.place === 'group' && 'cell', latest && 'has-latest')} @scroll=${onScroll}
    data-anchor=${scrollAttr(p.anchor)} data-scroll-to=${scrollAttr(p.scrollTo)}>
    ${p.older && cx.on(n, 'more') ? html`<xb-more class="older" @more=${() => cx.emit(n, 'more', {})}>${spinner()}</xb-more>` : nothing}
    ${edgeStart}${kids ? cx.in('chat', { beside: besides(n.c) }).kids(n) : transcriptEmpty(n, cx)}${edgeEnd}
    ${latest ? html`<button class="tr-latest" aria-label=${more ? `Go to the latest, ${more} new` : 'Go to the latest'} @click=${() => cx.emit(n, 'latest', {})}>${icon('arrow-down')}${
      more ? html`<span class="tr-count">${more > 99 ? '99+' : more}</span>` : nothing}</button>` : nothing}
  </xb-transcript>`;
}

const thumbFailed = (e) => e.currentTarget.setAttribute('data-failed', '');
const thumbThere = (e) => e.currentTarget.setAttribute('data-there', '');
// at most 220 wide and 150 tall, a panorama cropped to 2:1, never enlarged: the app's FileThumbnail.fit
function thumbBox(f) {
  if (!(f.w > 0 && f.h > 0)) return nothing;
  let h = Math.min(150, f.h), w = h * f.w / f.h;
  if (w > 220) { w = 220; h = Math.max(110, Math.min(h, 220 * f.h / f.w)); }
  return `width:${Math.max(44, w)}px;height:${Math.max(44, h)}px`;
}

// Rev 5: the line under a message — its `meta`, then the first buttons of an
// `actions menu="foot"` as quiet glyphs (the menu has them all).
function footTpl(n, acts, cx) {
  const meta = str(P(n).meta), glyphs = acts.flatMap(footOf);
  if (!meta && !glyphs.length) return nothing;
  return html`<div class="m-foot">${meta ? html`<span class="m-fmeta">${meta}</span>` : nothing}${glyphs.map((b) => {
    const p = P(b), done = cx.ui(b.k).copied;
    return html`<button class=${cls('m-glyph', done && 'done', p.role === 'destructive' && 'tone-danger')} data-k=${b.k} aria-label=${done ? 'Copied' : str(p.spoken) || str(p.label)} title=${str(p.label)} ?disabled=${!!p.disabled || !!p.busy}
      @click=${(e) => { e.stopPropagation(); press(b, cx.v); }}>${icon(done ? 'check' : p.icon || 'copy')}${done ? html`<span>Copied</span>` : nothing}</button>`;
  })}</div>`;
}

function message(n, cx) {
  const p = P(n);
  const role = ['user', 'assistant', 'system'].includes(p.role) ? p.role : 'assistant';
  const acts = (n.c || []).filter((c) => c.t === 'actions');
  const tap = cx.on(n, 'tap') ? () => cx.emit(n, 'tap', {}) : null;
  const body = p.markdown
    ? html`<div class=${cls('m-words', 'md', p.streaming && 'streaming')} @pointerup=${selecting(n, cx)}>${mdBlocks(tokensOf(p, 'text'), link(n, cx), hitOf(n, cx))}</div>`
    : html`<div class=${cls('m-words', 'm-text', p.streaming && 'streaming')} @pointerup=${selecting(n, cx)}>${p.links || p.marks ? worded(p, link(n, cx), hitOf(n, cx)) : str(p.text)}</div>`;
  // an image with a src is drawn as a thumbnail (loaded by the view, like
  // image; a placeholder until it is) and opens full screen on tap
  const isThumb = (f) => /^image\//.test(str(f?.mime)) && !!str(f?.src);
  const files = Array.isArray(p.files) && p.files.length ? html`<div class="m-files">${p.files.map((f, i) => {
    const tapped = fileTap(n, cx, p.files, i); // rev 4: the tile's, or the viewer's
    if (!isThumb(f)) {
      const face = html`${icon(chipIcon(f, !!tapped))}<span>${str(f?.name)}</span>`;
      return tapped ? html`<button class="m-file" @click=${(e) => { e.stopPropagation(); tapped(); }}>${face}</button>` : html`<span class="m-file">${face}</span>`;
    }
    const url = cx.v.image(f.src);
    const open = (e) => { e.stopPropagation(); if (tapped) tapped(); else if (url) cx.v.showImage(f.src, str(f?.name)); };
    // one that fails to load keeps the placeholder (as the app's does)
    // its box is there before it loads: its own shape from w and h, else the placeholder's, which stays (D416)
    return html`<button class="m-thumb" style=${thumbBox(f)} aria-label=${str(f?.name)} @click=${open}>${url
      ? html`<img src=${url} alt=${str(f?.name)} style=${f.w > 0 && f.h > 0 ? 'object-fit:cover' : nothing} @load=${thumbThere} @error=${thumbFailed}>`
      : nothing}<span class="m-ph">${icon('photo')}</span></button>`;
  })}</div>` : nothing;
  const meta = p.sender || p.time != null ? html`<div class="m-meta">${p.sender ? html`<span class="m-sender">${p.sender}</span>` : nothing}${
    p.time != null ? html`<span>${fmtTime(p.time)}</span>` : nothing}</div>` : nothing;
  // its actions fold behind a ⋯ under the bubble (as the app's do), and are
  // its context menu too: a right-click or a long press on the bubble. Rev 4
  // (render-people.js): the reactions, Reply and Select text in that menu,
  // and with menu="press" no ⋯
  const m = messageMenu(n, acts, cx);
  const menu = acts.length || m.press ? (e) => { e.preventDefault(); cx.v.openMenu(m.menu, e.currentTarget); } : null;
  const more = m.button || m.press ? html`<button class=${cls('m-more', !m.button && 'away')} aria-label="Message actions" aria-haspopup="menu"
    @click=${(e) => { e.stopPropagation(); cx.v.openMenu(m.menu, e.currentTarget); }}>${icon('ellipsis')}</button>` : nothing;
  const who = senderOf(n), beside = who ? cx.x.beside?.get(n.k) ?? 'shown' : null;
  return html`<xb-message data-k=${n.k} class=${cls('msg', `m-${role}`, p.queued && 'queued', tap && 'tap', p.muted && 'muted', who && 'm-person')}>
    ${meta}
    <div class="m-bubble" @click=${tap} @contextmenu=${menu}>${quoteTpl(n, cx)}${str(p.text) || !files ? body : nothing}${files}${beside === 'shown' ? avatarTpl(who, cx) : nothing}</div>
    ${reactionsTpl(n, cx)}
    ${p.queued ? html`<div class="m-q">${icon('clock')}queued</div>` : nothing}
    ${statusTpl(n, cx)}
    ${footTpl(n, acts, cx)}
    ${more}
    ${acts.map((a) => folded(a))}
  </xb-message>`;
}

function thinking(n, cx) {
  if (cx.place === 'steps') return thinkingLine(n, cx);
  const p = P(n);
  const open = !!cx.val(n, 'open', false);
  const label = thinkingWords(p);
  return html`<xb-thinking data-k=${n.k} class=${cls('think', p.live && 'live', open && 'open', p.muted && 'muted')}>
    <button class="th-head" aria-expanded=${open ? 'true' : 'false'} @click=${() => cx.emit(n, 'toggle', { open: !open })}>
      <span class="th-label">${label}</span>${icon('forward', 'th-chev')}</button>
    ${open && p.text ? html`<div class="th-body">${p.text}</div>` : nothing}
  </xb-thinking>`;
}

const STATE = {
  writing: () => spinner('st'), running: () => spinner('st'),
  ok: () => html`<span class="st st-ok">${icon('check')}</span>`,
  error: () => html`<span class="st st-err">${icon('xmark')}</span>`,
  canceled: () => html`<span class="st st-can">${icon('ui-ban')}</span>`,
};

function toolcard(n, cx) {
  const p = P(n);
  const has = (n.c || []).length > 0;
  const open = has && !!cx.val(n, 'open', false);
  const st = STATE[p.state];
  const chips = Array.isArray(p.chips) ? p.chips.filter((c) => c && c.text != null) : [];
  const toggle = () => { if (has) cx.emit(n, 'toggle', { open: !open }); };
  if (p.style === 'line') return toolLine(n, cx, { open, toggle }); // rev 3
  return html`<xb-toolcard data-k=${n.k} class=${cls('card', 'tool', `s-${p.state || 'none'}`, open && 'open', p.muted && 'muted', liveClass(p.live))} data-live=${liveClass(p.live) ? p.live : nothing}>
    <div class="tc-head">
      <button class="tc-main" aria-expanded=${has ? (open ? 'true' : 'false') : nothing} @click=${toggle}>
        <span class="tc-ic">${icon(p.icon || 'wrench')}</span>
        <span class="tc-text"><span class="tc-title">${str(p.title)}</span>
          ${chips.length ? html`<span class="tc-chips">${chips.map((c) => html`<span class=${cls('chip', c.tone && `pill-${c.tone}`)}>${str(c.text)}</span>`)}</span>` : nothing}</span>
        ${st ? st() : nothing}
        ${has ? icon('forward', 'tc-chev') : nothing}
      </button>
      ${cx.on(n, 'open') ? html`<button class="tc-open" aria-label="Open" @click=${() => cx.emit(n, 'open', {})}>${icon('ui-expand-full')}</button>` : nothing}
    </div>
    ${open ? html`<div class="tc-body">${cx.kids(n, 'card')}</div>` : nothing}
  </xb-toolcard>`;
}

// question: a flat JSON Schema form (string/number/integer/boolean, enums).
function qFields(schema) {
  const props = schema && typeof schema.properties === 'object' ? schema.properties : {};
  const req = new Set(Array.isArray(schema?.required) ? schema.required : []);
  return Object.entries(props).map(([name, s]) => {
    s = s && typeof s === 'object' ? s : {};
    const oneOf = Array.isArray(s.oneOf) ? s.oneOf.filter((o) => o && 'const' in o) : null;
    const choices = Array.isArray(s.enum) ? s.enum.map((v, i) => ({ v, l: str(s.enumNames?.[i] ?? v) }))
      : oneOf?.length ? oneOf.map((o) => ({ v: o.const, l: str(o.title ?? o.const) })) : null;
    return { name, s, req: req.has(name), choices, type: s.type === 'integer' ? 'number' : s.type || 'string' };
  });
}

// Rev 2 (D233): `style: rows` draws a property's choices as full-width rows;
// `other` ({choice property: string property}) makes that string the free
// text riding on the choices ("Something else": typing clears the choice,
// choosing clears the text) instead of a field of its own; `paged` shows one
// question a page ("1 of 2", Back and Next at the bottom, submit on the last).
function question(n, cx) {
  const p = P(n);
  const all = qFields(p.schema);
  const other = p.other && typeof p.other === 'object' && !Array.isArray(p.other) ? p.other : {};
  const riding = new Set(Object.values(other).map(str));
  const fields = all.filter((f) => !riding.has(f.name));
  const byName = new Map(all.map((f) => [f.name, f]));
  const rows = p.style === 'rows';
  const u = cx.ui(n.k);
  if (!u.v) { u.v = {}; for (const f of all) if (f.s.default !== undefined) u.v[f.name] = f.s.default; }
  const set = (k, v) => { u.v[k] = v; u.err = ''; cx.update(); };
  const settled = p.settled != null && p.settled !== false;
  // a settled question shows what was answered
  const val = (name) => (settled && p.settled && typeof p.settled === 'object' && own(p.settled, name) ? p.settled[name] : u.v[name]);
  const answered = (f) => {
    const o = other[f.name] && byName.get(str(other[f.name]));
    return !(val(f.name) === undefined || val(f.name) === '') || (!!o && str(val(o.name)).trim() !== '');
  };
  const pages = p.paged && fields.length > 1 ? fields.length : 1;
  const page = Math.min(Math.max(0, u.page || 0), pages - 1);
  const shown = pages > 1 ? [fields[page]] : fields;
  const check = (list) => {
    const miss = list.filter((f) => f.req && !answered(f));
    if (miss.length) { u.err = `Required: ${miss.map((f) => f.s.title || f.name).join(', ')}`; cx.update(); }
    return !miss.length;
  };
  const submit = () => {
    if (!check(fields)) return;
    const content = {};
    for (const f of all) {
      let v = u.v[f.name];
      if (v === undefined || v === '') continue;
      if (f.type === 'number') v = Number(v);
      content[f.name] = v;
    }
    cx.emit(n, 'submit', { content });
  };
  const go = (d) => { if (d > 0 && !check(shown)) return; u.page = page + d; u.err = ''; cx.update(); };
  const field = (f) => {
    const label = html`<span class="q-label">${str(f.s.title || f.name)}${f.req ? html`<span class="q-req">*</span>` : nothing}</span>`;
    const v = val(f.name);
    let input;
    if (f.type === 'boolean') {
      input = html`<button role="switch" aria-checked=${v ? 'true' : 'false'} class=${cls('switch', v && 'on')} ?disabled=${settled}
        @click=${() => set(f.name, !v)}><span class="knob"></span></button>`;
      return html`<div class="q-row q-bool">${label}${input}</div>`;
    }
    const o = f.choices && other[f.name] ? byName.get(str(other[f.name])) : null;
    const free = o ? html`<label class="q-other"><span class="q-label">${str(o.s.title || 'Something else')}</span>
      <input class="q-input" type="text" ?disabled=${settled} placeholder=${str(o.s.description) || nothing} .value=${live(str(val(o.name)))}
        @input=${(e) => { u.v[o.name] = e.target.value; if (e.target.value) delete u.v[f.name]; u.err = ''; cx.update(); }}></label>` : nothing;
    if (f.choices && rows) {
      const pick = (c) => { if (o) delete u.v[o.name]; set(f.name, c.v); };
      return html`<div class="q-row q-rows" role="radiogroup" aria-label=${str(f.s.title || f.name)}>${f.s.title ? label : nothing}
        ${f.choices.map((c) => html`<button class=${cls('q-choice', c.v === v && 'on')} role="radio" aria-checked=${c.v === v ? 'true' : 'false'}
          ?disabled=${settled} @click=${() => pick(c)}><span class="q-box">${c.v === v ? icon('check') : nothing}</span><span class="q-cl">${c.l}</span></button>`)}
        ${free}${f.s.description ? html`<span class="q-desc">${f.s.description}</span>` : nothing}</div>`;
    }
    if (f.choices) {
      const i = f.choices.findIndex((c) => c.v === v);
      input = html`<select class="q-input" ?disabled=${settled} @change=${(e) => { if (o) delete u.v[o.name]; set(f.name, f.choices[Number(e.target.value)]?.v); }}>
        ${i < 0 ? html`<option value="-1" selected hidden>Choose…</option>` : nothing}
        ${f.choices.map((c, j) => html`<option value=${j} ?selected=${j === i}>${c.l}</option>`)}</select>`;
    } else {
      const type = f.type === 'number' ? 'number' : { email: 'email', uri: 'url', date: 'date', 'date-time': 'datetime-local' }[f.s.format] || 'text';
      input = html`<input class="q-input" type=${type} ?disabled=${settled} .value=${str(v)} @input=${(e) => set(f.name, e.target.value)}>`;
    }
    const desc = f.s.description ? html`<span class="q-desc">${f.s.description}</span>` : nothing;
    return o ? html`<div class="q-row"><label class="q-row">${label}${input}</label>${free}${desc}</div>`
      : html`<label class="q-row">${label}${input}${desc}</label>`;
  };
  const last = page === pages - 1;
  return html`<xb-question data-k=${n.k} class=${cls('card', 'quest', settled && 'settled', rows && 'rows')}>
    <div class="ap-head">${icon(settled ? 'ui-circle-check' : 'question', settled ? 'ap-ic ok' : 'ap-ic')}<span class="ap-title">${str(p.title) || 'Question'}</span>
      ${pages > 1 ? html`<span class="q-page">${page + 1} of ${pages}</span>` : nothing}</div>
    ${p.schema?.description ? html`<div class="ap-text">${p.schema.description}</div>` : nothing}
    <div class="q-fields">${shown.map(field)}</div>
    ${u.err ? html`<div class="q-err">${u.err}</div>` : nothing}
    ${settled ? html`<div class="ap-settled">Answered${pages > 1 ? html`<button class="q-nav" ?disabled=${page === 0} @click=${() => go(-1)}>Back</button>
        <button class="q-nav" ?disabled=${last} @click=${() => go(1)}>Next</button>` : nothing}</div>` : html`<div class="ap-opts row">
      ${cx.on(n, 'skip') ? html`<button class="btn b-opt r-default q-skip" @click=${() => cx.emit(n, 'skip', {})}>${str(p.skipLabel) || 'Skip'}</button>` : nothing}
      ${pages > 1 && page > 0 ? html`<button class="btn b-opt r-default" @click=${() => go(-1)}>Back</button>` : nothing}
      ${last ? html`<button class="btn b-opt r-primary" @click=${submit}>${str(p.submitLabel) || (rows ? 'Answer' : 'Submit')}</button>`
        : html`<button class="btn b-opt r-primary" @click=${() => go(1)}>Next</button>`}</div>`}
  </xb-question>`;
}

const PLAN_IC = { completed: ['ui-circle-check', 'ok'], in_progress: ['ui-circle-dot', 'accent'], pending: ['ui-circle', 'muted'] };
// Rev 2 (D233): a title, numbered steps, a tag an entry (by position), a
// quiet line beside the title (in place of the count) and a sentence under.
function plan(n) {
  const p = P(n);
  const es = (Array.isArray(p.entries) ? p.entries : []).filter((e) => e && typeof e === 'object');
  const tags = Array.isArray(p.tags) ? p.tags : [];
  const done = es.filter((e) => e.status === 'completed').length;
  const tag = (t) => (t && typeof t === 'object' && t.text ? html`<span class=${cls('pill', 'pl-tag', t.tone && t.tone !== 'muted' && `pill-${t.tone}`)}>${
    t.icon ? icon(t.icon) : nothing}${str(t.text)}</span>` : nothing);
  return html`<xb-plan data-k=${n.k} class=${cls('card', 'plan', p.numbered && 'numbered')}>
    <div class="pl-head"><span>${str(p.title) || 'Plan'}</span><span class="pl-count">${p.meta ? p.meta : `${done} of ${es.length} done`}</span></div>
    ${es.map((e, i) => { const [ic, t] = PLAN_IC[e.status] || PLAN_IC.pending; return html`<div class=${cls('pl-row', `pl-${e.status || 'pending'}`)}>
      <span class=${cls('pl-ic', tone(t))}>${icon(ic)}</span>${p.numbered ? html`<span class="pl-n">${i + 1}.</span>` : nothing}<span class="pl-text">${str(e.text)}</span>${tag(tags[i])}</div>`; })}
    ${p.note ? html`<div class="pl-note">${p.note}</div>` : nothing}
  </xb-plan>`;
}

const DIFF_ST = { added: 'A', add: 'A', a: 'A', new: 'A', deleted: 'D', delete: 'D', removed: 'D', d: 'D', renamed: 'R', r: 'R', modified: 'M', m: 'M' };
function diff(n, cx) {
  const p = P(n);
  const files = (Array.isArray(p.files) ? p.files : []).filter((f) => f && typeof f === 'object');
  const tap = cx.on(n, 'open-file');
  const lines = p.patch ? str(p.patch).replace(/\n$/, '').split('\n') : [];
  const lc = (l) => (l.startsWith('+++') || l.startsWith('---') || l.startsWith('diff ') || l.startsWith('index ') ? 'dl-file'
    : l.startsWith('@@') ? 'dl-hunk' : l.startsWith('+') ? 'dl-add' : l.startsWith('-') ? 'dl-del' : '');
  const plain = p.style === 'plain', numbers = numberedPatch(lines, p.from, p.to);
  return html`<xb-diff data-k=${n.k} class=${cls('diff', plain ? 'plain' : 'card')}>
    ${files.length ? html`<div class="df-files">${files.map((f) => { const s = DIFF_ST[str(f.status).toLowerCase()] || (str(f.status).slice(0, 1).toUpperCase() || 'M'); return html`
      <button class=${cls('df-row', tap && 'tap')} ?disabled=${!tap} @click=${() => cx.emit(n, 'open-file', { path: str(f.path) })}>
        <span class=${`df-st st-${s}`}>${s}</span><span class="df-path"><span dir="ltr">${str(f.path)}</span></span>
        ${Number(f.add) ? html`<span class="df-add">+${f.add}</span>` : nothing}${Number(f.del) ? html`<span class="df-del">−${f.del}</span>` : nothing}
      </button>`; })}</div>` : nothing}
    ${lines.length ? html`<pre class=${cls('df-patch', p.wrap && 'wrap', numbers && 'num')} style=${numbers ? `--dn:${String(Math.max(...numbers.map((x) => x.n || 0))).length}ch` : nothing}>${numbers
      ? numbers.map((x) => html`<span class=${cls('dl', lc(x.text))}>${x.n == null ? html`<span class="dc">${x.text || ' '}</span>` : html`<i class="dn">${x.n}</i><i class="ds">${x.sign}</i><span class="dc">${x.text.slice(1) || ' '}</span>`}</span>`)
      : lines.map((l) => html`<span class=${cls('dl', lc(l))}>${p.wrap ? html`<span class="dc">${l || ' '}</span>` : l || ' '}</span>`)}</pre>` : nothing}
  </xb-diff>`;
}

// numberedPatch(lines, from, to): rev 2 — a patch's lines with their numbers, {text, sign, n} (n: the new file's, a removed
// line's the old one's; null: not a line of the file), by its @@ lines, else from where the tile says it starts; null: neither.
export function numberedPatch(lines, from, to) {
  let a = Number.isInteger(from) ? from : 0, b = Number.isInteger(to) ? to : 0, on = a > 0 || b > 0;
  if (!on && !lines.some((l) => l.startsWith('@@'))) return null;
  return lines.map((text) => {
    const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)/.exec(text);
    if (m) { a = +m[1]; b = +m[2]; on = true; return { text, sign: '', n: null }; }
    const c = text[0] || ' ';
    if (!on || c === '\\' || (c === 'd' && text.startsWith('diff ')) || (c === 'i' && text.startsWith('index ')) || text.startsWith('--- ') || text.startsWith('+++ ')) return { text, sign: '', n: null };
    if (c === '-') return { text, sign: '−', n: a++ };
    if (c === '+') return { text, sign: '+', n: b++ };
    a++;
    return { text, sign: '', n: b++ };
  });
}

const activity = (n) => html`<xb-activity data-k=${n.k} class=${cls('activity', P(n).live && 'live')}>
  ${P(n).live ? spinner() : nothing}<span class="ac-text">${str(P(n).text)}</span></xb-activity>`;

const step = (n) => html`<xb-step data-k=${n.k} class=${cls('step', P(n).tone && `s-${P(n).tone}`)}>
  <span class=${cls('sp-glyph', tone(P(n).tone))}>${str(P(n).glyph) || '•'}</span><span class="sp-text">${str(P(n).text)}</span></xb-step>`;

export const CHAT = { transcript, message, thinking, toolcard, question, plan, diff, activity, step, ...MENU_PARTS };

export const CHAT_CSS = css`
  xb-transcript > * { flex-shrink: 0; }
  xb-transcript { display: flex; flex-direction: column; gap: 14px; overflow-y: auto; padding: 12px var(--xb-margin) 20px; overscroll-behavior: contain; }
  xb-transcript.nested, xb-transcript.cell { overflow: visible; padding: 4px 0; gap: 10px; }
  /* room for it under the last row, over what floats there (a box, a dock); a sticky box is held inside the padding: its bottom is -48 for 12 from the edge */
  xb-transcript.has-latest.has-latest { padding-bottom: calc(var(--xb-dock-h, 0px) + 60px) !important; }
  .tr-latest { position: sticky; bottom: -48px; z-index: 3; flex: none; align-self: flex-end; width: 40px; height: 40px; margin: auto 0 -48px; display: flex; align-items: center; justify-content: center;
    border-radius: 20px; /* theme-ok: a round button of glass, as iOS draws it */ background: color-mix(in srgb, var(--xb-surface) 82%, transparent); box-shadow: inset 0 0 0 0.5px var(--xb-border), var(--xb-shadow); backdrop-filter: blur(12px); color: var(--xb-text); }
  .tr-latest::after { content: ''; position: absolute; inset: -4px; }
  .tr-count { position: absolute; top: -9px; left: 50%; transform: translateX(-50%); min-width: 20px; padding: 0 5px; border-radius: 9px; /* theme-ok: iOS's count badge */ background: var(--xb-accent); color: var(--xb-on-accent);
    font: var(--xb-font-caption-2); font-weight: 700; line-height: 18px; text-align: center; font-variant-numeric: tabular-nums; }
  xb-transcript > .older { display: flex; justify-content: center; padding: 4px; }

  xb-message { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
  .m-meta { display: flex; gap: 8px; font: var(--xb-font-caption); color: var(--xb-muted); }
  .m-sender { font-weight: 600; }
  .m-text { white-space: pre-wrap; overflow-wrap: anywhere; }
  .m-user { align-items: flex-end; }
  .m-user .m-bubble { max-width: 82%; padding: 9px 14px; border-radius: var(--xb-radius); border: 1px solid var(--xb-border);
    background: var(--xb-bubble); }
  .m-user .m-meta { padding: 0 6px; }
  .m-assistant .m-bubble { max-width: 100%; }
  .m-system { align-items: center; text-align: center; }
  .m-system .m-bubble { font: var(--xb-font-footnote); color: var(--xb-muted); max-width: 90%; }
  .msg.queued .m-bubble { opacity: 0.55; }
  .m-q { display: flex; align-items: center; gap: 4px; font: var(--xb-font-caption); color: var(--xb-muted); }
  .m-q .ic { width: 12px; height: 12px; }
  .msg.tap .m-bubble { cursor: pointer; }
  .m-files { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
  .m-file { display: inline-flex; align-items: center; gap: 6px; padding: 5px 10px; border-radius: var(--xb-radius); background: var(--xb-surface2); font: var(--xb-font-footnote); max-width: 100%; }
  .m-file .ic { width: 16px; height: 16px; color: var(--xb-muted); }
  .m-thumb { display: block; position: relative; width: 200px; height: 112px; border-radius: var(--xb-radius); overflow: hidden; background: var(--xb-surface2); max-width: 100%; }
  .m-thumb img { position: absolute; inset: 0; display: block; width: 100%; height: 100%; object-fit: contain; }
  .m-ph { display: flex; align-items: center; justify-content: center; width: 100%; height: 100%; color: var(--xb-muted); }
  .m-thumb img[data-there] + .m-ph, .m-thumb img[data-failed] { display: none; }
  .m-more { align-self: flex-start; display: flex; align-items: center; justify-content: center; width: 30px; height: 24px; margin: -2px -4px 0; border-radius: 12px; color: var(--xb-muted); }
  .m-user > .m-more { align-self: flex-end; }
  .m-more .ic { width: calc(var(--xb-icon) - 4px); height: calc(var(--xb-icon) - 4px); }
  .m-text.streaming::after { content: ''; display: inline-block; width: 8px; height: 1em; margin-left: 2px; vertical-align: -2px; border-radius: 2px; background: var(--xb-accent); animation: xb-blink 1s steps(2) infinite; }
  xb-message > xb-actions { padding: 2px 0 0; }
  .m-user > xb-actions { justify-content: flex-end; }
  /* the line under an answer: how long it took, then quiet glyphs, each 44 to touch */
  .m-foot { display: flex; align-items: center; gap: 0; min-height: 28px; margin: 0 -8px; font: var(--xb-font-footnote); font-variant-numeric: tabular-nums; color: var(--xb-subtle); }
  .m-user > .m-foot { justify-content: flex-end; }
  .m-fmeta { padding: 0 10px 0 8px; }
  .m-glyph { position: relative; display: inline-flex; align-items: center; justify-content: center; gap: 5px; min-width: 40px; height: 32px; color: var(--xb-muted); }
  .m-glyph::after { content: ''; position: absolute; inset: -6px -2px; }
  .m-glyph .ic { width: 16px; height: 16px; }
  .m-glyph.done { color: var(--xb-ok); padding: 0 8px; }
  .m-glyph:disabled { opacity: 0.45; }

  xb-thinking { display: block; }
  .th-head { display: inline-flex; align-items: center; gap: 4px; font: var(--xb-font-subheadline); color: var(--xb-muted); padding: 2px 0; }
  .th-chev { width: 0.85em; height: 0.85em; stroke-width: 2.6; transition: transform 0.15s; }
  .think.open .th-chev { transform: rotate(90deg); }
  .th-body { margin-top: 6px; padding-left: 12px; border-left: 2px solid var(--xb-border); font: var(--xb-font-subheadline); color: var(--xb-muted); white-space: pre-wrap; overflow-wrap: anywhere; }

  .card { display: block; background: var(--xb-surface); border-radius: var(--xb-radius); box-shadow: 0 0 0 0.5px var(--xb-separator); min-width: 0; }
  .tc-head { display: flex; align-items: stretch; }
  .tc-main { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; padding: 10px 12px; text-align: left; }
  .tc-ic { display: flex; color: var(--xb-muted); }
  .tc-ic .ic { width: 1.15em; height: 1.15em; }
  .tc-main { font: var(--xb-font-subheadline); }
  .tc-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
  .tc-title { font: var(--xb-font-subheadline); font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tc-chips { display: flex; flex-wrap: wrap; gap: 4px; }
  .chip { font: var(--xb-font-caption); font-weight: 600; padding: 1px 7px; border-radius: var(--xb-radius); }
  .chip:not([class*="pill-"]) { background: var(--xb-fill); color: var(--xb-muted); }
  .st { display: flex; }
  .st .ic { width: 1.05em; height: 1.05em; stroke-width: 2.6; }
  .st-ok { color: var(--xb-ok); } .st-err { color: var(--xb-danger); } .st-can { color: var(--xb-muted); }
  .spin.st { width: 1.05em; height: 1.05em; }
  .tc-chev { width: 0.9em; height: 0.9em; color: var(--xb-muted); stroke-width: 2.6; transition: transform 0.15s; }
  .tool.open > .tc-head .tc-chev { transform: rotate(90deg); } /* its own chevron, not those of the closed cards nested in it */
  .tc-open { padding: 0 12px; color: var(--xb-accent-text); display: flex; align-items: center; }
  .tc-open .ic { width: 16px; height: 16px; }
  .tc-body { display: flex; flex-direction: column; gap: 8px; padding: 0 12px 12px; }
  .tool.s-error { box-shadow: 0 0 0 1px color-mix(in srgb, var(--xb-danger) 45%, transparent); }

  /* D324: a turn the agent works from a summary of — readable, quieter. Text in the muted colour, what was muted in
     the subtle one (both 4.5:1 on the panel and the canvas); a bubble and a card lose their fill. A button keeps its
     own look; a status colour stays what it is (a word says it too). */
  xb-message.muted, xb-thinking.muted, .card.muted:not(.live-needs) { color: var(--xb-muted); }
  .muted .m-meta, .muted .m-q, .think.muted .th-head, .think.muted .th-body, .tool.muted:not(.live-needs) .tc-ic, .tool.muted:not(.live-needs) .tc-chev,
  .wcard.muted:not(.live-needs) .wc-sub, .wcard.muted:not(.live-needs) .wc-note, .wcard.muted:not(.live-needs) .wc-ic:not([class*="tone-"]) { color: var(--xb-subtle); }
  .m-user.muted .m-bubble { background: none; }
  .card.muted:not(.live-needs) { background: none; }
  .tool.muted:not(.live-needs) .tc-title { font-weight: 500; }
  /* (what waits for the person is never quieted: a muted card with the mark needs is drawn in full, on the tint) */

  .appr, .quest { padding: 14px; display: flex; flex-direction: column; gap: 8px; box-shadow: 0 0 0 1px color-mix(in srgb, var(--xb-accent) 45%, transparent); }
  .appr.settled, .quest.settled { box-shadow: 0 0 0 0.5px var(--xb-separator); }
  .ap-head { display: flex; align-items: center; gap: 8px; }
  .ap-ic { color: var(--xb-accent-text); }
  .ap-ic.ok { color: var(--xb-ok); }
  .ap-title { font: var(--xb-font-headline); min-width: 0; overflow-wrap: anywhere; }
  .ap-text { font: var(--xb-font-subheadline); white-space: pre-wrap; overflow-wrap: anywhere; }
  .ap-note { font: var(--xb-font-footnote); color: var(--xb-muted); }
  .ap-settled { font: var(--xb-font-subheadline); color: var(--xb-muted); display: flex; flex-wrap: wrap; column-gap: 8px; }
  .ap-fb { width: 100%; resize: none; border: 0; outline: 0; border-radius: var(--xb-radius); padding: 9px 11px; background: var(--xb-surface2); font: var(--xb-font-subheadline); color: var(--xb-text); }
  .ap-opts { display: flex; flex-direction: column; gap: 8px; margin-top: 4px; }
  .ap-opts.row { flex-direction: row; justify-content: flex-end; }
  .b-opt { min-height: 44px; padding: 0 16px; border-radius: var(--xb-radius); font: var(--xb-font-headline); background: var(--xb-fill); color: var(--xb-text); }
  .ap-opts.row .b-opt { min-height: 40px; }
  .b-opt.r-primary { background: var(--xb-accent); color: var(--xb-on-accent); }
  .b-opt.r-destructive { background: color-mix(in srgb, var(--xb-danger) 14%, transparent); color: var(--xb-danger); }
  .q-fields { display: flex; flex-direction: column; gap: 10px; }
  .q-row { display: flex; flex-direction: column; gap: 4px; }
  .q-row.q-bool { flex-direction: row; align-items: center; justify-content: space-between; }
  .q-label { font: var(--xb-font-footnote); color: var(--xb-muted); }
  .q-bool .q-label { font: var(--xb-font-body); color: var(--xb-text); }
  .q-req { color: var(--xb-danger); margin-left: 2px; }
  .q-input { border: 0; outline: 0; border-radius: var(--xb-radius); padding: 10px 12px; background: var(--xb-surface2); font: var(--xb-font-body); color: var(--xb-text); width: 100%; }
  .q-desc { font: var(--xb-font-caption); color: var(--xb-muted); }
  .q-err { font: var(--xb-font-footnote); color: var(--xb-danger); }
  .q-page { margin-left: auto; font: var(--xb-font-footnote); color: var(--xb-muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .q-rows { gap: 6px; }
  .q-rows > .q-label { font: var(--xb-font-subheadline); font-weight: 600; color: var(--xb-text); }
  .q-choice { display: flex; align-items: flex-start; gap: 10px; width: 100%; min-height: 44px; padding: 10px 12px; text-align: left;
    border-radius: var(--xb-radius); background: var(--xb-surface2); box-shadow: inset 0 0 0 0.5px var(--xb-separator); font: var(--xb-font-subheadline); }
  .q-choice.on { box-shadow: inset 0 0 0 1.5px var(--xb-accent); }
  .q-choice:disabled { opacity: 1; }
  .q-box { flex: none; width: 18px; height: 18px; margin-top: 1px; border-radius: var(--xb-radius); box-shadow: inset 0 0 0 1.5px var(--xb-border); display: flex; align-items: center; justify-content: center; }
  .q-choice.on .q-box { background: var(--xb-accent); color: var(--xb-on-accent); box-shadow: none; }
  .q-box .ic { width: 13px; height: 13px; stroke-width: 3; }
  .q-cl { min-width: 0; overflow-wrap: anywhere; }
  .q-other { display: flex; flex-direction: column; gap: 4px; margin-top: 2px; }
  .q-nav { color: var(--xb-accent-text); padding: 0 4px; }
  .q-nav:disabled { color: var(--xb-muted); opacity: 0.5; }
  .quest .ap-opts.row { flex-wrap: wrap; }
  .q-skip { margin-right: auto; background: none; padding: 0 4px; font: var(--xb-font-subheadline); color: var(--xb-muted); text-align: left; }

  .plan { padding: 12px 14px; }
  .pl-head { display: flex; justify-content: space-between; font: var(--xb-font-subheadline); font-weight: 600; margin-bottom: 6px; }
  .pl-count { font-weight: 400; color: var(--xb-muted); }
  .pl-row { display: flex; align-items: flex-start; gap: 10px; padding: 4px 0; font: var(--xb-font-subheadline); }
  .pl-ic { display: flex; padding-top: 1px; }
  .pl-ic .ic { width: 1.15em; height: 1.15em; }
  .pl-completed .pl-text { color: var(--xb-muted); }
  .pl-in_progress .pl-text { font-weight: 600; }
  .pl-text { overflow-wrap: anywhere; min-width: 0; flex: 1; }
  .pl-n { flex: none; color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .pl-tag { display: inline-flex; align-items: center; gap: 4px; font: var(--xb-font-caption); font-weight: 600; padding: 1px 7px; margin-top: 1px; }
  .pl-tag .ic { width: 12px; height: 12px; }
  .pl-note { margin-top: 8px; padding-top: 8px; border-top: 0.5px solid var(--xb-separator); font: var(--xb-font-footnote); color: var(--xb-muted); }

  .diff { overflow: hidden; }
  .df-files { display: flex; flex-direction: column; }
  .df-row { display: flex; align-items: center; gap: 10px; padding: 9px 12px; text-align: left; font: var(--xb-font-footnote); width: 100%; }
  .df-row + .df-row { border-top: 0.5px solid var(--xb-separator); }
  .df-row:disabled { opacity: 1; cursor: default; }
  .df-row.tap:active { background: var(--xb-fill); }
  .df-st { flex: none; width: 1.6em; height: 1.6em; border-radius: 0.45em; display: flex; align-items: center; justify-content: center; font: var(--xb-font-caption2); font-weight: 700; background: var(--xb-fill); color: var(--xb-muted); }
  .st-A { color: var(--xb-ok); background: color-mix(in srgb, var(--xb-ok) 16%, transparent); }
  .st-D { color: var(--xb-danger); background: color-mix(in srgb, var(--xb-danger) 16%, transparent); }
  .st-M { color: var(--xb-accent-text); background: color-mix(in srgb, var(--xb-accent) 18%, transparent); }
  .df-path { flex: 1; min-width: 0; font-family: var(--xb-mono); font-variant-ligatures: none; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; direction: rtl; text-align: left; }
  .df-add { color: var(--xb-ok); font-variant-numeric: tabular-nums; }
  .df-del { color: var(--xb-danger); font-variant-numeric: tabular-nums; }
  .df-patch { margin: 0; padding: 6px 0; overflow-x: auto; font-family: var(--xb-mono); font-variant-ligatures: none; font-size: calc(var(--xb-size-footnote) * 0.95); line-height: 1.5; border-top: 0.5px solid var(--xb-separator); }
  .df-files:empty + .df-patch { border-top: 0; }
  .dl { display: block; padding: 0 12px; white-space: pre; min-width: max-content; }
  /* rev 2: numbered lines, wrapped ones, a page of them without a frame */
  .diff.plain { margin: 0 calc(-1 * var(--xb-margin)); background: var(--xb-surface); }
  .diff.plain .df-patch { border-top: 0; padding: 2px 0; }
  .df-patch.num .dl { display: flex; padding: 0 12px 0 8px; }
  .df-patch.num .dc { flex: 1; min-width: 0; }
  .df-patch.wrap .dl { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; tab-size: 2; }
  .dn, .ds { flex: none; font-style: normal; user-select: none; color: var(--xb-muted); }
  .dn { width: var(--dn, 3ch); text-align: right; font-variant-numeric: tabular-nums; }
  .ds { width: 2.2ch; text-align: center; }
  .dl-add .ds { color: var(--xb-ok); } .dl-del .ds { color: var(--xb-danger); }
  .dl-add { background: color-mix(in srgb, var(--xb-ok) 14%, transparent); }
  .dl-del { background: color-mix(in srgb, var(--xb-danger) 14%, transparent); }
  .dl-hunk { color: var(--xb-muted); background: var(--xb-fill); }
  .dl-file { color: var(--xb-muted); font-weight: 600; }

  xb-activity { display: flex; align-items: center; gap: 8px; font: var(--xb-font-footnote); color: var(--xb-muted); }
  xb-activity .spin { width: 14px; height: 14px; }
  xb-step { display: flex; align-items: flex-start; gap: 8px; font: var(--xb-font-footnote); color: var(--xb-muted); }
  .sp-glyph { flex: none; min-width: 20px; height: 20px; padding: 0 5px; border-radius: 10px; display: flex; align-items: center; justify-content: center;
    font: var(--xb-font-caption); font-weight: 700; background: var(--xb-fill); }
  .sp-glyph.tone-warn { background: color-mix(in srgb, var(--xb-warn) 18%, transparent); }
  .sp-glyph.tone-danger { background: color-mix(in srgb, var(--xb-danger) 16%, transparent); }
  .sp-glyph.tone-ok { background: color-mix(in srgb, var(--xb-ok) 16%, transparent); }
  .sp-glyph.tone-accent { background: color-mix(in srgb, var(--xb-accent) 18%, transparent); }
  .sp-text { padding-top: 1px; overflow-wrap: anywhere; min-width: 0; }

  ${PEOPLE_CSS}
`;
