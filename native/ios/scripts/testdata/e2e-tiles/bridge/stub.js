// The bridge, played: the template's own fake backend (its tests') with a week
// of Slack behind it, in place of this tile's /api — see xbin.json. The hash
// #play starts a fresh copy instead: the console, nothing said yet; #new one
// that waits for its credentials.
import { stub, demo, playing } from './tile/test/stub.mjs';

window.xbin = { ...window.xbin }; // (the document's own is frozen)
const seed = location.hash === '#play' ? playing() : demo();
if (location.hash === '#new') {
  seed.accounts = seed.status.state.accounts;
  seed.messages = [];
  Object.assign(seed.status, { secretsSet: {}, state: { platform: 'slack', phase: 'needs-secrets', detail: 'App token', accounts: [] } });
}
stub(seed);
