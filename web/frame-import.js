/**
 * frame-import.js — an imported tile in its tile window (D290), beside
 * bx-frame (which is near its size budget). `f` is the BxFrame.
 *
 *   importMount(f)     a frame connected: when its /components row says the
 *                      tile is imported (frame-info.js), its import's item
 *                      is loaded and followed (import-store.js), and the
 *                      window draws from it
 *   importChip(f)      the status bar's chip: the import glyph, "Imported"
 *                      and the version — or the update's state (Update
 *                      available, Update waiting for you, Update failed,
 *                      Updates held) and the version it is about; a click
 *                      opens the Deploy panel
 *   importHidesLive(f) the live reload chip stands aside while the tile has
 *                      no editable deployment: its primary only ever runs
 *                      the import, which the chip above says
 *   importOpen(f)      the window opened with nothing to restore (no
 *                      session, no tab): an imported tile with no editable
 *                      deployment opens on its Deploy panel
 *   importEditable(f)  "Create an editable deployment" from the code's
 *                      read-only line or the Assistant: the Deploy panel,
 *                      and its confirmation of the add
 *
 * A tile whose row says nothing of an import, a deployment's frame
 * (apps/x+dev) and an older xbind cost nothing and draw nothing.
 */
import { html, nothing } from 'lit';
import '/vendor/bx-icons.js';
import { chipView } from '/vendor/import-model.js';
import { importItem, loadImport, watchImport, importInstalling } from '/vendor/import-store.js';
import { infoFor } from '/vendor/frame-info.js';
import { allTabs } from '/vendor/frame-ide.js';

const per = new WeakMap(); // f → {tile, row}: the /components row's import

const own = (f) => !!f.src && !String(f.src).includes('+');

export function importMount(f) {
  if (!own(f)) return;
  const tile = f.src;
  infoFor(tile).then((i) => {
    if (i?.path !== tile || !i.import || !f.isConnected || per.get(f)?.tile === tile) return;
    const r = { tile, row: i.import };
    per.set(f, r);
    const off = watchImport(tile, async () => {
      if (!f.isConnected || f.src !== tile) { off(); return; }
      r.row = (await infoFor(tile).catch(() => null))?.import || null; // a detach drops it, an update moves its version
      f.requestUpdate();
    });
    loadImport(tile);
    f.requestUpdate();
  }).catch(() => { });
}

const mine = (f) => { const r = per.get(f); return r && r.tile === f.src ? r : null; };

export function importChip(f) {
  const r = mine(f);
  if (!r) return nothing;
  const c = chipView(importItem(f.src), r.row, { installing: importInstalling(f.src) });
  if (!c) return nothing;
  return html`<button class=${'imp' + (c.tone ? ' ' + c.tone : '')} title=${c.title} aria-label=${`${c.text} ${c.version}`.trim()}
      data-import=${c.text} @click=${() => f.open('deployments')}><bx-icon name=${c.icon}></bx-icon><span class="lbl">${c.text}</span>${c.version && !f._narrow ? html`<span class="ver">${c.version}</span>` : nothing}</button>`;
}

export function importHidesLive(f) {
  const r = mine(f);
  if (!r?.row) return false;
  return !importItem(f.src)?.import?.seeded;
}

export async function importOpen(f) {
  if (!own(f)) return;
  const tile = f.src, empty = () => f._termOpen && f.src === tile && !f._sessions.length && !allTabs(f._ide).length;
  if (!empty()) return;
  const i = await infoFor(tile).catch(() => null);
  if (!i?.import) return;
  const it = importItem(tile) || await loadImport(tile);
  if (it?.import?.seeded || !empty()) return;
  f.open('deployments');
}

export async function importEditable(f) {
  f.open('deployments');
  await customElements.whenDefined('bx-deployments');
  for (let i = 0; i < 40; i++) {
    await f.updateComplete;
    const el = f.renderRoot?.querySelector('bx-deployments');
    if (el?.createEditable) return el.createEditable();
    await new Promise((r) => setTimeout(r, 50));
  }
  return null;
}

// the test surface's view of the chip (frame-deploy.js deployTestApi)
export function importChipView(f) {
  const r = mine(f);
  const c = r ? chipView(importItem(f.src), r.row, { installing: importInstalling(f.src) }) : null;
  return c ? { text: c.text, version: c.version, icon: c.icon, tone: c.tone, title: c.title, hidesLive: importHidesLive(f) } : null;
}
