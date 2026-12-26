// record-turn.mjs — a turn as a running agent streams it, for the tests of
// what the app folds (hack/testdata/agent-turns, hack/agent-template-turns.test.mjs):
// the view a page would hold before the message, every event of the stream
// from there, and the view once the run rests.
//
//   node test/record-turn.mjs <base url of the tile> <out.json> <message> [then=<message> | stop | allow | deny] …
//     XBIN_TOKEN: the bearer (a scratch workspace's owner token; written nowhere)
//
//   then=<text>  a second message, sent once the first is being worked on
//   stop         the person's Stop, sent there
//   allow, deny  the answer to what the run waits for
//
// e.g. against native/ios/scripts/e2e-xbind.sh start --port P (hack/fakeopenai's words):
//   XBIN_TOKEN=$(cat <dir>/ws/.xbin/token) node test/record-turn.mjs http://127.0.0.1:P/api/apps/agent out.json "delegate"
import { writeFileSync } from 'node:fs';

const [base, out, text, ...acts] = process.argv.slice(2);
const auth = { Authorization: `Bearer ${process.env.XBIN_TOKEN}` };
const call = async (path, body, method = body ? 'POST' : 'GET') => {
  const r = await fetch(base + path, { method, headers: { ...auth, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r.json();
};
// what the fold and its views read of a run; the rest is this workspace's
const RUN = ['id', 'title', 'status', 'parentId', 'rootId', 'kind', 'engine', 'origin', 'pendingState', 'result', 'harness', 'llmCalls', 'created', 'updated', 'deleted'];
const brief = (r) => (r ? Object.fromEntries(RUN.filter((k) => r[k] !== undefined && r[k] !== '' && r[k] !== null).map((k) => [k, r[k]])) : r);
const slimEv = ({ seq, ...e }) => (e.type === 'run' ? { ...e, data: brief(e.data) } : e.type === 'link' && e.data.child ? { ...e, data: { ...e.data, child: brief(e.data.child) } } : e);
const links = (l) => (l || []).map((x) => (x.child ? { ...x, child: brief(x.child) } : x));
const slim = (v) => ({ run: brief(v.run), messages: (v.messages || []).filter((m) => m.role !== 'system'), steps: v.steps || [], links: links(v.links), queued: v.queued || [] });
const made = await call('/ask', { text, title: text.slice(0, 40), hold: true });
const id = made.id || made.run.id;
const before = await call(`/runs/${id}/view`);
const events = [];
const ctl = new AbortController();
const res = await fetch(`${base}/stream?run=${id}&deltas=1&cursor=${encodeURIComponent(before.cursor)}`, { headers: auth, signal: ctl.signal });
let settled = null, status = '', seen = 0;
const reading = (async () => {
  const dec = new TextDecoder();
  let buf = '';
  try {
    for await (const chunk of res.body) {
      buf += dec.decode(chunk, { stream: true });
      let i;
      while ((i = buf.indexOf('\n\n')) >= 0) {
        const data = buf.slice(0, i).split('\n').filter((l) => l.startsWith('data:')).map((l) => l.slice(5)).join('\n');
        buf = buf.slice(i + 2);
        if (!data.trim()) continue;
        const ev = JSON.parse(data);
        if (!ev.type || ev.root !== id && ev.run !== id) continue;
        events.push(ev);
        seen = Date.now();
        if (ev.type === 'run' && ev.run === id && ev.data) status = ev.data.status || status;
        settled?.();
      }
    }
  } catch (e) { if (e.name !== 'AbortError') throw e; }
})();
const until = async (ok, ms = 90000) => { const end = Date.now() + ms; while (!ok()) { if (Date.now() > end) throw new Error('timed out: ' + status); await Promise.race([new Promise((r) => { settled = r; }), new Promise((r) => setTimeout(r, 100))]); } };
await call(`/runs/${id}/message`, { text, clientId: 'rec-1' });
for (const a of acts) {
  if (a === 'allow' || a === 'deny') { await until(() => status === 'waiting_input'); await call(`/runs/${id}/approve`, { approve: a === 'allow', grant: 'once' }); status = 'running'; continue; }
  await until(() => events.some((e) => e.type === 'message' && e.data.role === 'assistant'));
  if (a === 'stop') await call(`/runs/${id}/interrupt`, {});
  else if (a.startsWith('then=')) await call(`/runs/${id}/message`, { text: a.slice(5), clientId: 'rec-2' });
}
const kids = () => { const m = new Map(); for (const e of events) if (e.type === 'link') m.set(e.data.id, e.data.state); return [...m.values()].includes('running'); };
await until(() => ['idle', 'done', 'error', 'canceled', 'waiting_input'].includes(status) && !kids() && Date.now() - seen > 1500);
const after = await call(`/runs/${id}/view`);
ctl.abort();
await reading;
writeFileSync(out, `{"text": ${JSON.stringify(text)}, "acts": ${JSON.stringify(acts)},\n"before": ${JSON.stringify(slim(before))},\n"events": [\n${events.map((e) => JSON.stringify(slimEv(e))).join(',\n')}\n],\n"after": ${JSON.stringify(slim(after))}}\n`);
console.log(out, events.length, 'events', status);
process.exit(0);
