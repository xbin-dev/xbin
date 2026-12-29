// file-pane.js — a file's view (file-view.js) in the pane beside the chat,
// where a report is shown: a workbook from Files or from the line the chat
// has for one the agent wrote (D442). agent.js has the pane; this has what
// stands in it while it shows a file.
import * as actions from './model/actions.js';
import { fileIcon } from './model/file-views.js';
import { makeView } from './file-view.js';

export function makeFilePane($) {
  let view = null, at = '';
  const drop = () => { if (view) { view.close(); view.el.remove(); } view = null; at = ''; $('prev-dl').hidden = true; };
  return {
    drop,
    /** show(run, f): file f of a run; the same one again, at another version, keeps its place. */
    show(run, f) {
      const key = `${run} ${f.path}`;
      if (!view || at !== key) {
        drop();
        view = makeView(run, f);
        if (!view) return false;
        at = key;
        $('preview').querySelector('.pbody').append(view.el);
      }
      $('prevframe').hidden = $('prev-src').hidden = $('prev-zoom').hidden = true;
      $('prev-dl').hidden = false;
      $('prev-icon').setAttribute('name', fileIcon(f) || 'doc');
      view.load(f);
      return true;
    },
  };
}

/**
 * docFile(run, det) → the workbook a render step names (sheet_write's:
 * det.doc, the version it wrote), as a file to show; null: it is another
 * document, or that version isn't kept any more — then the snapshot drawn
 * when it was written is what there is to show.
 */
export async function docFile(run, det) {
  if (!/\.xlsx$/i.test((det && det.doc) || '')) return null;
  const f = { path: det.doc, version: det.docVersion || 0, bytes: det.docBytes || 0, mime: det.docMime || '', binary: true };
  return actions.sheet(run, f.path, f.version ? { v: f.version } : {}).then(() => f, () => null);
}
