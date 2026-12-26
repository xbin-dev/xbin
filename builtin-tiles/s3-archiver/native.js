// native.js — the S3 archiver in the xbin app: what is backed up, when, how
// much, and what failed (native/main.js), with the tile's card (card.js).
// An app from before the lists of D419 gets the view it had: the settings.
import { native } from '/vendor/xb-native.js';
import './card.js';

import(native.supports('row', 5) ? './native/main.js' : './native/before.js');
