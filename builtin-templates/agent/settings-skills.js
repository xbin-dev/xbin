// settings-skills.js — Settings → Skills: the skill library, a line each,
// and one skill in a form of its own. The form is kept as it is typed
// (ctx.drafts) until it is saved or cancelled, so nothing typed is lost to a
// click beside the dialog.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { docOf } from './model/settings.js';
import { prettyBtn } from './pretty-open.js'; // Show Pretty (D364)
import { pageTpl } from './settings-ui.js';

const LANES = { web: 'web only', private: 'internal only' };
const day = (s) => (s ? new Date(s * 1000).toLocaleDateString() : '');

export async function pageSkills(box, ctx) {
  let list = [], err = '';
  const draft = () => ctx.drafts.get('skills');
  const paint = () => { if (box.isConnected) render(draft() ? formTpl() : listTpl(), box); ctx.frame(); };
  const edit = (s) => { ctx.drafts.set('skills', { orig: s ? s.name : '', name: s ? s.name : '', description: s ? s.description || '' : '', content: s ? s.content || '' : '', dirty: false, err: '' }); paint(); };
  const drop = () => { ctx.drafts.delete('skills'); paint(); };
  const load = async () => { list = await actions.skills(); };

  async function del(s) {
    if (!confirm(`Delete skill "${s.name}"?`)) return;
    err = '';
    try { await actions.deleteSkill(s.name); await load(); } catch (e) { err = e.message; }
    paint();
  }
  async function save(e) {
    e.preventDefault();
    const f = draft(), name = f.name.trim();
    f.err = !name ? 'It needs a name.' : !f.content.trim() ? 'It needs content.' : '';
    if (f.err) return paint();
    try {
      await actions.saveSkill({ name, description: f.description.trim(), content: f.content });
      if (draft() === f) ctx.drafts.delete('skills');
      await load();
    } catch (x) { f.err = x.message; }
    paint();
  }

  const listTpl = () => pageTpl('skills', html`${err ? html`<div class="err" role="alert">${err}</div>` : nothing}
    ${list.length ? list.map((s) => html`<div class="srow" data-skill=${s.name}><span class="nm mono">${s.name}</span>
      <span class="grow" data-tip=${s.description || nothing}>${s.description || ''}</span>
      ${s.owner ? html`<span class="badge" data-tip=${`Learned in a conversation of ${s.owner}. Only their conversations see it.`}><bx-icon name="person"></bx-icon>${s.owner}</span>` : nothing}
      ${s.lane ? html`<span class="badge" data-tip="Learned in that kind of conversation, and offered in no other.">${LANES[s.lane] || LANES.private}</span>` : nothing}
      <span class="muted">${day(s.updated)}</span>
      <button class="btn ghost btnsm" data-sk=${s.name} @click=${() => edit(s)}>Edit</button>
      <button class="btn ghost btnsm dng" data-skdel=${s.name} @click=${() => del(s)}>Delete</button></div>`) : html`<div class="snone" id="skills-none">No skills yet.</div>`}`, {
    tip: 'How to do something, written down for the agent. It reads one when the work calls for it; Learn skill in a conversation writes one.',
    actions: html`<button class="btn ghost btnsm" id="sk-new" @click=${() => edit(null)}><bx-icon name="plus"></bx-icon>New skill</button>`,
  });

  function formTpl() {
    const f = draft();
    const set = (k) => (e) => { f[k] = e.target.value; if (!f.dirty) { f.dirty = true; ctx.frame(); } };
    return pageTpl('skills', html`<form class="sform skform" id="skform" @submit=${save}>
      <div class="g3"><div class="field"><label for="sk-name">Name</label><input id="sk-name" class="mono" .value=${f.name} ?readonly=${!!f.orig} @input=${set('name')} placeholder="weekly-report" autocomplete="off"></div>
        <div class="field" style="grid-column: span 2"><label for="sk-desc" data-tip="What the agent chooses it by." data-tip-doc=${docOf('skills')}>Description</label><input id="sk-desc" .value=${f.description} @input=${set('description')} autocomplete="off"></div></div>
      <div class="field"><label for="sk-content">Content ${prettyBtn(() => f.content, 'Skill content')}</label><textarea id="sk-content" class="mono" rows="18" .value=${f.content} @input=${set('content')}></textarea></div>
      </form>`, { title: f.orig || 'New skill', back: drop, actions: html`
      ${f.err ? html`<span class="err" id="sk-err" role="alert">${f.err}</span>` : nothing}
      <button type="button" class="btn ghost btnsm" id="sk-cancel" @click=${drop}>Cancel</button><button class="btn btnsm" id="sk-save" form="skform">Save skill</button>` });
  }

  await load();
  ctx.onPaint(box, paint);
  paint();
}
