// model/docs.js — the documents the agent's document tools read (D201:
// doc_read — PDF, Word, Excel, PowerPoint, CSV; doc_view — a scan's pages),
// for the words a file's screen says about it (web conv-files.js,
// native/tools.js).
const DOC = /\.(pdf|docx|docm|xlsx|xlsm|pptx|pptm|csv|tsv)$/i;
const DOC_MIME = /^(application\/pdf|text\/csv|application\/vnd\.openxmlformats-officedocument\.)/;

const isScan = (path, mime) => /\.tiff?$/i.test(String(path || '')) || mime === 'image/tiff';
export const isDoc = (path, mime) => DOC.test(String(path || '')) || DOC_MIME.test(String(mime || ''));

// whoReads: what the agent does with an attachment, in the file screen's words.
export const whoReads = (path, mime, img) =>
  (img ? 'sees it with file_view' : isDoc(path, mime) ? 'reads it with doc_read' : isScan(path, mime) ? 'sees its pages with doc_view' : 'can list it but not read it as text');
