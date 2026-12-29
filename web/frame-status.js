/**
 * frame-status.js — the tile window's status bar (D202): what the session
 * in view runs with, along the bottom of the window. `f` is the BxFrame;
 * this reads its state and calls its handlers.
 *
 * The session in view is the frame's active session (f._active): the one
 * whose tab was last chosen or focused. For it the bar holds the pickers
 * that used to fill the title bar — the network scope, the tile API or its
 * target (frame-deploy.js targetSelect), the VM toggle (D89) and, on a GPU
 * host, the GPU — each a restart of that session when changed (it asks
 * first; a declined change snaps the picker back). Then the tile's own
 * controls: the live reload chip and Reload now (frame-deploy.js
 * barDeploy), a base update when the tile's terminal layer is on an older
 * base, and the reset. An ended or read-only (past) session has no
 * sandbox: the tile's controls only. With no session, no pickers at all.
 *
 * A narrow window (under 640 px, and the phone's sheet) folds the session's
 * pickers into one chip whose menu holds the same choices, and so does a
 * wider one whose full bar doesn't fit (folded, fitStatus); the live reload
 * chip stays on the bar in its compact form, so its state never hides.
 * The classes stay those the pickers had on the title bar (select.scope,
 * button.vm, button.upgrade, …).
 */
import { html, css, nothing, live } from 'lit';
import '/vendor/bx-icons.js';
import { rememberVM, providerName } from '/vendor/frame-launcher.js';
import { barDeploy, titleChip, targetSelect, targetChoices } from '/vendor/frame-deploy.js';
import { encryptionWords } from '/vendor/agent-signins.js';
import { homeChip } from '/vendor/frame-home.js';
import { importChip, importHidesLive } from '/vendor/frame-import.js';
import { holdChip } from '/vendor/frame-hold.js';
import '/vendor/bx-session-tiles.js';
import { isSeveral, setName, setShort } from '/vendor/several.js';
import { tileWindow, restartShell, addTilesTo } from '/vendor/frame-several.js';

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };

// a session's tab label (the tab strips say the same)
export const sessionLabel = (s) => (s.kind === 'agent' ? s.name || s.provider || 'Agent' : s.name || 'Bash');
/**
 * labelOf(f, s): that, as the window knows it: without a name of its own a session on several tiles is called by them
 * ("orders and 5 more"), an agent's by its coding agent's name ("xbin Agent"), never its id.
 */
export const labelOf = (f, s) => s.name || (isSeveral(s) ? setName(s.tiles) : s.kind === 'agent' && s.provider ? providerName(f, s.provider) : sessionLabel(s));

// a name this short ("Bash", "left", "Claude Code") is never cut on the
// bar: the pickers give way first; a longer one (an agent's title) may
// shrink, to 8 characters at least, its whole name in the tooltip
const SHORT_NAME = 14;

const restartsOf = (f) => `switching restarts the ${f._isAgent ? 'agent (its conversation resumes)' : 'terminal'}`;

// a label starts with a capital; the scopes' own words (xbind's) are lower-case
const cap = (s) => String(s || '').replace(/^[a-z]/, (c) => c.toUpperCase());

// the network scopes the session may pick (a VM can't share the host network)
function scopesOf(cur) {
  return (cur?.scopes ?? [{ id: 'internet', label: 'internet' }, { id: 'host', label: 'host net' }, { id: 'none', label: 'offline' }])
    .filter((s) => !(cur?.vm && s.id === 'host'));
}

// folded(f): the bar's short form — the session's pickers in one chip, the
// home's and the encryption's short words — in a narrow window (under 640 px,
// the phone's sheet), and in a wider one whose full bar didn't fit: fitStatus
// measures it after a render and keeps the window's width then (f._barFold);
// bx-frame tries the full form again once the window is wider, or another
// session is in view. The fold is the bar's only: the window's panes, tool
// strip and side panel go by f._narrow.
export const folded = (f) => f._narrow || !!f._barFold;
export function fitStatus(f) {
  if (folded(f)) return;
  const bar = f.renderRoot?.querySelector('.status');
  if (bar && bar.scrollWidth > bar.clientWidth + 1) f._barFold = f._popEl?.offsetWidth || 1;
}

// statusBar(f): the bar.
export function statusBar(f) {
  const cur = f._sessions[f._active];
  const live = cur && !cur.ended && !cur.history;
  const whole = !cur ? '' : labelOf(f, cur), name = cur && !cur.name && isSeveral(cur) ? setShort(cur.tiles) : whole; // (its tab says it whole)
  const fold = folded(f);
  return html`<div class="status" role="toolbar" aria-label="session settings">
    ${cur ? html`<span class=${`who${name.length > SHORT_NAME ? ' long' : ''}`} title=${`${whole}: ${cur.ended ? 'this session has ended' : 'the session in view, these settings are its'}`}>
        <bx-icon name=${cur.kind === 'agent' ? 'agent' : 'terminal'}></bx-icon><span class="lbl">${name}</span>${cur.ended ? html`<span class="ended">ended</span>` : nothing}</span>`
      : html`<span class="who none">no session</span>`}
    ${live && cur.kind !== 'agent' ? shellTiles(f, cur) : nothing}${live ? homeChip(f, cur) : nothing}${live ? encChip(f, cur) : nothing}
    ${fold
      ? html`${importHidesLive(f) ? nothing : titleChip(f)}<span class="grow"></span>${live ? html`<button class="fold" title="this session's network, tile API, VM and GPU"
          aria-label="session settings" @click=${(e) => openFolded(f, e)}><bx-icon name="settings"></bx-icon><span class="lbl bx-facts">${summary(f, cur).map((p) => html`<span>${p}</span>`)}</span><bx-icon name="chevron-down"></bx-icon></button>` : nothing}${layerButtons(f, true)}`
      : html`${live ? pickers(f, cur) : nothing}<span class="grow"></span>${layerButtons(f, false)}`}
  </div>`;
}

// A shell's tiles, where it has several: the chip and its list (an agent's are in its own head, agent-tiles.js) — there
// for a shell on one tile too, unseen, for its Add tiles.
const shellTiles = (f, cur) => html`<bx-session-tiles cwd=${f.src} .tiles=${cur.tiles || null} .session=${cur.id || ''}
  @bx-session-tiles=${(e) => restartShell(f, cur, e.detail)} @bx-session-tile-open=${(e) => tileWindow(f, e.detail.tile)}></bx-session-tiles>`;

// The session's home (D255): "home: yours" — a link to what that means,
// or on a tile the person trusts a button to change it — or "home: fresh
// here" on a tile they haven't trusted: nothing of their home is visible
// there. The chip opens the change (frame-home.js aboutHome). Fixed when
// the session started.
export { aboutHome } from '/vendor/frame-home.js';

// How the session's home is kept on the host's disk (D254): "encrypted",
// or "not encrypted yet" with why in its tooltip — an element of its own
// beside the home chip, never joined to its words. Fixed when the session
// started; absent where the row says nothing about it.
function encChip(f, cur) {
  const w = encryptionWords(cur.home);
  if (!w.text) return nothing;
  return html`<a class=${'home-enc' + (w.tone ? ' ' + w.tone : '')} data-encryption=${cur.home.encryption} href=${ENC_DOCS} target="_blank" rel="noopener" title=${w.tip}
      aria-label=${'home: ' + w.text}><bx-icon name=${w.icon}></bx-icon>${folded(f) ? nothing : html`<span class="lbl">${w.text}</span>`}</a>`;
}
const ENC_DOCS = '/docs/isolation.md#your-home-and-what-the-host-sees';

// The pickers mark their choice on the OPTIONS (live .selected): a select's
// .value is committed before its options exist when the select is new.
function pickers(f, cur) {
  const scopes = scopesOf(cur);
  const now = scopes.find((s) => s.id === (cur.net || scopes[0].id)) ?? scopes[0];
  const api = cur.api === false ? 'off' : 'on';
  const gpu = cur.gpu || 'none';
  const restarts = restartsOf(f);
  return html`
    <select class="scope net" aria-label="network scope"
            title=${`network scope (${restarts})` + (now?.desc ? '\n' + now.desc : '')}
            @change=${async (e) => { if (!(await f._setNet(f._active, e.target.value))) e.target.value = now.id; }}>
      ${scopes.map((s) => html`<option value=${s.id} title=${s.desc ?? ''} .selected=${live(s.id === now.id)}>${cap(s.label)}</option>`)}
    </select>
    ${targetSelect(f, restarts) || html`<select class="scope" aria-label="tile API" title=${`live tile API access — off = the ${f._isAgent ? 'agent' : 'shell'} can read/edit code but every API call is unauthorized (${restarts})`}
            @change=${async (e) => { if (!(await f._setApi(f._active, e.target.value))) e.target.value = api; }}>
      <option value="on" .selected=${live(api === 'on')}>Tile API</option>
      <option value="off" .selected=${live(api === 'off')}>No API</option>
    </select>`}
    ${vmToggle(f, cur, restarts)}
    ${f._gpus.length && !cur.vm ? html`
      <select class="scope" aria-label="GPU" title=${`GPU (${restarts})`}
              @change=${async (e) => { if (!(await f._setGpu(f._active, e.target.value))) e.target.value = gpu; }}>
        <option value="none" .selected=${live(gpu === 'none')}>No GPU</option>
        ${f._gpus.map((g) => html`<option value=${g.index} .selected=${live(String(gpu) === String(g.index))}>GPU ${g.index}</option>`)}
        ${f._gpus.length > 1 ? html`<option value="all" .selected=${live(gpu === 'all')}>All GPUs</option>` : nothing}
      </select>` : nothing}`;
}

// The VM toggle (D89): the session restarts as a Firecracker microVM — root
// in its own kernel, the same files and network scope. Disabled with the
// reason when this host or the workspace policy can't run one; a switch
// that went through is also the tile's choice for new sessions.
function vmTip(f, cur, restarts) {
  const st = f._vmStatus, who = f._isAgent ? 'agent' : 'shell';
  const size = (st.memMiB ? ` (${st.memMiB} MiB, ${st.vcpus} vCPU)` : '') + (st.emulated ? ' — emulated: this host has no KVM, so it runs several times slower' : '');
  return cur.vm ? `VM sandbox: this ${who} is root in its own kernel${size} — click to leave the VM (${restarts})`
    : st.available ? `run this ${who} in a VM sandbox: root in its own kernel${size}, the same files and network (${restarts})`
      : `VM sandbox unavailable: ${st.reason}`;
}
async function switchVM(f, cur) {
  const on = !!cur.vm, patch = { vm: !on };
  if (!on && cur.net === 'host') patch.net = null; // back to the tile's default scope
  if (await f._respawn(f._active, patch, on ? 'outside the VM' : 'in a VM sandbox')) rememberVM(f, !on);
}
function vmToggle(f, cur, restarts) {
  if (!f._vmStatus) return nothing;
  const on = !!cur.vm, tip = vmTip(f, cur, restarts);
  return html`<button class=${'vm' + (on ? ' on' : '')} ?disabled=${!on && !f._vmStatus.available} title=${tip} aria-label=${tip} aria-pressed=${String(on)}
      @click=${() => switchVM(f, cur)}><bx-icon name="vm"></bx-icon>VM</button>`;
}

// The tile's persistent terminal layer, shared by its shells and agents:
// rebuild it on a newer base image (offered when it is outdated), or reset
// it. The import's chip (D290), the hold's (D344: saves wait for a coding
// agent's turn to end; Reload now) and the live reload controls come first;
// an imported tile with no editable deployment has no live reload to show.
function layerButtons(f, narrow) {
  const cur = f._sessions[f._active];
  return html`${importChip(f)}${holdChip(f)}${importHidesLive(f) ? nothing : barDeploy(f)}
    ${cur?.baseOutdated || f._envOld ? html`
      <button class="upgrade" title="a newer base image is installed — rebuild this tile's terminals on it (installed packages are wiped; your files & $HOME are kept)"
              aria-label="base update" @click=${() => f._resetEnv(true)}><bx-icon name="upload"></bx-icon>${narrow ? nothing : html`<span class="lbl">Base update</span>`}</button>` : nothing}
    <button class="ib" title="reset this component's sandbox (wipe installed packages)" aria-label="reset the sandbox"
            @click=${() => f._resetEnv(false)}><bx-icon name="refresh"></bx-icon></button>`;
}

// ---- the folded pickers (a narrow window) ----

// summary(f, cur) → the folded pickers' facts, a span each: the network, the
// tile API, the VM.
function summary(f, cur) {
  const net = scopesOf(cur).find((s) => s.id === (cur.net || scopesOf(cur)[0].id));
  const parts = [net?.label || cur.net || 'internet', cur.api === false ? 'no API' : cur.deployment ? `API: ${cur.deployment}` : 'API'];
  if (cur.vm) parts.push('VM');
  return parts;
}

// sandboxItems(f): the same choices as <bx-menu> items, for the session in view.
export function sandboxItems(f) {
  const cur = f._sessions[f._active];
  if (!cur || cur.ended || cur.history) return [];
  const i = f._active, scopes = scopesOf(cur), net = cur.net || scopes[0]?.id;
  const items = [{ label: 'Network', icon: 'network', hint: scopes.find((s) => s.id === net)?.label || '',
    items: scopes.map((s) => ({ label: cap(s.label), title: s.desc || '', checked: s.id === net, action: () => f._setNet(i, s.id) })) }];
  const t = targetChoices(f), api = cur.api === false ? 'off' : 'on';
  items.push(t
    ? { label: 'Tile API', icon: 'plug', hint: t.options.find((o) => o.value === t.value)?.label || '', items: t.options.map((o) => ({ label: o.label, checked: o.value === t.value, action: () => f._setApi(i, o.value) })) }
    : { label: 'Tile API', icon: 'plug', hint: api === 'on' ? 'on' : 'off', items: [
      { label: 'Tile API', checked: api === 'on', action: () => f._setApi(i, 'on') },
      { label: 'No API', checked: api === 'off', action: () => f._setApi(i, 'off') }] });
  if (f._vmStatus) items.push({ label: cur.vm ? 'Leave the VM' : 'Run in a VM sandbox', icon: 'vm', checked: !!cur.vm, title: vmTip(f, cur, restartsOf(f)),
    disabled: !cur.vm && !f._vmStatus.available, hint: !cur.vm && !f._vmStatus.available ? 'unavailable' : '', action: () => switchVM(f, cur) });
  if (f._gpus.length && !cur.vm) {
    const gpu = String(cur.gpu || 'none');
    items.push({ label: 'GPU', icon: 'cpu', hint: gpu === 'none' ? 'none' : gpu, items: [
      { label: 'No GPU', checked: gpu === 'none', action: () => f._setGpu(i, 'none') },
      ...f._gpus.map((g) => ({ label: `GPU ${g.index}`, checked: gpu === String(g.index), action: () => f._setGpu(i, String(g.index)) })),
      ...(f._gpus.length > 1 ? [{ label: 'All GPUs', checked: gpu === 'all', action: () => f._setGpu(i, 'all') }] : [])] });
  }
  items.push({ label: 'Add tiles…', icon: 'grid', action: () => addTilesTo(f, i) });
  return items;
}
function openFolded(f, e) {
  f._menu = { items: sandboxItems(f), anchor: e.currentTarget.getBoundingClientRect(), sheet: SHEET.matches };
}

// The bar's styles (adopted by bx-frame), the pickers' among them.
export const statusCss = css`
  .status {
    display: flex; align-items: center; gap: 4px; flex: none; box-sizing: border-box;
    height: var(--bx-titlebar-h, 28px); padding: 0 14px 0 8px; min-width: 0; overflow: hidden; white-space: nowrap;
    color: var(--bx-muted, #A3A6B6); background: var(--bx-titlebar, #181921);
    border-top: 1px solid var(--bx-pane-edge, #41434E);
    font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);
  }
  /* what gives way when the bar is full, first to last: the network and the
     target's long labels (their menus and tooltips have them whole), the
     live reload chip's words (its tooltip says its state), a long session
     name down to 8 characters; never a short name, the home, the tile API,
     the VM, the GPU or the buttons at the end */
  .status .who { display: inline-flex; align-items: center; gap: 6px; flex: none; margin-right: 6px; color: var(--bx-text, #E9EAF0); }
  .status .who .lbl { overflow: hidden; text-overflow: ellipsis; max-width: 18ch; }
  /* (a floor in the item's own terms: the bar's nowrap makes its words' min-content all of them) */
  .status .who.long { flex: 0 1 auto; min-width: calc(22px + 8ch); }
  .status .who.none { color: var(--bx-muted, #A3A6B6); }
  .status .who .ended { color: var(--bx-muted, #A3A6B6); }
  .status .grow { flex: 1; min-width: 0; }
  .status button {
    display: inline-flex; align-items: center; justify-content: center; gap: 4px; flex: none; box-sizing: border-box;
    height: 24px; min-width: 24px; padding: 0 6px; cursor: pointer; white-space: nowrap;
    border: 0; border-radius: var(--bx-radius, 2px); background: transparent; color: var(--bx-muted, #A3A6B6);
  }
  .status button.ib { width: 28px; padding: 0; }
  .status button:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .status button.on { color: var(--bx-selection-text, #E9EAF0); background: var(--bx-selection, #262C5C); }
  .status button:disabled { opacity: 0.45; cursor: default; background: transparent; }
  .status button.fold { min-width: 48px; flex: 0 1 auto; border: 1px solid var(--bx-border, #33353F); } /* its two glyphs at least: with more, the buttons at the end left the smallest window, under its corner */
  .status button.fold .lbl { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .status button.upgrade, .status button.offer {
    height: 22px; padding: 0 8px; font-weight: 600;
    color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF);
  }
  .status button.upgrade:hover, .status button.offer:hover { color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent-hover, #A9B4FF); }
  .status button.lr, .status button.dentry { color: var(--bx-text, #E9EAF0); }
  .status button.lr.compact { max-width: 12ch; overflow: hidden; text-overflow: ellipsis; }
  .status button.lr:not(.compact) { flex: 0 1 auto; min-width: calc(32px + 6ch); } /* its glyph and 6 characters at least */
  .status button.lr:not(.compact) .w { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .status button:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
  /* an imported tile's chip (D290): its glyph, its words, the version in the code face; a state in its status colour */
  .status button.imp { color: var(--bx-text, #E9EAF0); min-width: 0; flex: 0 1 auto; }
  .status button.imp .lbl { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .status button.imp .ver { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); color: var(--bx-muted, #A3A6B6); }
  .status button.imp bx-icon { color: var(--bx-muted, #A3A6B6); }
  .status button.imp.info bx-icon { color: var(--bx-info, #A9B4C6); }
  .status button.imp.warn bx-icon { color: var(--bx-warn, #F2994A); }
  .status button.imp.danger bx-icon { color: var(--bx-danger, #FF7A7A); }
  /* the hold (D344): saves wait for a coding agent's turn to end — its glyph, its words, the count; Reload now beside it */
  /* never cut: its words are its state; the folded pickers' chip and the network picker give way instead */
  .status .hold { display: inline-flex; align-items: center; gap: 4px; flex: none; height: 24px; padding: 0 6px; color: var(--bx-text, #E9EAF0); }
  .status .hold bx-icon { color: var(--bx-muted, #A3A6B6); }
  .status .hold .n { color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; }
  .status .hold.bad bx-icon { color: var(--bx-danger, #FF7A7A); }
  /* the session's home (D255): a quiet link when it is the person's own; a chip to change it on a fresh home or a trusted tile */
  .status a.home {
    display: inline-flex; align-items: center; gap: 4px; flex: none; height: 24px; padding: 0 6px;
    color: var(--bx-muted, #A3A6B6); text-decoration: none; border-radius: var(--bx-radius, 2px);
  }
  .status a.home:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .status a.home.warn { color: var(--bx-warn, #F2994A); }
  .status button.home { color: var(--bx-text, #E9EAF0); border: 1px solid var(--bx-border, #33353F); }
  /* how the home is kept on the host's disk (D254): its own element beside the home chip */
  .status a.home-enc {
    display: inline-flex; align-items: center; gap: 4px; flex: none; height: 24px; padding: 0 6px;
    color: var(--bx-muted, #A3A6B6); text-decoration: none; border-radius: var(--bx-radius, 2px);
  }
  .status a.home-enc:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .status a.home-enc.warn { color: var(--bx-warn, #F2994A); }
  select.scope {
    flex: none; box-sizing: border-box; height: 22px; padding: 0 4px; cursor: pointer; min-width: 9ch;
    color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028);
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
    /* the org scope's label names the sets ("org network (devs-net + …)"): capped, the tooltip has it all */
    max-width: 24ch; text-overflow: ellipsis;
  }
  select.scope.net, select.scope.target { flex: 0 4 auto; }
  select.scope:focus-visible { outline-offset: 0; box-shadow: none; }
  /* the bar's right 14 px stay clear for the window's resize corner (win-resize.js), which phones don't have */
  @media (max-width: 820px) { .status { padding-right: 2px; } }
`;
