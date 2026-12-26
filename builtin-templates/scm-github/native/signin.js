// native/signin.js — before there is an inbox: sign in with GitHub's own
// code, or what is missing first; and where no person's sign-in is (the
// shared instance, a copy that isn't partitioned), the GitHub App's state.
import { html, nothing, native } from '/vendor/xb-native.js';
import { s, set, mine, signIn, loadSignin, loadInbox, leave } from './state.js';
import { appFacts } from './settings.js';

async function copyAndGo(si) {
  await native.copy(si.userCode);
  leave(si.url);
}
const again = () => (mine ? loadInbox(true) : loadSignin());

function body() {
  const g = s.page, si = s.signin?.state === 'pending' ? s.signin.signin : null;
  if (s.failed) return html`<empty icon="warning" title="GitHub didn't load" text=${s.failed}><button @tap=${again}>Try again</button></empty>`;
  if (!g || (mine && !s.signin)) return html`<stack gap="l"><skeleton lines="2"/><skeleton kind="row"/></stack>`;
  if (!g.configured) {
    return html`<empty icon="key" title="No GitHub App yet" text=${g.manager ? nothing : 'A manager of this tile sets it up.'}>
      ${g.manager ? html`<button style="filled" action=${{ web: '' }}>Set it up</button>` : nothing}</empty>`;
  }
  if (!mine) return html`<list style="inset">${appFacts(g)}</list>`;
  if (si) {
    return html`<stack gap="xl" align="center">
      <stack gap="s" align="center">
        <text tone="muted">Enter this code on GitHub</text>
        <text style="largeTitle" selectable>${si.userCode}</text>
        <text style="footnote" tone="muted">Never type a code somebody sends you</text>
      </stack>
      <button style="filled" icon="external" @tap=${() => copyAndGo(si)}>Copy and open GitHub</button>
      <stack axis="h" gap="xs"><text style="footnote" tone="muted">Waiting for GitHub</text><time at=${si.expiresAt} format="timer" style="footnote" tone="muted"/></stack>
    </stack>`;
  }
  return html`<empty icon="branch" title="Your pull requests and issues" text=${s.note || nothing}>
    <button style="filled" ?busy=${s.busy === 'signin'} @tap=${signIn}>${s.note ? 'Start again' : 'Sign in with GitHub'}</button></empty>`;
}

export const signin = () => html`
  <screen title="GitHub" style="scroll" refreshable @refresh=${again}>
    ${s.page?.configured && mine ? html`<toolbar><button icon="gear" @tap=${() => set({ sheet: 'settings' })}>Settings</button></toolbar>` : nothing}
    ${body()}
  </screen>`;
