// native.js — scm-github in the xbin app (docs/native.md): your GitHub as an
// inbox. What waits for you first (reviews asked of you, your own that fail,
// were answered or can be merged), then your other open pull requests and
// issues; one of them with its checks, reviews, files and what was said, and
// the one thing to do about it now in its bottom bar.
//
//   model/inbox.js, model/pull.js   words and decisions, pure (hack/scm-github-native.test.mjs)
//   native/state.js                 what is shown, what is asked of the backend, what a tap does
//   native/list.js, pull.js, files.js, issue.js, write.js, signin.js, settings.js   the screens
//   native/plain.js                 the view of an app from before those controls (native/compat.js)
//
// All of it is the person's own page in their own partition, with their own
// GitHub sign-in (API.md §10): setup and policy are the web page's.
// Addresses: #pulls (the list), #signin, #pr=<owner>/<repo>/<n>, #issue=….
// Its card is card.js, imported so a runtime opened for the whole tile draws it too.
import './card.js';
import { modern } from './native/compat.js';
import * as app from './native/app.js';
import * as plain from './native/plain.js';

(modern() ? app : plain).start();
