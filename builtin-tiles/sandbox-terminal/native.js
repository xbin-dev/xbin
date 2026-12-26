// native.js — sandbox-terminal in the xbin app: the sandboxes, what runs in
// them, a terminal that has the screen, SSH keys (native/main.js), with the
// tile's card (card.js). An app from before the lists of D419 gets the view
// it had.
import { native } from '/vendor/xb-native.js';
import './card.js';

import(native.supports('row', 5) ? './native/main.js' : './native/before.js');
