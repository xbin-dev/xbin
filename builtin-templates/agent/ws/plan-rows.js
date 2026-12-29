// ws/plan-rows.js — a decided plan's lines as the rows of its card's table
// (D337): each line a row of elements in one grid — its number, the
// action's glyph, what it is about with its details each an element of its
// own, and its status in a column of its own — where the card listed xbind's
// sentences before. The words are the page's and the app's alike: the web
// page draws them (ws/plan-table.js), the app's own card ports them
// (AgentPageCards.swift PageWords.rows, held to this by the vectors
// native/tools/delegation-words.mjs --end-words makes).
//
// A row's parts come from what the backend kept of xbind's record of the
// line (API.md §Workspace mode, `lines[]`: args, start, templateName, role,
// held — ws_tools_plan.go wsPlanLines), never from its sentence: a line
// whose parts aren't there — an older record, a kind with no row of parts,
// a binding with a route, an import — keeps the table's columns and shows
// xbind's sentence where the parts would be. No line is dropped.
import { planLines, setOf } from './words.js';

// a line's action: its glyph (web/bx-icons.js; the app maps them) and what it does, said
const ACT = Object.freeze({
  'tile.create': ['plus', 'create a tile'], 'agent.start': ['grid', 'start a tile agent'],
  'binding.set': ['link', 'bind a slot'], 'binding.remove': ['link', 'unbind a slot'],
  'tile.import': ['download', 'import a tile'], 'import.update': ['refresh', 'update an imported tile'], 'import.settings': ['settings', 'how an imported tile updates'],
  'import.attach': ['branch', 'follow a repository'], 'import.detach': ['branch', 'stop following a repository'],
  'grant.add': ['key', 'let a tile use another'], 'grant.revoke': ['key', 'take a use away'], 'org.share': ['org', 'share a tile with an org'],
  'limits.set': ['cpu', 'raise a limit'], 'access.set': ['person', 'a person’s own access'], 'builtin.update': ['refresh', 'update a builtin'],
  'tile.disable': ['power', 'switch a tile off'], 'tile.delete': ['trash', 'delete a tile'], // (D353: the person's own act, approved on xbin's red review)
  'screen.new': ['window', 'add a screen'], 'screen.layout': ['tiling', 'arrange a screen'], 'screen.set': ['edit', 'change a screen'], // (D362)
});

/** The glyph of a tile.create line's template (no template has an icon of its own). */
export const TEMPLATE_GLYPH = 'copy';

const str = (v) => (typeof v === 'string' ? v : '');
const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);

/**
 * rowParts(l): a line's row from the backend's parts of it — {tile, els}:
 * the tile it is about (its own column) and the details after it, each an
 * element: [{t: 'tpl', text, of} | {t: 'chip', part, text} | {t: 'slot',
 * text} | {t: 'arrow'} | {t: 'prov', text}] — or null: the row shows
 * xbind's sentence.
 */
export function rowParts(l) {
  const a = l && l.args && typeof l.args === 'object' && !Array.isArray(l.args) ? l.args : null;
  if (!a) return null;
  switch (l.kind) {
    case 'tile.create': {
      const path = str(a.path), owner = str(a.owner), tpl = str(a.template);
      // whose it is, as xbind's args say: the person's ("" or their own user:), or an org's
      const whose = !owner || owner.startsWith('user:') ? 'yours' : owner.startsWith('org:') && owner.length > 4 ? `org ${owner.slice(4)}` : '';
      if (!path || !whose) return null;
      return { tile: path, els: [...(tpl ? [{ t: 'tpl', text: str(l.templateName) || tpl, of: tpl }] : []), { t: 'chip', part: 'owner', text: whose }] };
    }
    case 'agent.start': {
      const tile = str(a.tile);
      if (!tile) return null;
      // what it started on, as xbind resolved it (`start`): none for a line xbind didn't resolve — nothing guessed
      const s = l.start && typeof l.start === 'object' ? l.start : {};
      const name = str(s.providerName) || str(s.provider), on = setOf(s).length || setOf(a).length;
      return { tile, els: [
        ...(on ? [{ t: 'chip', part: 'tiles', text: `and ${on - 1} more tile${on === 2 ? '' : 's'}` }] : []), // (one agent on several: D441)
        ...(name ? [{ t: 'chip', part: 'harness', text: name }] : []),
        ...(str(s.model) ? [{ t: 'chip', part: 'model', text: `model ${s.model}` }] : []),
        ...(str(s.mode) ? [{ t: 'chip', part: 'mode', text: `mode ${s.mode}` }] : []),
        ...(typeof s.asks === 'boolean' ? [{ t: 'chip', part: 'asks', text: s.asks ? 'asks before acting' : 'acts without asking' }] : [])] };
    }
    case 'tile.disable': case 'tile.delete': { // the tile it switched off or deleted: the act says the rest (D353)
      const tile = str(a.tile);
      return tile ? { tile, els: [] } : null;
    }
    case 'screen.new': { // a screen it adds (D362): its name, whose, a phone's — its arrangement and the default screen are xbind's sentence
      const name = str(a.name), whom = str(a.for);
      const whose = !whom || whom === 'me' ? 'yours' : whom.startsWith('org:') && whom.length > 4 ? `org ${whom.slice(4)}` : '';
      if (!name || !whose) return null;
      return { tile: name, els: [{ t: 'chip', part: 'owner', text: whose }, ...(a.phone === true ? [{ t: 'chip', part: 'phone', text: 'phone' }] : [])] };
    }
    case 'binding.set': case 'binding.remove': {
      const comp = str(a.component), slot = str(a.slot);
      // a route (a hostname, a zone, a port) or an added provider is a different act: xbind's sentence says it
      if (!comp || !slot || a.host || a.zone || a.listen || a.add) return null;
      const provs = Array.isArray(a.providers) ? a.providers.filter((p) => typeof p === 'string' && p) : str(a.provider) ? [a.provider] : [];
      const role = str(l.role) ? [{ t: 'chip', part: 'role', text: l.role }] : [];
      if (l.kind === 'binding.remove') return { tile: comp, els: [{ t: 'slot', text: slot }, { t: 'chip', part: 'unbind', text: 'unbind' }, ...provs.map((p) => ({ t: 'prov', text: p })), ...role] };
      if (!provs.length) return null;
      return { tile: comp, els: [{ t: 'slot', text: slot }, { t: 'arrow' }, ...provs.map((p) => ({ t: 'prov', text: p })), ...role] };
    }
  }
  return null;
}

/**
 * planRows(r): a decided plan's lines as its table's rows — [{n, kind,
 * result, shape: 'parts' | 'sentence', act: {glyph, label}, tile, els,
 * text, status: {glyph, tone, word}, subs: [{text, tone}], open}]
 * (planLines' outcome of each, words.js). tile and els: rowParts — '' and
 * [] for a sentence row, whose `text` is xbind's sentence. status: the outcome's glyph and tone, and its
 * word short ("Applied", "Not applied", "Waiting") — what it means beyond
 * that (what it waits for, "never applied", xbind's sentence for a wait
 * held, xbind's reason, the person's change of a provider) is a line under
 * the details, a sub each.
 */
export function planRows(r) {
  const raw = Array.isArray(r && r.lines) ? r.lines : [];
  return planLines(r).map((l, i) => {
    const src = raw[i] || {};
    const parts = rowParts(src);
    const [glyph, label] = ACT[src.kind] || ['', str(src.kind)];
    // the outcome's word: its head in the status column, the rest under the details
    const waiting = l.result === 'waiting';
    const [, head = l.word, rest = ''] = /^([^:,]+)(?:[:,] (.*))?$/.exec(l.word) || [];
    const subs = [];
    const add = (text, tone = '') => { if (text && !subs.some((s) => s.text === text)) subs.push({ text, tone }); };
    add(waiting ? l.word : rest);
    if (str(src.held)) add(src.held, 'warn');
    add(l.note, ['failed', 'stale'].includes(l.result) ? 'bad' : '');
    add(l.picked);
    return { n: l.n, kind: str(src.kind), result: l.result, shape: parts ? 'parts' : 'sentence', act: { glyph, label }, tile: parts ? parts.tile : '', els: parts ? parts.els : [], text: parts ? '' : l.text,
      status: { glyph: l.glyph, tone: l.tone, word: waiting ? 'Waiting' : cap(head) }, subs, open: l.open };
  });
}
