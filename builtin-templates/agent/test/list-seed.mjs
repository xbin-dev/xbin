// list-seed.mjs — an agent as somebody who works with it every day has it:
// forty conversations of every state (working, waiting for an approval that
// is one command, one that is several, a question, a sign-in, stopped before
// the end, failed, shared by another, a coding agent's, not private, a title
// of ninety characters), beside the first run, one conversation, and nobody
// answering. For the pictures (native-shots.mjs) and hack/agent-template-native-list.test.mjs.
export const ME = { kind: 'user', user: 'nora', level: 'terminal', manager: true, halted: false, epochMs: 0 };

const MIN = 60000, H = 3600000, DAY = 24 * H;
const call = (name, args) => ({ id: 'c_' + name, function: { name, arguments: JSON.stringify(args) } });
const cc = (extra = {}) => ({ provider: 'claude', name: 'Claude Code', state: 'working', sandbox: { ref: 'apps/coding-sandbox|api', name: 'api' }, ...extra });

/** listSeed(NOW, extra): the seed (backend.mjs) of such an agent. */
export function listSeed(NOW, extra = {}) {
  const said = (role, text, who) => ({ role, text, ...(who ? { who } : {}) });
  const runs = [];
  const add = (title, ago, last, more = {}) => {
    const id = 200 - runs.length;
    const activityMs = NOW - ago;
    runs.push({ id, title, status: 'idle', activityMs, readMs: NOW, parentId: 0, rootId: id, access: 'owner', mine: true, owner: 'nora', visibility: 'private', origin: 'chat',
      ...(last ? { last: { ...last, ms: activityMs } } : {}), ...more });
    return id;
  };
  const approve = add('Release 2.4 to staging', 2 * MIN, said('assistant', 'The build is green. I can roll it out to staging now.'), { status: 'waiting_input',
    pendingState: { kind: 'approval', park: 'p1', toolCalls: [call('bash', { command: 'deploy --env staging --tag v2.4.0', summary: 'Roll out v2.4.0' })] } });
  const several = add('Send the three open invoices', 6 * MIN, said('assistant', 'I drafted the three emails; sending them needs your approval.'), { status: 'waiting_input',
    pendingState: { kind: 'approval', park: 'p2', toolCalls: [call('mcp:mail:send', { to: 'ada@example.org', subject: 'Invoice 2041', body: 'Hello Ada…' }), call('mcp:mail:send', { to: 'bo@example.org', subject: 'Invoice 2042', body: 'Hello Bo…' })] } });
  const asks = add('Pick a vendor for support', 25 * MIN, said('assistant', 'Acme is cheaper per seat, Globex has the better SLA. Which matters more for this contract?'), { status: 'waiting_input',
    pendingState: { kind: 'ask' }, result: 'Acme is cheaper per seat, Globex has the better SLA. Which matters more for this contract?' });
  const cut = add('Move the billing tests to the new fixtures', 50 * MIN, said('assistant', 'I moved 14 of the 31 files. Next I will do the invoices.'), { engine: 'harness', harness: cc({ state: 'idle' }),
    unfinished: { reason: 'it moved 14 of 31 files and listed the rest', at: NOW - 50 * MIN } });
  add('Fix the flaky login test', 40000, said('user', 'Look at the retry in auth.go first, I think it races.'), { status: 'running', now: 'Reading internal/auth/auth.go', engine: 'harness', harness: cc() });
  add('Compare the three price lists', 3 * MIN, said('user', 'Compare what Acme, Globex and Initech would cost us over three years, with the discounts they offered.'), { status: 'awaiting', now: 'Globex: fetching the 2027 price list' });
  add('Summary of the offsite', 12 * MIN, said('assistant', 'Three decisions came out of it: the relay moves to its own machine, the beta opens on the 12th, and support is on rotation.'), { readMs: NOW - DAY });
  add('Why was the invoice import empty last night?', 31 * MIN, said('assistant', 'The export ran before the bank had posted. I moved it to 06:30 and it has 41 rows now.'), { readMs: NOW - DAY, pinnedAt: NOW - 5 * DAY });
  add('Team roadmap', 3 * H, said('user', 'And the billing rework?', 'carol'), { visibility: 'team', teamRole: 'participant', members: 3, pinnedAt: NOW - 9 * DAY });
  add('Interview questions for the platform role', 4 * H, said('assistant', 'Here are eight, from warm-up to a design exercise on the job queue.'), { owner: 'bob', access: 'participant', members: 1 });
  add('Draft the answer to the Harbour Works complaint about the late delivery of the second batch of brackets', 5 * H, said('assistant', 'Dear Ms Okafor, thank you for writing. The second batch left our works on the 14th, two days after the date we had given you.'));
  add('Nightly import', 7 * H, said('user', 'Import yesterday\'s orders.'), { status: 'error', result: 'llm-gw: 502 bad gateway (3 retries)' });
  add('Contract with Initech', 9 * H, said('assistant', 'Clause 7 lets them change the price with thirty days\' notice; the other two have ninety.'), { hosted: { host: 'nora', status: 'live' }, visibility: 'team', members: 2 });
  add('Rename the staging buckets', 11 * H, said('user', 'Stop, leave the old names for now.'), { status: 'canceled' });
  const more = [['Trip to Trieste in January', 'We could take the night train on the 14th; there are rooms near the old port.'], ['Rewrite the onboarding mail', 'Shorter by half, one link, and it says what happens next.'],
    ['Postgres 18 upgrade plan', 'Two hours of read-only on a Sunday, or a replica first and four minutes.'], ['What does clause 12 mean', 'That they may assign the contract to a company of the same group.'],
    ['Birthday present for Mo', 'He mentioned the small lathe twice in March.'], ['Regex for order numbers', 'ORD-[0-9]{6}(-[A-Z])? covers both forms; the letter is the partial delivery.'],
    ['Slow query on the orders page', 'An index on (customer_id, created_at) takes it from 1.9 s to 12 ms.'], ['Notes from the call with Ada', 'She wants the drawings by Thursday and will pay for the extra survey.'],
    ['Translate the safety sheet to Polish', 'Done, with the four terms I was not sure about at the end.'], ['Backup of the photo library', '312 GB, 41,207 files, all checksums match.'],
    ['Compare tax software', 'Two of them can read our bank\'s export; one also files the return.'], ['Clean up the old branches', '87 merged ones deleted. Six others have work nobody merged.'],
    ['Explain the certificate error', 'The intermediate is missing from the chain your server sends.'], ['Menu for twelve people', 'A fennel salad, the braised beef, and the lemon tart you made last year.'],
    ['Weekly report', 'Revenue 4 % up on the week, two late payments, no incidents.'], ['Lease of the second van', 'The mileage cap is the catch: 15,000 km a year.'],
    ['Convert the CAD files', 'All nine as STEP. The bracket had two open edges, which I closed.'], ['Reading list on queueing', 'Five papers, the first two are enough to start.'],
    ['Shorten the talk', 'It is 18 minutes now. I cut the history and kept the demo.'], ['Garden plan for spring', 'Beans along the fence, the squash where the compost was.'],
    ['Check the VAT numbers', 'All valid but one: the Lisbon one was closed in October.'], ['Alt texts for the shop', '64 pictures, one line each, in the CSV.'],
    ['Who still uses the old API', 'Three clients, 212 calls a day, all from the warehouse.'], ['Minutes of the board meeting', 'Four pages; the votes are in a table at the end.'],
    ['Plan for the server room', 'Two racks fit if the door opens outward.'], ['Letters to the suppliers', 'Seven, each with its own order numbers.']];
  more.forEach(([t, s], i) => add(t, DAY * (1 + i * 1.7), said(i % 5 === 3 ? 'user' : 'assistant', s)));
  const archived = [['Old price list', 'Superseded in March.'], ['Test of the webhook', 'It answers 200 now.']];
  archived.forEach(([t, s], i) => add(t, DAY * (60 + i), said('assistant', s), { archivedAt: NOW - DAY }));
  const by = (id) => runs.find((r) => r.id === id);
  const needs = [
    { reason: 'approval', subRun: approve, run: by(approve), text: 'Needs your approval: Put it on staging', approve: { run: approve, park: 'p1', title: 'Put it on staging', says: '$ deploy --env staging --tag v2.4.0' }, since: NOW - 2 * MIN },
    { reason: 'approval', subRun: several, run: by(several), text: 'Needs your approval: 2 actions', approve: null, since: NOW - 6 * MIN },
    { reason: 'question', subRun: asks, run: by(asks), text: by(asks).result, since: NOW - 25 * MIN },
    { reason: 'unfinished', subRun: 0, run: by(cut) },
  ];
  const views = { 200: { access: 'owner', run: { ...by(200) }, messages: [] }, 194: { access: 'owner', run: { ...by(194) }, messages: [] } };
  return { me: ME, runs, views, needs, automations: [{ kind: 'schedule', id: 3, name: 'Morning digest', access: 'owner', enabled: true, unread: 1, attention: 0, config: { cron: '0 8 * * 1-5', goal: 'What changed overnight' } }],
    models: { data: [{ id: 'qwen3-32b', provider: 'apps/llm-gw', ref: 'apps/llm-gw|qwen3-32b' }, { id: 'qwen3-coder', provider: 'apps/llm-gw', ref: 'apps/llm-gw|qwen3-coder' }], providers: [{ path: 'apps/llm-gw', ok: true }] },
    hits: { [runs[10].id]: '…the **second** batch of «brackets» left our works on the 14th…', [runs[30].id]: '…the «bracket» had two open edges, which I closed…' },
    asked: [{ text: 'What changed on the relay since Monday?', run: 190, ms: NOW - H }, { text: 'Summarise yesterday\'s support mails, one line each', run: 189, ms: NOW - DAY }, { text: 'Draft the weekly report from the numbers in the sheet', run: 176, ms: NOW - 6 * DAY }],
    ...extra };
}

/** the coding agents set up on it (GET /harnesses) */
export const AGENTS = ['GET', '/harnesses', { harnesses: [
  { id: 'claude', name: 'Claude Code', available: true, classes: ['coding'], sandboxes: { 'apps/coding-sandbox|api': { signedIn: true } }, images: [] },
  { id: 'codex', name: 'Codex', available: true, classes: ['coding'], sandboxes: {}, images: [] }] }];
