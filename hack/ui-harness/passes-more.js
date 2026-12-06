// hack/ui-harness/passes-more.js — the passes registered past shots.js's
// size budget (hack/size-budget.txt): one line each, so parallel packs'
// registrations merge. shots.js calls register(PASSES) after its own.
'use strict';

function register(P) {
  P.demoStills = require('../demo/stills').demoStills; // the demo film set's stills (HARNESS_SEED=demo; hack/demo/README.md)
  P.appearance = require('./passes/appearance').appearance; // D184: no flash, the relay, a second tab, the hint cookie, density, fonts
  P.themeCanary = require('./passes/themecanary').themeCanary; // D184: every colour, font and radius on screen from a token, in both themes
  P.docMode = require('./passes/docmode').docMode; // D187: Document mode — rows, growing tiles, the top bar, a phone, back to Canvas
  P.topbarMenu = require('./passes/topbarmenu').topbarMenu; // D247: the top bar stays in every mode and at a phone's width; a tile's menu holds the workspace section above Admin ▸ in every mode, where a tile opened from it lands, the keyboard through a submenu, the phone sheet inside 390 px
  P.fixedGrid = require('./passes/fixedgrid').fixedGrid; // D193: Fixed width — 48 stretched columns, the right edge, back to Canvas
  P.termTheme = require('./passes/termtheme').termTheme; // D184: an open terminal follows the person's theme; a picked palette stays
  P.themeCompat = require('./passes/themecompat').themeCompat; // D184: a tile from before the theme — its own palette carries, its own buttons keep their colours
  P.buildState = require('./passes/buildstate').buildState; P.tilePrompts = require('./passes/tileprompts').tilePrompts; // D196 build phases; D195 prompts on the tile
  P.grantDismiss = require('./passes/grantdismiss').grantDismiss; // D188: dismiss grant requests and interfaces to bind; no "N grants active"
  P.deviceTheme = require('./passes/devicetheme').deviceTheme; // D188: this browser's Light or Dark over the person's theme
  P.focusAnchor = require('./passes/focusanchor').focusAnchor; // D191: the focused tile holds its place — Document mode, the last tile, a phone's canvas
  P.blocks = require('./passes/blocks').blocks; // D192: headings and text on a screen, no tile — canvas, Document mode, an org screen's draft
  P.termHome = require('./passes/termhome').termHome; // D255: which home a terminal mounts — yours, or a fresh one; the chip's change menu (HARNESS_ISOLATE=1 for the fresh home)
  P.approvalHome = require('./passes/approvalhome').approvalHome; // D255: a workspace agent's start's Home line on the approval sheet — the tile's rows, fresh preselected, trust warned and armed; dark/light, 1400/430
  P.homeChoice = require('./passes/homechoice').homeChoice; // D255: the question before the first session on a tile that isn't only yours — both choices, Cancel, remembered (HARNESS_ISOLATE=1)
  P.richCopy = require('./passes/richcopy').richCopy; // D199/#26: copy with formatting — a right-click, xbin.copy, the agent's Copy; a coloured fence
  P.tiled = require('./passes/tiled').tiled; // D193: Tiled — one tile fills the screen, splits, dividers, swaps, a phone, an org screen's draft
  P.ideMove = require('./passes/idemove').ideMove; // D202: a session's element survives moves between panes and in the DOM; the dock's logs mount once; narrow folds
  P.agentDocs = require('./passes/agentdocs').agentDocs; // D201: the agent reads a PDF, writes a workbook, a deck and a document — previews, downloads, no sandbox
  P.codePanels = require('./passes/codepanels').codePanels; // D202: the tile window's code and proposal panels, standalone (code-tree, code-view, pr-panels)
  P.tileIde = require('./passes/tileide').tileIde; // D202: the tile window as an IDE — tools, panes, drags, dividers, the ✕, a reload, an older pref, the phone sheet
  P.codeEdit = require('./passes/codeedit').codeEdit; // D286: the tile window's editor — autosave, Ctrl/Cmd+S, the gutter against HEAD and Revert, a conflict, New file, proposals, the inline edit (a fake provider), a reader, a phone
  P.limitsCaps = require('./passes/limitscaps').limitsCaps; // D203 end to end: a tile's limit asks and cap hits — the popover, an org's ceiling, the banner's raises, the admin tab, ⚙ → Limits, /xbin/limits
  P.apptunnel = require('./passes/apptunnel').apptunnel; // D204: the admin console's iroh tunneling — off, n0, a custom relay's tokens, refuse outside the tunnel, failed, a person's device limit (mocked API)
  P.pairing = require('./passes/pairing').pairing; // D204: adding a phone over the tunnel — the big QR code, the confirmation code, They don't, replacing at the limit, /xbin/devices (mocked API)
  P.agentReview = require('./passes/agentreview').agentReview; // D210: a turn's changes a file at a time — folded, the list, inline or the full-diff route, 400 lines then Show all
  P.deepLinks = require('./passes/deeplinks').deepLinks; // #7/D220: a link to a screen, a tile and a place in its page — landing, Back/Forward, a nested path in an open tile, what can't be shown
  P.dragShield = require('./passes/dragshield').dragShield; // D217 (#54): fast drags across tile pages — a window's corner and title bar, a float's and a sub-window's corner then their title bars held and dragged (the size stays), a Tiled divider; Escape and a lost focus mid-drag; no shield left — in its own Chromium with tile pages out of process
  P.projectsNeeds = require('./passes/projectsneeds').projectsNeeds; // #56: Waiting for you atop a project's page (a task's question, the coordinator's, a failure), Open, the list's badge split — light and dark, the project's routes stubbed
  P.projectWiki = require('./passes/projectwiki').projectWiki; // D222: a project's Wiki tab — the pages, a link, New page, two writers (the conflict's words, Reload), history's diff; light and dark (mocked project routes)
  P.systemPage = require('./passes/systempage').systemPage; // D227: /xbin/system — the system (sealed) components, access, off and on, a non-admin; never in the shell (the lists need HARNESS_GO_TAGS=sealedfixture)
  P.agentPolicy = require('./passes/agentpolicy').agentPolicy; // D229: agent preferences on the server, a session's origin, open({session}) and its link, an org's harness list in the launcher
  P.projectWizard = require('./passes/projectwizard').projectWizard; // D223: the new-project wizard — the step header, Next saying why, the repo combobox, Name from the repo, the starter, Review; light and dark (mocked project routes)
  P.agentStartSend = require('./passes/agentstartsend').agentStartSend; // a message pressed while the agent's session is still being created (the launcher's eager start, held here) goes in once it exists, once — it was dropped without a word (journeyManual's stall at "the coding agent: Enter")
  P.agentEffort = require('./passes/agenteffort').agentEffort; // D249: an agent on the connector — the effort chip beside the model, a level sent and mapped, its reasoning sent back through a tool call (the fake refuses without), the fold's tokens, the keyboard, a model switch's line, no chip for an undescribed model, a phone
  P.llm = require('./passes/llm').llm; // D226: the LLM connector — the setup card, /xbin/llm (a provider and its key, Test, models, quotas, usage, alerts), a non-admin's own page, the host's locks, the admin console's tab and quota rows; light and dark
  P.wsAgentPage = require('./passes/wsagentpage').wsAgentPage; // D232: the workspace agent's own page in the dock, against the real xbin/wsagent — sessions, the empty state, scope, a scripted turn's cards, a request and its outcome, the notebook, paused; light and dark, 1280 and 430 (HARNESS_ISOLATE=1)
  P.journeyManual = require('./passes/journeymanual').journeyManual; // the owner's UX benchmark, by hand: first login → vault → an MCP tile → an agent instance that calls its tool; every interaction counted (plans/wsagent/journey.md; its own xbind, HARNESS_ISOLATE=1, make sealed)
  P.journeyAgent = require('./passes/journeyagent').journeyAgent; // …and through the workspace agent, as far as today's agent gets: its approvals, its dead ends and what the person still does by hand, counted the same way
  P.journeyReal = require('./passes/journeyreal').journeyReal; // …and against a REAL model and a real coding agent (JOURNEY_REAL_BASE/_MODEL/_KEYFILE; hack/wsagent-real-run.sh): one prompt, the plan, Apply, the tile agent builds, the assistant rolls — counted the same way, nothing scripted; SKIPs without the endpoint
  P.firstRun = require('./passes/firstrun').firstRun; // D237, D276, D277: the first-run sheet — the username, Generate and Copy, the host's model (no page 2) or page 2 (a refused key, an address that answers nothing, a reload), the host's preset, a vault that fails, an older shell's hook, no vault, the phone; the first screen; the swap refused (its own xbinds, HARNESS_ISOLATE=1, make sealed)
  P.mcpTemplate = require('./passes/mcptemplate').mcpTemplate; // the MCP server example's page (HARNESS_ISOLATE=1) and a tile whose required slot is bound folding the rest into one line (docs/mcp.md, overview/11-interfaces.md)
  P.agentSavedSignin = require('./passes/agentsavedsignin').agentSavedSignin; // D230: the sign-ins xbind keeps, through <bx-agent-signin> in the Agent tab
  P.agentSigninTrust = require('./passes/agentsignintrust').agentSigninTrust; // D230 (2026-11-17): "I trust this tile's source" — the card on a tile that isn't only yours, both choices, the list, the switch
  P.agentSigninRows = require('./passes/agentsigninrows').agentSigninRows; // D266–D268: a start's sign-in decided in xbin's chrome — the sheet's signed-out line, the card in place and its guided sign-in, the saved sign-in named as a warning that Start accepts, on the sheet and on a row of Waiting for you (one body with the sheet's), "Start without my sign-in" the sheet's; light, 1280 and 430
  P.agentDecide = require('./passes/agentdecide').agentDecide; // D269: "Deny and tell my agent" on the sheet, a row and a plan's review; group decisions in Waiting for you — select boxes, one conversation's header, the bar's Allow selected / Deny selected, each as its row's own, a refusal said by name; light, 1280 and 430
  P.agentSigninWait = require('./passes/agentsigninwait').agentSigninWait; // D267: a tile agent the workspace agent started comes up signed out — needsSignin, Waiting for you's row, its card's "Use my … sign-in in this session", the restart and the held brief sent once (its own xbind, HARNESS_ISOLATE=1, make sealed)
  P.approvalsUx = require('./passes/approvalsux').approvalsUx; // D250: one approval, one place — the owner's eui session replayed: one card and one control a start, the coding agent, model and mode picked on xbin's sheet as the approval, remembered for a tile, a follow-up continuing the session that is there, the batch, the buttons' roles; light and dark, 1280 and 430 (its own xbind, HARNESS_ISOLATE=1, make sealed)
  P.welcome = require('./passes/welcome').welcome; // D278: the welcome tile alone on a Tiled screen — the tour plays once and stops, markers and keys, Replay, reduced motion's stills, the notes' pictures under the pointer, deep links, xbin:open-agent (and not without a click), the phone's dock, 360/390 px, the drawn menus against the shell's; stills at 1280, 1600, 390 in both themes
  P.assistPanel = require('./passes/assistpanel').assistPanel; // D287: the editor assistant's panel on its own, a fake host, the real connector on fakeopenai — the default model, a turn's tool cards and answer, the tile header, a proposal waiting then accepted, a tool's error going back, Stop, a reload, New chat, the connector off in words; light and dark
  P.codeAssist = require('./passes/codeassist').codeAssist; // D287: the Assistant wired into the tile window — beside the editor, a request's tool lines and its proposal as chunks, the list following accept/reject, a closed tab and New chat, Ctrl/Cmd+L, the real Ctrl/Cmd+K, the connector off, the tile admission for a non-admin and its refusal, a reader, a deployment's frame, a phone; light and dark
}

module.exports = { register };
