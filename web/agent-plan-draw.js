/**
 * agent-plan-draw.js — a plan's lines as elements, and its contents at the
 * top (/vendor/agent-plan-draw.js, D471): what bx-agent-changes.js draws
 * from agent-plan-picture.js. A tile is its icon and name, a host a globe
 * and its port, a limit a gauge; what each is, and xbind's own sentences,
 * show on hover and on a tap (chat/tip.js); the keyboard stops at a line's
 * verb (xbind's whole sentence) and at its warnings, not at every element.
 *
 *   pictureLine(p, end)          the line itself; end: what stands at its end (Change…, the result)
 *   marksRow(p, {item, notes})   its risks, what else happens, whose rights it takes, the lines it hangs on
 *   contentsEl(rows, go)         the plan by tile; go(n): show line n
 *   drawCss                      the styles of all of it
 */
import { html, css, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js';
import '/vendor/agent-tip.js';
import { shown } from '/vendor/agent-shown.js';

const icon = (name) => (name ? html`<bx-icon name=${name}></bx-icon>` : nothing);

/** el(e): one element of a picture. */
export function el(e, gone = false) {
  if (!e) return nothing;
  const tip = e.tip || {};
  const face = e.t === 'tile' ? html`<bx-tile-icon tile=${e.tile} size="16">${icon('window')}</bx-tile-icon>` : icon(e.icon);
  return html`<span class="el ${e.t} ${gone ? 'gone' : ''}" data-el=${e.t} data-name=${`${e.dir || ''}${e.name}${e.sub || ''}`}
    data-tip-title=${tip.title || nothing} data-tip=${tip.title ? tip.text || ' ' : nothing}>${face}<span class="nm">${e.dir ? html`<span class="dir">${e.dir}</span>` : nothing}<b>${shown(e.name)}</b>${e.sub ? html`<span class="sub">${shown(e.sub)}</span>` : nothing}</span></span>`;
}

const arrow = html`<bx-icon class="to" name="arrow-right" label="to"></bx-icon>`;

/** pictureLine(p, end): verb, what it is about, and what it is joined to or becomes. */
export function pictureLine(p, end = nothing) {
  if (p.plain) return html`<div class="pic" data-picture="plain" data-said=${p.said}><span class="vb">${icon(p.icon)}</span><span class="said">${p.plain}</span>${end}</div>`;
  const out = p.was.length > 0, into = p.to.length > 0;
  return html`<div class="pic" data-picture=${p.verb} data-said=${p.said}>
    <span class="vb" tabindex="0" data-tip-title=${p.said} data-tip=${p.more.join('. ') || ' '}>${icon(p.icon)}${p.verb}</span>
    ${el(p.from)}${p.slot ? html`<span class="slot" data-slot>${p.slot}</span>` : nothing}
    ${p.source ? html`<span class="join"><span class="w">from</span>${el(p.source)}</span>` : nothing}
    ${out ? html`<span class="set" data-before>${p.was.map((e) => el(e, true))}</span>` : nothing}
    ${into ? html`<span class="set" data-after><span class="join">${arrow}${el(p.to[0])}</span>${p.to.slice(1).map((e) => el(e))}</span>` : nothing}
    ${p.ratio ? html`<span class="grow" aria-hidden="true"><i style=${`width:${Math.round(p.ratio * 100)}%`}></i></span>` : nothing}
    ${p.through.length ? html`<span class="w">through</span>${p.through.map((e) => el(e))}` : nothing}
    ${p.role ? html`<span class="join"><span class="w">as</span>${p.roleWas ? html`${el({ t: 'role', name: p.roleWas }, true)}${arrow}` : nothing}${el(p.role, !into && out)}</span>` : nothing}
    ${end}</div>`;
}

const mark = (m, cls, attrs = {}) => html`<span class="mk ${cls}" tabindex=${cls === 'bad' ? '0' : nothing} data-mark=${m.id || nothing} data-warning=${attrs.warning || nothing} data-admin=${attrs.admin || nothing} data-tip=${m.full}>${icon(m.icon)}<span>${m.text}</span></span>`;

/** marksRow(p, o): o.admin {tag, full}, o.needs the numbers of the lines it needs, o.go(n) shows one, o.later: a needed line's tile doesn't exist yet. */
export function marksRow(p, o = {}) {
  const jump = (ns) => ns.map((n) => html`<button class="ref" data-goto=${n} @click=${() => o.go && o.go(n)} aria-label=${`Show line ${n}`}>${n}</button>`);
  const has = p.risks.length || p.marks.length || o.admin || (o.needs || []).length;
  if (!has) return nothing;
  return html`<div class="marks" data-marks>
    ${p.risks.map((r) => (r.whole ? html`<span class="mk bad whole" data-warning=${r.tag}>${icon(r.icon)}<span>${r.tag === 'WARNING' ? nothing : html`<b class="tg">${r.tag}</b> `}${r.full}</span></span>` : mark({ icon: r.icon, text: r.text, full: r.full }, 'bad', { warning: r.tag })))}
    ${o.admin ? mark({ id: 'admin', icon: 'shield', text: o.admin.tag, full: o.admin.full }, 'adm', { admin: o.admin.tag }) : nothing}
    ${p.marks.map((m) => mark(m, ''))}
    ${(o.needs || []).length ? html`<span class="mk" data-needs="needs" data-tip-title=${`Needs line ${o.needs.join(', ')}`} data-tip=${`Unticking that unticks this.${o.later ? ' Checked again once that exists.' : ''}`}>${icon('link')}<span>needs</span>${jump(o.needs)}</span>` : nothing}</div>`;
}

const STATE = { on: 'Ticked', off: 'Not ticked', no: 'Can’t be ticked' };

/** contentsEl(rows, go): the plan at a glance, a row for each tile and a button for each of its lines. */
export function contentsEl(rows, go) {
  return html`<nav class="toc" aria-label="Contents" data-contents>${rows.map((r) => html`<div class="tr" data-toc=${r.tile}>
      <span class="who">${r.tile ? html`<bx-tile-icon tile=${r.tile} size="16">${icon('window')}</bx-tile-icon>` : icon('home')}<span class="nm"><span class="dir">${r.dir}</span><b>${r.name}</b></span></span>
      <span class="sts">${r.steps.map((s) => html`<button class="st ${s.state}" data-goto=${s.n} data-state=${s.state} data-tip-title=${s.said} data-tip=${[`${STATE[s.state] || s.state}`, ...s.risks].join(': ')} aria-label=${`Line ${s.n}: ${s.said}, ${STATE[s.state] || s.state}`} @click=${() => go(s.n)}>
        <span class="no">${s.n}</span>${icon(s.icon)}<span>${s.label}</span>${s.risks.length ? html`<bx-icon class="rk" name="warning" label="has a warning"></bx-icon>` : nothing}</button>`)}</span></div>`)}</nav>`;
}

export const drawCss = css`
  /* the line, and what comes with it beside it where both fit */
  .head { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 16px; min-width: 0; }
  .pic { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-width: 0; line-height: 24px; }
  .pic .vb { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; cursor: help; }
  .pic .vb bx-icon { color: var(--bx-muted, #A3A6B6); }
  .pic .said { font-weight: 600; min-width: 0; flex: 1 1 200px; line-height: 20px; }
  .pic .w, .pic .to { color: var(--bx-muted, #A3A6B6); flex: none; }
  .pic .to { width: 14px; height: 14px; }
  .pic .set { display: inline-flex; flex-wrap: wrap; gap: 4px; min-width: 0; }
  .pic .join { display: inline-flex; align-items: center; gap: 6px; min-width: 0; max-width: 100%; }
  .el { display: inline-flex; align-items: center; gap: 5px; min-width: 0; max-width: 100%; box-sizing: border-box; min-height: 24px; padding: 1px 7px; cursor: help; line-height: 20px;
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
  .el bx-icon, .el bx-tile-icon, .toc bx-tile-icon { flex: none; width: 16px; height: 16px; }
  .el bx-icon { color: var(--bx-muted, #A3A6B6); }
  .el .nm, .toc .nm { min-width: 0; overflow-wrap: anywhere; }
  .el b, .toc .nm b { font-weight: 600; }
  .el .dir, .el .sub, .toc .dir { color: var(--bx-muted, #A3A6B6); }
  .el.tile { padding-left: 4px; }
  .el.role, .el.value { background: none; cursor: default; }
  .el.role[data-tip] { cursor: help; }
  .el.gone { border-style: dashed; background: none; }
  .el.gone .nm { color: var(--bx-muted, #A3A6B6); text-decoration: line-through; }
  .slot { font: var(--bx-font-code, 450 14px/20px "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); color: var(--bx-text, #E9EAF0); }
  .grow { display: inline-block; width: 72px; height: 6px; background: var(--bx-ok, #A3CF5E); border-radius: var(--bx-radius, 2px); overflow: hidden; }
  .grow i { display: block; height: 100%; background: var(--bx-muted, #A3A6B6); }
  .marks { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: flex-start; font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .mk { display: inline-flex; align-items: flex-start; gap: 4px; min-width: 0; line-height: 18px; color: var(--bx-muted, #A3A6B6); cursor: help; }
  .mk bx-icon { flex: none; width: 14px; height: 14px; margin-top: 2px; }
  .mk.bad { color: var(--bx-danger, #FF7A7A); font-weight: 600; }
  .mk.adm { color: var(--bx-warn, #F2994A); }
  .mk.whole { flex: 1 1 100%; cursor: default; }
  .mk .tg { letter-spacing: var(--bx-tracking-micro, 0.09em); }
  .mk .ref { min-height: 0; height: 18px; padding: 0 5px; border: 1px solid var(--bx-border-strong, #666A7E); background: none; color: inherit; font: inherit; letter-spacing: inherit; font-variant-numeric: tabular-nums; cursor: pointer; }
  .mk .ref:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .toc { display: grid; grid-template-columns: fit-content(40%) 1fr; gap: 6px 12px; padding: 8px 12px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); }
  .toc .tr { display: contents; }
  .toc .who { display: inline-flex; align-items: center; gap: 6px; min-width: 0; line-height: 24px; align-self: start; }
  .toc .sts { display: flex; flex-wrap: wrap; gap: 4px; min-width: 0; }
  .toc .st { display: inline-flex; align-items: center; gap: 5px; min-height: 0; height: 24px; padding: 0 7px 0 0; max-width: 100%; white-space: nowrap; cursor: pointer; background: none; color: var(--bx-muted, #A3A6B6);
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .toc .st:hover { background: var(--bx-control-hover, #33353F); }
  .toc .st > span:not(.no) { overflow: hidden; text-overflow: ellipsis; }
  .toc .st bx-icon { flex: none; width: 14px; height: 14px; }
  .toc .no { align-self: stretch; display: inline-flex; align-items: center; justify-content: center; min-width: 20px; padding: 0 3px; font-variant-numeric: tabular-nums; border-right: 1px solid var(--bx-border, #33353F); }
  .toc .st.on, .toc .st.applied { color: var(--bx-text, #E9EAF0); border-color: var(--bx-accent, #8C9BFF); }
  .toc .st.on .no, .toc .st.applied .no { background: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); border-color: var(--bx-accent, #8C9BFF); }
  .toc .st.no { border-style: dashed; }
  .toc .rk { color: var(--bx-danger, #FF7A7A); }
  .el:focus-visible, .mk:focus-visible, .vb:focus-visible, .st:focus-visible, .ref:focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: 1px; }
  /* narrow (a phone, the dock): a tile's lines run on after its name */
  @media (max-width: 640px) { .toc { display: flex; flex-direction: column; gap: 6px; padding: 8px; } .toc .tr { display: flex; flex-wrap: wrap; gap: 4px; } .toc .sts { display: contents; } .toc .who { margin-right: 4px; } }
  @container (max-width: 560px) { .toc { display: flex; flex-direction: column; gap: 6px; padding: 8px; } .toc .tr { display: flex; flex-wrap: wrap; gap: 4px; } .toc .sts { display: contents; } .toc .who { margin-right: 4px; } }
  @media (pointer: coarse) { .toc .st { height: 32px; } .toc .no { min-width: 26px; } .mk .ref { height: 26px; padding: 0 9px; } }
`;
