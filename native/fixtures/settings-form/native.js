// settings-form — an agent's limits and switches (D414): a field's label and
// value on one line (`field` `inline`), what a number or a switch means behind
// an info button (`tip`, on a section, a field, a toggle and a picker) with
// its page of the docs, nothing explained in the open. The script saves a
// number and turns a switch off; one number is refused.
import { html, render } from '/vendor/xb-native.js';

const DOC = '/docs/agent-settings.md';
const cfg = { steps: '96', timeout: '120', rest: '', forks: true, recall: true, effort: '', saved: '', bad: '' };
const set = (k) => (e) => { cfg[k] = e.value; cfg.saved = k; cfg.bad = ''; paint(); };
const steps = (e) => { cfg.steps = e.value; cfg.bad = Number(e.value) > 500 ? '1 to 500' : ''; cfg.saved = ''; paint(); };

const paint = () => render(html`<screen title="Limits" style="form">
  <section title="Conversation" badge=${cfg.saved === 'timeout' ? 'saved' : ''} tip=${{ text: 'What one conversation may use. An empty field is its default.', doc: `${DOC}#limits` }}>
    <field label="Model calls per turn" kind="number" inline placeholder="96" value=${cfg.steps} error=${cfg.bad} @change=${steps}
      tip=${{ text: 'A turn that needs more stops as incomplete.', doc: `${DOC}#limits` }}/>
    <field label="Tool timeout, s" kind="number" inline placeholder="120" value=${cfg.timeout} @change=${set('timeout')}/>
    <field label="Summarise after it has rested" inline placeholder="never" value=${cfg.rest} @change=${set('rest')}
      tip=${{ text: 'Older turns become a summary when a conversation goes on after this long. For example 90m, 6h or 2d.' }}/>
  </section>
  <section title="Subagents">
    <toggle label="Forks" value=${cfg.forks} @change=${set('forks')} tip=${{ text: 'A subagent that knows the whole conversation, not only its task.', doc: `${DOC}#features` }}/>
    <toggle label="Files" value=${cfg.recall} @change=${set('recall')}/>
    <picker label="Effort" value=${cfg.effort} options=${[{ value: '', label: 'Model’s default' }, { value: 'high', label: 'High' }]} @change=${set('effort')}
      tip=${{ text: 'What new conversations ask of a model that reasons.', doc: `${DOC}#models` }}/>
  </section>
</screen>`);
paint();
