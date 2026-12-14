/**
 * minis.js — the working parts' small pictures (D278): one 48px glyph per
 * area, in bx-icons.js's language at three times its size — squares,
 * rectangles and 45° lines, a 1.5px stroke on .25/.75 so it lands on whole
 * device pixels at 2x, square caps, mitred joins — in the muted text
 * colour, with the accent on one thing each: what the area is about (the
 * approval, the token that travels, the knob that turns).
 *
 * At rest each is a still glyph: its last frame. It moves only while its
 * note is under the pointer or has the keyboard's focus — once, from its
 * first frame back to that still, never looping — and once when its note
 * opens (on touch, opening is the tap). Under reduced motion, never.
 */
import { svg, css } from '/vendor/lit-all.min.js';

// The parts' classes: s a stroke, as an accent stroke, f a fill, a an accent
// fill, dash a dashed stroke. What moves says how (k-…), when (--d) and from
// where (--dx/--dy): its CSS is MINI_CSS below.
export const MINI = {
  // the workspace agent: a message, its request approved, a tile that fills in
  agent: svg`<rect class="s" x="4.75" y="6.75" width="16.5" height="34.5"/>
    <path class="s k-draw" pathLength="1" d="M8.75 12.75h8.5"/>
    <path class="s k-draw" pathLength="1" style="--d:.2s" d="M8.75 17.75h6"/>
    <rect class="s k-pop" style="--d:.45s" x="8.75" y="24.75" width="8.5" height="8.5"/>
    <path class="as k-draw" pathLength="1" style="--d:.75s" d="M10.75 29.25l1.75 1.75 3-3.5"/>
    <path class="s k-draw" pathLength="1" style="--d:1s" d="M21.25 28.75h5.5"/>
    <rect class="s k-pop" style="--d:1.1s" x="26.75" y="10.75" width="16.5" height="30.5"/>
    <rect class="f k-grow" style="--d:1.35s" x="30.25" y="30.25" width="2.5" height="7"/>
    <rect class="f k-grow" style="--d:1.45s" x="33.75" y="26.25" width="2.5" height="11"/>
    <rect class="f k-grow" style="--d:1.55s" x="37.25" y="22.25" width="2.5" height="15"/>`,
  // the mental model: the workspace, its shell's bar, two tiles in it and the binding between them
  model: svg`<rect class="s" x="4.75" y="8.75" width="38.5" height="32.5"/>
    <path class="s" d="M4.75 14.75h38.5"/>
    <rect class="s k-pop" style="--d:.1s" x="9.75" y="19.75" width="12.5" height="16.5"/>
    <path class="s" d="M9.75 24.25h12.5"/>
    <rect class="s k-pop" style="--d:.35s" x="30.75" y="22.75" width="8.5" height="10.5"/>
    <path class="s k-draw" pathLength="1" style="--d:.6s" d="M22.25 28h8.5"/>
    <rect class="a k-pop" style="--d:.9s" x="24.5" y="26" width="4" height="4"/>`,
  // building: a tile's window, a prompt, what is typed and what it printed
  building: svg`<rect class="s" x="5.75" y="8.75" width="36.5" height="30.5"/>
    <path class="s" d="M5.75 14.75h36.5"/>
    <path class="s" d="M10.75 20.25l3 3-3 3"/>
    <path class="s k-draw" pathLength="1" d="M16.75 26.25h8.5"/>
    <rect class="a k-move" style="--dx:-9px" x="26.75" y="22.75" width="3" height="5"/>
    <path class="s k-draw" pathLength="1" style="--d:.6s" d="M10.75 32.25h14.5"/>`,
  // api glue: three tiles, one switchboard; a call goes through it
  glue: svg`<rect class="s" x="19.75" y="19.75" width="8.5" height="8.5"/>
    <rect class="s" x="3.75" y="3.75" width="10.5" height="10.5"/>
    <rect class="s" x="33.75" y="3.75" width="10.5" height="10.5"/>
    <rect class="s" x="18.75" y="35.75" width="10.5" height="8.5"/>
    <path class="s" d="M14.25 14.25l5.5 5.5M33.75 14.25l-5.5 5.5M24 28.25v7.5"/>
    <rect class="a k-glue" x="22.25" y="38.25" width="3.5" height="3.5"/>`,
  // light & dark: one page, its shade moves with the switch
  theme: svg`<rect class="s" x="8.75" y="6.75" width="30.5" height="26.5"/>
    <rect class="f k-move" style="--dx:-15.25px;opacity:.35" x="24" y="6.75" width="15.25" height="26.5"/>
    <path class="s" d="M16.75 40.75h14.5"/>
    <rect class="a k-move" style="--dx:-11px" x="27.25" y="38.75" width="4" height="4"/>`,
  // auth & identity: a call reaches xbind, is stamped with who made it, goes on
  auth: svg`<rect class="s" x="3.75" y="16.75" width="11.5" height="14.5"/>
    <path class="s" d="M6.75 20.75h5.5"/>
    <path class="s" d="M24 8.75v30.5"/>
    <rect class="s" x="32.75" y="16.75" width="11.5" height="14.5"/>
    <path class="s k-draw" pathLength="1" d="M15.25 24h8.75"/>
    <rect class="a k-pop" style="--d:.45s" x="22" y="22" width="4" height="4"/>
    <path class="s k-draw" pathLength="1" style="--d:.7s" d="M24 24h8.75"/>`,
  // roles & grants: a request waits, a person approves, the wire is real
  rbac: svg`<rect class="s" x="3.75" y="24.75" width="11.5" height="11.5"/>
    <rect class="s" x="32.75" y="20.75" width="11.5" height="19.5"/>
    <path class="s" d="M35.75 25.75h5.5M35.75 30.25h5.5M35.75 34.75h3.5"/>
    <path class="s dash" d="M15.25 30.25h17.5"/>
    <rect class="s" x="20.75" y="4.75" width="6.5" height="6.5"/>
    <path class="s" d="M18.75 17.25v-2.5h10.5v2.5"/>
    <path class="as k-draw" pathLength="1" style="--d:.3s" d="M31.25 9.25l2 2 4-4.5"/>
    <path class="s k-draw" pathLength="1" style="--d:.8s" d="M15.25 30.25h17.5"/>`,
  // vault: a secret leaves the vault for its own tile only
  vault: svg`<rect class="s" x="4.75" y="10.75" width="20.5" height="26.5"/>
    <rect class="s" x="12.75" y="19.75" width="4.5" height="4.5"/>
    <path class="s" d="M15 24.25v4.5"/>
    <rect class="s" x="32.75" y="14.75" width="10.5" height="18.5"/>
    <rect class="a k-move" style="--dx:-21px;--d:.1s" x="36" y="22" width="4" height="4"/>`,
  // data storage: a tile's write lands in one of its resources
  storage: svg`<rect class="s" x="3.75" y="14.75" width="12.5" height="18.5"/>
    <rect class="s" x="27.75" y="6.75" width="16.5" height="8.5"/>
    <rect class="s" x="27.75" y="19.75" width="16.5" height="8.5"/>
    <rect class="s" x="27.75" y="32.75" width="16.5" height="8.5"/>
    <path class="s" d="M16.25 24h11.5"/>
    <rect class="f k-growx" style="--d:.6s;opacity:.35" x="27.75" y="19.75" width="9" height="8.5"/>
    <rect class="a k-move" style="--dx:-16px" x="30.75" y="22" width="4" height="4"/>`,
  // events & time: something changed, along the bus; and the clock that turns
  events: svg`<path class="s" d="M3.75 12.75h40.5"/>
    <path class="s" d="M12.75 9.75v6M24 9.75v6M35.25 9.75v6"/>
    <rect class="a k-move" style="--dx:-33px" x="38.25" y="10.75" width="4" height="4"/>
    <rect class="s" x="16.75" y="24.75" width="14.5" height="14.5"/>
    <path class="s k-turn" style="--d:.3s" d="M24 32h5"/>`,
  // backend lifecycle: the next process takes the traffic, the last one goes
  lifecycle: svg`<rect class="s" x="19.75" y="3.75" width="8.5" height="8.5"/>
    <rect class="s k-old" x="5.75" y="26.75" width="14.5" height="14.5"/>
    <g class="k-move" style="--dx:10px"><rect class="s" x="27.75" y="26.75" width="14.5" height="14.5"/></g>
    <path class="s k-draw" pathLength="1" style="--d:.5s" d="M24 12.25v7.5h11v7"/>
    <rect class="a k-pop" style="--d:.85s" x="33" y="32" width="4" height="4"/>`,
  // isolation: a tile in its sandbox reaches for the outside and stops at the edge
  isolation: svg`<rect class="s dash" x="6.75" y="6.75" width="28.5" height="34.5"/>
    <rect class="s" x="13.75" y="16.75" width="14.5" height="14.5"/>
    <path class="s k-draw" pathLength="1" d="M28.25 24h6"/>
    <path class="as k-pop" style="--d:.45s" d="M35.25 19v10"/>
    <rect class="s" x="39.75" y="20.75" width="4.5" height="6.5" style="opacity:.45"/>`,
  // interfaces: a slot on a tile, and the provider bound into it
  interfaces: svg`<rect class="s" x="3.75" y="12.75" width="18.5" height="22.5"/>
    <path class="s" d="M22.25 19.75h4.5v8.5h-4.5"/>
    <g class="k-move" style="--dx:9px"><rect class="s" x="30.75" y="12.75" width="13.5" height="22.5"/><path class="s" d="M30.75 24h-4"/></g>
    <rect class="a k-pop" style="--d:.55s" x="22.75" y="22" width="3.5" height="4"/>`,
  // going public: a tile's endpoint goes out through the workspace's edge
  ingress: svg`<rect class="s" x="3.75" y="6.75" width="26.5" height="34.5"/>
    <rect class="s" x="9.75" y="16.75" width="12.5" height="14.5"/>
    <rect class="a k-pop" style="--d:.35s" x="28.25" y="22" width="4" height="4"/>
    <path class="s k-draw" pathLength="1" style="--d:.15s" d="M22.25 24h21"/>
    <path class="s k-draw" pathLength="1" style="--d:.7s" d="M38.75 19.75l4.25 4.25-4.25 4.25"/>`,
  // sharing & people: one of the people gets the tile
  people: svg`<rect class="s" x="28.75" y="12.75" width="15.5" height="22.5"/>
    <rect class="s" x="5.75" y="4.75" width="5.5" height="5.5"/><path class="s" d="M4.25 14.25v-1.5h8.5v1.5"/>
    <rect class="s" x="5.75" y="20.75" width="5.5" height="5.5"/><path class="s" d="M4.25 30.25v-1.5h8.5v1.5"/>
    <rect class="s" x="5.75" y="36.75" width="5.5" height="5.5"/><path class="s" d="M4.25 46.25v-1.5h8.5v1.5"/>
    <path class="s k-draw" pathLength="1" style="--d:.15s" d="M14.75 24.25h14"/>
    <rect class="a k-pop" style="--d:.7s" x="6.5" y="21.5" width="4" height="4"/>`,
  // backups: copies of a tile go into the archive, newest on top
  backups: svg`<rect class="s" x="3.75" y="10.75" width="14.5" height="18.5"/>
    <rect class="s" x="27.75" y="22.75" width="16.5" height="18.5"/>
    <path class="s" d="M27.75 27.75h16.5"/>
    <rect class="f k-move" style="--dx:-20px;--dy:-16px" x="30.75" y="36.75" width="10.5" height="2"/>
    <rect class="f k-move" style="--dx:-20px;--dy:-12px;--d:.3s" x="30.75" y="33.25" width="10.5" height="2"/>
    <rect class="a k-move" style="--dx:-20px;--dy:-8px;--d:.6s" x="30.75" y="29.75" width="10.5" height="2"/>`,
};

// MINI_CSS: for the shadow root the pictures are drawn in. `.go` is a note
// under the pointer or focused; `.play` a picture that plays once as it
// appears (an opened note's).
export const MINI_CSS = css`
  .mini { flex: none; width: 48px; height: 48px; color: var(--bx-muted); overflow: visible; }
  .mini * { transform-box: fill-box; transform-origin: center; }
  .mini .s, .mini .as { fill: none; stroke-width: 1.5; stroke-linecap: square; stroke-linejoin: miter; }
  .mini .s { stroke: currentColor; }
  .mini .as { stroke: var(--bx-accent); }
  .mini .f { fill: currentColor; }
  .mini .a { fill: var(--bx-accent); }
  .mini .dash { stroke-dasharray: 2 3; stroke-linecap: butt; }
  .mini .k-old { opacity: 0.35; }
  :is(.go:hover, .go:focus-visible) .mini, .mini.play { color: var(--bx-text); }
  :is(.go:hover, .go:focus-visible) .mini *, .mini.play * {
    animation-duration: 0.5s; animation-delay: var(--d, 0s); animation-fill-mode: both;
    animation-timing-function: var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1));
  }
  :is(.go:hover, .go:focus-visible) .mini .k-draw, .mini.play .k-draw { stroke-dasharray: 1; animation-name: m-draw; }
  :is(.go:hover, .go:focus-visible) .mini .k-pop, .mini.play .k-pop { animation-name: m-pop; }
  :is(.go:hover, .go:focus-visible) .mini .k-move, .mini.play .k-move { animation-name: m-move; animation-duration: 0.7s; }
  :is(.go:hover, .go:focus-visible) .mini .k-grow, .mini.play .k-grow { transform-origin: 50% 100%; animation-name: m-grow; }
  :is(.go:hover, .go:focus-visible) .mini .k-growx, .mini.play .k-growx { transform-origin: 0 50%; animation-name: m-growx; }
  :is(.go:hover, .go:focus-visible) .mini .k-turn, .mini.play .k-turn { transform-origin: 0 50%; animation-name: m-turn; animation-duration: 0.9s; }
  :is(.go:hover, .go:focus-visible) .mini .k-old, .mini.play .k-old { animation-name: m-old; animation-delay: 0.6s; }
  :is(.go:hover, .go:focus-visible) .mini .k-glue, .mini.play .k-glue { animation-name: m-glue; animation-duration: 1.2s; animation-timing-function: ease-in-out; }
  @keyframes m-draw { from { stroke-dashoffset: 1; } to { stroke-dashoffset: 0; } }
  @keyframes m-pop { from { opacity: 0; transform: scale(0.4); } }
  @keyframes m-move { from { transform: translate(var(--dx, 0px), var(--dy, 0px)); } }
  @keyframes m-grow { from { transform: scaleY(0); } }
  @keyframes m-growx { from { transform: scaleX(0); } }
  @keyframes m-turn { from { transform: rotate(-90deg); } }
  @keyframes m-old { from { opacity: 1; } to { opacity: 0.35; } }
  @keyframes m-glue { 0% { transform: translate(-15px, -30px); } 50% { transform: translate(0, -16px); } 100% { transform: none; } }
  @media (prefers-reduced-motion: reduce) {
    .mini *, :is(.go:hover, .go:focus-visible) .mini *, .mini.play * { animation: none !important; }
  }
`;
