/**
 * shell-first-run.js — the shell's one hook for the first-run sheet (D237,
 * D276): the sheet itself is xbind's own chrome (/vendor/bx-first-run.js);
 * this only asks whether to show it, mounts it, and keeps the shell's own
 * first-run hints out from under it — one thing at a time.
 *
 *   firstRun(shell)       for the bootstrap token's session (whoami kind
 *                         root): GET /api/xbin/first-run says whether this is
 *                         the bootstrap state; and for an account this
 *                         browser still owes the sheet's second page (its
 *                         language model: OWED_KEY holds the account's id —
 *                         a reload during it). The sheet goes over the
 *                         shell, which is inert and holds its alerts
 *                         (shell._firstRun) until the sheet reloads the
 *                         page; never in a framed shell (it says nothing
 *                         there: the person opens the workspace directly)
 *   afterFirstRun(shell)  the reload the sheet ends with: its mark is
 *                         cleared, nothing opens by itself (the welcome
 *                         tile leads, D276)
 *
 * On an xbind without the sheet (no /vendor/first-run-words.js) neither
 * does anything; on one from before D276 (a downgrade) only the bootstrap
 * state mounts it, and its "Not now" gives the shell back.
 */
const words = () => import('/vendor/first-run-words.js').catch(() => null);

// framed — the shell inside another page (a same-site tile origin can frame
// it): the sheet asks for a password, so it is offered top-level only
const framed = () => { try { return window.top !== window.self; } catch { return true; } };

export async function firstRun(shell) {
  const who = shell._who;
  if (shell._firstRun || !who || framed()) return;
  const w = await words();
  if (!w) return;
  let show = false;
  if (who.kind === 'root') {
    const st = await fetch('/api/xbin/first-run', { credentials: 'same-origin' }).then((r) => (r.ok ? r.json() : null)).catch(() => null);
    show = !!(st && st.bootstrap);
  } else if (who.kind === 'user' && !who.readOnly && typeof w.owes === 'function') {
    let mark = null;
    try { mark = localStorage.getItem(w.OWED_KEY); } catch { /* no storage: nothing owed */ }
    show = w.owes(mark, who.id);
  }
  if (!show || shell._firstRun) return;
  shell._firstRun = true; // (claimed before the import: a second probe meanwhile mounts nothing)
  try { await import('/vendor/bx-first-run.js'); } catch { shell._firstRun = false; return; }
  shell.inert = true; // the sheet is modal: nothing behind it takes a click or the keys
  shell.requestUpdate();
  const el = document.createElement('bx-first-run');
  el.addEventListener('bx-first-run-skip', () => { // an xbind from before D276: its sheet's "Not now"
    shell._firstRun = false;
    shell.inert = false;
    shell.requestUpdate();
  });
  document.body.append(el);
}

export async function afterFirstRun() {
  const w = await words();
  if (!w) return;
  try { sessionStorage.removeItem(w.DONE_KEY); } catch { /* no storage */ }
}
