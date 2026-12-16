// A native view that draws nothing for a minute (XbinMobileScreensTests,
// D348): the app shows "Still loading" and the reason after about 6 s and
// offers the web page — it must never switch to it by itself.
import { html, render } from '/vendor/xb-native.js';

setTimeout(() => render(html`<screen title="Slow" style="list"><section><row title="Drawn at last"/></section></screen>`), 60000);
