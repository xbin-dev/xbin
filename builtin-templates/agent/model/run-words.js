// model/run-words.js — how long, as a clock: "0:08", "2:41", "1:02:09" (xbind's
// /vendor/chat/workflow-model.js `clock`, which an older xbind doesn't serve).
export function clock(s) {
  s = Math.max(0, Math.floor(Number(s) || 0));
  const two = (n) => String(n).padStart(2, '0'), h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
  return h ? `${h}:${two(m)}:${two(s % 60)}` : `${m}:${two(s % 60)}`;
}
