#!/bin/sh
# Fetches pinned ESM/UMD builds of xbin's frontend dependencies into
# web/vendor/, the workspace's self-hosted fonts into web/vendor/fonts/
# (D184), and CodeMirror 6 — the tile window's editor — into web/vendor/cm/
# (D286). Run from the repo root; commit the results. These are the only
# third-party frontend deps — keep it that way (no-build rule, decision D12).
# `hack/vendor.sh cm` fetches CodeMirror alone (then the pins),
# `hack/vendor.sh emoji` the emoji picker's list and the emoji's font.
set -eu

V="web/vendor"
mkdir -p "$V"

# Pin what was fetched: hack/check-pins.sh verifies the tree against this
# list (a hand-edited vendored file, or a CDN serving different bytes for
# the same version, fails the release preflight). Paths are relative to
# web/vendor/, fonts/ and cm/ included.
pin() {
  (cd "$V" && find . -type f | sed 's|^\./||' | LC_ALL=C sort | xargs sha256sum) > hack/vendor.sha256
}

# --- CodeMirror 6 (D286) ---------------------------------------------------
# No bundle exists to fetch and none is built: each npm package's own ESM
# file — the "module" / exports "import" entry its package.json names,
# unminified, one file a package — is fetched at a pinned version, and its
# bare import specifiers are rewritten to absolute URLs by a text rewrite of
# its import lines (below): '@codemirror/view' → '/vendor/cm/view.js',
# '@lezer/lr' → '/vendor/cm/lezer-lr.js', 'crelt' → '/vendor/cm/crelt.js',
# '@marijn/find-cluster-break' → '/vendor/cm/find-cluster-break.js'. The set
# is closed: cm_check fails the run if any import line of any file names a
# bare specifier or a file that isn't here. Each URL is frozen once shipped
# (docs/compat.md rule 3): a package dropped later keeps its file.
# The long tail of languages is @codemirror/legacy-modes' stream modes,
# one file each under cm/legacy/ (they import only each other, relatively).
# All of it is MIT, by Marijn Haverbeke and others: the licences are
# cm/LICENSE-*.txt.
CM_STATE=6.7.6
CM_VIEW=6.43.15
CM_LANGUAGE=6.13.1
CM_STREAMPARSER=6.0.0
CM_COMMANDS=6.11.1
CM_SEARCH=6.7.2
CM_AUTOCOMPLETE=6.20.4
CM_LANG_GO=6.0.1
CM_LANG_JAVASCRIPT=6.2.5
CM_LANG_HTML=6.4.12
CM_LANG_CSS=6.3.1
CM_LANG_JSON=6.0.2
CM_LANG_MARKDOWN=6.5.2
CM_LANG_PYTHON=6.2.1
CM_LANG_RUST=6.0.2
CM_LANG_YAML=6.1.3
CM_LEGACY=6.5.5
LEZER_COMMON=1.5.6
LEZER_HIGHLIGHT=1.2.5
LEZER_LR=1.4.12
LEZER_GO=1.0.1
LEZER_JAVASCRIPT=1.5.6
LEZER_HTML=1.3.13
LEZER_CSS=1.3.9
LEZER_JSON=1.0.3
LEZER_MARKDOWN=1.8.1
LEZER_PYTHON=1.1.19
LEZER_RUST=1.0.3
LEZER_YAML=1.0.4
STYLE_MOD=4.1.5
W3C_KEYNAME=2.2.8
CRELT=1.0.7
FIND_CLUSTER_BREAK=1.0.4
# the legacy modes: the languages highlight.js's common build covered that
# no lezer pack above does (and simple-mode, which two of them import)
CM_LEGACY_MODES="shell toml dockerfile simple-mode properties diff lua ruby perl r swift clike xml sql nginx protobuf cmake powershell vb wast css groovy"

# cm_rewrite <file>: its bare specifiers, on its import/export lines only,
# as /vendor/cm/ URLs (a line that only mentions a package is left alone)
cm_rewrite() {
  sed -E -i \
    -e "/^[[:space:]]*(import|export)([[:space:]{*]|\$)|^[[:space:]]*\}[[:space:]]*from[[:space:]]/ {
      s#(from[[:space:]]*|^[[:space:]]*import[[:space:]]*)([\"'])@codemirror/([A-Za-z0-9._-]+)([\"'])#\1\2/vendor/cm/\3.js\4#
      s#(from[[:space:]]*|^[[:space:]]*import[[:space:]]*)([\"'])@lezer/([A-Za-z0-9._-]+)([\"'])#\1\2/vendor/cm/lezer-\3.js\4#
      s#(from[[:space:]]*|^[[:space:]]*import[[:space:]]*)([\"'])@[A-Za-z0-9._-]+/([A-Za-z0-9._-]+)([\"'])#\1\2/vendor/cm/\3.js\4#
      s#(from[[:space:]]*|^[[:space:]]*import[[:space:]]*)([\"'])([A-Za-z0-9_-][A-Za-z0-9._-]*)([\"'])#\1\2/vendor/cm/\3.js\4#
    }" "$1"
}

# cm_specifiers <file>: every module specifier its import/export lines name
# (static, side-effect, re-export, a multi-line import's closing line, and a
# dynamic import())
cm_specifiers() {
  sed -n -E \
    -e "s#^[[:space:]]*(import|export)([[:space:]].*[[:space:]]|[[:space:]]*\{.*\}[[:space:]]*|[[:space:]]*\*[[:space:]]*)from[[:space:]]*[\"']([^\"']+)[\"'].*#\3#p" \
    -e "s#^[[:space:]]*\}[[:space:]]*from[[:space:]]*[\"']([^\"']+)[\"'].*#\1#p" \
    -e "s#^[[:space:]]*import[[:space:]]*[\"']([^\"']+)[\"'].*#\1#p" \
    -e "s#(^|.*[^A-Za-z0-9_.$])import[[:space:]]*\([[:space:]]*[\"']([^\"']+)[\"'].*#\2#p" "$1"
}

# cm_check: the set is closed — every specifier of every file is a
# /vendor/cm/ URL or a relative path, and names a file that is here
cm_check() {
  bad=0
  for f in "$V"/cm/*.js "$V"/cm/legacy/*.js; do
    for s in $(cm_specifiers "$f"); do
      case "$s" in
        /vendor/cm/*) t="$V/cm/${s#/vendor/cm/}" ;;
        ./* | ../*) t="$(dirname "$f")/$s" ;;
        *) echo "vendor.sh: $f: bare import specifier '$s' left" >&2; bad=1; continue ;;
      esac
      [ -f "$t" ] || { echo "vendor.sh: $f imports $s, which is not vendored" >&2; bad=1; }
    done
  done
  [ "$bad" = 0 ] || { echo "vendor.sh: the CodeMirror set is not closed" >&2; exit 1; }
}

vendor_cm() {
  C="$V/cm"
  mkdir -p "$C/legacy"
  J=https://cdn.jsdelivr.net/npm
  while read -r pkg file name; do
    curl -fsSL "$J/$pkg/$file" -o "$C/$name.js"
    cm_rewrite "$C/$name.js"
  done <<EOF
@codemirror/state@$CM_STATE dist/index.js state
@codemirror/view@$CM_VIEW dist/index.js view
@codemirror/language@$CM_LANGUAGE dist/index.js language
@codemirror/streamparser@$CM_STREAMPARSER dist/index.js streamparser
@codemirror/commands@$CM_COMMANDS dist/index.js commands
@codemirror/search@$CM_SEARCH dist/index.js search
@codemirror/autocomplete@$CM_AUTOCOMPLETE dist/index.js autocomplete
@codemirror/lang-go@$CM_LANG_GO dist/index.js lang-go
@codemirror/lang-javascript@$CM_LANG_JAVASCRIPT dist/index.js lang-javascript
@codemirror/lang-html@$CM_LANG_HTML dist/index.js lang-html
@codemirror/lang-css@$CM_LANG_CSS dist/index.js lang-css
@codemirror/lang-json@$CM_LANG_JSON dist/index.js lang-json
@codemirror/lang-markdown@$CM_LANG_MARKDOWN dist/index.js lang-markdown
@codemirror/lang-python@$CM_LANG_PYTHON dist/index.js lang-python
@codemirror/lang-rust@$CM_LANG_RUST dist/index.js lang-rust
@codemirror/lang-yaml@$CM_LANG_YAML dist/index.js lang-yaml
@lezer/common@$LEZER_COMMON dist/index.js lezer-common
@lezer/highlight@$LEZER_HIGHLIGHT dist/index.js lezer-highlight
@lezer/lr@$LEZER_LR dist/index.js lezer-lr
@lezer/go@$LEZER_GO dist/index.js lezer-go
@lezer/javascript@$LEZER_JAVASCRIPT dist/index.js lezer-javascript
@lezer/html@$LEZER_HTML dist/index.js lezer-html
@lezer/css@$LEZER_CSS dist/index.js lezer-css
@lezer/json@$LEZER_JSON dist/index.js lezer-json
@lezer/markdown@$LEZER_MARKDOWN dist/index.js lezer-markdown
@lezer/python@$LEZER_PYTHON dist/index.js lezer-python
@lezer/rust@$LEZER_RUST dist/index.js lezer-rust
@lezer/yaml@$LEZER_YAML dist/index.js lezer-yaml
style-mod@$STYLE_MOD src/style-mod.js style-mod
w3c-keyname@$W3C_KEYNAME index.js w3c-keyname
crelt@$CRELT index.js crelt
@marijn/find-cluster-break@$FIND_CLUSTER_BREAK src/index.js find-cluster-break
EOF
  for m in $CM_LEGACY_MODES; do
    curl -fsSL "$J/@codemirror/legacy-modes@$CM_LEGACY/mode/$m.js" -o "$C/legacy/$m.js"
    cm_rewrite "$C/legacy/$m.js"
  done
  curl -fsSL "$J/@codemirror/state@$CM_STATE/LICENSE" -o "$C/LICENSE-codemirror.txt"
  curl -fsSL "$J/@lezer/common@$LEZER_COMMON/LICENSE" -o "$C/LICENSE-lezer.txt"
  curl -fsSL "$J/style-mod@$STYLE_MOD/LICENSE" -o "$C/LICENSE-style-mod.txt"
  curl -fsSL "$J/w3c-keyname@$W3C_KEYNAME/LICENSE" -o "$C/LICENSE-w3c-keyname.txt"
  curl -fsSL "$J/crelt@$CRELT/LICENSE" -o "$C/LICENSE-crelt.txt"
  curl -fsSL "$J/@marijn/find-cluster-break@$FIND_CLUSTER_BREAK/LICENSE" -o "$C/LICENSE-find-cluster-break.txt"
  cm_check
  # the large-files guard (hack/check-large-files.sh) caps a file at 1 MiB
  for f in "$C"/*.js "$C"/legacy/*.js; do
    [ "$(wc -c < "$f")" -le 1048576 ] || { echo "vendor.sh: $f is over 1 MiB" >&2; exit 1; }
  done
  echo "vendored: codemirror state@$CM_STATE view@$CM_VIEW language@$CM_LANGUAGE ($(find "$C" -name '*.js' | wc -l) files, $(cat "$C"/*.js "$C"/legacy/*.js | wc -c) bytes)"
}

# --- the emoji picker's list ------------------------------------------------
# web/vendor/emoji-data.js, made by hack/gen-emoji-data.mjs from Unicode's
# emoji-test.txt and CLDR's English names and keywords (as npm carries them);
# the licence of both is LICENSE-unicode.txt. The emoji version is one the
# systems and the emoji fonts in use can draw, not the newest: an emoji
# nobody's font has yet is an empty box in the grid.
EMOJI=16.0
CLDR=49.1.0
vendor_emoji() {
  E=$(mktemp -d)
  curl -fsSL "https://unicode.org/Public/emoji/$EMOJI/emoji-test.txt" -o "$E/emoji-test.txt"
  curl -fsSL "https://cdn.jsdelivr.net/npm/cldr-annotations-full@$CLDR/annotations/en/annotations.json" -o "$E/annotations.json"
  curl -fsSL "https://cdn.jsdelivr.net/npm/cldr-annotations-derived-full@$CLDR/annotationsDerived/en/annotations.json" -o "$E/derived.json"
  curl -fsSL "https://cdn.jsdelivr.net/npm/cldr-annotations-full@$CLDR/LICENSE" -o "$V/LICENSE-unicode.txt"
  node hack/gen-emoji-data.mjs "$E" "$EMOJI" "$CLDR" > "$E/emoji-data.js"
  mv "$E/emoji-data.js" "$V/emoji-data.js"
  rm -r "$E"
  echo "vendored: emoji-data.js from Unicode Emoji $EMOJI and CLDR $CLDR ($(wc -c < "$V/emoji-data.js") bytes)"
}

# --- the emoji's font -------------------------------------------------------
# web/vendor/fonts/openmoji-black.woff2: OpenMoji's black set (CC BY-SA 4.0),
# cut to the picker's list by hack/emoji-font.py, which says why. Its tools are
# Python's, in a venv thrown away after; the same input gives the same bytes.
OPENMOJI=17.0.0
FONTTOOLS=4.69.1
UHARFBUZZ=0.57.0
BROTLI=1.2.1
vendor_emoji_font() {
  E=$(mktemp -d)
  O="https://raw.githubusercontent.com/hfg-gmuend/openmoji/$OPENMOJI"
  curl -fsSL "$O/font/OpenMoji-black-glyf/OpenMoji-black-glyf.woff2" -o "$E/full.woff2"
  curl -fsSL "$O/LICENSE.txt" -o "$E/licence.txt"
  python3 -m venv "$E/venv"
  "$E/venv/bin/pip" install -q "fonttools==$FONTTOOLS" "uharfbuzz==$UHARFBUZZ" "brotli==$BROTLI"
  node hack/gen-emoji-data.mjs --list > "$E/list.txt"
  "$E/venv/bin/python" -I hack/emoji-font.py "$E/full.woff2" "$E/list.txt" "$V/fonts/openmoji-black.woff2"
  cat - "$E/licence.txt" > "$V/fonts/LICENSE-openmoji.txt" <<TXT
openmoji-black.woff2 is a changed copy of OpenMoji's black font, version $OPENMOJI:
cut to one drawing for each emoji of the workspace's picker, without the flags,
and with rules of its own for joining sequences (hack/emoji-font.py in xbin's
sources).

All emojis designed by OpenMoji, the open-source emoji and icon project:
https://openmoji.org. License: CC BY-SA 4.0, for this copy too. Its text:

TXT
  rm -r "$E"
  font_versions
}

# Each font's url() in web/theme.css carries its version (?v=, the first 8
# hex digits of its SHA-256): xbind serves a font asked for with its own
# version as immutable (internal/server/vendor.go), so the URL changes with
# the bytes. internal/server TestVendorFonts checks they agree. The name's
# dots are escaped with sed, not ${n//…}: this is /bin/sh, and dash has no
# such expansion.
font_versions() {
  for f in "$V"/fonts/*.woff2; do
    n=$(basename "$f")
    v=$(sha256sum "$f" | cut -c1-8)
    re=$(printf '%s\n' "$n" | sed 's/[.]/\\./g')
    sed -i -E 's|(url\("fonts/'"$re"')(\?v=[0-9a-f]*)?"\)|\1?v='"$v"'")|' web/theme.css
  done
}

if [ "${1:-}" = cm ]; then
  vendor_cm
  pin
  exit 0
fi
if [ "${1:-}" = emoji ]; then
  vendor_emoji
  vendor_emoji_font
  pin
  exit 0
fi

LIT=3.3.1
XTERM=5.5.0
XTERM_FIT=0.10.0
XTERM_WEBLINKS=0.11.0
MARKED=15.0.12
HLJS=11.11.1
QRCODE=2.0.4
# Fonts (SIL OFL 1.1; each family's licence beside its files as
# fonts/OFL-<family>.txt; D305). Atkinson Hyperlegible Next and Atkinson
# Hyperlegible Mono are Google Fonts' variable fonts (wght 200-800), split
# latin / latin-ext (theme.css's unicode-range rules), upright and italic,
# as @fontsource-variable publishes them: theme.css declares each family as
# the cuts the design draws in. JetBrains Mono is the upstream webfont with
# its full character set (box drawing, blocks, arrows, Greek, Cyrillic):
# what Atkinson Mono, Latin only, leaves to the next family in the stack.
# Instrument Sans and Bricolage Grotesque (Google Fonts' static instances,
# as @fontsource publishes them) were the product's faces before D305: the
# product no longer draws in them, and they stay served for a document that
# names them (docs/compat.md rule 3: a /vendor/ URL served once stays).
FONTSOURCE_ATKINSON_NEXT=5.3.1     # @fontsource-variable/atkinson-hyperlegible-next
FONTSOURCE_ATKINSON_MONO=5.3.1     # @fontsource-variable/atkinson-hyperlegible-mono
FONTSOURCE_INSTRUMENT_SANS=5.3.0   # @fontsource/instrument-sans: Google Fonts v4
FONTSOURCE_BRICOLAGE=5.3.0         # @fontsource/bricolage-grotesque: Google Fonts v9
JETBRAINS_MONO=2.304

curl -fsSL "https://cdn.jsdelivr.net/gh/lit/dist@${LIT}/all/lit-all.min.js" -o "$V/lit-all.min.js"
curl -fsSL "https://cdn.jsdelivr.net/gh/lit/dist@${LIT}/all/lit-all.min.js.map" -o "$V/lit-all.min.js.map" || true
curl -fsSL "https://cdn.jsdelivr.net/npm/@xterm/xterm@${XTERM}/lib/xterm.js" -o "$V/xterm.js"
curl -fsSL "https://cdn.jsdelivr.net/npm/@xterm/xterm@${XTERM}/css/xterm.css" -o "$V/xterm.css"
curl -fsSL "https://cdn.jsdelivr.net/npm/@xterm/addon-fit@${XTERM_FIT}/lib/addon-fit.js" -o "$V/addon-fit.js"
curl -fsSL "https://cdn.jsdelivr.net/npm/@xterm/addon-web-links@${XTERM_WEBLINKS}/lib/addon-web-links.js" -o "$V/addon-web-links.js"
curl -fsSL "https://cdn.jsdelivr.net/npm/marked@${MARKED}/lib/marked.esm.js" -o "$V/marked.esm.js"
# highlight.js: single-file ESM with the ~36 common languages bundled
# (syntax highlighting in the Admin code/diff viewer).
curl -fsSL "https://cdn.jsdelivr.net/npm/@highlightjs/cdn-assets@${HLJS}/es/highlight.min.js" -o "$V/highlight.min.js"
# qrcode-generator (Kazuhiko Arase, MIT — the license header is in the
# file): a single-file ESM QR encoder; the shell's devices panel draws the
# xbin://enroll link with it (docs/auth.md §Device login). Loaded on demand.
curl -fsSL "https://cdn.jsdelivr.net/npm/qrcode-generator@${QRCODE}/dist/qrcode.mjs" -o "$V/qrcode.mjs"

F="$V/fonts"
mkdir -p "$F"
AN="https://cdn.jsdelivr.net/npm/@fontsource-variable/atkinson-hyperlegible-next@${FONTSOURCE_ATKINSON_NEXT}"
AM="https://cdn.jsdelivr.net/npm/@fontsource-variable/atkinson-hyperlegible-mono@${FONTSOURCE_ATKINSON_MONO}"
IS="https://cdn.jsdelivr.net/npm/@fontsource/instrument-sans@${FONTSOURCE_INSTRUMENT_SANS}"
BG="https://cdn.jsdelivr.net/npm/@fontsource/bricolage-grotesque@${FONTSOURCE_BRICOLAGE}"
JB="https://cdn.jsdelivr.net/gh/JetBrains/JetBrainsMono@v${JETBRAINS_MONO}"
for fam in next mono; do
  [ "$fam" = next ] && base=$AN || base=$AM
  curl -fsSL "$base/files/atkinson-hyperlegible-$fam-latin-wght-normal.woff2" -o "$F/atkinson-hyperlegible-$fam.woff2"
  curl -fsSL "$base/files/atkinson-hyperlegible-$fam-latin-ext-wght-normal.woff2" -o "$F/atkinson-hyperlegible-$fam-ext.woff2"
  curl -fsSL "$base/files/atkinson-hyperlegible-$fam-latin-wght-italic.woff2" -o "$F/atkinson-hyperlegible-$fam-italic.woff2"
  curl -fsSL "$base/files/atkinson-hyperlegible-$fam-latin-ext-wght-italic.woff2" -o "$F/atkinson-hyperlegible-$fam-italic-ext.woff2"
  curl -fsSL "$base/LICENSE" -o "$F/OFL-atkinson-hyperlegible-$fam.txt"
done
curl -fsSL "$JB/fonts/webfonts/JetBrainsMono-Regular.woff2" -o "$F/jetbrains-mono-400.woff2"
curl -fsSL "$JB/fonts/webfonts/JetBrainsMono-Medium.woff2" -o "$F/jetbrains-mono-500.woff2"
curl -fsSL "$JB/fonts/webfonts/JetBrainsMono-Bold.woff2" -o "$F/jetbrains-mono-700.woff2"
curl -fsSL "$JB/OFL.txt" -o "$F/OFL-jetbrains-mono.txt"
# the faces from before D305, kept served
for w in 400 600; do
  curl -fsSL "$IS/files/instrument-sans-latin-$w-normal.woff2" -o "$F/instrument-sans-$w.woff2"
  curl -fsSL "$IS/files/instrument-sans-latin-ext-$w-normal.woff2" -o "$F/instrument-sans-$w-ext.woff2"
done
curl -fsSL "$IS/files/instrument-sans-latin-400-italic.woff2" -o "$F/instrument-sans-400-italic.woff2"
curl -fsSL "$IS/files/instrument-sans-latin-ext-400-italic.woff2" -o "$F/instrument-sans-400-italic-ext.woff2"
for w in 600 800; do
  curl -fsSL "$BG/files/bricolage-grotesque-latin-$w-normal.woff2" -o "$F/bricolage-grotesque-$w.woff2"
  curl -fsSL "$BG/files/bricolage-grotesque-latin-ext-$w-normal.woff2" -o "$F/bricolage-grotesque-$w-ext.woff2"
done
curl -fsSL "$IS/LICENSE" -o "$F/OFL-instrument-sans.txt"
curl -fsSL "$BG/LICENSE" -o "$F/OFL-bricolage-grotesque.txt"

vendor_cm
vendor_emoji
vendor_emoji_font # (and every font's version in theme.css)
pin

echo "vendored: lit@$LIT xterm@$XTERM addon-fit@$XTERM_FIT addon-web-links@$XTERM_WEBLINKS marked@$MARKED highlight.js@$HLJS qrcode-generator@$QRCODE"
echo "fonts: atkinson-hyperlegible-next@$FONTSOURCE_ATKINSON_NEXT atkinson-hyperlegible-mono@$FONTSOURCE_ATKINSON_MONO (@fontsource-variable) jetbrains-mono@$JETBRAINS_MONO; kept: instrument-sans@$FONTSOURCE_INSTRUMENT_SANS bricolage-grotesque@$FONTSOURCE_BRICOLAGE (@fontsource)"
