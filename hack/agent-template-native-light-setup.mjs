// hack/agent-template-native-light-setup.mjs — the setup of agent-template-
// native-light.test.mjs: the fake backend of the native tests
// (builtin-templates/agent/test/native-stub.mjs), with the vocabulary's
// words for a picture's size (D416: `image` revision 2, `message` 3) put in
// where this checkout's web/ is from before them, so the tests say what the
// view sends whichever it runs on.
import { VOCAB } from '/vendor/xb/vocab.js';
import stub from '../builtin-templates/agent/test/native-stub.mjs';

export default function setup(o) {
  const n = { type: 'number' }, { image, message } = VOCAB.prims;
  if (!image.props.w) Object.assign(image, { rev: 2 }, { props: { ...image.props, w: n, h: n, low: { type: 'string' } } });
  const f = message.props.files.of.shape;
  if (!f.w) Object.assign(f, { w: n, h: n });
  stub(o);
}
export * from '../builtin-templates/agent/test/native-stub.mjs';
