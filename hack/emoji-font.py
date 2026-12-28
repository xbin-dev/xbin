#!/usr/bin/env python3
"""hack/emoji-font.py: the workspace's emoji font (web/vendor/fonts/openmoji-black.woff2)
from OpenMoji's own black font. `hack/vendor.sh emoji-font` runs it, in a venv of its own.

    emoji-font.py <OpenMoji-black-glyf.woff2> <emoji, one a line> <out.woff2>

OpenMoji's font joins a sequence only as it is fully written, with U+FE0F where
Unicode has it. A browser takes U+FE0F as a wish for a colour font, and gives such
an emoji to the system's, whatever family is asked for. So the chrome writes an
emoji without it and without a skin tone (web/emoji-model.js plain()), and this
cut joins those: one drawing for each emoji of the list, a rule for each sequence,
and nothing else of the font (skin tones, which the black set draws alike, brand
marks). Left to the system's font too: what this one has no drawing for, a blank,
and the flags, which are empty frames here, one like the other. CC BY-SA 4.0 as OpenMoji is: fonts/LICENSE-openmoji.txt.
"""
import io
import sys

import uharfbuzz as hb
from fontTools import subset
from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.feaLib.builder import addOpenTypeFeaturesFromString
from fontTools.ttLib import TTFont


def plain(e):
    return "".join(c for c in e if c not in "\ufe0e\ufe0f" and not 0x1F3FB <= ord(c) <= 0x1F3FF)


def shaper(font):
    b = io.BytesIO()
    flavor, font.flavor = font.flavor, None
    font.save(b)
    font.flavor = flavor
    h = hb.Font(hb.Face(b.getvalue()))
    order = font.getGlyphOrder()

    def shape(text):
        buf = hb.Buffer()
        buf.add_str(text)
        buf.guess_segment_properties()
        hb.shape(h, buf)
        return [order[i.codepoint] for i, p in zip(buf.glyph_infos, buf.glyph_positions) if p.x_advance or not i.codepoint]
    return shape


src, listed, out = sys.argv[1:]
emoji = [e for e in open(listed, encoding="utf-8").read().split("\n") if e]
font = TTFont(src, recalcTimestamp=False)
whole = shaper(font)
drawn = {}
for e in emoji:
    g = whole(e)
    if len(g) != 1 or g[0] == ".notdef":
        sys.exit(f"emoji-font: {e!r} is not one drawing of this font: {g}")
    if drawn.setdefault(plain(e), g[0]) != g[0]:
        sys.exit(f"emoji-font: {plain(e)!r} would be two drawings")

# left to the system's: a blank, and every flag of a country, a region or a movement (the black flag with
# them: with it here, a browser takes the regions' flags, which are built on it, for that one)
def is_flag(p):
    return any(0x1F1E6 <= ord(c) <= 0x1F1FF or 0xE0020 <= ord(c) <= 0xE007F for c in p) or p.startswith("\U0001F3F3\u200d") or p[0] == "\U0001F3F4"


glyphs, left = font.getGlyphSet(), []
for p, g in list(drawn.items()):
    pen = DecomposingRecordingPen(glyphs)
    glyphs[g].draw(pen)
    if is_flag(p) or not pen.value:
        left.append(p)
        del drawn[p]

cmap = font.getBestCmap()
missing = sorted({f"U+{ord(c):04X}" for p in drawn for c in p if ord(c) not in cmap})
if missing:
    sys.exit(f"emoji-font: no glyph for {missing}")
opt = subset.Options(layout_features=[], hinting=False, notdef_outline=True, glyph_names=False, name_IDs=[0, 1, 2, 3, 4, 5, 6, 13, 14], recalc_timestamp=False)
cut = subset.Subsetter(opt)
cut.populate(glyphs=set(drawn.values()), unicodes={ord(c) for p in drawn for c in p})
cut.subset(font)

rules = [f"  sub {' '.join(cmap[ord(c)] for c in p)} by {g};" for p, g in sorted(drawn.items()) if len(p) > 1]
addOpenTypeFeaturesFromString(font, "languagesystem DFLT dflt;\nfeature ccmp {\n" + "\n".join(rules) + "\n} ccmp;\n")
font.flavor = "woff2"
font.save(out)

mine = shaper(TTFont(out, recalcTimestamp=False))
bad = [p for p in drawn if len(mine(p)) != 1 or ".notdef" in mine(p)]
if bad:
    sys.exit(f"emoji-font: not one drawing after the cut: {bad[:20]}")
print(f"emoji-font: {len(drawn)} drawings, {len(rules)} sequences, {len(open(out, 'rb').read())} bytes; the system's: {len(left)} ({' '.join(left[:4])} ...)")
