/**
 * assist/connector.js — the editor assistant's calls to the workspace's LLM
 * connector (D287, /docs/protocol/llm.md), and the words a person reads
 * when the connector says no.
 *
 *   const c = connector({tile: 'apps/x'});      // fetch by default: the
 *   const ans = await c.chat(body, {signal, onEvent});   // person's session
 *   const {options, value, windowOf} = modelChoices((await c.models()).data);
 *   refusal(err) → {text, admin, link, retry, pick}
 *
 * Every call is the person's own (their session cookie: the tile window is
 * xbin's chrome) and names the tile it is for in `X-XBin-LLM-Tile`, so the
 * connector can admit and meter it as the person working on that tile
 * (D287). No key is ever handled here. Pure apart from fetch, which a
 * caller may hand in (hack/assist-stream.test.mjs does).
 */
import { readChat, errorOf, LLMError } from './stream.js';

export const LLM_BASE = '/api/xbin/llm';
export const CHAT_PATH = '/v1/chat/completions';
export const TILE_HEADER = 'X-XBin-LLM-Tile';
export const LLM_PAGE = '/xbin/llm';

// a header value fetch takes as is (a tile path always is)
const headerSafe = (s) => /^[\x21-\x7e]{1,1024}$/.test(String(s || ''));

/**
 * connector({tile, fetch}): the calls, each carrying the tile's header.
 *   chat(body, {signal, onEvent}) → ChatAnswer   (stream.js; throws LLMError)
 *   models()  → {ok, data: [model], error}       GET /llm/v1/models
 *   status()  → {ok, data, error}                GET /llm (the connector as the caller meets it)
 */
export function connector({ tile = '', fetch: f = null } = {}) {
  const fetcher = f || ((...a) => globalThis.fetch(...a));
  const headers = (extra) => ({ Accept: 'application/json', ...(headerSafe(tile) ? { [TILE_HEADER]: tile } : {}), ...extra });
  async function getJSON(path) {
    try {
      const r = await fetcher(LLM_BASE + path, { method: 'GET', credentials: 'same-origin', headers: headers() });
      if (!r.ok) return { ok: false, status: r.status, data: null, error: await errorOf(r) };
      return { ok: true, status: r.status, data: await r.json(), error: null };
    } catch (e) {
      return { ok: false, status: 0, data: null, error: new LLMError('assist_unreachable', String((e && e.message) || e)) };
    }
  }
  return {
    tile,
    async chat(body, opts = {}) {
      const { signal = null, onEvent } = opts;
      const wire = { ...body, stream: true, stream_options: { ...(body.stream_options || {}), include_usage: true } };
      let res;
      try {
        res = await fetcher(LLM_BASE + CHAT_PATH, {
          method: 'POST', credentials: 'same-origin', signal,
          headers: headers({ 'Content-Type': 'application/json', Accept: 'text/event-stream' }),
          body: JSON.stringify(wire),
        });
      } catch (e) {
        if (signal && signal.aborted) throw new LLMError('assist_stopped', 'stopped');
        throw new LLMError('assist_unreachable', String((e && e.message) || e));
      }
      if (!res.ok) throw await errorOf(res);
      return readChat(res, { signal, onEvent });
    },
    models: () => getJSON('/v1/models'),
    status: () => getJSON(''),
  };
}

// ---- models -----------------------------------------------------------------------------

// the members an OpenAI-compatible list may carry a model's context window in — the connector's own
// first (contextWindow: an admin's window, which wins over the provider's, or the provider's under its name)
const WINDOW_KEYS = ['contextWindow', 'context_length', 'context_window', 'max_context_length', 'max_model_len', 'max_input_tokens'];
function windowOfEntry(m) {
  if (!m || typeof m !== 'object') return 0;
  for (const k of WINDOW_KEYS) if (Number(m[k]) > 0) return Number(m[k]);
  if (m.top_provider && Number(m.top_provider.context_length) > 0) return Number(m.top_provider.context_length);
  return 0;
}

/**
 * modelChoices(list, saved): the model picker's options from GET
 * /llm/v1/models' data — the workspace's default first ("Default (<its
 * model>)", value xbin/default: an admin's change of the default reaches
 * this conversation), then every other model as listed — and the value to
 * start on: `saved` when it is still listed, else the default, else the
 * first model. windowOf(id): the model's context window in tokens (0 not
 * known; an alias reads its target's).
 */
export function modelChoices(list, saved = '') {
  const data = (Array.isArray(list) ? list : []).filter((m) => m && typeof m.id === 'string' && m.id);
  const byId = new Map(data.map((m) => [m.id, m]));
  const dflt = byId.get('xbin/default');
  const options = [];
  if (dflt) options.push({ value: dflt.id, name: `Default (${dflt.alias_of || 'the workspace’s'})` });
  for (const m of data) if (m !== dflt) options.push({ value: m.id, name: m.alias_of ? `${m.id} (${m.alias_of})` : m.id });
  const value = saved && byId.has(saved) ? saved : dflt ? dflt.id : options.length ? options[0].value : '';
  const windowOf = (id) => {
    const m = byId.get(id);
    if (!m) return 0;
    return windowOfEntry(m) || (m.alias_of ? windowOfEntry(byId.get(m.alias_of)) : 0);
  };
  return { options, value, windowOf };
}

// ---- refusals in words ----------------------------------------------------------------------

const QUOTA_WORDS = { tokensPerDay: 'tokens per day', tokensPerMonth: 'tokens per month', costPerDay: 'spending per day', costPerMonth: 'spending per month' };
function quotaWords(q) {
  if (!q || !q.quota) return 'your limit';
  const [who, name] = String(q.quota).split(/\.(?=[^.]+$)/);
  const what = QUOTA_WORDS[name] || name || 'a limit';
  const whose = who === 'workspace' ? 'the workspace’s' : who === 'user' || who === 'default' ? 'your' : who.startsWith('org:') ? 'your organisation’s' : 'your';
  return `${whose} ${what}`;
}
function when(iso) {
  const t = Date.parse(iso || '');
  if (!Number.isFinite(t)) return '';
  const d = new Date(t);
  return ` It resets ${d.toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' })}.`;
}

/** toolsRefused(err): an upstream that refused the request's tools — the model can't call functions. */
export function toolsRefused(err) {
  if (!err || err.phase !== 'before' || ![400, 404, 422, 500, 501].includes(err.status)) return false;
  if (String(err.code).startsWith('xbin_')) return false;
  const s = `${err.detail} ${err.param}`;
  return /\btools?\b|tool[_ ]?(choice|call|use)|function[_ ]?call/i.test(s) && /support|enable|not allowed|unknown|unrecognized|invalid|requires|flag/i.test(s);
}

/**
 * refusal(err): what a person reads when a call failed — {text, admin
 * (what an admin changes, '' when nothing), link (the LLM page, when an
 * admin acts there), retry (trying again may work), pick (another model may
 * work), code}. Every connector code /docs/protocol/llm.md lists, an
 * upstream's refusal of tools, a stop and a dropped stream.
 */
export function refusal(err) {
  const e = err instanceof LLMError ? err : new LLMError('assist_error', String((err && err.message) || err || 'error'));
  const r = (text, more = {}) => ({ code: e.code, text, admin: '', link: '', retry: false, pick: false, ...more });
  const admin = (text, adminText, more = {}) => r(text, { admin: adminText, link: LLM_PAGE, ...more });
  if (toolsRefused(e)) return r('This model can’t use tools, so the assistant can’t read or change files with it. Pick another model. Ctrl+K edits in the editor need no tools and still work.', { pick: true });
  switch (e.code) {
    case 'assist_stopped': return r('Stopped.');
    case 'assist_dropped': return r('The answer broke off before it was complete. Send again to retry.', { retry: true });
    case 'assist_unreachable': return r('xbind can’t be reached. Check the connection, then send again.', { retry: true });
    case 'assist_bad_answer': return r('The model’s answer could not be read.', { retry: true, pick: true });
    case 'xbin_llm_people_off':
      // the tile didn't admit the call (D287): why, from the connector's words
      if (/need terminal level on it/.test(e.detail)) return admin('The assistant needs terminal access to this tile, and you don’t have it.', 'An admin can give you terminal access to the tile, or let everyone use the model on the LLM page.');
      if (/doesn't offer its LLM connector to coding agents/.test(e.detail)) return admin('The workspace’s language model is off for coding agents, and so for the assistant.', 'An admin turns it on (bx llm sessions agents=on), or lets everyone use the model on the LLM page.');
      return admin('You can’t use the workspace’s language model from here.', 'An admin can let coding agents use it, or let people call it, on the LLM page.');
    case 'xbin_llm_disabled': return admin('The workspace’s language model is switched off.', 'An admin turns it on on the LLM page.');
    case 'xbin_llm_not_configured': return admin('No language model is set up in this workspace.', 'An admin adds a provider on the LLM page.');
    case 'xbin_llm_no_default': return admin('No default model is set. Pick a model.', 'An admin can set a default on the LLM page.', { pick: true });
    case 'xbin_llm_busy': return admin('You have too many model calls running. Wait a moment, then send again.', 'An admin can allow more calls at once on the LLM page.', { retry: true });
    case 'xbin_llm_quota_exceeded': return admin(`You reached ${quotaWords(e.quota)}.${when(e.quota && e.quota.resets)}`, 'An admin can raise it on the LLM page.');
    case 'xbin_llm_policy': return r('This tile’s organisation doesn’t allow this model. Pick another.', { admin: 'An admin can change the organisation’s model rules.', pick: true });
    case 'xbin_llm_edge': return r('This deployment of the tile may not call the model.');
    case 'model_not_found': return r('That model isn’t offered any more. Pick another.', { pick: true });
    case 'xbin_llm_model': case 'xbin_llm_ambiguous_model': case 'xbin_llm_alias_loop':
      return admin('That model name can’t be used. Pick another.', 'An admin checks the models and aliases on the LLM page.', { pick: true });
    case 'xbin_llm_upstream_auth': return admin('The model’s provider refused the workspace’s key.', 'An admin checks the provider on the LLM page.');
    case 'xbin_vault_sealed': return admin('The workspace’s vault is locked, so the provider’s key can’t be read.', 'An admin unlocks the vault.');
    case 'xbin_llm_upstream_key': return admin('The model’s provider has no key set.', 'An admin sets it on the LLM page.');
    case 'xbin_llm_upstream_unreachable': return admin('The model’s provider can’t be reached right now. Send again later.', 'If it lasts, an admin checks the provider on the LLM page.', { retry: true });
    case 'xbin_llm_upstream_timeout': return r('The model’s provider didn’t answer in time. Send again.', { retry: true });
    case 'xbin_llm_body': return r('The conversation is too large to send. Start a new chat.');
    case 'invalid_api_key': return r('You are signed out. Sign in again, then send.');
  }
  if (e.status === 404 && /^assist_http_/.test(e.code)) return r('This xbind has no language model connector.');
  if (e.status === 429) return r(`The model’s provider is busy or at its limit: ${clip(e.detail)}`, { retry: true });
  if (e.status === 400 && /context|too long|maximum|tokens/i.test(e.detail)) return r(`The conversation is too long for this model: ${clip(e.detail)} Start a new chat, or pick a model with more room.`, { pick: true });
  return r(`The model’s provider answered: ${clip(e.detail || e.code)}`, { retry: e.status >= 500 || e.phase === 'during' });
}

const clip = (s, n = 240) => { const t = String(s || '').replace(/\s+/g, ' ').trim(); return t.length > n ? t.slice(0, n - 1) + '…' : t; };
