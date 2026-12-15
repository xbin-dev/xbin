/**
 * settings-page.js — /xbin/settings (web/settings.html, D341): the settings
 * window as a page of its own, for any shell, with xbind's own sections —
 * the shell's (appearance, account, devices, notifications, this screen)
 * are the shell's to show. The fragment names a section and follows the
 * one shown: /xbin/settings#sign-ins.
 */
import '/vendor/bx-settings.js';

const el = document.querySelector('bx-settings');
const fragment = () => decodeURIComponent(location.hash.replace(/^#/, ''));
customElements.whenDefined('bx-settings').then(() => {
  if (fragment()) el.show(fragment());
  addEventListener('hashchange', () => { if (fragment() && fragment() !== el.section) el.show(fragment()); });
  el.addEventListener('bx-settings-section', (e) => {
    const id = e.detail && e.detail.id;
    if (id && id !== fragment()) history.replaceState(null, '', `#${encodeURIComponent(id)}`);
  });
});
