// A native view with an inner screen (XbinMobileScreensTests, D348): the
// route is location.hash — `#orders` opens the orders, anything else the
// root — read at start and on hashchange, as every deep link is (D189). Its
// card (widget) says which route it would open.
import { html, render, widget } from '/vendor/xb-native.js';

const route = () => (location.hash || '').replace(/^#/, '');
const paint = () => {
  render(route() === 'orders'
    ? html`<screen title="Orders" style="list"><section><row title="Order 42" detail="open"/><row title="Order 43" detail="shipped"/></section></screen>`
    : html`<screen title="Inner home" style="list"><section><row title="Welcome to the inner tile"/></section></screen>`);
  widget(html`<stack gap="s"><text style="footnote">Two orders</text><row title="Order 42" detail="open"/></stack>`);
};
addEventListener('hashchange', paint);
paint();
