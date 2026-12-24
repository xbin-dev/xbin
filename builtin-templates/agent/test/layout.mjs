// layout.mjs — the tile is an app shell, so two things must hold at EVERY size
// the shell can hand it: the document never scrolls, and the message composer
// is always on screen at the bottom.
//
// This exists because the failure was silent and easy to reintroduce: a flat
// `min-height: 640px` on .wrap kept the layout 640px tall inside a shorter
// card, which pushed the composer below the fold with no visible cause. Card
// bodies embed tiles with height="100%" (shell/bx-shell.js), so the tile gets
// whatever height the card has — often well under 640.
//
//   node test/layout.mjs        (needs playwright + a chromium build)
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';

const here = dirname(fileURLToPath(import.meta.url));

let chromium;
try {
  ({ chromium } = await import('/usr/local/node/lib/node_modules/playwright/index.mjs'));
} catch {
  try { ({ chromium } = await import('playwright')); } catch {
    console.log('SKIP: playwright not installed');
    process.exit(0);
  }
}

// Load the real index.html for its real CSS; drop the module (it needs the
// xbin global and /vendor) and stub the theme tokens.
const html = readFileSync(join(here, '..', 'index.html'), 'utf8')
  .replace(/<script type="module"[\s\S]*?<\/script>/g, '')
  .replace(/<link rel="stylesheet" href="\/vendor\/theme.css">/,
    '<style>:root{--bx-border:#ccc;--bx-panel:#fff;--bx-panel-2:#f4f4f4;--bx-text:#111;' +
    '--bx-muted:#777;--bx-accent:#b57e10;--bx-mono:monospace;--bx-red:#c33;--bx-green:#3a3}</style>');

// What head.js puts at the top, folded as head-fit.js folds it at the 480px
// the tile has in a minimum-width column (its own test: test/head.mjs).
const TOPBAR = `<div class="headrow" data-fold="4"><button class="btn ghost btnsm icon navbtn">≡</button><span class="title" style="min-width:64px">a fairly long run title that takes room</span>
  <span class="hstate bx-working" data-state="working">working</span><span class="hsp"></span>
  <button class="btn ghost btnsm hbtn"><span class="w">Files</span><span class="n"> 2</span></button><button class="btn ghost btnsm hbtn sharebtn"><span class="w">Share</span></button>
  <button class="btn ghost btnsm icon hmore">…</button></div>
  <div class="pins"><div class="taskpin"><button class="tasktoggle">Task +2</button><span class="taskline">the latest request, which is long enough that its line has to be cut short with an ellipsis</span></div></div>`;

let failures = 0;
const ok = (name, cond, extra = '') => {
  if (!cond) { console.log(`FAIL  ${name}  ← ${extra}`); failures++; }
  return cond;
};

const browser = await chromium.launch();
const page = await browser.newPage();

const SCENARIOS = [
  ['empty', () => {}],
  ['busy timeline', () => {
    document.getElementById('timeline').innerHTML =
      Array.from({ length: 80 }, (_, i) => `<div class="ev user"><div class="body">message ${i}</div></div>`).join('');
  }],
  ['render pane open', () => {
    document.getElementById('preview').hidden = false;
    document.getElementById('timeline').innerHTML = '<div style="height:3000px">tall</div>';
  }],
  ['pane maximized', () => {
    document.getElementById('preview').hidden = false;
    document.getElementById('main').classList.add('prev-max');
  }],
  ['workflow pane', () => {
    document.getElementById('workflow').hidden = false;
    document.getElementById('main').classList.add('wfon');
    document.getElementById('wf-body').innerHTML = Array.from({ length: 50 }, (_, i) =>
      `<div class="wfn" data-n="${i}" style="--d:${i % 4}">
         <span class="nm"><span class="dot running"></span><span class="tt">a deliberately long model-authored node title that must never widen the row ${i}</span></span>
         <span class="cost">91 234<i class="share"><i style="width:60%"></i></i></span>
         <span class="sub blk">⛔ waiting on #${i + 1}, #${i + 2} — and a long explanation that must ellipsize</span>
       </div>`).join('');
  }],
  ['workflow + render pane', () => {
    document.getElementById('workflow').hidden = false;
    document.getElementById('main').classList.add('wfon');
    document.getElementById('preview').hidden = false;
  }],
  ['this conversation open', () => {
    document.getElementById('conv').hidden = false;
    document.getElementById('conv').innerHTML = '<div class="cvhd"><b class="cvt">a fairly long run title that takes room</b></div><div class="cvbd"><div style="flex:none;height:3000px">tall files</div></div>';
  }],
  ['settings open', () => {
    document.getElementById('settings').hidden = false;
    document.getElementById('sbd').innerHTML = '<div style="height:3000px">tall settings</div>';
  }],
];

// 220px is far below anything the shell produces; if it holds there it holds.
// 380 is a phone's stacked card: the narrow layout (one column, the list a
// drawer).
const HEIGHTS = [220, 320, 420, 500, 640, 900];
const WIDTHS = [380, 700, 1100];

for (const [w] of WIDTHS.map((x) => [x])) {
  for (const [label, setup] of SCENARIOS) {
    for (const h of HEIGHTS) {
      await page.setViewportSize({ width: w, height: h });
      await page.setContent(html);
      await page.evaluate(TOPBAR ? ((t) => { document.getElementById('top').innerHTML = t; }) : null, TOPBAR);
      await page.evaluate(setup);
      await page.waitForTimeout(20);

      const m = await page.evaluate(() => {
        const se = document.scrollingElement;
        const r = (s) => {
          const el = document.querySelector(s);
          if (!el || el.hidden) return null;
          const b = el.getBoundingClientRect();
          return { top: Math.round(b.top), bottom: Math.round(b.bottom), h: Math.round(b.height) };
        };
        return {
          vScroll: se.scrollHeight - se.clientHeight,
          hScroll: se.scrollWidth - se.clientWidth,
          composer: r('.composer'),
          timeline: r('#timeline'),
          preview: r('#preview'),
          workflow: r('#workflow'),
          // The document-level check is NOT enough for the tree: a nowrap row
          // scrolls the PANE, not the document, and that is exactly the bug
          // this layout risks.
          wfOverflow: (() => {
            const b = document.getElementById('wf-body');
            return b && !document.getElementById('workflow').hidden ? b.scrollWidth - b.clientWidth : 0;
          })(),
          vh: innerHeight,
        };
      });

      const tag = `w=${w} ${label.padEnd(16)} vh=${String(h).padStart(3)}`;
      ok(`${tag}: no vertical document scroll`, m.vScroll === 0, `scroll=${m.vScroll}`);
      // The 700px rule: a tile must never scroll sideways.
      ok(`${tag}: no horizontal document scroll`, m.hScroll === 0, `scroll=${m.hScroll}`);
      ok(`${tag}: composer on screen`, m.composer && m.composer.bottom <= m.vh + 1,
        `bottom=${m.composer?.bottom} vh=${m.vh}`);
      ok(`${tag}: composer flush to the bottom`, m.composer && Math.abs(m.composer.bottom - m.vh) <= 1,
        `bottom=${m.composer?.bottom} vh=${m.vh}`);
      ok(`${tag}: composer not squashed`, m.composer && m.composer.h >= 30, `h=${m.composer?.h}`);
      ok(`${tag}: workflow pane does not scroll sideways`, m.wfOverflow === 0, `by ${m.wfOverflow}px`);
      if (m.workflow) {
        ok(`${tag}: workflow above the composer`,
          m.workflow.bottom <= m.composer.top + 1, `wf=${m.workflow.bottom} composer=${m.composer.top}`);
      }
      // The render pane must yield height to the composer, not the reverse.
      if (m.preview) {
        ok(`${tag}: pane above the composer`, m.preview.bottom <= m.composer.top + 1,
          `pane=${m.preview.bottom} composer=${m.composer.top}`);
      }
    }
  }
}

// At a comfortable height the pane must still be worth having, and the
// timeline must keep room to read.
await page.setViewportSize({ width: 700, height: 900 });
await page.setContent(html);
await page.evaluate(() => { document.getElementById('preview').hidden = false; });
const roomy = await page.evaluate(() => ({
  preview: Math.round(document.getElementById('preview').getBoundingClientRect().height),
  timeline: Math.round(document.getElementById('timeline').getBoundingClientRect().height),
}));
ok('900px: render pane is usefully sized', roomy.preview >= 250, `h=${roomy.preview}`);
ok('900px: timeline keeps room', roomy.timeline >= 250, `h=${roomy.timeline}`);

await browser.close();
console.log(failures ? `\n${failures} FAILURE(S)` : `all layout checks passed (${HEIGHTS.length} heights × ${SCENARIOS.length} states × ${WIDTHS.length} widths)`);
process.exit(failures ? 1 : 0);
