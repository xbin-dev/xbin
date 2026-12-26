// native/compat.js — which view an app gets: the inbox (native/app.js) needs
// controls of 2026-12 (chips, a pager, menus whose tap is a button's, sheets
// as tall as what they hold); an app before them gets the short view it
// always had (native/plain.js): the sign-in and the open pull requests.
import { native } from '/vendor/xb-native.js';

const NEEDS = [['split', 2], ['picker', 4], ['pager'], ['menu', 3], ['sheet', 3], ['toolbar', 3], ['empty', 2], ['notice', 2]];
export const modern = () => NEEDS.every(([name, rev]) => native.supports(name, rev));
export const can = (name) => !!native.supports(name);
