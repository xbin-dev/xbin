// file-pane.js — a file's view (file-view.js) in the pane beside the chat,
// where a report is shown: a workbook from Files or from the line the chat
// has for one the agent wrote (D442). agent.js has the pane; this has what
// stands in it while it shows a file.
import { fileIcon } from './model/file-views.js';
import { makeView } from './file-view.js';

/** makeFilePane($, current): current() shows the file as it is now, where the version shown isn't kept any more. */
export function makeFilePane($, current) {
  let view = null, at = '';
  const drop = () => { if (view) { view.close(); view.el.remove(); } view = null; at = ''; $('prev-dl').hidden = true; $('prev-icon').classList.remove('fplay'); $('main').classList.remove('prev-file'); };
  return {
    drop,
    /**
     * show(run, f, given): file f of a run; the same one again, at another
     * version, keeps its place. given: the view the panel had of it, which goes
     * on here as it is. → a promise of why it isn't shown, null when it is.
     */
    show(run, f, given = null) {
      const key = `${run} ${f.path}`;
      if (given || !view || at !== key) {
        drop();
        view = given || makeView(run, f);
        if (!view) return Promise.resolve(new Error('it has no view'));
        at = key;
        Object.assign(view.host, { current, keys: () => $('preview').focus({ preventScroll: true }) });
        // (moved where the browser can: a document's frame that is taken out and put elsewhere begins anew, at its first page)
        const body = $('preview').querySelector('.pbody');
        try { body.moveBefore(view.el, null); } catch { body.append(view.el); }
      }
      $('prevframe').hidden = $('prev-src').hidden = $('prev-zoom').hidden = true;
      $('prev-dl').hidden = false;
      $('main').classList.add('prev-file');
      $('prev-icon').setAttribute('name', fileIcon(f) || 'doc');
      $('prev-icon').classList.toggle('fplay', fileIcon(f) === 'play');
      if (!given) return view.load(f);
      view.moved();
      return Promise.resolve(null);
    },
    /** focus(): the keys are the view's; the pane's own where it takes none. */
    focus() { if (!(view && view.focus())) $('preview').focus({ preventScroll: true }); },
  };
}

/** docFile(det): the workbook a render step names (sheet_write's: det.doc, the version it wrote) as a file to show; null: it names another document. */
export const docFile = (det) => (/\.xlsx$/i.test((det && det.doc) || '')
  ? { path: det.doc, version: det.docVersion || 0, bytes: det.docBytes || 0, mime: det.docMime || '', binary: true } : null);
