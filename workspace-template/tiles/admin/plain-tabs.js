/**
 * The admin console's tabs that take no inputs: each loads its own data and
 * follows its own events, so the router (admin.js) only needs its element.
 * render() draws any tab id listed in PLAIN_TABS, passing the hash's drill-in
 * (#limits/<tile> → 'limits', '<tile>'). Adding a tab of this kind:
 * the element under tabs/, its import and one line here, and its GROUPS
 * entry in admin.js (docs/maintenance.md → "The admin console's tabs").
 */
import { html } from 'lit';
import './tabs/sandboxes.js';
import './tabs/deployments.js';
import './tabs/branding.js';
import './tabs/nativeapp.js';
import './tabs/settings.js';
import './tabs/terminals.js'; // one section of settings: an older admin.js's tabs (D180)
import './tabs/policies.js';
import './tabs/partitions.js';
import './tabs/limits.js';
import './tabs/llm.js';
import './tabs/harnesses.js';
import './tabs/deleted.js';

export const PLAIN_TABS = {
  sandboxes: (sub) => html`<bx-admin-sandboxes .sub=${sub}></bx-admin-sandboxes>`, // sub: its listing's filters (D323)
  deployments: () => html`<bx-admin-deployments></bx-admin-deployments>`,
  branding: () => html`<bx-admin-branding></bx-admin-branding>`,
  nativeapp: () => html`<bx-admin-nativeapp></bx-admin-nativeapp>`,
  settings: (sub) => html`<bx-admin-settings .sub=${sub}></bx-admin-settings>`,
  terminals: () => html`<bx-admin-terminals></bx-admin-terminals>`,
  policies: () => html`<bx-admin-policies></bx-admin-policies>`,
  partitions: () => html`<bx-admin-partitions></bx-admin-partitions>`,
  limits: (sub) => html`<bx-admin-limits .sub=${sub}></bx-admin-limits>`,
  llm: () => html`<bx-admin-llm></bx-admin-llm>`,
  'coding-agents': () => html`<bx-admin-harnesses></bx-admin-harnesses>`,
  deleted: (sub) => html`<bx-admin-deleted .sub=${sub}></bx-admin-deleted>`, // sub: the record a link names (#deleted=<id>, D351)
};
