# The agents' heads, settings and words, and the workspace agent's start

> Status: live — being built (2026-12-24), D412–D415, branch `ux/all` (on `ax/all`); nothing released.

The owner, 2026-12-24, of v0.3.106: the workspace agent's head "is really messy, two layers with similar ... menus with
some duplicate entries"; "'Waiting For You' sounds like the agent is waiting for me, but it's actually approval list";
"random documentation text sprinkled in the workspace agent UI [...] At most we should have on-hover-and-wait tooltips
with explanations and maybe links to docs with visual explanations"; "'Pause' button [...] doesn't seem to make much
sense, if agent is working just interrupting the conversation should be more than enough"; "Context 16k in use of 985k
budget" and the like "should be visual indicators, not sentences"; AgTT's head has "too many buttons, model name should
be shorter, buttons have confusing actions" (Private opens Share a copy); AgTT's settings "should be a pop-up over the
conversation", its global and its per-run settings "very separate", its tabs with icons, without "random doc sentences";
the workspace agent's start on a new workspace (8 vCPU) takes 10–20 s and "should be near instant".

## 1. Triage

| # | What he saw | Why it is so | Where it goes |
|---|---|---|---|
| 1 | Two rows, two ⋯ menus in the workspace agent's head | The upper is xbin's (trusted), the lower the agent's page (a sandboxed frame) | §3, one row, one menu |
| 2 | Diagnose in three places | Each layer added its own | §3, once, in the one menu |
| 3 | "Waiting for you" is a list of approvals | D250's name; the standing approvals are a second screen in the menu | §3, "Approvals", one panel |
| 4 | Can an approval be dismissed? No: allowed, denied, or withdrawn by telling the agent something else | D250, D335 | unchanged; the panel has no Dismiss |
| 5 | Pause | D232, before turns could be stopped well | §3, gone; what is paused can be resumed |
| 6 | Doc sentences in the workspace agent | `ws/words.js`, `bx-agent-panels.js`, set-up, Preferences | §2, §5 |
| 7 | Figures as sentences ("Context 16k in use of 985k budget") | D332 | §2, a gauge |
| 8 | AgTT's head: twelve controls on two rows, upper case, full model path | each feature added a button | §4 |
| 9 | "Private" opens Share a copy | the label is the state, the click an action | §4, "Share" |
| 10 | AgTT's settings cover the conversation like another screen; picking a conversation leaves them open | an overlay on `.main` | §4, a dialog |
| 11 | Memory and Files (a conversation's) are tabs beside Config (everyone's) | one tab bar for both | §4, two places |
| 12 | Tabs without icons, doc sentences in AgTT's settings | | §4, §2 |
| 13 | 10–20 s to the workspace agent on a new workspace | to be measured; suspects: the LLM connector is compiled on its first use, the agent's backend starts on the click, the page waits for both | §6 |
| 14 | The app has the same heads and words | | §7 |

## 2. Words, tips, gauges (D414)

**In an agent's UI there are labels, values, states, errors and actions. Nothing explains.** No sentence says what a
control is for, how the system works or what won't happen. What needs explaining gets a tip; what a tip can't hold gets
a page of the docs with a picture, linked from the tip.

Stays in the open: what an approval lets happen and to what; why something was refused or failed, and the way on; what
is lost by a destructive act; an empty list's one line (at most eight words).

- **Tip**: `/vendor/chat/tip.js` (from AgTT's `tooltips.js`): any element with `data-tip="…"` shows it after the pointer
  has rested 600 ms, at once on keyboard focus, on a tap where the element does nothing else. `data-tip-doc="/docs/x.md#y"`
  adds a **Learn more** link: such a tip can be entered with the pointer. It works in shadow roots. At most two short
  sentences. No `title=` beside it.
- **Gauge**: `/vendor/chat/gauge.js`: `ring({used, of, tone, label})` (16 px, in a head) and `bar({used, of, marks,
  tone, label})` (in a panel) as lit templates; warn from 70 %, bad from 90 %; the figures are `16k / 985k` beside the
  bar and in the ring's tip, never a sentence. `role="meter"`.
- **Model name**: `/vendor/chat/model-name.js`: `modelName(ref, among?)`: the last part of the path without a trailing
  build or date (`default/deepseek/deepseek-v4.1-flash-1214` → `deepseek-v4.1-flash`), unless two of `among` would then
  read the same. The whole path is in the tip. Never in upper case.
- These are the chat kit's revision 14. An icon-only button has an `aria-label` and a tip that say its action. **A
  button's label is its action**; a state is not a button.
- No '·' between things (D-rule), no em dash asides.

## 3. The workspace agent's head (D412)

One row, 36 px, over the frame's top edge:

```
[agent icon] [Main ▾] [2 working]              [▣ Approvals 2]  [plug 95] [lock deepseek-v4.1-flash] (ring)   [⋯] [×]
 chrome       page     page                      chrome           page       page                      page     chrome
```

- The frame starts at the dock's top; **the chrome's parts lie over it** (left: the icon; right: Approvals, ⋯, ×), on
  opaque ground, above anything the page draws. The dock tells the page how much room they take
  (`xbin:agent-chrome {left, right}`, px; pages read it strictly), and the page's strip keeps clear of it. Nothing the
  page sends is drawn there. Approval sheets and the foot stay regions of their own.
- In every other view (set-up, Approvals, What my agent did, Preferences) the chrome draws the whole row: back, the
  view's title, ×.
- **One ⋯**, the chrome's, with icons: Notebook, What can it do?, then Approvals, What my agent did, Preferences, then
  Diagnose context. The first two are the page's: the chrome tells it (`xbin:agent-show {view: "notebook" | "can"}`).
  The page's own ⋯ and the Diagnose of the session list go.
- **Approvals** is one panel: *Pending* (the batch as it is, Review all) over *Always allowed* (the standing ones, Take
  back). The head's button is there only while something is pending, in the needs-you tone with its count, and opens the
  panel; ⋯ → Approvals opens it always. "Waiting for you" is said only of an agent that waits for an answer or a
  sign-in. Arming, order and what may be allowed on a row do not change.
- **No Pause.** The composer's Stop ends a turn and what it started. An agent that *is* paused (from before, by the API)
  has a banner with Resume. The route, `paused` and its enforcement stay.
- **Scope, model and context are three controls**, each with its own pop-over: the tiles (the tree, filters, Apply), the
  model (the picker with its what-if), the context (a bar with the window's mark, and Summarise now where the backend
  can). Private is a lock on the model with a tip. Blocked and hidden counts show in the scope's pop-over, and on the
  chip only as a mark.

## 4. AgTT's head and settings (D413)

One row; a second only for the pinned task, and that only when there is more than the request on screen:

```
[Title                    ] [lock] [state, unless idle]            [Files 3] [runs 4] [Share] [⋯]
```

- **State** shows only when there is one: working, waiting, failed (with Retry). Idle and done say nothing. The model and
  the effort are the composer's, and leave the head. The class is its icon with a tip; its warning stays in words.
- **Buttons**: Files (opens *This conversation*), runs (when it has any), **Share** (a lock or people icon; the tip and
  the pop-up say who sees it now; where only a copy can be shared the menu's "Share a copy…" does it), ⋯ with icons:
  Memory, Compact, Learn skill, Recent media, Diagnose context, then Delete apart, in the danger tone.
- **This conversation** is a panel at the right edge, beside the transcript (over it when narrow), titled with the
  conversation: Files, Memory. It closes with its conversation. Nothing of it is in Settings.
- **Settings** is a dialog over the page, the conversation dimmed behind it: Esc, × and a click outside close it. At its
  left a list with icons: Models, Instructions, Limits, Features, Classes, Coding agents, Skills, MCP. All of it is the
  whole agent's. A change is saved as it is made (a text box when it is left) with a mark where it was made; there is
  no Save button for a page of fields. Phone width: the list, then the page, full screen.

## 5. The rest of the workspace agent's words

Set-up, Preferences, What my agent did, the approval sheets' notes, the empty page: by §2.

## 6. The workspace agent's start (D415)

Goal: from the click to a page one can type into and send from: **under 300 ms on a workspace that runs, under 1 s on
one whose xbind started a moment ago**, on 8 vCPU with cold caches. Never a compile in the path of the click. Measured
before and after, each phase by itself. The page never waits for the LLM connector: models come when they come.

## 7. The app

The same in the workspace agent's screens and AgTT's native view: one bar, one menu with icons, Approvals, no Pause, a
gauge for the context, short model names, no explaining footers.

## 8. Tasks

| Task | Branch | Files it owns |
|---|---|---|
| A start | `ux/start` | `internal/**`, `cmd/xbind`, `ws/loading*.js`, `boot.js`, `ws/store.js` boot only |
| B workspace agent's head and page | `ux/wshead` | `web/bx-agent-dock.js`, `ws/*.js`, `web/bx-agent-panels.js` (needs, approvals) |
| C AgTT's head and This conversation | `ux/head` | `agent.js` topTpl, `model/rules.js` topBar, `share.js`, `homes-ui.js`, `settings-files.js` |
| D AgTT's settings | `ux/settings` | the settings of `agent.js` (moved out), `classes.js`, `harness-catalog.js`, `mcp-direct.js`, `partition-ui.js` |
| E words of the panels, docs with pictures | `ux/words` | `web/agent-*-words.js`, set-up, Preferences, activity, `docs/` |
| F the app | `ux/ios` | `native/ios`, `native/*.js`, after B–D |
| G real models | `ux/real2` | `test/llm`, a gate for the model's requests |
| H what the audit found | `ux/faults` | a child's context limit, a cut turn's answers, gaps in a transcript |
| I the rest of the agent template | `ux/sweep` | its projects, automations, sandboxes, sign-ins |

## 9. Not now

`web/chat/*` keeps some `title=` tips and words of its own; the project settings (one long page) and the sign-in card
want a design; reasons the backend gives are shown as they come; a click in the first second after the shell loads
costs its modules' round trips to somebody far away (1.2 s at 40 ms).
