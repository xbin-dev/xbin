// workspace-agent-summarised — a person's workspace agent the morning after
// its session was compacted for idleness (D322, in the app D324): the turns
// the compaction summarised stay in the conversation, drawn quieter (`muted`
// on the person's message, the agent's thinking and answer, a tool call, the
// decided card at the end of its turn — and on the app's own cards placed
// there by id: the decided start, `request` rev 3, and its tile agent,
// `session` rev 2), the compaction's line says what that
// means and folds the summary the agent works from (opened here), the
// newest turn at full emphasis, and what waits for the person at the end with
// the workspace's live marks (D313: `live` — a brief that waits for you, a
// tile agent starting, a research subagent at work, a card xbin works on).
// The composer holds "/": xbin's own slash commands (D316) in its palette.
// The transcript is read from its top (no `follow`): the summarised turns
// are what a snapshot shows.
//
// The script opens the summary (the fold under the line).
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let v = null;
let summaryOpen = false;
let draft = '/';

async function load() { v = await selfApi('/ws/view'); paint(); }

// a row of the conversation (past: a turn the agent now works from a summary of)
function row(x) {
  const m = x.past ? true : nothing;
  switch (x.type) {
    case 'user': return html`<message role="user" text=${x.text} sender=${x.about ?? nothing} muted=${m}/>`;
    case 'thinking': return html`<thinking text=${x.text} seconds=${x.seconds} muted=${m}/>`;
    case 'assistant': return html`<message role="assistant" markdown text=${x.text} muted=${m}/>`;
    case 'tool': return html`<toolcard title=${x.title} icon="box" family="xbin" state="ok" muted=${m}><code text=${x.result}/></toolcard>`;
    case 'decided': return html`<card title=${x.title} subtitle=${x.subtitle} icon="check" tone="ok" badge=${x.badge} muted=${m}>
      <text>${x.text}</text><text style="footnote" tone="muted">${x.line}</text></card>`;
    case 'request': return html`<request id=${x.id} kind=${x.kind} muted=${m}/>`;
    case 'session': return html`<session id=${x.id} tile=${x.tile} muted=${m}/>`;
    case 'line': return html`<step glyph="≡" tone="muted" text=${x.text}/>
      <toolcard title=${summaryOpen ? 'Hide the summary' : 'Show the summary'} icon="archive" family="notice" open=${summaryOpen}
        @toggle=${(e) => { summaryOpen = e.open; paint(); }}><markdown source=${v.summary}/></toolcard>`;
    case 'brief': return html`<card title=${x.title} icon="doc" badge="Draft" live="needs">
      <text style="caption" tone="muted">Goal</text><text>${x.goal}</text>
      <button role="primary" icon="shield">Review and start…</button><button role="plain" icon="pencil">Edit</button></card>`;
    case 'starting': return html`<card title=${x.tile} subtitle=${x.harness} icon="clock" badge="starting" live="agent"><text>${x.line}</text></card>`;
    case 'research': return html`<toolcard title=${x.title} icon="branch" family="agent" state="running" live="agent" chips=${[{ text: '#12' }, { text: 'reading', tone: 'accent' }]}/>`;
    case 'working': return html`<card title=${x.title} icon="refresh" live="work"><text>${x.text}</text></card>`;
    case 'tidy': return html`<toolcard title=${x.title} icon="wrench" family="xbin" state="running" live="work"/>`;
    case 'waits': return html`<toolcard title=${x.title} icon="bell" family="xbin" state="running" live="needs" chips=${[{ text: 'waits for you', tone: 'warn' }]}/>`;
    default: return nothing;
  }
}

const paint = () => render(!v ? nothing : html`
  <screen title="Main" style="scroll">
    <toolbar><button role="primary">1 needs you, 1 working</button><button icon="list">Sessions</button></toolbar>
    <transcript>${repeat(v.rows, (x) => x.key, row)}</transcript>
    <composer value=${draft} placeholder="Reply, or ask for something else…" slash=${v.slash}
              @input=${(e) => { draft = e.value; paint(); }} @send=${() => { draft = ''; paint(); }}/>
  </screen>`);

load();
