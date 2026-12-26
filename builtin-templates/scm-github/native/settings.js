// native/settings.js — the person's sign-in, what they are told of, and how
// the tile's GitHub App stands. The App is set up on the web page.
import { html, nothing } from '/vendor/xb-native.js';
import { s, set, forget, setTell, leave } from './state.js';

const HOOKS = { active: ['Arriving'], inactive: ['Off', 'warn'], unknown: ['None yet'] };
export function appFacts(g) {
  const ev = g.events ?? {}, [word, tone] = HOOKS[ev.webhooks] ?? HOOKS.unknown;
  return html`<section title="GitHub App">
    <row title="App" detail=${g.app.slug} mono="detail"/>
    <row title="Webhooks" detail=${ev.webhooks === 'active' && !ev.healthy ? 'Failing' : word} tone=${ev.webhooks === 'active' && !ev.healthy ? 'danger' : tone ?? nothing}/>
    ${g.app.deviceFlow === 'off' ? html`<row title="Sign-in" detail="Device Flow is off" tone="danger"/>` : nothing}
    ${g.app.installUrl ? html`<button icon="external" @tap=${() => leave(g.app.installUrl)}>Install on an account</button>` : nothing}
    ${g.manager ? html`<button icon="gear" action=${{ web: '' }}>Setup and policy</button>` : nothing}
  </section>`;
}

export function settings() {
  if (s.sheet !== 'settings') return html`<sheet open=${false} title="Settings"/>`;
  const t = s.tell, me = s.inbox?.login;
  const flip = (k) => (e) => setTell({ [k]: e.value });
  return html`
    <sheet open title="Settings" detents=${['medium', 'large']} @dismiss=${() => set({ sheet: '', note: '' })}>
      ${s.note ? html`<notice tone="danger" text=${s.note}/>` : nothing}
      ${me ? html`<section title="Notifications" tip=${s.page?.events?.webhooks === 'active' ? nothing : { text: 'They come with GitHub\'s webhooks, which don\'t reach this tile yet.' }}>
        ${t ? html`<toggle label="Your review is asked" value=${t.reviews} @change=${flip('reviews')}/>
          <toggle label="Your checks fail, or you can merge" value=${t.mine} @change=${flip('mine')}/>
          <toggle label="Comments on your pull requests" value=${t.comments} @change=${flip('comments')}/>` : html`<skeleton lines="3"/>`}
      </section>` : nothing}
      ${s.page ? appFacts(s.page) : nothing}
      ${me ? html`<section title="Account">
        <row avatar=${{ name: me }} title=${me} subtitle="Signed in"/>
        <button role="destructive" ?busy=${s.busy === 'forget'} @tap=${forget}
          confirm=${{ title: 'Forget your GitHub sign-in?', message: 'Every token handed out for you stops working.', label: 'Forget', destructive: true }}>Forget sign-in</button>
      </section>` : nothing}
    </sheet>`;
}
