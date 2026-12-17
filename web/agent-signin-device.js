/**
 * agent-signin-device.js — a coding agent's device-code sign-in on its
 * session's card (Codex: "Sign in with ChatGPT"; docs/agent-signins.md →
 * "Codex: sign in with ChatGPT"). The adapter in the session's sandbox signs
 * its CLI in; xbind hands the page and the one-time code to the person who
 * asked, in the answer to their own request alone (POST /term/sessions/<id>/
 * signin/device) — never an event, the history, another viewer. The login
 * lands in the session's home.
 *
 * Here: the calls, the allow-list (a page is a link only when it is the
 * provider's own, exactly — xbind says so in `link` and this checks again),
 * the words (the app says the same: native/tools/device-words.mjs →
 * XbinCore's DeviceSignInWords) and the card's box while a code waits.
 * The page and the code are rendered from that answer alone — never from a
 * model's text, a tile's page or a tool's output.
 */
import { html, nothing } from '/vendor/lit-all.min.js';

const BASE = '/api/xbin/term/sessions/';

/** deviceApi(session, fetchFn?): start | state | cancel → the route's answer, or throws {status, message}. */
export function deviceApi(session, fetchFn = (...a) => fetch(...a)) {
  const url = `${BASE}${encodeURIComponent(session)}/signin/device`;
  const call = async (method) => {
    let res;
    try { res = await fetchFn(url, { method }); } catch { throw Object.assign(new Error('xbind could not be reached — check the connection and try again.'), { status: 0 }); }
    let data = null;
    try { data = await res.json(); } catch { /* empty */ }
    if (!res.ok) throw Object.assign(new Error((data && data.error) || `the request failed (${res.status})`), { status: res.status });
    return data || {};
  };
  return { start: () => call('POST'), state: () => call('GET'), cancel: () => call('DELETE') };
}

/**
 * devicePage(device, raw): raw is the provider's own device page, exactly
 * (device.page: https, that host, that path — no user part, port, query or
 * fragment, nothing around it). Anything else is shown as text.
 */
export function devicePage(device, raw) {
  const page = device && typeof device.page === 'string' ? device.page : '';
  if (!page || typeof raw !== 'string' || raw !== page) return false;
  try {
    const u = new URL(page);
    return u.protocol === 'https:' && !u.username && !u.password && !u.port && !u.search && !u.hash && u.href === page;
  } catch { return false; }
}

/** deviceCodeOf(message): the code after the adapter's last colon, when it is one ('' otherwise) — as sdk/acp DeviceCodeOf. */
export function deviceCodeOf(message) {
  const s = String(message || ''), i = s.lastIndexOf(':');
  if (i < 0) return '';
  const code = s.slice(i + 1).trim();
  return code.length >= 4 && code.length <= 24 && /^[A-Za-z0-9-]+$/.test(code) ? code : '';
}

/** the words — the app's are the same (device-words.json) */
export const DEVICE = {
  where: (name) => `${name} signs in in your home on this workspace: your sessions on your own tiles and on the tiles you trust share the login, and xbind keeps no copy.`,
  starting: (name) => `Starting ${name}'s sign-in…`,
  waiting: 'Open the sign-in page, sign in, and enter the code there. This card finishes by itself.',
  open: 'Open sign-in page',
  copyLink: 'Copy link',
  copyCode: 'Copy code',
  copied: 'Copied',
  codeLabel: 'One-time code',
  lifetime: (ttl) => `The code works for ${Math.max(1, Math.round((ttl || 900) / 60))} minutes.`,
  notRecognised: (page) => `xbin doesn't recognise this address: it isn't the provider's own sign-in page (${String(page || '').replace(/^https:\/\//, '')}). Don't open it or enter the code there.`,
  done: (name) => `Signed in to ${name}. The login is in your home: your sessions on your own tiles and on the tiles you trust use it.`,
  failed: (why) => `The sign-in didn't finish${why ? `: ${why}` : '.'}`,
  cancelled: 'The sign-in was cancelled.',
};

/** deviceLink(device, st): the waiting code's page is a link — xbind says so and it is the provider's own. */
export const deviceLink = (device, st) => !!(st && st.link && devicePage(device, st.url));

/**
 * deviceBox(el): the card's rows while a code waits — the page (a link, or
 * text and a warning), the code, its lifetime and the CLI's own warning,
 * under the one working mark. el: { device, _st: {url, code, message, link},
 * _copied, _copyCode(), _copy() }.
 */
export function deviceBox(el) {
  const d = el.device || {}, st = el._st || {}, link = deviceLink(d, st);
  const code = st.code || deviceCodeOf(st.message);
  return html`
    <div class="row device bx-working agent" data-device-wait>
      ${link ? html`<a class="go open" href=${st.url} target="_blank" rel="noopener noreferrer">${DEVICE.open}<bx-icon name="popout"></bx-icon></a>
        <button class="copy" @click=${() => el._copy()}><bx-icon name=${el._copied === true ? 'check' : 'copy'}></bx-icon>${el._copied === true ? DEVICE.copied : DEVICE.copyLink}</button>`
        : html`<span class="url-plain" data-unrecognised>${st.url || ''}</span>`}
    </div>
    ${link ? nothing : html`<div class="hint bad" data-unrecognised-why>${DEVICE.notRecognised(d.page)}</div>`}
    <div class="row">
      ${code ? html`<span class="code-label">${DEVICE.codeLabel}</span><output class="devcode" aria-label=${DEVICE.codeLabel}>${code}</output>
        <button class="copy copy-code" @click=${() => el._copyCode(code)}><bx-icon name=${el._copied === 'code' ? 'check' : 'copy'}></bx-icon>${el._copied === 'code' ? DEVICE.copied : DEVICE.copyCode}</button>`
        : html`<span class="hint">${st.message || ''}</span>`}
    </div>
    <div class="hint" data-device-lifetime>${DEVICE.lifetime(d.ttl)}</div>
    ${d.warn ? html`<div class="hint warn" data-device-warn>${d.warn}</div>` : nothing}`;
}
