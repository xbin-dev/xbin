/**
 * partitions-deleted.js — a person's own data in deleted partitioned tiles,
 * on their partitions page (/xbin/partitions; D351, D352): a deleted tile is
 * held until its wipe, and the people whose partitions it held never find
 * them in an admin's recovery archive — each downloads their own here, a
 * card per tile ("Download my data", part: "mine"), with the wipe's date,
 * until the wipe. xbind tells each of them once, with a link to this page
 * at the tile (#tile=<path>, which lands on the card).
 *
 *   loadDeleted(fetch) → the records GET /tiles/deleted lists with
 *                        archive.mine (none on an xbind without them)
 *   deletedSection(page, records)   the cards
 *   deletedSheet(page)              the archive sheet, while one is open
 *
 * The page keeps `_deleted` (the records) and `_mineSheet` (the record whose
 * sheet is open). The download is the browser's own, through the one-time
 * link the archive route answers; an optional password with Generate.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { routes, answer, dateWords, untilWords, soon } from '/vendor/tile-delete-words.js';
import '/vendor/tiles-deleted-sheets.js';

export async function loadDeleted(fetchFn) {
  try {
    const a = await answer(await fetchFn(routes.list));
    return a.ok ? (a.data?.deleted ?? []).filter((r) => r?.archive?.mine && r.state === 'deleted') : [];
  } catch { return []; }
}

export function deletedSection(page, recs) {
  if (!recs?.length) return nothing;
  return html`<section id="deleted">
    <h2>Deleted tiles with your data <span class="n">${recs.length}</span></h2>
    <p class="muted small">These tiles were deleted. Your partition of each is held until its wipe, and only you can download it: it is never in an admin’s recovery archive.</p>
    ${recs.map((r) => {
      const at = r.wipe?.at || r.wipesAt;
      return html`<div class="card" data-tile=${r.tile} data-deleted=${r.id}>
        <div class="head"><h3>${r.tile}</h3><span class="chip warn">deleted</span></div>
        <dl class="facts">
          <dt>Deleted</dt><dd>${dateWords(r.committed || r.at)}</dd>
          <dt>Your data</dt><dd class=${soon(at) ? 'warn' : ''} data-wipe-at=${at}>held until ${dateWords(at)} <span class="muted">(${untilWords(at)})</span>, then wiped</dd>
        </dl>
        <div class="acts"><button class="primary" data-download-mine ?disabled=${page.readOnly()} @click=${() => { page._mineSheet = r; }}>Download my data</button></div>
      </div>`;
    })}
  </section>`;
}

export function deletedSheet(page) {
  const r = page._mineSheet;
  if (!r) return nothing;
  return html`<bx-deleted-sheet kind="archive" mine .rec=${r} .fetcher=${(u, i) => fetch(u, i)} .urlOf=${(u) => u}
    @bx-deleted-sheet-close=${() => { page._mineSheet = null; }}></bx-deleted-sheet>`;
}
