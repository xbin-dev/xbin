// native.js — the egress approver in the xbin app: what asks for the
// internet, to be answered as fast as mail, and the rules made so far
// (native/main.js), with the tile's card (card.js). An app from before the
// lists of D419 gets the view it had.
import { native } from '/vendor/xb-native.js';
import './card.js';

import(native.supports('row', 5) ? './native/main.js' : './native/before.js');
