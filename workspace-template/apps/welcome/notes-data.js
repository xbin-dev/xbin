/**
 * notes-data.js — what the welcome tile's working parts say (notes.js
 * draws them). Three levels: a note (title, teaser, intro, its docs page),
 * its children ("pull a thread"), each a short page. Everything here is
 * distilled from AGENTS.md and /docs/ — if you change behaviour in the
 * workspace, keep these notes honest too. A note's id and its children's
 * are its deep link (#storage/kv): never rename one.
 */
import { html } from '/vendor/lit-all.min.js';
import { MODEL } from './model.js';

export const NOTES = [
  {
    id: 'agent', title: 'Workspace agent',
    featured: true, badge: 'start here', opens: true,
    teaser: 'ask it for an outcome: it plans the work, hands building to each tile\u2019s own agent, and asks you before anything changes',
    intro: html`
      <p>Your <strong>workspace agent</strong> is one agent of your own that
      works across the whole workspace: it looks at what you can see, plans,
      hands building to each tile's own coding agent, and reports back. It acts
      with your access and never more.</p>
      <p>Open it with the <strong>workspace agent</strong> chip in the top bar
      or <strong>Ctrl+J</strong> (<strong>⌘J</strong> on a Mac); on a phone it is
      the agent's button in the top bar. Say what you want and how you'll know
      it's done — it works out the steps.</p>
      <p><strong>It asks before it changes anything.</strong> Every step with a
      side effect waits for your approval on xbin's own sheet, never in the
      agent's page, and the dock's <em>Waiting for you</em> lists what waits.
      Until an admin connects a language model and turns workspace agents on,
      an admin's chip reads <em>set up workspace agent</em> and nobody else has
      one.</p>`,
    docs: 'workspace-agent.md',
    children: [
      {
        id: 'open', title: 'opening it',
        teaser: 'the chip, Ctrl+J, or a tile\u2019s menu',
        body: html`
          <p>The <strong>workspace agent</strong> chip sits in the top bar, left
          of <em>settings</em>, with the number of things that wait for you.
          It opens the dock beside the screen; <strong>Ctrl+J</strong> /
          <strong>⌘J</strong> does the same unless a field or a terminal has the
          keys.</p>
          <p>About one tile: right-click it (or its tile menu button) →
          <em>Ask my agent about this tile</em> — the message box then says what
          your next message is about. On a narrow screen the dock is the whole
          page, and the same button closes it. <code>/xbin/agent</code> is the
          dock as a page of its own.</p>`,
      },
      {
        id: 'approvals', title: 'it asks first',
        teaser: 'Waiting for you, and xbin\u2019s own approval sheets',
        body: html`
          <p>The agent files each side effect exactly as it will be sent — a call
          to a tile, a tile agent's start, a new tile — and the approval opens as
          xbin's own sheet: what xbind read of the request, the agent's words
          quoted as the agent's, and <strong>Deny</strong>, <strong>Ask for
          changes…</strong> or the action itself (<em>Allow once</em>,
          <em>Create the tile</em>, <em>Start</em>). The agent's page can't draw
          an approval of its own.</p>
          <p>A request waits up to 24 hours in <strong>Waiting for you</strong>
          (the dock's header), so nothing is decided while you're away.
          <strong>Pause</strong> stops every call of your agent at once, and
          <em>Approvals</em> lists the standing ones, each with <em>Take
          back</em>.</p>`,
      },
      {
        id: 'tile-agents', title: 'tile agents build',
        teaser: 'each tile\u2019s own coding agent does the building',
        body: html`
          <p>The workspace agent never edits a tile's code itself. It briefs that
          tile's own coding agent — Claude Code, Codex, Gemini CLI or OpenCode,
          your pick on the approval — which works in the tile's sandbox. Its card
          says where it stands (<em>starting</em>, <em>working 4:10</em>,
          <em>finished</em>), and <strong>Open</strong> shows its session live in
          the tile's window.</p>
          <p>Work of several steps comes as <strong>one plan</strong>: one review,
          a line a step, ticked lines applied with <em>Apply</em>. A binding's tile
          can be changed there first (<em>Change…</em>), and a tile the plan makes
          opens on your screen.</p>`,
      },
    ],
  },
  {
    // (the page's "mental model" section until D328: one drawing now, model.js; its old anchor #model-h lands here)
    id: 'model', title: 'The mental model',
    featured: true, badge: 'start here',
    teaser: 'how the pieces fit: the workspace and its shell, tiles with their backends and data, the agents that work in them, and what you approve',
    intro: MODEL,
    docs: 'index.md',
  },
  {
    id: 'building', title: 'Building & Terminal',
    teaser: 'a tile\u2019s >_ opens its window: terminals and coding agents, in that tile\u2019s sandbox',
    intro: html`
      <p>Every tile on a screen has a <strong><code>&gt;_</code> button in its
      title bar</strong>: it opens the tile's <strong>window</strong>, where a
      terminal or a <strong>coding agent</strong> (Claude Code, Codex, Gemini CLI,
      OpenCode) works in that tile's directory, in its own sandbox. Your
      workspace agent starts the same tile agents for you; here you drive one
      yourself. Save a file and the tile reloads; save backend code and it
      recompiles and swaps in live.</p>
      <p>The agent already knows how xbin works — every workspace ships an
      <code>AGENTS.md</code> at its root that these agents read automatically. And
      one thing to keep straight from day one: the filesystem you <em>build</em>
      in is not the sandbox your component is <em>deployed</em> into. The three
      notes below cover exactly that.</p>`,
    docs: 'getting-started.md',
    children: [
      {
        id: 'the-button', title: 'the >_ button',
        teaser: 'a tile\u2019s window: its sessions, files, changes and logs',
        body: html`
          <p>Every tile's title bar has a <strong><code>&gt;_</code>
          button</strong>. It opens the tile's window, laid out like an IDE: a
          tool strip (Files, Changes, PRs, Deploy, Logs) and panes of tabs. A
          pane's <strong>+</strong> starts a terminal (<em>Bash</em>) or a coding
          agent's session in that tile's directory, in its dev sandbox; close the
          window and reopen it later, and the sessions are still there. (A
          full-page frame outside the shell shows a small corner button that
          does the same.)</p>
          <p>The terminal's API identity is <strong>the tile itself</strong>, not
          you: <code>$XBIN_TOKEN</code> in the shell acts as that component —
          its API, its resources, its granted calls — so admin endpoints and
          other tiles' surfaces 403 by design. There is <strong>no root
          terminal</strong>: create tiles from the canvas (right-click →
          <em>Create a new tile</em>) or the Tile Manager; workspace-wide admin
          lives in the browser or host-side <code>bx</code>.</p>
          <p>The window's status bar holds the session's settings: its
          <strong>network scope</strong> (internet by default, so <code>git
          clone</code> / <code>go get</code> just work), which tile API it may
          call, and the reset of the sandbox. The <strong>isolation</strong> note
          has the full story.</p>`,
      },
      {
        id: 'with-agent', title: 'build with an agent',
        teaser: 'a pane\u2019s + starts one; AGENTS.md tells it the rules',
        body: html`
          <p>The intended workflow is agent-first. In the tile's window, a pane's
          <strong>+</strong> offers the coding agents by name — or run one in a
          terminal — and you say what you want:</p>
          <pre>$ claude            # or: opencode
> add a "done" toggle to each item and persist it</pre>
          <p>It edits files in place; every save reloads the tile, so you watch
          it come together beside the window.</p>
          <p>Why it gets xbin right without you explaining any of this: the
          <strong>workspace root carries <code>AGENTS.md</code></strong> (symlinked
          as <code>CLAUDE.md</code>) — a self-contained builder reference (manifest
          schema, the SDK, resource APIs, the mistakes to avoid) that these agents
          read on startup. Every terminal sees it one level up, read-only, even
          though nothing outside the component itself is editable. And because
          your per-user <code>$HOME</code> is shared across <em>your</em>
          terminals, you log the agent in once and it stays logged in.</p>`,
      },
      {
        id: 'two-filesystems', title: 'terminal ≠ deployment',
        teaser: 'what you build in is not what the backend runs in',
        body: html`
          <p>The single most useful thing to internalize: <strong>the terminal's
          filesystem and the deployed backend's filesystem are different
          places.</strong></p>
          <p>In the <strong>terminal</strong> (build time) you get your component's
          dir read-write, your per-user <code>$HOME</code>, and a <strong>persistent
          dev layer</strong> — an <code>apt install</code> or a tweak under
          <code>/etc</code> sticks around between sessions.</p>
          <p>The <strong>deployed backend</strong> (run time) runs in its own
          sandbox, and it's stricter: its <strong>own source is read-only</strong>,
          the only writable places are the <strong>resource dirs</strong> it was
          granted, and its system dependencies come from the manifest's
          <code>setup</code> — <em>not</em> from whatever you apt-installed in the
          terminal. So:</p>
          <ul>
            <li>Backend needs a package? Put it in <code>setup</code>, don't just
            install it in the shell.</li>
            <li>Backend writes files or a database? Write into a
            <code>filesystem</code> resource — anything written next to your code
            is a throwaway overlay, gone on the next restart.</li>
          </ul>
          <p>The <strong>isolation</strong> and <strong>storage</strong> notes go
          deeper.</p>`,
      },
    ],
  },
  {
    id: 'glue', title: 'api glue',
    teaser: 'how tiles call each other — one switchboard, no direct wires',
    intro: html`
      <p>Everything is HTTP through xbind. A component at
      <code>apps/thing</code> serves its view at <code>/c/apps/thing/</code>
      and its backend at <code>/api/apps/thing/&hellip;</code>. Nothing talks
      to anything directly: every call goes through the daemon, which
      verifies <em>who</em> is calling, checks the grant, and injects
      verified identity headers before routing.</p>
      <p>That one hop is what makes the rest work — calls are attributed,
      permissions are enforced in one place, and integrating with an app is
      always "read its <code>API.md</code>, request a role, make HTTP
      calls".</p>`,
    docs: 'elements.md',
    children: [
      {
        id: 'frontend', title: 'frontend → api',
        teaser: 'xbin.fetch, and why raw fetch 403s',
        body: html`
          <p>Component pages get a <code>xbin</code> global injected. Use
          <code>xbin.fetch</code> for <em>every</em> <code>/api/</code>
          call — it attaches your frame token, so xbind knows which
          component is calling:</p>
          <pre>await xbin.fetch(\`/api/\${xbin.self}/items\`)   // your own backend
await xbin.fetch('/api/apps/calendar/events')  // another app — needs a grant</pre>
          <p>A raw <code>fetch()</code> to another element returns
          <strong>403 by design</strong>: without the frame token the call
          carries no identity at all — your frame is a sandboxed opaque
          origin, so the ambient session cookie neither reaches it nor would
          be honored from it. This is a feature, not a bug to work around.</p>
          <p>Live updates come over the bus, not polling:</p>
          <pre>xbin.bus.on('res:apps/thing/bus/', (topic, data) => { /* re-render */ })</pre>`,
      },
      {
        id: 'backend', title: 'backend → backend',
        teaser: 'outbound calls via the gateway socket',
        body: html`
          <p>Backends call other components through the gateway. In Go the
          SDK client is pre-wired:</p>
          <pre>resp, err := xbin.Client().Get("http://xbin/api/apps/calendar/events")</pre>
          <p>node / python need no SDK: send the request over the
          <code>XBIN_GATEWAY</code> unix socket with
          <code>Authorization: Bearer $XBIN_TOKEN</code>. That token is
          <em>this generation's</em> credential — it identifies your
          component, is rotated on every rebuild, and only carries the roles
          you were actually granted.</p>
          <p>The callee never sees the token; it sees the verified
          <code>X-XBin-From</code> / <code>X-XBin-Role</code> headers
          xbind injects after checking the grant.</p>`,
      },
      {
        id: 'discover', title: 'discovering an api',
        teaser: 'API.md is the contract; bx api reads it for you',
        body: html`
          <p>Every component that exposes roles ships an
          <code>API.md</code>: endpoints per role, plus a copy-paste
          <code>uses</code> snippet. <code>bx doctor</code> flags exposing
          components that don't have one.</p>
          <pre>bx api apps/calendar    # roles + API.md — everything needed to integrate
bx ls                   # what exists in this workspace</pre>
          <p>Integration is always the same three moves: read the
          <code>API.md</code>, add the <code>uses</code> entry to your
          manifest, get the grant (automatic same-scope, owner-approved
          across scopes — see <em>roles &amp; grants</em>).</p>`,
      },
    ],
  },
  {
    id: 'theme', title: 'light & dark',
    teaser: 'your page follows the person’s theme once it opts in — style with the tokens',
    intro: html`
      <p>The workspace follows each person's light or dark setting (their
      override in the shell's settings, else the system's). A tile's page
      follows too once it <strong>opts in</strong>:</p>
      <pre>&lt;html lang="en" data-bx-theme="auto"&gt;
&lt;link rel="stylesheet" href="/vendor/theme.css"&gt;</pre>
      <p><code>bx new</code> writes both. Style with the theme's
      <strong>tokens</strong> — <code>var(--bx-text)</code>,
      <code>--bx-panel</code>, <code>--bx-border</code>, <code>--bx-accent</code>,
      <code>--bx-radius</code>, <code>--bx-font</code>, <code>--bx-mono</code>… —
      never a colour, font or corner of your own, and the page is right in
      both themes; <code>&lt;body class="bx"&gt;</code> styles your buttons and
      inputs as well (<code>class="primary"</code> for the one action that
      matters). The accent is for actions, selection and links; a status is
      an icon, a word and its colour.</p>
      <p>Icons: <code>&lt;bx-icon name="warning"&gt;</code> from
      <code>/vendor/bx-icons.js</code> — drawn glyphs, not emoji. Code that
      paints (a canvas, a chart) reads a token with <code>token()</code> from
      <code>/vendor/bx-theme.js</code> and repaints in
      <code>onAppearance()</code>. A page that doesn't opt in stays dark,
      whatever the person picked.</p>
      <p>How a tile should look with them (calm panels, the accent for
      actions only, square corners, plain words, the plan before the ask):
      <a href="/docs/design.md" target="_blank">docs/design.md</a>.</p>`,
    docs: 'frontend-kit.md',
  },
  {
    id: 'auth', title: 'auth & identity',
    teaser: 'your path is your identity; xbind vouches for every call',
    intro: html`
      <p>A component's <strong>path is its identity</strong> —
      <code>apps/email</code> <em>is</em> the principal. There are no
      accounts to create and no passwords between components: xbind
      authenticates every request itself and tells the callee who called,
      via headers only it can set.</p>
      <p>The core rule: <strong>never verify auth yourself</strong>. Strip
      nothing, check nothing, sign nothing — trust exactly the verified
      headers you receive, and nothing else.</p>`,
    docs: 'auth.md',
    children: [
      {
        id: 'principals', title: 'the principals',
        teaser: 'admins and users are people; elements are least-privileged tenants',
        body: html`
          <p>The callers, in descending trust:</p>
          <ul>
            <li><strong>Admins</strong> — the workspace owner token (host-side,
              <code>.xbin/token</code>) and admin <em>users</em>. Pass every
              permission check as role <code>admin</code>.</li>
            <li><strong>Users</strong> — signed-in people with per-tile levels
              (read / write / terminal) and org memberships. Humans, not
              code.</li>
            <li><strong>Element frontend</strong> — a frame token that
              <code>xbin.fetch</code> attaches. Its only credential: tile
              frames are sandboxed, so no session cookie rides along.</li>
            <li><strong>Element backend / terminal</strong> — a tile-scoped
              token: the component acting as itself.
              <strong>Default-deny</strong>: no grant, no call. A terminal is
              <em>not</em> you — its <code>curl</code> follows the tile's
              grants.</li>
          </ul>
          <p>So humans hold the authority and running code is a tenant — an app
          you forked from the internet can't read your email unless someone
          granted it that role.</p>`,
      },
      {
        id: 'headers', title: 'verified headers',
        teaser: 'X-XBin-From / X-XBin-Role — the only truth',
        body: html`
          <p>xbind <strong>strips</strong> any inbound
          <code>X-XBin-*</code> headers, then injects verified values after
          checking the grant. By the time a request reaches your backend,
          <code>X-XBin-From</code> and <code>X-XBin-Role</code> are
          trustworthy — a caller cannot forge them.</p>
          <pre>c := xbin.Caller(r)     // Go SDK: {From, Role, Owner, User, UserLevel}</pre>
          <p>node / python read the headers directly. When a
          signed-in human is driving the call, <code>X-XBin-User</code> /
          <code>X-XBin-User-Level</code> ride along — your own UI's calls run
          at the tile's full role even for read-level viewers, so gate
          destructive actions with <code>c.UserCanWrite()</code>.</p>
          <p>Corollaries: never trust a role from a request body, query
          param, or custom header — and never build your own token check on
          top. If you received the request at all, xbind already
          authenticated it.</p>`,
      },
    ],
  },
  {
    id: 'rbac', title: 'roles & grants',
    teaser: 'the callee declares roles, the caller asks, an admin approves',
    intro: html`
      <p>Permissioning is a three-way handshake. The <strong>callee
      declares</strong> what roles exist on it (<code>expose.roles</code>,
      each with a human description). The <strong>caller requests</strong>
      the roles it wants (<code>uses</code> in its manifest). The
      <strong>owner approves</strong> anything that crosses a scope
      boundary — inside one scope (one app), grants are automatic.</p>
      <p>Both halves are declarative and live in manifests, so access is
      reviewable in git: what an app <em>can</em> touch is written down,
      not implied by network reachability.</p>`,
    docs: 'auth.md',
    children: [
      {
        id: 'declare', title: 'declaring roles',
        teaser: 'expose.roles in the manifest, RoleFunc in code',
        body: html`
          <p>In the callee's <code>xbin.json</code>:</p>
          <pre>"expose": {
  "roles": {
    "reader": "Read thing data",          // description is required
    "writer": "Modify thing data"
  },
  "implies": { "auditor": ["reader"] }    // only for custom role names
}</pre>
          <p>Then guard handlers by role — the check is one wrapper, because
          identity was already verified upstream:</p>
          <pre>mux.HandleFunc("GET /items", list)                        // any granted role
mux.Handle("POST /items", xbin.RoleFunc("writer", add))  // writer and up</pre>
          <p>Exposing roles means shipping an <code>API.md</code> documenting
          what each role can do — it's the contract callers integrate
          against.</p>`,
      },
      {
        id: 'grant', title: 'requesting & granting',
        teaser: 'uses → pending → bx grant',
        body: html`
          <p>The caller asks in its own manifest:</p>
          <pre>"uses": [
  { "target": "apps/calendar",     "role": "reader" },
  { "target": "res:apps/me/db",    "role": "writer" }
]</pre>
          <p>Same scope → granted automatically. Cross-scope → the request
          sits <em>pending</em> until a human approves it — a workspace admin,
          or an org admin when the tile is org-owned and the target is within
          the org's allowance. You can watch your own tile's pendings (and who
          can approve them) in the <strong>organisations</strong> panel.
          Approving from a shell (role after the last colon):</p>
          <pre>bx grant apps/email apps/calendar:reader
bx grant --revoke apps/email apps/calendar:reader
bx grants                                # list everything, incl. pending</pre>
          <p>The grants panel on the root page does the same with clicks.
          Don't hand-edit the <code>grants</code> array in the workspace
          <code>xbin.json</code> — it's machine-rewritten.</p>`,
      },
      {
        id: 'convention', title: 'role conventions',
        teaser: 'reader ⊂ writer ⊂ admin, implication downward',
        body: html`
          <p>Stick to <code>reader</code> / <code>writer</code> /
          <code>admin</code> unless you have a real reason not to. They
          imply each other downward — <code>admin ⊃ writer ⊃ reader</code> —
          so a handler guarded with <code>RoleFunc("reader", …)</code>
          accepts writers and admins too.</p>
          <p>Custom role names are exact-match unless the callee's manifest
          declares <code>implies</code>. On <code>bus</code> resources,
          <code>subscriber</code> / <code>publisher</code> are aliases for
          reader / writer.</p>
          <p>And remember the escape hatch that isn't one: admins pass every
          check as <code>admin</code> — from the browser or host-side
          <code>bx</code>. A tile's <em>terminal</em> is not that: it acts as
          the tile and follows the tile's grants, which is exactly why code
          (and the agents driving it) never runs with your authority.</p>`,
      },
    ],
  },
  {
    id: 'vault', title: 'vault',
    teaser: 'per-tile secrets — never in source, manifests or env',
    intro: html`
      <p>Each element has a private key-value vault for third-party
      credentials — IMAP passwords, API keys. Secrets stop living in source
      files, manifests, or <code>.env</code>: code fetches them at runtime,
      and only its <em>own</em>.</p>`,
    docs: 'auth.md',
    children: [
      {
        id: 'use', title: 'using it',
        teaser: 'bx vault set + xbin.Secret',
        body: html`
          <p>You (the owner) write secrets in; the value is read from stdin
          so it never lands in shell history:</p>
          <pre>bx vault set apps/email imap-pass     # then type/paste the value
bx vault ls apps/email
bx vault rm  apps/email imap-pass</pre>
          <p>Values are write-only from shells and admin surfaces — ONLY the
          tile's running backend reads them (D30), so a leaked terminal or a
          curious admin tile can rotate secrets but never exfiltrate them:</p>
          <pre>pass, err := xbin.Secret("imap-pass")   // Go; own vault only</pre>
          <p>node / python fetch the same thing over the gateway
          (<code>/api/xbin/&hellip;</code> — see docs/protocol.md).</p>`,
      },
      {
        id: 'bounds', title: 'boundaries',
        teaser: 'no cross-element access — share via an API instead',
        body: html`
          <p><strong>There is no cross-element vault access.</strong> If two
          apps need the same credential, don't copy it into both vaults —
          put it in one element and expose a role-guarded API in front of
          it. The secret stays in one place; access is a revocable
          grant.</p>
          <p>Secrets are fetched at runtime, never injected into env — env
          leaks via <code>/proc</code>, error reports, and logs. Storage is
          <code>data/vault/</code>, xbind-owned, mode 0600, always
          gitignored, and excluded from <code>bx backup</code> unless you
          pass <code>--with-vault</code>.</p>`,
      },
    ],
  },
  {
    id: 'storage', title: 'data storage',
    teaser: 'kv, sqlite, files and blobs — declared per scope, granted like APIs',
    intro: html`
      <p>Backends must not keep state in RAM: <strong>every save is a new
      process</strong>, and idle backends are reaped. Anything you care
      about lives in a <em>resource</em> — declared in your scope, granted
      through <code>uses</code>, addressed as
      <code>res:&lt;scope&gt;/&lt;name&gt;</code>.</p>
      <pre>// apps/thing/scope.json
{ "resources": { "store": {"type":"filesystem"},
                 "kvx":   {"type":"kv"},
                 "files": {"type":"blob"} } }</pre>
      <p>Each granted resource shows up in the backend's env as
      <code>XBIN_RES_&lt;NAME&gt;</code>. Resources belong to the scope —
      they survive rebuilds, renames of code, and crashes.</p>`,
    docs: 'resources.md',
    children: [
      {
        id: 'kv', title: 'kv',
        teaser: 'namespaced key-value, ≤1 MiB per value',
        body: html`
          <p>The default choice for config, small documents, and anything
          JSON-shaped. Values up to 1 MiB.</p>
          <pre>kv := xbin.KV(xbin.Resource("kvx"))
kv.PutJSON("settings", s)
var s Settings; kv.GetJSON("settings", &s)
keys, _ := kv.List("item/")</pre>
          <p>No SDK? It's plain HTTP through the gateway:</p>
          <pre>GET/PUT/DELETE /api/xbin/kv/res:apps/thing/kvx/&lt;key&gt;</pre>`,
      },
      {
        id: 'filesystem', title: 'filesystem',
        teaser: 'a rw directory — same-scope only',
        body: html`
          <p><code>XBIN_RES_STORE</code> is a <strong>directory</strong> path
          your backend can write — a db, files, a cache, anything. It's bound
          read-write and backed up. Write only inside it; anywhere else is a
          throwaway overlay.</p>
          <pre>dir := xbin.Resource("store")
db, _ := sql.Open("sqlite", dir+"/app.db?_pragma=journal_mode(WAL)")</pre>
          <p>(<code>type:"sqlite"</code> is a convenience — the same rw dir with
          <code>XBIN_RES_&lt;N&gt;</code> pre-pointed at a <code>.sqlite</code>
          file.) Same-scope only, deliberately: direct file access across trust
          boundaries corrupts data and blurs permissions. If another app needs
          your data, expose a role-guarded API — "email reads calendar" is a
          reader grant on calendar's API, never a shared file.</p>`,
      },
      {
        id: 'blob', title: 'blob',
        teaser: 'file store for attachments and uploads, ≤256 MiB/write',
        body: html`
          <p>A path-addressed file store for things too big or too binary
          for kv — attachments, images, exports.</p>
          <pre>GET/PUT/DELETE /api/xbin/blob/res:apps/thing/files/&lt;path&gt;</pre>
          <p>Writes up to 256 MiB. Frontends can fetch blob URLs with
          <code>xbin.fetch</code> like any other API path. Don't reach into
          <code>data/</code> on disk — the broker's layout is not API; the
          HTTP surface is.</p>`,
      },
    ],
  },
  {
    id: 'events', title: 'events & time',
    teaser: 'bus for "something changed", cron for "do this later"',
    intro: html`
      <p>Two resources cover async: a <strong>bus</strong> for live
      change-notifications, and <strong>cron</strong> for scheduled work.
      Between them there is no reason for a backend to sit in a loop — and
      it couldn't anyway, since idle backends get reaped.</p>`,
    docs: 'resources.md',
    children: [
      {
        id: 'bus', title: 'bus',
        teaser: 'at-most-once notifications — not a queue',
        body: html`
          <p>Publish from anywhere, subscribe in frontends:</p>
          <pre>// backend (Go)
xbin.Publish(xbin.Resource("bus"), "changed", payload)

// frontend
xbin.bus.on('res:apps/thing/bus/', (topic, data) => refresh())</pre>
          <p>Delivery is <strong>at-most-once</strong>: offline subscribers
          miss messages, and that's fine — the bus says <em>"something
          changed, go look"</em>, while truth lives in kv/sqlite. If you
          need every message processed, it's not a bus problem: persist work
          items and sweep them with cron.</p>
          <p>Backends don't subscribe (they'd be reaped mid-listen) —
          frontends subscribe, backends sweep.</p>`,
      },
      {
        id: 'cron', title: 'cron',
        teaser: 'scheduled POSTs to your own endpoints',
        body: html`
          <p>Cron delivers scheduled POSTs to your own API — it wakes an
          idle backend, so periodic work costs nothing between runs:</p>
          <pre>PUT /api/xbin/cron/jobs
{ "name": "sweep", "resource": "res:apps/thing/cron",
  "schedule": "*/5 * * * *", "path": "/sweep", "role": "admin" }</pre>
          <p>Make handlers <strong>idempotent</strong> — a tick can arrive
          twice or land during a blue/green swap. <code>bx cron ls</code>
          shows what's scheduled. Never substitute a sleeping loop: it dies
          with the process, silently.</p>`,
      },
    ],
  },
  {
    id: 'lifecycle', title: 'backend lifecycle',
    teaser: 'a save is a new process; design for the swap',
    intro: html`
      <p>Backends are cattle with a very short memory. They start lazily on
      the first request, get <strong>reaped after ~30 min idle</strong>
      (the next request revives them in ~200 ms), and every save replaces
      the process entirely. State you care about goes in resources —
      <em>data storage</em> is the other half of this note.</p>`,
    docs: 'elements.md',
    children: [
      {
        id: 'swap', title: 'the swap',
        teaser: 'blue/green on every save, 30 s drain',
        body: html`
          <p>On save, xbind builds the new generation and swaps traffic to
          it. In-flight requests on the old process finish; long-lived
          WebSocket / SSE connections die at the <strong>30-second
          drain</strong> — so frontends must reconnect (the injected
          <code>xbin.events</code> / <code>xbin.bus</code> clients already
          do).</p>
          <p>Handle SIGTERM for a clean drain — <code>xbin.Serve</code> and
          the <code>bx new</code> skeletons do it for you. Each generation
          gets a fresh gateway token, so nothing from the old process stays
          usable.</p>`,
      },
      {
        id: 'broken', title: 'when it breaks',
        teaser: 'bx logs first, always',
        body: html`
          <p>A backend that crashes <strong>3× fast</strong> is marked
          <code>failed</code> and stays down until you save a change — no
          crash-loop burning CPU. Build errors overlay the component's frame
          with compiler output until the next good save.</p>
          <pre>bx status              # building | healthy | failed (+ error)
bx logs -f apps/thing  # stdout/stderr, per generation
bx doctor              # manifest errors, missing API.md, dangling deps</pre>
          <p>Saves are picked up within ~300–500 ms; Go swaps in about a
          second. After structural changes (new scope.json, renames), give
          the scanner a beat, then <code>bx doctor</code>.</p>`,
      },
    ],
  },
  {
    id: 'isolation', title: 'isolation',
    teaser: 'every backend and terminal is a sandbox — default-deny, per-component',
    intro: html`
      <p>Nothing runs in the open. Each component's <strong>backend</strong> runs
      in its own sandbox (Linux namespaces over an overlay rootfs), and each
      <strong>terminal</strong> is boxed to the component it was opened on. The
      rule everywhere is <em>default-deny</em>: you get your own code, your granted
      resources, and nothing else — not other components, not the host, not the
      network — until something is explicitly wired.</p>`,
    docs: 'isolation.md',
    children: [
      {
        id: 'backend-box', title: 'the backend sandbox',
        teaser: 'your dir (read-only), your resources (rw), zero egress',
        body: html`
          <p>A running backend sees the base rootfs (Go/Node/Python + tools), its
          <strong>own component dir read-only</strong> (editing is the terminal's
          job), and its <strong>granted resource dirs read-write</strong>. It does
          <em>not</em> see other components' source, other vaults,
          <code>home/</code>, or the host — they aren't mounted.</p>
          <p>The network is <strong>default-deny</strong> too: outbound calls fail
          until the owner binds a <code>net</code> interface (see the interfaces
          note). Reaching xbind and other components over the gateway always
          works — that's not IP egress.</p>
          <p>So keep state in resources, never scattered files: anything outside a
          resource dir is a throwaway overlay, gone on the next save.</p>`,
      },
      {
        id: 'terminal-box', title: 'terminal isolation',
        teaser: 'a component terminal can only touch its component + $HOME',
        body: html`
          <p>Open a terminal on <code>apps/thing</code> and you see <strong>your
          view of the workspace, read-only — except that component's dir and
          your <code>$HOME</code></strong>. Readable siblings are there for
          patterns and API integration; tiles below your read level are simply
          <em>absent</em> — contents and names — and root files like
          <code>xbin.json</code> / <code>go.work</code> are filtered to what you
          can see. Platform secrets (<code>data/</code>, tokens) are never
          mounted. A rogue agent can only break its own component.</p>
          <p>Commits still work because <strong>each component is its own git
          repo</strong> — <code>cd</code> into it and <code>git commit</code>.
          There is no root terminal: create tiles from the canvas (right-click →
          <em>Create a new tile</em>) or the Tile Manager, and do workspace-wide
          work in the browser or with host-side <code>bx</code>.</p>`,
      },
      {
        id: 'dev-layer', title: 'the dev sandbox',
        teaser: '$HOME shared; a persistent, resettable per-component rootfs',
        body: html`
          <p>A terminal's filesystem changes (an <code>apt install</code>, a
          tweaked <code>/etc</code>, a toolchain) land in a <strong>persistent
          per-component layer</strong>
          (<code>.xbin/term/&lt;component&gt;/</code>) that survives across
          sessions and restarts — a real dev box per component. The reset button
          resets it to clean. When xbin ships a newer base image, the next
          session moves to it and starts clean (the workspace's base
          auto-update, on by default; a grey first line says so).</p>
          <p>Two things to keep straight:</p>
          <ul>
            <li><strong>$HOME</strong> (<code>homes/&lt;you&gt;</code>) is
            <em>per-user</em> and shared across all <em>your</em> terminals —
            agent CLI config, auth, and dotfiles follow you everywhere and
            survive upgrades, and other users never see them.</li>
            <li>That dev layer is <em>separate</em> from the component's own
            <strong>env layer</strong> (built from <code>setup</code> in the
            manifest, which the running backend gets read-only). Install for
            interactive work in the terminal; declare backend deps in
            <code>setup</code>.</li>
          </ul>`,
      },
    ],
  },
  {
    id: 'interfaces', title: 'interfaces',
    teaser: 'typed, swappable plumbing — request a capability, owner binds a provider',
    intro: html`
      <p>Grants wire component→component calls. <strong>Interfaces</strong> wire
      the rest: a component <em>requests</em> a typed capability slot, a builtin or
      tile <em>provides</em> it, and the <strong>owner binds</strong> the request
      to a provider. The binding <em>is</em> the authorization (you can't
      self-bind) — and providers are swappable behind the slot, so the owner can
      reroute you with no code change.</p>`,
    docs: 'overview/11-interfaces.md',
    children: [
      {
        id: 'iface-model', title: 'request, provide, bind',
        teaser: 'declare the slot; leave binding to the owner',
        body: html`
          <p>Declare what you need and what you offer in the manifest:</p>
          <pre>"interfaces": { "llm": { "kind":"http", "service":"openai" },
                "net": { "kind":"net" } },
"provides":   { "egress": { "kind":"net" } }</pre>
          <p>The owner wires each request to a provider (<code>bx bind apps/you
          llm=apps/llm-gw</code>, the admin <em>Interfaces</em> tab, or the prompt
          shown when a tile is installed). Unbound means no capability — the same
          human-in-the-loop as a grant.</p>`,
      },
      {
        id: 'iface-net', title: 'network egress',
        teaser: 'no egress by default; bind internet / a VPN / a firewall tile',
        body: html`
          <p>A sandboxed backend has <strong>zero IP egress</strong> until its
          <code>net</code> interface is bound. The owner picks what provides it:
          the <code>internet</code> builtin (public only, via a userspace gVisor
          relay that terminates and meters every flow) — or a <em>filtered</em>
          form like <code>internet:api.stripe.com:443</code> that pins egress to
          named destinations — <code>host</code>, <code>lan:&lt;cidr&gt;</code>,
          or a <strong>provider tile</strong> — a VPN, firewall, or router your
          traffic routes through. Tiles owned by an <strong>organisation</strong>
          with <em>network sets</em> need no binding at all: their slot resolves
          to <code>org</code>, the org's own reach (say, the office LAN plus the
          internet), and every explicit ref must stay inside it.</p>
          <p>Providers are real Linux routers in their own sandbox and are
          themselves clients of <em>their</em> egress, so binding one to another
          <strong>chains</strong> them (client → firewall → VPN → internet) — all
          from the binding graph, no code.</p>`,
      },
      {
        id: 'iface-http', title: 'service dependencies',
        teaser: 'call a service contract, not a hard-coded provider',
        body: html`
          <p>When you need a service with a standard shape (an LLM, object store,
          email), request an <code>http</code> interface by its <em>service
          contract</em> instead of hard-coding a tile, and discover the bound
          provider at runtime:</p>
          <pre>const gw = xbin.iface('llm').url    // frontend
$XBIN_IFACE_LLM_URL                 // backend env</pre>
          <p>The binding is also your <strong>call grant</strong>, so RBAC just
          passes. Swap Ollama ↔ a cloud proxy by rebinding — your code never
          changes.</p>`,
      },
      {
        id: 'iface-multi', title: 'many inputs, many outputs',
        teaser: 'multi:true slots bind a set; providers expose #instances',
        body: html`
          <p>Need <em>all</em> the owner's channels on one slot? Opt in with
          <code>"multi": true</code> (http only) — the owner multiselects
          providers, and you get the set:</p>
          <pre>xbin.iface('channels').endpoints   // [{provider, instance?, url}]
$XBIN_IFACE_CHANNELS               // same, JSON in the backend env</pre>
          <p>Serving several accounts of one contract? Declare
          <code>"instances": true</code> on your provide and register them at
          runtime — <code>PUT /api/xbin/iface-instances
          {"instances":{"abc":"/accounts/abc"}}</code>. Each binds as
          <code>provider#id</code> and looks like any other provider, so
          instance-unaware tiles connect to one unchanged.</p>`,
      },
    ],
  },
  {
    id: 'ingress', title: 'going public',
    teaser: 'declare an exposed endpoint; binding it IS publishing',
    intro: html`
      <p>Everything so far stays inside the workspace. To face the internet, a
      tile declares an <strong>exposed endpoint</strong> in its manifest — and
      declaring is inert. It becomes reachable only when the owner
      <strong>binds</strong> the slot to an ingress source with a route:
      binding = publishing, unbinding = unpublishing. Until then, default-deny,
      like everything else here.</p>`,
    docs: 'ingress.md',
    children: [
      {
        id: 'ingress-declare', title: 'declaring an endpoint',
        teaser: 'exposes + a public paths allowlist (default-deny)',
        body: html`
          <pre>"exposes": {
  "web": { "kind": "http", "paths": ["/", "/api/public/*"] }
}</pre>
          <p><code>paths</code> is the <strong>public allowlist</strong> — exact
          paths or <code>/*</code> subtrees; anything else 404s at the edge.
          <code>kind: "stream"</code> publishes a raw TCP/UDP port instead
          (<code>"port": 25565</code> — game servers, mail).</p>
          <p>Non-public paths keep working normally for granted tiles and the
          owner — the allowlist only shapes what <em>strangers</em> reach.</p>`,
      },
      {
        id: 'ingress-publish', title: 'publishing (= binding)',
        teaser: 'bind to the builtin listener or a terminator tile, with a route',
        body: html`
          <pre>bx expose apps/blog web=runtime --host blog.example.com
bx expose apps/cms  web=apps/traefik --zone '*.sites.example.com'
bx expose apps/mc   game=runtime --listen :25565</pre>
          <p>Sources: <code>runtime</code> is xbind's own separate public
          listener (never the console port — public traffic can't reach your
          login page), or a <strong>terminator tile</strong> you run (traefik,
          caddy) that owns TLS and fronting. A <em>zone</em> binding delegates a
          wildcard to multi-site tiles: they register hostnames at runtime, but
          only inside their zone.</p>
          <p>The bind dialogs carry the route editor (host / zone / port), and
          route conflicts are refused workspace-wide. Who may publish: the
          workspace admin; org admins within an <code>ingress:</code> allowance
          — or freely through a terminator <strong>their own org owns</strong>
          (routing org property through org property). Host ports always stay
          admin/allowance territory.</p>`,
      },
      {
        id: 'ingress-caller', title: 'the anonymous caller',
        teaser: 'From: ingress — no role, your app owns its own auth',
        body: html`
          <p>Public requests reach your backend as
          <code>X-XBin-From: ingress</code> — a structural identity, not a
          credential: no role, no session cookie (stripped at the edge), no
          reach into <code>/api/xbin</code> or sibling tiles. xbind guarantees
          exactly <em>external, anonymous, this tile, these paths</em> —
          any login/auth beyond that is your app's job.</p>
          <p>The hostname it arrived on rides in
          <code>X-XBin-Ingress-Host</code> (trustworthy — inbound copies are
          stripped), so one backend can serve many published sites. And a tile
          calling its <em>own</em> public hostname from inside hairpins through
          the ingress path — no NAT surprises on LAN-only boxes.</p>`,
      },
    ],
  },
  {
    id: 'people', title: 'sharing & people',
    teaser: 'tiles have owners; orgs share them; asking for access is one click',
    intro: html`
      <p>Every tile has an <strong>owner</strong> — you, an org, or the
      workspace — and that decides who runs it: sharing, lifecycle, and
      approvals belong to the owner (org admins for org tiles). The create
      dialog's <em>Owner</em> picker sets it; transfers preview their impact
      before you confirm.</p>
      <p>Day to day: share a tile from its <strong>access</strong> panel;
      hit a tile you can't read and the page itself offers
      <strong>request access</strong> — the owner sees it in the
      <strong>organisations</strong> panel and approves in a click. New
      people join by <strong>admin-minted invite links</strong> (single-use;
      there is no self-signup), and orgs can pin shared <strong>org
      screens</strong> every member gets — read-only until <em>Edit this org
      screen</em>, published only by <em>Save and update for everyone</em>. The sidebar groups it all by owner,
      in three sections (<em>mine</em>, <em>each org</em>, <em>workspace</em>), each one tree of curated
      folders plus its remaining tiles.</p>`,
    docs: 'auth.md',
  },
  {
    id: 'backups', title: 'backups',
    teaser: 'per-component archives to a pluggable store; free disk with offload',
    intro: html`
      <p>A component's state — its source (with git history + remote), its
      resource data, and its terminal dev layer — can be archived to a
      <strong>pluggable archiver</strong> (the builtin one targets S3), on demand
      or on a schedule. The archive is <strong>self-describing</strong>: it alone
      can rebuild the component, no local metadata needed. Vault secrets are
      excluded by default.</p>`,
    docs: 'protocol/backups.md',
    children: [
      {
        id: 'backup-restore', title: 'backup & restore',
        teaser: 'bind an archiver; back up now or on a schedule; restore a version or one file',
        body: html`
          <p>Bind a component's <code>@archive</code> interface to an archiver tile
          (or set a workspace default), then back up from the admin
          <em>backup</em> tab or the API. Restore a whole version, or pull a
          <strong>single file</strong> out of a backup without touching the live
          component:</p>
          <pre>POST /api/xbin/backup    { "component": "apps/thing" }
POST /api/xbin/restore   { "component": "apps/thing", "file": "data/kv.json" }</pre>
          <p>Schedule it with a retention count and it prunes old versions
          itself.</p>
          <p>With a vault set up, every archive is <strong>sealed</strong> by
          xbind under a backup key — the archiver holds ciphertext only. Export
          the key bundle (<code>bx backup keys export</code>, or the backup tab)
          and keep it with the vault passphrase: a new machine needs both to
          restore. <code>bx backup erase</code> crypto-erases a tile's backups
          everywhere.</p>`,
      },
      {
        id: 'offload', title: 'lifecycle & offload',
        teaser: 'disable frees compute; offload archives + frees disk',
        body: html`
          <p>Components have a lifecycle the owner controls:</p>
          <ul>
            <li><strong>disabled</strong> — the backend is stopped (frees compute);
            data stays local. Nothing can spawn it until re-enabled.</li>
            <li><strong>hidden</strong> — disabled <em>and</em> kept out of the
            sidebar and pickers ("show hidden" toggles reveal it).</li>
            <li><strong>offloaded</strong> — archived, then its resource data is
            removed to free disk; the tile stays listed and restores on demand.</li>
            <li><strong>offloaded-full</strong> — also drops the source + dev
            layer, leaving a stub.</li>
          </ul>
          <p>The admin backup tab gates <em>offload</em> behind a backup taken
          <em>while disabled</em> — a consistent, stopped-state snapshot — so you
          never free data you haven't safely archived.</p>`,
      },
    ],
  },
];
