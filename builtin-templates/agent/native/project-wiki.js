// native/project-wiki.js — a project's wiki in the app (API-projects.md
// §Project wiki): pages to read. The list is the project screen's Wiki part
// (native/project-board.js), the index first; a page is a screen of the stack
// ('project-wiki-page' {pid, slug}): its markdown, selectable, a link to
// another page opening it over this one. Editing, with a merge on a conflict,
// is the web's (model/features.js DIFFERENCES); agents write it either way.
// The state is model/project-wiki.js (projectWiki(app)).
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, push } from './ui.js';
import { rev } from './caps.js';
import { projectWiki, statsWords, appLinks, slugOfLink, kb } from '../model/project-wiki.js';
import { openUrl } from './projects.js';
import { loadingRows } from './project-acts.js';

const wiki = () => projectWiki(ctx.app);

ext.register({ screen: (s) => (s.kind === 'project-wiki-page' ? pageTpl(s) : null) });

const openPage = (pid, slug) => push({ kind: 'project-wiki-page', pid, slug });
// a page that opens with its own title says it once: the bar has it
const untitled = (body, title) => { const m = /^\s*#\s+(.+?)\s*(?:\n|$)/.exec(body || ''); return m && m[1].toLowerCase() === String(title || '').toLowerCase() ? body.slice(m[0].length) : body; };
const byWords = (who) => (who ? `by ${who}` : '');

/** wikiTpl(s, pv): the pages, or what a search found. */
export function wikiTpl(s, pv) {
  const w = wiki(), st = w.ensure(pv.id), list = st.hits || st.pages;
  if (st.err) return html`<section><notice tone="danger" text=${st.err}/></section>`;
  if (!list.length) return st.loading ? loadingRows(6) : html`<section><empty icon=${st.q ? 'search' : 'book'} title=${st.q ? 'No page matches' : 'No pages yet'}/></section>`;
  return html`<list style="plain"><section footer=${st.stats && !st.hits ? statsWords(st.stats).join(', ') : nothing}>
    ${repeat(list, (x) => x.slug, (x) => html`<row title=${x.title || x.slug} titleLines="1" subtitle=${st.hits ? x.snippet || nothing : [byWords(x.updatedBy), kb(x.size | 0)].filter(Boolean).join(', ')} subtitleLines=${st.hits ? 3 : 1}
      icon=${x.slug === 'index' ? 'home' : 'doc'} detailAt=${x.updatedMs || nothing} detailPlace="title" nav @tap=${() => openPage(pv.id, x.slug)}/>`)}
  </section></list>`;
}

function pageTpl(s) {
  const c = wiki().peek(s.pid, s.slug), pg = c.page;
  if (!pg) return html`<screen title=${s.slug} style="scroll">${c.err ? html`<notice tone="danger" text=${c.err}/>` : html`<skeleton kind="text" lines="9"/>`}</screen>`;
  const go = (e) => { const to = slugOfLink(e.href); if (to) openPage(s.pid, to); else openUrl(e.href); };
  return html`<screen title=${pg.title} style="scroll" refreshable @refresh=${() => { wiki().reread(s.pid, s.slug); }}>
    <toolbar><button icon="share" @tap=${() => globalThis.xbin.native.share({ text: pg.body })}>Share</button></toolbar>
    ${pg.archived ? html`<notice tone="muted" text="Archived"/>` : nothing}
    <markdown source=${appLinks(untitled(pg.body, pg.title))} ?selectable=${rev('markdown', 2)} @link=${go}/>
    <divider/>
    <stack axis="h" gap="s"><text style="footnote" tone="muted">${`Version ${pg.version}${pg.updatedBy ? `, by ${pg.updatedBy}` : ''}`}</text>${pg.updatedMs ? html`<time at=${pg.updatedMs} style="footnote" tone="muted"/>` : nothing}</stack>
    ${(pg.sources || []).length ? html`<text style="footnote" tone="muted" selectable>${`From ${pg.sources.join(', ')}`}</text>` : nothing}
  </screen>`;
}
