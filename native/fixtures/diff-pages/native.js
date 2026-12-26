// A change read on a phone (docs/native-patterns.md "A change to read"): a
// file a page, a hunk its own `diff` under a line that says where it stands,
// numbered, its long lines wrapped.
import { html, render, repeat } from '/vendor/xb-native.js';

const load = await (await xbin.fetch(`/api/${xbin.self}/change`)).json();
let at = load.files[0].path;

const paint = () => render(html`<screen title=${at.split('/').at(-1)} subtitle=${at.split('/').slice(0, -1).join('/')} style="scroll">
  <pager selected=${at} dots=${false} @change=${(e) => { at = e.key; paint(); }}>${repeat(load.files, (f) => f.path, (f) => html`<stack gap="s">
    ${f.hunks.map((h) => html`<text style="footnote" tone="muted" lines=${1}>${h.where}</text>
      <diff patch=${h.patch} from=${h.from} to=${h.to} style=${f.card ? 'card' : 'plain'} wrap/>`)}</stack>`)}</pager>
</screen>`);
paint();
