// shell/side-css.js — the sidebar's stylesheet (bx-side.js, D405).
//
// A switcher over the section it shows, which takes the room; a section pulled
// out is a pane under it: its header stays in view (28 px, caps, the pane's own
// shade), its body scrolls by itself, and it is as tall as its rows up to a
// third, or as tall as the person dragged it. Rows are
// one shape everywhere: an icon, the name, the marks, and one ⋯; what holds
// rows is the bracket around them. The two text colours of its own,
// --bx-pane-side-item and -quiet, have no fallback: an xbind whose theme
// lacks them gives the sidebar's text colour, in either theme. Every colour and size is a --bx-*
// token (docs/theme-tokens.md), the fallbacks Concrete Night's.
import { css } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import { baseCss } from './shell-css.js';

export const sideCss = [scrollCss, baseCss, css`
    :host { display: flex; flex-direction: column; box-sizing: border-box; overflow: hidden;
      background: linear-gradient(to bottom, var(--bx-pane-side, #13141A), var(--bx-pane-side-to, #1A1B21) var(--bx-pane-run, 240px)); font: var(--bx-font-ui, 450 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    .root { --row: var(--bx-row, 28px); display: flex; flex-direction: column; flex: 1; min-height: 0; }

    /* ---- the switcher: an icon and a word each, the one shown underlined as the screens' tabs are ---- */
    .root { container-type: inline-size; } /* (narrow: the rules at the end) */
    .views { flex: none; display: flex; box-sizing: border-box; height: 32px; background: var(--bx-pane-bar, #1F2028); border-bottom: 1px solid var(--bx-pane-edge, #41434E); }
    .view { flex: 1 1 auto; min-width: 0; display: inline-flex; align-items: center; justify-content: center; gap: 5px; padding: 0 5px; cursor: pointer; user-select: none; color: var(--bx-pane-side-quiet);
      font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: 0; font-weight: 600; }
    .view:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-hover, #2A2B34); }
    .view.on { color: var(--bx-text, #E9EAF0); box-shadow: inset 0 -2px 0 var(--bx-accent, #8C9BFF); }
    .view:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
    /* where a section being dragged would land: the list (a pane of its own), the tabs (back) */
    .views.landing { background: var(--bx-selection, #262C5C); }
    .sec.landing::after { content: 'Its own pane here'; position: absolute; left: 4px; right: 4px; bottom: 4px; height: 34%; display: flex; align-items: center; justify-content: center; z-index: 4; pointer-events: none;
      color: var(--bx-selection-text, #E9EAF0); background: var(--bx-selection, #262C5C); border: 1px dashed var(--bx-accent, #8C9BFF); border-radius: var(--bx-radius, 2px); opacity: 0.94; }

    /* ---- under it: the filter over every section, the shown one's buttons, the sidebar's fold ---- */
    .side-search { flex: none; display: flex; align-items: center; gap: 2px; padding: 6px 4px 6px 8px; }
    .side-q { margin-right: 2px; }
    .tools { flex: none; display: inline-flex; gap: 2px; }
    .side-q { flex: 1; min-width: 0; box-sizing: border-box; height: var(--bx-control-h, 28px); padding: 0 8px;
      color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028);
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
    .ib { flex: none; display: inline-flex; align-items: center; justify-content: center; box-sizing: border-box; min-width: 24px; height: 24px; padding: 0; cursor: pointer;
      border: 0; border-radius: var(--bx-radius, 2px); background: none; color: var(--bx-pane-side-quiet); }
    .ib:hover { background: var(--bx-control-hover, #33353F); color: var(--bx-text, #E9EAF0); }
    .ib:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }

    /* ---- a section ---- */
    .sec { flex: none; display: flex; flex-direction: column; min-height: 28px; position: relative; }
    .sec.open { flex: 0 1 auto; max-height: 34%; min-height: 84px; }
    .sec.open.sized { max-height: none; }
    .sec.open.fill { flex: 1 1 0; max-height: none; min-height: 112px; }
    /* a filter's: the first list with a match takes what the others, a third at most each, leave */
    .find > .sec.open { flex: none; }
    .find > .sec.open:first-of-type:not(.sys) { flex: 0 1 auto; max-height: none; }
    .sec.sys.open { flex: none; max-height: none; min-height: 0; }
    .sech { flex: none; display: flex; align-items: center; gap: 2px; box-sizing: border-box; height: 28px; padding: 0 4px 0 0;
      background: var(--bx-pane-bar, #1F2028); border-top: 1px solid var(--bx-pane-edge, #41434E); border-bottom: 1px solid transparent; }
    .sec.open > .sech { border-bottom-color: var(--bx-border, #33353F); }
    .sect { flex: 1; min-width: 0; display: flex; align-items: center; gap: 4px; height: 100%; padding: 0 0 0 4px; cursor: pointer; user-select: none; text-align: left; overflow: hidden;
      border: 0; background: none; color: var(--bx-text, #E9EAF0);
      font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: 0.04em; text-transform: uppercase; }
    .sect.still { padding-left: 8px; cursor: default; }
    .sect:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
    .sect .vi, .view bx-icon { flex: none; }
    .sect .vi { color: var(--bx-pane-side-quiet); }
    .sect .st { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .ib.az { min-width: 32px; font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: 0; }
    .ib.az[aria-pressed=true] { background: var(--bx-selection, #262C5C); color: var(--bx-selection-text, #E9EAF0); }
    /* the header's menu shows under the pointer or the keys, first of the buttons, so the others stay put */
    .sech .dots, .sech .back { display: none; }
    .sech:hover .dots, .sech:focus-within .dots, :host(.drawer) .sech .dots, .sech:hover .back, .sech:focus-within .back, :host(.drawer) .sech .back { display: inline-flex; }
    .n { flex: none; font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: 0; color: var(--bx-pane-side-quiet); font-variant-numeric: tabular-nums; }
    .secb { flex: 1 1 auto; min-height: 0; overflow-y: auto; overflow-x: hidden; padding: 2px 0 8px; }
    /* the edge above a section, dragged: how tall it is (a double click: by its rows again) */
    .grab { position: absolute; left: 0; right: 0; top: -3px; height: 6px; z-index: 2; cursor: row-resize; touch-action: none; }
    .grab:hover, .grab.on { background: var(--bx-accent, #8C9BFF); opacity: 0.6; }

    /* ---- a row ---- */
    .item, .group { position: relative; display: flex; align-items: center; gap: 6px; box-sizing: border-box; min-height: var(--row);
      padding: 0 4px 0 8px; cursor: pointer; white-space: nowrap; overflow: hidden; user-select: none; color: var(--bx-text, #E9EAF0); }
    .item:hover { background-color: var(--bx-control-hover, #33353F); }
    .item:focus-visible, .group:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
    .tri { flex: none; display: inline-flex; width: 16px; color: var(--bx-pane-side-quiet); }
    .ic { flex: none; display: inline-flex; align-items: center; justify-content: center; width: 16px; line-height: 16px; color: var(--bx-pane-side-item); }
    .nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
    /* not open: a step under the text; open (a window on this screen, a tab): strong, with a rule; the one in front: the selection */
    .item .nm { color: var(--bx-pane-side-item); }
    .item.open .nm { color: inherit; font-weight: 600; }
    .item.open .ic { color: inherit; }
    .item.active, .item.on { background-color: var(--bx-selection, #262C5C); color: var(--bx-selection-text, #E9EAF0); }
    .item.open::before, .item.on::before { content: ''; position: absolute; left: 0; top: 0; bottom: 0; width: 2px; background: var(--bx-muted, #A3A6B6); }
    .item.active::before, .item.on::before { background: var(--bx-accent, #8C9BFF); }
    .item.hid { opacity: 0.6; }
    .item.dropinto { box-shadow: inset 0 2px 0 var(--bx-accent, #8C9BFF); }
    /* ---- what holds rows, a folder or an owner's group: the line drawn around them, its name set into it (D405).
       Folded, the line alone; an owner's is the stronger one. It lights up with anything in it under the pointer ---- */
    .br { --line: var(--bx-border-strong, #666A7E); position: relative; margin: 0 6px 1px 8px; padding: 0; }
    .br.owner { --line: var(--bx-muted, #A3A6B6); }
    .br .br { margin: 0 0 1px 6px; }
    .br.open { padding-bottom: 4px; }
    .br.open::before { content: ''; position: absolute; left: 0; top: calc(var(--row) / 2 - 1px); bottom: 0; box-sizing: border-box; width: 9px; border: solid var(--line); border-width: 0 0 2px 2px; pointer-events: none; }
    .br > .item { margin-left: 2px; overflow: visible; }
    .br > .item.open::before, .br > .item.on::before { left: -2px; } /* an open one's rule is a stretch of the line itself */
    .br > .item.open:not(.active, .on)::before { background: var(--bx-text, #E9EAF0); }
    .group { gap: 7px; padding: 0; }
    .group > i { flex: none; width: 9px; height: 2px; background: var(--line); }
    .group > i.run { flex: 1; min-width: 6px; }
    .group .nm { flex: 0 1 auto; font-weight: 600; }
    .group .ic { color: inherit; }
    @media (hover: hover) { .br:hover { --line: var(--bx-accent, #8C9BFF); } }
    .br:has(:focus-visible), .br:has(> .dropping) { --line: var(--bx-accent, #8C9BFF); }
    .group.dropping { color: var(--bx-selection-text, #E9EAF0); background-color: var(--bx-selection, #262C5C); }
    /* a tab group (D434): its glyph before its name; the list lights up under one dragged to it */
    .tabgroup { gap: 5px; }
    .sec.taking > .secb { box-shadow: inset 0 0 0 2px var(--bx-accent, #8C9BFF); }
    /* its one button comes out at the line's end, which makes room */
    .group .more { position: absolute; right: -5px; top: 50%; translate: 0 -50%; }
    .group:has(.more):hover, .group:has(.more):focus-within { padding-right: 20px; }
    :host(.drawer) .group:has(.more) { padding-right: 32px; }
    /* (a tab group with closed tabs has a second one, which opens them) */
    .group .more.all { right: 19px; }
    .group:has(.all):hover, .group:has(.all):focus-within { padding-right: 44px; }
    :host(.drawer) .group:has(.all) { padding-right: 68px; }
    :host(.drawer) .group .more.all { right: 31px; }
    .more { opacity: 0; }
    .item:hover .more, .group:hover .more, .item:focus-within .more, .group:focus-within .more, :host(.drawer) .more { opacity: 1; }
    /* the marks a row carries, before its ⋯ */
    .own { flex: 0 1 auto; min-width: 24px; max-width: 34%; text-align: right; overflow: hidden; text-overflow: ellipsis; font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-pane-side-quiet); }
    .hidb { flex: none; display: inline-flex; align-items: center; box-sizing: border-box; height: 18px; padding: 0 4px; color: var(--bx-muted, #A3A6B6);
      font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: 0; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
    .item .err { display: inline-flex; color: var(--bx-danger, #FF7A7A); }
    /* decisions waiting on a tile (D195): its key flag, and a closed folder's count of such tiles */
    .item .pq { flex: none; color: var(--bx-warn, #F2994A); }
    /* a backend being built or starting (D196) */
    .item .bld { flex: none; color: var(--bx-accent, #8C9BFF); }
    .pqn { flex: none; display: inline-flex; align-items: center; gap: 3px; color: var(--bx-warn, #F2994A);
      font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    /* a tile page's badge (D194, xbin.meta) */
    .item .tbadge { flex: none; box-sizing: border-box; min-width: 18px; height: 18px; padding: 0 5px; border-radius: var(--bx-radius, 2px); text-align: center;
      background: var(--bx-hover, #2A2B34); color: var(--bx-accent, #8C9BFF); font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .item .dirty { color: var(--bx-warn, #F2994A); }
    .item .ro { color: var(--bx-subtle, #8E91A2); }
    .empty { color: var(--bx-muted, #A3A6B6); padding: 12px 16px; font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }

    /* ---- a section's edit bar while its shared folders are curated (D55) ---- */
    .secbar { margin: 2px 8px 4px; padding: 6px 8px;
      font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-text, #E9EAF0);
      background: var(--bx-info-bg, #30323B); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
    .secbar .l { display: flex; align-items: center; gap: 6px; margin-bottom: 4px; }
    .secbar .newer { display: flex; align-items: flex-start; gap: 4px; color: var(--bx-warn, #F2994A); margin-bottom: 4px; }
    .secbar .newer a { color: var(--bx-link, #8C9BFF); cursor: pointer; text-decoration: underline; }
    /* (its buttons keep their words on one line: Save for everyone goes under the others, at the right, when the
       sidebar is too narrow for all three) */
    .secbar .r { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
    .mini { flex: none; display: inline-flex; align-items: center; gap: 4px; box-sizing: border-box; height: 24px; padding: 0 6px; cursor: pointer; white-space: nowrap;
      border: 0; border-radius: var(--bx-radius, 2px); background: none; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-ui, 450 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    .mini:hover { background: var(--bx-control-hover, #33353F); color: var(--bx-text, #E9EAF0); }
    .mini.go { margin-left: auto; color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); padding: 0 8px; font-weight: 600; }
    .mini.go:hover { background: var(--bx-accent-hover, #A9B4FF); }
    .mini.go:disabled { opacity: 0.5; cursor: default; }

    /* ---- the foot: Organisations, and System for an admin ---- */
    .gap { flex: 1 1 0; min-height: 0; }
    .orgbtn { flex: none; display: flex; align-items: center; gap: 6px; box-sizing: border-box; width: 100%; height: 28px; padding: 0 8px; cursor: pointer; text-align: left;
      color: var(--bx-text, #E9EAF0); background: var(--bx-pane-bar, #1F2028); border: 0; border-top: 1px solid var(--bx-pane-edge, #41434E); }
    .orgbtn:hover { background: var(--bx-hover, #2A2B34); }
    .orgbtn:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
    .orgbtn bx-icon { color: var(--bx-muted, #A3A6B6); }
    .orgbtn .n { color: var(--bx-warn, #F2994A); }
    /* as many of its numbers as the word leaves room for, whole ones; a vault that isn't open shows whatever goes */
    .sys .sect { flex: 1 0 auto; }
    .sum { flex: 0 1 auto; min-width: 0; display: inline-flex; flex-wrap: wrap; justify-content: flex-end; align-content: flex-start; height: 18px; overflow: hidden; padding-right: 4px; white-space: nowrap; font: var(--bx-font-code, 500 13px/18px ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); color: var(--bx-muted, #A3A6B6); text-transform: none; }
    .sum i { height: 18px; } /* the first line's: a number that doesn't fit goes under it, out of sight */
    .sum span + span { margin-left: 6px; }
    @container (min-width: 240px) { .sum span + span { margin-left: 12px; } }
    .sys .sect:has(+ .must) { flex: 1 1000 auto; min-width: 44px; }
    .sum.must { display: block; text-overflow: ellipsis; }
    .sum .bad { color: var(--bx-danger, #FF7A7A); font-weight: 700; }
    .sysfoot { padding: 4px 12px 8px; }
    /* a key and its value: apart by a gap at least; a value too long for the line goes under its key, at the right */
    .sysrow { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline; column-gap: 8px; margin-top: 4px; }
    .sysrow .l { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .sysrow .v { margin-left: auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; font: var(--bx-font-code, 500 13px/18px ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); color: var(--bx-text, #E9EAF0); }
    .sysrow .v.ok { color: var(--bx-ok, #A3CF5E); }
    .sysrow .v.bad { color: var(--bx-danger, #FF7A7A); font-weight: 700; }
    .sysrow .v.dirty { color: var(--bx-warn, #F2994A); }
    .sysbar { height: 4px; border-radius: var(--bx-radius, 2px); background: var(--bx-border, #33353F); overflow: hidden; margin-top: 2px; }
    .sysbar .fill { height: 100%; background: var(--bx-muted, #A3A6B6); transition: width var(--bx-dur-window, 240ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
    /* ---- a narrow sidebar: icons for words, the filter on a line of its own, the names before what stands beside them ---- */
    @container (max-width: 205px) {
      .view:not(.on) .vl { display: none; }
      .own { display: none; }
      .item .more { position: absolute; right: 0; top: 50%; translate: 0 -50%; background-color: var(--bx-control-hover, #33353F); }
    }
    @container (max-width: 190px) {
      .side-search { flex-wrap: wrap; }
      .side-q { flex: 1 1 calc(100% - 32px); }
      .side-search > .tools { order: 1; flex: 1 0 100%; justify-content: flex-end; }
      .sech .az:not([aria-pressed=true]) { display: none; }
      .sech:hover .az, .sech:focus-within .az { display: inline-flex; }
    }
    @container (max-width: 160px) { .vl { display: none; } }
    @media (max-width: 820px) {
      /* rows: tap-sized, long-press opens the row's menu (no callout) */
      .root { --row: 40px; }
      .item, .group { -webkit-touch-callout: none; }
      .sech, .sec, .orgbtn, .views { min-height: 40px; }
      .sech .ib, .side-search .ib, .more { min-width: 36px; height: 36px; }
      /* one scroll for the drawer, each header held at its top while its rows pass */
      .root { overflow-y: auto; }
      .sec, .sec.open, .sec.open.fill { flex: none; max-height: none; min-height: 40px; }
      .views { position: sticky; top: 0; z-index: 4; }
      .sech { position: sticky; top: 40px; z-index: 3; }
      .secb { overflow: visible; }
    }
`];
