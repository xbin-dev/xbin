// model/sent.js — what the message box holds once a send is on its way.
// The box is emptied when the backend took the message, which is a moment
// after Send was pressed — and a person may have gone on typing by then
// (the next message, a command): only what was sent leaves the box. Pure:
// node-tested.

/**
 * leftAfter(sent, now): the box's text once `sent` — what it held when Send
 * was pressed — has gone, given what it holds `now`:
 *   ''    it still holds exactly what was sent
 *   text  the person went on typing behind it: what they added
 *   null  they wrote something else meanwhile: the box is left as it is
 */
export function leftAfter(sent, now) {
  const a = String(sent ?? ''), b = String(now ?? '');
  if (b === a) return '';
  if (a && b.startsWith(a)) return b.slice(a.length).replace(/^\s+/, '');
  return null;
}
