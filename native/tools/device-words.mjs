// native/tools/device-words.mjs — a coding agent's device-code sign-in
// (Codex's "Sign in with ChatGPT") as the web's card says and decides it
// (web/agent-signin-device.js: DEVICE, devicePage, deviceCodeOf), over a
// corpus, for the Swift port's parity test (XbinCore: DeviceSignInWords,
// DeviceSignInWordsTests). Run after either changes:
//
//   node native/tools/device-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/device-words.json
//
// hack/agent-signin-device.test.mjs fails while the checked-in file differs.
import { installHooks } from '../../hack/xbn/hooks.mjs';

installHooks();
globalThis.window ??= globalThis;
globalThis.HTMLElement ??= class {};
globalThis.customElements ??= { define() {}, get() {} };
globalThis.document ??= { createTreeWalker: () => ({}), createElement: () => ({ content: {} }), createComment: () => ({}), addEventListener() {}, documentElement: {} };
const D = await import(new URL('../../web/agent-signin-device.js', import.meta.url).href);
const O = await import(new URL('../../web/agent-signin-own.js', import.meta.url).href);
const S = await import(new URL('../../web/agent-signins.js', import.meta.url).href);

// Codex's catalog entry (GET /agent/providers `device`), as sdk/acp's providers.go writes it
const codex = { method: 'chat-gpt-device-code', label: 'Sign in with ChatGPT', page: 'https://auth.openai.com/codex/device', ttl: 900 };
const PAGES = ['https://auth.openai.com/codex/device', 'http://auth.openai.com/codex/device', 'https://auth.openai.com/codex/device?x=1',
  'https://auth.openai.com/codex/device#x', 'https://auth.openai.com/codex/device/', 'https://auth.openai.com:443/codex/device',
  'https://user@auth.openai.com/codex/device', 'https://auth.openai.com.evil.example/codex/device', 'https://evil.example/https://auth.openai.com/codex/device',
  'https://AUTH.openai.com/codex/device', 'https://auth.openai.com/codex/%64evice', ' https://auth.openai.com/codex/device', 'https://auth.openai.com/codex/../codex/device', ''];
const MESSAGES = ['Sign in to ChatGPT and enter this code: ABCD-12345', 'Sign in to ChatGPT and enter this code: ', 'Open https://x and enter it',
  'code: <a href=x>', 'code: ABC', 'Enter code FAKE-1234 at https://example.invalid/device', 'a: b: WXYZ-9876'];

export const deviceWords = {
  device: codex,
  where: D.DEVICE.where('Codex'),
  starting: D.DEVICE.starting('Codex'),
  waiting: D.DEVICE.waiting,
  open: D.DEVICE.open, copyLink: D.DEVICE.copyLink, copyCode: D.DEVICE.copyCode, copied: D.DEVICE.copied, codeLabel: D.DEVICE.codeLabel,
  lifetimes: [900, 600, 60, 30, 0, null].map((ttl) => ({ ttl, words: D.DEVICE.lifetime(ttl) })),
  notRecognised: D.DEVICE.notRecognised(codex.page),
  done: D.DEVICE.done('Codex'),
  failed: [['the code expired before the sign-in finished', D.DEVICE.failed('the code expired before the sign-in finished')], ['', D.DEVICE.failed('')]].map(([why, words]) => ({ why, words })),
  cancelled: D.DEVICE.cancelled,
  pages: PAGES.map((url) => ({ url, link: D.devicePage(codex, url) })),
  codes: MESSAGES.map((message) => ({ message, code: D.deviceCodeOf(message) })),
  // Settings' row of a CLI's own login in the person's home (agent-signin-own.js ownWords)
  own: [{ via: 'chatgpt', wins: true }, { via: 'chatgpt', wins: false }, { via: '', wins: false }].map((own) => { const w = O.ownWords(own, 'Codex'); return { own, text: w.text, title: w.tip }; }),
  // who can have a ChatGPT workspace access token, said where one is pasted (agent-signins.js)
  accessTokenWho: S.ACCESS_TOKEN_WHO,
};

export default deviceWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(deviceWords, null, 1)}\n`);
