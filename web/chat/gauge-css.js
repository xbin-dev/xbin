/** chat/gauge-css.js — /vendor/chat/gauge.js's stylesheet, as text (revision 14; D414). Tokens of theme.css, Night's values behind them. */
export const gaugeCssText = `
  .bxc-ring { --c: var(--bx-accent, #8C9BFF); display: inline-block; flex: none; width: 16px; height: 16px; vertical-align: middle;
    background: conic-gradient(var(--c) calc(var(--p) * 360deg), var(--bx-border-strong, #666A7E) 0);
    -webkit-mask: radial-gradient(circle, transparent 4.5px, black 5px, black 7.5px, transparent 8px); mask: radial-gradient(circle, transparent 4.5px, black 5px, black 7.5px, transparent 8px); }
  .bxc-ring.warn, .bxc-bar.warn { --c: var(--bx-warn, #F2994A); }
  .bxc-ring.bad, .bxc-bar.bad { --c: var(--bx-danger, #FF7A7A); }
  .bxc-ring.unknown { background: repeating-conic-gradient(var(--bx-border-strong, #666A7E) 0 30deg, transparent 30deg 60deg); }
  .bxc-gauge { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .bxc-bar { --c: var(--bx-accent, #8C9BFF); position: relative; flex: 1 1 auto; min-width: 48px; height: 8px; box-sizing: border-box; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
    background: linear-gradient(to right, var(--c) calc(var(--p) * 100%), transparent 0); }
  .bxc-bar.unknown { border-style: dashed; }
  .bxc-bar > i { position: absolute; top: -4px; bottom: -4px; width: 7px; margin-left: -3px; background: linear-gradient(var(--bx-text, #E9EAF0), var(--bx-text, #E9EAF0)) center / 1px 100% no-repeat; }
  .bxc-gfig { flex: none; color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .bxc-gfig b { color: var(--bx-text, #E9EAF0); font-weight: 600; }
`;
