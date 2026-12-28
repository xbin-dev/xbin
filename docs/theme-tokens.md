# The `--bx-*` custom properties

<!-- Generated from web/theme.css by TestThemeTokensDoc (internal/docscheck/themetokens_test.go):
     edit the sheet, then UPDATE_DOCS=1 go test ./internal/docscheck -run TestThemeTokensDoc -->

Every custom property `/vendor/theme.css` defines — 168 of them — with its
values. The page is generated from the sheet (`web/theme.css` in the xbin
repo; `make check` fails when the two disagree), so a name that isn't in
the list below is not a token of the theme. What the tokens are for, how a
document opts in to Day, and the rules for using them:
[frontend-kit.md](/docs/frontend-kit.md) §Theme; how a tile should look:
[design.md](/docs/design.md).

- **Night** is the sheet's `:root`: every document that links the sheet,
  and an opted-in document (`<html data-bx-theme="auto">`) in dark. A
  `var()` fallback, where you write one, is this value as a literal —
  for a value written from other tokens, the literal in its note
  ([frontend-kit.md](/docs/frontend-kit.md) §Tokens).
- **Day** is an opted-in document in light: the person chose light, or chose
  nothing on a light system. Empty where Day doesn't set the token: it then
  keeps Night's value, or Night's formula over Day's values of the tokens it
  is written from.
- **Elsewhere** is what the sheet's other blocks set: *not opted in* is a
  document without `data-bx-theme="auto"`: the old names keep their values
  from before Base Two and the status colours follow them; *comfortable* is
  an opted-in document whose person chose comfortable density; *more
  contrast* is an opted-in document while the system asks for more contrast;
  *reduced motion* is any document while the system asks for reduced motion;
  *.bx-working.agent* is the rule `.bx-working.agent`.
- **Note** is the sheet's comment beside the token; for a value written
  from other tokens, the literal it computes to in Night.

## The list

| Token | Group | Night | Day | Elsewhere | Note |
|---|---|---|---|---|---|
| `--bx-bg` | surfaces | `#0B0C12` | `#E8E9EE` |  | the canvas (shell_bg) |
| `--bx-canvas-dot` | surfaces | `#1F2028` | `#CDD0D8` |  |  |
| `--bx-sidebar` | surfaces | `#111218` | `#F1F2F5` |  |  |
| `--bx-panel` | surfaces | `#1F2028` | `#FFFFFF` |  | windows, cards, bars: lifted one step (B2 Q4) |
| `--bx-panel-2` | surfaces | `#262730` | `#F7F8FA` |  | inset panels, inputs, toolbars |
| `--bx-hover` | surfaces | `color-mix(in srgb, var(--bx-muted) 8.3%, var(--bx-panel))` | `#EEF0F4` |  | #2A2B34: the panel, a step toward the muted text |
| `--bx-selection` | surfaces | `#262C5C` | `#DDE2FF` |  |  |
| `--bx-selection-text` | surfaces | `#E9EAF0` | `#0B0C12` |  |  |
| `--bx-border` | surfaces | `#33353F` | `#CDD0D8` | more contrast: `var(--bx-text)` |  |
| `--bx-border-strong` | surfaces | `#666A7E` | `#7E8194` | more contrast: `var(--bx-text)` | component borders: 3:1 on the canvas |
| `--bx-code-bg` | surfaces | `color-mix(in srgb, var(--bx-text) 5%, var(--bx-bg))` | `#FFFFFF` |  | #16171D: code panes, a well one step below the panel |
| `--bx-text` | text | `#E9EAF0` | `#0B0C12` |  |  |
| `--bx-muted` | text | `#A3A6B6` | `#4B4D5C` |  |  |
| `--bx-subtle` | text | `#8E91A2` | `#626576` |  | placeholders, tertiary text: 4.5:1 on hover |
| `--bx-accent` | the accent | `#8C9BFF` | `#1F3DFF` |  |  |
| `--bx-accent-hover` | the accent | `color-mix(in srgb, var(--bx-accent) 75%, #FFFFFF)` | `#1530D6` |  | #A9B4FF |
| `--bx-accent-ink` | the accent | `var(--bx-bg)` | `#FFFFFF` |  | #0B0C12: text on an accent fill, the page colour |
| `--bx-link` | the accent | `var(--bx-accent)` |  |  | #8C9BFF |
| `--bx-focus` | focus | `#3DD6F5` | `#0086A6` |  |  |
| `--bx-focus-gap` | focus | `#0B0C12` | `#FFFFFF` |  |  |
| `--bx-focus-width` | focus | `3px` |  |  |  |
| `--bx-focus-offset` | focus | `2px` |  |  |  |
| `--bx-focus-outline` | focus | `var(--bx-focus-width) solid var(--bx-focus)` |  |  |  |
| `--bx-focus-halo` | focus | `0 0 0 var(--bx-focus-offset) var(--bx-focus-gap)` |  |  |  |
| `--bx-ok` | status | `#A3CF5E` | `#436C0C` | not opted in: `var(--bx-green)` |  |
| `--bx-ok-bg` | status | `color-mix(in srgb, var(--bx-ok) 12%, var(--bx-panel))` | `#EEF5E1` |  | #2F352E |
| `--bx-warn` | status | `#F2994A` | `#9A4A06` | not opted in: `var(--bx-amber)` |  |
| `--bx-warn-bg` | status | `color-mix(in srgb, var(--bx-warn) 12%, var(--bx-panel))` | `#FBEEDF` |  | #382F2C |
| `--bx-danger` | status | `#FF7A7A` | `#C81E1E` | not opted in: `var(--bx-red)` |  |
| `--bx-danger-bg` | status | `color-mix(in srgb, var(--bx-danger) 12%, var(--bx-panel))` | `#FBE7E7` |  | #3A2B32 |
| `--bx-info` | status | `#A9B4C6` | `#3D4A5C` | not opted in: `var(--bx-muted)` |  |
| `--bx-info-bg` | status | `color-mix(in srgb, var(--bx-info) 12%, var(--bx-panel))` | `#ECEEF2` |  | #30323B |
| `--bx-danger-ink` | an act that destroys | `var(--bx-bg)` | `#FFFFFF` |  | #0B0C12 |
| `--bx-hazard-dark` | an act that destroys | `#1C0D10` | `#2B0B0E` |  |  |
| `--bx-hazard-ink` | an act that destroys | `#FF9A9A` | `#FFFFFF` |  |  |
| `--bx-green` | old names | `var(--bx-ok)` |  | not opted in: `#4CAF50` |  |
| `--bx-amber` | old names | `var(--bx-warn)` |  | not opted in: `#F2A71B` |  |
| `--bx-red` | old names | `var(--bx-danger)` |  | not opted in: `#EF5350` |  |
| `--bx-part` | the partition marker | `#3FB5A3` | `#1F8778` |  |  |
| `--bx-field-yellow` | the brand fields and the part tabs | `#FFD000` |  |  |  |
| `--bx-field-yellow-ink` | the brand fields and the part tabs | `#0B0C12` |  |  |  |
| `--bx-field-green` | the brand fields and the part tabs | `#00A86B` |  |  |  |
| `--bx-field-green-ink` | the brand fields and the part tabs | `#0B0C12` |  |  |  |
| `--bx-field-magenta` | the brand fields and the part tabs | `#DB0072` |  |  |  |
| `--bx-field-magenta-ink` | the brand fields and the part tabs | `#FFFFFF` |  |  |  |
| `--bx-field-cobalt` | the brand fields and the part tabs | `#3350FF` | `#1F3DFF` |  |  |
| `--bx-field-cobalt-ink` | the brand fields and the part tabs | `#FFFFFF` |  |  |  |
| `--bx-part-tab-shell` | the brand fields and the part tabs | `#3350FF` | `#1F3DFF` |  |  |
| `--bx-part-tab-terminal` | the brand fields and the part tabs | `#00A86B` |  |  |  |
| `--bx-part-tab-agent` | the brand fields and the part tabs | `#DB0072` |  |  |  |
| `--bx-part-tab-admin` | the brand fields and the part tabs | `#FFD000` |  |  |  |
| `--bx-part-tab-h` | the brand fields and the part tabs | `3px` |  |  |  |
| `--bx-elevated-bg` | the brand fields and the part tabs | `#FFD000` |  |  | view-as and every elevated mode |
| `--bx-elevated-ink` | the brand fields and the part tabs | `#0B0C12` |  |  |  |
| `--bx-titlebar` | window chrome | `color-mix(in srgb, var(--bx-panel) 66%, var(--bx-bg))` | `#F1F2F5` |  | #181921: a step under the window's body |
| `--bx-titlebar-active` | window chrome | `color-mix(in srgb, var(--bx-muted) 12.1%, var(--bx-panel))` | `#FFFFFF` |  | #2F3039: a step over it |
| `--bx-title-text` | window chrome | `var(--bx-text)` |  |  | #E9EAF0 |
| `--bx-title-text-inactive` | window chrome | `var(--bx-subtle)` |  |  | #8E91A2 |
| `--bx-window-border` | window chrome | `var(--bx-border-strong)` | `#CDD0D8` | more contrast: `var(--bx-text)` | #666A7E |
| `--bx-window-border-active` | window chrome | `#9396A4` | `#33353F` |  |  |
| `--bx-control-hover` | window chrome | `var(--bx-border)` | `#E8E9EE` | more contrast: `var(--bx-hover)` | #33353F |
| `--bx-close-hover` | window chrome | `var(--bx-danger)` |  |  | #FF7A7A |
| `--bx-close-hover-ink` | window chrome | `var(--bx-bg)` | `#FFFFFF` |  | #0B0C12 |
| `--bx-pane-bar` | the workspace's own big panes | `var(--bx-panel)` | `#F8F8FA` |  | #1F2028: the top bar |
| `--bx-pane-bar-to` | the workspace's own big panes | `color-mix(in srgb, var(--bx-text) 3.5%, var(--bx-panel))` | `#F5F6F8` | more contrast: `var(--bx-pane-bar)` | #26272F |
| `--bx-pane-side` | the workspace's own big panes | `color-mix(in srgb, var(--bx-text) 1%, var(--bx-sidebar))` | `#EDEEF2` |  | #13141A: the sidebar |
| `--bx-pane-side-to` | the workspace's own big panes | `color-mix(in srgb, var(--bx-text) 4.2%, var(--bx-sidebar))` | `#F4F5F7` | more contrast: `var(--bx-pane-side)` | #1A1B21 |
| `--bx-pane-side-item` | the workspace's own big panes | `#CBCDD8` | `#181921` | more contrast: `var(--bx-text)` | its rows that aren't open: a step under the text |
| `--bx-pane-side-quiet` | the workspace's own big panes | `#999BA5` | `#44464F` | more contrast: `var(--bx-muted)` | its controls, and what stands beside a name |
| `--bx-pane-nav` | the workspace's own big panes | `color-mix(in srgb, var(--bx-panel) 50%, var(--bx-bg))` | `#EDEEF2` |  | #15161D: a navigation or side panel beside its content |
| `--bx-pane-nav-to` | the workspace's own big panes | `color-mix(in srgb, var(--bx-panel) 76%, var(--bx-bg))` | `#F4F5F7` | more contrast: `var(--bx-pane-nav)` | #1A1B23 |
| `--bx-pane-menu` | the workspace's own big panes | `color-mix(in srgb, var(--bx-muted) 9.1%, var(--bx-panel))` | `#FFFFFF` |  | #2B2C35: a menu, a popover |
| `--bx-pane-menu-to` | the workspace's own big panes | `color-mix(in srgb, var(--bx-muted) 4.5%, var(--bx-panel))` | `#FAFAFB` | more contrast: `var(--bx-pane-menu)` | #25262E |
| `--bx-pane-menu-hover` | the workspace's own big panes | `color-mix(in srgb, var(--bx-muted) 17%, var(--bx-panel))` | `#E8E9EE` |  | #353740 |
| `--bx-pane-edge` | the workspace's own big panes | `color-mix(in srgb, var(--bx-muted) 12.5%, var(--bx-border))` | `#BABDC5` | more contrast: `var(--bx-text)` | #41434E: the line between two panes |
| `--bx-pane-run` | the workspace's own big panes | `240px` |  |  |  |
| `--bx-shadow` | shadows | `0 1px 2px rgba(0, 0, 0, 0.4)` | `0 1px 2px rgba(11, 12, 18, 0.08)` |  |  |
| `--bx-shadow-rest` | shadows | `0 10px 28px rgba(0, 0, 0, 0.4)` | `0 1px 0 rgba(11, 12, 18, 0.04), 0 8px 24px rgba(11, 12, 18, 0.1)` |  |  |
| `--bx-shadow-active` | shadows | `0 16px 40px rgba(0, 0, 0, 0.55)` | `0 1px 0 rgba(11, 12, 18, 0.06), 0 14px 36px rgba(11, 12, 18, 0.16)` |  |  |
| `--bx-shadow-pop` | shadows | `0 12px 32px rgba(0, 0, 0, 0.6)` | `0 1px 0 rgba(11, 12, 18, 0.06), 0 12px 32px rgba(11, 12, 18, 0.18)` |  |  |
| `--bx-scrim` | shadows | `rgba(0, 0, 0, 0.55)` | `rgba(11, 12, 18, 0.32)` |  |  |
| `--bx-radius` | shape | `2px` |  |  |  |
| `--bx-syn-keyword` | syntax highlighting | `#FF8CC8` | `#A3005A` |  |  |
| `--bx-syn-string` | syntax highlighting | `#7BE0B0` | `#00754A` |  |  |
| `--bx-syn-number` | syntax highlighting | `#FFD54A` | `#875C00` |  |  |
| `--bx-syn-comment` | syntax highlighting | `#9598A9` | `#626576` |  |  |
| `--bx-syn-function` | syntax highlighting | `#96A6FF` | `#2A3FD0` |  |  |
| `--bx-syn-type` | syntax highlighting | `#5CCBE3` | `#0B6A85` |  |  |
| `--bx-syn-attr` | syntax highlighting | `#F5B07A` | `#9A4A06` |  |  |
| `--bx-syn-builtin` | syntax highlighting | `#C6A8FF` | `#6A3DB8` |  |  |
| `--bx-syn-deletion` | syntax highlighting | `#FF8F8F` | `#B81C1C` |  |  |
| `--bx-syn-addition` | syntax highlighting | `#7BE0B0` | `#00754A` |  |  |
| `--bx-diff-add` | diffs | `#5EDBA5` | `#00754A` |  |  |
| `--bx-diff-add-bg` | diffs | `#1D302D` | `#E6F2ED` |  |  |
| `--bx-diff-del` | diffs | `#FF8F8F` | `#B81C1C` |  |  |
| `--bx-diff-del-bg` | diffs | `#342429` | `#FBEDED` |  |  |
| `--bx-diff-hunk` | diffs | `#5CCBE3` | `#0B6A85` |  |  |
| `--bx-diff-hunk-bg` | diffs | `#1C2830` | `#ECF4F6` |  |  |
| `--bx-diff-context` | diffs | `#A3A6B6` | `#4B4D5C` |  |  |
| `--bx-diff-context-bg` | diffs | `transparent` |  |  |  |
| `--bx-term-bg` | terminals | `#0B0C12` | `#FFFFFF` |  |  |
| `--bx-term-fg` | terminals | `#E6E7EE` | `#1C1D24` |  |  |
| `--bx-term-cursor` | terminals | `#8C9BFF` | `#1F3DFF` |  |  |
| `--bx-term-cursor-ink` | terminals | `#0B0C12` | `#FFFFFF` |  |  |
| `--bx-term-selection` | terminals | `#262C5C` | `#DDE2FF` |  |  |
| `--bx-term-black` | terminals | `#1C1D26` | `#1C1D24` |  |  |
| `--bx-term-red` | terminals | `#FF6B6B` | `#C81E1E` |  |  |
| `--bx-term-green` | terminals | `#4CD69B` | `#00794A` |  |  |
| `--bx-term-yellow` | terminals | `#FFD54A` | `#8A6100` |  |  |
| `--bx-term-blue` | terminals | `#6F86FF` | `#1F3DFF` |  |  |
| `--bx-term-magenta` | terminals | `#FF5FB0` | `#B0005C` |  |  |
| `--bx-term-cyan` | terminals | `#4FC3DC` | `#0E7490` |  |  |
| `--bx-term-white` | terminals | `#C9CBD6` | `#7A7D8C` |  |  |
| `--bx-term-bright-black` | terminals | `#5C5F70` | `#5A5D6C` |  |  |
| `--bx-term-bright-red` | terminals | `#FF8F8F` | `#E0352B` |  |  |
| `--bx-term-bright-green` | terminals | `#7BE6B6` | `#00965C` |  |  |
| `--bx-term-bright-yellow` | terminals | `#FFE27A` | `#A87800` |  |  |
| `--bx-term-bright-blue` | terminals | `#96A6FF` | `#4A63FF` |  |  |
| `--bx-term-bright-magenta` | terminals | `#FF8CC8` | `#D4007A` |  |  |
| `--bx-term-bright-cyan` | terminals | `#85DCEC` | `#0891B2` |  |  |
| `--bx-term-bright-white` | terminals | `#FFFFFF` | `#A6A9B8` |  |  |
| `--bx-sans` | type | `"Atkinson Hyperlegible Next", system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif` |  |  |  |
| `--bx-mono` | type | `"Atkinson Hyperlegible Mono", "JetBrains Mono Fit", ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace` |  |  |  |
| `--bx-display` | type | `"Atkinson Hyperlegible Next Display", "Atkinson Hyperlegible Next", system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif` |  |  |  |
| `--bx-emoji-font` | type | `"OpenMoji Black", sans-serif` |  |  | an emoji beside a name in the chrome (.emo, bx-emoji.js), drawn in the text's colour |
| `--bx-emoji-filter` | type | `none` |  |  | over it: for a colour font, to quieten it |
| `--bx-font` | type | `var(--bx-text-size)/var(--bx-text-line) var(--bx-sans)` |  |  |  |
| `--bx-font-micro` | type | `800 13px/14px var(--bx-sans)` |  |  |  |
| `--bx-font-meta` | type | `450 14px/16px var(--bx-sans)` |  |  |  |
| `--bx-font-ui` | type | `450 var(--bx-text-size)/var(--bx-text-line) var(--bx-sans)` |  |  |  |
| `--bx-font-body` | type | `450 15.5px/20px var(--bx-sans)` |  |  |  |
| `--bx-font-title` | type | `780 17.5px/22px var(--bx-sans)` |  |  |  |
| `--bx-font-heading` | type | `600 21px/26px var(--bx-display)` |  |  |  |
| `--bx-font-hero` | type | `800 33px/36px var(--bx-display)` |  |  |  |
| `--bx-font-code` | type | `500 var(--bx-term-size)/var(--bx-term-line) var(--bx-mono)` |  |  |  |
| `--bx-font-number` | type | `780 var(--bx-text-size)/var(--bx-text-line) var(--bx-sans)` |  |  |  |
| `--bx-tracking-ui` | type | `0.04em` |  |  | --bx-font, -ui, -title, -number |
| `--bx-tracking-micro` | type | `0.09em` |  |  | the caps' 0.06em and the labels' 0.03em |
| `--bx-tracking-meta` | type | `0.03em` |  |  |  |
| `--bx-tracking-body` | type | `0.005em` |  |  |  |
| `--bx-tracking-heading` | type | `0em` |  |  |  |
| `--bx-tracking-hero` | type | `-0.01em` |  |  |  |
| `--bx-tracking-code` | type | `-0.025em` |  |  | --bx-font-code and the mono face wherever it is set |
| `--bx-density` | density | `compact` |  | comfortable: `comfortable` |  |
| `--bx-row` | density | `28px` |  | comfortable: `32px` |  |
| `--bx-control-h` | density | `28px` |  | comfortable: `32px` |  |
| `--bx-pad` | density | `12px` |  | comfortable: `16px` |  |
| `--bx-grid` | density | `4px` |  |  |  |
| `--bx-text-size` | density | `14.5px` |  | comfortable: `15.5px` |  |
| `--bx-text-line` | density | `18px` |  | comfortable: `20px` |  |
| `--bx-term-size` | density | `13px` |  | comfortable: `14px` |  |
| `--bx-term-line` | density | `18px` |  | comfortable: `20px` |  |
| `--bx-mono-size` | density | `13px` |  | comfortable: `14px` | mono beside UI text: ids, paths, times |
| `--bx-titlebar-h` | layout sizes | `28px` |  |  |  |
| `--bx-topbar-h` | layout sizes | `40px` |  |  |  |
| `--bx-statusbar-h` | layout sizes | `24px` |  |  |  |
| `--bx-sidebar-w` | layout sizes | `248px` |  |  |  |
| `--bx-rail-w` | layout sizes | `48px` |  |  |  |
| `--bx-dock-w` | layout sizes | `400px` |  |  |  |
| `--bx-elevated-h` | layout sizes | `28px` |  |  |  |
| `--bx-ease-out` | motion | `cubic-bezier(0.16, 1, 0.3, 1)` |  |  |  |
| `--bx-ease-in-out` | motion | `cubic-bezier(0.65, 0, 0.35, 1)` |  |  |  |
| `--bx-dur-instant` | motion | `80ms` |  | reduced motion: `0ms` |  |
| `--bx-dur-ui` | motion | `120ms` |  | reduced motion: `0ms` |  |
| `--bx-dur-panel` | motion | `200ms` |  | reduced motion: `0ms` |  |
| `--bx-dur-window` | motion | `240ms` |  | reduced motion: `0ms` |  |
| `--bx-scheme` | which theme is in force | `dark` | `light` |  |  |
| `--bx-live` |  |  |  | `.bx-working.agent`: `var(--bx-part-tab-agent, #DB0072)` |  |

## The groups

In the sheet's order, each as its comment in the sheet says it:

- surfaces, back to front
- text
- the accent: actions, selection and prose links only (B2 Q6)
- focus: a 3px cyan ring, 2px outside, over a 2px gap in the page colour
- status: always with an icon and a word; the tints are backgrounds, 12% of
  the colour over the panel
- an act that destroys (D353: the workspace agent's line that deletes or
  disables a tile): text on a danger fill, and the hazard band around its
  approval — stripes of the danger colour and a dark one, the word DANGER
  on the dark
- old names: in an opted-in document they are ok, warn and danger (a
  document that didn't opt in keeps their old values: the next block)
- the partition marker (the yours/shared/global mark), not a part colour
- the brand fields and the part tabs: the same in both themes, except that
  cobalt lifts in Night
- window chrome (product-ui 3): windows get a border_strong edge (B2 Q4);
  the bars are steps of the panel, so a document's own panel carries them
- the workspace's own big panes (D400): each a shade of its own, and a soft
  gradient from its first colour (the top) to its -to; the tall ones reach
  it after the run, not at the pane's end. For workspace chrome only: a
  tile's surfaces stay flat (docs/design.md rule 8)
- shadows: a card, a window at rest, the active window, a pop-over
- shape: 2px everywhere, no pills
- syntax highlighting (a tool palette: 4.5:1 on the code well, the selection
  and the diff tints)
- diffs: line text and line tints
- terminals (product-ui 7): fg, bg, cursor, selection and the ANSI 16
- type (D305): Atkinson Hyperlegible Next for text and headings, Atkinson
  Hyperlegible Mono for code and terminals. Nothing is under 13px: 13px caps
  for micro labels, 14px for timestamps and meta, 14.5px for UI text; the
  lines and rows are what they were. A role is a font AND a tracking: the
  font shorthand carries no letter-spacing, and an em of letter-spacing is
  fixed where it is declared (a child of another size, or in the mono face,
  inherits the pixels, not the em), so a rule that sets a role's font sets
  that role's tracking beside it (make theme-check holds this). The weights
  are the families' cuts (the @font-face rules above): 400 and 600 written
  in a rule draw the same 450 and 780.
- density: compact is the default (B2 Q10)
- layout sizes (product-ui 2)
- motion: confirm state changes, nothing else
- which theme is in force, for code that paints (xterm, canvases)
