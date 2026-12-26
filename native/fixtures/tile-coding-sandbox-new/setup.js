// The manager this fixture talks to: the template's own fake backend with an
// operator's day in it (test/stub.mjs, test/demo.mjs), in place of routes.
import { STUB } from '../../../builtin-templates/coding-sandbox/test/stub.mjs';
import { demo } from '../../../builtin-templates/coding-sandbox/test/demo.mjs';

STUB(demo(Date.now()));
