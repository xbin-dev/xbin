// composer-controls — a chat with an agent whose model, effort, tools and
// context are the composer's own controls (composer rev 3: a `toolbar` in it),
// the context a ring (`button` `gauge`); what has room for words has bars. The
// title switches the conversation (screen rev 3). The script picks another
// model, opens the context and taps the title.
import { html, render } from '/vendor/xb-native.js';

const st = { title: 'Plan the quarter', model: 'maple-4.1-flash', effort: 'high', box: 'api-dev', draft: '', open: false, used: 612000, of: 985000 };
const set = (k) => (e) => { st[k] = e.value; paint(); };
const share = () => st.used / st.of;

const paint = () => render(html`<screen title=${st.title} subtitle="waiting" style="scroll" @title=${() => { st.title = 'Hire a designer'; paint(); }}>
  <toolbar><button icon="people">Share</button><menu icon="ellipsis" label="More"><button icon="file">Files 3</button><divider/><button icon="trash" role="destructive">Delete</button></menu></toolbar>
  <transcript follow>
    <message role="user" text="Plan the quarter: invoices, vendors, hiring."/>
    <message role="assistant" markdown text="Which budget should I hold **hiring** to?"/>
  </transcript>
  ${st.open ? html`<stack gap="s">
    <meter kind="bar" label="Context" value=${st.used} max=${st.of} detail="612k / 985k" marks=${[{ at: 118000, label: 'Instructions and tools: 118k' }]}/>
    <stack axis="h" gap="s" wrap>
      <button gauge=${{ value: 0.12, tone: 'muted' }}>12%</button>
      <button gauge=${{ value: 0.4, tone: 'ok' }}>40%</button>
      <button gauge=${{ value: 0.62, tone: 'accent' }}>62%</button>
      <button gauge=${{ value: 0.78, tone: 'warn' }}>78%</button>
      <button gauge=${{ value: 0.95, tone: 'danger' }}>95%</button>
      <button gauge=${{ value: 0.93 }}>93%</button>
    </stack>
  </stack>` : null}
  <composer value=${st.draft} placeholder="Answer the question…" upload=${{ method: 'PUT', path: 'upload?name={name}' }} @input=${set('draft')} @send=${() => {}}>
    <toolbar>
      <picker label="Model" value=${st.model} options=${[{ value: 'maple-4.1-flash', label: 'maple-4.1-flash' }, { value: 'birch-k3', label: 'birch-k3' }]} @change=${set('model')}/>
      <picker label="Effort" value=${st.effort} options=${[{ value: 'low', label: 'Low' }, { value: 'high', label: 'High' }]} @change=${set('effort')}/>
      <menu icon="box" label=${st.box}><button icon="check">api-dev</button><button>scratch</button></menu>
      <button icon="plug" spoken="Scope: 14 tiles connected" @tap=${() => {}}>14</button>
      <button icon="chart" gauge=${{ value: share() }} @tap=${() => { st.open = true; paint(); }}>Context 62%</button>
    </toolbar>
    <button icon="refresh">Retry</button>
  </composer>
</screen>`);
paint();
