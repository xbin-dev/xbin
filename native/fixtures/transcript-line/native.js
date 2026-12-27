// transcript-line — a line of a transcript's own: a stack with quiet words and
// a small plain button right after them, alone and among a turn's steps.
import { html, render } from '/vendor/xb-native.js';

const line = (words, off) => html`<stack axis="h" gap="s" align="center">
  <text style="footnote" tone="muted">${words}</text>
  <button icon="undo" size="s" style="plain" ?disabled=${off} @tap=${() => {}}>Undo</button>
</stack>`;
render(html`<screen title="Late orders" style="scroll">
  <transcript follow>
    <message role="user" text="Which orders are late?"/>
    <steps title="Worked for 2 min" detail="3 steps" open @toggle=${() => {}}>
      <toolcard style="line" title="Read the orders" state="ok"/>
      <toolcard style="line" title="Summarised 4 earlier messages" icon="archive" state="ok"/>
      ${line('85.1k tokens → 14.1k tokens', true)}
    </steps>
    <message role="assistant" text="Three are."/>
    <step glyph="≡" tone="muted" text="Earlier turns were summarised because you asked"/>
    ${line('41.2k tokens → 14.1k tokens', false)}
  </transcript>
</screen>`);
