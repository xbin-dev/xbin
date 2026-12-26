// approval-looks — approvals in a transcript: with an `icon` and `code`
// (rev 2), three answers whose words need rows of their own, one with a
// field for feedback, one that is settled, and one as it was before; under
// them a dock over a composer that is a bar.
import { html, render } from '/vendor/xb-native.js';

let picked = null;
const WRITES = '- name: weekly-export\n  cron: "0 3 * * 1"\n  run: export()';
const yesno = [{ id: 'yes', label: 'Approve', kind: 'allow_once' }, { id: 'no', label: 'Deny', kind: 'reject_once' }];
const paint = () => render(html`<screen title="Approvals" style="scroll">
  <transcript>
    <approval title="Run a command" icon="terminal" code="npm test" settled=${picked ? { id: picked, by: 'Ada' } : null} options=${[...yesno.slice(0, 1), { id: 'always', label: 'Always', kind: 'allow_always' }, yesno[1]]} @choose=${(e) => { picked = e.id; paint(); }}/>
    <approval title="Write to finance/schedules.yaml" icon="pencil" text="Takes the weekly export out." code=${WRITES}
      options=${[{ id: 'yes', label: 'Approve', kind: 'allow_once' }, { id: 'always', label: 'Always allow writes in finance', kind: 'allow_always' }, { id: 'no', label: 'Deny', kind: 'reject_once' }]} feedback @choose=${() => {}}/>
    <approval title="Use the mail connector" text="Sends one message to finance@example.com." note="For this conversation" options=${yesno} @choose=${() => {}}/>
  </transcript>
  <dock tone="ok"><row icon="check" title="Two were answered on the web" subtitle="By Ada, 4 minutes ago"/></dock>
  <composer style="bar" placeholder="Follow up" @send=${() => {}}/>
</screen>`);
paint();
