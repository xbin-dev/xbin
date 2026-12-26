// agent-dock — what waits for the person stands over the composer (`dock`,
// D425) while the transcript scrolls under it: an approval with what would
// run as `code` (longer than eight lines) and an `icon` (approval rev 2).
// The script denies the first with a word and is asked the next.
import { html, render } from '/vendor/xb-native.js';

const asks = [
  { id: 'a1', title: 'Run a command', icon: 'terminal', text: 'Rebuilds the ledger from the seven exports of last week.', code: 'psql "$LEDGER" -c "truncate week_totals"' },
  { id: 'a2', title: 'Run a command', icon: 'terminal', text: 'Rebuilds the totals of last week from its seven exports and checks them against the bank’s file.', note: 'In the sandbox api-dev',
    code: `set -euo pipefail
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
./bin/check --week 38 --against bank/2026-09.csv` },
];
let at = 0;
const said = [];
const choose = (e) => { said.push({ id: asks[at].id, answer: e.id, why: e.feedback }); at = Math.min(at + 1, asks.length - 1); paint(); };

const paint = () => render(html`<screen title="Invoice export" subtitle="Waits for you" style="scroll">
  <transcript follow>
    <message role="user" text="Why does the invoice export run twice on Mondays?"/>
    <message role="assistant" markdown text="Two schedules match on a Monday: **the daily one** at 03:00 and **the weekly one** at 03:00 on the first day of the week.\n\nBoth call \`export()\` with the same range, so the second run writes the same rows again."/>
    <message role="user" text="Fix it, and correct last week."/>
    ${said.map((s) => html`<text style="footnote" tone="muted">${`You said no: ${s.why}`}</text>`)}
    <message role="assistant" markdown text="The schedule is changed. To correct last week I rebuild its totals from the exports, which replaces what the ledger has for it."/>
  </transcript>
  <dock tone="warn">
    <approval title=${asks[at].title} icon=${asks[at].icon} text=${asks[at].text} code=${asks[at].code} note=${asks[at].note} feedback=${at === 0}
      options=${[{ id: 'yes', label: 'Approve', kind: 'allow_once' }, { id: 'no', label: 'Deny', kind: 'reject_once' }]} @choose=${choose}/>
  </dock>
  <composer style="box" dictate placeholder="Or say what to do instead" @send=${() => {}}/>
</screen>`);
paint();
