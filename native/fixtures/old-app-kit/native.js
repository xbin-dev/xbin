// old-app-kit — an app released before D350 (data.json caps: the vocabulary
// before the kit, widgets but no `cards`) shows the card of card-ops, a tile
// written for the kit without supports(): every kit primitive and every new
// prop the card uses is reported unsupported for the widget (target
// "widget"), so that app shows its standard card — never half of this one
// — and the tile's screen is not touched (tree.md §15). An app with the kit
// at an older revision gets the same message about the newer prop, and says
// "Update the xbin app to show this tile's newest card" over its kept copy.
import '../card-ops/native.js';
