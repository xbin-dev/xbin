// agent-box-writing — the composer's box at its fullest: what the message is
// about, files (one on its way), a message that is queued, quick replies over
// it, a draft of several lines, Stop beside Send while a turn runs.
import { html, render } from '/vendor/xb-native.js';

const st = { model: 'maple-4.1', mode: 'plan', queued: true,
  draft: 'Then check the other two exports the same way: payroll runs weekly as well, and I think stock has a schedule from before the move.\n\nDon’t send any mail while you do.',
  about: [{ id: 'export', label: 'About Invoice export', icon: 'doc', tone: 'accent' }, { id: 'old', label: 'Payroll, archived', icon: 'archive', tone: 'warn' }],
  files: [{ id: 'f1', name: 'schedules.csv', mime: 'text/csv' }, { id: 'f2', name: 'monday-mail.png', mime: 'image/png', progress: 0.62 }] };
const drop = (key) => (e) => { st[key] = st[key].filter((x) => x.id !== e.id); paint(); };

const paint = () => render(html`<screen title="Invoice export" subtitle="Reading payroll/export.go" style="scroll">
  <transcript follow>
    <message role="user" text="Do that."/>
    <message role="assistant" markdown text="Done. The weekly schedule now calls \`report(week)\`; the test for a Monday passes. Should I look at the other exports too?"/>
    <message role="user" text="Yes."/>
  </transcript>
  <composer style="box" dictate busy value=${st.draft} placeholder="Follow up" upload=${{ method: 'PUT', path: 'upload?name={name}' }} hint="Sent when this turn ends"
    context=${st.about} attachments=${st.files} replies=${[{ id: 'all', label: 'All of them' }, { id: 'payroll', label: 'Payroll only' }, { id: 'later', label: 'Remind me tomorrow' }]}
    slash=${[{ name: 'compact', description: 'Shorten what it remembers' }, { name: 'context', description: 'What fills its memory' }, { name: 'model', hint: 'name', description: 'Another model from here on' }]}
    @input=${(e) => { st.draft = e.value; paint(); }} @send=${() => {}} @stop=${() => {}} @remove=${drop('files')} @remove-context=${drop('about')} @reply=${() => {}} @context=${() => {}}>
    <toolbar>
      <picker label="Model" value=${st.model} options=${[{ value: 'maple-4.1', label: 'maple-4.1' }, { value: 'birch-k3', label: 'birch-k3' }]} @change=${(e) => { st.model = e.value; paint(); }}/>
      <picker label="Mode" value=${st.mode} options=${[{ value: 'plan', label: 'Plan first' }, { value: 'edit', label: 'Edit files' }]} @change=${(e) => { st.mode = e.value; paint(); }}/>
      <menu icon="box" label="api-dev"><button icon="check">api-dev</button><button>scratch</button></menu>
      <button icon="chart" gauge=${{ value: 0.71 }} @tap=${() => {}}>Context 71%</button>
    </toolbar>
    ${st.queued ? html`<button icon="clock" @tap=${() => { st.queued = false; paint(); }}>Run the tests again</button>` : null}
  </composer>
</screen>`);
paint();
