/**
 * settings-registry.js — the sections xbind itself puts in the settings
 * window (D341; docs/elements.md §The settings window). One entry a
 * section; a new section is one line here and a module of its own:
 *
 *   { id, group, order, title, about, admin?, terms?, joins?, when?, badge?, load }
 *
 *   id      the section's id: the window's remembered section, the
 *           page's #fragment (/xbin/settings#sign-ins), openSettings(id)
 *   group   'you' (the person's own) or 'workspace' (the workspace's,
 *           listed for workspace admins only)
 *   order   its place in the group, the shell's sections and these in one
 *           list (the shell's: appearance 10, account 20, devices 30,
 *           notifications 70, this screen 80; xbind's: coding agents 40, sign-ins
 *           50, workspace agent 60 — and in Workspace, coding agents 50,
 *           admin console 90)
 *   title, about   the navigation's name and the one line under the
 *           section's title: what is in it
 *   admin   true: shown to workspace admins only (any group)
 *   terms   more words the filter matches the section by, for one whose
 *           rows it can't see
 *   joins   true: a host section with the same id is shown in this one,
 *           under xbind's rows (else a host's section of that id wins)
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
  { id: 'coding-agents', group: 'you', order: 40, title: 'Coding agents', terms: 'coding agent harness xbin agent claude codex gemini opencode default model mode hidden shown sign in scheduled jobs cron model requests keep diagnose context trace',
    about: 'Which coding agents you are offered, which one starts by default, what each starts with, its saved sign-ins, your scheduled jobs, and whether your sessions\' model requests are kept.',
    when: (ctx) => ctx.me?.kind === 'user', load: () => import('/vendor/harness-prefs.js').then(() => document.createElement('bx-harness-prefs')) },
  { id: 'sign-ins', group: 'you', order: 50, title: 'Sign-ins', terms: 'coding agent sign in key token claude codex gemini opencode trust home',
    about: 'The coding-agent sign-ins xbind keeps sealed for you, and the tiles you trust with them.',
    when: (ctx) => ctx.me?.kind === 'user', badge: () => own().then((m) => m.signinsBadge()), load: () => own().then((m) => m.signinsEl()) },
  // the inbox's sources and quiet hours (D347), joined by the shell's own Notifications rows (what was dismissed);
  // first, whether phone notifications reach anyone here, with Turn on for an admin (D396) — and the needs-you mark
  // while that admin's phone waits for it
  { id: 'notifications', group: 'you', order: 70, title: 'Notifications', joins: true,
    terms: 'notifications inbox sources mute unmute quiet hours important normal off popup push phone phones turn on test dismissed',
    about: 'Whether notifications reach your phones, what reaches you from each source, your quiet hours, and what you dismissed.',
    when: (ctx) => (ctx.me?.features || []).includes('inbox/1') && !ctx.me?.impersonatedBy,
    badge: () => own().then((m) => m.notificationsBadge()),
    load: () => import('/vendor/inbox-prefs.js').then(() => document.createElement('bx-inbox-prefs')) },
  { id: 'workspace-agent', group: 'you', order: 60, title: 'Workspace agent', terms: 'agent preferences start mode model web mcp',
    about: 'What your workspace agent may do without asking, and what the tile agents it starts run on.',
    when: (ctx) => own().then((m) => m.agentShown(ctx)), load: () => own().then((m) => m.agentEl()) },
  { id: 'workspace-coding-agents', group: 'workspace', order: 50, admin: true, title: 'Coding agents', terms: 'coding agent harness version update auto-update latest release built in xbin agent claude codex gemini opencode shown hold reload rebuild build turn save scheduled jobs cron model requests keep diagnose context trace',
    about: "The coding agents' versions: auto-update, updates and going back, which ones people in this workspace are offered, whether saves wait for an agent's turn, and whether sessions' model requests are kept.",
    badge: () => own().then((m) => m.harnessBadge()), load: () => import('/vendor/harness-admin.js').then(() => document.createElement('bx-harness-admin')) },
  { id: 'admin-console', group: 'workspace', order: 90, admin: true, title: 'Admin console',
    about: "The workspace's own settings, users, organisations, grants and tiles.",
    load: () => own().then((m) => m.adminEl()) },
];

// the groups, in their order, and the words the navigation shows for them
export const GROUPS = [{ id: 'you', title: 'You' }, { id: 'workspace', title: 'Workspace' }];
