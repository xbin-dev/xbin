# website — xbin.dev

The **xbin.dev** site, in the Base Two brand (D183; the system is `plans/brand.md`).
Static files and nothing else: plain HTML and CSS, plain ES modules, no build
step, no framework, no CDN. The site sets no cookies, stores nothing (no
localStorage, sessionStorage or IndexedDB), runs no analytics and loads nothing from
other sites; every page works without JavaScript. Light or dark follows the visitor's
system setting (`prefers-color-scheme`): there is no toggle.

Preview it as it will be served (the pages use root-relative URLs):

```
python3 -m http.server 9421 --bind 127.0.0.1 --directory website
```

## Pages

| Page | Volume | What it is |
|---|---|---|
| `index.html` | Announce, then Inform, then Work | The glass study (`#top`), GitHub activity (`#curve`), the demonstration (`#demo`), the workspace tour (`#what`), measurements (`#measured`) and starter prompts, trial and self-hosting (`#start`, `#try`, `#install`). |
| `product.html` | Inform | How xbin works: the hero with the "At a glance" plate beside the h1 and jump links under it, eight parts (`#underneath`, `#workspace`, `#apps`, `#agents`, `#per-person`, `#grants`, `#bx`, `#ios`): the copy and its visual on alternating sides where the visual exists (S-12, S-5, S-4, and the measured figures under `#underneath`), the heading beside the copy where it waits for the product theme (S-2, S-6, S-7, S-10), then `#it`, the measurement plate `#measured`, and the band `#get` (buttons only, the trial first). |
| `install.html` | Inform | Install command (`#command`), the installer's four steps and S-11 (`#first`), `#requirements`, browser trial with an optional SSH command (`#trial`), `#upgrade`. |
| `security.html` | Inform, strictly | For IT (`site/security.md`): the hero beside the facts plate (`#facts`), then `#default-deny`, `#sandboxes`, `#grants` (S-5), `#identity`, `#oversight` (S-9, an interim still), `#per-person`, `#vault`, `#evidence`, `#next`. No field, stair or photograph. |
| `ios.html` | Inform | The iOS app in beta testing (`site/ios.md`): the hero (the copy and the status plate; the three phone screens, S-10, stand beside it once the beta build is captured), `#features` under magenta part rules, `#next`. No store badge, link or date. |
| `privacy.html` | Inform | The privacy policy, restyled; its title, description and words are unchanged and pinned (see Checks). |
| `404.html` | Announce, small | The three-line stair and plain links; root-relative URLs so it works at any depth; `noindex`. |
| `og.html` | — | Not a page: the share card's artwork, rendered to `og.png` (below). |

Each page loads `css/tokens.css` and `css/site.css`. The home page loads
`css/gallery.css`, `css/story.css`, `js/gallery.js` and `js/story.js`.
The six other pages use `css/pages.css`. Only the home and install pages
load `js/copy.js`. Run `make website-guard` after changing any page.

### The shared header and footer

Edit the blocks marked `<!-- shared header … -->` and `<!-- shared footer … -->`
on all seven pages together. Only `aria-current="page"` varies between pages.
The phone menu uses native `<details>`. Login and the browser trial stay
visible outside the menu.

### Styles

Keep hex colours in `css/tokens.css`. Shared components live in `css/site.css`
and the supporting pages have additional rules in `css/pages.css`.

- layout: `.wrap` (margins that hold content to 1440 px), `.sec`, `.sec-rule` (a 3 px
  rule on top), `.split` (5 + 7 columns), `.grid`;
- type: `.label`, `.label-mono`, `.h1`…`.h4`, `.lead`, `.body`, `.small`, `.caption`,
  `.crumb`, `.more`, `.ext` (an external link's ↗ drawn by CSS);
- the stair: `h1.stair` with `span.st1`…`.st4` (yellow, green, magenta, cobalt);
- bands: `.band` (ink in light, cobalt in dark);
- proof: `.figs` / `.fig` (`.fig-label`, `.fig-num` with `.fig-q`, `.fig-claim`),
  `.measure-note`, `.chart`;
- product shots: `figure.shot` around `.mat.mat-shell|-terminal|-agents|-admin` with
  `span.mat-tab`, the image, and a `figcaption`; give every image below the first
  screen `loading="lazy"`, and a light and a dark source in a `<picture>`; a shot that
  waits for its capture is `.ph` (`.ph-phone` for a phone screen) in its mat (below,
  "Assets");
- plates: `.plate` with `.plate-h` and a `dl`;
- commands: `.cmd` blocks in a `.cmds` grid on the band (`code.cmd-code` sized to stay
  on one line, the `$ ` prompt drawn by CSS and never copied, `button.copy
  data-copy="…"`), or `.code` with a `pre` elsewhere;
- Inform pages: `.ihero` (crumb, h1, lead); the privacy text: `.prose`; the 404:
  `.nf`, `.link-list`;
- security and iOS (their own section, before the footer's, scoped to
  `body.page-security` and `body.page-ios`): `.ih-grid` (the security hero's copy
  beside the facts plate), `.four`, `.leadins`, `.card`, `.evidence`;
- product and install (their own section, at the end, scoped to `.page-product` and
  `.page-install`): the hero grid, `.flow` copy columns, `.flip` for a visual on the
  left, `.it`, `.steps`.

Each page has a 60 KB budget for its HTML and the CSS it loads. The
phone screens' row (S-10 on the iOS hero and under the product page's `#ios`) left
with its placeholders; when the captures land, bring its rules back from git history
(`git show cd41d496:website/css/site.css`, `.phones`). A row that scrolls sideways
edge to edge, as it does on phones, draws its focus ring inside
(`outline-offset: -3px`), where the viewport cannot cut it off.

Corners are 2 px wherever one shows; focus is the cyan ring (3 px, 2 px gap) from
`:focus-visible`, and the root's `scroll-padding-block` (16 px) keeps a focused
element's ring clear of the viewport's top and bottom edges; the era stripe plays once. The gallery loop can be paused. Both start still under `prefers-reduced-motion`.

### The glass study on the home page

The hero shows one daylight scene: four equal-size panes of glass on parallel
tracks, seen by a fixed, level camera. Each pane slides along its track and
lifts slightly; the pointer shifts the panes and moves the sun. Drag the
artwork horizontally to scrub. Pause sits on its lower right corner and is the
only control: there is no scene picker and no full-screen view (the two other
studies the design branch compared are in git history,
`git log -- website/img/orbit.webp`). Headline treatment and gallery
layout are isolated in `css/gallery.css`.

`js/gallery.js` starts the renderer only when the gallery is visible and
motion is enabled. It suspends playback offscreen and in background tabs.

In `js/glass.js`, a single window lights the walls, floor and bevels and appears in
reflections on the glass. Camera and sun rays visit panes in distance order,
shifting sideways as they refract. Each crossing attenuates six wavelength
bands according to the path length through the glass. The optical densities
are tuned to the brand colours. The room gets a soft contribution from
each pane and its sunlit footprint, an approximation of indirect light.

The shader takes four subpixel samples near silhouettes and high-contrast
edges and averages them in linear light. Mipmaps filter the concrete grain
at a distance. The generator and live view use the same noise seed and shader.

The WebP poster in `img/` works without JavaScript. Touch-only devices and
software renderers use a 14-second muted MP4 loop. A sustained low frame
rate also switches to the loop. Reduced motion or data saving starts with the
poster until the visitor chooses to play. The movie is under 1 MiB. To refresh
after a shader change run `python3 hack/website-glass.py` from the repository
root with Mesa EGL, Pillow, ModernGL and FFmpeg with libx264. Use `--still`
for just the poster. Run `make website-guard` after regenerating.

### The demonstration

`#demo` replays one person's request in a drawing so abstract that it reads as a
drawing: it carries no label or note saying so (the owner's call: such
disclaimers only confused visitors). It must never read as a feature of xbin:
what is shown is one person's request, and xbin is the window around it.

The window is an abstract xbin: the top bar, a screen with a tile, the
workspace agent's panel. It replays the product's own welcome tour in three
steps, two of them the person's (yellow) and one xbin's (cobalt): one short
sentence asked ("Chart new users from CRM"), one click on Apply, then the
team's app (`new-users`), live and fed by the CRM. The numbers on the window's
parts are the rail's.

CSS draws every state. The window's classes `s1`…`s3` (and `s2b`, the click)
say how far the replay is; what a step adds carries `data-at`, and
`js/story.js` only moves between the states, types the sentence and keeps the
rail in step. The page ships the window at its end (`s1 s2 s2b s3`), which is
what a visitor without JavaScript sees. With it, the window waits empty (the
agent's composer with the product's placeholder, the button saying Play) and
the replay plays once, when the window's middle comes up to the middle of the
screen (at once if the page opens past that point). It is paced as a teaching
animation: long pauses between steps and a slow cursor, the typing and the
reveals at a natural speed. Then it holds; Stop holds the step it reached, a
step of the rail shows that step's still, and under reduced motion it stands at
its end and nothing plays until asked. Nothing in it changes the window's size.
No workspace, CRM or model is behind it.

### The figures

The three figures under `#measured` run down to their values once, as most of
their row comes on screen: each from the round number in its `data-from` (60,
12, 30), with an ease-out over 1.5 s, 150 ms apart. The digits are tabular in a
box that keeps the start's width; the `<` of `<1` and the unit come in with the
value. A screen reader is given the final text throughout. Without JavaScript,
or under reduced motion, the figures stand at their values (the HTML's).

Its names are its own: `.mini` and `.ext` are taken (the hero's stripe, the
external link's arrow), which is why the bars are `.spark` and the outside
systems `.port`.

### Copy buttons

`js/copy.js` copies the selected starter prompt or command and announces
success in the page's polite live region. Prompts stay in the browser until
visitors choose to paste them into their trial. With scripting off, commands
remain selectable and the trial links work.

## Copy and links

Lead with the user's problem. Show how an agent builds an app, what the
operator decides and what IT can review. Keep examples clearly labelled.
Figures come from `hack/demo/measurements.md`. The home page's proof (`#measured`)
says what a visitor gets, in their words (a saved change on every open screen in
under a second, where the slowest of 90 saves took 0.34 s), and leaves room for a
smaller machine; the counts behind it, the caveat (15 failed writes) and the
machine are in its fold and, in full, on the product page. A figure nobody can
picture (millions of reads) stays out of the headline row.

“Try it free” links directly to `https://vcpu.sh/xbin`. Keep the alternate
`ssh xbin@vcpu.sh` command under a disclosure. Login and Get Your Workspace
both link to `https://service.xbin.dev/`. The short open-source self-hosting
option links to the full instructions on `/install.html`.

The home page's two calls to action (the hero and `#start`) are two-line buttons
(`.btn-two`: a `span` with what it opens, a `small` with what it takes), equal in
size and both filled, so neither reads as the weak one: “Open your demo workspace /
No signup, instant access, one hour” and “Get your own workspace / Hosted for you,
nothing to install”. The pair shares a row in equal halves where both fit and
stacks where they do not; in the hero both stay inside the first screen
(checked from 1024 × 768 to 3840 × 2160).

A headline says what xbin does for the reader on its own, without the rest of
the page or a narrator to explain it (“Enabling rapid change.”, “Build systems
like a high-level executive.”). The starter prompts in `js/story.js` are ones a
visitor would really use: their own CRM, orders, accounts and machines, never a
mock or sample of one, each ending by telling the agent to ask for what it
cannot know. The page gives no advice on sample data or secrets; the demo
workspace says for itself that it is a demo.

## Assets

- **Fonts** (`fonts/`, each family's OFL licence beside it): Bricolage Grotesque 600
  and 800, Instrument Sans 400 and 600, JetBrains Mono 400, 500 and 700, as Google
  Fonts' latin subsets; plus `instrument-sans-{400,600}-sym.woff2` (the arrows,
  U+2190–2199, for ↗) and `bricolage-grotesque-800-sym.woff2` (→ ≤ ≥), instanced from
  the upstream variable fonts at the same coordinates with fontTools and loaded by
  `unicode-range`. While the display face loads, a device that has Arial Black
  draws it at 88 % (`"Arial Black Fit"` in `css/tokens.css`, `size-adjust`):
  Bricolage's width, so a headline breaks on the same words before and after
  the swap. Unadjusted it is an eighth wider, the home page's headline took a
  line more on a phone, and the copy under it jumped when the font arrived.
- **The home page's headline** is three lines on desktops and phones ("Software has /
  entered its / exponential era.", two on a tablet). Its size, `--hs` on `.hero-copy` in
  `css/gallery.css`, makes the longest line (7.25 em) fill the column: `100cqw / 7.3`,
  or less where a short, wide screen needs it for the calls to action. The kicker above
  it is sized from `--hs` by `--kick`, the ratio of the two measured widths, so its row
  (the bars and the words) is as wide as the headline's widest line; a change to either
  text means measuring both again.
- **Marks:** `img/mark.svg`, `img/wordmark.svg` (wordmark A) and `favicon.svg` are
  copies of `plans/brand/marks/`; `apple-touch-icon.png` is `icon-1024.svg` at 180 px
  (`rsvg-convert`, then `oxipng`). Swapping in wordmark B is more than the file: B is
  wider (852 × 244, 3.49:1, against A's 2.54:1), so its `<img>` sizes change with it, on
  every page and in `og.html`. From `lockup-b.svg`'s unit (the word's ascender 1u under
  the tile's top, 2u from it): the header's 73 × 21 with `.lockup img+img{margin-top}`
  3.5 px (A: 51 × 20, 5 px), the footer's 105 × 30 with `.foot-lockup img+img` 5 px
  (A: 61 × 24, 11 px), `og.html`'s 154 × 44, then `make website-og`. The guard fails on
  a wordmark `<img>` whose sizes do not fit the file in use.
- **Aurora's logo** (the footer's "An Aurora Brand" line): `img/aurora-light.svg` and
  `img/aurora-dark.svg` are Aurora's logo pack's `Aurora_Logo_Brand(LIGHT THEME).svg` and
  `(DARK THEME).svg`, with only the root element's `width`, `height` and `viewBox`
  cropped to the drawing (`60 60 588 142` of 708 × 262), so the `<img>` is the logo's
  height: 83 × 20, half the footer's 40 px mark. A `<picture>` picks the dark file
  under `prefers-color-scheme: dark`. `make website` ships them with the rest of `img/`.
- **The original glass hall:** the generated masters, with their prompts and reports, are in
  `art/` (`hall-day.jpg` and `hall-night.jpg`, both 2736 × 1536, with the `.json` beside
  each). `art/` itself is not served. The original hero files are in `img/`, written
  from the masters by `make website-images` (`hack/website-images.py`, Pillow with
  AVIF) as AVIF with a JPEG fallback, at 1× and 2×:
  - the square the hero's portrait column shows (`hall-{day,night}-880` and `-1536`), the
    master's full height cut at 70 % across so `object-position: 70% 62%` keeps the
    art direction's framing. The column is at most 880 px tall, and 1536 is the
    masters' height;
  - the full frame for the phone strip (`hall-{day,night}-strip-900` and `-1800`).

  The script refuses any file over 240 KB, so the hero's largest candidate stays inside
  the first-screen budget. The night image is the 2k replacement that `site/visuals.md`
  P-2 commissioned. Its report lists the four takes, the edit that took the ceiling out
  of the frame and the one retouch.
- **The film** (F-1, the 12 s loop) waits for the product theme. Its poster frames
  `img/film/F-1-{day,night}-poster.webp` are flat placeholders in the product theme's
  shell background, there only for building the markup. They never ship: the sections
  ship without the film until it is shot, and `make website` leaves `img/film/` out of
  `dist/` until `media.lock` pins the film. Its MP4 and WebM go in `media/` (below).
- **Product shots.** `shots.todo.md` lists each one with its persona, screen, size,
  theme, mat and file names. Each sits in `figure.shot` with `data-shot` naming the
  capture `site/visuals.md` asks for (`grep data-shot` lists them), as a `<picture>`
  with the Concrete Day source for light and the Concrete Night one for dark, below the
  first screen with `loading="lazy"`. The masters are in `art/shots/` (WebP, 3200 ×
  2000); `make website-images` writes their web sizes to `img/shots/`
  (`<ID>-<light|dark>-{800,1600}.{avif,webp}`).
  - **The brand-terminal shots** (S-4 `bx --help`, S-5 the grants file's diff, S-11 the
    installer on a fresh machine, S-12 the apps as folders) are captured: real sessions,
    recorded byte for byte by `hack/website-terminal-record.py` (each `art/shots/<ID>.session`,
    with the steps typed, the machine and the shell in its `.json`) and replayed into
    the product's own terminal emulator, xterm.js, set up as the brand terminal by
    `hack/website-terminal.mjs` (its header has the window size and why it is 800 × 500).
  - **The home page's tour** (S-13 to S-16, "Build it where it runs") shows no code,
    terminal or settings file: one person's screen with four apps, the agent's answer to
    a plain question, an app an agent built, and a nightly report its schedule delivered.
    Each step names what xbin gives the visitor (a workspace for every role, tailored
    agentic harnesses, persistent team apps, deployed automations), with claims the
    product page backs; saying what the screen shows is the caption's and the alt
    text's job, never the step's.
    Captured from the Larkspan demo set at 1376 × 860 CSS px at 2× (`shots.todo.md` has
    the commands). The page loads only the light sources, one step at a time.
  - **The product UI shots** (S-6, S-7, S-10) wait for their captures; until one is
    captured, its section ships without it, as the film's do, and a comment marks where
    it goes. S-2 (the working canvas) and S-9 (view-as-user) are captured from the
    Larkspan demo set (`hack/demo/cam/shots/site-workspace.js`, `site-admin.js`, at
    1600 × 1000 CSS px at 2×; masters by `hack/demo/readme-shots.py site`).
  - While a page is built, a shot that waits may hold its place as a concrete frame at
    its aspect in its mat (`.ph`, `.ph-phone` for a phone screen), `aria-hidden` with
    a visible `<mark data-todo="shot">S-…</mark>` and no alt (the alt goes on the
    capture). The guard counts them, and `make website` refuses to deploy one.
- **The curve** uses the GitHub Innovation Graph snapshot in
  `data/github-pushes.json`. Its source URL pins the CSV revision and the
  SHA-256 covers the downloaded file. Sum public Git pushes by quarter
  across reporting economies, omitting the EU aggregate to avoid counting
  member countries twice. Pushes measure activity. They do not measure
  productivity or establish the cause of the increase.
  `make website-chart` rebuilds the SVG and its accessible labels offline in
  `index.html`. The monotone cubic curve passes through each observation.
  The slider reads the original counts. `focus` in the JSON names the quarter
  the plot opens on: its point, its label and the year-over-year figure beside
  the title (2026 Q1, +80%; the curve still runs to the latest quarter, and a
  mouse that leaves the plot returns it there). Without `focus` it opens on the
  latest quarter; a refresh keeps it while the new file has that quarter. To refresh, download `data/git_pushes.csv`
  from a specific commit of `github/innovationgraph` and run
  `node hack/website-chart.mjs /path/to/git_pushes.csv COMMIT_SHA` with its
  full 40-character revision. Review and commit the JSON and HTML together.
- **Media over 1 MiB** (the 12 s film, later) stays out of git: it lives in
  `website/media/` (gitignored) and `media.lock` pins each file's sha256 and source.

### og.png

`og.html` is the share card's artwork (1200 × 630, light only). After editing it,
re-render it: `make website-og` (Playwright from `PLAYWRIGHT_DIR`, which
`hack/dev-setup.sh` writes into `.dev.mk`, over `file://`; then pngquant and oxipng
when installed).

## Build

```
make website        # website/dist: every page, css/, fonts/, img/ (but img/film/
                    # until the film is locked), js/, data/, app/, install.sh,
                    # og.png, favicon.svg, apple-touch-icon.png, media/ as
                    # media.lock pins it, static/helpers/
```

It runs the site's guard with `--dist` first, which refuses a site that is not ready to
deploy (below, "Checks"). `dist/` is the deployable artifact (any static host, GitHub
Pages, an object store). Among the refusals: every prebuilt helper set
`hack/helpers.sha256` lists must be staged, each `<group>/<key>/<arch>.tar.zst` in
`website/static-helpers/` with the sha256 the manifest pins. The site serves them at
`https://xbin.dev/static/helpers/…` (`make helpers`; docs/maintenance.md → "Prebuilt
helpers"; `hack/helpers-static.sh` stages them into the gitignored
`website/static-helpers/`, binaries never tracked, or download the sets the live site
serves and check their sums), and a deploy without one would send everyone's
`make helpers` for that set back to building from source.

Deploying: commit, then run the maintainers' site deploy (a playbook in the project's
infrastructure repository, kept apart from this one). It runs
`make website` itself, unpacks `dist/` once into a release directory on the project's
VPS and switches the served copy to it in one atomic rename; a rollback points it back
at an older release. Caddy serves the headers, types and caching (`install.sh` as
`text/plain`, `app/ios.json` as `application/json` cached a minute). Then a smoke check
against the live site: `/`, `/install.sh` (byte-identical, `sha256sum` against
`INSTALL_SH_SHA256` in `hack/check-website.mjs`), `/app/ios.json`, `/privacy.html`,
`/og.png` and one `/static/helpers/<group>/<key>/amd64.tar.zst` answer 200, and the
browser pass against what the host serves (`make website-check
WEBSITE_CHECK_FLAGS="--dist --origin https://xbin.dev"`) finds nothing.

## Checks

Two layers. `make website-check` runs both; `make guards` (and CI) runs the first.

The guard, `make website-guard` (`hack/check-website.sh`, no browser; its tests,
`hack/check-website.test.mjs`, break each rule on a copy of the site):

- **Preserved files:** `install.sh` byte-identical to the bootstrap master had; the
  privacy page's title, description and words unchanged (normalized text, pinned by
  digest: a deliberate change updates `PRIVACY_TEXT_SHA256` in
  `hack/check-website.mjs`, `--privacy-digest` prints it); `app/ios.json` parses as the
  kill switch.
- **No third-party loads:** no `src`, `srcset`, stylesheet, icon, preload or prerender
  link, `url()`, `@import` or JS import points at another site; no script names an
  absolute or protocol-relative URL in a string (what `fetch`, `sendBeacon`, a
  WebSocket or `new Image().src` would reach); no `ping` attribute; external links
  only to the allowed URLs.
- **Nothing stored:** no `document.cookie`, `cookieStore`, `localStorage`,
  `sessionStorage`, `indexedDB`, `openDatabase`, `caches` or `serviceWorker` in any
  script.
- **Budgets, per page** (KB of 1,000 bytes, uncompressed): HTML and its CSS ≤ 60, JS ≤ 80,
  fonts ≤ 200 (every face the CSS declares), first-screen images ≤ 250 (every image
  without `loading="lazy"` counts; a `<picture>` by its largest candidate).
- **One header, one footer:** the shared blocks identical on every page but for
  `aria-current`. Every header links directly to the browser trial.
- **Images and colours:** every `<img>` has `alt`, `width` and `height`; no hex colour
  outside `tokens.css`, in a `style` attribute or an inline SVG `fill`.
- **Ids:** no `id` on more than one element of a page (a script asking for it gets the
  first, whatever it meant).
- **The mark:** `img/mark.svg` and `favicon.svg` are the masters in
  `plans/brand/marks/`, byte for byte; `img/wordmark.svg` is wordmark A or B, and every
  `<img>` of it is sized to that file's proportions.
- **Media:** `media.lock` well formed.

It also counts what is still open: data slots, `TODO-COPY` gaps, shots waiting for
their capture, stub pages.

With `--dist` (what `make website` runs), the guard holds the site to what may be
deployed, and fails on any of: a `{{DATA}}` slot, a shot waiting for its capture or a
stub page on any page; a file `media.lock` pins missing from `website/media/` or not
matching its sha256; a prebuilt helper set `hack/helpers.sha256` lists missing from
`website/static-helpers/` or not matching its sha256.

The browser pass, `hack/website-check.mjs` (Playwright from `PLAYWRIGHT_DIR`, as for
`make website-og`): every page at 360, 390, 768, 1024, 1440 and 1920 px wide, in
light, dark and reduced motion, and at 320 px (WCAG's reflow width, a desktop at
400 %) for overflow only, served by `python3 -m http.server 9424 --bind 127.0.0.1`,
which it starts and stops (it refuses a port someone else holds). About 30 s. A page
fails on:

- a console error or an uncaught exception;
- a request that leaves `127.0.0.1:9424` (blocked, and named);
- horizontal overflow: the page scrolls sideways, a box runs past the viewport's
  edge with nothing of the page's own to scroll or clip it, or a command does not fit
  its line (it scrolls with no scrollbar shown, so its end would be hidden); again
  with every `<details>` open;
- layout shift over 0.05 (the largest session window, as Chrome counts CLS) while
  the page loads and is scrolled to its end. The fonts are held until the first paint
  and then let in one at a time, as on a first visit, so a font swap that moves the
  page counts on every run;
- a focusable element without a visible focus ring: every element Tab reaches (and
  what each `<details>` reveals) must match `:focus-visible`, be shown and not covered,
  and draw its ring at 3:1 or more against the ground around it with at least 60 % of
  the ring inside the viewport and the boxes that clip it;
- a missing image: an `<img>` that did not load, a request that failed or answered
  4xx/5xx, or a `src`/`srcset` candidate the server does not have (the 2× files and the
  dark sources included). An image request the browser itself cancelled is not one:
  the home page's tour swaps its screenshot as a step opens;
- an animation that runs under `prefers-reduced-motion`.

`WEBSITE_CHECK_FLAGS` passes its flags: `--dist` checks `website/dist` as
`make website` left it, `--origin https://HOST` checks the pages that copy lists as
that origin serves them (a deployed site, with its headers: the CSP, the types; no
local server; requests leaving that origin are the ones blocked), `--page NAME` one page, `--shots DIR` also writes full-page
screenshots of every page at 1440 × 900 and 390 × 844 (DPR 2), light and dark.

## Preserved URLs

| URL | Serves |
|---|---|
| `https://xbin.dev/` | `index.html` |
| `https://xbin.dev/install.sh` | the bootstrap installer, byte-identical across the redesign |
| `https://xbin.dev/app/ios.json` | the iOS app's kill switch (below) |
| `https://xbin.dev/privacy.html` | the privacy policy |
| `https://xbin.dev/og.png` | the share card (`og:image`, 1200 × 630) |
| `https://xbin.dev/static/helpers/…` | the prebuilt helpers (`website/static-helpers/`) |

New with Base Two: `/product.html`, `/security.html`, `/install.html`, `/ios.html`,
`/404.html`, `/favicon.svg`, `/apple-touch-icon.png`, `/css/`, `/fonts/`, `/img/`,
`/data/github-pushes.json`, `/js/copy.js`, `/js/story.js`, `/js/gallery.js`, `/js/glass.js`. No longer served: the old site's `/js/` islands, `/vendor/`,
`/shots/` and its IBM Plex fonts (`website/shots/` stays in git for the repository
README's images: `readme-*.webp`, stills from the demo set, `hack/demo/stills.js`, made
from its PNGs by `hack/demo/readme-shots.py readme`).

### app/ios.json: the iOS app's kill switch

`https://xbin.dev/app/ios.json` is the iOS app's remote kill switch (plans/native.md
§23): `{"nativeRuntime": {"disabled": false, "disabledBuilds": []}}` — `disabled:
true`, or a build number (`CFBundleVersion`) in `disabledBuilds`, turns native tile
views off in the app (tiles open as web pages) without an app update. The app re-reads
it every 6 hours, fails open (an unreachable or unreadable file never turns anything
off) and ignores an answer older than a week. Serve it as `application/json`, uncached
or with a short max-age.

## install.sh and releases

`install.sh` is a deliberately tiny, auditable bootstrap, and **100% static across
releases**: at run time it resolves the latest semver tag from the GitHub tags API (no
auth, no jq; `XBIN_VERSION=vX.Y.Z` pins one, resolution failure exits with the pin
instructions), fetches that tag's `deploy/install.sh`, and runs it with `XBIN_REF`
pinned to the same tag, so a piped install always builds a *released* tree, never
master. Arguments pass through (`… | sh -s -- --check-only`).

**Release flow** (each release): tag `vX.Y.Z` on master and push the tag. That's it:
the bootstrap picks it up on the next run. Only when the bootstrap or the site
*themselves* change: sync the `releases` branch (`git push origin master:releases`) so
the stable raw URL
`https://raw.githubusercontent.com/xbin-dev/xbin/releases/website/install.sh` serves the
current copy, and redeploy the site (`--tags site`, above).
