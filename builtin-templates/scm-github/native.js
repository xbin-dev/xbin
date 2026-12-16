// native.js — scm-github in the xbin app (docs/native.md): your GitHub
// sign-in (the device flow in your own partition: /scm/signin*), the App's
// status from the global instance, and Forget. Setup and policy are the
// web page's (a manager's desk, not a phone's).
//
// Signed in, in your partition: your open pull requests (GET /api/card, the
// card's read) — the list (#pulls) and one of them (#pr=<owner>/<repo>/<n>):
// its checks, its review, Open on GitHub and Copy the link. Those are the
// inner screens the card opens (#signin is this screen). Its card on the
// app's mobile screens is card.js, imported here so a runtime opened for the
// whole tile draws it too.
import { html, render, nothing, repeat, native } from '/vendor/xb-native.js';
import { api } from '/vendor/bx-kit.js';
import { checksWords, REVIEW, prRoute } from './card.js';

const self = xbin.self;
const part = xbin.partition || '';
const mine = part.startsWith('user:');
const call = (path, opts = {}) => api(`/api/${self}${path}`, opts);
const callG = (path, opts = {}) => call(path, mine ? { ...opts, partition: 'global' } : opts);

let signin = null, gpage = null, err = '', note = '', busy = false, timer = null;
let pulls = null; // GET /api/card's, while signed in here
let route = (globalThis.location?.hash || '').replace(/^#/, '');

async function load() {
  try {
    if (mine) signin = await call('/scm/signin');
    gpage = await callG('/api/page');
    pulls = mine && signin?.state === 'done' ? await call('/api/card') : null;
    err = '';
    if (signin?.state === 'pending') poll(signin.signin);
  } catch (e) { err = e.message; }
  paint();
}

async function act(fn) {
  err = ''; note = ''; busy = true; paint();
  try { await fn(); } catch (e) { err = e.message; }
  busy = false;
  await load();
}

function poll(si) {
  clearTimeout(timer);
  timer = setTimeout(async () => {
    try {
      const r = await call(`/scm/signin/${encodeURIComponent(si.pollId)}`);
      if (r.state === 'pending') { signin = r; poll(r.signin || si); paint(); return; }
      note = { done: 'Signed in.', denied: 'GitHub says you declined.', expired: 'The code expired: start again.' }[r.state] || r.error || '';
      timer = null;
      await load();
    } catch (e) { err = e.message; paint(); }
  }, Math.max(1000, si.intervalMs || 5000));
}

const start = () => act(async () => { signin = await call('/scm/signin', { method: 'POST' }); });
const forget = () => act(async () => { await call('/scm/signin', { method: 'DELETE' }); note = 'Forgotten.'; });

function signinSection() {
  if (!mine) {
    const text = part === '' ? "This copy isn't partitioned: tiles get the App's bot only."
      : "This is the shared instance: sign-ins live in each person's own partition of this tile.";
    return html`<section title="Your GitHub sign-in"><notice tone="muted" text=${text}/></section>`;
  }
  const s = signin || { state: 'none' };
  if (s.state === 'done') {
    return html`<section title="Your GitHub sign-in" footer="Forget revokes every token handed out for you at GitHub.">
      <row title="Signed in as" detail=${s.identity.login} icon="person"/>
      <button role="destructive" ?busy=${busy} confirm=${{ title: 'Forget your GitHub sign-in?', message: 'Every token handed out for you stops working.', label: 'Forget', destructive: true }}
              @tap=${forget}>Forget</button>
    </section>`;
  }
  if (s.state === 'pending' && s.signin) {
    return html`<section title="Your GitHub sign-in" footer="The code is yours alone: never type someone else's.">
      <row title="Code" detail=${s.signin.userCode} mono="detail"/>
      <button role="primary" icon="link" @tap=${() => xbin.native.open(s.signin.url)}>Open GitHub</button>
      <button copy=${s.signin.userCode}>Copy the code</button>
      <notice tone="muted" text="Waiting for GitHub…"/>
    </section>`;
  }
  return html`<section title="Your GitHub sign-in" footer="Lets the agent push and open pull requests as you, in your own sandboxes.">
    <button role="primary" ?busy=${busy} ?disabled=${!gpage?.configured} @tap=${start}>Sign in with GitHub</button>
  </section>`;
}

function appSection() {
  if (!gpage) return nothing;
  if (!gpage.configured) return html`<section title="The GitHub App"><notice tone="warn" text="Not set up yet: a manager sets it up on the web page."/></section>`;
  const ev = gpage.events || {};
  return html`<section title="The GitHub App">
    <row title="App" detail=${gpage.app.slug}/>
    <row title="Device Flow" detail=${gpage.app.deviceFlow || 'unknown'} tone=${gpage.app.deviceFlow === 'off' ? 'danger' : 'muted'}/>
    <row title="Webhooks" detail=${ev.webhooks || 'unknown'} tone=${ev.webhooks === 'active' && ev.healthy ? 'ok' : 'muted'}/>
    ${gpage.app.installUrl ? html`<button icon="link" @tap=${() => xbin.native.open(gpage.app.installUrl)}>Install on an account</button>` : nothing}
  </section>`;
}

function pullsSection() {
  if (!pulls || pulls.signin !== 'done') return nothing;
  return html`<section title="Your open pull requests" badge=${String(pulls.open)}>
    <row title=${pulls.open ? `${pulls.open} open` : 'Nothing open'} subtitle=${pulls.pullsError || `that involve ${pulls.login}`} icon="branch" nav
      @tap=${() => go('pulls')}/>
  </section>`;
}

const root = () => html`<screen title="GitHub" style="list">
    ${err ? html`<section><notice tone="danger" text=${err}/></section>` : nothing}
    ${note ? html`<section><notice tone="ok" text=${note}/></section>` : nothing}
    ${pullsSection()}
    ${signinSection()}
    ${appSection()}
  </screen>`;

// the pull requests (#pulls): newest first, each one's checks and review
function listScreen() {
  const list = pulls?.pulls ?? null;
  return html`<screen title="Pull requests" style="list" refreshable @refresh=${load}>
    ${pulls?.pullsError ? html`<section><notice tone="warn" text=${pulls.pullsError}/></section>` : nothing}
    <section footer=${pulls && pulls.open > (list?.length ?? 0) ? `The ${list.length} updated last of ${pulls.open}.` : undefined}>
      ${list === null ? html`<progress label="loading…"/>` : !list.length ? html`<empty icon="branch" title="Nothing open" text="No open pull request involves you."/>`
        : repeat(list, (p) => prRoute(p), (p) => {
          const k = checksWords(p.checks);
          return html`<row title=${p.title} subtitle=${`${p.repo} #${p.number}, ${k.text}`} icon=${k.icon} tone=${k.tone} nav @tap=${() => go(prRoute(p))}/>`;
        })}
    </section>
  </screen>`;
}

// one pull request (#pr=<owner>/<repo>/<n>): what the card read of it, and the way to GitHub
function prScreen(r) {
  const [, repo, n] = /^pr=(.+)\/(\d+)$/.exec(r) || [];
  const p = (pulls?.pulls || []).find((x) => x.repo === repo && String(x.number) === n);
  if (!p) {
    return html`<screen title=${repo ? `${repo} #${n}` : 'Pull request'} style="form"><section>
      ${pulls === null ? html`<progress label="loading…"/>` : html`<notice tone="muted" text="Not among your newest open pull requests: merged, closed, or older."/>`}
    </section></screen>`;
  }
  const k = checksWords(p.checks);
  const rv = REVIEW[p.review];
  return html`<screen title=${`#${p.number}`} subtitle=${p.repo} style="form" refreshable @refresh=${load}>
    <section title=${p.title}>
      <row title="Checks" detail=${k.text} icon=${k.icon} tone=${k.tone}
        subtitle=${p.checks.total ? `${p.checks.passed} of ${p.checks.total} passed` : undefined}/>
      ${(p.checks.failing || []).map((f) => html`<row title=${f} detail="failed" tone="danger" icon="error" mono="title"/>`)}
      <row title="Review" detail=${rv ? rv[0] : 'none asked'} tone=${rv ? rv[1] : 'muted'}/>
      ${p.author ? html`<row title="By" detail=${p.author}/>` : nothing}
      ${p.draft ? html`<row title="Draft" detail="not ready for review" tone="muted"/>` : nothing}
    </section>
    <section>
      ${p.url ? html`<button role="primary" icon="external" @tap=${() => native.open(p.url).catch((e) => { err = e.message; paint(); })}>Open on GitHub</button>
        <button icon="copy" copy=${p.url}>Copy the link</button>` : nothing}
    </section>
  </screen>`;
}

// go: an address of this view — #signin (this screen), #pulls, #pr=<owner>/<repo>/<n>
function go(r) {
  route = String(r || '').replace(/^#/, '');
  try { globalThis.history?.replaceState?.(null, '', route ? '#' + route : globalThis.location.pathname + globalThis.location.search); } catch { /* sandboxed */ }
  paint();
}

function paint() {
  const stack = route === 'pulls' ? [listScreen()] : route.startsWith('pr=') ? [listScreen(), prScreen(route)] : [];
  if (!stack.length) { render(root()); return; }
  render(html`<nav @pop=${(e) => { go((Number(e.depth) || 1) >= 2 ? 'pulls' : ''); }}>${root()}${stack}</nav>`);
}

globalThis.addEventListener?.('hashchange', () => { route = (globalThis.location.hash || '').replace(/^#/, ''); paint(); });
native.on('changed', load);
paint();
load();
