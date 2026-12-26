// native.js — the chat tile in the xbin app: a chat with a model, the ones
// before it a step back (native/main.js), with the tile's card (card.js). An
// app without the composer's box and the steps gets the view it had.
import { native } from '/vendor/xb-native.js';
import './card.js';

import(native.supports('steps') && native.supports('composer', 5) ? './native/main.js' : './native/before.js');
