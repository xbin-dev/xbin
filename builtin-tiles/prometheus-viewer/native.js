// native.js — the Prometheus viewer in the xbin app: the graphs one keeps
// side by side, every metric with its figure, one large (native/main.js),
// with the tile's card (card.js). An app from before the lists of D419 gets
// the view it had.
import { native } from '/vendor/xb-native.js';
import './card.js';

import(native.supports('row', 5) ? './native/main.js' : './native/before.js');
