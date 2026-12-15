/**
 * shell-account.js — the settings' Account section (D38, D341): who you
 * are, the self-service password change and — once you see a partitioned
 * tile — **your partitions**, a link to xbind's own partitions page
 * (/xbin/partitions; docs/partitions.md §Your partitions page; owner ruling
 * I13). The page opens only top-level (it refuses frames), so the link
 * opens it in a new tab. Rows of the settings window's grid (.bxs-row);
 * the app's devices are the Devices section (shell-settings.js, bx-devices).
 * The shell keeps the state (_who, _components, _settingsOpen, _menuMsg).
 */
import { html, nothing } from 'lit';
import { markShape } from './shell-kit.js';
import { pageEntry, PARTITIONS_PAGE, PAGE_ENTRY, PAGE_ENTRY_TITLE } from './partition-mode.js';

// msgRow(shell, at): the last word of an action of this section ({ok, text, at}: shell._menuMsg)
export function msgRow(shell, at) {
  const m = shell._menuMsg;
  if (!m || (m.at || 'account') !== at) return nothing;
  return html`<div class="bxs-msg ${m.ok ? 'ok' : 'bad'}" role="status"><bx-icon name=${m.ok ? 'ok' : 'error'}></bx-icon><span>${m.text}</span></div>`;
}

// accountMenu(shell) → the section's rows, for a signed-in person only
// (nothing for the workspace token).
export function accountMenu(shell) {
  if (shell._who?.kind !== 'user') return nothing;
  const w = shell._who;
  return html`
    <div class="bxs-row" data-setting="account">
      <div class="bxs-label"><span class="bxs-name">Signed in as</span><span class="bxs-about">Your account in this workspace, and the role it has here.</span></div>
      <div class="bxs-ctl" data-me><span class="mono">${w.id}</span>${w.name && w.name !== w.id ? html`<span>${w.name}</span>` : nothing}<span class="bxs-chip">${w.role}</span></div></div>
    <div class="bxs-row bxs-start" data-setting="password">
      <div class="bxs-label"><span class="bxs-name" id="acc-pw">Password</span>
        <span class="bxs-about">Changes the password you sign in with here. The xbin app signs in with a key of its own on each device; tick the box to sign those out too.</span></div>
      <div class="bxs-ctl col"><form class="pw" aria-labelledby="acc-pw" @submit=${(e) => changePassword(shell, e)}>
        <input class="bxs-field" name="cur" type="password" placeholder="current password" aria-label="current password" autocomplete="current-password" required>
        <input class="bxs-field" name="nw" type="password" placeholder="new password, 8 characters or more" aria-label="new password" minlength="8" autocomplete="new-password" required>
        <input class="bxs-field" name="nw2" type="password" placeholder="the new password again" aria-label="repeat the new password" minlength="8" autocomplete="new-password" required>
        <label class="bxs-check rmdev" title="the xbin app on your phones signs in with its own key: a new password alone doesn't sign it out"><input type="checkbox" name="rmdev"><span>Also remove my app devices</span></label>
        <span><button type="submit">Change password</button></span>
      </form></div></div>
    ${partitionsEntry(shell)}
    ${msgRow(shell, 'account')}`;
}

// partitionsEntry(shell) → the row that links the partitions page, shown
// while the shell's /components listing holds a partitioned tile and the
// viewer is a signed-in person (partition-mode.js pageEntry): it follows
// the listing live, as the tiles' markers do — a button with the
// partitioned marker's shape (shell-css.js .parts).
function partitionsEntry(shell) {
  if (!pageEntry(shell._components, shell._who)) return nothing;
  return html`<div class="bxs-row" data-setting="partitions">
    <div class="bxs-label"><span class="bxs-name">Partitions</span>
      <span class="bxs-about">Your own data in each partitioned tile, the consents and personal binds you gave, and the switches you decide: xbind's page, in a new tab.</span></div>
    <div class="bxs-ctl"><a class="bxs-btn act parts" data-partitions href=${PARTITIONS_PAGE} target="_blank" rel="noopener" title=${PAGE_ENTRY_TITLE}
      @click=${() => { shell._settingsOpen = false; }}><span class="pm">${markShape}</span><span>${PAGE_ENTRY}</span><bx-icon class="ext" name="popout"></bx-icon></a></div></div>`;
}

async function changePassword(shell, e) {
  e.preventDefault();
  const f = e.target;
  const say = (m) => { shell._menuMsg = { ...m, at: 'account' }; setTimeout(() => { shell._menuMsg = null; }, 4000); };
  if (f.nw.value !== f.nw2.value) return say({ ok: false, text: "The new passwords don't match." });
  try {
    const r = await fetch('/api/xbin/account/password', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ current: f.cur.value, new: f.nw.value, ...(f.rmdev.checked ? { removeDevices: true } : {}) }),
    });
    const d = await r.json().catch(() => ({}));
    const n = d.devicesRemoved || 0;
    say(r.ok ? { ok: true, text: `Password changed.${n ? ` ${n} app device${n === 1 ? '' : 's'} removed.` : ''}` }
      : { ok: false, text: d.error ?? `It failed (${r.status}).` });
    if (r.ok) f.reset();
  } catch { say({ ok: false, text: 'Offline: try again.' }); }
}
