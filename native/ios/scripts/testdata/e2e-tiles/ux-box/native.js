// ux-box — an agent's conversation for the UI tests (XbinUxBoxTests): the
// composer's box with the app's mic, a dock over it and wherever else a
// screen may stand. `#talk`, `#asks`, `#foot`, `#sheet`, `#tabs`, `#split`, `#full`.
// Every event the tile hears is numbered; the newest stands at the top.
import { html, render, nothing } from '/vendor/xb-native.js';

const SCRIPT = `set -euo pipefail
cd /work/finance
for day in 14 15 16 17 18 19 20; do
  ./bin/export --day "2026-09-$day" --out "exports/2026-09-$day.csv"
done
./bin/report --week 38 --from exports --out reports/week-38.csv
psql "$LEDGER" <<'SQL'
begin;
delete from week_totals where week = 38;
\\copy week_totals from 'reports/week-38.csv' csv header
commit;
SQL
./bin/check --week 38 --against bank/2026-09.csv`;
const yesno = [{ id: 'yes', label: 'Approve', kind: 'allow_once' }, { id: 'no', label: 'Deny', kind: 'reject_once' }];
const ASKS = [
  { id: 'script', title: 'Run a script', icon: 'terminal', text: 'Rebuilds the totals of last week.', code: SCRIPT, options: yesno },
  { id: 'table', title: 'Empty a table', icon: 'trash', code: 'truncate week_totals', options: yesno, feedback: true },
  { id: 'write', title: 'Write to finance/schedules.yaml', icon: 'pencil', code: '- name: weekly-export\n  run: export()',
    options: [yesno[0], { id: 'always', label: 'Always allow writes in finance', kind: 'allow_always' }, yesno[1]] },
];

const S = { where: location.hash.slice(1) || 'talk', draft: '', model: 'maple-4.1', effort: 'high', busy: false, ask: -1, sheet: false, tab: 'one', caret: 0,
  about: [], files: [], replies: [], turns: [], count: 0, heard: 'nothing yet' };
const hear = (what) => { S.heard = `${++S.count}: ${what}`; paint(); };
addEventListener('hashchange', () => { S.where = location.hash.slice(1); S.heard = 'nothing yet'; S.count = 0; S.draft = ''; S.turns = []; S.ask = -1; S.sheet = false; setup(); paint(); });
const setup = () => {
  if (S.where === 'asks') S.ask = 0;
  if (S.where === 'full') {
    S.busy = true;
    S.draft = 'Then check the other two exports the same way.';
    S.about = [{ id: 'export', label: 'About Invoice export', icon: 'doc', tone: 'accent' }];
    S.files = [{ id: 'f1', name: 'schedules.csv', mime: 'text/csv' }, { id: 'f2', name: 'monday-mail.png', mime: 'image/png', progress: 0.62 }];
    S.replies = [{ id: 'all', label: 'All of them' }, { id: 'payroll', label: 'Payroll only' }, { id: 'later', label: 'Remind me tomorrow' }];
  }
};

const talk = Array.from({ length: 40 }, (_, i) => (i % 2 ? { role: 'assistant', text: `Answer ${i}. Two schedules match on a Monday: the daily one at 03:00 and the weekly one, which runs on the first day of the week. Both write the same rows, so the second run replaces the file of the first.` } : { role: 'user', text: `Question ${i}` }));
const words = () => html`<text style="caption" tone="muted">${S.heard}</text>`;
const transcript = () => html`<transcript follow>${[...talk, ...S.turns].map((t) => html`<message role=${t.role} text=${t.text}/>`)}<message role="assistant" text="The last line."/></transcript>`;

const box = (full) => html`<composer style="box" dictate busy=${S.busy} value=${S.draft} placeholder="Follow up" focus=${S.caret ? String(S.caret) : nothing}
  upload=${{ method: 'PUT', path: 'upload?name={name}' }}
  context=${full ? S.about : nothing} attachments=${full ? S.files : nothing} replies=${full ? S.replies : nothing} hint=${full ? 'Sent when this turn ends' : nothing}
  slash=${[{ name: 'compact', description: 'Shorten what it remembers' }, { name: 'context', description: 'What fills its memory' }, { name: 'model', hint: 'name', description: 'Another model from here on' }]}
  @input=${(e) => { S.draft = e.value; hear(`input ${e.value}`); }} @send=${(e) => { S.turns.push({ role: 'user', text: e.value }); S.draft = ''; hear(`send ${e.value}`); }}
  @stop=${() => { S.busy = false; hear('stop'); }} @reply=${(e) => hear(`reply ${e.id}`)} @context=${(e) => hear(`about ${e.id}`)}
  @remove=${(e) => { S.files = S.files.filter((f) => f.id !== e.id); hear(`remove ${e.id}`); }} @remove-context=${(e) => { S.about = []; hear(`drop ${e.id}`); }}>
  <toolbar>
    <picker label="Model" value=${S.model} options=${['maple-4.1', 'birch-k3'].map((m) => ({ value: m, label: m }))} @change=${(e) => { S.model = e.value; hear(`model ${e.value}`); }}/>
    <picker label="Effort" value=${S.effort} options=${[{ value: 'low', label: 'Low' }, { value: 'high', label: 'High' }]} @change=${(e) => { S.effort = e.value; hear(`effort ${e.value}`); }}/>
  </toolbar>
  ${full ? html`<button icon="clock" @tap=${() => hear('queued')}>Run the tests again</button>` : nothing}
</composer>`;

const dock = (a, tone = 'warn') => html`<dock tone=${tone}><approval title=${a.title} icon=${a.icon} text=${a.text ?? nothing} code=${a.code} feedback=${a.feedback === true} options=${a.options}
  @choose=${(e) => { S.ask = S.ask + 1 < ASKS.length ? S.ask + 1 : -1; hear(`${a.id} ${e.id}${e.feedback ? ` because ${e.feedback}` : ''}`); }}/></dock>`;

const chat = (title, asks, full) => html`<screen title=${title} style="scroll">
  <toolbar><button icon="shield" @tap=${() => { S.ask = S.ask < 0 ? 0 : -1; paint(); }}>Ask</button></toolbar>
  ${words()}${transcript()}${asks && S.ask >= 0 ? dock(ASKS[S.ask]) : nothing}${box(full)}</screen>`;

const plain = (title) => html`<screen title=${title} style="list">
  <list style="plain">${Array.from({ length: 30 }, (_, i) => html`<row title=${`Row ${i + 1}`}/>`)}</list>
  <dock tone="accent">
    <question title="Which shop?" style="rows" schema=${{ type: 'object', required: ['shop'], properties: { shop: { type: 'string', enum: ['test', 'open'], enumNames: ['The testers', 'Everybody'] } } }}
      @submit=${(e) => hear(`answer ${e.content.shop}`)} @skip=${() => hear('skip')}/>
  </dock></screen>`;

const PLACES = {
  talk: () => chat('Talk', true), asks: () => chat('Asks', true), full: () => chat('Full', false, true), foot: () => plain(`Foot, ${S.heard}`),
  sheet: () => html`<fragment><screen title="Under" style="list"><list><row title="Open the sheet" @tap=${() => { S.sheet = true; S.ask = 0; paint(); }}/></list></screen>
    <sheet open=${S.sheet} title="Sheet" detents=${['large']} @dismiss=${() => { S.sheet = false; paint(); }}>${chat('In a sheet', true)}</sheet></fragment>`,
  tabs: () => html`<tabs style="bar" selected=${S.tab} @change=${(e) => { S.tab = e.key; paint(); }}>
    <tab key="one" title="Talk" icon="chat">${chat('In a tab', true)}</tab><tab key="two" title="Rows" icon="list">${plain('Rows')}</tab></tabs>`,
  split: () => html`<split detail><screen title="All" style="list"><list style="plain"><row title="This one" selected/></list></screen>${chat('In a column', true)}</split>`,
};
const paint = () => render((PLACES[S.where] ?? PLACES.talk)());

setup();
paint();
