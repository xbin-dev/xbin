// native/screens.js — the screens of a stack as a nav's children.
import { repeat } from '/vendor/xb-native.js';

/**
 * screensTpl(screens): screens ({key, tpl}) as they are now. Each is made
 * here, not by repeat: what repeat is given is called when the frame is drawn,
 * a moment after render(), and what a screen was made for may be gone by then —
 * an automation left while its list was still read took the whole view with it
 * ("null is not an object (evaluating 'p.open.kind')"), and the app showed the
 * web page (2026-12-26). `late`: a screen that is always there and is made with
 * the frame all the same — the workspace agent's own, whose window on its
 * conversation is placed by all that has come until then.
 */
export const screensTpl = (screens) => repeat(screens.map((s) => ({ key: s.key, late: s.late && s.tpl, tpl: s.late ? null : s.tpl() })), (s) => s.key, (s) => (s.late ? s.late() : s.tpl));
