// model/router.js — where the tile is, as an address: a conversation
// (#c=<id>), the Automations page (#auto, or one automation: #auto=<kind>:<id>),
// the Projects page (#proj, or one project: #proj=<id> — its home is
// homeOf(id), model/homes.js), an invite to join a conversation
// (#join=<token>), or a conversation's context debugger ("Diagnose context",
// D355: #trace=<run>, then &call=<n>, &part=<sha-256>, &range=<a>-<b> of
// that part's text, &at=<ref> (a node: msg:<id>, run:<id>, tool:<id>…),
// &view=<id> — the page opens its debug/ window there, and
// debug/ reads the same words from its own address). The web keeps it in
// the frame's hash; a native view maps its own deep links onto the same words
// (app.follow()).

// parse reads an address (a hash, or any text holding one).
export function parse(hash) {
  const h = String(hash || '');
  const c = /(?:^#|&)c=(\d+)/.exec(h);
  const a = /(?:^#|&)auto(?:=(\w+):(\d+))?/.exec(h);
  const p = /(?:^#|&)proj(?:=(\d+))?(?=&|$)/.exec(h);
  const t = traceOf(h);
  return {
    conv: c ? +c[1] : null,
    join: h.includes('join=') ? h : '',
    auto: a ? { kind: a[1], id: a[2] } : null,
    // the Projects page — only when the address names it (null-ish otherwise:
    // an address of the other kinds reads as it always did)
    ...(p ? { proj: { id: p[1] ? +p[1] : null } } : {}),
    // the context debugger on a conversation — only when the address names it
    ...(t ? { trace: t } : {}),
  };
}

// traceOf reads a debugger's address — {run, call, part, range, view} — or
// null; a field that doesn't parse is left out, never guessed.
function traceOf(h) {
  const run = /(?:^#|&)trace=(\d+)/.exec(h);
  if (!run) return null;
  const q = (k) => { const m = new RegExp(`(?:^#|&)${k}=([^&/]*)`).exec(h); return m ? decodeURIComponent(m[1]) : ''; };
  const call = Number(q('call')), part = q('part').toLowerCase(), r = /^(\d{1,9})-(\d{1,9})$/.exec(q('range')), view = q('view'), at = q('at');
  const okPart = /^[0-9a-f]{64}$/.test(part);
  return {
    run: +run[1],
    call: Number.isInteger(call) && call > 0 ? call : null,
    part: okPart ? part : null,
    range: r && okPart && +r[1] <= +r[2] ? [+r[1], +r[2]] : null,
    at: REF.test(at) ? at : null,
    view: /^[a-z][a-z0-9._-]{0,63}$/.test(view) ? view : null,
  };
}
// a node of a trajectory (docs/protocol/trace.md: <kind>:<id>)
const REF = /^(call|part|msg|tool|cmp|run|session|step|analysis|finding):[A-Za-z0-9._:-]{1,128}$/;

// The addresses (without the '#'); home is the empty one.
export const convHash = (id) => 'c=' + id;
export const autoHash = (kind, id) => (kind ? `auto=${kind}:${id}` : 'auto');
export const projHash = (id) => (id != null ? `proj=${id}` : 'proj');
export const traceHash = (t) => [`trace=${t.run}`, t.call ? `call=${t.call}` : '', t.part ? `part=${t.part}` : '',
  t.part && t.range ? `range=${t.range[0]}-${t.range[1]}` : '', t.at ? `at=${encodeURIComponent(t.at)}` : '', t.view ? `view=${encodeURIComponent(t.view)}` : ''].filter(Boolean).join('&');
