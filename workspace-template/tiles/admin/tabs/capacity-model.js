// tabs/capacity-model.js: the server's figures (GET /capacity,
// /docs/protocol/runtime.md §The server's figures) as gauges, without lit: a
// gauge's numbers, how far it is filled, where its mark stands, its tone and
// its words. Drawn by tabs/capacity.js; tested in hack/admin-capacity.test.mjs.
//
// A gauge is what is now, the highest of thirty days as a mark on it, and the
// limit as its end. What has no limit has an open end, a little past that
// mark. Two share their limit with others: the volumes with other programs'
// FUSE mounts, the backends' memory with everything else on the server;
// theirs is the pale part, and it counts for the tone. The backends that run
// are no gauge: the active sandboxes right below have them.
import { bytes } from '../native/model.js';

// from 80 % on it is near, and at the end a start fails any moment
const NEAR = 0.8, END = 0.95;
const DAY = 86400;

const count = (n) => Math.round(n || 0).toLocaleString('en-US');
const toneOf = (share) => (share >= END ? 'bad' : share >= NEAR ? 'warn' : '');
const share = (n, of) => Math.max(0, Math.min(1, (n || 0) / of));
// a time beside a high: the day too, when it isn't today
const at = (t, today) => (t ? new Date(t * 1000).toLocaleString('en-US', today ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
  : { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }) : '');

// [id, label, how its numbers are written, what the words don't say]
const GAUGES = [
  { id: 'people', label: "People's instances", num: count, title: () => 'one for each person and each tile that keeps people apart' },
  { id: 'volumes', label: 'Volumes', num: count, limit: (c) => c.fuseMounts,
    title: (c, others) => `encrypted volumes that are mounted${others ? `, and ${count(others)} FUSE mounts of other programs` : ''}${c.fuseMounts?.limit ? "; the end is the server's mount_max" : ''}` },
  { id: 'requests', label: 'Requests / min', num: count },
  { id: 'memory', label: 'Memory', num: bytes,
    title: (c) => `what the backends hold, without the files they have read, which the kernel can drop${c.memory?.inUse ? `; ${bytes(c.memory.inUse)} is in use on the server` : ''}` },
];

// gauges(cap): a gauge a figure this xbind sent, in their order: {id, label,
// title, now, of ('' without a limit), fill, rest (the pale part), mark (null:
// nothing yet), open (no limit), tone, markTone, highs: [{words, title}],
// hits: {words, title, tone} | null, aria}. Every share is 0 to 1.
export function gauges(cap) {
  const days = Math.min(30, Math.floor((cap?.at - cap?.since) / DAY) + 1) || 1; // the highs cover so many, today included
  return GAUGES.filter((g) => cap?.[g.id]).map((g) => {
    const f = cap[g.id], l = g.limit?.(cap) ?? f;
    const limit = l.limit || 0, high = f.days30?.high || 0, today = f.today?.high || 0;
    const taken = g.id === 'memory' ? Math.max(f.inUse || 0, f.now) : l.now || 0; // of the limit, whoever takes it
    const end = limit || Math.max(high, f.now, 1) / NEAR;
    const fill = share(f.now, end), rest = limit ? Math.max(0, share(taken, end) - fill) : 0;
    const highs = [{ words: `${g.num(today)} today`, title: at(f.today?.at, true) }];
    if (days > 1) highs.push({ words: `${g.num(high)} in ${days} d`, title: at(f.days30?.at) });
    const hits = f.capsHit?.days30 ? { words: `no room ${count(f.capsHit.days30)}×`, tone: f.capsHit.today ? 'warn' : '',
      title: `a start refused, put off or given a quiet instance's place, or a quiet one stopped because memory was short; ${count(f.capsHit.today)} today, the last ${at(f.capsHit.at)}` } : null;
    return {
      id: g.id, label: g.label, title: g.title?.(cap, g.id === 'volumes' ? Math.max(0, taken - f.now) : 0) || '',
      now: g.num(f.now), of: limit ? g.num(limit) : '',
      fill, rest, mark: high ? share(high, end) : null, open: !limit,
      tone: limit ? toneOf(taken / limit) : '', markTone: limit && high ? toneOf(high / limit) : '',
      highs, hits,
      aria: [`${g.num(f.now)}${limit ? ` of ${g.num(limit)}` : ''}`, ...highs.map((h) => h.words), hits?.words].filter(Boolean).join(', '),
    };
  });
}
