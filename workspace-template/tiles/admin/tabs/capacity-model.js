// tabs/capacity-model.js: the server's figures (GET /capacity,
// /docs/protocol/runtime.md §The server's figures) as gauges, without lit: a
// gauge's numbers, how far it is filled, where its mark stands, its tone and
// its words. Drawn by tabs/capacity.js; tested in hack/admin-capacity.test.mjs.
//
// A gauge is what is now, the highest of thirty days as a mark on it, and the
// limit as its end. What has no limit has an open end, a little past that
// mark. Two share their limit with others: the volumes with other programs'
// FUSE mounts, the backends' memory with everything else on the server;
// theirs is the pale part, and it counts for the tone.
import { bytes } from '../native/model.js';

// from 80 % on it is near, and at the end a start fails any moment
const NEAR = 0.8, END = 0.95;
const DAY = 86400;

const count = (n) => Math.round(n || 0).toLocaleString('en-US');
const toneOf = (share) => (share >= END ? 'bad' : share >= NEAR ? 'warn' : '');
const share = (n, of) => Math.max(0, Math.min(1, (n || 0) / of));
// a time beside a high
const at = (t) => (t ? new Date(t * 1000).toLocaleString('en-US', { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }) : '');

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
// nothing yet), open (no limit), tone, markTone, high: {words, title},
// hits: {words, title, tone} | null, aria}. Every share is 0 to 1.
export function gauges(cap) {
  return GAUGES.filter((g) => cap?.[g.id]).map((g) => {
    const f = cap[g.id], l = g.limit?.(cap) ?? f;
    const limit = l.limit || 0, high = f.days30?.high || 0;
    const taken = g.id === 'memory' ? Math.max(f.inUse || 0, f.now) : l.now || 0; // of the limit, whoever takes it
    const end = limit || Math.max(high, f.now, 1) / NEAR;
    const fill = share(f.now, end), rest = limit ? Math.max(0, share(taken, end) - fill) : 0;
    const most = { words: `${g.num(high)} in 30 d`, title: at(f.days30?.at) };
    const hits = f.capsHit?.days30 ? { words: `no room ${count(f.capsHit.days30)}×`, tone: cap.at - f.capsHit.at < DAY ? 'warn' : '',
      title: `starts refused or put off, and quiet instances stopped for somebody's start or for memory; the last ${at(f.capsHit.at)}` } : null;
    return {
      id: g.id, label: g.label, title: g.title?.(cap, g.id === 'volumes' ? Math.max(0, taken - f.now) : 0) || '',
      now: g.num(f.now), of: limit ? g.num(limit) : '',
      fill, rest, mark: high ? share(high, end) : null, open: !limit,
      tone: limit ? toneOf(taken / limit) : '', markTone: limit && high ? toneOf(high / limit) : '',
      high: most, hits,
      aria: [`${g.num(f.now)}${limit ? ` of ${g.num(limit)}` : ''}`, most.words, hits?.words].filter(Boolean).join(', '),
    };
  });
}
