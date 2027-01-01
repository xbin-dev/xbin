// hack/ui-harness/needs.js — what every pass needs, in one place: the kind
// of harness instance it runs on, what that instance must have, and which
// SKIP lines are expected there. all.js (`run.sh --all`) reads it: it gives
// each run a fresh instance of its kind, builds or checks every need, and
// FAILS a run whose need it can't meet, whose pass FAILs or throws, or that
// prints a SKIP this file doesn't expect. A pass registered in shots.js and
// missing here (or the other way round) fails `make js-test`
// (hack/ui-harness-needs.test.mjs).
//
// PROFILES — one kind of instance each: the environment run.sh boots it
// with (`boot: false`: the pass boots its own xbinds and uses none of the
// seeded workspace). A profile's needs are every run's on it.
//
// PASSES — name: { on, needs, skips, env, all, why }
//   on     the profiles it runs on (default ['plain']): one run each. A
//          pass whose parts need different instances runs on each, and
//          each run expects the SKIPs of the parts the others cover.
//   needs  what the run needs beyond its profile's (NEEDS in all.js says
//          how each is met or why it can't be): sealed (bin/sealed, built),
//          zbarimg (a QR code decoded — or the check is never made), ssh
//          (OpenSSH's client and ssh-keygen).
//   skips  { profile: [regex, …] } — the SKIP lines that run may print,
//          each with the reason in a comment. Any other SKIP fails it.
//   env    extra environment for the pass (not the instance): e.g.
//          HARNESS_THEME.
//   parts  { profile: [part, …] } — a pass that reads HARNESS_PART runs
//          once per part there (its parts independent), as <pass>[part].
//   all    false: not in --all (named, it still runs), with `why`.
//   alone  it asserts a wall-clock budget (a first frame ≤ 400 ms, Stop
//          within 2 s…): true — each of its runs — or [part, …] — those
//          parts' runs — run after every other run, one at a time, with
//          nothing else of the harness running (all.js scheduler; the Go
//          plan's `alone` tests, hack/integration.jsonc, the same way). A
//          budget timed beside 31 other instances measures them. Each such
//          run adds its time to the whole run's: keep the timed part a part
//          of its own where that is cheap (trace3d, traceDebug).
'use strict';

const PROFILES = {
  // the default harness: run.sh as it is, no sandboxes
  plain: { env: {} },
  // xbind --isolate on the rootfs: tile sandboxes, live backends in them
  iso: { env: { HARNESS_ISOLATE: '1' }, needs: ['rootfs', 'userns'] },
  // …and every request the scripted model gets kept ($HARNESS_DIR/model-requests): what an agent sent its model
  isodump: { env: { HARNESS_ISOLATE: '1', HARNESS_MODEL_DUMP: '1' }, needs: ['rootfs', 'userns'] },
  // …and apps/agent seeded partitioned (the template's default)
  isopart: { env: { HARNESS_ISOLATE: '1', HARNESS_AGENT_PARTITION: '1' }, needs: ['rootfs', 'userns'] },
  // the workspace's own scaffold copies (no --dev-overlay), on an xbind
  // built with the fixture table of system components (sealedfixture)
  fixture: { env: { HARNESS_NO_OVERLAY: '1', HARNESS_GO_TAGS: 'sealedfixture' }, needs: ['xbind-sealedfixture'] },
  // the workspace's own scaffold under --isolate: the real workspace agent
  isoscaffold: { env: { HARNESS_ISOLATE: '1', HARNESS_NO_OVERLAY: '1' }, needs: ['rootfs', 'userns'] },
  // strict tile asset gating (docs/auth.md §Tile asset gating)
  tokens: { env: { TILE_ASSETS: 'tokens' } },
  origins: { env: { TILE_ASSETS: 'origins' } },
  // the plain harness on an xbind whose git trusts the importSignIn pass's
  // own https git server (a self-signed certificate it writes to
  // $HARNESS_DIR/gitca.pem: internal/gitsrc/harness_gitca.go, tag
  // xbin_harness_gitca — never a release's): a token sign-in over https
  gitca: { env: { HARNESS_GO_TAGS: 'xbin_harness_gitca' }, needs: ['xbind-gitca', 'openssl'] },
  // --isolate on an xbind built with -tags harnessfixture: the coding
  // agents' store knows a fifth harness, "fake", whose release an install
  // copies from $HARNESS_DIR/harness-fixture (no registry, no network), and
  // the scripted agent is that release's program by its bare name
  isoharness: { env: { HARNESS_ISOLATE: '1', HARNESS_GO_TAGS: 'harnessfixture', HARNESS_AGENT_FAKE: 'fakeacp' }, needs: ['rootfs', 'userns', 'xbind-harnessfixture'] },
  // the plain harness with xbin Agent's real program (the development
  // xbind's own build of it, compiled at the first xbin session) in place
  // of the scripted agent: its tile mode and its analyst mode on
  // hack/fakeopenai (D356)
  xbinreal: { env: { HARNESS_XBIN_AGENT: 'own' } },
  // the plain harness with the scripted agent as codex-acp 2.15.0 signs in
  // (session/new refused signed out; a device code, its login in the home
  // 6 s after the card took it): Codex's "Sign in with ChatGPT"
  codexdevice: { env: { HARNESS_AGENT_FAKE_ARGS: '--require-login --codex-auth --device-ms=6000' } },
  // the plain harness on a fixed machine (XBIN_TEST_MACHINE, a test knob
  // of xbind's: internal/boot/machineenv.go): 64 GiB of RAM with 48 free,
  // a 500 GiB workspace partition with 400 free. A limit's grant is checked
  // against the partition's room, so the limits pass — 80 GiB asks over a
  // 50 GiB default, nothing written — once wanted 110 GiB really free where
  // the harness ran, and ran on no machine with less.
  machine: { env: { XBIN_TEST_MACHINE: 'mem=64/48,disk=500/400' } },
  // the plain harness with an agent session's ring of 80 events (XBIN_TEST_AGENT_RING,
  // a test knob of xbind's: internal/agent event.go): a scripted turn overflows it
  // several times, and pages older than it come from the session's kept log
  smallring: { env: { XBIN_TEST_AGENT_RING: '80' } },
  // no harness xbind: the pass boots its own, as an install runs one
  // (--isolate, no --dev, the release's build of the workspace agent)
  own: { env: { HARNESS_ISOLATE: '1' }, boot: false, needs: ['rootfs', 'userns', 'sealed'] },
};

// the SKIPs every run of a pass on a given profile may print, shared
const ISO_ONLY = /HARNESS_ISOLATE|sandboxes \(HARNESS_ISOLATE=1\)|its backend runs under HARNESS_ISOLATE/;

const PASSES = {
  // ---- shots.js: the console, menus, phone, org screens (screenshots; a timeout throws)
  admin: {}, adminTabs: {}, adminMap: {}, menus: {}, mobile: {}, screens: {}, orgAdmin: {},
  netPickers: {}, windows: {}, reloadFocus: {}, permSets: {}, openLinks: {}, contextCopy: {},
  users: {}, viewAs: {}, termSets: {}, gridScale: {}, predict: {}, termSessions: {},
  agentTab: {}, agentSignin: {}, branding: {}, ingressMulti: {}, menuOpen: {}, personalPlane: {},
  newTile: {}, agentConvs: {}, channels: {}, vmToggle: {},
  devices: { needs: ['zbarimg'] },
  appHelp: { needs: ['zbarimg'] },
  tileAssets: { on: ['plain', 'tokens', 'origins'] },
  tilePages: { on: ['plain', 'tokens', 'origins'] },
  termRun: {}, tabStrip: {},
  sandboxes: { on: ['plain', 'iso'] },
  adminRuntime: {}, // D323: the runtime tabs' chart, figures, filters and orders
  agentSandbox: {}, livePreview: {}, sandboxNet: {},
  sandboxTerminal: { needs: ['ssh'] },
  codingSandbox: {}, layoutSync: {}, scrollbars: {}, agentLong: {},
  agentLongPerf: { alone: true }, // D130's timings, logged (AGENT_PERF=<units>; nothing without it): alone, they are the tab's
  agentTemplate: { on: ['plain', 'isopart'] },
  agentTemplateLong: {},
  livereload: { on: ['iso'] },
  deployments: {}, deployBranches: {}, adminDeployments: {}, agentTask: {}, adminSettings: {},
  adminPolicies: { all: false, why: 'adminSettings under its name before D180: the same function' },
  templateCard: {}, partitionSwitch: {}, personalBinds: {}, personPage: {},
  partitionMark: {}, adminPartitions: {}, partitionLogs: {}, partitionConsent: {},
  agentHomes: { on: ['isopart'] },
  channelsPartitioned: { on: ['isopart'] },
  partitionsEntry: {},
  oldScaffold: { on: ['fixture', 'isoscaffold'] },
  personPageAsked: {},
  agentMoves: { on: ['isopart'] },
  agentHosted: { on: ['isopart'] },
  agentHarness: {},
  agentSignins: { on: ['plain', 'isopart'] },
  agentGroup: {}, // several waiting requests as ONE approval (KIT 9): the scripted agent's permset, unisolated (a host path)
  // ---- passes-more.js
  demoStills: { all: false, why: 'the demo film set\'s stills (HARNESS_SEED=demo): screenshots, nothing asserted' },
  appearance: { on: ['plain', 'light'] },
  themeCanary: { on: ['plain', 'light'] },
  docMode: {}, maxWindow: { on: ['plain', 'light'] }, topbarMenu: {}, fixedGrid: {}, termTheme: {}, themeCompat: {}, buildState: {},
  mobileScreens: {}, // D348
  // D355: the debugger kit (web/trace/) mounted in /xbin/devices; nothing of the seed. [budget] (open ≤ 100 ms,
  // interactive ≤ 1 s on 5,000 calls, pan and zoom, the inspector ≤ 150 ms, the diffs ≤ 50 ms) alone; [views] the rest
  traceDebug: { parts: { plain: ['budget', 'views'] }, alone: ['budget'] },
  // D409–D411: a workflow's card, and sub-agents side by side, on every surface; [budget] times drawing and updating sixty and two hundred agents
  workflowCard: { parts: { plain: ['tab', 'template', 'dock', 'budget'] }, alone: ['budget'] },
  prettyView: { parts: { plain: ['1440', '430', 'budget'] }, alone: ['budget'] }, // D364: Show Pretty; [budget] times the open of a 200k-token request
  traceOpen: { on: ['plain', 'light'] }, // D355: the real kit through the real opener on the scripted agent's session (unisolated)
  mobileCards: { on: ['plain', 'light'] }, // D350: the shipped tiles' cards, live, in both themes
  severalTiles: { on: ['plain', 'light', 'iso'], parts: { plain: ['screen', 'real'], light: ['screen'], iso: ['home'] } }, // D441: a session on several tiles — [screen] what is drawn, measured over made-up answers; [real] a family of three on this xbind with the scripted agent (unisolated); [home] the question which home, and a shell that writes in its tiles alone
  severalLive: {}, // D441: two tiles that went live together, one of them failed; a page whose event socket was closed meanwhile (the scripted agent, node backends, unisolated)
  adminSeveral: {}, // D441: the sessions on several tiles in the admin console and in a tile's Runtime (the scripted agent, unisolated)
  startScreen: { on: ['plain', 'light'] }, // D439: the tile window's start screen, in both themes
  tabGroups: { on: ['plain', 'light'] }, // D434: tab groups in the strip and the sidebar
  tilePins: { on: ['plain', 'light'] }, // D437: tiles pinned in the top bar, their windows
  sidebar: { on: ['plain', 'light'] }, // D405–D407: the sidebar and the mobile editor's docked tile window
  emojiPicker: { on: ['plain', 'light'] }, // the emoji picker, in both themes
  mobileEditor: { on: ['plain', 'light', 'origins', 'tokens'] }, // D348: the mobile screen editor, in both themes, and its live cards on their tiles' own origins
  trace3d: { parts: { plain: ['budget', 'views'] }, alone: ['budget'], skips: { plain: [/this Chromium has no WebGL2/] } }, // [budget] (each view's first frame ≤ 400 ms on 5,000 calls, the bytes) alone; [views] the rest.  D355: the debugger's creative views on synth() — budgets, picking, keys, fallbacks, truth notes; its own screenshots in both themes (a machine with no WebGL2 says so and tests the 2D fallbacks)
  tileIcons: { on: ['plain', 'light'], skips: { plain: [/STANDIN/], light: [/STANDIN/] } }, // D369: until xbind draws the fallback (icons-system stream) the pass stands it in and says so
  tilePrompts: {}, grantDismiss: {}, deviceTheme: {}, focusAnchor: {}, blocks: {},
  termHome: { on: ['plain', 'iso'] },
  richCopy: {}, tiled: {}, ideMove: {}, agentDocs: { on: ['plain', 'iso'] }, codePanels: {}, tileIde: {},
  tileRuntime: { on: ['plain', 'light', 'iso'] }, // D388: the tile window's Runtime tab against the real routes, in both themes; @iso a sandbox has a cgroup leaf: a real End
  tips: {}, // the kit's tips and gauges, on a planted page
  docsPage: {}, // a tip's docs link from a tile, and the docs' pictures
  copyMarkdown: { on: ['plain', 'light'] }, // a message's Copy as Markdown, in both themes
  noticeDismiss: { on: ['plain', 'light'] }, // "Don't show this again" on xbin's informational lines in the Agent tab, in both themes
  codeEdit: { on: ['plain', 'light'] },
  limitsCaps: { on: ['machine'], skips: { machine: [
    /a real cap hit \(an OOM needs cgroup delegation/, // never here: test/limits drives the real OOM and quota path
    /VM sizes and tile sandbox totals: the harness xbind runs no VM backend/, // the harness enforces only the disk quota (D203)
  ] } },
  apptunnel: {}, pairing: { needs: ['zbarimg'] },
  agentReview: {}, deepLinks: {}, dragShield: {}, projectsNeeds: {}, projectWiki: {}, projectResandbox: {},
  systemPage: { on: ['fixture', 'iso'], skips: {
    fixture: [/xbin\/probe isn't the workspace agent here: the everyone line/], // @iso drives it, on the real workspace agent
  } },
  agentPolicy: {}, projectWizard: {}, agentEffort: {}, agentSettings: { on: ['plain', 'isopart'] }, llm: {}, agentStartSend: {}, agentSlash: {},
  assistPanel: { on: ['plain', 'light'], alone: true }, // Stop ends the turn within 2 s, before the scripted model's 2.5 s answer
  codeAssist: { on: ['plain', 'light'] },
  wsAgentPage: { on: ['iso'] },
  dockGroup: { on: ['iso'] }, // the workspace agent's tile calls as one approval in the dock's foot (the real holder: sandboxes)
  earlyApproval: { on: ['iso'] }, // D381: the foot's held approval while the workspace agent's turn runs (the real holder: sandboxes)
  wsAgentLoad: { on: ['iso'] },
  agentAhead: { on: ['own'] },
  importAgent: { on: ['iso'] },
  wsScreens: { on: ['iso', 'isodump'], parts: { iso: ['made', 'org', 'old', 'stale', 'files'], isodump: ['agent'] } }, // D362, D363: screens a workspace agent's plan makes (the real holder: sandboxes); D379: a plan proposed from its session file
  journeyManual: { on: ['own'] },
  journeyAgent: { on: ['own'] },
  mediaReal: { all: false, why: 'real coding agents on a real model that takes images (MEDIA_REAL_*): never scripted' },
  journeyReal: { all: false, why: 'a real model and a real coding agent (JOURNEY_REAL_*; hack/wsagent-real-run.sh): never scripted' },
  ctxReal: { all: false, on: ['iso'], needs: ['sealed'], why: 'D332 against a real model (CTX_REAL_*; one session of twelve messages): never scripted' },
  journeyRealMore: { all: false, why: 'attaches to a journey against a real model that journeyReal holds up (JOURNEY_REAL_HOLD; hack/wsagent-real-run.sh --hold): never scripted' },
  firstRun: { on: ['own'], parts: { own: ['A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J'] } }, // its ten states (G–J a temporary demo, D304), each on xbinds of its own
  mcpTemplate: { on: ['iso'] },
  agentSavedSignin: {}, agentSigninTrust: {}, agentSigninRows: {}, agentUsage: {}, agentSigninSwitch: {}, agentDecide: {},
  // D255: the question before a first session on a tile that isn't only
  // the person's is asked only with sandboxes; the approval's Home line is
  // drawn from xbind's own question there, and from the written-out facts
  // without them
  homeChoice: { on: ['iso'] }, approvalHome: { on: ['plain', 'iso'] },
  approvalsUx: { on: ['own'] },
  wsSeveral: { on: ['own'] }, // D441: the workspace agent starts one tile agent on several tiles
  // D302: the foot — faked on a plain instance ([fake]: both widths), the real holder isolated ([real])
  approvalDock: { on: ['plain', 'iso'], parts: { plain: ['fake'], iso: ['real'] } },
  approvalUnseen: {},
  agentSigninWait: { on: ['own'] },
  codexSignin: { on: ['codexdevice'] },
  panes: { on: ['plain'] }, // D400: opens both themes itself
  settingsWindow: { on: ['plain', 'light'] }, // D341: the settings window, in both themes
  // D340: the coding agents in the settings window — the workspace's section
  // through every state on the backend's example answers (route
  // interception), the admin console's tab, a person who isn't an admin;
  // a person's own section, the launchers' "Hidden by you", the defaults a
  // new session starts with, saved sign-ins (the scripted agent, unisolated);
  // the real store end to end on the fixture harness (isolated)
  harnessAdmin: { on: ['plain', 'light'] },
  harnessPrefs: { on: ['plain', 'light'] },
  xbinAgent: { on: ['plain', 'light'] }, // D342
  subagents: { on: ['plain', 'light'] }, // D345
  keepRequests: { on: ['plain', 'light'] }, // D354
  harnessReal: { on: ['isoharness', 'isoharnesslight'] },
  welcome: {}, // D278, D328: the welcome tile's showcase — stopped on a first visit, self-paced, then the working parts — notes and xbin:open-agent; every word of its plans the product's (D279, D280)
  welcomeClicks: {}, // D328: the showcase's click labels clear of the typed text, the caret and the control, every click, both drawings at three widths
  welcomeNotes: {}, // D328: the working parts — the mental model as a note and its drawing, start here, the way back from a note
  // D290: imported tiles. Faked (import-fake.js): the states hard to reach
  // for real — a day's wait, a failed build, a review, a check that can't
  // reach the host, an older xbind; the rest on the real backend against a
  // git http-backend remote (gitremote.js)
  importCreate: { on: ['plain', 'light'] }, importSource: { on: ['plain', 'light'] }, importReadonly: { on: ['plain', 'light'] }, importAdmin: { on: ['plain', 'light'] },
  importJourney: { on: ['plain', 'light'] }, importEdit: { on: ['plain', 'light'] }, importAttach: { on: ['plain', 'light'] }, importAdminReal: { on: ['plain', 'light'] },
  importRefusals: { on: ['plain', 'light'] }, // D293: the routes' refusals as people meet them, real backend
  // D296: sign-ins for private repositories, real backend — a token over
  // https (its own git server, trusted by the gitca build), an ssh key
  // against an sshd of the pass's own (its steps SKIP, said why, where the
  // machine has none), the Source section's row, the admin console's
  importSignIn: { on: ['gitca', 'gitcalight'], needs: ['ssh'], skips: Object.fromEntries(['gitca', 'gitcalight'].map((p) => [p, [
    /the ssh flow: no (sshd|ssh-keygen|ssh) on this machine|the ssh flow: sshd didn't listen/, // a machine without an sshd: the token flows still run
    /the tiles' own sign-ins list: this xbind answers GET \/imports\/signins\?all=1 with the workspace's alone/, // until the daemon names every tile's to an admin (F1)
  ]])) },
  tileAgentNote: { on: ['plain', 'light'] }, // D301: the agent note and the loading bar (the scripted agent: unisolated)
  inbox: { on: ['plain', 'light'] }, // D347: the web inbox against the real routes (the Agent tab's step: the scripted agent, unisolated)
  inboxStands: { on: ['plain', 'light', 'iso'], parts: { plain: ['rules', 'session'], light: ['rules'], iso: ['agent'] } }, // D438: what stands in front of a person, two browsers of theirs; the scripted agent's request (unisolated); the workspace agent's (the real holder: sandboxes)
  inboxActs: { on: ['plain', 'light'] }, // D423: a notification's buttons against the real routes and a node backend the pass writes into the workspace
  pushDiag: { on: ['plain', 'light'] }, // D393: /xbin/devices#push, the inbox row's trail and the preferences' row on the real routes (D391), the relay the pass's own fake on $PORT+8 (run.sh's XBIN_PUSH_RELAY); D396: Settings › Notifications' row, its Turn on, the navigation's mark; both themes
  appPush: { on: ['plain', 'light'] }, // D396: the admin console's phone notifications card, the fake relay on $PORT+8; both themes
  tileDelete: {}, // D351 (phase 3): the shell's Delete… — both themes and three sizes inside the pass
  adminDeleted: {}, // D351/D352 (phase 3): the admin console's Deleted tiles — both themes inside the pass; the wipe's routes stood in for until they merge
  planPicture: { on: ['plain', 'light'] }, // D471: a plan's lines as elements and its contents — faked; both widths inside
  agentDanger: { on: ['plain', 'light'] }, // D353: a plan's line that deletes or disables a tile on xbin's review — faked; three sizes inside the pass, each theme a run of its own
  turnHold: { on: ['plain', 'light'] }, // D344: the hold's chip, Reload now, the setting's row (the scripted agent: unisolated)
  agentNotify: { on: ['plain', 'light'] }, // D347, D438: what the agent tells a person, through the real stack and xbind's inbox (the scripted model on llm-gw): what stands until it is done, and what is quiet
  traceTile: { on: ['plain', 'light'] },
  agentMedia: { parts: { plain: ['desk', 'phone', 'big'] } }, // D398, D399: the images an agent read, in each adapter's shape; [big] thirty screenshots of 2 MB
  agentTemplateLight: { parts: { plain: ['phone', 'desk'] } }, // D417: the agent template's own day of screenshots on a phone's link, counted the same way
  agentSlowLink: { parts: { plain: ['phone', 'desk'] } }, // D416, D417: a day's conversation on a phone's link, in bytes, requests and pixels moved
  agentKept: { on: ['smallring'], parts: { smallring: ['desk', 'phone'] } }, // the Agent tab back to the first message from the kept log (a ring of 80 events)
  traceAgtt: { on: ['plain', 'light'] },
  traceAnalyse: { on: ['plain', 'light'] }, // D356: the analyst on the seeded apps/agent (fakeopenai), the real kit in its debug page
  traceAnalyseTile: { on: ['xbinreal', 'xbinreallight'] }, // D356 stage B: the analyst on a tile agent session (xbin Agent's real program on fakeopenai), the real kit through xbind's host
  dockHead: { on: ['plain', 'light'] }, // D412: the workspace agent's one row — the real page on a stubbed backend, the delegation faked
  traceWs: { on: ['plain', 'light', 'iso'], parts: { iso: ['why'] }, skips: Object.fromEntries(['plain', 'light'].map((p) => [p, [
    /ask why on a workspace conversation: no sandboxes/, // [why] on iso: the real workspace agent is a partition (D365)
  ]])) }, // D355: the workspace agent's dock: its ⋯, the page's ask, the overlay (the delegation faked) // D355: the agent template's own debug page and its entries (apps/agent on fakeopenai) // D355: what opens the context debugger in a tile's window (the scripted agent, a sub-agent of xbin Agent on fakeopenai: unisolated)
  agentJobs: { on: ['plain'] }, // D346: scheduled jobs — the start page's table, Run now, a proposal's card and Enable, the Scheduled tab, a job's view, both settings sections (the scripted agent: unisolated)
  importMoved: { on: ['plain', 'light'] }, // D297: a repository that moved, real backend (gitremote.js rename/take)
  bootIndicator: {}, // D298: the boot indicator (dark and light inside the pass)
  agentIdle: { on: ['plain', 'iso'], parts: { plain: ['faked'], iso: ['real'] } }, // D327: the preference faked unisolated; the real holder isolated
  // D299: the second load's bytes on plain; the change step needs the
  // workspace's own shell served (no --dev-overlay)
  cacheHints: { on: ['plain', 'fixture'], skips: { plain: [/the change step: the harness xbind serves the source tree's shell/] } },
  // three runs on three instances (HARNESS_PART): the faked matrix at each
  // width unisolated (the scripted coding agent is a host path), the real
  // holder isolated
  agentChrome: { on: ['plain', 'iso'], parts: { plain: ['1280', '430'], iso: ['real'] }, skips: {
    iso: [
      /\[real\] the recent-sign-in step: this xbind asked for none — a --dev xbind never does/, // the faked matrix covers it, every run
      /picking a coding agent on the launcher .*a run without HARNESS_ISOLATE covers it/, // [1280] and [430] do: the scripted agent is a host path
    ],
  } },
};

// `light` is the plain instance with the browser's system light
PROFILES.light = { ...PROFILES.plain, passEnv: { HARNESS_THEME: 'light' } };
PROFILES.gitcalight = { ...PROFILES.gitca, passEnv: { HARNESS_THEME: 'light' } };
PROFILES.isoharnesslight = { ...PROFILES.isoharness, passEnv: { HARNESS_THEME: 'light' } };
PROFILES.xbinreallight = { ...PROFILES.xbinreal, passEnv: { HARNESS_THEME: 'light' } };

module.exports = { PROFILES, PASSES, ISO_ONLY };
