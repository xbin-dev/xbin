/**
 * settings-registry.js — the sections xbind itself puts in the settings
 * window (D341; docs/elements.md §The settings window). One entry a
 * section; a new section is one line here and a module of its own:
 *
 *   { id, group, order, title, about, admin?, terms?, when?, badge?, load }
 *
 *   id      the section's id: the window's remembered section, the
 *           page's #fragment (/xbin/settings#sign-ins), openSettings(id)
 *   group   'you' (the person's own) or 'workspace' (the workspace's,
 *           listed for workspace admins only)
 *   order   its place in the group, the shell's sections and these in one
 *           list (the shell's: appearance 10, account 20, devices 30,
 *           notifications 70, this screen 80)
 *   title, about   the navigation's name and the one line under the
 *           section's title: what is in it
 *   admin   true: shown to workspace admins only (any group)
 *   terms   more words the filter matches the section by, for one whose
 *           rows it can't see
 *   when(ctx)   → boolean (or a promise of one): listed at all — ctx is
 *           {me: GET /whoami, page: true on /xbin/settings}; absent, always
 *   badge(ctx)  → {count, needs} | null (or a promise): the navigation's
 *           count chip, and `needs` puts the needs-you mark on the item
 *   load(ctx)   → a promise of the section's element, created once a
 *           window: import its module here, lazily, never at the top
 *
 * The element is shown under the section's title, in the window's shadow
 * root: light-DOM markup wears the window's classes (settings-css.js); its
 * `settings` property is set to {me, page, close(), show(id)}.
 */

const own = () => import('/vendor/settings-sections.js');

export const SECTIONS = [
  { id: 'sign-ins', group: 'you', order: 50, title: 'Sign-ins', terms: 'coding agent sign in key token claude codex gemini opencode trust home',
    about: 'The coding-agent sign-ins xbind keeps sealed for you, and the tiles you trust with them.',
    when: (ctx) => ctx.me?.kind === 'user', badge: () => own().then((m) => m.signinsBadge()), load: () => own().then((m) => m.signinsEl()) },
  { id: 'workspace-agent', group: 'you', order: 60, title: 'Workspace agent', terms: 'agent preferences start mode model web mcp',
    about: 'What your workspace agent may do without asking, and what the tile agents it starts run on.',
    when: (ctx) => own().then((m) => m.agentShown(ctx)), load: () => own().then((m) => m.agentEl()) },
  { id: 'admin-console', group: 'workspace', order: 90, admin: true, title: 'Admin console',
    about: "The workspace's own settings, users, organisations, grants and tiles.",
    load: () => own().then((m) => m.adminEl()) },
];

// the groups, in their order, and the words the navigation shows for them
export const GROUPS = [{ id: 'you', title: 'You' }, { id: 'workspace', title: 'Workspace' }];
