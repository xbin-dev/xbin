// agent-dock-places — a dock wherever a screen may stand: over a composer
// that is a bar (`style="bar"`, the default) in a tab, in a split's second
// column, and in a sheet, each in a tone of its own.
import { html, render } from '/vendor/xb-native.js';

const st = { tab: 'chat', sheet: false };
const yesno = [{ id: 'yes', label: 'Send', kind: 'allow_once' }, { id: 'no', label: 'Don’t send', kind: 'reject_once' }];
const paint = () => render(html`<fragment>
  <tabs style="bar" selected=${st.tab} @change=${(e) => { st.tab = e.key; paint(); }}>
    <tab key="chat" title="Chat" icon="chat"><screen title="Suppliers" style="scroll">
      <transcript follow><message role="user" text="Write to the two that are late."/><message role="assistant" text="Both letters are written."/></transcript>
      <dock tone="ok"><approval title="Send two letters" icon="mail" text="To Marlow & Sons and to Fenn Paper." options=${yesno} @choose=${() => { st.sheet = true; paint(); }}/></dock>
      <composer style="bar" placeholder="Follow up" @send=${() => {}}/>
    </screen></tab>
    <tab key="runs" title="Runs" icon="list"><split detail>
      <screen title="Runs" style="list"><list style="plain"><row title="Week 38" selected @tap=${() => {}}/><row title="Week 37" @tap=${() => {}}/></list></screen>
      <screen title="Week 38" style="scroll">
        <transcript follow><message role="assistant" text="The bank’s file is missing three days."/></transcript>
        <dock tone="danger"><approval title="Close the week without them" icon="lock" options=${yesno} @choose=${() => {}}/></dock>
        <composer style="box" placeholder="Follow up" @send=${() => {}}/>
      </screen>
    </split></tab>
  </tabs>
  <sheet open=${st.sheet} title="Letter" detents=${['large']} @dismiss=${() => { st.sheet = false; paint(); }}>
    <screen title="Letter" style="scroll">
      <text>Dear Marlow, your September delivery has not come.</text>
      <dock tone="muted"><approval title="Send it as it is" icon="send" options=${yesno} @choose=${() => {}}/></dock>
    </screen>
  </sheet>
</fragment>`);
paint();
