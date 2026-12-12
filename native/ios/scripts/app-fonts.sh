#!/usr/bin/env bash
# native/ios/scripts/app-fonts.sh — the app's bundled faces (D185, D305),
# made from the workspace's own (web/vendor/fonts, pinned by hack/vendor.sh),
# so the phone draws the glyphs the web does:
#
#   App/Resources/Fonts/AtkinsonHyperlegibleNext-ExtraBold.ttf   large titles (800)
#   App/Resources/Fonts/AtkinsonHyperlegibleMono-Medium.ttf      terminals, code (500)
#   App/Resources/Fonts/AtkinsonHyperlegibleMono-ExtraBold.ttf   their bold (800)
#   App/Resources/Fonts/JetBrainsMono-Regular.ttf                what Atkinson Mono lacks
#   App/Resources/Fonts/JetBrainsMono-Bold.ttf                   (arrows, Greek, Cyrillic…)
#   App/Resources/Fonts/OFL-*.txt                                the licences (SIL OFL 1.1)
#
# iOS takes TrueType, not WOFF2: each file is decompressed. Atkinson
# Hyperlegible Next and Mono are variable fonts (wght 200-800) split in a
# latin and a latin-ext half (theme.css's unicode-range rules): each half is
# instantiated at the weight the design draws in — the web's cuts, D305:
# titles 800, mono 500 and 800 — (fontTools.varLib.instancer), the two
# halves are merged into one font (fontTools.merge), renamed as that cut
# (the variable font's own names describe its default instance: Mono's says
# ExtraLight), then cleaned with pyftsubset. Atkinson Mono has no ligatures
# to take out.
#
# Atkinson Mono is Latin only (327 characters here). JetBrains Mono stays as
# the terminal's fallback for the rest (XbinFont.monoUIFont: a cascade list
# on the font), as the web's mono stack continues in it. Unscaled, unlike
# the web's "JetBrains Mono Fit": SwiftTerm sets every glyph at its cell and
# draws box drawing, blocks and Powerline separators itself (native/AGENTS.md
# → The faces). It keeps every glyph and feature but its ligatures (`calt`,
# and `liga` should a release add one): the code face draws what was typed,
# `->` and `!=` as two characters, as the web's "liga" 0, "calt" 0 does
# (product-ui 7, D184); SwiftTerm and SwiftUI apply a font's default
# features, so the ligatures can't stay in the file.
#
# PostScript names (XbinFaces in XbinRendererModel/Tokens.swift):
# AtkinsonHyperlegibleNext-ExtraBold, AtkinsonHyperlegibleMono-Medium,
# AtkinsonHyperlegibleMono-ExtraBold, JetBrainsMono-Regular,
# JetBrainsMono-Bold; Info.plist lists the files (UIAppFonts). The same
# bytes every run: the published fonts' own dates, no timestamps of ours.
#
# Needs woff2_decompress and python3 with fontTools 4.x (pyftsubset). Run it
# after hack/vendor.sh changes a font, then commit what changed.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../.." && pwd)
src=$repo/web/vendor/fonts
out=$repo/native/ios/App/Resources/Fonts
for tool in woff2_decompress python3 pyftsubset; do
  command -v "$tool" >/dev/null || { echo "app-fonts: $tool not found" >&2; exit 1; }
done
tmp=$(mktemp -d "${TMPDIR:-/tmp}/app-fonts.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
cp "$src/atkinson-hyperlegible-next.woff2" "$src/atkinson-hyperlegible-next-ext.woff2" \
  "$src/atkinson-hyperlegible-mono.woff2" "$src/atkinson-hyperlegible-mono-ext.woff2" \
  "$src/jetbrains-mono-400.woff2" "$src/jetbrains-mono-700.woff2" "$tmp/"
for f in "$tmp"/*.woff2; do woff2_decompress "$f" >/dev/null; done
mkdir -p "$out"

# Atkinson Hyperlegible: a weight of a family, both halves, as one static font.
python3 - "$tmp" <<'EOF'
import sys
from fontTools.merge import Merger, Options
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer
d = sys.argv[1] + '/'
STYLE = {500: 'Medium', 800: 'ExtraBold'}
for fam, family, weights in (('next', 'Atkinson Hyperlegible Next', (800,)),
                             ('mono', 'Atkinson Hyperlegible Mono', (500, 800))):
    for w in weights:
        style = STYLE[w]
        halves = []
        for half in ('', '-ext'):
            f = TTFont(f'{d}atkinson-hyperlegible-{fam}{half}.ttf')
            created, modified = f['head'].created, f['head'].modified
            f = instancer.instantiateVariableFont(f, {'wght': w}, static=True)
            assert f['OS/2'].usWeightClass == w and 'fvar' not in f, (fam, w)
            p = f'{d}{fam}-{w}{half}.ttf'
            f.recalcTimestamp = False
            f.save(p)
            halves.append(p)
        font = Merger(options=Options(drop_tables=['STAT'])).merge(halves)
        # The cut's names; the variable font's describe its default instance.
        ps = family.replace(' ', '') + '-' + style
        name = font['name']
        version = name.getDebugName(5).removeprefix('Version ')
        for i in (1, 2, 3, 4, 6, 16, 17, 25):
            name.removeNames(nameID=i)
        for i, s in ((1, f'{family} {style}'), (2, 'Regular'), (3, f'{version};NONE;{ps}'),
                     (4, f'{family} {style}'), (6, ps), (16, family), (17, style)):
            name.setName(s, i, 3, 1, 0x409)
        # The published font's own dates, not the merge's: the same bytes every run.
        font['head'].created, font['head'].modified = created, modified
        font.recalcTimestamp = False
        font.save(f'{d}{ps}.ttf')
EOF
for face in AtkinsonHyperlegibleNext-ExtraBold AtkinsonHyperlegibleMono-Medium AtkinsonHyperlegibleMono-ExtraBold; do
  pyftsubset "$tmp/$face.ttf" --unicodes='*' --layout-features='*' --glyph-names --notdef-outline \
    --name-IDs='*' --name-languages='*' --output-file="$out/$face.ttf"
done

# JetBrains Mono: every layout feature the face has, less the ligatures.
features() {
  python3 - "$1" <<'EOF'
import sys
from fontTools.ttLib import TTFont
font = TTFont(sys.argv[1])
tags = {r.FeatureTag for t in ('GSUB', 'GPOS') if t in font for r in font[t].table.FeatureList.FeatureRecord}
print(','.join(sorted(tags - {'calt', 'liga'})))
EOF
}
for face in 400:Regular 700:Bold; do
  in="$tmp/jetbrains-mono-${face%%:*}.ttf"
  pyftsubset "$in" --unicodes='*' --layout-features="$(features "$in")" --glyph-names --notdef-outline \
    --name-IDs='*' --name-languages='*' --output-file="$out/JetBrainsMono-${face#*:}.ttf"
done

# What came out: each cut's weight, names and every character of both
# halves; JetBrains Mono without its ligatures, and no character gone with them.
python3 - "$tmp" "$out" <<'EOF'
import sys
from fontTools.ttLib import TTFont
tmp, out = sys.argv[1], sys.argv[2]
for fam, ps, w in (('next', 'AtkinsonHyperlegibleNext-ExtraBold', 800),
                   ('mono', 'AtkinsonHyperlegibleMono-Medium', 500),
                   ('mono', 'AtkinsonHyperlegibleMono-ExtraBold', 800)):
    f = TTFont(f'{out}/{ps}.ttf')
    want = set(TTFont(f'{tmp}/atkinson-hyperlegible-{fam}.ttf').getBestCmap()) | \
        set(TTFont(f'{tmp}/atkinson-hyperlegible-{fam}-ext.ttf').getBestCmap())
    assert set(f.getBestCmap()) == want, f'{ps}: the character map is not both halves'
    assert f['OS/2'].usWeightClass == w and 'fvar' not in f, f'{ps}: not a static {w}'
    assert f['name'].getDebugName(6) == ps, f'{ps}: PostScript name {f["name"].getDebugName(6)}'
    if fam == 'mono':
        assert {f['hmtx'][g][0] for g in f.getGlyphOrder() if f['hmtx'][g][0]} == {632}, f'{ps}: not one advance'
for w, name in (('400', 'Regular'), ('700', 'Bold')):
    src = TTFont(f'{tmp}/jetbrains-mono-{w}.ttf')
    dst = TTFont(f'{out}/JetBrainsMono-{name}.ttf')
    tags = {r.FeatureTag for r in dst['GSUB'].table.FeatureList.FeatureRecord}
    assert not tags & {'calt', 'liga'}, f'{name}: {sorted(tags)}'
    assert src.getBestCmap() == dst.getBestCmap(), f'{name}: the character map changed'
EOF
cp "$src/OFL-atkinson-hyperlegible-next.txt" "$src/OFL-atkinson-hyperlegible-mono.txt" "$src/OFL-jetbrains-mono.txt" "$out/"
ls -l "$out"
