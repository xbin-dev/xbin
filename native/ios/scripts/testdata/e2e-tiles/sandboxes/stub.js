// The manager, played: the template's own fake backend (its tests') with an
// operator's day in it, in place of this tile's /api — see xbin.json.
import { STUB } from './tile/test/stub.mjs';
import { demo } from './tile/test/demo.mjs';

window.xbin = { ...window.xbin }; // (the document's own is frozen)
STUB(demo(Date.now(), xbin.self));
