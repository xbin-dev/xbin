// The bridge this fixture talks to: the template's own played backend with a
// week behind it (test/stub.mjs), in place of routes.
import { stub, demo } from '../../../builtin-templates/agent-messaging-bridge/test/stub.mjs';

stub(demo(Date.now()));
