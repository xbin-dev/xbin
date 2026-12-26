// native.js — the webhooks tile in the xbin app: what came in, as an inbox,
// and the endpoints it came in on (native/main.js), with the tile's card
// (card.js). An app from before the lists of D419 gets the view it had.
import { native } from '/vendor/xb-native.js';
import './card.js';

import(native.supports('row', 5) ? './native/main.js' : './native/before.js');
