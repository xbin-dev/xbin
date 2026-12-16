/**
 * trace/views3d/influence-model.js — the influence map's graph (pure): which
 * few sentences of the prompt drive many of the agent's decisions.
 *
 * Nodes: a sentence of a part (S: an instruction file's, a system section's,
 * a note's, the person's message's), an explanation (E: a decision or a
 * problem of an overview, a claim of an "Ask why" answer) and an action (A:
 * the tool calls with the same tool and arguments, as one). Edges:
 *   cite      an explanation cites the sentence, verified by the host
 *             (Cite.ok); a rejected citation draws nothing;
 *   target    an explanation is about the calls that made the action;
 *   possible  with no model at all: a sentence that was in the context when
 *             the action was made shares rare words with its arguments (the
 *             command the notes hold, the file the person named) — a
 *             possible influence, weighted by how rare the words are.
 */

const STOP = new Set(['the', 'and', 'for', 'with', 'that', 'this', 'are', 'was', 'from', 'you', 'your', 'not', 'but', 'its', 'has', 'have', 'all',
  'any', 'can', 'will', 'into', 'then', 'than', 'when', 'what', 'which', 'who', 'how', 'out', 'one', 'cmd', 'path', 'pattern', 'arg', 'args', 'value', 'key',
  'true', 'false', 'null', 'task', 'provider']);

/** A text's sentences: [{start, end, text}] in UTF-16 units (headings and lines count as sentences). */
export function sentencesOf(text) {
  const out = [];
  const re = /[^\n]+?(?:[.!?]+(?=\s|$)|\n|$)/g; // a stop ends a sentence only before a space: 30.01s and ./upload/ stay whole
  let m;
  while ((m = re.exec(text))) {
    if (!m[0].trim()) { if (re.lastIndex === m.index) re.lastIndex++; continue; }
    const lead = m[0].length - m[0].trimStart().length;
    const t = m[0].trim();
    out.push({ start: m.index + lead, end: m.index + lead + t.length, text: t });
  }
  return out;
}

/** The words of a text worth matching: lowercased, paths and flags kept whole, three units or more, no stop words. */
export function tokensOf(s) {
  const out = new Set();
  for (const t of String(s).toLowerCase().split(/[^a-z0-9._/=-]+/)) {
    const w = t.replace(/^[.\-=]+|[.\-=]+$/g, '');
    if (w.length >= 3 && !STOP.has(w) && !/^\d+$/.test(w)) out.add(w);
  }
  return out;
}

/** The words of a tool call's arguments: the values of its JSON, or the text as it is. */
export function argWords(preview) {
  try { return tokensOf(Object.values(JSON.parse(preview)).join(' ')); } catch { return tokensOf(preview); }
}

const inSpans = (spans, n) => spans.some(([a, b]) => n >= a && n <= b);

/**
 * @param {object} a
 * @param {object[]} a.analyses   Analysis objects (done)
 * @param {Map<string, object>} a.parts   hash → Part (its text, spans, kind, source)
 * @param {string[]} a.directive  the hashes whose sentences may drive actions (instructions, the person's words, notes)
 * @param {object[]} a.tools      the ToolCall steps
 * @param {boolean} [a.presence]  false: what was in the context at each call is not known (every part counts from its first call)
 * @param {number} [a.minScore]   a possible edge's least weight
 */
export function buildInfluence({ analyses, parts, directive, tools, presence = true, minScore = 3.2, maxNodes = 60 }) {
  const nodes = [], edges = [], byId = new Map();
  const node = (id, f) => { let x = byId.get(id); if (!x) { x = { id, i: nodes.length, weight: 0, deg: 0, ...f }; nodes.push(x); byId.set(id, x); } return x; };
  const edge = (a, b, w, kind) => { edges.push({ a: a.i, b: b.i, w, kind }); a.weight += w; b.weight += w; a.deg++; b.deg++; };
  const sents = new Map();
  const sentencesOfPart = (h) => {
    let s = sents.get(h);
    if (!s) { const p = parts.get(h); s = p?.text ? sentencesOf(p.text) : []; sents.set(h, s); }
    return s;
  };
  const sNode = (h, k) => {
    const p = parts.get(h), s = sentencesOfPart(h)[k];
    return node(`S:${h}:${k}`, { type: 'S', h, k, kind: p?.kind || '', text: s?.text || '', start: s?.start ?? 0, end: s?.end ?? 0, source: p?.source || null });
  };
  /** The sentence of a part holding a range (or the part whole when its text is not known). */
  const sentenceAt = (h, start) => {
    const ss = sentencesOfPart(h);
    let k = ss.findIndex((s) => start >= s.start && start < s.end);
    if (k < 0) k = ss.length ? ss.reduce((best, s, i) => (Math.abs(s.start - start) < Math.abs(ss[best].start - start) ? i : best), 0) : 0;
    return k;
  };
  const actKey = (t) => `${t.name}:${t.argsHash}`;
  const aNode = (t) => {
    const x = node(`A:${actKey(t)}`, { type: 'A', name: t.name, args: t.argsPreview, calls: [], tools: [] });
    if (!x.tools.includes(t.id)) { x.tools.push(t.id); if (t.call) x.calls.push(t.call); }
    return x;
  };
  const toolsAt = (n) => tools.filter((t) => t.call === n);
  let rejected = 0, unsupported = 0;

  // ---- explanations and their citations -------------------------------------------------
  analyses.forEach((an) => {
    const ov = an.overview, ans = an.answer;
    const cite = (e, cites) => { for (const c of cites || []) { if (!c.ok) { rejected++; continue; } edge(e, sNode(c.part, sentenceAt(c.part, c.start)), 3, 'cite'); } };
    ov?.decisions?.forEach((d, i) => {
      const e = node(`E:${an.id}:d${i}`, { type: 'E', what: 'decision', text: d.text, call: d.call, analysis: an.id });
      cite(e, d.cites);
      for (const t of toolsAt(d.call)) edge(e, aNode(t), 1, 'target');
    });
    ov?.problems?.forEach((p, i) => {
      const e = node(`E:${an.id}:p${i}`, { type: 'E', what: 'problem', text: p.text, calls: p.calls, sev: p.severity, analysis: an.id });
      cite(e, p.cites);
      const seen = new Set();
      for (const t of tools) if (t.call >= p.calls[0] && t.call <= p.calls[1] && !seen.has(actKey(t)) && seen.size < 6) { seen.add(actKey(t)); edge(e, aNode(t), 1, 'target'); }
    });
    ans?.claims?.forEach((c, i) => {
      const e = node(`E:${an.id}:c${i}`, { type: 'E', what: 'claim', text: c.text, supported: c.supported, call: an.target?.call || 0, analysis: an.id, question: an.question });
      if (!c.supported) unsupported++;
      cite(e, c.cites);
      const ts = an.target?.tool ? tools.filter((t) => t.id === an.target.tool) : an.target?.call ? toolsAt(an.target.call) : [];
      for (const t of ts) edge(e, aNode(t), 1, 'target');
    });
    rejected += (an.rejected || []).length;
  });

  // ---- possible influence, with no model: rare words shared with the arguments ----------
  const docs = [];
  const sentWords = new Map(); // `${h}:${k}` → Set
  for (const h of directive) sentencesOfPart(h).forEach((s, k) => { const w = tokensOf(s.text); sentWords.set(`${h}:${k}`, w); docs.push(w); });
  const actWords = new Map();
  for (const t of tools) { if (!actWords.has(actKey(t))) { const w = argWords(t.argsPreview || ''); actWords.set(actKey(t), w); docs.push(w); } }
  const df = new Map();
  for (const d of docs) for (const w of d) df.set(w, (df.get(w) || 0) + 1);
  const idf = (w) => Math.log((docs.length + 1) / ((df.get(w) || 0) + 1)) + 0.1;
  const best = new Map(); // `${sentence}|${action}` → score (once per pair, however many calls)
  for (const t of tools) {
    const aw = actWords.get(actKey(t));
    if (!aw.size) continue;
    for (const h of directive) {
      const p = parts.get(h);
      if (!p) continue;
      if (presence && t.call && !inSpans(p.spans || [], t.call)) continue;
      if (!presence && p.first && t.call && t.call < p.first) continue;
      sentencesOfPart(h).forEach((s, k) => {
        const sw = sentWords.get(`${h}:${k}`);
        let score = 0, strong = false;
        for (const w of aw) if (sw.has(w)) { score += idf(w); if (w.length >= 6 || /[/=-]/.test(w)) strong = true; }
        if (score >= minScore && strong) {
          const key = `${h}:${k}|${actKey(t)}`;
          if (!best.has(key)) best.set(key, { h, k, t, score });
        }
      });
    }
  }
  for (const { h, k, t, score } of best.values()) edge(sNode(h, k), aNode(t), Math.min(2, score / 6), 'possible');

  // ---- keep the strongest: every explanation, the most-linked sentences and actions -----
  const keep = new Set(nodes.filter((x) => x.type === 'E').map((x) => x.i));
  const top = (type) => nodes.filter((x) => x.type === type && x.deg > 0).sort((a, b) => b.weight - a.weight || a.i - b.i).slice(0, maxNodes);
  for (const x of [...top('S'), ...top('A')]) keep.add(x.i);
  const map = new Map();
  const kept = nodes.filter((x) => keep.has(x.i)).map((x, j) => { map.set(x.i, j); return { ...x, i: j }; });
  const keptEdges = edges.filter((e) => map.has(e.a) && map.has(e.b)).map((e) => ({ ...e, a: map.get(e.a), b: map.get(e.b) }));
  // who drives the most: a sentence's explanations and actions
  for (const x of kept) { x.explains = 0; x.actions = 0; }
  for (const e of keptEdges) {
    const [a, b] = [kept[e.a], kept[e.b]];
    const s = a.type === 'S' ? a : b.type === 'S' ? b : null, o = s === a ? b : a;
    if (!s) continue;
    if (o.type === 'E') s.explains++; else if (o.type === 'A') s.actions++;
  }
  const drivers = kept.filter((x) => x.type === 'S').sort((a, b) => b.explains - a.explains || b.actions - a.actions || b.weight - a.weight).slice(0, 8);
  return { nodes: kept, edges: keptEdges, drivers, rejected, unsupported, cut: nodes.length - kept.length };
}

/** Where a node is pulled to: explanations left, sentences in the middle, actions right. */
export const COLUMN = Object.freeze({ E: -0.9, S: 0, A: 0.9 });
