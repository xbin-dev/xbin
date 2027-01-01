// hack/ui-harness/passes/welcome-plan.js — the welcome pass's check of the tour's two plans (D278, D471): every word and
// every glyph of their reviews, their results and their cards is the product's.
const path = require('path');
const { URL, fs } = require('../lib');
const { api } = require('./welcome-lib');

const REPO = path.resolve(__dirname, '../../..');
const read = (p) => fs.readFileSync(path.join(REPO, p), 'utf8');

// A plan's review and its cards, word for word: what the tour draws (read from the stage, every line of both views
// and both cards) against what the product would say for the same plan — the chrome's own functions run here on a
// change set of the same lines, xbind's sentences built from the format strings in its Go sources (each must be
// there) — a binding line that waits for its own tile (D279) and its Change… (D280) among them.
const go = (fmt, ...a) => { let i = 0; return fmt.replace(/%[sqd]/g, (m) => (m === '%q' ? JSON.stringify(a[i++]) : String(a[i++]))); };
// SEEN, run in a page: seen(root, B) — its words and its glyphs, in order: "[link] Bind [window] apps/ wbr-bot …". The
// tour's glyphs are SVGs, the product's <bx-icon>s: both are named by their markup (B: bx-icons.js). A block that stands
// for words is ▬.
const SEEN = `(root, B) => {
  const inner = (name) => { const d = document.createElement('div'); d.innerHTML = B.iconSvg(name); return d.firstChild.innerHTML; };
  const names = new Map(B.ICON_NAMES.map((n) => [inner(n), n]).reverse()), out = [];
  const walk = (n) => {
    if (n.nodeType === 3) { const t = n.textContent.replace(/\\s+/g, ' ').trim(); if (t) out.push(t); return; }
    if (n.nodeType !== 1) return;
    if (n.localName === 'svg') out.push('[' + (names.get(n.innerHTML) ?? '?') + ']');
    else if (n.localName === 'bx-icon') out.push('[' + names.get(inner(n.getAttribute('name'))) + ']');
    else if (n.matches('i.ln')) out.push('▬');
    else n.childNodes.forEach(walk);
  };
  walk(root);
  return out.join(' ');
}`;
// what the stage's open review draws, both views; rest: its words that nothing here reads (the agent's own, invented, apart)
const readPlan = (f) => f.evaluate(async (SEEN) => {
  const seen = (0, eval)(SEEN), B = await import('/vendor/bx-icons.js'), read = new Set();
  const note = (e) => { if (e) read.add(e); return e; };
  const p = document.querySelector('.stage .s-plan'), t = (e) => (note(e) ? e.textContent.trim() : null), all = (r, q) => [...r.querySelectorAll(q)].map((e) => note(e).textContent.trim());
  const drawn = (e) => (note(e) ? seen(e, B) : '');
  const item = (li) => ({ kind: li.dataset.kind, n: t(li.querySelector('.n')), ticked: !!li.querySelector('.tick.on'), pic: drawn(li.querySelector('.pic')), marks: drawn(li.querySelector('.marks')), facts: [...li.querySelectorAll('.facts > li')].map(drawn),
    dts: all(li, '.pl-rows dt'), mode: t(li.querySelector('.pl-rows .tg')), modeName: t(li.querySelector('.pl-rows .mono')), agent: t(li.querySelector('.pl-rows dt:nth-of-type(2) + dd')),
    sent: t(li.querySelector('.pl-rows .sm')), rt: t(li.querySelector('.rt')), byhand: t(li.querySelector('.bh')), why: t(li.querySelector('.why > span:first-child')) });
  const toc = (v) => { const e = v.querySelector('.toc'); return e && { drawn: drawn(e), on: [...e.querySelectorAll('.st')].map((x) => x.classList.contains('on')) }; };
  const rev = p.querySelector('.pl-rev'), res = p.querySelector('.pl-res');
  const out = { id: p.dataset.id, bar: all(p, '.pl-bar > span:not(.sp):not(.x)'), heading: t(rev.querySelector('h4')), title: t(rev.querySelector(':scope > .quote .ql')), intro: t(rev.querySelector('.hd > span')),
    toc: toc(rev), rToc: toc(res), items: [...rev.querySelectorAll('.pl-it')].map(item), foot: t(p.querySelector('.pl-frev .fw')), buttons: all(p, '.pl-frev .pb'),
    rHeading: t(res.querySelector('h4')), rPara: t(res.querySelector(':scope > p')), rItems: [...res.querySelectorAll('.pl-it')].map(item), closing: t(p.querySelector('.pl-fres .fw')) };
  p.querySelectorAll('.quote .qt, .why .qt, .brief > span').forEach(note);
  const rest = [], w = document.createTreeWalker(p, NodeFilter.SHOW_TEXT);
  while (w.nextNode()) { const n = w.currentNode; if (!n.textContent.trim()) continue; let e = n.parentElement; while (e && !read.has(e)) e = e.parentElement; if (!e) rest.push(n.textContent.trim()); }
  return { ...out, rest };
}, SEEN);
// what the product draws for the same lines: agent-plan-draw.js over agent-plan-picture.js's answers, in a page of its own
// (the tour's is measured after this) and never put in its document. lines: [{p, o: marksRow's or null, change, res}];
// rows: the contents, or null
async function realDraw(f, lines, rows) {
  const page = await f.page().context().newPage();
  try {
    await page.goto(`${URL}/c/apps/welcome/`);
    return await page.evaluate(async ([SEEN, lines, rows]) => {
      const seen = (0, eval)(SEEN), B = await import('/vendor/bx-icons.js'), D = await import('/vendor/agent-plan-draw.js'), { html, render, nothing } = await import('/vendor/lit-all.min.js');
      const draw = (x) => { const d = document.createElement('div'); render(x, d); return seen(d, B); };
      return { lines: lines.map(({ p, o, change, res }) => ({ pic: draw(D.pictureLine(p, html`${change || nothing}${res ? html`<bx-icon name=${res.icon}></bx-icon>${res.word}` : nothing}`)), marks: o ? draw(D.marksRow(p, o)) : '' })),
        toc: rows && { drawn: draw(D.contentsEl(rows, () => {})), on: rows.flatMap((r) => r.steps.map((x) => x.state === 'on')) } };
    }, [SEEN, lines, rows]);
  } finally { await page.close(); }
}
// the plans' cards as drawn: {plan: {marker: [...], head, lines: [[text, word]], button}}
const readCards = (f) => f.evaluate(() => Object.fromEntries([...document.querySelectorAll('.stage .it.plan')].map((c) => [c.dataset.plan, {
  marker: [...c.querySelectorAll('.mkr > span')].map((e) => e.textContent.trim()), head: c.querySelector('.ch b')?.textContent.trim() ?? null,
  lines: [...c.querySelectorAll('.pl-lines li')].map((l) => [l.querySelector('.lt').textContent.trim(), l.querySelector('.lst span').textContent.trim(), l.dataset.r]),
  button: c.querySelector(':scope > .btn')?.textContent.trim() ?? null }])));
async function planWordsCheck(f, check) {
  const PP = await import(path.join(REPO, 'web/agent-plan-picture.js')), PW = await import(path.join(REPO, 'web/agent-plan-words.js')), CW = await import(path.join(REPO, 'web/agent-chrome-words.js'));
  const DW = await import(path.join(REPO, 'web/agent-decide-words.js')), WS = await import(path.join(REPO, 'builtin-templates/agent/ws/words.js'));
  const changes = read('web/bx-agent-changes.js'), cards = read('builtin-templates/agent/ws/cards.js');
  const planGo = read('internal/broker/plan.go'), startGo = read('internal/server/planstart.go'), csGo = read('internal/broker/changeset.go'), notifyGo = read('builtin-templates/agent/_backend/ws_notify.go');
  const slotGo = read('internal/broker/plan_slotwait.go'), planToolGo = read('builtin-templates/agent/_backend/ws_tools_plan.go');
  const starter = read('builtin-templates/starter/xbin.json'), tpl = /"title":\s*"([^"]+)"/.exec(starter)[1];
  const F = { create: 'Create the tile %s from the template %s — %s', start: 'Start a tile agent %s — %s, %s', mode: 'in its mode %q', bind: 'Bind %s to %s%s', head: '%d of %d changes applied',
    // a slot wait's effects (plan_slotwait.go slotWaitWords): the review says the first as a mark, the others behind it
    wait: ['applies once %s declares the slot %s; nothing is bound until then',
      "xbin applies it by itself, as you, when %s's manifest declares %s as an http slot — and only that: if it declares anything else it is not bound, and you are told",
      'it waits at most %d hours after you apply this plan, then lapses', "once bound: %s's backend restarts, and its code, and everyone who can change it, can call %s as %s"],
    bare: 'it starts with nothing bound, and with no access to another tile', // (a new tile of a template that asks for nothing and offers nothing: the starter)
    runs: "What runs is this line's coding agent, model and mode. To run others, ask your agent for a single start's approval, where you pick them, or change your choice for the tile in your preferences." };
  const WHY = 'Agent’s reason, unchecked:';
  const byHand = (p) => `xbin doesn't delete tiles: deleting ${p} is yours to do, from its tile menu (Delete…)`;
  const lits = [[planGo, `"${F.create}"`], [planGo, 'whose := "yours"'], [planGo, 'BeforeText: "nothing at " + a.Path'], [planGo, '"a new tile, "+whose'],
    [planGo, 'tpl = t.Title + " (" + a.Template + ")"'], [planGo, 'UndoByHand: "xbin doesn\'t delete tiles: deleting " + a.Path + " is yours to do, from its tile menu (Delete…)"'],
    [startGo, `"${F.start}"`], [startGo, `"${F.mode}"`], [startGo, 'pv.Line += ", which acts without asking"'], [csGo, `"${F.bind}"`], [csGo, 'slot := body.Component + "\'s " + body.Slot'],
    [csGo, 'return "not bound"'], [notifyGo, `"${F.head}"`],
    [planGo, `"${F.bare}"`], [startGo, `"${F.runs}"`], [startGo, `"${CW.MODE_FACT}"`],
    // a binding line that waits for its own tile (D279): its effects, its after, the card's word
    ...F.wait.map((x) => [slotGo, `"${x}"`]), [slotGo, 'pv.AfterText = prov + ", once " + body.Component + " declares " + body.Slot'], [planToolGo, 'return w.Component + " to declare its " + w.Slot + " slot"'],
    // what the review gives the drawing: the line's picture, its Change… (D280) and its outcome at the line's end, its marks;
    // and what a line that was applied or waits no longer says on the results (told)
    [changes, 'const p = picture(mode ? { ...it, effects } : it, cs), told = !review && [\'applied\', \'waiting\'].includes(it.result);'], [changes, 'const end = html`${change}${res && res.word ?'], [changes, '<div class="head">${pictureLine(p, end)}'],
    [changes, '${told ? nothing : marksRow(p, { admin: notes.tag ?'], [changes, 'needs: review && plan ? it.needs : []'], [changes, "it.kind === 'agent.start' && it.start && !told ?"], [changes, 'p.states && !told ?'], [changes, 'p.facts.length && !told ?'],
    [changes, '<span class="n" aria-hidden="true">${it.n}</span>'],
    [changes, '<dt>Mode</dt>'], [changes, '<dt>Coding agent</dt>'], [changes, '<dt>Network</dt>'], [changes, '<dt>What it will be told</dt>'], [changes, 'sent exactly like this'],
    [changes, '${it.why && !told ?'], [changes, `<span>${WHY} </span>`], [changes, "The agent's title, not checked by xbin"],
    [changes, '${it.undoByHand}.'], [cards, '<b>${W.marker}</b>'], [cards, '>${W.markerShow}</button>']];
  const missing = lits.filter(([src, l]) => !src.includes(l)).map(([, l]) => l);
  check(!missing.length, `the review's and the cards' fixed words and xbind's format strings the tour draws are in the product's sources (${JSON.stringify(missing)} missing)`);
  check(!/"(uses|provides|exposes)"\s*:/.test(starter), 'the starter template asks for nothing and offers nothing: a tile made from it has no other effect than the one it is checked with');
  const at = changes.indexOf('  _results(cs) {\n');
  check(/_contents\(cs\)\}\n\s*<ul class="items">/.test(changes) && at > 0 && !changes.slice(at).includes('_contents('), 'the contents stand above the lines of the review, and the results have none');
  const agent = WS.harness('claude'), rows = CW.sessionRows({ preview: { session: { asks: false, mode: 'auto', providerName: agent } } });
  const line = { create: (p) => go(F.create, p, `${tpl} (starter)`, 'yours'), start: (p) => `${go(F.start, `in ${p}`, agent, go(F.mode, 'auto'))}, which acts without asking`,
    bind: (c, sl, to) => go(F.bind, `${c}'s ${sl}`, to, '') };
  const PLANS = {
    p1: [['tile.create', line.create('apps/new-users'), null, 'apps/new-users'], ['agent.start', line.start('apps/new-users'), [1]]],
    // (the binding lines' needs, [1, 2], are D279's: "Needs line 1 and 2, checked again once that exists")
    p2: [['tile.create', line.create('apps/wbr-bot'), null, 'apps/wbr-bot'], ['agent.start', line.start('apps/wbr-bot'), [1]],
      ['binding.set', line.bind('apps/wbr-bot', 'crm', 'apps/new-users'), [1, 2]], ['binding.set', line.bind('apps/wbr-bot', 'slack', 'apps/slack-bridge'), [1, 2]]],
  };
  const bad = [];
  const eq = (label, got, want) => { if (got !== want) bad.push(`${label}: ${JSON.stringify(got)} ≠ ${JSON.stringify(want)}`); };
  for (const [step, id] of [[2, 'p1'], [6, 'p2']]) {
    await api(f, 'still', step);
    const d = await readPlan(f), want = PLANS[id], tile = want[0][3];
    // each line as xbind describes it: its arguments, its states, its effects (a binding: a slot wait, D279, pickable, D280)
    const about = {
      'tile.create': () => ({ args: { template: 'starter', path: tile }, before: { tile: null }, after: { tile, owner: 'user:admin', template: 'starter' }, beforeText: `nothing at ${tile}`, afterText: 'a new tile, yours', effects: [F.bare], undoByHand: byHand(tile) }),
      'agent.start': () => ({ args: { tile }, start: { tile, provider: 'claude', providerName: agent, mode: 'auto', asks: false }, effects: [F.runs, CW.MODE_FACT] }),
      'binding.set': (l) => { const [, slot, to] = /'s (\w+) to (\S+)$/.exec(l); return { args: { component: tile, slot, provider: to }, before: { binding: [] }, after: { binding: [{ provider: to }] },
        beforeText: 'not bound', afterText: `${to}, once ${tile} declares ${slot}`, effects: [go(F.wait[0], tile, slot), go(F.wait[1], tile, slot), go(F.wait[2], 72), go(F.wait[3], tile, to, 'reader')], pickable: true,
        wait: { on: 'slot', component: tile, slot, tile: to, kind: 'http', service: '', role: 'reader' } }; },
    };
    const items = want.map(([kind, l, needs], i) => ({ n: i + 1, kind, line: l, ...(needs ? { needs, deferred: true } : {}), ...about[kind](l) }));
    const cs = { plan: true, agent: 'xbin/wsagent', items }, ticks = PW.planTicks(cs), w = PW.planWords(cs, ticks);
    const done = { plan: true, items: items.map((x) => ({ ...x, result: x.kind === 'binding.set' ? 'waiting' : 'applied' })) };
    eq(`${id} plan`, d.id, id);
    eq(`${id} bar`, JSON.stringify(d.bar), JSON.stringify([w.bar])); eq(`${id} heading`, d.heading, w.heading); eq(`${id} intro`, d.intro, w.intro);
    eq(`${id} title label`, d.title, "The agent's title, not checked by xbin");
    eq(`${id} footer`, d.foot, w.footer.slice(0, w.footer.indexOf(', applied'))); // (the stage says the count, the review's first words)
    eq(`${id} buttons`, d.buttons.join('|'), [w.reject, DW.NOTE.ask, w.apply].join('|'));
    eq(`${id} lines`, d.items.length, items.length); eq(`${id} results' lines`, d.rItems.length, items.length);
    eq(`${id} results' heading`, d.rHeading, CW.resultsWords(done).title); eq(`${id} results' sentence`, d.rPara, PW.waitingWords(done) || null); eq(`${id} closing`, d.closing, PW.closingWords);
    // each line's picture and marks, and the contents, drawn by the product itself: the review's lines, then the results'
    const pics = items.map((x) => { const mode = x.kind === 'agent.start' ? PW.startRows(x).mode.text : ''; return PP.picture(mode ? { ...x, effects: x.effects.filter((e) => e !== mode) } : x, cs); });
    const admin = (x) => { const { tag } = PW.lineNotes(cs, x); return tag ? { tag, full: tag } : null; };
    const real = await realDraw(f, [...items.map((x, i) => ({ p: pics[i], o: { admin: admin(x), needs: x.needs, later: x.deferred }, change: PW.pickable(cs, x) ? PW.PICK.change : '' })),
      ...done.items.map((x, i) => ({ p: pics[i], o: null, res: CW.resultOf(x) }))], items.length >= PP.CONTENTS_FROM ? PP.contents(cs, ticks) : null);
    eq(`${id} contents`, JSON.stringify(d.toc), JSON.stringify(real.toc)); eq(`${id} results' contents`, d.rToc, null);
    items.forEach((x, i) => {
      const it = d.items[i] || {}, r = d.rItems[i] || {}, L = `${id} line ${x.n}`, q = real.lines[i], rq = real.lines[items.length + i];
      eq(`${L} number`, it.n, String(x.n)); eq(`${L} ticked`, it.ticked, ticks.includes(x.n)); eq(`${L} picture`, it.pic, q.pic); eq(`${L} marks`, it.marks, q.marks); eq(`${L} reason's label`, it.why, WHY);
      eq(`${L} states`, pics[i].states, false); // (the picture says both: the stage draws no Before and After)
      // what else it says: as many facts, each in xbind's words or a block in their place
      eq(`${L} facts`, JSON.stringify((it.facts || []).map((t, k) => (t === '▬' ? pics[i].facts[k] ?? t : t))), JSON.stringify(pics[i].facts));
      if (x.kind === 'agent.start') {
        eq(`${L} rows`, (it.dts || []).join('|'), 'Mode|Coding agent|Network|What it will be told'); eq(`${L} mode`, it.mode, rows.mode.tag); eq(`${L} mode's name`, it.modeName, 'auto');
        eq(`${L} coding agent`, it.agent, rows.agent); eq(`${L} sent`, it.sent, 'sent exactly like this');
      }
      // on the results: what it is, what came of it, xbind's text about that, how to undo it by hand — and nothing else
      eq(`${L} result's number`, r.n, String(x.n)); eq(`${L} result's picture`, r.pic, rq.pic); eq(`${L} result's text`, r.rt, CW.resultOf(done.items[i]).text || null);
      eq(`${L} by hand`, r.byhand, x.undoByHand ? `${x.undoByHand}.` : null);
      eq(`${L} result's other words`, JSON.stringify([r.marks, r.facts, r.dts, r.why]), JSON.stringify(['', [], [], null]));
    });
    eq(`${id} words nothing reads`, JSON.stringify(d.rest), '[]');
  }
  // the cards: a plan that waits — the marker; decided — how many applied (ws_notify.go), each line's sentence and outcome, Open
  const word = WS.planLines({ lines: [{ n: 1, line: 'x', result: 'applied' }] })[0].word;
  await api(f, 'still', 2);
  let c = await readCards(f);
  eq('p1 marker', (c.p1?.marker || []).join(' '), `${WS.W.marker} ${WS.W.markerShow}`);
  await api(f, 'still', 7);
  c = await readCards(f);
  for (const id of ['p1', 'p2']) {
    const n = PLANS[id].length;
    eq(`${id} card's head`, c[id]?.head, go(F.head, n, n)); eq(`${id} card's button`, c[id]?.button, WS.W.open);
    eq(`${id} card's lines`, JSON.stringify((c[id]?.lines || []).map(([t, wd]) => [t, wd])), JSON.stringify(PLANS[id].map(([, l]) => [l, word])));
  }
  // …and the second plan's card while its bindings wait: the head counts what was applied of the lines chosen
  c = await f.evaluate(async () => {
    const api = (await import('./intro.js')).tour.testApi();
    api.draw(api.end(6));
    const card = document.querySelector('.stage .it.plan[data-plan="p2"]');
    const out = { head: card.querySelector('.ch b').textContent.trim(), lines: [...card.querySelectorAll('.pl-lines li')].map((l) => [l.querySelector('.lt').textContent.trim(), l.dataset.r, l.querySelector('.lst span').textContent.trim()]) };
    api.back();
    return out;
  });
  eq("p2 card's head while two lines wait", c.head, go(F.head, 2, 4));
  eq("p2 card's lines while two wait", JSON.stringify(c.lines.map(([t]) => t)), JSON.stringify(PLANS.p2.map(([, l]) => l)));
  // …each waiting line's word as the card says it, from the backend's own words for what it waits for (ws_tools_plan.go wsWaitsFor)
  const waitWord = (l) => WS.planLines({ lines: [{ n: 1, line: l, result: 'waiting', waits: `apps/wbr-bot to declare its ${/'s (\w+) to /.exec(l)[1]} slot` }] })[0].word;
  eq("p2 card's words while two wait", JSON.stringify(c.lines.map(([, r, wd]) => [r, wd])), JSON.stringify(PLANS.p2.map(([k, l]) => (k === 'binding.set' ? ['waiting', waitWord(l)] : ['applied', word]))));
  check(!bad.length, `every word of xbin's two reviews (both views) and of the plans' cards is the product's (${JSON.stringify(bad)})`);
}

module.exports = { planWordsCheck };
