# agent — API: Documents, and files looked at

The **document tools** of the agent template, and the routes that show a session
file **as what it is**, split out of its `API.md` so that each file stays well
under the size every embedded file, and every whole-file read of one
(`/code/file`, `tile_api_doc`), may have. `API.md` has the rest and the conventions
this part shares: paths are relative to `/api/<this-component>`, every endpoint is
admin-only at the platform level, a conversation's files are read by whoever may
view it, and a § this file doesn't have is `API.md`'s (§Thumbnails, §Hashes,
sources and earlier versions…).

## Documents (D201)

Feature key `docs` (on by default), offered with the session files in every
class that has them — both lanes; zero egress; not `sideEffect()` tools. The
agent reads and writes Office files with **no coding sandbox**:

| Tool | What it does |
|---|---|
| `doc_read(path, pages?, slides?, sheet?, range?, offset?, limit?)` | a document as Markdown: a PDF's text per page (`## Page N`, a page with no text says so), with its form's fields and what is filled in, and what is typed onto it, under it; a .pptx per slide (`## Slide N: title`, bullets with their level, tables, `[image: …]`, `Notes: …`); an .xlsx as tables with column letters and row numbers (the first 200 × 40 cells of each sheet, or `range`: `A1:F50`, `B:D`, `5:9`, also as `'Q1 sales'!A1:F50`), how large each sheet really is, 200 of its formulas with their results (`not calculated here` where none is certain; `(old?)` after one the file was saved with, which may be from before a change), its merged cells, and which rows and columns are hidden (`(covered)` marks a value under a merged cell; a damaged sheet says so, and the others are read); a .docx as headings, lists, quotes, code, tables and `[image: …]` (`offset`/`limit` lines); a CSV/TSV as the table Files shows (`offset`/`limit` rows, 200 by default; `range` for columns, `C:F`), saying where its letters are a guess. At most 48 KiB per call — the result says what it shows and how to read on |
| `doc_view(path, page)` (with `vision`) | a page of a PDF or of a scan (TIFF) as a picture (110 dpi, a scan's own; ≤ 1800 px), stored as `<name>.p<N>.png` (`.jpg` for a scan in colour) and shown to the model as `file_view`'s images are |
| `sheet_write(path, ops)` | changes an .xlsx **in place** (formatting it doesn't touch is kept) or creates it: `set` (a block of values; `=…` is a formula), `formula`, `style` (bold, italic, colour, fill, number format, alignment, wrap, border, size), `width`, `height`, `freeze`, `merge`, `clear`, `filter`, `add_sheet`, `rename_sheet`, `delete_sheet`, `chart` (col, bar, line, pie, area, scatter, doughnut, stacked). See **What a change leaves true**, below |
| `doc_write(path, markdown, title?)` | a .docx from Markdown: headings, paragraphs with bold/italic/code/links, nested bullet and numbered lists, quotes, code blocks, rules, pipe tables, `![caption](chart.png)` images from the session files |
| `slides_write(path, slides, title?, theme?)` | a 16:9 .pptx: layouts `title`, `content` (bullets, with a table or an image beside them), `two`, `image`, `section`; speaker `notes`; `theme {accent, font, dark}` (Base Two by default) |

**What a change leaves true** (`_backend/sheet_write*.go`, `sheet_store*.go`).

- The answer begins with the formulas that have a mistake (`WRONG, to be mended`: a
  semicolon between arguments, no such sheet, name, column or function, too few
  arguments, a formula that reads its own cell), each with what is wrong; they are in
  the file as given. Then what was done, and what the formulas come to, 100 of them at
  most. `not calculated here` is said of right ones only.
- What a formula comes to is stored beside it where it is certain, for programs that
  calculate nothing (a phone's preview), and the workbook is marked to be recalculated
  when it is opened. An older result stays only where nothing it counts on has changed,
  so that no stored number contradicts another; charts have the values of their cells.
- `style` is laid over the look each cell has: `false` takes bold, italic, wrap or a
  border away, `"none"` a fill, a colour or an alignment. Letters that only stand in a
  number format (`0.0 kg`, `km/h`) are put in the quotes Excel wants.
- `rename_sheet` changes the name wherever the workbook has it: formulas, names, print
  areas, charts, rules, links, pivot tables (not in a text that INDIRECT reads).
  `delete_sheet` leaves `#REF!`, and says in how many formulas on which sheets.
- A formula over ranges is stored as an array formula, as Excel does it, and fills the
  cells below by itself; one without room for its values is told as `#SPILL!`. Nothing
  is written under a merged cell or into a part of an array without saying so, and a
  table's columns stay called what its header says.
- What no op touches stays as it was, byte for byte: a sheet's protection, a filter's
  order, tab colours, print setups. A table doesn't grow when rows are written below it,
  and a pivot table isn't refreshed; the answer says both.
- A chart's values and categories are a range (`B2:B9`, `'My data'!B2:B9`, `B:B` as far
  as the sheet goes), several with commas, a defined name, or a block with its headers
  (`B1:D9`), which is a series for each column.
- A whole number of more than 15 digits, which Excel can't hold, is kept as text. The
  first `add_sheet` names a new workbook's first sheet. `null` and `""` clear a cell.
- A workbook in the Strict variant of the format, and one of more than 96 MiB
  unpacked, is refused; and what can't be opened after the change isn't stored.

A write stores the file as a session file (a new version when it exists —
the earlier one kept, D136) and an HTML preview beside it (`<path>.html`),
and journals a `render` step `{path, version, bytes, doc, docVersion,
docBytes, docMime, links?, skipped?}`: the preview opens in the render pane
like `render_html`'s (a workbook: the workbook itself, **Files looked at**), and
the chat's line names the document (web: **download**; the app: **Share /
export**). The pictures in the preview are
copies as wide as its page (≤ 1024 px); the document keeps its own. A Markdown link to a session
file (`[the data](data.csv)`, relative to the document, or `session:<key>`)
stays a link in the preview, recorded in `links` and downloaded from it
like a report's (D207); the .docx/.pptx itself keeps web links only. docx and pptx are written whole (to revise
one, read it and write it again); an xlsx is edited in place.

How it runs, and what bounds it:

- **Office formats** — pure Go: `archive/zip` + `encoding/xml` for .docx
  and .pptx (our own reader and writer); an .xlsx is read and calculated by
  our own code too (`sheet_*.go`), and written by excelize (BSD-3).
  An archive has at most 4000 entries. A Word document's and a deck's parts are
  read up to 32 MiB each and 96 MiB in all **decompressed** (counted while
  reading, not taken from the zip's headers), XML at most 256 deep and 2 M
  elements; a workbook's sheets are gone through as they are inflated, up to
  256 MiB or 40 times what they take in the file.
- **PDF** — PDFium compiled to WebAssembly (go-pdfium's webassembly mode,
  MIT; PDFium BSD-3/Apache-2.0) run by wazero (Apache-2.0): no cgo, no
  subprocess. The module gets **no filesystem** (an empty mount config —
  go-pdfium's default would mount `/`), no network (WASI has none), at most
  384 MiB of memory, and each call a 60-second deadline that closes its
  instance. Each document gets a fresh instance; one PDF at a time.
  Compiling the ~6 MB module happens once, on first use (about 2 s).
- The Office formats and CSV are read in a process of their own, which can
  reach nothing (**Files looked at**, below), in the tile's sandbox (one
  backend per person in a partitioned instance).
- `doc_read` reads a workbook and a CSV with the reader of the grid people see: the
  same text for a cell, but a number without a format with all its digits (a whole one
  below 2^53; the others have the 15 that Excel has), and by its value one that Excel
  shows as `###` or, by its format, as nothing. It isn't held to the grid's 800,000 rows
  and 1,024 columns: a sheet of more than 1.5 million cells is gone through once more,
  for 20 seconds at most, and a formula past those has the file's result or none.
- Tests: `go test ./_backend -run TestDocs` (round trips through our writers,
  a foreign .docx, a PDF made in the test, a zip bomb, deep XML),
  `-run 'TestSheet|TestNumber|TestCalc|TestPast|TestDeep|TestDrawn|TestPages|TestScan|TestDocProc|TestDocRoom'`,
  fuzz targets `FuzzDocxRead`, `FuzzPptxRead`, `FuzzXlsxRead`, `FuzzCSVRead`, `FuzzRowSieve`,
  `FuzzScan`, `FuzzMarkdownDocx`; `DOCS_DUMP=dir go test -run TestDocsDump` writes
  samples to open in an office suite.

## Files looked at (D442)

This conversation → Files opens a file as what it is, in the panel and, with
**Show large**, in the pane where the messages are, until it is closed or made
small again (`file-view.js`; a PNG, JPEG, GIF or WebP in the large view of
pictures instead; which view a file
has: `model/file-views.js` `viewOf`): a workbook or a CSV as a grid
(`sheet-view.js`), a PDF and a scan as its pages (`pages-view.js`), a .docx or
.pptx as a page in a frame that runs and loads nothing, pictures, sound and film
as the browser shows them, Markdown as it reads. A text that has a view too (CSV,
SVG, Markdown) goes from one to the other. What doesn't come is asked for again by
itself, later each time; what was there stays, and is said to be the older. The
page gives up what it no longer waits for (`model/asks.js`), and the backend then
stops reading for it. The app opens the same files in its own viewer (Quick Look).

| Kind | Files |
|---|---|
| `/sheet` | .xlsx .xlsm .xltx .xltm, .csv .tsv |
| `/pages`, `/page` | .pdf, .tif .tiff |
| `/drawn` | .docx .docm .dotx .dotm, .pptx .pptm .potx .potm .ppsx .ppsm |

An .xls goes to `/sheet`, a .doc and a .ppt to `/drawn`, to be told what they are.
The four routes have `/raw`'s access, take `v=` and `sha=` as it does, and carry
an `ETag` with `Cache-Control: private, no-cache`. They refuse with
`{error: "a few words"}`: **415** for another kind of file, **422** for one that
can't be shown (`protected by a password`, `damaged: it can't be read`, `empty`,
`an older .xls workbook: save it as .xlsx to see it here`, and `not an .xlsx: save
it as one…` for an .xls that is a web page inside, `it takes too long to read`),
**503** where asking again helps (`other documents are being read: try again`),
**502** when the file store didn't give the file (`the file can't be loaded now`:
the log has the reason).

`GET /runs/{id}/sheet` answers

```json
{"version": 3, "sheet": 0, "from": 1,
 "sheets": [{"name": "Budget"}, {"name": "Old", "hidden": true}, {"name": "Chart1", "chart": true}],
 "layout": {"rows": 1200, "cols": 8, "page": 200, "width": 64, "widths": [[1, 1, 131]], "height": 20, "heights": [[3, 3, 28], [9, 12, 0]],
            "freeze": [1, 3], "noLines": true, "merges": [[1, 26, 8, 27]], "charts": 1, "pictures": 1, "comments": 3, "filter": true, "cut": "rows"},
 "cells": [[{"t": "Region", "s": "4"}, null, {"t": "1,234.50", "k": "n", "s": "7", "f": "SUM(B4:E4)", "v": "1234.5"}]],
 "styles": {"4": {"b": true, "bg": "#1F3864", "c": "#FFFFFF", "h": "center"}}}
```

- Without `sheet`, the sheet the workbook opens at. `layout` comes with the
  first rows; the rest by `from=` 1 + a multiple of `layout.page`.
- `widths` and `heights` are `[first, last, size]` in Excel's pixels (a digit is
  7 wide), 0 is hidden; a column nobody gave a width fits what it holds.
  `freeze` is columns, rows; `merges` are `[column, row, column, row]`. `charts`,
  `pictures`, `shapes` and `comments` are on the sheet and aren't in the answer.
  `filter`: one is on, and the rows it leaves out are hidden. `cut` is what the file
  has more of than is read, `rows`, `cols` or both (1.5 million cells, 800,000 rows,
  1,024 columns; a sheet that is forty times as large once inflated, and 16 MB more),
  or `texts` where those its cells share break off.
- A cell is `null` or `t`, the text as Excel shows it — a date in the
  computer's own short format as year-month-day, a whole number without a
  format with all its digits —, `k` (`n` a number, `c` TRUE, FALSE or an error),
  `s` its style, `c` the colour its number format gives this value, `f` its
  formula, `v` the value where the text says less of it, `m` when the text is
  cut (`cell=B4` answers that cell whole), `q` when it has a formula and no
  result (`t` is the formula then).
- A style: `b` `i` `u` `x` (bold, italic, underlined, struck out), `c` `bg`
  (#RRGGBB), `z` (points, unless about 11), `h` `v` (across, down), `w` wraps, `n`
  indent, `e` edges (`t r b l`, a capital: heavy), `t` a table's header row.
- No number is another one for being shown: a column is at least as wide as the
  longest of its numbers as they are shown, a number below zero keeps its minus
  unless its format has a section for such numbers alone or it rounds to 0, and a
  time is never rounded into the next day (`v` has it to the millisecond). The page
  shows one that has no room as `####`, and lets one that goes out of sight fade.
- A text file: what stands between its cells is found by looking at many lines,
  or said by a first line `sep=;`, which is no row. One column of `12,50` is not
  two. A row is a line, an empty one too, and a cell's text is what is written
  there, without the quotes around it (one within is doubled, or `\"` where the
  rows say so). UTF-8 and UTF-16 are read (with their marks or without), and
  Windows-1250 and 1252. A row of words over figures or dates is its headings,
  and has `t`: the first row is frozen, and one below others (what a bank writes
  first) is the layout's `head`, which stays in sight once it is reached.
- A formula's result is the file's. Where the file has none (openpyxl's), or none
  to believe (`fullCalcOnLoad`, the 0 some programs put there), it is calculated
  here and says so with `e: "c"` — but only where it is certainly the one Excel
  gives: a function that isn't known here, a question of the computer's language
  or of the last digit gives none, and neither does a formula that reads such a
  cell. That cell has `q`, or what the file says with `e: "o"`: it may be an old
  one. What counts on TODAY, NOW or RAND is from the day the file was saved, and Excel
  calculates it anew: it is taken for old, but in a workbook set to calculate by hand. TEXT writes months, days and separators as an English Excel does. What isn't
  calculated within three seconds comes later: the answer has `late` and isn't to
  be kept, and the same question says more, until a workbook has been calculated
  for 40 seconds in all.
- Not in the answer: conditional formats, the colours of a table's style, and what
  the charts and pictures show.

A workbook that was read stays read for five minutes, twelve of them at most. An
answer that isn't the last word (`late`), or in which a formula asked for the time
(TODAY), has no `ETag` and `Cache-Control: no-store`.
100,000 rows of ten columns take about a second, then a millisecond a page.

**A PDF's pages.** `/pages` has the sizes, for a reader to lay all pages out
before it has one: of 2,000 pages at most (those after them are as large as the
last), and never 0. `/page` has page `n` (from 1) as a PNG or a JPEG, `w` pixels
wide (1024 by default; it goes up to the next of 256, 512, 1024, 1536, 2048) on
white paper, with its annotations and what is filled in a form. A very long page
comes narrower than asked, so lay it out by its size. The two pages after one
that was asked for are drawn ahead.

**A scan's pages** (TIFF, `_backend/tiff_*.go`) are asked for in the same way. They
are the file's directories, but for a small copy or a mask of another one. A size is
in points where the file says how many pixels are an inch, else in pixels, and in
the shape the page has on paper (a fax has half as many rows as columns to an inch).
A picture is never wider than the page is. What is missing of one is grey, a fax's
row that was lost on the line is the one before it, and of a file that was cut off
the page that isn't there counts, and says so. Read are black and white, grey,
palette, RGB, YCbCr and CMYK of 1 to 16 bits, in strips and tiles, as they are or
packed by a fax (Group 3 and 4), LZW, deflate, PackBits or JPEG. Another kind
(BigTIFF, WebP or ZSTD inside, numbers with a point) is **415**, and the page then
tries the file itself, which Safari shows.

**A document or a deck as a page.** `html` is a whole page for an `<iframe sandbox
srcdoc>` under `default-src 'none'; style-src 'unsafe-inline'; img-src data:;
font-src data:`: no script, no link that goes anywhere, its pictures in it. It is
4 MB and 6 MB of pictures at most (a deck 6 and 10), and says so where it ends
early; `count` is how many slides the deck has. With `late` something was left out
because there was no time for it: it isn't to be kept, and the same question may
say more. The desk around the paper is `var(--desk)`, and what stands on it
`var(--desk-ink)`: the page sets both from its theme. A Word document isn't cut into
pages: a new sheet begins where it has a page break or a new section, with that
section's header and footer, without what they say of page numbers. A deck is a box per slide, its number and its notes
under it. What can't be drawn stands as a grey box that names it: EMF and WMF
pictures, SmartArt without its drawing, the rarer kinds of chart, and in a Word
document every chart.

**What reads a stranger's file.** Every reader is memory-safe code: Go, or
PDFium as WebAssembly, which is given no file and no connection. And every
document but a PDF, for the views and for the agent's `doc_read` and
`sheet_write` alike, is read by a process of its own (`_backend/docproc.go`): this
program started again, with an empty environment. Before it sees the first byte
it gives up every system call but those a program needs to compute and to answer
(seccomp: it opens no file and no connection, starts no program, signals nobody,
and has no shared and no executable memory), and takes limits: two minutes of
processor time and the memory its document's size asks for, from 288 to 640 MiB
(a scan 512 at most, and 1.5 GiB where `sheet_write` changes a large workbook in
place). It ends with its
answer.

**Whose turn it is** (`_backend/docroom.go`). All readers have 1 GiB together, and
the agents' tools at most 640 MiB of it, so that a person who opens a file finds
some; a tool by itself may have more (to change a workbook of 5 MB in place takes
all of it, for some seconds). Who comes when it is taken waits, 20 seconds at most
(a tool 40): in the order they came, but a person before the tools that came up to
10 seconds earlier. The file is loaded only then, and the reading has 25 seconds of
its own (a tool's 70). One that has gone on for 15 makes way when somebody waits for
what it has, a person's only for another person, and is answered **503**; a tool's
begins once more by itself. One whose asker has left makes way at once. A workbook
somebody scrolls counts for what it really takes, and is let go of when that lets
the next one begin; who opens another sheet of it waits for what that lacks, and
holds up nobody at the sheets that were read. A PDF is read in the backend, one at a
time: it doesn't wait for the others, and counts while it is open. A file that breaks
its reader is one that isn't shown, and nobody else notices; one whose reader the tile
had no memory or threads for is read once more, and then answered **503**.

Before the first document the backend tries a reader with a workbook of its own.
Where one can't read under that filter (a Go to come may need another call) or the
kernel has none, documents are read without it, and the log says so.
