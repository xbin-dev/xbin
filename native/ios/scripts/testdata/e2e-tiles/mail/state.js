// What the screens share: the open mailbox and letter, the picks, the draft.
import { native } from '/vendor/xb-native.js';
import { LETTERS, ME, person, minutesAgo } from './data.js';

const at0 = Date.now();
export const letters = LETTERS.map((l) => ({ ...l, at: minutesAgo(l.ago, at0) }));
export const s = {
  box: 'inbox', filter: 'all', query: '', tokens: [], open: null, picking: false, picked: [], drawer: false,
  compose: null, web: false, heard: [], // `heard`: what the app reported, for the UI tests to read
};
export let paint = () => {};
export const onPaint = (fn) => { paint = fn; };
export const set = (o) => { Object.assign(s, o); paint(); };
export const hear = (what) => { s.heard = [what, ...s.heard].slice(0, 6); paint(); };

export const BOXES = [
  { id: 'inbox', title: 'Inbox', icon: 'inbox' }, { id: 'flagged', title: 'Flagged', icon: 'flag' },
  { id: 'waiting', title: 'Waiting', icon: 'waiting' }, { id: 'snoozed', title: 'Snoozed', icon: 'snooze' },
  { id: 'sent', title: 'Sent', icon: 'send' }, { id: 'archive', title: 'Archive', icon: 'archive' },
];
const inBox = (l, box) => (box === 'flagged' ? l.starred : box === 'waiting' ? l.waiting : l.box === box);
export const sender = (l) => l.name ?? person(l.from).name;
export function shown() {
  const q = s.query.trim().toLowerCase();
  return letters.filter((l) => inBox(l, s.box)
    && (s.filter === 'all' || (s.filter === 'unread' ? l.unread : s.filter === 'files' ? l.files?.length : l.labels?.includes(s.filter)))
    && s.tokens.every((t) => l.from === t.id)
    && (!q || `${sender(l)} ${l.subject} ${l.text}`.toLowerCase().includes(q)))
    .sort((a, b) => b.at - a.at);
}
export const unread = () => letters.filter((l) => l.box === 'inbox' && l.unread).length;

// move(ids, box, words): letters go to another box, and can come back:
// a toast with Undo, and the phone's own undo (shake, three fingers, ⌘Z).
export function move(ids, box, words) {
  const was = letters.filter((l) => ids.includes(l.id)).map((l) => [l, l.box]);
  if (!was.length) return;
  for (const [l] of was) l.box = box;
  if (ids.includes(s.open)) s.open = null;
  set({ picking: false, picked: [] });
  native.haptic('success');
  native.toast({ text: was.length > 1 ? `${was.length} ${words.toLowerCase()}` : words, icon: box === 'archive' ? 'archive' : 'check',
    undo: () => { for (const [l, b] of was) l.box = b; hear(`undo ${words}`); } }).catch(() => {});
}
export const mark = (ids, o) => { for (const l of letters) if (ids.includes(l.id)) Object.assign(l, o); set({ picking: false, picked: [] }); };

const quoted = (l) => `\n\nOn ${new Date(l.at).toLocaleDateString()}, ${sender(l)} wrote:\n${l.text.split('\n').map((x) => `> ${x}`).join('\n')}`;
const token = (email) => ({ id: email, text: person(email).name, detail: email, avatar: { name: person(email).name } });
let drafts = 0;
export function write(kind, l, quote = '') {
  const to = kind === 'reply' || kind === 'all' ? [token(l.from)] : [];
  const cc = kind === 'all' ? [...(l.cc ?? []), ...l.to.filter((x) => x !== ME.email)].map(token) : [];
  const re = !l ? '' : kind === 'forward' ? `Fwd: ${l.subject}` : /^re:/i.test(l.subject) ? l.subject : `Re: ${l.subject}`;
  const body = !l ? '' : quote ? `> ${quote}\n\n${quoted(l)}` : quoted(l);
  s.compose = { n: ++drafts, kind, to, cc, more: cc.length > 0, subject: re, body, files: [], first: { to, subject: re, body } };
  paint();
}
export { token };
