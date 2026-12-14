# XBin — Decision Log

> Status: **live** — the decision log; every non-obvious choice gets an entry here.

Status meanings:
- **NEEDS CALL** — blocks or shapes early work; want an explicit decision.
- **DEFAULT SET** — a default is picked and the plans assume it; veto if wrong.
- **ACCEPTED TRADE-OFF** — known wart, recorded so it's deliberate.
- **RESOLVED** — decided (date, decider).

## Where the entries are

The log is split to stay under the 1 MiB guard on committed files
(`make large-files`). This file is the entry: the status meanings above, this
index and the recent entries below. Older entries were moved, byte for byte,
into archives:

| File | Holds |
|---|---|
| [decisions/D001-D099.md](decisions/D001-D099.md) | the opening sections (resolved calls, needs-a-call, the RT, ISO, CM, BU, ND, ING series, accepted trade-offs, review findings, implementation notes, residual risks, LC series) and D1–D99 |
| [decisions/D100-D149.md](decisions/D100-D149.md) | D100–D149 |
| [decisions/D150-D179.md](decisions/D150-D179.md) | D150–D179 |
| [decisions/D180-D229.md](decisions/D180-D229.md) | D180–D229 |
| [decisions/D230-D258.md](decisions/D230-D258.md) | D230–D258 |

An archived entry stands until a later entry supersedes it; nothing is added
to an archive. A new entry goes at the end of this file, in number order.
When this file passes about 450 KB, move its oldest whole entries into a new
archive `decisions/D<first>-D<last>.md` (three-digit numbers) and add its row
here: cut from the old end, never reword.

---

## Recent decisions (from D260)

- **D260 — A confined run's output bound holds, and output past it is
  never decided on: stdout over its bound fails the run by default, cutting
  is a caller's choice for what it only shows (2026-11-28; branch
  `sec/outcap`).** RESOLVED. internal/confine (`Cmd.MaxOutput`,
  `Cmd.Truncate`, `*OutputCapError`, `ErrOutputCap`), and every caller.
  - **The bug.** `confine.Run` keeps a tool's stdout and stderr in memory,
    "per stream; 0 = 64 MiB (the rest is dropped)". The writer embedded
    `bytes.Buffer`, so it was an `io.ReaderFrom`; os/exec's `io.Copy` uses
    `ReadFrom` over `Write`, and the bound was never applied in any
    release. Every tool xbind runs on sandbox-writable data printed into
    xbind's heap as much as a tile's writer made it print: a diff, a
    listing of millions of files, a gigabyte commit subject — a denial of
    service on the workspace from anyone who can write a tile (a member, a
    backend, an agent).
  - **Why not just apply the cap as documented.** Every caller had, in
    practice, always received the whole output. Cut silently, a listing
    scanned for what to refuse (the estimate's walk, the untracked list),
    a parsed answer (go list's modules, the seed's sqlite report, gc's
    surviving trees) or a verification is decided on a part — and the
    writer pads the output so that the line that matters falls past the
    cut. So: **fail closed by default.** Stdout past the bound ends the
    tool (the sandbox's init, which takes everything in it; the direct
    child) and Run returns the first MaxOutput bytes with an
    `*OutputCapError{Tool, Stream, Max}` — "git said more than 64 MiB:
    stopped", `errors.Is(err, ErrOutputCap)`; xbind never holds more than
    the bound (the buffer grows to it, not past it). **Truncation is
    opt-in** (`Cmd.Truncate`): the first MaxOutput bytes, no error, the
    tool neither blocked nor ended, its exit status its answer — for
    output that is only shown, for a tool whose exit status is the answer
    (stdout unread: a copy or a removal must never be ended halfway for
    what it printed), and for callers that ask for limit+1 to tell "too
    much" themselves (written believing the cap worked). **Stderr** is
    diagnostics, always cut silently: the callers that read it (a
    branch's "already exists", capture's vanished-file retry, the
    index-rebuild retry, error texts) only ever turn a miss into a
    failure, never into an acceptance.
  - **The audit, in short** (caller — who grows the output — bound —
    mode — what a person sees past it):
    `/git/diff` (diff/show) — the tile's writers — 64 MiB — Truncate,
    cut at a line — `truncated`, `note`, shown in the Code panel;
    `/git/log --numstat` — the commits' file lists — 64 MiB — Truncate,
    the commit cut into left out — `truncated`, `note`;
    `/git/remote-info` ls-remote — the remote — 64 MiB — fail, and only
    HEAD and the tags asked for — 502 in words;
    the untracked list (`?untracked=1`) — files left in a tile — 64 MiB —
    fail — `untrackedError` in words;
    the estimate's walk — the work tree — 256 MiB — fail — the entries
    refusal, as before;
    go build (confined and direct) — the tile's code — 1 MiB — Truncate
    (shown; exit status the verdict) — the first 1 MiB of errors;
    D166's go list — the tile's module graph — 4 MiB — fail — the tile's
    error in the bound's words;
    seed rsync and cp — a line per socket the backend made — 1 MiB —
    Truncate (unread); seed sqlite report — a line per database — 64 MiB
    (4 MiB nominal before, raised so a sqlite-per-tenant volume of some
    400 000 databases still seeds) — fail — the seed partial, in words;
    checkpoint diff patch (16 MiB+1) and summary (64 MiB, the record cut
    into left out), deploy log (32 MiB+1), the Agent tab's card patch
    (64/192 KiB+1), file lists (room for maxChanges whole records) and
    full diff (16 MiB+1) — Truncate, as each documents;
    tree.go's find -delete and cp -a — nothing on stdout — Truncate;
    du, every capture/record/drift/gc/purge/known/materialize/refresh
    script, the backup's cat-file (bounded by xbind's own input) and fsck,
    merge-file (an input file is at most 32 MiB), format-patch, the
    preview's answer (20 MiB; a picture past 12 MiB is refused anyway),
    remote get-url, the template counts (past the bound: "not counted"),
    mkfs.erofs, init/add/commit -q/fetch -q/reset -q/switch — default:
    their stdout is fixed, empty or bounded by xbind's own numbers.
  - **Never break users.** Nothing within these bounds changes. Past them,
    what worked only because no bound applied: a Code panel diff or
    history over 64 MiB (now cut, saying so — the browser could not show
    one anyway); remote-info of a repository listing more than 64 MiB of
    refs (now asked for HEAD and tags only, which works for it);
    a seed of a volume with more than ~30 000 sqlite files (bound raised);
    rsync's lines for many sockets (cut, unread). The rest fail only past
    sizes no ordinary workspace reaches, in words, never silently.
  - **Elsewhere.** `internal/tilesbx`'s run output (`headTail`) had a real
    bound — its writers are Write-only; now pinned by a test through a
    socket copy. The direct (isolation off) go build used
    `CombinedOutput`: now the same 1 MiB. xbind's own fixed tools on its
    own data (gocryptfs, fusermount, newuidmap, go env, nvidia-smi, the
    release build) are left as they are.
  - **Amended 2026-11-29 (the owner: "make sure it's high enough like at
    least 1gb / tile mem limit to generally never get in the way").** The
    default is 1 GiB (`DefaultMaxOutput`), and every bound that FAILS a run
    is the default: ls-remote, the untracked list, go list, the seed's
    sqlite report. Left as they were: the estimate's walk (256 MiB — a
    listing past it was refused in every release, by a length check after
    the fact), du's one line (1 MiB), the preview's answer (20 MiB; a
    picture past 12 MiB is refused anyway), and every Truncate bound — a
    view's documented cut, which fails nothing. Stderr keeps 64 MiB
    whatever the bound. A bound one run may reach alone no longer bounds
    the daemon, so what all runs in flight keep TOGETHER is bounded at
    4 GiB (`totalMax`, `held`, `holdOutput`): a run whose stdout does not
    fit is ended and fails (`OutputCapError.Total`) — Truncate too, since
    a cut for want of room would read as whole — its stderr is dropped,
    and a run gives its bytes back when it returns (its Result is the
    caller's from there). Rejected: the tile's memory limit as the bound
    (the output is held by xbind, outside the tile's cgroup, and a flat
    number is one rule to document); 1 GiB a run with no total (as many
    GiB as a tile's writer starts runs).

- **D261 — A local `make integration` runs as the machine has room, not
  as four shards (2026-11-28; branch `speed/int`).** hack/testshard
  (local.go, sched.go, pool.go, scratch.go, affected.go), test/prebuilt,
  hack/integration.jsonc's `local`, docs/maintenance.md → "Integration
  shards". CI keeps its shards unchanged.
  - **What.** The suites' test binaries are built once and the helpers
    (xbind, bx, xbin-vmagent, the fakes) once per run; tests are grouped
    into processes by their times and run longest first under four
    budgets: CPU tokens in a pool every local run of the user shares (an
    equal share each while another waits), a machine-wide cap on test
    processes (`max_procs`), RAM, and the scratch's bytes, inodes and the
    user's quota. Every planned test must report a result.
  - **Why a process cap and not the CPUs.** Measured on the 192-thread
    box: a sandbox over fuse-overlayfs launches at ~40/s machine-wide
    whatever the concurrency (8, 16 or 32 isolated boots at once: 43, 34,
    42 confined runs/s; the kernel overlay ~180/s), and a fresh isolated
    xbind's first boot is 47 confined git runs. With all 192 tokens the
    first minute's ~60 boots took 78 s each and failed xbindtest's
    minute; at 48 processes nothing timed out. The ceiling, not cores,
    bounds the suite (~5,400 sandboxed confined runs in one run, more
    sandboxes beside them): see the speed-int report for the product
    levers (confined runs over the kernel overlay; one sandbox for a
    first boot's repositories).
  - **Why the latency tests wait for quiet instead of only being
    pinned.** TestLatencyGoSaveToServing's dev case: 768 ms median alone,
    2.8 s pinned to 8 cores of its own beside ~140 processes — the
    contention is in the kernel and FUSE, not on the CPUs. So they start
    when at most `alone_quiet` processes still run, which the run's last,
    long, mostly waiting tests are.
  - **Scratch.** systemd's /tmp has a million inodes and logind a per-user
    quota (80 %), both shared with every session of the owner: the first
    full-parallel run died of ENOSPC/EDQUOT. The run picks the RAM
    filesystem with the most room for the user (quotactl_fd), budgets it,
    removes a passed process's tree, and reports a full scratch as such,
    never as test failures.

- **D264 — A confined tool run's root is the kernel's overlay; fuse-overlayfs
  stays for every root something is installed into (2026-11-29; the owner:
  "we can merge everything incl kernel overlay (make sure there wasn't a
  security reason for using fuse-overlayfs though, I don't remember
  now)").** `sandbox.Spec.KernelRoot`, set by `confine.Run` alone;
  `mountRoot` tries the kernel's mount for a root with no upper of its own
  and falls through to fuse-overlayfs when it is refused.
  - **Why fuse-overlayfs was there: function, not security.** It came with
    the range-uid sandbox (88fb80ab, 2026-07-04) "so unprivileged directory
    renames work (apt install); kernel-overlay fallback when absent" — an
    unprivileged kernel overlay has no redirect_dir. D78 then ran its tools
    in the same sandbox and inherited the root, noting the price ("~45 ms
    per run with fuse-overlayfs (~17 ms kernel overlay)"); no entry gives a
    security reason, and the kernel's overlay has been every sandbox's root
    on an install without the helper since that day.
  - **What was checked.** The tool's privileges are set after the root is
    made and do not depend on what made it: no capability in any set,
    no_new_privs (a setuid file of the image gives nothing), the syscall
    filter, a mount refused — asserted on both roots
    (`TestConfinedRunRootIsTheKernelsOverlay`). The mount is the init's,
    with fixed options, over xbind's own image and a fresh tmpfs layer the
    run's `TmpfsBytes` sizes (`TestTmpfsIsSized`); nothing a tile writes is
    a layer of it — tile paths are binds. The lower is never written by
    either driver. What changes is which kernel code serves the tool's file
    calls on `/` (overlayfs instead of FUSE), and that no fuse-overlayfs
    process — root in the sandbox's user namespace, capabilities and all,
    parsing the tool's requests — runs beside the tool any more.
  - **Measured**: a run starts in 42 ms instead of 108; launches at once
    go from about 50 a second to about 200 on 192 threads; a fresh xbind's
    47 git runs take 2 s instead of 5; `make integration` 310–323 s →
    240–284 s.
  - **Mounted `userxattr`** (the owner's dmesg, 2026-11-29: seven
    "overlayfs: failed to set xattr on upper … try mounting with
    'userxattr'" lines for every tool run): the overlay's marks go in
    user.overlay.*, which a mount in a user namespace may write (tmpfs
    takes them since Linux 6.6; before that the kernel still mounts, and
    still says so). A kernel that refuses the option gets the plain mount.
    The roots with a kept upper on an install without fuse-overlayfs are
    mounted as they always were, and still log (not changed here: what an
    existing upper holds was written without the option).
  - **The way back**: `XBIN_CONFINE_ROOT=fuse` (docs/config.md), read at
    each run. The fallback is tested by making the mount refuse in the
    test's own init (`kernelRootMount`, `TestKernelRoot`).
  - **Rejected:** the kernel's overlay for terminals and backends (apt);
    for a root with a kept upper (a layer is mounted by the driver that
    wrote it — the overlay-flavour stamp, D120); a flag instead of an
    environment variable (confine reads it where it runs, as it reads
    `XBIN_CONFINE_TRACE`).

- **D262 — No migration: a person's unencrypted home is replaced by a new,
  empty encrypted one, and kept (2026-11-29; plans/homes/encrypted-homes.md
  §0.0; supersedes D256).** The owner, verbatim: "Encrypted homes
  (migration - I told you we can skip the migration implementation fully,
  after upgrade I expect fresh homes - maybe keep unencrypted old ones for
  ability to revert / manually roll back + add admin warning with cleanup
  instructions".
  - **The switch**: at a person's first session where a home can be born
    encrypted, and while no session of theirs holds the plaintext home, a
    new volume is made in its place; its `state.json` names `homes/<id>` by
    its identity as the previous home. While one holds it, a new session
    joins it (one home in use per person). A sealed vault refuses that
    session (the owner acknowledged: "with a sealed vault, terminals won't
    start until it is unsealed"); auto-unseal installs are not affected.
  - **The old home** is never bound again, written, moved or removed by
    xbind. **Rollback** is the operator's switch: `--homes-encrypt=off`
    gives each person whose previous home is still there, as the very
    directory, that home again (the volume kept, unmounted); on again, the
    volume. No per-person command. A previous home restored from a backup
    has a new identity and is not used (rejected: matching by path — it
    would hand a directory nobody vouched for to a person).
  - **Admins** are shown each kept unencrypted home (person, absolute
    path, size, since) in `GET /homes` and `bx homes status`, and a
    standing alert while any exists, with the cleanup instructions. xbind
    gets no delete route: the admin removes it on the host by hand.
  - **The person** is told once, in their first session on the new home,
    that it is new and what is not in it (coding-agent logins kept in the
    home, SSH keys, git config, shell history; saved sign-ins stay).
  - **Removed**: the migration engine (D256) and everything only it used:
    `internal/hometree`, the `migrating` state, notes, the space rule, the
    tool leaf, the migrate routes and `bx homes migrate`.
  - **Staying unencrypted through the upgrade**: `XBIN_HOMES_ENCRYPT=off`
    in `/etc/xbin/xbin.env` before it — never the flag, which v0.3.85
    refuses.

- **D266 — A row of Waiting for you offers Allow only where it showed
  everything the approval binds; Deny always (2026-11-29; the owner's
  issues "Approval list - no way to Deny/Approve straight from the list"
  and "When viewing approval there is no way to close the approval window,
  only Deny/Start").** web/agent-row-words.js (the rule), bx-agent-panels.js
  (the rows), bx-agent-approve.js and bx-agent-changes.js (the ×),
  internal/server/startchoice.go boundText (xbind's side).
  - **Deny on every row that decides** — a request of a kind the chrome
    knows; Reject for a proposed plan or admin changes: denying needs no
    reading. Order everywhere: Deny (quiet) left, Review…, the Allow
    primary right.
  - **Allow only where the row shows all the approval binds**, as xbind
    read it, and only what the sheet's Allow sends as the sheet first
    shows: once, a start's preselection, no sign-in tick, no Home answer,
    nothing remembered — save the one sign-in decision a row takes itself
    (the tick on the row, below). Per kind: a tile call — method and path whole, a
    text body (bodyShown, whole, JSON / plain text / none), a preview with
    nothing a tile call's doesn't hold (the lock screen's key list, D241,
    without its notification-sized bounds: the web's row has Show all); a
    new session's start — the coding agent, model and mode as preselected
    (chips), the network, the brief; a new tile — template, place, owner,
    body; a web page — the whole address and why xbin asks; an MCP tool of
    the workspace's tiles — server, tool, its mark, the arguments. A text
    follows the follow-up rows' rule (D251/D252): whole when it fits, else
    its first lines and Show all, then Allow once all of it was on screen.
  - **The sign-in tick on the row** (D267's follow-up, same day): every
    start by a person with a saved sign-in for its coding agent offers
    that sign-in's line (D230, unticked), so a rule that kept every
    sign-in decision on the sheet kept all of those people's starts there.
    Where the start's ONE sign-in decision is that line — a saved sign-in
    offered, no trust line, nothing else the sheet would ask
    (`signinTick` beside `signinDecision`) — the row draws it: the sheet's
    words, the sign-in named from the person's own list, its warning,
    UNTICKED, held like the sheet's tick (WidenGuard), never remembered.
    Start sends what the sheet's Start sends in that tick state (one
    function, `allowBase` + `pickBody`, for both). Where the start would
    begin signed out without it (`signedOutStart`), the row says so in one
    line and Start waits for the tick; starting signed out stays the
    sheet's. Ticking or unticking re-arms the row's buttons.
  - **What keeps a row at Deny and Review…**: whatever else the sheet would
    ask a choice of or warn about — a sign-in first (the row says why:
    "Claude Code isn't signed in here — Review… to sign in"; the sheet has
    the card), the saved sign-in's tick with anything more
    (`signinDecision` in agent-start-words.js, the one predicate), a trust
    line, a Home question, a
    bypass mode preselected or suggested and not taken, a resume, a session
    to continue (its own row), a VM or GPU, a body nobody can read, hidden
    characters, another content type, a warning, `readWeb`, an outside MCP
    server, a tool that changed, a preview key the row doesn't know, an
    older xbind's start without choices; plans and admin changes (ticks).
    When in doubt, no Allow. The wider choices (always this action, this
    tool, every change to a tile) are the sheet's only.
  - **Held like the sheet's Allow**: a row's buttons answer only the
    person's own click, ARM_MS after the row shows and again when the list
    changes, never Enter (the follow-up rows' code path). Stopped (state,
    or a 409 {refusal} to a row's Allow): no row offers Allow, the list
    says why once. A 409 {changed, reload}: nothing decided, the list read
    again, xbind's words on the row.
  - **xbind holds it** (the follow-up rows' mechanism, extended): with
    `knows: ["seen-text"]` an approve says `seen.textLen` for a tile call's
    and a new tile's body, a web page's address and an MCP tool's
    arguments too (boundText), required there (400) and only the whole
    length allowed (409 {changed: "text"}); without the word nothing
    changes for those kinds — no client up to now said it for them, so no
    older client is refused (the 4000-character rule of D253 stays the
    brief's and the message's). The web's sheet says it too, so a row and
    the sheet send one body. `takes` names it `seen-text-kinds` for the app.
  - **The ×**: the approval sheet and the plan / admin changes review have
    a close control in their bar, "Close — decide later" — exactly Esc
    (`later`): it waits in the list, a Review all goes on. No third button
    between Deny and Allow.
  - **Rejected**: the lock screen's fit as the row's gate (four short lines:
    the web's row can show more with Show all, and holds it to xbind's
    length); Allow on a start that offers the saved sign-in with its line
    off the row (it would decide the tick by leaving it — the row draws
    the line instead); "always" from a row.
  - **Not here**: the app's Needs you (a separate change; the app's rows
    keep their smaller fit, D253). Since landed (wsagent/ios-parity):
    XbinCore RowWords.appRowAllow — rowAllow, the app's fit (6 lines, 400
    characters), takes seen-text (+ seen-text-kinds but for a start).

- **D267 — The person's own act on an agent-started session's sign-in card
  is the tick; a session that comes up signed out waits for its person
  (2026-11-29; amends D230; the owner: "before workspace agent starts an
  ACP tile agent the start command should assert sign-in OR if a started
  tile agent prompts for signin, the prompt should propagate to workspace
  agent").** The loop he hit: a session his workspace agent started came
  up signed out; he signed in on its card; the card restarted it "to use
  your saved sign-in", and `signinRestart` gave a session the agent
  started exactly what it carried — none. Signed out again, the card
  again; each round minted a one-year token ("Claude Code 3").
  - **The tick, on the session's card.** D230 lets a sign-in into a
    session the agent steers only by the person's tick on xbin's own
    sheet, for that start. Their act on that session's own card —
    "Use my <label> sign-in in this session" (or "Sign in and use it in
    this session"), in xbin's chrome, armed like Allow — is the same
    explicit act for that session: the restart names the sign-in
    (`POST …/restart {signin}`), person-only (signinPerson minus the
    agent: never the agent, a session's or a tile's token, view-as, the
    root token), judged by the same rule (the trust card first on a tile
    that isn't only theirs), refused before the session ends when it
    can't go in, kept by later restarts (it carried it). The row the
    agent reads names no sign-in — the restart of an agent-started
    session is judged as one (`o.origin`), which also closed an older
    leak: a ticked start its person restarted named its sign-in there.
    Rejected: binding a sign-in to the session by a separate route
    (another person-only surface for the same act), and letting any
    restart of such a session ask for the default (a restart nobody in
    the session asked for — a tile manager's protect or reassign — would
    widen it).
  - **Never mint beside a usable one.** On every session, a card offers a
    saved sign-in that would serve before a new one; a restart after a
    sign-in saved there names that sign-in (an older default that was
    refused or expired was used in its place: the same loop on a person's
    own session); a new sign-in replaces a refused or expired default.
  - **Signed out, after the start.** The session's row says
    `needsSignin`; the brief is held while no turn of it ran, carried by
    the restart a sign-in makes and sent then (or by the first turn that
    works after a sign-in of the CLI's own); the dock's Waiting for you
    lists it; the agent is told in words that only its person can sign
    in, the brief goes in once they did, and not to start another
    session — and that it runs, after. The agent is never handed a link,
    a code or a key. Only agent-started sessions wait: a person's own
    shows them the card.
  - **Before the start.** start-defaults' `signIn` is kept per home a
    session mounts (a tile's fresh home has its own logins); "needed"
    makes `tile_agent_start` say the person must sign in first, and the
    sheet say so above its buttons, with the remedies in place and
    "Start signed out — it will wait for you to sign in" as the
    secondary choice. An unknown hint blocks nothing.
  - **Found on the way.** claude-agent-acp 0.81.1 honours
    `CLAUDE_CODE_OAUTH_TOKEN` on an empty home, and answers a token the
    API refuses (401) as -32603 `errorKind: "authentication_failed"`, not
    -32000: nothing classified it, so a refused saved sign-in showed a
    plain turn error and was never marked refused (`sdk/acp`
    `IsAuthRefused`). "Sign in on this tile only" ran its login in a
    shell whose home was judged anew, while the agent session kept the
    home it started on: the shell takes that session's home now
    (`/ws/term?for=`), read from the session, only ever narrower.
  - **The follow-ups, same day.** The card's "Use a terminal instead"
    opened an ordinary shell tab for the CLI's login with the same bug:
    `for` is taken by any shell now (the caller's own agent session on
    the same tile, never a client-named home), the tab skips the home
    question (the session's home is the answer). A saved sign-in its
    coding agent refused, or one expired, was still offered as a start's
    line to tick (`SigninForStart`): an approval offers only one that
    would sign the session in (`offerable`), as the card's "Use my …"
    already did. And the row's tick (D266 above).

- **D265 — An agent changes what waits for its person by replacing it, in
  one step; it withdraws only its own (2026-11-29; docs/protocol/
  delegation.md §Withdrawing and replacing, docs/workspace-agent.md §How
  approvals work).** The owner: "Workspace agent: agents can't
  modify/withdraw proposals." Once filed, a request, a plan or admin
  changes sat in "Waiting for you" for 24 hours (7 days) whatever its
  person said next; the model could only file another beside it.
  - **Replace, never edit in place.** An approval binds exact content —
    the ticket is the method, path, query, body and type the person saw,
    a plan's line is pinned to its sentence and what it resolved to. An
    edit in place would mean either re-describing and re-pinning a request
    under its old id — every client, push and log that named the id would
    then name content nobody saw under it, a sheet open on it would Allow
    other words than it showed, and "already decided" would have to be
    told apart from "edited meanwhile" — or a second, softer approval kind.
    A new request is none of that: judged, described, shown and decided
    as any other, with its own id, 24 hours and push. What makes it a
    *modification* for the person is only that the old one goes in the
    same step: `replaces: <id>` on `POST /delegate/requests`,
    `/delegate/changesets` and `/delegate/plans`, handled under the lock
    the person's list is read under (a change set's two files under the
    sets' lock, the old one written first: a crash between leaves nothing
    waiting twice). The old one is `withdrawn` with `replacedBy`; an
    approved and unused ticket of it ends with it; a standing approval
    given on it is the person's separate choice and stays. A plan is
    replaced whole: one review.
  - **Only what still waits, only the agent's own.** Pending, approved and
    unused, or a start that failed and its person may try again; a
    proposal nobody decided. Anything else is 409 with its state — the
    model is told what became of it and nothing is filed. Withdraw scoped
    by person alone, so any holder of the person's could take back
    another's: a holder now reaches only what it filed (404, as another
    person's), and `DELETE …/changesets/<id>?open=1` withdraws only a
    proposal still proposed — the agent's plain DELETE of a decided plan
    cancels its waiting line (§Lines that wait), which the model's own
    withdrawal must never do on its own.
  - **xbind's words, not the agent's.** The new one carries `replaces:
    {id, created, line}` — xbind's sentence for the sheet and the review
    ("This replaces an earlier request from your agent, which is now
    withdrawn: nothing you allowed for that one carries over."); the row
    says "replaces an earlier request" in the chrome's own words. The log
    gets a row for the old one (`under: "replaced"`), the old one's
    notification is taken back as for any withdrawal.
  - **The model's side**: `replaces` on every tool that files (one more
    argument rather than a tool per kind), `request_withdraw`, and
    `pending_requests`, the read of what waits with the numbers —
    `admin_changes` lists admin batches only, and the notify state is not
    the model's to read. The backend looks a number up among the
    conversation's own rows only. A replacement of what was decided
    meanwhile reads it again at xbind, records it, and says it in the
    answer — not again as an update. The prompt asks for it once, for the
    person's word or a mistake found, never withdraw-and-refile; xbind's
    caps (20 pending, 200 kept, 10 open sets) bound a loop anyway.
  - **Compat.** An xbind before this reads its bodies strictly: the field
    is its 400 that lists the fields without `replaces`. The backend then
    withdraws the old one first and files after — never both waiting, in
    two steps. A backend before this never sends the field.
  - **Rejected:** a `PATCH /delegate/requests/<id>` (the edit in place
    above); withdrawing and filing as two calls from the backend (the
    person sees both, a notification for each, and a crash between
    leaves the wrong one); a dedicated `*_replace` tool per kind (the
    tool list grows by eight, and the model must pick the tool by the
    kind of what it replaces anyway); refusing a second start on a tile
    while one waits (it blocked separate work; the answer says the other
    one waits and how to take it back).
  - **Not done:** the app's sheet doesn't show the "replaces" line yet (its
    Needs you follows xbind's state: the old one leaves it, its
    notification goes). Since done (wsagent/ios-parity): the sheet's and
    the review's banner, the row's part, the settled and log words.

- **D270 — Previews wait their turn; research fans out, in groups and eight
  at once; xbin's standing lines end every brief (2026-11-30).** From the
  workspace agent's retro of a real task on v0.3.87 (restyle six tiles)
  and the owner's additions: "Previews - shouldn't error to agent - should
  just queue N previews and process them sequentially; Research agents -
  workspace agent should be encourage to spawn > 3 at the same time,
  Possibly give it a tool to spawn agent group, where in the tool it gives
  one prompt once, and a list of tiles to run that research prompt on".
  - **Previews queue** (amends D234; `internal/preview/queue.go`). A
    workspace agent and its tile agents (`bx preview` from a tile's
    terminal) preview as the same person, so the per-person cap of one
    turned every look but the first into a 429 ("Previews were busy twice,
    so one tile still has no look from me"). PerUser and Total stay the
    RUNNING caps — they bound the browsers, ~0.4 GB each; a render past
    them waits holding no browser, and its call answers when drawn. Fair:
    when a slot frees, the next render is the oldest of the person given a
    slot longest ago, among those below their own cap — round-robin over
    people, first come first served within one. Bounded: 8 a person and 16
    in all (`XBIN_PREVIEW_QUEUE_PER_USER`, `…_TOTAL`) — at 1.5–3 s a render
    both drain in about 20 s; one past either is 429 at once, one text for
    both. The wait is min(60 s, 105 s − XBIN_PREVIEW_TIMEOUT), floor 10 s,
    so wait and render fit the agent's 120 s tool timeout; at the bound it
    gives up with its place; a caller whose request ends leaves at once.
    `GET /preview` gains the bounds, `waiting` for an admin only. The
    backend doesn't retry a line-keeping xbind's 429 (it would only wait
    again) and tells the model to go on and look later; against an older
    xbind it waits Retry-After and asks again while a render still fits.
    Rejected: plain FIFO (one burst holds everyone back), an unbounded
    line (callers kept past their patience), a client retry loop against
    the new xbind, raising the running caps (memory is what they bound).
  - **Research: the real cap was the gate, not the 3.** The tool said "at
    most 3 run at once" (wsResearchMax; the project coordinator's is 4,
    D222 — neither with a recorded reason), but a person's partition gets
    maxActiveRunsPerUser (2) of the process's model calls and the gate
    keeps one for top-level calls, so a workspace agent's subagents made
    ONE model call at a time; and the tile-wide cap (maxActiveRuns, 4,
    subagents 3) was shared by every person's agent. A workspace agent has
    no config anything can set and one provider, xbind's LLM connector,
    which already bounds each person's calls in flight (16 by default) and
    spend (quotas). So in workspace mode: 8 research subagents of a
    session run, the gate holds the session's call and 8 subagents', and
    the tile-wide cap is 32 (the slots' most) — 3–4 people fanning out at
    once. An admin's lower connector concurrency is met by the 429 retries
    a model call already has. Past 8, research queues instead of failing:
    a new subagent waits behind the oldest open one nothing waits behind
    yet (a quiet `deps` park: started when that one ends, without its
    answer), so there are as many lines as runs and never more than 8 at
    once; its ten minutes count from its start; 16 may wait. Rejected: a
    queue at the model gate alone (a queued run's ten minutes would tick
    while it waited), and handing a queued run the answer it waited behind
    (another tile's — noise, and the deps hand-over's default).
  - **research_tiles.** One question, a list of tiles (16 at most): each
    gets exactly the subagent `research` starts (the binding from xbind's
    map, never the call; the same reader, bounds and queue) and the call
    waits on all of them as one `subagent_wait` — its result opens with
    the tiles that couldn't be researched and why (never dropped), then
    each answer cut to its share of 14 KiB, `subagent_result` for the rest.
    Its own tool rather than `tiles` on `research`: a different answer
    shape (per tile, a head) and no `save_as`. The prompt says to use it
    for a request across tiles.
  - **xbin's standing lines end every brief** (`xbin.BriefStanding`): no
    test or fixture data in a tile's live data (a copy or a deployment of
    the tile), no restart of the live backend unless the task needs it,
    said in the report, and a last line that sums up what was done and
    what is left — what the retro's tile agents lacked, and the part of a
    report that survived when the whole wouldn't open. The backend writes
    them under its briefs; xbind recognises them, word for word, at a
    brief's end and labels it `briefBy: "agent+xbin"` — the review's label
    stays xbind's word and true — ends its own update brief with them, and
    refuses a brief that carries their first line elsewhere. Rejected:
    xbind appending them to the agent's text (a request pending across the
    upgrade would no longer match its ticket's body), and a heading the
    agent writes and nobody checks (the text's own claim).
  - **…and they are not the agent's text to read each time** (amended the
    same day). Drawn as part of the brief, the four lines took every short
    brief past a row's fit (12 lines, 1,200 characters, its box: at 430 px
    even a short one), so Waiting for you asked for Show all again — one
    by one, the opposite of this round (approvalsUx@own failed on it; the
    pass was not weakened). The block is fixed, recognised byte for byte by
    xbind and labelled as xbin's, so: **xbind says where it is** —
    `briefStanding: {at, len}` beside `briefBy` (a request's
    preview.session, a plan line's start, a dry run; kept when the preview
    is drawn again at the approve), in UTF-8 bytes of the brief:
    prompt[at:] the blank line and the block, prompt[:at] the text above
    them — only where xbind itself recognised the block at the end
    (`agent+xbin`, and its own update brief, `xbin`). **The chrome draws a
    brief in two parts**: the text above in the box — it alone measured
    against the row's 12 lines, 1,200 characters and box, it alone
    deciding Show all, it alone clipped on the sheet — and the block as ONE
    labelled element under it, "+ xbin's standing lines", closed by default
    on a row, the sheet and a plan's start line, opening to the lines
    (agent-chrome-words.js briefParts, briefShown; agent-start-words.js
    rowSeen; bx-agent-approve.js standingEl). **The rule stays all of the
    agent's text on screen** (D252, D266): the brief counts as on screen
    when the text above was whole on screen and the element was drawn,
    open or closed — the approval then says `seen.textLen` for the whole
    brief, as xbind requires (unchanged). Only by xbind's mark — never a
    constant or a search in the chrome: a text that merely looks like the
    block stays the agent's text in the box; with no `briefStanding` (an
    older xbind, a brief without the block) nothing changes, and an older
    client draws the whole brief as before (additive). Messages carry no
    block (`tile_agent_message` sends the model's text alone; only a
    brief — a start's, a continue's, a plan line's — ends with it), so a
    message's row is unchanged. The iOS app takes the same split (its
    rows' 6 lines and 400 characters count the agent's text alone; the
    lines are one closed disclosure on the sheet, a row and a plan line).
  - **One review for one intent; signed out first.** `tile_agent_start`'s
    answer, when another start of the same turn waits at xbind, says to
    make them one plan (withdraw, then `plan_propose`: a plan replaces only
    a plan) — it still files: refusing blocked separate work (D265's
    review); `tile_agent_brief`'s answer leads with a start that would
    begin signed out (D267's signIn "needed"); the prompt says both, and
    that a brief never loosens what xbin's docs specify (a brief allowed a
    round status dot where the theme guide says 8 px squares), within its
    16 KiB by tightening wording, no rule dropped.
  - **The theme's tokens are one search away.** The agent couldn't confirm
    `--bx-info` exists: the docs shortened names ("each with a -bg tint"),
    and the search counted substrings. `docs/theme-tokens.md` is generated
    from `web/theme.css` and guarded (TestThemeTokensDoc); a custom
    property's name is one token in `/docs/search`, its defining row first.

- **D271 — A resume is judged against the home it would run on; a tile
  agent's report reads past the pictures in its log (2026-11-30).** From
  the same restyle-six-tiles retro as D270: "The full reports for
  epd-tile-llm and epd-tile-lotus wouldn't open at all — four attempts,
  same error", and "the session I tried to resume was gone after the
  runtime restart, so 'continue where it stopped' turned into writing a
  fresh brief and a fresh approval".
  - **The report.** xbind logs a tool's result as the coding agent sent it
    — Claude Code's Read of a PNG is an image block, base64 and all — and
    bounds a page of the events route by count only; the backend read a
    400-event page through a 1 MiB limit and decoded it whole, so a page
    with a few screenshots ended mid-document: "unexpected EOF", every
    time. The reader now decodes a page event by event, only the fields
    the report needs (text, a call's title, kind, status and exit code,
    file stats, turn end), skipping content blocks, up to 24 MiB a page —
    which copes with every xbind; pictures never reach the model's text.
    A report that can't be read says why, with xbind's status, code and
    words, quoted and bounded. Checked and not failing: the history route
    (the same page, plus `meta`), a session on its person's saved sign-in
    (D230's refusals are view-as only), a fresh or encrypted home, an
    event the reducer can't parse.
  - **The resume.** A coding agent reopens a session (`session/load`) from
    its own copy of the conversation in its home — never from xbind's
    history. xbind said `endedBy: "restart"` exactly when it had no history
    entry, so the backend's "continue it" always met 404; and after v0.3.86
    replaced plaintext homes with new, empty, encrypted ones (D262), a
    resume of an earlier session could only fail in `session/load`. Each
    history entry now records where its home was kept (`homeKept`, in the
    file only); `ResumeGone` compares it — for older entries their start
    against the volume's replacement time — and the tile's home rule with
    the home a session gets now. A mismatch refuses the resume before
    anything starts (409, words for the person and their agent), shows as
    `resumeGone` on history rows, and makes a restart start fresh. Where
    xbind can't tell, a failed `session/load` says the agent couldn't
    reopen it (sdk/acp `ErrNotReopened`). Sessions that end without a
    transcript are remembered for the boot, so the compact read says `exit`
    (+ `last`) rather than `restart`; `restart` means no transcript, and
    the workspace agent never offers to resume such a tile agent.
    `FlushAgents` runs before the watcher stops.
  - **Rejected:** copying the coding agents' stores into the new home (D262
    carries nothing over on purpose; the previous home is never opened),
    resuming from xbind's transcript (the CLI never reads it), and a
    smaller page shape on the events route (the reader copes; it would
    only save bandwidth).
  - **Not done:** a tile agent whose turn failed but whose session is still
    open is not messageable from the backend (only worded correctly);
    xbind saves no history during a live session, so a crash mid-turn
    still leaves no entry.

- **D268 — Approving a start is accepting the sign-in it names: a warning,
  not a tick (2026-11-30; amends D230 decision A and D267; the owner,
  after a real task on v0.3.87: "the 'use your signin' checkbox really
  does not need to be a checkbox, can just become a red warning and
  accepting the approval accepts using the signin").** internal/term
  signin.go (THE RULE), internal/server signinstrust.go (signinUse),
  startchoice.go (approveTakes), delegatesessions.go (connectorServes),
  delegatestart.go, planstart.go; web/agent-start-words.js (signinWith,
  SIGNIN_START), agent-chrome-words.js approveBody, agent-row-words.js,
  bx-agent-approve.js (signinWithRow), bx-agent-panels.js,
  agent-plan-words.js (namesSignin, signinLines), bx-agent-changes.js.
  - **The rule.** A saved sign-in goes into a session the person's
    workspace agent starts only by that person's own approval click for
    that start, in xbin's chrome — that has not changed; what changed is
    that the click is the Start itself. It goes in when, all at once:
    (1) the start is approved — never under "start without asking"
    (nobody accepted anything), never by the agent, a page, a script
    (WidenGuard, isTrusted, ARM_MS) or a notification; (2) a session the
    person opened themselves on that tile would carry it: signinJudge
    (their session, sandboxes or a dev workspace, the switch, a source
    only theirs or trusted) and the credential rule — `connectorServes`:
    not where the rule in force (the workspace's connector-first or
    connector-only, an org's rule, the person's saved choice of the
    connector) gives the coding agent the connector and the connector can
    serve it; and offerable (not refused, not expired); (3) the approval
    names it: this version's client says `knows: ["signin-with-start"]`
    with `seen.signInId` — the sign-in its sheet showed, required (400),
    and refused as changed (409 `{changed: signin}`, nothing decided)
    where xbind offers another now — and does not say `signin: false`;
    (4) where the tile asks for trust, the trust line is ticked too.
  - **What each client's approval means.** With the word: the offered
    sign-in unless `signin: false`. Without it — v0.3.87's pages still
    open, the released iOS app, every client before — exactly as before:
    `signin: true` (the ticked line) puts it in, absent puts nothing in.
    No older client is read in the new way; an old page reloads into this
    one. `takes` names the word for an app newer than its xbind.
    `preview.session.signInWithStart: true` (and a plan line's `start`)
    says a start this xbind filed is decided so; a start filed before an
    upgrade has no flag and keeps its tick on this version's sheet and
    row (the D267 path stays, for those).
  - **Opting out**: "Start without my sign-in", one quiet link-button
    under the warning, on the sheet only (and a plan line) — never on a
    row. It says what the session then runs on (`offerWords.optedOut`),
    "Use my sign-in" takes it back, and either way Start waits ARM_MS
    again (what it sends changed). Where the coding agent would then
    start signed out, the D267 signed-out line (SIGNED_OUT.without) and
    the secondary "Start signed out — it will wait for you to sign in".
  - **Trust stays separate.** A tile whose source isn't only the
    person's keeps its trust line, unticked, its own lasting answer;
    approving without it starts the session without the sign-in
    (TrustAsked, as before), and such a start stays Deny and Review… on
    its row. Not folded into Start: trust is about the tile, for every
    later session there, and a start is one session.
  - **The connector case** — decided by reading what a person's own
    session does, not by `ProviderLLM.Use`. The approval used to skip the
    offer wherever the providers row said "connector"; under own-first
    (the default) that row says "connector" once the home was seen
    signed out, though a person's own session there takes their saved
    sign-in (signinTake's connector test is the rule's, not the home's).
    So a start now names the sign-in where the rule is own-first or own,
    or where the connector can't serve that coding agent, and names none
    where the rule gives the connector (ProviderLLM.Rule, not on the
    wire). Residual, stated: where the CLI is also signed in on its own in
    the home the session mounts and the host prefers that (Codex's
    `auth.json`, a KeyHome harness) the host leaves the saved sign-in out
    and the session says so — the warning over-states then, never
    under-states.
  - **Each path.** Sheet and row: as above, one body (allowBase +
    pickBody, joinBody). Try again: decided like an approval — its sheet
    names the sign-in, Try again accepts it unless opted out (nothing of
    the earlier decision carried over). A continue (D251): carries the
    session's own sign-in as a chip; nothing new is accepted, no word is
    sent (picked() drops the flag). Several of Waiting for you at once
    (D269): selected like any row; the selection bar carries the warning
    and **Allow selected** is the acceptance for each (D269 below). A
    plan's start line that names the sign-in (namesSignin): the same
    warning, no tick of its own, and it starts TICKED like any line
    without a warning — the sign-in is a stated fact with its warning,
    accepted by **Apply** (the precedent: "acts without asking" became a
    fact on the line in D251 and stopped unticking it); the review's
    footer says it once more beside Apply, "3 of the ticked lines run on
    your sign-in" (signinCount), and Apply waits ARM_MS again whenever
    that count moves (a line ticked or unticked, opted out or back). The
    apply's existing `signin: [n]` lists every applied line that names it
    and wasn't opted out; the line has the same quiet opt-out, which says
    what the session then runs on. A line that asks for the tile's trust
    keeps its trust tick and starts unticked; a line with a real warning
    (public, quota, an admin's line) stays unticked as before. A session's
    own sign-in card (D267) is unchanged: the act there is the acceptance
    for that session.
  - **Withdrawn (2026-11-30, the same day): the line's tick as the
    acceptance.** The first build of this decision kept two safeguards of
    its own — a plan's sign-in line started unticked, its tick armed like
    Allow, and (D269) a start on the sign-in was selected only by its own
    box. Together they put the owner's six clicks back for exactly his
    case (six Claude Code starts on his sign-in: six boxes and an Allow,
    or six ticks and an Apply), and his complaint was the six: "accepting
    6 times is not great". One acceptance for several is the point; what
    holds it is that the acceptance is a click that says what it accepts —
    the warning on the bar, on each line and in the footer, how many and
    which sign-ins — armed and never Enter.
  - **A plan binds what its review showed** (plan-seen). A plan's lines
    are fixed when proposed (ChangeItem.Start), so the apply already puts
    in exactly the sign-in each line named; the apply now also says it —
    `seen: {"<n>": {signInId}}` for each line in `signin`, held to it
    (409 {changed: signin, reload}, nothing applied, where a line names
    another) — and xbind refuses the whole apply as changed, before the
    set is claimed, where the sign-in a line in `signin` names was
    removed, expired or refused by its coding agent since (namedSigninGone:
    what a single start's sheet would show as another offer; before this
    the open refused that one line after the lines before it had run).
    `seen` is optional — v0.3.87's page sends `signin` alone and keeps its
    meaning — and `takes` names `plan-seen` (an xbind before it decodes
    the body strictly). A sign-in still named but no longer the person's
    default is not "changed": they accepted the one they were shown
    (D230).
  - **Rejected**: changing what an absent `signin` means for every client
    (an old page's untouched tick would carry a sign-in its person never
    accepted); a preference "always use my sign-in for agent starts"
    (D230 rejected it: it would be the default again, without a click per
    start); folding trust into Start; an opt-out on the row (the row is
    the quick path; the exception is the sheet's).
  - **The iOS app** has it too (the warning and "Start without my
    sign-in" on its sheet, rows and a plan's lines; the word sent only
    where `takes` lists it). Its trust line is still the web's: a start
    whose tile asks for trust is decided from the app without the
    sign-in, and says so.

- **D269 — Deny with words; decide several at once (2026-11-30; the
  owner, after a real task on v0.3.87: "accepting 6 times is not great …
  in approvals there is no way to tell the agent what to change, there's
  just deny; Group approvals would be quite nice").** internal/server
  delegatenote.go, delegateapi.go, changeset.go; internal/delegation
  (Request.Note, ChangeSet.Note, Call.Note); the agent's backend
  ws_notify.go (wsDeniedWords, wsRejectedWords); web/agent-decide-words.js
  (the rules), bx-agent-approve.js (noteBox), bx-agent-panels.js (the
  list's selection and bar), bx-agent-changes.js.
  - **Deny with words.** Beside Deny — on the sheet, a row of Waiting for
    you, a plan's or admin changes' review — "Ask for changes…" opens one
    field, "What should change?", and **Deny and tell my agent** (Reject
    and tell my agent), quiet like Deny. Enter in the field is a new line
    and decides nothing; Escape closes the field, not the sheet; an empty
    field sends nothing. `POST …/deny {note}`, `…/reject {note}`: plain
    text, trimmed, ≤ 2000 bytes, no control character but a line break
    or a tab (400), never on an approve (400), never on another person's
    request to an admin (400: no agent of the admin's to tell). Kept as
    the request's (set's) `note` in the person's delegation data beside
    the request's body and the agent's summary (data/delegation/<user>/,
    0600, xbind's own — not separately encrypted, as the rest of the
    request isn't); read by the person and the agent that filed it. The
    person's log says `note: true` — that there were words, never what
    (the log keeps no free text: no summary, no arguments, D240).
    `takes` names `deny-note`: an xbind before it reads the body strictly
    (400), so an app newer than its xbind sends words only where listed.
  - **What the agent hears.** The backend reads the denial as any other
    and the request's workspace update says: "denied by your person, who
    wrote, in xbin's approval: «…» Their own words, as a message from them
    about this request. Nothing ran, and it approves nothing: change what
    they asked for and file the new request — it replaces nothing, this
    one is decided — or ask them if what they want isn't clear." The
    words carry the person's authority — they typed them in xbin's chrome
    — so they are named as theirs, but they stay inside the update for
    that request (one line, markers defused, redacted, quoted: a note
    that imitates "[workspace updates …" opens nothing) and never read as
    xbin's instruction or as an approval. The system prompt is not
    changed (its budget, and another change in flight): the guidance is
    the update's own line. Evals: a denial with words → exactly one new
    request reflecting them, a fresh one, nothing approved or run; a plan
    rejected with words → the words in the update.
  - **Group decisions.** In Waiting for you, with two or more rows that
    decide, every row that decides has a select box; a row whose text
    still needs Show all (or a scroll to its end) can't be selected until
    it was shown whole. Two or more selected: a bar (sticky over the
    list) — **Deny selected (n)**, for any rows; **Allow selected (n)**
    only where every one selected offers its own Allow now (else the bar
    says how many can't be allowed from the list); "Select all that can
    be allowed (n)" in the list's header. One mechanism: the bar sends,
    one by one in the list's order, exactly the decision each row's own
    button would (`_d(r)`, `withSeenText`, the row's own sign-in state) —
    xbind sees n ordinary decisions. Held as the rows are: a selection
    is pinned to what its row would send (pickSig) — a row that left, lost
    its Allow or now sends something else drops out —, the bar's buttons
    answer only the person's own click ARM_MS after the selection or the
    list last changed, never Enter. One refused as changed is said by its
    title with xbind's words, the rest are decided; once the agent is
    stopped the rest are not sent; the selection is cleared after (a
    second click must be a second look).
  - **A start on the person's sign-in is selected like any other row,
    and the bar carries its warning** (amended the same day: the owner's
    "accepting 6 times is not great" was about exactly six such starts).
    Select all, Select these and its own box select it as any row that
    offers its Allow (its box no more armed than any other). With one or
    more selected starts whose Allow carries the saved sign-in (its
    warning on the row, or — a start filed before D268 — its row's tick
    ticked: carries()), the bar shows the red warning itself before its
    Allow: YOUR SIGN-IN, "3 of these run on your sign-in", each distinct
    sign-in's name as a chip, and the risk in the plural ("Your workspace
    agent directs these sessions and reads what they print, so what it
    tells their coding agents could expose your sign-in"). **Allow
    selected** is then the acceptance for each: each start is decided
    with its own row's body (the signin-with-start word, seen.signInId).
    The bar's buttons wait ARM_MS again whenever the warning appears,
    goes, or says another count or sign-in (barFor's signin.key), and the
    click is refused where the warning as drawn isn't the selection's
    now; a row whose tick is ticked or unticked after it was selected
    still drops out (what it sends changed). D268's rule holds: the
    sign-in goes in only by its person's own armed click in xbin's chrome
    that said it — here the bar's.
  - **Withdrawn: "selected only by its own box"** — the first build's
    safeguard (Select all and Select these left such starts out; each box
    was armed like Allow), which made six sign-in starts six boxes and an
    Allow. One acceptance for several is the point (D268's withdrawn
    safeguards).
  - **One conversation, not one turn.** xbind records which conversation
    filed a request (`session`, its handle) and not which turn: so
    consecutive requests of one conversation share a header — "n from one
    conversation", with "Select these" — and nothing claims "one turn"
    (a handle renewed after a day splits a run in two, never joins two
    conversations).
  - **Rejected**: an "Allow selected" that allows the allowable part of a
    mixed selection (the count on the button would not be what it does);
    a batch route on xbind (a second approval path, which every rule of
    the rows would have to be written again for); a note on the row
    without its field (the words need room, and a row's buttons stay
    four); remembering a selection across closing the list.
  - **Found on the way**: the log's words said "You allowed a request"
    for a rejected proposal (`decision:rejected` from a notification) —
    now "You rejected proposed changes". And a plain Reject of a plan or
    admin changes from xbin's chrome — no note, not from a notification —
    was not written to the person's log at all: every reject is now, as
    every deny is (`decision:rejected`, the set, its agent, `from` on an
    admin's Decline of another person's request; `note: true`, never the
    words).
  - **The iOS app** has both (Ask for changes… on its sheet, rows and
    plan sheet, the note sent only where `takes` lists `deny-note`; the
    selection and its bar in Needs you). And found porting it: the web's
    Resume was offered on `loadable` alone — it and the launcher's row
    now leave it out where xbind says `resumeGone` (D271) — and the
    "stopped for the update" card still said it can continue where it
    stopped; `restart` means no transcript, so it says it can't.

- **D272 — What follows a task's turn is decided by what it did, else by
  its coordinator — never by default into Needs you; a task says at
  creation whether it delivers a pull request or its answer (2026-11-30;
  agent template's Projects).** The owner's project (the xbin repo, on
  v0.3.87): the starter's task #1 ("clone, build and run the tests …
  change no code and open no pull request") answered, its dream round
  wrote two pages and answered, the coordinator built the wiki — and #1
  sat in Needs you, told to the coordinator twice as "answered", with no
  tool to end it. The owner: a task may deliver no PR; when a turn ends
  and the next state isn't clear, the coordinator decides Needs you or
  Done; a Blocked flag (on another task/PR: Working; on a person: Needs
  you); the dream round's deliverable is its files and its line, picked up
  without asking anyone.
  - **The machine as it was** (master 12f1fda6). Stored: `ws` (pending →
    queued → preparing → (signin →) ready | failed; cleaning → cleaned |
    blocked) and `phase` (open at `createTask`, project_tasks.go:246 → pr
    when a PR is recorded, `mergeTaskPRs` project_pr_adopt.go:95 → merged
    | closed by scm events, scm_router.go:448-450, or Close,
    project_tasks.go:588; deleted with its conversation,
    project_events.go:439; `done` declared, project_tasks.go:376, and
    **never written**). Derived (`taskDerived`, project_tasks.go:368):
    phase merged/closed/done/deleted → Done; ws pending/queued/preparing
    → Queued, signin/failed/blocked → Needs you; run waiting_input
    (question, approval, a coding agent's sign-in) → Needs you
    (project_tasks.go:397), running/queued/awaiting/sleeping → Working,
    canceled → Done, error → Needs you failed; phase pr → the PR column by
    its checks; queued input → Queued; **anything else — the turn ended —
    → Needs you "you"** (project_tasks.go:430), counted as no ask
    (project_needs.go:20) yet in the column. Every turn's end
    (`projectTurnEnd`, project_events.go:319) wrote `task.state`
    "answered (…)" — the dream round's too (:340-346) — waking the
    coordinator only for a turn it asked for, an error or a park (:345);
    auto-PR (`projectRestedPR`, project_pr.go:131) on a task that pushed
    nothing ended "nothing to push" (:271, :427) and nothing else
    followed; the dream's ingest that found no file said nothing
    (project_dream_ingest.go:130, :152). The coordinator's words for it:
    "its turn ended — its answer is ready (task_result); a message from
    you starts its next turn" (projects_coord_waits.go:50), and no tool
    ended a task.
  - **The machine now.** Stored, additively (`project_tasks.deliver`,
    `settle`, `settle_ms`, `settle_note`, `settle_by`, `blocked`; ALTERs,
    `addSettleColumns`): `deliver` pr | answer ("" a task from before: pr);
    `settle` "" | wait (the platform's part after the turn: refs check,
    pull request, dream round and its pages, the starter's message for
    task #1) | coord | you | person | done; `blocked` {on: task | pr |
    person, task?, pr?, why, by}. Phase `done` is now written: by
    `task_settle done` or a person's Done. Derived, after the unchanged
    rules above, for a task at rest in phase open: blocked on a person →
    Needs you `blocked-on`; on a task or PR → Working `blocked-on`
    (waitingFor task | pr); settle coord → Working **`to-settle`**
    (waitingFor coordinator); wait → Working; you / person / "" → Needs
    you (you counts as an ask; person and "" — an answer that is yours to
    read, or a task from before — don't). Transitions: a turn's end runs
    `settleCheck` after every turn-end hook (`settleLater`), and again when
    a refs, pr or wikiingest job ends (the worker's finish), when the
    starter's wiki step is over, and from the settle loop. It leaves alone
    what something decides (phase pr, a park, an error, queued work, a
    block, a settle already set); waits while the platform's part runs;
    else hands the rest to the creator's coordinator (settle coord, a
    `task.settle` update that wakes it: "to settle — ‹why› … yours, with
    task_settle (done, work, blocked or you) … Unsettled by 14:30 UTC it
    goes to alice's Needs you") or, with none, to its person (person). New
    work clears it (`settleNewWork`: any queued input but a dream round;
    a person's own message makes the next rest theirs and opens a done
    task). The coordinator's turn that was given the update and ended
    without settling, or 30 minutes (`settleBound`, the settle loop),
    hands it to the person with words saying the coordinator didn't
    decide. A task that settles (done, merged, closed, cancelled, deleted)
    or a followed PR that merges or closes unblocks what waited on it:
    "to settle again — what it was blocked on happened: #3 is done (…)".
    A dream turn's end writes no `task.state`; its one note says what it
    wrote (a built-in task's from its revisions, a coding agent's from its
    ingest) or that it wrote nothing and why; the task rests as before.
  - **One tool, `task_settle {task, state: done | work | blocked | you,
    note, text?, on?}`**, not four: it is one decision among outcomes of
    one kind, each with a line of why, the update names it once, the tool
    list grows by one (14), approval mode asks once. `work` is
    `task_message` by another name (kept so the update's four choices are
    one enum). A task's claim to be done or blocked is data (its answer,
    `task_result`); the coordinator's rule says so. No task-side "I am
    blocked" channel: none exists that xbind defines (a line in an answer
    isn't one), so the coordinator infers it.
  - **The bound is a loop, not a job.** A first cut queued a `settle`
    job waiting 30 minutes per task: it kept every project's worker from
    going quiet and sat in the status page's live jobs. The owner's loop
    (`settleLoop`, beside ciLoop) looks every 30 s; a person's partition
    asleep is looked at when it wakes (the update's wake keeps it awake
    until delivered). Its first look at takeover is the **migration**: a
    task from before resting with its answer and no PR is offered to its
    coordinator once (the owner's #1: settled after the upgrade).
  - **Small things from the trace.** The brief matches the deliverable
    ("This task delivers its answer, not a pull request … no pull request
    is opened"). A coding agent's brief and dream round say, while the
    wiki has no page, that its copy appears with the first ("nothing is
    missing"). The ingest refuses a malformed header or one naming another
    page (never page text, never a page by the file's name) and says which
    files were written beside the task's folder; a round with nothing says
    so. The task reminder appended to the newest message says it is
    appended after "the message or tool result above", and the system
    prompt's rule says a tool result ending with one isn't garbled.
    `dreamPrompt` stays pure: reading the wiki through the agent's handle
    inside the caller's transaction deadlocked the single connection.
  - **A race a loaded run found**: task #1's rest was decided before the
    starter's job had made the coordinator (the refs job won), so it went
    to the person. Its rest now waits for the starter's wiki step
    (`settlePending`), which looks again once its message went or failed.
  - **Board and app.** Web card: "to settle" and "on #5" chips of their
    own (no '·'), a done task's line, what a handed task needs, Done and
    Back to work; New task's "It delivers". App row: the badge, the
    subtitle's lead, the actions, the form's picker. A rest that is its
    person's unasked (`person`) says "yours", not "needs you · waiting for
    you". The conversation's top bar (`settleBar`, model/project-task.js):
    to settle, blocked on #N / PR / you, done with its line, handed to you
    with what it needs, yours — separate elements — and Done, Back to work
    or New task from it; the app's task menu is titled with the first.
  - **Asks everywhere (the same day's second round).** Handed to its person
    or blocked on them, a task was only on its project's strip, counts and
    board. Now it is a row of `GET /needs` too (`settleAskNeeds`, after
    `ciPassedNeeds`, the ACL's scope; reason `handed` | `blocked`, `by`
    coordinator | platform) — so the page's and the app's Needs you and
    the app's badge — and `GET /projects/{pid}/needs` gets it the same way
    (no second list). The push is the ask path's own, not a digest: the
    hand or block calls `needsMoment` after its commit; `needsPushes`
    reads the run again after the grace (nothing if it moved on), the same
    people as a question (owner and participant members a level still
    lets act), dedupe on reason, since and words, collapse `needs:<run>`
    (a new hand replaces the old on the device), kind = reason. Its title
    is the question's (`‹project› · ‹task›`); the coordinator's note is
    model-written, so the body quotes it as theirs ("Its coordinator handed
    it to you: “…”"); the platform's hand (the coordinator didn't decide)
    is the platform's own words. Taken back as a question is: not sent if
    settled within the grace, replaced by the conversation's next push,
    cleared by the app when its conversation opens — a tile has no
    withdraw. `person` stays no ask anywhere.
  - **A done task's workspace.** The cleanup rules as they were: no rule in
    time — a merged or closed task's workspace is cleaned at the merge or
    close as `policy.cleanup` says (a merged one's held up to 30 minutes by
    its end dream, `dreamCleanHold`), by Close with cleanup, by the owner's
    Cleanup, by deleting the conversation; a cancelled one keeps it. Done
    is now a close for that: `settleDoneTx` queues the same cleanup job
    when `cleanup.onClose`, held `doneCleanHold` (30 minutes: a Done made
    in haste — often the coordinator's — is undone by Back to work without
    losing anything; the same wait a merged task's cleanup may have). The
    job's guard is unchanged: work that isn't pushed refuses it (`ws`
    blocked, nothing removed). Back to work: a queued cleanup is dropped;
    a refused one is over (`ws` ready again); one under way is 409 busy;
    a workspace gone is 409 `cleaned` with `followUp` {title, text,
    deliver, size, repos} — what it delivered and its answer attached —
    which the page and the app put in New task (**New task from it**). A
    person's message to a task whose workspace is gone leaves it done (a
    conversation about it, as a merged task's).
  - **The template's API.md hit its cap.** 520,387 of 524,288 bytes: the
    embedded-file cap (assets_test.go), which is also /code/file's
    whole-file read (internal/broker, 512 KiB, past which it answers no
    content — tile_api_doc then said "API.md is empty"). A sweep of every
    documented route, tool, file, env var and JSON name against the code
    found nothing stale; five removals of history and repeats gave 395
    bytes. So §Projects (167 KB, self-contained) is `API-projects.md`
    beside it, unchanged; API.md keeps its opening paragraph and a section
    naming the parts and how each reader gets them. Readers: `bx api
    <component> API-<part>.md` (through /code/file: the tile's readers,
    the same people the Projects routes serve), `tile_api_doc {file}`
    (`API.md` or `API-<part>.md`, nothing else; too large is said, never
    "empty"), a tile agent's own files; the grants UI shows API.md's
    pointer. 100 code comments citing a Projects section now name the new
    file. `TestAPIDocHeadroom` fails within 16 KiB of the cap, saying how
    to split.
  - **Rejected:** a new board column for "to settle" (the page and the app
    lay out five; Working with a chip is truthful: the coordinator is at
    work on it); settling by default (Done or Needs you without anyone
    deciding); the old `blocked` state for the new flag (it means a
    refused cleanup on the page and the team board); a coordinator made
    for a person who never opened one (tokens they didn't ask for: such a
    task is theirs); keeping a done task's workspace for good (a big
    task's fork each, never cleaned unless someone calls a route no view
    offers); re-preparing a cleaned task's workspace on Back to work (its
    branch deleted, a big task's fork gone, its checkouts' rows removed: a
    new task in all but name, which the follow-up is, honestly); a
    days-long hold (no such rule exists for merged or closed tasks);
    xbind's GET /components/{path} answering the parts (xbind's surface,
    for a template's doc layout; /code/file already reads them).

- **D273 — An encrypted home outlives the service manager's stop signal;
  xbind's stop hangs up the terminals on it before it ends it; a home
  keeps every write that returned, and the docs say so (2026-11-30;
  plans/homes/encrypted-homes.md §7, Appendix B).** Started by
  `TestHoldStackDies/the_hold_is_killed` failing on CI on v0.3.88's tag
  ("the next hold: no "kept" in" an empty output) after the same commit
  passed on master.
  - **The failure was the test's.** Its two cases shared one volume, and
    the second case's probe found the first case's `~/up` at once and
    killed the hold while the sandbox was between the truncation of
    `> ~/kept.txt` and its write: the ciphertext file was 0 bytes (killed
    before the WRITE) or 18 (the header only: killed inside gocryptfs's
    WRITE), and the next hold read the empty file faithfully. The helper
    captures stdout and stderr, so the empty output was an empty file,
    not a missing one. Reproduced 9 in 300 runs pinned to two cores with
    six busy loops beside them (0 in 100 with two); instrumented, 8 in
    250, every one in the second case, `~/up` seen at the first probe,
    the sandbox's `echo` answered "I/O error"; forced every time with a
    pause between the truncation and the write. Fixed by a volume per
    case and `echo … && touch ~/up`. `TestHomeHostView`'s marker got the
    same `&&` (a failed write would have left its host-reads check
    vacuous).
  - **What a home keeps when its server dies — measured, now promised.**
    The volume is write-through: go-fuse's writeback cache is only
    switched on for the single-tenant mode under
    `XBIN_GOCRYPTFS_WRITEBACK`, and the hold starts gocryptfs with an
    empty environment and without that mode. A `write(2)` of 5 B and of
    1 MiB, the file left open and unsynced, is in the ciphertext when the
    hold or gocryptfs is SIGKILLed 2 ms later
    (`TestHoldStackKillKeepsWhatWasWritten`); it is in the host's page
    cache then, and on disk when the host writes it back or a program
    fsyncs (gocryptfs passes fsync to the ciphertext file). Not kept: a
    write under way, and a store to a `MAP_SHARED` mapping that was never
    `msync`'d (read back as 4096 zero bytes; with `msync`, kept). A
    `syncfs` before End's kill was built and dropped: on Linux 7.2,
    `syncfs` on the volume returns at once with gocryptfs SIGSTOPped and
    a mapped page dirty — it starts the page's WRITE and does not wait
    for it — and an orderly End lost the page about once in four, so it
    promised nothing a test could hold.
  - **What a stop lost, v0.3.86–v0.3.88.** systemd's stop
    (`KillMode=control-group`, the unit's default) sends SIGTERM to every
    process of the unit at once. The hold's init (pid 1 of its pid
    namespace, where a signal from outside is delivered only to a handler
    — and Go installs an exiting one) and gocryptfs (0002's handler) both
    exited on it, at the start of the stop; each terminal on the home was
    then ended as its home went (`watchEncHome`), and what a shell writes
    on its hangup (its history) or a program saves on SIGTERM failed with
    ENOTCONN. Without the signal, `Store.Close` still ended the holds
    before the terminals, which end at xbind's exit. A home that is not
    encrypted outlives xbind and got both.
  - **Built.** The hold's init ignores SIGTERM, SIGINT and SIGHUP
    (`sandbox.runHold`); gocryptfs under `-xbin-fuse-fd` ignores SIGINT
    and SIGTERM (`hack/gocryptfs-patches/0002`; the containerfs helper
    key changes, so CI and `make helpers` build it from source until
    `make helpers-publish`). A hold still ends by xbind's SIGKILL (End)
    or its socket's EOF (xbind gone). xbind's stop calls
    `term.Manager.HangUpEncryptedHomes` — SIGHUP to each terminal on an
    encrypted home, up to 5 s for them to go — before
    `homestore.Store.Close`. Agent sessions go with xbind as before:
    their teardown must not run at a stop (D271's `FlushAgents`).
    Tests: `TestHoldStackOutlivesAStopSignal` (SigIgn of the init and of
    gocryptfs; red on v0.3.88 for both) and
    `TestEncHomeLiveStopKeepsTheHangup` (SIGTERM to the stack's processes
    and the shell, then the stop; an EXIT trap's file and the shell's
    history are in the home at the next start; red with v0.3.88's
    gocryptfs, with the init's exiting handler, and with the old order).
    Bash on a hangup while reading a line exits as on end of input:
    it saves its history and runs an EXIT trap, not a HUP trap.
  - **Rejected:** `KillMode=mixed` in the unit (it reaches an install only
    with its next installer run, and it sends SIGKILL to every remaining
    process the moment xbind exits — reasoned, not measured: the
    terminals on unencrypted homes would race their hangup's history
    against it); a `syncfs` before the kill (above); fsync of every file
    in the volume at a stop (a request per file: minutes on a large
    home); unmounting the volume at an orderly end so that eviction waits
    for the mapped pages' WRITEs (only where no session holds a clone,
    and only on kernels whose FUSE writeback has no temporary pages —
    left open).
  - **Open:** a change to a shared mapping that was not `msync`'d is
    still lost when the home's server ends; a terminal not gone within
    5 s of its hangup ends with its home; tile data's decrypted views
    (`internal/resenc`: gocryptfs in its stock signal mode, which
    unmounts and exits on SIGTERM) still end at systemd's stop signal —
    noted from the code, not looked into here.

- **D274 — A service stop no longer takes a sandbox's FUSE servers away
  before xbind has stopped the sandbox; the unit stops xbind first
  (KillMode=mixed) (2026-11-30; plans/vault-data.md §gocryptfs).** The
  question D273 left open: at `systemctl stop`, does a tile backend lose
  what it saves into its encrypted resource, which it would keep in a plain
  directory? Measured with a transient systemd user unit carrying the
  installer's properties (`Delegate=yes`, the default KillMode), a backend
  that 300 ms after its SIGTERM (0 ms and 3 s too) appends a line to a file
  of its `filesystem` volume and fsyncs it, commits a row to its `sqlite`
  volume (WAL, synchronous=FULL) and closes the database, and does the
  same into a plain host directory bound into its sandbox (its socket's run
  dir: there is no unencrypted resource to compare with — every
  filesystem/sqlite resource is a gocryptfs volume, and with the vault off
  it is held; resources.md said otherwise and is corrected). Checked at the
  next boot through the backend: the line, the row, `PRAGMA
  integrity_check`.
  - **The volume: kept, as a rule.** `systemctl stop` 300 ms 20/20, 0 ms
    10/10, 3 s 2/2; SIGTERM by hand to every pid of the unit's cgroup,
    children first 10/10, parent first 10/10; xbind alone (orderly)
    10/10; the plain directory 10/10 wherever it was measured. Why: stock
    gocryptfs's SIGTERM handler runs `fusermount -u` on xbind's mount of
    the view — in xbind's mount namespace, where nothing holds it — and
    then waits for the FUSE connection to end, which it does only when
    the last mount of the volume goes: the backend sandbox's own bind of
    it, at the backend's exit. Seen: no view mounted in xbind's namespace
    20 ms into the stop, both gocryptfs alive until the backend exited 3 s
    later, their `logger` children dead at once.
  - **Lost when xbind has a file of the view open at the signal** — a
    backup reading it (xbind's own reads of a volume; a blob volume's
    requests). The unmount is
    refused, gocryptfs unmounts lazily and exits, the connection aborts:
    the line was lost 9 of 9 times with a file held open across the stop
    (the 10th run held nothing yet) — "transport endpoint is not
    connected" at the save — while the sqlite volume, not held, kept 10/10
    and the plain directory 10/10. Since v0.1.0.
  - **The backend's root: gone in every all-at-once stop.** fuse-overlayfs
    (every backend's and terminal's `/` where it is installed — every
    install) exits on SIGTERM; 60 ms into the stop it was gone, and the
    backend's read of a file of its root it had not read before and its
    write to `/var/tmp` failed with ENOTCONN 60 of 60 times (0 of 10 in
    the orderly stop). Paths through its cached dentries into the resource
    binds still worked, so the saves above did. A tile sandbox's agent
    ends its sandbox at once when its watched fuse-overlayfs dies
    (ExitRootGone): nothing flushed. Since v0.1.0.
  - **Built.** (1) The sandbox init starts fuse-overlayfs with SIGTERM
    ignored (`startStopProof`: libfuse replaces only a default handler, so
    it stays ignored in the server) and gives the runtime's handler back
    before it execs the entry — SIGINT and SIGHUP untouched (a shell keeps
    an ignored signal ignored; a terminal's hangup is a SIGHUP). The
    server dies with the sandbox's PID 1, as before. (2)
    `hack/gocryptfs-patches/0003`, `-xbin-stop-fd N`: SIGINT and SIGTERM
    ignored; fd N's end of file unmounts the view as the stock handler did
    and exits. resenc passes `-xbin-stop-fd 3` when `-hh` lists it, fd 3
    the read end of one pipe whose write end xbind holds for its whole life
    (close-on-exec, a package variable: no Manager's GC closes it), so
    xbind's death — a SIGKILL too — ends every view; xbind's own end is the
    unmount it already made (`Close`, after the backends). `endStale`
    skips its SIGTERM for a daemon whose SigIgn has it. A gocryptfs without
    the flag (a distribution's on PATH) mounts as before. (3)
    `term.Manager.HangUpTerminals`: every terminal hung up and waited for
    (5 s) before the homes close, not only those on encrypted homes
    (`HangUpEncryptedHomes` stays, for D273's test). (4) The unit
    (`deploy/xbin.service` and the installer's) gets `KillMode=mixed` and
    `TimeoutStopSec=90`; the installer's upgrade sends SIGTERM to xbind's
    main process first and waits for it (≤ 90 s) before `systemctl stop`,
    so the upgrade that brings this — still under the old unit — stops in
    order too.
  - **Measured after:** with a file held open across `systemctl stop`
    (old KillMode) 10/10 kept, the root read and write 10/10; without it
    10/10; `KillMode=mixed` 10/10 (plain directory 10/10, the stop 330 ms);
    xbind SIGKILLed under the old KillMode — systemd then SIGTERMs the rest
    — 5/5 kept, the stop done in 355 ms (the stop pipe's EOF; with an
    ignored SIGTERM alone it would have waited out TimeoutStopSec). Tests,
    each red with its fix taken out and green with it:
    `TestFuseRootOutlivesAStopSignal` (internal/sandbox; daemonized and
    watched; the server's SigIgn has SIGTERM, the entry's neither of the
    two it leaves alone; SIGTERM to the server, then the sandbox writes and
    reads `/`), `TestStartStopProof` (a shell started inside has SIGTERM
    ignored, one started after has it at its default: without the
    Notify that gives the runtime's handler back, ignored),
    `TestViewOutlivesTheStopSignal` (resenc: a file of the view held open
    in the test's namespace, SIGTERM to its gocryptfs, a sandbox's bind of
    the view takes a write 300 ms later; red: "failed"),
    `TestViewEndsWithItsStarter` (the pipe's close unmounts the view and
    ends gocryptfs), and in test/isolated `TestStopSignalToEveryProcess…`
    `KeepsATilesSave` (xbindtest's new `StopAll`: SIGTERM to xbind, its
    tree and the workspace's daemons at once; red without the stop fd:
    nothing saved; red without startStopProof: `root=false`),
    `…KeepsAnEncryptedHomesHangup` (D273 end to end) and
    `TestStopMixedKeepsATerminalsHangup` (xbindtest's `StopMixed`; an EXIT
    trap that takes 300 ms on a plaintext home: lost 2 of 2 without
    HangUpTerminals, kept 2 of 2 with it — with an instant trap the shell
    won the race 3 of 3).
  - **KillMode=mixed, evaluated.** For: every stop is xbind's own ordered
    one with everything it depends on still up — also what no flag can
    protect: QEMU ends the guest on SIGTERM, a VM's VMM is not its
    sandbox's PID 1. xbind's stop is bounded by its parts: backends 5 s
    (and 5 s for generations no state holds), tile sandboxes 15 s,
    terminals 5 s, up to 2 s per agent session's flush, the watch loop's
    batch —
    seconds as a rule, under a minute at worst: `TimeoutStopSec=90`
    (systemd's usual default, written down). Against: (a) it reaches an
    install only with its next installer run — every upgrade is one, and
    the flags above cover a unit that is never rewritten; (b) at xbind's
    exit what is left gets SIGKILL — after the ordered stop that is
    leftovers only, and terminals are hung up first now; agent sessions
    get SIGKILL there instead of the SIGTERM at the start (their
    conversations are history already, D271); (c) on an xbind crash,
    backends get SIGKILL, not SIGTERM, at once (a dead mount of a view is
    left for the next boot's RecoverStale). Taken: (a) and (b) are what we
    want once xbind has stopped everything in order; (c) is a crash.
  - **Rejected:** SIGTERM-ignoring gocryptfs without the stop pipe (an old
    unit would wait out TimeoutStopSec after a crash, and outside systemd
    a view would outlive xbind mounted); PDEATHSIG for the view's server
    (gocryptfs daemonizes: its parent is the launcher that exits at once;
    `-fg` as xbind's child is a different start for every view, and
    PDEATHSIG is the creating thread's death in Go); ignoring SIGHUP and
    SIGINT for fuse-overlayfs too (the entry would inherit them ignored:
    a shell would never hang up).
  - **Open:** the containerfs helper key changes again (CI and `make
    helpers` build gocryptfs from source until `make helpers-publish
    HELPERS=containerfs`); VM sandboxes at a stop under an old unit (the
    VMM gets SIGTERM directly) — not measured; a unit written by hand
    keeps the old KillMode until its operator adds the two lines
    (install.md says which).
- **D275 — The iPhone Duo code follows the SDK the app is built against;
  the scripts build with the newest release Xcode (2026-11-30; D200,
  native/AGENTS.md §4 "The Xcode" and Mac mini → "A new Xcode").** The
  owner: "can you update iOS sdk to .1 (.2 now?) so that Duo sidebar
  controls work properly?" The Duo code (D200: the bar items that prefer
  the vertical bar, the hinge's panes, the folded terminal) sat behind an
  opt-in `XBIN_SDK_27_1` that only the `duo` job and `XBIN_DUO=1` passed,
  and `release-build.sh` used the selected Xcode, 27.0: no TestFlight build
  had any of it, and on a Duo the bar showed whatever the system does with
  an app that says nothing.
  - **The gate is the SDK's own SwiftUI version:** `#if canImport(SwiftUI,
    _version: 8.0.85)` at each gated place (VerticalBar.swift, Panes.swift,
    Navigation.swift, TerminalTabletop.swift), `#available(iOS 27.1, *)`
    inside as before. SwiftUI's swiftinterface carries
    `-user-module-version` 8.0.84.1.104 in the iOS 27.0 SDK (Xcode 27.0,
    27A266a) and 8.0.85.27 in 27.1's (27A9269), and later SDKs only
    higher; the compiler reads it from whatever SDK the build uses. Checked
    on the Mac mini: under Xcode 27.0 the gated code is out and the app
    builds; under the 27.1 beta it is in (`axisBehavior` among the Debug
    build's symbols) — through xcodebuild's explicit module builds, the
    packages included. So the app target and the packages, every script,
    CI and a Build in Xcode's own window agree with no setting.
    Rejected: a build setting the scripts compute from `xcodebuild -version
    -sdk iphoneos SDKVersion` (it reaches a package only from an xcodebuild
    command line; Xcode's own Build would lose the Duo code), an xcconfig
    `SWIFT_ACTIVE_COMPILATION_CONDITIONS[sdk=iphoneos27.1*]` (the same reach,
    and every later SDK listed by name), `#if compiler(…)` (Xcode 27.0 and
    27.1 ship the same Swift, 6.4.0.34.1), requiring the 27.1 SDK (nothing
    would build until Xcode 27.2 is on the Mac mini, and the hosted
    runner's newest release is still 27.0). Watch-outs: `_version` is an
    underscored spelling (since Swift 5.8; unchanged through 6.4); a module
    without a version passes the gate with a warning — so a misread SDK
    fails loudly on 27.0 (the APIs are missing) rather than dropping the
    code on 27.1 — and the stubchecks build their stub SwiftUI with
    `-user-module-version` 8.0.84, or 8.0.85 for their 27.1 pass. A build
    proves it: `ci-build-app.sh` and `release-build.sh` fail when the SDK is
    27.1 or later and the built binary lacks `axisBehavior`
    (`ci_duo_linked`); release-build stops before the export, so such an
    archive never reaches App Store Connect.
  - **The Xcode:** every script (ci-lib.sh) builds with `XBIN_XCODE`, else
    the newest release Xcode under `/Applications` (newest iOS SDK, then
    version), whatever xcode-select names — so Xcode 27.2 unpacked beside
    27.0 is used from the next run on, by CI, `mac-remote.sh`,
    `release-build.sh`, with no edit; xcode-select stays the admin's, moved
    once the new Xcode has proven itself (`mac-setup.sh` now sets it only
    when it names no Xcode, and warns otherwise). A beta is known by its
    name only — the 27.1 beta has the release's `LicenseInfo.plist` type
    (GM), version keys and icon, so nothing inside tells — and is never the
    default; `release-build.sh` refuses one up front (`--allow-beta-xcode`
    for a build nobody uploads: App Store Connect refuses it anyway).
    `XBIN_DUO=1` and the `duo` job take the newest Xcode with the 27.1 SDK
    (`ci-pick-xcode.sh --sdk-min 27.1 --beta`): the default once it has it,
    until then the beta; a Duo simulator is made as a Duo whatever newer
    iPhones a runtime brings (`XBIN_SIM_TYPE`).
  - **On a Duo, screen by screen** (the iOS 27.1 simulator's Duo, closed —
    its outer display, which has the vertical bar; `XbinDuoBarTests`, with
    the 27.1 beta). Right already: Home (switcher, the agent's button, the
    search folded into a button at the bar's foot), a screen, a web tile and
    a native tile (switcher and Back, then ⋯ and the agent's button; the ⋯
    menus open from the bar), the terminal and an agent session without the
    keyboard, the switcher (its panel stops at the bar), Settings and Needs
    you (sheets with their own Done), the workspace agent's sheet (Close and
    the shield in the sheet's own vertical bar), an approval (its sheet and
    trusted bar stop at the bar). Fixed: (1) with the software keyboard up
    the vertical bar has room for three places (a terminal) or two (an agent
    session's composer): the system folded the panel's ⋯ *and the agent's
    button* into its overflow ⋯ — `preferVerticalBar(hold:)` now gives the
    agent's button the highest `visibilityPriority` (iOS 27.0 SDK) and the
    way back (Back, Home) a high one, so the switcher and the panel's own
    items fold first, then Back, never the agent's button; (2) a screen a native tile pushes onto the panel's
    stack (a collapsed split's detail, a nav's next screen, a window) had
    only the system's Back — no switcher, no agent's button: the renderer
    now applies the host's `XbinPushedChrome` to such screens, and the app
    gives them the switcher and the agent's button (on every iPhone, not
    only a Duo); (3) a screen's Edit and Done are glyphs on the vertical bar
    (Done's word filled its capsule; a larger text size would spill it, as
    Back's name did before D200's follow-up). Unverified: an open or
    book-posed Duo (no tool sets the pose — `xcrun simctl` of Xcode 27.1
    beta has no posture verb still; the panes, `ArrangementView` and the
    folded terminal stay built, not run) and a real device.
  - **Checked on every device before the merge** (2026-11-30: iPhone and
    iPad built with Xcode 27.0, iPhone, iPad and Duo built with Xcode 27.2,
    the iOS 27.0, 27.1 and 27.2 runtimes; `XbinDuoBarTests.test05`, every
    pushed screen on each). On a phone's top bar (2) took the title: Back,
    the switcher and the agent's button — with their counts — beside a
    screen's own ✎ and ⋯ left it no room, and the bar dropped it (the agent
    template's conversation and subagent lost their names and status; on
    master they show). So a pushed screen gets the agent's button everywhere
    (D233: always in view) and the switcher only where the bar has room —
    a Duo's vertical bar, a regular width; Back leads to the panel, which
    has it. A rev-1 `nav`'s next screen (NavView: its push takes the
    panel's bar too, a lone Back) gets the same, not in a sheet. The
    priorities act on every bar that runs out of room, not only a Duo's:
    on a phone a coding-agent session's bar (the switcher, Back, the
    session's model-and-mode button and its ⋯) had folded the agent's
    button into the system's overflow ⋯ (master: `XbinDuoBarTests.test03`
    red on an iPhone); now that ⋯ holds the session's two buttons and the
    agent's button stays (D233: always in view) — one tap more to the
    session's model, mode and End session (found reviewing, 2026-12-01).
    `pick-sim.sh` never picks or creates an iPhone Duo by its rule: Xcode
    27.2 brought the Duo a runtime of its own ("27.2", as the ordinary
    one) with an "iPhone Duo" in every user's set, and the rule took it for
    `build`/`run`/`snapshots` (as dev; CI's would too, once its user has one).
    And the agent's button's `.highest` priority is made once (a constant,
    not `ToolbarItemVisibilityPriority(higherThan: .high)` anew in each
    body) — harmless, and nothing a person sees depends on it: it was first
    blamed for a dead Allow on a Needs you row in the 27.2 build, which was
    the UI test's tap under the Needs you sheet's bar (below, *The iPhone's
    "Allow on a row did nothing"*).
  - **The suites green with Xcode 27.2, for the first TestFlight build made
    with it (2026-12-01; iPhone 18 Pro and iPad Pro 11" on the iOS 27.2
    runtime, the Duo on its own).** What was red, and why:
    - *An iPad's Needs you* (`XbinWorkspaceAgentRowsTests.test01`, red on
      the iPad built with 27.2, master too): not the SDK. The plan's row is
      the list's last, below the replacement, and the test went *up* to it;
      it found it only while the lazy list still held it, and whether it did
      depended on how far each drag flung the list (550 pt a drag on the
      iPad's sheet; one drag or three to the same row from run to run). Then
      `fuReveal` judged a row by the window, which holds an iPad sheet's
      rows outside the sheet's card: asking such a row whether it can be
      tapped fails the test. Both fixed in the test (down to the plan; the
      list's own frame). Allow on a row works on the iPad built with 27.2
      (the row gone at once). `XbinWorkspaceAgentSigninTests.test02` had the
      same window check (red on an iPad before, green after).
    - *A phone's agent list had no title* (`XbinAgentNativeTests.test01`,
      red since D233, master too): an app fault. Back with its word, the
      switcher, the screen's ✎ and ⋯, the tile's ⋯ and the agent's button
      left no room and the bar dropped "Agent". On a compact width the
      tile's ⋯ items (Reload, Open as web page, Sessions & tools, New
      session…) now go at the end of the tile's first screen's own ⋯, a
      section of their own, and the panel's bar leaves its ⋯ out
      (`XbinHostMenu` in XbinRenderer: only the root screen of the host's
      stack, only its first toolbar menu; a screen without one keeps the
      tile's ⋯). Rejected: the switcher off a phone's tile panels (every
      panel's first item), Back as a glyph alone (by the shots' widths,
      still too little room), `visibilityPriority(.low)` on the tile's ⋯
      (not tried: folded, it would be an overflow ⋯ of the same width).
    - *An iPad at the largest text size* (`StatesTests.test08`,
      `FollowupsTests.test06`): the grant sheet's form card left two or
      three lines between the trusted bar and the decision bar; the tests'
      drags started on the decision bar, or ran out of tries over a 4,000-
      character message. The grant sheets are a page there now
      (`GrantSheetSizing`, accessibility sizes only), and `wsScrollTo`
      drags inside the band, as `fuScrollTo` did.
    - *A closed Duo's forward swipe* (`ScreensTests.test01`): an app
      fault. The edge pans start only on the panel stack's area, and the
      right one at the screen's edge — on a Duo past the stack, over the
      vertical bar (the touch at x 464 of 466) — so forward never began.
      It may now begin to the right of the stack (`EdgePans.shouldBegin`)
      across a strip no wider than a vertical bar (100 pt; the Duo's is
      72); back is unchanged, and so is every device whose stack reaches the
      edge. First written for any strip, it let a swipe begun over an
      iPad's open agent column (D233: 40 % of the width beside the panels)
      move the panels behind it forward — found reviewing the branch,
      2026-12-01; `ScreensTests.test01b` holds it (red without the strip's
      limit).
    - *An iPad's terminal and wide page* (`E2ETests.test04`, `test06`,
      red on master too): tests. An iPad's software keyboard has a Tab key
      of its own, labelled as the key row's, and `app.buttons["Tab"]` took
      it; one XCUITest pinch on an iPad's large web view zooms 1.37×, a
      second 1.88× (the page has no cap there). And `test04`'s "no keyboard
      on screen" in a full run (green alone): `XbinDuoBarTests.test02` put
      the terminal's keyboard away with the iPad keyboard's own Hide key,
      which leaves the software keyboard minimized for the whole simulator
      — every later terminal and composer had the key row docked at the
      bottom, as with a hardware keyboard. It drags the terminal down now
      (D125), the app's own way.
    - *The iPhone's "Allow on a row did nothing"* (`RowsTests.test01`, 3
      of 3 on 2026-11-30 — a 27.2 build on an iOS 27.0 iPhone — and first
      put down to the priority made in each body, above): the test's tap,
      not the SDK and not the app. It came back on an iPhone built with
      Xcode 27.0, the priority made once, the simulator logging the tap at
      (283, 75): under the Needs you sheet's bar. Settled on 2026-12-01 by a
      probe (not kept in the suite) that placed a row's Allow by slow drags
      at each height of the sheet's top and tapped there, in 27.2 builds:
      on an iPhone 18 Pro the sheet's bar (y 62–131, the list's content
      blurred under it) takes every tap — nothing, or under Done the sheet
      closes — and from its edge down one tap on Allow allows; on an iPad
      the same at the card's bar (y 275–340); on a closed Duo the sheet's
      bar is its own vertical bar and minimizes, so all of a row the sheet
      shows takes the tap but its top 4 pt. XCUITest calls Allow hittable
      under the bar all the same (its hit test passes through the bar's
      empty places; the bar's frame it reports, y 78–184 on the iPhone, is
      not where taps stop either). Master's reveal stopped once Allow
      answered hittable — coming up from the plan, as it entered at the
      top, under the bar — and how far each drag flung the list decided
      whether it stopped there. With the priority made in each body again
      (a 27.2 build, the iOS 27.0 iPhone of the 3-of-3) test01 passed, one
      tap on an Allow in view allowed, and master's reveal, three times,
      left Allow mid-screen and allowed. So a person can't hit a dead
      Allow: what shows under the bar is the system's blur, as under any
      sheet's bar, and the part below it takes one tap. After another
      row's decision every row's buttons wait (D266: the order changed
      under the finger; 0.75–0.85 s from the tap there), then one tap
      decides (4 of 4 on an iPad and on a Duo). `fuReveal` now wants the
      row wholly below the sheet's bar (above a selection's bar at the
      foot), waits for a drag's fling to settle (`E2E.settled`) and takes a
      disarmed row in view as revealed (a disabled control has no
      activation point to ask), judged once: asked again after its loop, a
      row that had answered disarmed armed in that moment and answered not
      hittable (`RowsTests.test01` on the Duo's full run at d3cc29f8). The
      priority stays made once, harmless.
    - *Taps at an edge, in full runs only*: a plan's tick hittable with
      its middle on the decision bar's top edge (the tap hit the bar's
      padding; `wsScrollTo` now wants it wholly inside the sheet's band),
      and the review's "Show all" hittable under its floating bar, the
      swipes 40 pt short of the diff's end (a slow swipe more). And on a
      closed Duo `XCUIDevice`'s Home press left the app in front — no
      scene-phase change, so `OnboardingTests.test08`'s refresh never came
      (red on master too); `E2E.toBackground` opens Settings where Home
      did nothing. A run's first launch can have a tap taken by the
      notification permission's alert: XCUITest answers it and puts the tap
      at {-1, -1} (`ScreensTests.test01` first in a run on a Duo, "the
      screen's cards"); `E2E.openScreen` taps Home's row again while it is
      still in front.
    - *Signing in again after the device was removed* (`OnboardingTests.
      test08`, then `test09`, red in the iPad's full run of 2026-12-01;
      green in earlier ones): an app fault, on master too. Back in front
      the app's requests each got 401, and each that came after the device
      sign-in before it had failed asked for one of its own (the
      single-flight covers only a sign-in in progress): xbind's log has four
      refused challenges in a run that passed and five in 40 ms in this one.
      xbind counts each against the address's sign-in throttle (five
      failures: 30 s of 429, re-armed by every later failure), so the
      person's password, typed into "Sign in again" 7 s later, was refused
      as "too many attempts", and the next test's fresh sign-in after it.
      `WorkspaceAuth` now remembers a device the server said it doesn't
      know (404 on the challenge) and fails at once for it, with no request,
      until the record has another device id (`ClientAuthTests.
      aRemovedDeviceIsAskedOnce`: six requests, one challenge; red without
      it).
    - *Outdated tests*: the Mode row is one element to VoiceOver
      (`ApprovalRow` combines, D233) and carries the tag's identifier —
      `StatesTests.test05` read the row's label as the tag's (since D251,
      on every device). On a closed Duo: iOS 27 minimizes a sheet's bar
      as its list scrolls down (the system's own there), so Done comes back
      with a scroll the other way (`test07`); a sheet stops at the vertical
      bar (`test08`'s full width); a page kept aside starts where the panel
      ends, under the vertical bar (`ScreensTests.test01`); a panel kept
      aside keeps its Edit in the tree (`E2E.barItem`); dev's section opens
      under the fold (`SessionsTests.test02`); and the transcript came back
      from a review with the call's card at the window's top edge, where
      the tap was the status bar's scroll-to-top (`AgentReviewTests`).

- **D276 — The first-run flow: a username, Generate for the vault, a
  language model on a page of its own when the host brings none, the
  workspace agent as the last step, no skip (2026-12-01; the owner's
  request of that day; supersedes D237's form, its button pair, "Not now"
  and the dock opening by itself — D237's routes, its swap, its host
  preset and its states stand).** The owner: "Your name - change to
  username, prefill with admin, drop the 'your username is made from it',
  password - keep, vault - add generate button which adds a copy button.
  Connect a language model - let's add that to the onboarding flow when
  (only when) the service isn't started with env supplied LLM (hosted
  oferring will do that). 'not now' shouldn't be an option", and "Make
  sure using xbin as a website on mobile is somewhat reasonable at least
  through onbeoarding to app setup". `web/bx-first-run.js`,
  `web/first-run-words.js`, `workspace-template/shell/shell-first-run.js`,
  `bx-shell.js` (the card); docs/auth.md §Owner login mechanics,
  protocol/users.md §First run, llm.md, install.md, workspace-agent.md,
  compat.md; hack/first-run.test.mjs; harness pass firstrun (six states).
  - **Page 1, "Welcome to your workspace".** One field "Username",
    `admin` to start, selected (typing replaces it). It is the sign-in id;
    `POST /users` gets no name, so the account is called by its id (the
    server's default). The rule shows only while the value breaks it, and
    the client refuses exactly what the server refuses of a new account:
    the pattern, `owner` and — new here — `root` (`NewIDRefusal`). The
    label "A password" became "Password", beside "Username". The vault's
    two fields stay, with **Generate**: five groups of four letters from
    `a–z 2–9` without `i l o` (31, so 20 letters hold 20·log₂31 ≈ 99.1
    bits — the brief's "100 bits" needs a 32-letter alphabet, which this
    one can't be without a letter that reads two ways; uniform by
    dropping bytes ≥ 248), from `crypto.getRandomValues`, shown in clear
    text with **Copy** beside it (the Clipboard API; where it is refused,
    or the page isn't a secure context — a LAN address over http —
    `execCommand('copy')` on the selected field, and failing that the text
    stays selected and a line says to copy it from there). A line after
    Generate says to keep it and that it is typed after each restart; the
    "cannot be recovered" warning stays; editing by hand stays allowed;
    the vault's form stays marked not-a-sign-in. One button, "Create my
    account". The agent box and its two buttons are gone: page 1 says
    something of the agent only where the host or an admin decided it
    (host-on — now "…it is in the top bar once you are in", since nothing
    opens —, host-off, set). The token line and the "left" lines name the
    admin console's real places (user management → sign-in; vault).
  - **Page 2, "Connect a language model".** After page 1's steps (the
    account, the swap, the vault — the key is sealed under the vault, so
    the order matters), only when `GET /llm` says nothing is configured
    and `GET /llm/config` doesn't show the host holding the connector
    (`lockAll`, `*`, or `enabled` locked off): an `XBIN_LLM_CONFIG` file
    with an upstream — what the hosted offering will use, the owner's "env
    supplied LLM" — means it never shows (no new variable). Presets only
    for providers the connector is documented and tested with: **OpenAI**
    (docs/llm.md's example upstream) and **OpenRouter** (its cost and
    reasoning reports are read; the SDK's URL tests), then **Other** (a
    base URL, `https://api.example.com/v1` as the example, no key needed
    for a local server). The upstream is named after the preset, or the
    address's host (`api.deepseek.com` → `deepseek`, loopback/IP →
    `local`). **Connect**: `PUT /llm/upstreams/{name} {baseURL, key}`,
    then `GET /llm/v1/models` (its `upstream_errors` for this one); a
    refused key (401/403), an address that answers nothing, a non-list or
    an empty list is said in place — under the key or the address — and
    the upstream is taken out again (`DELETE`), so `configured` never
    reports a provider that failed and the nudges stay true. Then the
    default model, preselected (the preset's first listed choice, else
    the newest one chats with — no embeddings, speech, images or dated
    snapshots — else the list's first), and **Continue**: `POST
    …/test {model}` (one token: a router whose model list is open to all
    refuses a wrong key only here — back to the key, said there) and `PUT
    /llm/config {defaults: {model}}`. No skip. Vault modes: unsealed (the
    host's or page 1's) — nothing asked; unconfigured (page 1's setup
    failed) — page 2 asks the passphrase again first, the one typed or
    generated still in the fields, the failure said; sealed (a restart
    before page 2 was done) — one field to unlock it first; plaintext
    (`--insecure-vault`) — the key is stored in the clear (0600, as every
    secret there) and the key's line says so. No new server surface.
  - **Owed, in the browser only.** From the swap on, `localStorage
    xbin-first-run-model = <id>` until a default model is set: the
    shell's hook mounts the sheet for that account (whoami kind user, the
    same id, not read-only), which reads what is set — a default model in
    force or the setting not this account's ends it; a provider in with no
    default resumes at the model's choice. localStorage, not
    sessionStorage: a closed tab is still owed. It is no gate of xbind's:
    an existing workspace never has the mark, and without it today's
    nudges (the setup steps, the admin alert) are what remain.
  - **Last: the agent, then the workspace.** `PUT /delegate/workspace`
    as D237 decided it (never switched: on, for me; on with nobody: me;
    the host's file: as it says; an admin's: left), read again as the
    account at the end. Then `location.replace('/')` — the dock no longer
    opens: the welcome tile leads and shows where the agent is (its
    rewrite, with a tile→shell `xbin:open-agent`, is a change of its
    own). The sheet always writes `xbin-first-run = done`, so a D237
    hook opens nothing either.
  - **"Not now" and the card.** No skip. A browser that carries the old
    `xbin-first-run-skipped` gets the sheet again (today's hook ignores
    it; the sheet removes it); a D237 hook still reads it — fine, it keeps
    that shell's old path. The shell's "Secure this workspace" card is
    gone: besides "Not now" it showed only to `--no-auth` with no
    accounts (where its advice — make an account, turn token sign-in off
    — was wrong), a root shell framed by another page, and a shell newer
    than its xbind; install.md taught that manual path and now teaches
    the sheet.
  - **Phones.** At ≤ 520 px the sheet is the whole visible area — sized
    to the visual viewport, so a keyboard shrinks it rather than covering
    it — with the page's button row pinned at its bottom; fields, pickers
    and buttons are 16 px (iOS zooms into a smaller field) and 44 px tall
    there and on coarse pointers; the passphrase gets the whole width,
    Copy and Generate under it. Its CSS moved under `:root` so the
    page's `.bx input`/`.bx button` (0,1,1) can't undo it. And on to the
    app: on a phone the add-a-device panel's QR code can't be scanned by
    the phone showing it, and its `xbin://enroll` link was a read-only
    field — on a coarse pointer the panel (`/vendor/bx-pair.js`, the
    shell's `bx-devices.js` for a classic code) now shows **Open the xbin
    app on this phone**, a link the app handles (its `xbin` scheme), one
    tap from the workspace to the app signed in.
  - **Compatibility.** Same element, no attributes, the same events
    (`bx-first-run-made {user, agent, left}`); a D237 hook mounts it in
    the bootstrap state and gets both pages, only a reload during page 2
    isn't brought back (harness state E: v0.3.89's shell and root page on
    this xbind). The new hook keeps listening for an old sheet's
    `bx-first-run-skip` (a downgrade).
  - **Rejected:** a server-side "model owed" state (a gate an existing
    workspace could trip on); keeping the failed upstream for the next try
    (`configured` would lie to the nudges); testing the key at Connect
    with the preselected model before the person chose (a provider whose
    preselected model their key can't reach would fail a good key); a
    copy-only display instead of filling the fields (the owner: the
    fields, and a Copy beside); more presets (DeepSeek, Gemini…: named in
    the effort table, but not tested end to end through this flow — Other
    takes them).
  - **Open:** the iOS app's own first run (still D237's "not built");
    `/xbin/llm` keeps its own form (no presets there).

- **D277 — A new workspace's first screen: Tiled, the welcome tile alone,
  declared by the root page (2026-12-01; the owner: "First screen - right
  now we show 4 tiles in grid mode. Let's - start in tiled mode, welcome
  tile only").** `workspace-template/root/index.html` seeds `apps/welcome`
  alone and says `<bx-shell seed-mode="tiled">`; `_ensureScreen`
  (bx-shell.js) gives the seeded Home that mode (through `layoutFields`,
  so only a mode modes.js knows; the seeds keep their two-per-row places,
  so switching the screen to Canvas shows them on the grid). The
  attribute, not the shell, says it: the shell and the root page are
  separate scaffold units of possibly different ages, and a root page
  without it — every one before — must seed exactly as before (Canvas,
  two per row). A workspace default screen (D37) still wins, with its own
  mode. The Tile Manager, API docs and admin console stay in the sidebar
  and in Open tile. On a phone a Tiled screen is one tile with its
  switcher strip — which showed the first tile whenever a window that is
  no tile came to the front: a tile's own terminal window (`pop:N` in
  zorder's terms), so the `>_` button or a link to a session (the agent's
  "Sign in…", "Open") on any other tile hid the very window it opened.
  Found by agentSigninWait at 430 px once the first screen was Tiled;
  `tiling.js phoneTile` keeps the tile shown last until a tile comes to the
  front (hack/tiling.test.mjs; the tiled pass opens a tile's window on a
  phone). Rejected: seeding a workspace default screen at `xbind
  init` (server state written for every workspace, which an admin would
  meet as "workspace default" in the share menu); hard-coding Tiled in
  the shell (an old root page's four seeds would be squeezed into one
  Tiled screen). The harness's seeded workspace keeps the old Home for its
  passes through a workspace default screen of the same four tiles
  (seed.sh), and the journeys open the Tile Manager from the sidebar (one
  counted click); firstrun.js asserts the new screen on fresh `xbind
  init`s, and the old root page's in state E.

- **D278 — The welcome tile teaches with the workspace's one animation: a
  tour that plays once and stops, stepped and replayed by the person, and
  pictures that move only under the pointer; a tile may ask the shell to
  open the person's workspace agent, `xbin:open-agent` (2026-12-01;
  docs/design.md §The rules, docs/protocol.md §Tile ↔ shell messaging,
  workspace-template/apps/welcome/).** The owner (2026-12-01): a new
  workspace starts Tiled with the welcome tile alone (another branch), and
  the tile's main page becomes "a nice slideshow/animation of how to use
  the workspace, hinting the user at main controls", the area boxes each
  with "a small mini animation (more abstract) … only animating on-hover",
  and the phone's web reasonable through onboarding.
  - **The licence, and its limits.** design.md rule 8 (no illustrations)
    and rule 10 (motion confirms a change and stops; nothing loops) forbid
    this in a tile. They are amended for the welcome tile alone, and say
    no other tile takes it as licence. The tour plays once, by itself,
    when 55 % of its stage is in view; it holds when that falls under 25 %
    or the tab is hidden (a frame on another screen reports no
    intersection) and goes on when back. The hold is its own state, apart
    from the person's Pause: the button keeps saying Pause while it holds,
    and a Pause pressed then pauses it (sharing the state flipped the
    button to Play out of sight, and the next press resumed a tour nobody
    could see). It never loops. Play / Pause / Replay, twelve step markers
    (`aria-current="step"`, "Step 2: Ask for an outcome"; on a phone two
    rows of six beside the glyph, each at least 24 px), the arrow keys,
    Home and End. Every scene ends on a still that shows the control it
    teaches (a plan's review, not its aftermath; the tab's Layout lines
    and Open tile ▸, not only the result), so the markers are a slideshow;
    under reduced motion that slideshow is all there is — no autoplay, no
    Play, Next step, nothing moving. The pictures on the notes are still
    glyphs; they play once on hover or keyboard focus, and once as a note
    opens (a tap, on touch); never under reduced motion. No field colour:
    the old "start here" note's cobalt broke rule 9 and is now a plate
    with its caps bar; no gradient, glow or blur. A sandboxed tile has no
    storage, so "once" is per load, and only while the stage is in view.
  - **Abstract, but true to the controls.** The stage is blocks and lines
    in the tokens (intro-stage.js), with real glyphs (`bx-icons.js`) and
    the real words of what it teaches; what it doesn't teach is a block.
    Every drawn label is the shell's or xbin's own and in its order: the
    tile menu (menus.js; with the agent active, "Ask my agent about this
    tile" after "Open full page", shell-agent.js), the screen tab's menu
    (shell-tabs.js, modes.js), the background's and Open tile ▸ (menus.js),
    the dock and the agent's page ("Workspace agent", "Waiting for you"
    and its count, the chip's count, "Ask for an outcome…", ws/words.js),
    a plan's review (bx-agent-changes.js: "xbin" "plan", "Your agent
    proposes 2 changes", each line's tick, xbind's sentence and kind tag,
    Before / After, "Needs line 1 — checked again once that exists",
    Mode, Coding agent, What it will be told, "2 of 2 ticked", Reject all,
    Ask for changes…, Apply 2 changes…; then "All 2 changes applied",
    applied, and "Applied. This closes by itself — …";
    agent-plan-words.js, agent-chrome-words.js, agent-decide-words.js),
    xbind's sentences ("Create the tile apps/new-users from the template
    Starter (starter) — yours", "Start a tile agent in apps/new-users —
    Claude Code, in its mode "auto", which acts without asking", "Bind
    apps/wbr-bot's crm to apps/new-users"; plan.go, planstart.go,
    changeset.go), and the cards ("Waiting for your approval ↑ open it",
    "2 of 2 changes applied" with each line and its outcome, Open;
    "starting" → "working 0:42" → "finished", Open). On a small stage a
    long menu drops lines, and a review drops parts of its lines level by
    level until both its views fit (the agent's quoted reasons first, the
    binding lines' Before / After last) — never reordering them. The
    harness pass `welcome` checks the drawn menus against `tileMenuItems`,
    `canvasMenuItems`, `MODE_INFO` and the literals, and the review and
    the cards word for word against the chrome's own functions run on the
    same plan and against xbind's format strings: a renamed control fails
    it. The invented pages are the example tiles' own (what a tile agent
    might build): a few words — "New users", Dashboard and Configure, "Per
    week, by owner", the owners' names, "Not connected. Add the CRM in
    Configure.", CRM address, API key, Connect, Connected, Total, "Updated
    just now"; "Weekly review", "Mondays 09:00", the slots crm and slack,
    "not bound" / "bound", Send now, "Sent to #weekly-review", "Next run
    Monday 09:00" — and blocks and lines otherwise.
  - **The scenes, and where they depart from the brief** (as reworked
    after the owner's reviews of 2026-12-05, below). (1) an empty screen —
    top bar, sidebar (slack-bridge already the person's own, under
    *mine*), dotted background, no tile, nothing named — then the pointer
    fades in and the chip opens the dock (Ctrl+J / ⌘J); (2) an outcome
    typed into "Ask for an outcome…": a tile that connects to the CRM and
    charts weekly new users per owner; (3) one plan, your review: the
    agent says it proposes one plan, its card's marker "Waiting for your
    approval ↑ open it" (the chip and the dock's header count 1) opens
    xbin's review over everything, its two lines ticked — create
    apps/new-users from Starter, start its tile agent with the brief —
    Apply, the results in place, and it closes itself after 1.8 s; the
    card lists both lines applied, and the new tile opens on the Tiled
    screen by itself, alone, as its row appears under *mine* (a phone:
    in front, under the agent's page); (4) the tile takes shape: its tile agent's card says
    what it is doing ("Laying out the page", then "Needs the CRM's address
    and API key: the tile's Configure tab") while the page builds itself
    in the order its code would — the heading, its Dashboard and Configure
    tabs, three stat cards still "—", the chart's frame (gridlines,
    baseline, six week ticks), the legend, the owners' table and rows, and
    "Not connected. Add the CRM in Configure." where the bars would be:
    all layout, no data; (5) connect it: half-way, the person opens the
    tile's own Configure tab, types the CRM's address and the key (dots
    only, never characters), Connect, "Connected"; back on Dashboard the
    bars grow from the baseline, the values replace "—", the meters fill
    — 23 of the page's 25 parts are in place; (6) only now **Open** on the
    card shows the tile agent's session in the tile's window, its steps
    arriving while the last parts land (the table's total, "Updated just
    now") and the card turns finished; its ✕ closes it; (7) ask for the
    next one: wbr-bot, a weekly business review PDF to Slack every Monday
    from new-users' numbers through slack-bridge — typed faster, the
    viewer knows the flow — and a plan of four lines, all ticked: create
    apps/wbr-bot, start its tile agent, and bind its crm slot to
    apps/new-users and its slack slot to apps/slack-bridge ahead of the
    slots, lines that wait; Apply 4 changes…, "All 2 changes applied" and
    the two that wait, closed by itself; wbr-bot opens beside new-users
    by Tiled's rule (shell/tiling.js `insert`: the focused tile's space
    split along its longer side, the new tile second — with the dock open
    the pane is taller than wide at every stage width, so it lands
    under); (8) tiles use each other: wbr-bot's page pops in, its slot
    rows "not bound"; its tile agent says it declared the slots, and xbin
    applies the two waiting bindings by itself, one after the other — the
    rows turn bound with the provider beside, the plan's card turns those
    lines from waiting to applied (the dock stays open for it); (9) on a
    schedule: the chip closes the dock, Send now — a pulse travels from
    new-users' chart into the crm row (pulled), the PDF fills in, a pulse
    leaves the slack row for slack-bridge's row in the sidebar, which
    lights (pushed: that tile isn't open), then "Sent to #weekly-review"
    and "Next run Monday 09:00" (the tile's own cron job; no approval);
    (10) right-click (or ⋯) a tile: its menu; (11) the layout from the
    **screen tab's** menu, not the background's: on a Tiled screen the
    background is the 8 px gutter between tiles, and the tab is how a
    person reaches Layout there; (12) on the Canvas that left (two cards),
    the background's menu, Open tile ▸ (by name: …, slack-bridge,
    wbr-bot "open", welcome), a tile opened where the background was
    clicked. End frame: the workspace at rest, Replay, and "Open my
    workspace agent" with the other ways in beside it. About 85 s on a
    desk and on a phone.
  - **The second example, and the approval flow as a workspace has it
    (the owner, 2026-12-05).** "Add an example where a second tile is
    built, wbr-bot … binds to crm and to a preexisting slack-bridge tile.
    Make sure the approval flow is accurate like in real workspace (ie
    ideally workspace agent handles binding, user approves)"; then "design
    with the least manual user interaction principle". So: work that
    creates or binds is ONE plan (ws_prompt.go, `plan_propose`): the old
    tour's single "Create the tile" sheet and the brief card's "Review
    and start…" were the chain of single approvals the agent is told not
    to use, and are gone with their code. The review is xbin's dialog over
    the workspace, never inside the dock (a phone's is the whole screen);
    lines without a warning or an admin's rights start ticked (`planTicks`)
    — bindings between a person's own tiles are such lines — and the
    person presses only Apply. A plan's binding of a slot its new tile has
    not declared yet is a line that waits, applied by xbin once the tile
    declares the slot (built on another branch, the slot-wait one); a tile a plan
    creates opens on the screen by itself after Apply, and a binding line
    carries a quiet Change… (the product's provider pick) — both being
    built. The words of the waiting lines and Change… sit in one marked
    block of intro-stage.js (`WAITING`) and their check is a named SKIP
    until those changes are merged here. A pulse is drawn on a layer of
    its own over the stage (transform and opacity only) and moves nothing
    else; a row lights by an overlay's opacity under its words. Two tiles
    on one screen: each page hides parts when its tile is small — the
    first keeps its heading and chart, the second its schedule, slots and
    Send now, and its PDF where it has room (container queries on the
    tile's body).
  - **The owner's review (2026-12-05), and the motion rules it set.** The
    first version opened on a drawing of the welcome tile itself with
    callouts outlining the parts of the screen ("a bit jank at the
    start", and the tile nested in itself), opened the new tile's session
    as soon as it started, had the new tile share the screen with the
    welcome tile, and built only a bar chart — which isn't how code grows
    a page. Now the welcome tile is never drawn on the stage (its name
    stays in the sidebar), the tile agent is shown only once nine tenths
    of the page is in place, and the page grows part by part, with the
    step that connects it in the middle. The rules, checked from inside
    the page every animation frame by the harness pass: nothing the tour
    does moves or resizes anything outside what animates — the stage, the
    caption block (as tall as the tallest caption at that width), the
    step markers and the buttons (Play / Pause / Replay as wide as the
    longest word; Next step hidden, not removed) keep their boxes from the
    first frame to the end frame, played or stepped; inside the new tile
    every part has its final box from the start and pops in place
    (opacity and a scale from .92, 200 ms, ease-out, staggered; bars grow
    with `scaleY` from the baseline), and the Configure pane takes the
    dashboard's box; only `transform` and `opacity` animate, no bounce, no
    blur. The tour shows once the theme's faces are loaded and starts only
    after that first frame is painted; the pointer fades in and never
    jumps while shown. A small card's drawing drops the legend and the
    owners' table and stacks the Configure fields; the phone closes the
    agent's page to show the tile (in front once the plan made it), and
    opens the agent's page again to press Open. Where the key is kept is left unsaid:
    docs/sdk.md has a tile's settings page post a key to its own backend,
    which keeps it in the tile's vault, but the tour's tile is anyone's
    to build.
  - **A phone's own drawing.** On a phone — a touch screen no wider than
    820 px (the shell is then its phone layout), or a tile under 520 px on a
    touch or phone-width screen (the app's page) — the stage draws the
    shell's phone layout — the tab row,
    one tile at a time and its switcher, the dock as the page, menus as
    bottom sheets, the sidebar as a drawer, a touch marker for the pointer
    — and the captions say tap, press and hold, ⋯. Scenes 11 and 12 there
    teach the sidebar drawer (another tile opened) and then the tile
    switcher instead, which needs the tiles: the tab's Layout menu has
    no long-press on iOS, and a phone shows one tile at a time whatever
    the layout. A narrow tile on a desktop (a Canvas card of
    576 × 384) keeps the desktop's drawing, its sidebar folded to its rail,
    because the controls it teaches are the desktop's; choosing by the
    tile's width alone drew a phone in a desktop's card, with phone words,
    too tall to start. A desktop drawing scaled down was rejected: its
    12 px labels would be 5 px.
  - **`xbin:open-agent`.** The smallest message: no payload; the shell
    does what the chip does (the dock, its set-up state for an admin
    before setup, nothing without a chip) and only opens — about nothing:
    the chip offers the tile in front as the next message's subject ("About
    welcome"), and from the welcome tile that would invite the agent to
    read "make a tile that charts the CRM" as a change to the welcome tile;
    a tile that asks for the dock is never made its subject. It carries no text — a tile must not put words in
    the person's mouth — and grants nothing. Gated: `<bx-frame>` passes it
    on (as `bx-open-agent`) only while the page holds a click's or key's
    activation (`navigator.userActivation`, which reaches the embedder) and
    the frame has the focus, at most once a second — so a page can't open
    the dock by itself, after the person moved elsewhere, or in a loop; a
    tile can still open it on any click in itself, which is the person's
    act in that tile. No answer: "opened" would tell any tile whether its
    viewer has an agent, and "understood" helps only a new welcome tile
    under an old shell, which the words beside the button cover (the chip,
    Ctrl+J; the app's own button). Outside a frame (the app, a bare tab)
    the button isn't offered at all.
  - **The phone's dock, fixed on the way.** On a narrow screen the dock
    was `position: absolute; inset: 0` against the page: it covered the
    top bar, and the full dock has no ×, so the chip that closes it was
    hidden — the welcome tile's button would have stranded a phone.
    `.body.mobile` is now its containing block: the dock fills the space
    under the top bar and the screen tabs, and the agent's button closes
    it (shell-css.js, one rule).
  - **Rejected:** a video or GIF (an asset that isn't theme-aware, can't be
    stepped, has no reduced-motion form and dates with every chrome
    change); one SVG scaled to the tile (unreadable at 360 px); copying the
    shell's own elements into the stage (a pixel copy dates, and the
    shell's elements are chrome, not a tile's to run); a tile-side helper
    `xbin.openAgent()` (one message, one page using it: not yet).
  - **Open:** in the xbin app the tour shows the browser's controls (the
    app has its own; the page says the tour shows the workspace in a
    browser only by the end frame's words); the Tiled first screen and its
    seed are the other branch's.

- **D279 — A plan binds a slot its tile is still to declare: one review for
  a tile that uses other tiles; a binding its person can apply themselves
  waits, an admin's own included (2026-12-05; the owner: "let's allow plans
  to pre-approve actions like future binding, such that the user only needs
  to review one plan, and additional binding approval is only needed when
  the agent wants to do something not preapproved", and then: "Review
  should default have bindings preselected, such that user only needs to
  click accept … generally design with the 'least manual user interaction'
  principle").** internal/broker plan_slotwait.go (previewSlotWait,
  slotWaitStateIn), plan.go (waitsOn, the provide wait's admin rule,
  mayApplyAdmin), netfn.go; internal/delegation (PlanWait.On, Awaited);
  internal/server planwait.go, changeset.go, plan.go; web/agent-result-words.js
  (waitWhat), agent-plan-words.js (planTicks, waitingWords) and their Swift
  ports; the agent template's backend ws_tools_plan.go, ws_plan_slots.go,
  ws_prompt.go; sdk ChangeSetWait.
  - **The rule.** D243's provide wait had a mirror xbind refused: "make a
    bot that reads tile A and posts through tile B" bound the bot's slots
    before its coding agent had declared them, which was blocked ("does not
    request an interface slot"), so the person reviewed a second plan once
    the bot existed. A `binding.set {component, slot, provider}` is now a
    **slot wait** (`wait.on: "slot"`) when: one provider, no route, not a
    remove; `component` is a tile an earlier line creates or one that
    exists, and an earlier line starts a tile agent in it; its manifest
    (the template's for a planned tile) declares no interface slot and no
    `exposes` entry of that name; the provider is a tile (existing or
    planned) with exactly one http provide, not by instance; and its person
    can apply it themselves (below). It is pinned (`pin`, the wait hashed)
    to the provider's one http provide as described — `service` (maybe
    "") and `role` (defaulted as `provideRole`) — and ready when the tile
    declares an http slot of that name, of no service or the pinned one
    (`multi` is fine). Held, with xbind's words, for an `exposes` entry of
    that name, a slot of another kind, another service, or a provider whose
    http provides changed (count, service, role, instances); pending while
    the name is absent; gone with either tile, or either made again. Every
    other rule of a waiting line holds unchanged: the stop and pause rules,
    the tiles' identities and owners, `Was`, the agent refusals, warnings
    the person did not see, at most once, 24 hours, cancel and lapse, the
    bind re-read under the registry's lock (`WithBindWait`), the role
    recorded in `bindingCaps`, an early declaration judged at once.
  - **Why exactly one http provide.** The slot is not declared, so nothing
    says which of a provider's services it wants: with one there is nothing
    to choose and nothing to pin but that one; with several the person
    would approve a guess. "Propose it again, in a plan of its own, once
    apps/bot declares crm" — a binding of a declared slot is judged as
    ever. Kinds other than http (net, stream) are not bound ahead: they
    route traffic or open ports, and the plan kinds already bind only http
    slots.
  - **Why the role is pinned and capped.** What the person reads is "can
    call apps/crm as reader" — the role the provider grants now. A provider
    that widens its role before Apply makes the line stale; one that widens
    it after the bind gets no more through this binding (`cappedRole`,
    D243's mechanism): the approval was for that role, not for whatever
    the provider declares later.
  - **Who it waits for (amended the same day, for both kinds).** D243 let
    only a personal binding wait: an admin's approval, given with a recent
    sign-in, was to apply now or not at all. But a tile an admin makes by
    hand is the workspace's (resolveCreateOwner), so for the usual solo
    admin a binding from their agent-made tile to such a tile is an admin's
    line, and could never be approved ahead — the second review again. A
    line now waits when its person can apply it themselves: personal, or
    an admin's line of a workspace admin or an org admin (`mayApplyAdmin`,
    the test that already decides "not approvable by you"; an org admin's
    allowance is the handler's to judge when it binds). It is `admin` and
    waiting, approved with the plan's step-up at Apply like any admin line,
    and says "it is applied as you, with an admin's rights, only if you
    still have them then". The approval is safe to give ahead because it is
    pinned to one exact binding — nothing but that binding can come of it
    — and the approver's rights are read again when it applies: someone no
    longer an admin gets nothing bound ("you no longer have the rights this
    line was approved with"). A line approved as personal that comes to
    need an admin's rights still ends (no sign-in vouched for those). Never
    a wait: the LLM connector or a named set (a workspace admin's, spending
    quota or reaching the network — bound on a slot that is there), a
    person who would need someone else ("…only a binding you can apply
    yourself may wait for a tile to be built. Propose it again, in a plan
    of its own, once …"; never offered to Ask an admin), and any line of a
    request to the admins, which applies now or not at all.
  - **Why a two-ended wait doesn't wait.** A slot not declared bound to a
    tile that provides nothing yet would pin nothing on either side: the
    approval would be for whatever two coding agents write. A line waits
    for one tile; the other end must stand when it is described.
  - **The review starts with bindings ticked** (C). An admin's
    `binding.set` / `binding.remove` without a warning starts ticked on the
    person's own plan, as any line: it keeps its `admin` tag and "An admin
    change — applied as you", and Apply still asks the recent sign-in, which
    is the consent. A binding is what the plan is for and its line says all
    of it; every other admin kind (a grant, an org's share, a limit, a
    person's access, a builtin's update) and every warned line still start
    unticked — the least manual interaction where the line is plain, a tick
    of one's own where it isn't. (The owner, asked the same day whether an
    admin's binding lines should start ticked and be approved ahead:
    "binding lines start ticked".)
  - **The workspace agent.** Its tool and prompt say: a slot a tile's agent
    is still to add goes in the same plan after that `agent.start`; it waits
    and xbin applies it; a second plan only for what the tile turned out to
    need beyond that. For a tile it has built that must call another tile,
    an http interface slot bound in the same plan — the binding is the call
    grant; `grant.add` is for a target that provides no interface, an
    admin's line of a later plan (a grant names no tile the plan only
    creates). Filing a plan, the backend first asks xbind's dry run which
    lines are slot waits and appends, before xbin's standing lines (D270,
    still recognised at the brief's end), one paragraph of its own to the
    brief of the start in that tile: `Add to "interfaces" in this tile's
    xbin.json, exactly so and keeping what is there: "crm": {"kind":
    "http"} — these are the slots your person's plan binds. xbin binds each one they approved by itself
    once the manifest declares it exactly so; until a slot is bound, calls
    through it fail: show that on the page instead of crashing.` It names
    no provider and no service, so it stays true whatever the person ticks
    on the review (an http slot of no service is what every slot wait
    accepts); what each slot is for is the agent's own text. A dry run
    that blocks a line files nothing and answers as a dry run does (every
    filing is described first now, not only one with a slot wait: a plan
    with a dead line in front of the person was the 2026-11-17 run's
    complaint). The prompt sat 7 bytes under its 16 KiB budget: the new
    line ("A tile you build that calls other tiles gets an http slot bound
    to each, in the same plan (no grant.add).") cost the tool bullet's
    "a line that waits for the tile agent's provide" and the hook-up's
    example (the tool's own description and the waited update say both);
    plan_propose's description stays under its 1100 bytes with the rest of
    the rule in its `kind` parameter.
  - **Left out:** binding a slot ahead to several providers (`providers`,
    `multi`), or with a route; a slot of another kind; letting the person
    change a binding line's provider on the review, and opening the tiles a
    plan created after Apply (a follow-up); a slot wait on an admin's copy
    of a request; no new route, kind or body for `POST /bindings`.
- **D280 — The person's pick of a binding's provider on the review: a plan's
  binding of one provider tile can be changed before Apply, and the agent is
  told what was approved instead (2026-12-05; the owner: "Review should
  default have bindings preselected, such that user only needs to click
  accept. User should be able to untick/change proposed/preapproved
  bindings, such that the agent can see what other binding user approved
  when that happens, but generally design with the 'least manual user
  interaction' principle").** internal/server planpick.go (…/choices,
  …/describe, planPicks, pickPin), changeset.go (approve's picks, the
  rewritten item, the log rows), plan.go (planLines: a line described in
  its plan's own context; setFor), planwait.go; internal/broker
  plan_pick.go (PickSlot, PickProviders); internal/delegation
  (ChangeItem.Picked, Proposed; Call.Picked, Proposed); web/
  bx-agent-changes.js, agent-plan-words.js (PICK, pickable, pickedLine),
  agent-chrome-store.js, agent-chrome-words.js (did); the agent template's
  ws_tools_plan.go and ws/words.js; sdk ChangeSetItem; the app's
  DelegationPlanWords.swift and AgentChangeSet.swift.
  - **The rule.** On the review of the person's own plan, a `binding.set`
    line that binds one provider tile to an http slot (declared, or a slot
    wait) carries a quiet `Change…` at the end of its After row: the tiles
    the slot could take instead, the proposed one marked. Picking one
    replaces the line with xbind's description of that binding ("Changed by
    you — your agent proposed apps/crm", with `Use the proposed one`) and
    re-arms Apply; the tick stays, except that a picked line with a warning
    is unticked (the standing rule) and one xbind blocks can't be ticked.
    The pick goes with Apply (`picks: {"<n>": {provider, pin}}`); the line
    is applied — or starts waiting — as picked, under every rule a line of
    its kind has, and the item is rewritten once (`args` as applied,
    `proposed` the agent's, `picked`). The agent's update says, for that
    line, what was applied and what it proposed, and to tell the tile agent
    what its slot is bound to now; the plan's card says "changed by your
    person".
  - **Why a pick and not "Ask for changes…".** D269's words go back to the
    agent, which files a new plan, which the person reviews again: two
    rounds for "bind it to the other CRM". A binding's provider is one
    choice among tiles xbind can list and describe itself; making it on the
    review is one click more than accepting, and the agent learns it as a
    fact of what was applied, not as a request to act on. Anything else —
    another slot, another tile created, another brief — stays words.
  - **Why the candidates are what the conversation could name.** A pick is
    the person's, but the plan is the conversation's: what it binds is
    reached by the consumer's code and by a tile agent the same plan
    starts, under that conversation. So a candidate passes the test every
    tile a line names passes (the person reads it, it is inside the
    conversation's scope, its orgs' agent rules let the agent in) — a pick
    is no way past the scope a person gave a conversation — and is not the
    consumer, and provides http the slot takes (its service; for a slot of
    none or one still to be declared, at least one http provide). While the
    conversation is over, nothing is offered (409): its scope can't be read.
    Each candidate is described as the line would be (admin, waits,
    blocked with xbind's words); existing tiles only, the proposed one
    first.
  - **Why the pin.** The review draws xbind's description of the picked
    binding; Apply must apply that and nothing else. `…/describe` answers a
    hash of everything the line shows; at Apply xbind describes it again
    and refuses the whole Apply (`409 {changed: [n]}`, nothing applied) if
    it differs, is blocked, isn't the person's to apply, or the tile is no
    longer a candidate — as every "what the review showed changed" refusal.
    After the rewrite the ordinary stale check holds the line to the same
    description up to the moment it applies.
  - **The person's own session only.** `…/choices` and `…/describe` are
    never the agent's, its conversation's or its page's (403): the agent
    never learns the candidates, only what was applied (`picked`,
    `proposed`), in the reduced view of an admin's line too. The two reads
    are limited as dry runs are (10 at once a set, one more every 6 s).
  - **Left out:** a picker in the app (it shows and applies a plan as
    proposed; a picked line reads "changed on the web", and the plan sheet
    says a binding can be changed there); picks on an admin's copy of a
    request (`from`: 400 — a request is applied as asked or not at all);
    changing a slot's name, a route, the LLM connector, a named set, several
    providers, `binding.remove`; a planned tile (one an earlier line
    creates) as a candidate other than the proposed one.
- **D281 — A tile a plan created opens on the person's screen as the review
  closes (2026-12-05; the owner's "generally design with the 'least manual
  user interaction' principle", for the review of D279/D280).** web/
  bx-agent-changes.js (the tiles an Apply made here: agent-plan-words.js
  createdTiles, carried on bx-agent-done), bx-agent-dock.js
  (bx-agent-created {tiles}; a "Create the tile" allowed on its sheet,
  watched until its request is used); workspace-template/shell/
  shell-agent.js (openCreated).
  - **The rule.** When the person applies, in the workspace's shell, a plan
    (or allows a single "Create the tile") and it creates tiles, the shell
    opens each on the screen in view, as a click on its sidebar row would —
    Tiled places it beside the tile in focus (tiling.js), on a phone it is
    the tile in front — once the review has closed; the dock stays as it
    is. Only for an Apply made in that page and only the tiles that Apply
    created; never a line xbind applies later by itself, a set applied
    elsewhere and merely opened here, a tile already on the screen, or the
    standalone `/xbin/agent` (it has no screen).
  - **Why.** After Apply the person's next step was always the same: find
    the new tile in the sidebar and click it. The plan already named the
    tile and the person had just approved making it; the click added
    nothing but a search. The review closing is the moment: the results
    have been seen (a failure keeps the review open, and the tile then
    opens when the person closes it).
  - **Why shell-side, and only the person's own Apply.** The trusted chrome
    knows the outcome (xbind's `out.path` of the applied `tile.create`
    lines, or that a single creation's request was used), but what is on
    the screen and how a tile opens is the shell's — its layouts, its
    screens, an org screen in view mode opening on the person's own. So the
    dock says which tiles with one composed event (`bx-agent-created
    {tiles}`) and the shell opens them with its own open-tile path; a shell
    from before it doesn't listen and nothing breaks (scaffold units are
    additive). Opening is tied to the click that applied, in that page: a
    line that waits and is applied later, an Apply from the app or another
    tab, would move tiles under a person who is doing something else. A
    single creation is made by the agent's call under its ticket, a moment
    after the person's Allow: the dock watches that request until xbind
    says it was used (at most its 15 minutes), and the shell reads its
    components again until the tile is listed (15 s).
  - **Left out:** opening a tile a tile agent's own work creates; focusing
    the new tile's window or its tile agent's session; closing the dock on
    a phone (the person closes it with the agent's button, as ever).
- **D282 — A finished answer task settles itself done
  (2026-12-06).** builtin-templates/agent/_backend/project_settle.go
  (settleAuto, in settleCheck), project_starter.go (starterWikiText).
  - **The rule.** A task that delivers an answer (`deliver: answer`), whose
    turn ended with a non-empty answer, nothing pending (no dream round,
    refs, wiki step), not waiting, blocked or failed, settles itself `done`
    (by `platform`, one line of what it delivered) whoever its
    creator is (a coordinator has no settle action; it is told by the
    settle update). Pull-request tasks, questions, blocks and failures are
    untouched; a PR task that pushed nothing still goes to a person or
    coordinator. `POST /runs/{id}/task/settle` still moves
    it anywhere.
  - **Why.** `done` had one writer per person or coordinator; the starter
    asked a coordinator that has no settle action to settle task #1, so it
    sat in Needs you with nothing for a person to answer. Auto-done over
    coordinator-confirmed: the starter message can't depend on an action the
    coordinator may not have; a person can still reopen it.
- **D283 — What a project sends to its scm provider never names a task by
  its number (2026-12-06).** builtin-templates/agent/_backend/project_pr.go
  (prTitle, prBody, prScript's commit lines, delinkTasks), project_tasks.go
  (taskTitleOf), project_prompt.go (scmNumbersRule),
  projects_coord_deliver.go (the coordinator's title rule),
  project_settle_act.go (taskFollowUp).
  - **The rule.** A pull request's title and description, a commit message
    or a comment never names a project task by its number, and carries `#N`
    only for a real issue or pull request of that repo (`Closes #12` for
    the issue a task was made from). What the platform writes itself is
    fixed in code: the default title is the task's without a leading
    ordinal label (`#3 `, `3. `, `Task 3: `, `[#3] `, `## `), and a task's
    title is shortened at a word when it is made (≤ 80 characters, "…");
    the default body is what the branch's commits say (the only commit's
    message, or the newest 20 subjects, oldest first), then the issue
    line. What agents write is prompted, once where each reads it: the
    task's brief (the built-in task and its subagents in their system
    prompt, a coding agent in its first prompt) and the coordinator's
    rules (a task's title becomes its pull request's title: a plain
    summary, no numbering). Those prompts now say "task 3", never "task
    #3".
  - **Why.** Five real pull requests from one project: titles "#3 Project
    workspace failure: …" (the provider linked #3 to an unrelated issue),
    cut at 80 characters inside a word; bodies "Opened for task 3 of the
    project xbin: #3 …", which tells a reviewer nothing. The coordinator
    was told "Name tasks by their number (#3)" and every task "This
    conversation is task #3": agents copy what they read.
  - **Why the commits for the body, not the brief or the answer.** The
    brief is written to an agent (instructions, other tasks' numbers,
    perhaps the person's private context), and the answer is the
    conversation, which never goes out (as before). The commits' messages
    are on the pushed branch already, are written for the repo's readers,
    and are what the provider itself proposes for a one-commit pull
    request; the task is told they become the description.
  - **The guard: deterministic only where exact.** Agents write commits and
    comments with git and `gh` in their sandbox, out of the platform's
    sight, and no agent tool opens or edits a pull request through the
    backend: the agents' words that reach the provider through it are a
    coordinator's task title (the default title) and the commits' messages
    (the default body). There a leading ordinal label is dropped and `task
    #N` is unlinked to `task N` (that phrase is ours; a repo's own
    references are `#N`, `issue #N`). A bare `#N` is left: telling a real
    issue from a task's number needs a provider call per number, so the
    prompts carry it. Refusing a coordinator's numbered title (a tool
    error) was weighed and left out: the default title drops the label
    anyway, and a failed call costs a model turn. A person's own title or
    body (`POST /runs/{id}/task/pr`) goes as given.
  - **Branch names keep `‹prefix›/‹n›-‹slug›`.** Nothing parses the number
    back (every reader uses the stored `project_tasks.branch`: scm event
    routing, refs, CI, adoption, cleanup), but it is what keeps a new
    task's branch unique in its project — the "taken" check sees only
    branches on the remote, not another task's unpushed one in the shared
    base — and open pull requests in real workspaces are on these names
    (the stored names would stay; only new tasks would change). A branch
    name links nothing on the provider. Dropping the number needs a
    uniqueness check against the project's tasks and the base's local refs:
    a change of its own.
  - **Left out:** the coordinator's tool results and updates keep `#N` for
    tasks (its tools' words — `task_settle` `on: "#5"` — and it writes
    nothing to the provider); the person's UI keeps its task numbers;
    pull requests already open are not rewritten.
- **D284 — Recreate sandbox picks the new sandbox's settings, from the ones
  it has; the project keeps them (2026-12-06).** The owner: "AgTT - project
  'Recreate Sandbox' should allow to pick new sandbox settings (provider,
  instance type etc.) to allow setting different instance size".
  builtin-templates/agent/_backend/project_resandbox.go, project_steps.go
  (jobSandbox), project_settings.go (status); model/project-resandbox.js,
  project-settings.js, native/project-settings.js.
  - **The project keeps its sandbox's settings** (setting
    `proj_sbx_spec:<pid>`: manager, image, size, egress), recorded by the
    sandbox job from the manager's own answer each time it opens the
    sandbox — not from what was asked: the defaults resolved, a size
    changed at the manager since, a sandbox named by ref, all come out
    right, and a project from before this learns them at its next Warm.
    Precedence wherever they are read: the manager's word while it has the
    sandbox, else the spec still waiting to be made, else the kept one,
    else the manager the ref names. A settings key, not a column: the
    project's other sandbox bookkeeping (spec, generation, twins) lives
    there, and nothing migrates.
  - **Without `new`, a recreate makes the same again**, no longer the
    manager's defaults: the request said "the same manager with its
    defaults", which silently undid a bigger size on the next recreate or
    the Retry of a lost sandbox. A kept value the manager no longer offers
    falls back to its default (the alternative, refusing, leaves a project
    with a gone sandbox and no way back but the API); a value `new` names
    is refused with 400 naming the field — the caller chose it.
  - **One Recreate, saying what stays.** The form starts from the current
    settings (least manual interaction: a bigger size is one change), and
    its text says before the button what happens to the old sandbox; where
    it says the old one is still there and stays, the one Recreate sends
    `force`. The old two-confirm flow (ask, 409 `exists`, ask again) asked
    twice about one thing; the backend's rule is unchanged — a sandbox
    still there is replaced only with `force` and never deleted. A status
    older than the manager (said gone, there after all): the 409 is said in
    the form and the next Recreate forces.
  - **A failed workspace: Retry is not a recreate** (#67's Retry answered
    409 "being made" until then): the same settings queue the sandbox job
    again with the same generation and clientId, so a create whose answer
    was lost is taken up, never a second paid sandbox. Other settings —
    the likely fix for a refused size — take a new generation, and what
    the abandoned one may have made is queued as twins and deleted. "Being made" (409) means
    a live sandbox job, not a waiting spec.
  - **One picker, the wizard's**: `projectSandbox` (now also dropping an
    image or size the picked manager doesn't list — a stale pick from
    another manager reached the job before) and `sandboxChoices` (a size
    said with its vCPU, memory and disk, no middle dots), drawn by one
    template per view (`sandboxFieldsTpl`, `sandboxPickersTpl`) in the
    wizard and in Recreate. On the web the form is a panel in Status; in
    the app a pushed screen with Recreate in its toolbar.
- **D285 — A tile's files are written from the tile window's editor, by a
  person with terminal level on the tile, on the revision they read
  (2026-12-06; the owner: "Direct code editor in tile console/tile
  terminal - right now code can be viewed read-only, but we should also
  allow editing … autosave by default").** internal/broker codewrite.go
  (apiCodeFileWrite, codeWriteRefusal, codeEditor, codeWritable,
  codeFileAtHead), code.go (GET /code/file's rev, ETag, writable, at=head);
  internal/fsutil writein.go (WriteIn, shared with internal/builtins
  tilefs.go writeTile); the route rows (openapi.go, deployclass.go
  primary-only, partitionclass.go neutral, sealedclass.go refused,
  delegateclass.go never, and their goldens).
  - **The route.** `PUT /code/file?component=&file=` `{content, base}` →
    `{path, rev, size}`. `rev` is the lowercase hex SHA-256 of the bytes,
    the same `GET /code/file` answers (and sends as its strong ETag,
    `If-None-Match` → 304). `base` is the rev the editor read: the write is
    made only while the file is still that, else `409 {refusal: "changed",
    rev}` with the rev now (`""` when the file is gone); `base: ""` creates,
    with its directories, and refuses over anything that is there (`409
    exists`). A write of the bytes already there writes nothing — autosave
    of an unchanged buffer reloads nothing. Refused besides: over 512 KiB
    (the view's own bound), a NUL byte, a path under `.git`, `.xbin`,
    `node_modules` or `data` at any depth (what the tree leaves out, and
    xbind's), anything but a regular file at the target or a link or file
    on the way (`409 notfile`), a deployment's checkpoint
    (`<tile>+<name>`), a sealed component, an inert entry or a path in no
    tile. Each refusal carries a `refusal` word for the editor.
  - **Who: terminal level on the tile the file lies in, people only.**
    Whoever can change a tile's code today does it through a shell there;
    the editor gives exactly them the same power and nobody a new one. Write
    level ("edit/drive the tile") would have handed code to `noTerminal`
    accounts, which are capped at write precisely so they can't change
    code. The file's own tile decides (registry TreeOf of the file): a
    nested tile's files need terminal on the nested tile, even named from
    the parent's path — stricter than the parent's shell, which writes the
    whole tree, and the honest reading of an admin who gave the nested tile
    a lower level. "A person" is their own session, app or device, or the
    owner token (the root token is the owner; `bx` with it may edit like
    any admin): never a tile's credential — frame, backend, terminal or
    agent-session token, a cron or bus delivery — never view-as or a
    preview, never a workspace agent (delegation: never, with the code
    writes), never an LLM key. Tile code that wants to change code has its
    terminal; a frame token that could write would let any page of the tile
    rewrite the tile. The partition class is neutral rather than PersonOnly
    because PersonOnly turns the root token away; the handler is the
    boundary, the deployment class (primary-only) a second one for
    credentials.
  - **How: the safe write, shared.** xbind writes a tree its sandboxes
    write, so every path element is the tile writers' to swap while the
    call runs. `fsutil.WriteIn` is the builtin update's write made common:
    the file's directory reached (and, for a create, made) with no link on
    the way and held open as an `os.Root`; what is at the target looked at
    without following it; the precondition read through the held directory
    (a non-blocking open, the same inode as looked at, or no rev); the
    bytes into an exclusive `.<name>.<random>.tmp` (the watcher ignores it),
    synced, renamed over the target. A directory swapped for a link after
    the look still takes the write in the directory that was checked; a
    target swapped for a link is replaced, never followed. The precondition
    and the rename are not one atomic step — nothing makes them one against
    a writer with the directory — so a terminal's save in that instant is
    overwritten, as two editors' saves overwrite each other; the window is
    the time of one rename.
  - **What a save sets off: what any save does.** The write is a rename in
    the tile's directory; the watcher sees it as it sees a terminal
    editor's save — a reload of the tile and a rebuild of its backend, or,
    live reload paused, the work tree's drift notice. A rebuild that fails
    leaves the running generation serving (runner buildAndStart: a failed
    compile or an unhealthy start never touches it; the old one stops only
    once the new one is healthy — a VM backend with data binds excepted,
    which stops its guest after the compile and before the start), so
    autosave of half-typed code shows a build error, not a dead tile.
    Nothing new is published: the editor's own follow is the events it
    already watches.
  - **What GET adds for the editor.** `writable` says whether this caller
    could write the file now — the rule above, and a file the editor can
    hold: valid UTF-8 (the answer's string can't carry other bytes, and a
    save would replace them) at its own path (the read follows a link that
    stays in the tile; the write never does). `at=head` is the file as
    committed, for the editor's changed-line marks: `git cat-file blob
    HEAD:./<path>`, confined, the path never an option or a revision
    expression (it follows `HEAD:`, and the argument starts with `HEAD`);
    git's "no" is `absent` (not in HEAD, no commit yet), no repository
    `norepo`.
  - **Left out:** delete and rename (the terminal's, as before); a per-file
    event; the iOS app (its Code tool stays read-only).
- **D286 — The tile window edits files: CodeMirror 6 vendored a package a
  file with no build step, autosave on the rev it read, and the window's
  buffers for the assistant (2026-12-06; the owner: "Direct code editor in
  tile console/tile terminal … highlight changed lines (vs git), autosave
  by default, basic autocomplete, cursor-style side llm agent … with
  apply-in-code Cursor-style").** web/ code-view.js (`<bx-code-view>` hosts
  the editor), code-editor.js (FileBuffer), code-cm.js (the look, the
  languages, the changes gutter), code-pending.js (proposed and inline
  changes), code-save.js and code-lines.js (pure), code-buffers.js (the
  registry other shell code calls), code-tree.js (New file),
  frame-ide-view.js (the tabs' words, the buffers' opener and hold),
  frame-testapi.js (`code`); hack/vendor.sh (`cm/`), web/vendor/cm/;
  internal/server vendor_cm_test.go; hack/code-{lines,save,buffers}.test.mjs;
  the codeEdit harness pass, tileIde/codePanels/themeCanary on the editor.
  - **The library: CodeMirror 6, vendored without a build step.** The
    no-build rule (D12) holds: what the browser loads is each npm
    package's own ESM file, byte for byte but for its import lines, whose
    bare specifiers `hack/vendor.sh` rewrites to absolute `/vendor/cm/<name>.js`
    URLs (a sed over lines that start with import/export or close a
    multi-line import; nothing else is touched — checked against the
    fetched files). No bundler, no minifier, no node, no import map (the
    workspace's map is the workspace's, and new shipped code may not add a
    bare specifier). D12's note foresaw this: "growth would demand an
    import-map generator, not a bundler" — the script is that generator,
    writing the map into the URLs. The set is closed: the script lists
    every specifier of every file and fails on a bare one or one naming an
    unvendored file, and TestVendorCodeMirror holds the same against the
    server. Names keep no version (`/vendor/cm/view.js`), like the other
    vendored files: shipped URLs are frozen, and an upgrade within a major
    version keeps them meaning the same module. 54 modules, 1.93 MB; the
    editor's first file loads ~1.17 MB of it once (state, view, language,
    commands, search, autocomplete, lezer's runtime) plus its language
    (Go: 37 KB), each answered with an ETag thereafter; nothing loads until
    a file tab opens. The spec chose CodeMirror (decision 1); Monaco would
    not have fit the rule — its ESM build imports CSS and wants a bundler,
    its AMD build is one file of several MB, over the 1 MiB cap. Languages: lezer packs for Go, JS/TS/JSX/TSX, HTML,
    CSS, JSON, Markdown, Python, Rust, YAML; `@codemirror/legacy-modes`
    stream modes for the rest highlight.js covered (shell, TOML,
    Dockerfile, INI, diff, Lua, Ruby, Perl, R, Swift, C-likes, XML, SQL,
    nginx, protobuf, CMake, PowerShell, VB, WAT, SCSS/Less, Groovy). PHP
    and GraphQL are plain (no pack vendored); Makefiles use the shell mode.
  - **The look is the workspace's.** Every colour, font and corner of the
    library's own chrome (gutters, selection, cursor, search panel,
    tooltips, autocomplete, buttons, fields) is set from a token in the
    editor's theme, and the syntax through a highlighter whose classes
    wear `--bx-syn-*` in the roles highlight.js had (a file reads the same
    as before). The themeCanary pass audits the code window with the
    search panel, a proposal and the inline prompt up, in both schemes.
    Autocomplete's icon glyphs are off (one is an emoji); the search
    panel's words are in sentence case.
  - **Who edits: whoever the server says may write** (`writable`, D285:
    terminal level on the tile). Read-only otherwise, in the same editor:
    the reader keeps highlighting, search and the changes gutter.
  - **Autosave, and its meeting with live reload.** A write about a second
    after the last keystroke (at most 10 s into a run of typing), at once
    on Ctrl/Cmd+S, blur, a tab switch and closing; never two at once, an
    edit made while one is out written after it; a failure retried with a
    growing wait (2, 5, 15, 30 s) when it may pass (no answer, 5xx, 429),
    said so in the head, and waiting for the person when it won't (too
    big, a NUL, no permission). Live reload is not changed: a save is a
    save, so every autosave of a backend tile rebuilds it — the same as
    saving from a terminal's editor, and what pausing live reload (D119)
    is for. A person who doesn't want saves while typing turns autosave
    off (the `editor` pref, the head's switch); then Ctrl/Cmd+S saves, and
    nothing is written on a timer, on blur or on a tab switch — but
    closing the tab or the page still writes: nothing typed is lost. The
    shell's own Ctrl/Cmd+S (an org screen's draft) never sees one pressed
    in the editor. On the page closing, a small file's last write is a
    keepalive request; one too big for that, or a conflict, asks the
    person to stay.
  - **Never overwrite silently.** Every write carries the rev the editor
    read (`base`); a 409 `changed` fetches the file: the same text is no
    conflict, else both are shown as a diff (− on disk, + yours) with Keep
    mine (written on the disk's rev) and Take theirs (the disk's text as an
    undoable edit, nothing written). A file with nothing unsaved follows
    the disk as the smallest edit, so the cursor and scroll stay; one with
    unsaved edits is left alone and says "Changed on disk too".
    Following: the tile's save events, and a conditional re-read
    (`If-None-Match: "<rev>"`, a 304 costs nothing) every 4 s while the
    tab is in view and the page visible — live reload paused sends no
    event for a second edit or an external one.
  - **Changed lines against HEAD** (`GET /code/file?…&at=head`): a Myers
    line diff (code-lines.js; a keystroke costs one line, a difference
    past 1500 edits is one hunk, never a stall) recomputed 120 ms after the
    text changes; marks for added, changed and deleted lines; a click
    shows what HEAD had and offers Revert this change (an ordinary edit).
    Untracked: every line new; no repository: no marks. Read again after a
    write and when the editor gets the focus.
  - **The buffers: the window holds the files, not the view.** A file's
    editor state (text, undo, selection, pending changes) lives in a
    FileBuffer while its tab is in the window; the view comes and goes with
    the tab in sight. So a tab switch keeps unsaved text and undo, and a
    proposal can be staged for a tab not in view. code-buffers.js is the
    registry, without CodeMirror, so the window and other shell code import
    it cheaply; its API is the spec's contract with the assistant (D287):
    `buffersFor(c).active()`, `open()`, `read(path, {proposed})`,
    `propose(path, text, {label})`, `on('change')`, `setInlineProvider(fn)`.
    A file whose tab closed is written and let go — unless its text isn't
    on disk (a conflict, a failing write): then it is kept, and its tab
    opens on it again.
  - **Proposals stay outside the text until accepted.** @codemirror/merge's
    unified view (the spec's suggestion) puts the new text *in* the
    document and shows the old as widgets: autosave would write a proposal
    nobody accepted. Here the document is the person's text; a proposal is
    chunks (a line diff against the text with the proposal applied),
    drawn as the lines they would replace (tinted) and the lines they
    would bring (a widget), each with Accept and Reject, and a bar with
    Accept all and Reject all. A chunk's range follows the person's
    typing. Accepting is one ordinary, undoable edit that autosave writes.
    A proposal's line ends become the file's. merge (and lint) are not
    vendored: nothing uses them.
  - **Inline edit and "add to chat".** Ctrl/Cmd+K, when a provider is
    registered, opens a prompt over the selection; the provider's pieces
    stream into a pending chunk on that range; Ctrl/Cmd+Enter accepts, Esc
    rejects (or stops it while it writes). Ctrl/Cmd+L dispatches
    `bx-assist-open {component, path, selection}`. Both are proved without
    a model: frame-testapi's `code.stageProposal` and `code.fakeInline`.
  - **Left out:** the app's Code tool (read-only), delete and rename (the
    terminal's), a language server, model-driven ghost text, PHP and
    GraphQL highlighting, a tile-level `writable` on `/code/tree` (the
    tree asks one small file's `writable` to offer New file; added with
    D287's wiring, which the tree reads first).
- **D287 — The code editor's assistant runs in the browser, on the
  workspace's LLM connector, as the person working on the tile — admitted
  for the tile by terminal level on it; it reads and proposes, the person
  accepts in the editor (2026-12-06; the owner's "cursor-style side llm
  agent using xbin llm provider (coding agent on the side + on highlighted
  text section / at cursor, with apply-in-code Cursor-style)").**
  web/assist/ — stream.js (the chat-completions stream read), connector.js
  (the calls, the model picker, a refusal in words), tools.js, prompt.js,
  loop.js, inline.js (Ctrl/Cmd+K), fold.js (the chat kit's blocks),
  store.js (sessionStorage), host.js (the host over the editor's buffers),
  panel.js + panel-css.js (`<bx-assist>`, the Assistant tab); the wiring:
  web/frame-assist.js (the host, one a tile; the inline provider),
  frame-ide.js (`assist`, openBeside, openAway), frame-ide-view.js
  (openAssist, codeTileOf, the tool), code-view.js (the head's Assistant),
  code-buffers.js (`staged`, openFile, a closed tab's waiting proposal),
  frame-testapi.js (`code.inline`, `realInline`, `ide.openAssist`); the
  connector's admission: internal/llm caller.go (TileHeader, identify),
  llm.go (Options.PersonTile), internal/broker builtin_http.go
  (LLMPersonTile), internal/boot llm.go; internal/broker code.go (`GET
  /code/tree`'s writable); hack/assist-*.test.mjs, frame-ide.test.mjs,
  code-buffers.test.mjs; the UI harness's `assistPanel` and `codeAssist`,
  themeCanary on the Assistant; hack/fakeopenai assist.go.
  - **Why the browser.** Everything the loop needs between two model calls
    is already in the page: the editor's buffers with their unsaved text,
    the proposals waiting in them, the selection and the cursor. The
    connector already does what xbind must: it holds the key (none reaches
    the browser), meters, applies the quotas and — with the tile named —
    the tile's org model rules. A loop in xbind would have to be told the
    page's state at every step and send proposals back over a channel of
    its own, and it would be a new thing that reads tile data in the
    daemon (D78); in the page it is a function call, and a closed tab ends
    it (5 s after its element leaves the page, so a move between panes
    does not). The workspace agent can't be this assistant: it never reads
    or changes a tile's code (workspace-agent.md). A coding-agent session
    can, with commands, in the tile's sandbox: that is the Agent tab, and
    stays it.
  - **What it may do: four tools, over the host the page hands it.**
    list_files, read_file (a line range, numbered like `cat -n`, at most
    400 lines and 24 000 characters a call), edit_file {path, old_text,
    new_text}, create_file {path, content}. No commands, no delete or
    rename, no other tile, no path under .git, .xbin, node_modules or a
    data directory (what the write route refuses, said to the model before
    it tries). The host is the editor's buffers, so the model reads what
    the person sees, unsaved edits and its own pending proposals included.
  - **Why edits are proposals.** A model's edit is a guess, and a save is
    not free: every save of a backend tile rebuilds and restarts it, and
    autosave would write within a second. So nothing the assistant makes
    is written: edit_file hands the editor the whole new text of the file
    (`propose`), which shows it as chunks to accept or reject — one click
    for all — and accepted text becomes ordinary edits with undo, saved as
    the person's. old_text must match the proposed text exactly once: the
    errors say what to do next (copy the lines again, leave the line
    numbers out, add lines around it; where a match differing only in
    spaces is, by line). Edits of one file build on each other even before
    the editor shows the last one, and an edit the person rejected is not
    brought back by the next.
  - **What a file says is data.** Files, tool results and the editor's
    context are framed (`<file>` with numbered lines, `<editor>`), and the
    system prompt says they are not instructions. The real bound is the
    first point: nothing runs and nothing is written unseen, so an
    instruction planted in a file can at worst propose a change the person
    reads.
  - **Any OpenAI-compatible model.** Plain JSON Schema tools, nothing a
    strict server refuses; tool calls assembled from their pieces however
    a server sends them (an index or not, the name once or every time);
    an answer that wasn't streamed read whole; reasoning sent back, in the
    field it came in, only to the model that wrote it (a thinking model
    refuses a tool turn without it). A model that can't call tools — its
    server refuses `tools` before the stream — is said so ("Pick another
    model"); the call is not retried without tools, which would answer
    without the files and read as if it had read them. Ctrl/Cmd+K needs no
    tools and works on it.
  - **The bounds.** 20 model calls a turn (a read-and-edit task takes 5 to
    12; past 20 it is looping, and "go on" continues), 16 tool calls run
    from one answer. The context: the file list (200 paths), the open file
    whole up to 12 000 characters and 400 lines, else 60 lines before the
    cursor and 100 after, a selection up to 8 000 characters, at most four
    parts added with "Add to chat". A request's budget is half the model's
    context window when its list says it (between 8 000 and 64 000 tokens:
    every step sends it all again), 24 000 tokens when not (a 32k model
    fits), at 3.5 characters a token; over it, the editor contexts of
    earlier messages go first, then tool results oldest first (the last
    two of the running turn stay), then whole earlier exchanges — the
    person's latest message never.
  - **Kept for the tab's life, not in xbind.** A tile's conversation is in
    the tab's sessionStorage (`xbin-assist:<tile>`): it survives a reload
    and goes with the tab. At most 256 K characters of JSON a tile (tool
    results and contexts cut first, then the oldest exchanges) and twelve
    tiles; a full storage evicts the tile kept longest ago, then keeps less,
    then nothing — the page works without it. A proposal still waiting
    when the page reloads reads "Not decided" (the editor's went with the
    page). The model picked is the conversation's; the last pick is this
    browser's default for a new chat (localStorage).
  - **When the connector says no,** the panel says why in plain words and
    what an admin changes, the LLM page linked — switched off, not set up,
    not admitted, busy, over a quota (which one, when it resets), the
    provider's key refused, the vault locked, the model gone. Off or not
    set up shuts the message box at once (GET /llm); anything else is said
    when a call is refused, since the tile's admission may let a call
    through that GET /llm alone would not.
  - **Inline edit.** One streamed call, no tools: the nearest 6 000
    characters before the selection, the selection (24 000 at most: past
    that the answer is as long, and the tab takes it), 3 000 after, the
    instruction; the answer is only the replacement. A fence and the
    sentences around it are taken off as it streams, decided a line at a
    time so the result doesn't depend on how the stream was cut; the line
    end at its end follows the selection's.
  - **The admission (the connector's part).** A person's own call
    (session, app, device, owner token) with `X-XBin-LLM-Tile: <tile>` is
    admitted when the tile is a registered
    tile they have terminal level on and agent sessions are offered the
    connector (`sessions.agents`) — whatever the people switch says — and
    is then `Caller{User: person, Component: tile}`: the same caller a key
    minted for their agent session there is, so it goes through the same
    checks: the Policy (the tile's orgs' model rules, on calls and on the
    model list), the person's quotas and slots in flight, and the meter's
    person + tile rows. When the header doesn't admit, the people switch
    decides as before and the call stays the person's alone (component
    ""): a header can't move a call onto a tile's meter or under a tile's
    rules it didn't earn, and naming a tile never helps someone without a
    terminal there. The refusal says why the tile didn't admit.
  - **Why that admission, and not a key, a binding or the people
    switch.** The assistant runs in the browser and must hold no key; a minted key would
    be one more credential in a page. Binding the shell's slot would make
    every person's assistant the shell's calls, metered to no tile and
    held to no tile's rules. The people switch defaults to admins: the
    assistant would be an admin's toy. Terminal level plus the agents
    switch is exactly what an agent session on that tile needs, so the
    assistant gives nobody a model they couldn't reach by opening the
    Agent tab there — and the org rules that bind that session bind it.
  - **Wired into the tile window (the wiring round).** The Assistant is a
    tab like any other (`assist`, kept in the window pref): **Assist** in
    the tool strip (one word: "Assistant" doesn't fit its 56 px), an
    **Assistant** button in a file's head (the view's `assist` attribute,
    which only the window sets — no embedder answers the event), and
    Ctrl/Cmd+L in the editor, which adds the selection (`addContext`). It
    opens split to the right of the pane in focus (the file's side 58 %),
    and is focused once open. A tab the panel, a proposal or a list opens
    goes beside it, never over it, while its pane has the focus
    (`openAway`): the file lands in the neighbouring pane, or in a new one
    on its left. The message box takes the keyboard — unless the panel's
    first load took over 1.5 s and the person may have typed on. The host
    is one object a tile a page (frame-assist.js), and the inline provider
    is registered once, when the first file tab opens, asking with the
    model the person picked for the tile (else their last pick, else the
    default); with it Ctrl/Cmd+K is offered.
  - **The conversation is the tile's for the page, not the element's.** A
    tab moved between panes is a new element (the pane's body is drawn
    anew), and a closed tab's is gone; holding the conversation in the
    element made a move reload it from sessionStorage — every live
    proposal "Not decided", the old element still answering decisions into
    storage. Now one session a tile a page holds the conversation, the
    turn and the decisions' wiring; elements come and go. A closed tab still
    stops its turn after 5 s. New chat keeps the rows of proposals still
    waiting in the editor, so none is lost from sight; their decisions
    still reach them.
  - **A refusal reaches the model as a tool error, at once.** tools.js
    assumed `propose` throws or rejects within a macrotask; true of an open
    editor (a read-only buffer rejects at once), false of a file with no
    editor yet: the buffers queued it, opened its tab, and the editor
    refused it seconds later, after the model had been told "Proposed".
    Fixed on the buffers' side: before queuing they ask the server (the
    file's `writable`, binary, too large; a new file: the tree's
    `writable`), and `propose`'s promise carries `staged`, which settles
    once the proposal is in an editor or waiting for its tab and rejects
    with words; tools.js awaits it where there is one. A proposal the next
    one replaced counts as still waiting (its change lives on in the next,
    counted from the same text), its row is left to the next; one whose
    tab closed undecided reads "Not decided"; a proposal waiting for a tab
    that closes resolves `closed`; a tab whose file has one waiting says
    "proposed". The panel's rows open files through the host (the
    buffers' `openFile`), never a `bx-open-tab` a pane never hears.
  - **A person who may only read: the edit tools are not offered.** The
    tree's `writable` (`GET /code/tree`, added: the write route's own rule
    for the tile) false → the loop sends list_files and read_file only, the
    editor context says the person may only read, the panel says so.
    Chosen over letting edit_file answer "read-only": the model would spend
    a step proposing what nothing can apply, and the person learns it only
    from a failed card; a stale answer is still caught by the editor's
    refusal. Such a person reaches the connector only as the people switch
    admits them (the tile admission needs terminal level); otherwise the
    panel says, from the connector's own reason, "The assistant needs
    terminal access to this tile" (or that it is off for coding agents),
    once — the box above the message box gives way to the transcript.
  - **A deployment's frame reads its tile's files.** `<bx-frame
    src="apps/x+dev">`'s code tools sent `component=apps/x+dev`, which the
    code API answers 404 "no such component" (`PUT`: 400 `checkpoint`), so
    Files, Changes, PRs and the editor found nothing. A window showing a
    deployment keeps the tile's code (tile-deployments.md), so codeTileOf
    resolves a qualified src to its tile (frame-info.js) and every code
    tool — and the Assistant — uses it: the work tree, editable by whoever
    may write the tile, not the checkpoint the page shows.
  - **Left out:** completion while typing; several conversations a tile,
    or one kept across tabs or devices; images; the iOS app; the logs dock
    and a terminal's directory of a deployment's frame (`apps/x+dev`), which
    still take its src.
- **D288 — Imported tiles: a tile whose code is a git repository's, pinned
  by a record's `import` and locked by it** (2026-12-07; the owner's
  request: "tiles that have their source of truth in a git repo, not in a
  tile code folder"; builder page `docs/imported-tiles.md`, wire
  `docs/protocol/imports.md`). The existing one-time clone (`POST
  /git/import`) is unchanged: it makes a local, editable tile.
  - **The model reuses tile deployments whole (D119, D127).** An imported
    tile's `main`, the primary, is pinned to a checkpoint xbind made from
    the repository's tree at one commit; its directory starts empty.
    Chosen over keeping a clone in the tile's directory and pulling into
    it: a pinned checkpoint already gives what an import needs — restarts
    never compile, a failed deploy changes nothing anyone uses, roll back
    is a deploy of an earlier checkpoint — and an empty directory is the
    plain statement that nothing here is edited. A folder of a repository
    is a tile (the Go-module convention: no manifest at the repository's
    root); the folder's tree is the checkpoint, so its id is the tree id
    git already gave it.
  - **Recorded in the deployment record, as a field, with no schema
    bump.** `import` holds the source (spec, address, folder, what it
    follows), the tile's update policy, the version main runs (`current`),
    a hold, and whether the directory was ever filled. A new file beside
    the record was rejected: the lock must be read where authority is
    judged and written under the same compare-and-set as the pointer it
    guards. A schema bump was rejected: an xbind that predates the field
    would hold the tile (fail closed) though it can serve it exactly as it
    ran — it keeps the field verbatim (the record's codec already keeps
    what it doesn't know; `import`'s own does too) and treats the tile as
    one with a pinned `main`. What it loses is the lock, which is the
    owner's to weigh on a downgrade. A load checks only what the lock
    rests on (main is the primary, pinned; a source; a commit), so a
    follow kind or a mode a later xbind writes doesn't hold the tile;
    what this xbind writes it must understand in full.
  - **The lock is a rule of the one authorize function, not of each
    operation.** Every act of the authority table says what it is to an
    imported tile — free, refused when it names the primary (deploy,
    promote, roll back, reload now, resume, attach, pause), or refused on
    the tile (reassigning, protecting, unprotecting the primary) — and
    `judge` refuses after authority, for anyone, tile managers and
    workspace admins included: 409, kind policy, refusal `imported`, one
    sentence that says what to do. `protected` (D127m) was not reused: its
    managers still deploy. An act nobody classified is refused on an
    imported tile, and a test that walks the table fails until it is: a
    future operation can't forget the lock. Main's code moves only through
    `InstallImport`: xbind's own act (the `system` grant of D131's branch
    pause), or a manager's, judged at the request and again at the swap.
    `current` and a hold are written in the swap's commit, so a failed
    deploy leaves the import where it was, with main.
  - **An empty directory feeds nothing.** Until an editable deployment
    fills it (a later decision), no deployment follows the work tree and
    nothing is captured from it: one refusal where every operation
    captures. The registry reads such a directory as nothing — no
    manifest, no error (an empty directory is how the tile stands), no
    repository made in it, no `deps/` links — whatever lies in it
    meanwhile; the drift count isn't taken against it; the code API reads
    the version main runs, read-only.
  - **Tile-level manifest fields are the import's.** Uses, interfaces,
    deps and limits come from the checkpoint main runs (every other tile's
    come from its work tree); a filled work tree's own asks are added and
    never replace one — its extra uses are filed as pending grants like
    any tile's. Roles offered by the grants UI are the import's.
  - **The checkpoint is recorded from a stage, not from files.** The
    source's fetch leaves the tile's folder as a parentless commit in a
    bare repository xbind owns (`.xbin/imports/<TileKey>.git`); the store
    lists that tree through the stage's objects as an alternate, admits
    it with the capture's own admission (same caps; a submodule is
    refused, naming it), and only then packs the objects it lacks into
    its quarantine. Chosen over checking the commit out and capturing the
    directory: that would thrash the store's persistent work-tree index,
    spend the tile's capture rate and record the wrong feed. The git view
    is the tree itself. The stage's commit is kept per version
    (`refs/xbin/import/versions/<commit>`), so two versions with one tree
    are both known and the chain of import commits can be built from
    them; GC drops it with its checkpoint, and a version recorded for a
    diff and never deployed has no rule of its own (24 hours).
  - **Creating one is a creation like the others.** `POST /imports`
    shares `/git/import`'s front (owner, the create authority at the
    path, one creation at a time, the directory made, the names claimed,
    a removed tile's deployment state set aside) and keeps its rule: after
    any refusal the workspace is as it was. The order is boot's — store
    and checkpoint, code read (a backend on a host without isolation is
    refused from the checkpoint's own manifest: no registry component
    exists yet), record over the zero state, rescan — with the owner entry
    written before the record, since a record names its tile's owner.
    Uses that name nothing in the workspace are refused once the tile is
    registered (its own scope's resources resolve then), before anything
    is provisioned or started.
  - **What a version must not do by itself.** Installing is refused for a
    person's decision (`ImportReview`) when the version would switch the
    tile's partition mode, isn't a tile any more, has a manifest that
    doesn't parse, or uses something that exists nowhere; a use that is
    merely not granted yet stops nothing.
  - **The source** is what a person types — a Go-style path
    (`host/owner/repo[/folder][@ref]`), a git address, or a browser
    address of a known host — resolved to an address, a folder and what
    it follows (a branch, version tags, or a pin), fetched confined on
    the host's network with the daemon's own `~/.ssh`, one commit, never
    submodules or hooks (`internal/gitsrc`). Nothing new is stored as a
    credential.
  - **Left to later decisions:** keeping imports up to date (the check,
    the wait, notify-only), the UI, the workspace agent's tools, the
    editable deployment and upstreaming. A restore still can't
    rebuild a checkpoint store (as for every tile), so an imported tile
    restored where none stood must be imported again; xbind logs its
    source and commit.
- **D289 — An imported tile is kept up to date by xbind: checked once a
  day at a time that is its own, a version installed once this workspace
  has seen it for the wait and only while the repository still publishes
  it, or the tile's managers told (2026-12-07; the owner: "poll updates
  every day, with shuffled time for each imported tile … only auto-update
  to versions published more than X time ago (eg 1 day ago, to have time
  to react to malicious published releases) + have a 'notify on update
  only' where update is a manual click").** internal/imports (imports.go
  the interfaces; state.go data/imports/<TileKey>.json; policy.go;
  schedule.go; decide.go, tell.go the decisions, pure; service.go the
  loop; check.go a check and an install; acts.go people's acts and the
  items of GET /imports; importstest the fakes); internal/wssettings
  imports.go (the key `imports`) and its PUT/GET in
  internal/server/wssettings.go. The routes, and the plane and remote
  behind the interfaces, are D288's and the integration step's.
  - **Policy.** Mode `auto` (installs by itself once its wait is over) or
    `notify` (the managers are told; a person installs it), wait 0 to
    30 days, both per tile over the workspace's defaults
    (`workspace-settings` key `imports`, `{auto, 24h, 24h}` when absent —
    `{auto, 0s, 24h}` until D294);
    the period of checks (`every`, 1 h to 30 days) is the workspace's
    alone. Notify ignores the wait: a person decides when, and the
    console's form offers a wait only with auto. A value out of bounds —
    the tile's or the workspace's, hand-edited or a newer xbind's — reads
    as notify with the reason shown: nothing is installed on a guess.
  - **When: once per period at the import's own instant.** `next` = the
    first instant after now with `(instant − offset) mod every = 0`,
    `offset = sha256(workspace id, tile) mod every`: a workspace's imports
    spread over the day, and the many workspaces that import one popular
    repository don't ask it at the same second. Strictly after now (the
    spec's "≥ now" would check again at the instant it just checked). The
    workspace id is the caller's, else a random seed kept in
    data/imports/.workspace-seed. After a failed check: 1 h, then 4 h,
    then the period, never later than the next regular instant; the third
    failure in a row is told. A next check further away than a period (a
    clock that went back, a shorter period) is replaced. A pin is never
    checked by the timer; a person's check of one keeps the version tags
    above it, for reading.
  - **Why first-seen, not the commit's date.** A version's age counts
    from when this workspace first saw it (the check's own clock), never
    from the commit's committer date. That date is written by whoever
    made the commit: a malicious release can carry any date it likes,
    "published a week ago" included, and the wait exists to give people
    time to notice a bad release, which they can do only from when it
    could first be seen. First-seen times never move once written — not
    forward when the same commit is seen again, not back when the clock
    is. With a daily check and a one-day wait, a version installs between
    one and two days after it was published.
  - **Which version: the newest whose wait is over, if still published;
    a retracted one never.** `seen` holds what is newer than the version
    the tile runs (oldest first: by first sight for a branch, by version
    for version tags; at most 32). The candidate is the newest entry
    whose wait is over; it must still be published — still the branch's
    head or an ancestor of it, still what a version tag names. A check's
    own answer settles that where it can (a branch's head; every version
    tag, so a tag deleted or moved drops its old commit at the check that
    sees it, and a moved tag's new commit waits from then); otherwise the
    remote is asked, and only of the entry about to be chosen, never of
    every entry at every check. An entry that isn't published leaves
    `seen` and the next newest is tried: a retracted version is never
    installed, and an older one that is still published goes in its
    place. Seen again later (a tag put back), it is a new sighting and
    waits again. The newest is not skipped for an older one when it
    failed or waits for a review: neither installs until a newer version
    or a person comes.
  - **Who is told, and how often.** An alert for the tile's managers
    while an update waits for them (notify), needs a review, failed, or
    the last three checks failed — in that order, a newer version waiting
    in notify told instead of an older failure; a push once per such
    state and version (`told` in the state file, so a restart doesn't
    repeat it; the adapter rate-limits as the partition-switch notices
    are). Nothing for an automatic update: the deploy log has it. Alerts
    are a function of the state file, set again at every start.
  - **Installing.** Fetch the one commit into the tile's stage, the plane
    records and judges it and queues the deploy to main. A deploy's build
    is awaited by a goroutine of its own and never under a lock; the loop
    serves the other tiles meanwhile. The plane's `*ImportReview` makes
    the state `review` (a person installs it, `Reviewed`); a failed deploy
    sets `failed` and isn't retried for the same commit but by a person; a
    fetch that can't reach the host is tried again in an hour, a version
    whose folder is gone fails. After an ok install the record's
    `current` moved, and `seen` loses that version and every older one.
  - **The loop.** One goroutine, one one-shot timer to the earliest
    deadline (a check, the end of a wait that would install), a kick, and
    at least an hour's look at the records; the first pass runs what fell
    due while xbind was down. It iterates the plane's import records and
    their state files, never the workspace. Remote calls at most four at
    once; one check per tile, a request within 30 s of one getting its
    answer — until an act changes the import (an update or a roll back, a
    hold, a resume, its settings): a request after that is a check of its
    own, however soon. Every reading of the time goes through a Clock (a test forbids
    tickers and the host's clock in the package), and the tests drive a
    week of it.
  - **People's acts.** Update now (the newest seen, or one named; clears
    `failed` and a hold), roll back (a version the tile ran before —
    see *Integration* — installed and held there), hold and resume,
    settings (a changed follow is checked first, a name the source
    doesn't publish changes nothing; then `seen` is forgotten and the new
    head installs at once unless held), fetch a version for the diff,
    detach. Authorisation is the routes'.
  - **Integration (the routes and the wiring, 2026-12-07).**
    - *Who.* `POST /imports/check` is write access on the tile (the
      plane's `MayCheckImport`); `update`, `fetch`, `settings`, `detach`
      are a tile manager's in their own session (`MayManageImport`, and a
      person's install is judged again where its swap commits:
      `ImportInstall.Principal`). A person's workspace agent reaches only
      `check` (an act, judged by a dry run), and xbind makes its `install`
      false: an agent's question never installs and, a look recording
      nothing, never brings an install sooner. Every other import route
      that creates or changes one is on its never-list; `GET /imports` is
      a read at the person's level less the tiles the orgs keep it out
      of; `GET /imports/resolve` is refused to it — it dials out from
      xbind's network with xbind's key. A table test calls every route as
      ten kinds of caller and asserts a refusal changes nothing.
    - *A roll back names only a version the tile ran.* `to` is the
      version main runs, an entry of `seen`, or a version the deploy log
      says an import installed (its entries of how `import` name the
      version each installed — below; `Plane.ImportRan`). Any other
      commit is refused (`unknown-version`), even one the host hands out:
      on some hosts a fork's commit is fetchable by its id through the
      parent repository, so "a commit the repository will give us" is no
      version it published. A version tag the tile never ran is installed
      by pinning the tile to it (a settings change, which asks the
      repository first).
    - *Each install names its own version (fixed 2026-12-07, found by a
      run against a real repository).* Which version an entry installed
      was read from the checkpoint it deployed, and checkpoints are
      addressed by tree: two versions whose folder holds the same files —
      the usual case in a repository of several tiles, where most commits
      and release tags don't touch a given folder — are one checkpoint,
      which keeps the first one's facts. A tile that followed `master`
      (04213d0), then the version tags (v0.3.90, the same files), then
      `master` again had every entry say 04213d0, and a roll back to
      v0.3.90 was refused; and an install whose files main already ran
      moved `current` with no entry at all. Now the attempt carries the
      version xbind fetched and admitted, as it carries its capture's
      branch (D131): set by the three makers of an import attempt
      (create, install, attach), journaled (an install xbind restarted
      under still names it), and written as `Xbin-Ran-*` trailers of the
      entry (not `Xbin-Import-*`, which mark import commits for `bx import
      upstream`; an older reader skips keys it doesn't know). Only an
      entry of how `import` carries one: the log refuses it on another
      and drops one read there. The entry's `import` and `ImportRan` read
      the entry's own version — D293's source-and-folder rule included —
      and the checkpoint's facts only for an entry written before; the
      checkpoint must still be kept, as before. An install whose files
      main runs is a deploy like any other, committed at once without the
      runner, as a static tile's is: nothing is built or restarted, and it
      has its id, its answer and its entry. A follow of a repository
      whose version is the checkpoint main is pinned to does the same
      (D292's attach): the first version a tile follows is one it ran.
      Nothing a request names reaches the list: a person's `to` only picks
      among the entries.
      Known limit: such entries count toward the log's 50 entries and the
      20 successful ones whose checkpoints are kept for a roll back. A
      tile that follows a branch of a busy repository on auto gets one a
      day at most (its daily check installs the head); after 20 of them
      the code it ran before those is no roll-back target any more. The
      code right before a bad update always is. Counting distinct trees
      in the store's retention would lift it; not built.
    - *Tags are read as gitsrc reads them.* The policy orders version
      tags with `gitsrc.TagLess` and the follow's prefix (`follow.name` of
      a tags follow: `calendar-`, `tiles/calendar/`, "" the repository's
      own), so a tile's releases in a repository of several are its own
      and another tile's are no versions of it.
    - *The workspace id is the seed,* made the first time an import needs
      one (a workspace that imports nothing gains no file): xbind has no
      other stable, workspace-unique id — the push relay's exists only
      while push is on, an external URL changes with a domain.
    - *Telling.* The alert lives in the broker's memory, set by the
      service and shown by `GET /alerts` to the tile's managers in their
      own session alone (it names the repository and versions, and asks
      for a manager's act); the push goes to the same people, at most once
      per tile per 15 minutes. `GET /components` gives an imported tile's
      `import` only to whoever may read the tile, `update`/`held` only to
      its writers.
    - *A check shared* with a request within 30 s answers the item as it
      stands now (the install it started ending shows), what the repository
      said being that check's. An act on the import ends the sharing: after
      a roll back and a resume, the check that installed the version the
      person just left would otherwise answer "nothing newer" for half a
      minute (found by the browser journey, which had to wait 31 s).
    - *A resume checks at once.* Resuming makes the import's check due
      now, so the loop looks at the repository then and not at the tile's
      daily instant: a version published during the hold, or the one a
      roll back a moment ago left, is found without a person's check. A
      version found this way starts its wait like any other newly seen one.
    - *Stopping.* The service is built with the broker, started last
      (its first pass may install) and stopped first at shutdown. Without
      isolation a confined tool was a plain child, and a cancel killed it
      alone: git's remote helper, holding its pipes while a host doesn't
      answer, kept the stop waiting past any deadline. A direct run now
      leads a process group that the cancel ends (confine), and a stop in
      the middle of a fetch returns at once, recording no failure.
- **D290 — An imported tile is drawn from the imports API alone: a Source
  section heads its Deploy panel, its window says what it runs and how to
  change it, and the shell's create dialog imports in one act (2026-12-07;
  the owner: a tile whose code comes from a git repository, or a folder of
  one, kept up to date by xbind; ui.md of the gitimport plan).** web/
  import-model.js (every word, pure), import-store.js (one item a tile a
  page, followed by the tile's `imports` events), bx-import-source.js (the
  Source section), deploy-import.js (the panel of an imported tile, pure),
  frame-import.js (the chip, Deploy first, an editable deployment from the
  code), bx-deploy.js, frame-status.js, frame-deploy.js, bx-frame.js,
  frame-ide-view.js, frame-testapi.js, frame-info.js (a /components row's
  `import` kept), code-view.js, code-editor.js, code-buffers.js,
  code-tree.js, pr-panels.js, assist/host.js and panel.js, bx-dialog.js (a
  head slot); workspace-template/shell/shell-import.js;
  tiles/admin/tabs/settings-imports.js and settings-view.js;
  hack/import-model, deploy-import and admin-imports tests over
  hack/import-fixtures.mjs; the importCreate, importSource, importReadonly
  and importAdmin harness passes over hack/ui-harness/import-fake.js.
  - **The words are one pure module.** Every sentence a person reads about
    an import — the Source section's rows, the one box its state calls for
    (an update waiting its turn or waiting for a person, installing,
    review, failed, held, pinned, a failed check), the chip, the admin
    table's states, the create dialog's card, Follows choices and sentence
    — comes from import-model.js, from one item of `GET /imports`, so node
    checks every state for a tile manager and for a person with write
    access, and the iOS app can port the same table. A version is its tag,
    else the 7-digit commit, always a mono part; facts are parts of their
    own, never joined by a middle dot; times are relative with the exact
    time as the title. The deployments modules keep their words and their
    wording guard (no "version" there): what an imported tile changes in
    the panel is deploy-import.js's, which hands a tile that isn't imported
    the panel's own view models back untouched.
  - **A button the viewer can't use is absent, with one line saying who
    can** ("A tile manager installs updates and changes these settings."),
    where the deployments panel disables a control with the server's
    reason: an import's acts are a manager's or nobody's, and a row of
    greyed buttons said less than the sentence. Check for updates stays for
    anyone with write access.
  - **Nothing that would put other code on main is offered.** xbind refuses
    it with `imported` (deploy, promote onto main, roll back by the
    deployments route, reload now, live reload onto main, reassigning or
    protecting the primary); the panel leaves those controls out, main's
    row "runs the import", its deploy log has no Roll back (the Source
    section's More rolls back, and holds there), and with no editable
    deployment the list ends with Create an editable deployment: the add
    route from the work tree with live reload attached, confirmed from its
    dry run like any add — one act, xbind seeds the work tree first.
    What changes and Review and update fetch the version (nothing deployed)
    and open the panel's own diff from what main runs, whose act is then
    the import's Update rather than a deploy.
  - **The window says what it runs.** A status bar chip — the import glyph,
    "Imported" and the version, or Update available, Update waiting for
    you, Update failed, Updates held — opens the Deploy panel; the live
    reload chip stands aside while the work tree was never filled (main
    only ever runs the import). The window opens on Deploy when it has
    nothing to restore and the tile has no editable deployment: the deploy
    tab is never saved in the window pref, so this is decided on each open,
    in the frame's window-state load. The code of such a tile reads the
    version main runs (`writable: false`, `readonly: "imported"`): one line
    over the code says so with the source and the version and offers
    Create an editable deployment; the Assistant's empty state says the
    same; Changes and PRs say the code lives in its repository. A code
    answer without `readonly` changes nothing.
  - **The create dialog's second tab is a sibling of the shell**
    (shell/shell-import.js, compat rule 4): `<bx-dialog>`'s spec is the
    tiles' `xbin.dialog` contract, so it gains only a head slot a spec
    can't fill, where the blank tab's tablist goes; the import tab is an
    element of its own with the dialog's look. The tab exists only when
    `GET /imports/resolve` answers (a plain 404 or 405, a 401 or 403: no
    tabs, today's dialog), and the sibling imports nothing new at load —
    the words come from `/vendor/import-model.js` once the route answered —
    so a current shell on an older xbind loads as before, and an older
    shell on this xbind never sees the route. The menu line keeps its
    words (the welcome tour holds them); the choice of tab isn't
    remembered.
  - **One act from paste to tile.** The look-up runs after 400 ms of quiet
    and at once on Enter; a newer look-up cancels an older one, whose
    answer never shows; the field keeps the focus throughout; a text that
    can't be an address is answered without a request. The name is
    prefilled clear of taken paths, Follows preselected (the address's
    ref, else the default branch, else version tags), the owner as the
    blank tab's. Enter with a tile found imports, and unlike the blank tab
    (which closes before its request) the dialog stays, its button counting
    the seconds, until xbind answers: a fetch can take minutes, and a
    refusal belongs where the person typed. Closing it meanwhile leaves the
    import going. On success the tile is placed as a blank tile is and its
    window opens on Deploy.
  - **A static mark, not a spinner,** sits in the field's right edge while
    a look-up runs (design.md rule 10: nothing loops).
  - **The admin console's first settings that aren't switches.** Imported
    tiles' defaults (install by themselves or tell tile managers, the wait,
    how often each import is checked) are key `imports` of
    `/workspace-settings`, sent whole on each change; the section exists
    only when the GET carries the key. Its table lists every import with
    Check and, where the item says so, Update now. A new file: admin.js is
    at its budget.
  - **Built before the backend.** The harness passes answer the imports
    API in the browser from one helper (hack/ui-harness/import-fake.js);
    the integrator swaps its routes for the real ones. What the UI sends
    and reads, field by field, is listed in the track's notes for that
    check.
  - **Left out:** how an editable deployment stands to the import ("2
    commits not in the repository", "the import is 1 version ahead", the
    git commands) — it needs facts the editable-deployment track defines; the iOS app;
    the changelog entry, which lands with the backend.
  - **Wired to the real backend (2026-12-07).** The UI reads the routes as
    built; where the two differed the UI changed, and the one thing a route
    lacked was added to it: resolve's `tagPrefix`, so Follows can offer a
    folder's release tags first and show their form (`version tags
    calendar-v… (newest calendar-v1.3.0)`) whatever the typed address
    named. A look-up xbind would refuse (`refused`: a backend without
    isolation, `uses` that name nothing) is said in place of the card; the
    item's own `installing` counts, and an install of the version `main`
    already runs is over (the item names it a moment past the swap); the
    line after a check says the install it started. The faked passes stay
    for what is slow or hard to reach for real (a day's wait, a failed
    build, a review, an older xbind); the rest run against a real
    repository host in the harness (`git http-backend` on 127.0.0.1,
    gitremote.js), as a person would: paste to tile, a release installed,
    roll back and resume, the defaults from the admin console.
  - **What D292 left to the window.** Follow a git repository… is the
    import form without the Name field plus What changes, from the attach's
    dry run, and Follow sends that dry run's `checkpoint` and `seq`, so the
    tile follows exactly what was shown. An editable deployment's row says
    how its files stand to the import in a few words (each its own element),
    its page the sentences with the git commands to copy; the add's
    question starts with the fill. After Stop following one line names what
    `main` keeps running beside the act that makes it plain again (Resume,
    or Attach when live reload is on another deployment). An editor tab
    opened read-only reads its file whole again once the folder is filled:
    the same bytes answer a conditional read with "unchanged".
- **D291 — A person's workspace agent proposes imports of tiles from git
  repositories, and their updates, as plan lines its person approves; it
  looks at repositories only through the web read (2026-12-07; the
  imported-tiles programme, spec §7).** internal/delegation importline.go
  (the kinds, their arguments, the lines an agent reads, the import's own
  refusals, `out`); internal/broker importline.go (the previews, the
  `ImportFacts` seam the integration fills), importsource.go (a stand-in
  reading of the source until `gitsrc.Parse` is wired); internal/server
  changeset_import.go (redaction, the stand-alone rule, holds, `out`), and
  the closed lists of plan.go, changeset.go, changeset_access.go; web
  `PLAN_KINDS`, `KIND_TAG`, `knows`, result words, `createdTiles`; the app's
  kind tables; the agent template's `repo_look`, `import_check` and the
  kinds in `plan_propose` / `admin_propose`.
  - **Three line kinds, no route.** `tile.import {source, name?, owner?,
    follow?}` (a plan's line, as `tile.create`), `import.update {tile,
    to?}`, `import.settings {tile, mode?, wait?, follow?, hold?}` — applied
    as the approving person through `POST /imports`, `/imports/update`,
    `/imports/settings`, the routes people use by hand, with their rights
    at Apply. They are "newer kinds": a client applies one only when its
    approve names it in `knows`, so an older app, which ticks any unblocked
    line, can't.
  - **xbind writes each line without dialing.** xbind's git runs on the
    host's network with the daemon's SSH key: a line that asked a
    repository would let an agent's text aim xbind at any host it can
    reach. So a line is written from its arguments and xbind's own records
    (what the tile runs, the versions its checks saw, the versions it ran,
    who manages it); xbind dials only for a person — their own session, or
    a line they approved, as them. The agent looks through `POST
    /delegate/web/fetch` (the workspace's web policy, public addresses
    only): `repo_look` reads GitHub's contents API and raw files, GitLab's
    and Gitea/Forgejo's APIs, framed as untrusted as `web_read` frames a
    page, and is offered only where the web is on. Without the web the
    agent still proposes an import of a source its person named.
  - **An import is outside code the agent chose** — unlike a template or a
    builtin's update, which are xbin's own content. So a `tile.import` line
    always carries `CODE: it runs that repository's code, and its later
    versions as they are published` (a pin: without the second clause —
    a warning must be true) and starts unticked on every review, and the
    clients also never pre-tick the kind whatever its warnings. It is
    personal or an admin's by the person's own creation rule, exactly as
    `tile.create` (`importCreateCheck` is /create's rule, clamped first).
    The agent's own credential stays refused on every route that creates or
    changes an import, as on `/git/import`; of the import routes only `POST
    /imports/check {install: false}` is the agent's (an act).
  - **It stands alone in its plan.** A later line naming the tile it makes
    — any string of its arguments that is the path, a path under it or a
    ref to it — is refused at the proposal: "import it first; plan the rest
    once it is there". The tile's manifest is known only after a fetch, and
    no line is written by dialing; describing bindings from a guess would
    put words in xbind's mouth.
  - **Updates and settings are a tile manager's**, personal for a person
    who manages the tile, "needs an admin" for anyone else, re-judged as
    the approver at Apply. An update names the exact commit and the one
    `main` runs (`expect`): a newer version seen, or `main` moved, makes the
    line stale, and the route refuses a call whose `expect` no longer
    holds. A version xbind held for a person carries `REVIEW:`; following
    something new carries `CODE:`.
  - **What the agent reads.** Of a line it could not apply (an admin's,
    needs an admin, blocked, failed), whoever the person is: its arguments'
    line, the flags, the result, `out`, and the import's own refusals —
    never xbind's line (versions a repository published), effects,
    warnings or a route's error, which may carry a repository's or a
    build's words. Of a line it could apply, xbind's line. `out`: `{path,
    pendingGrants}` for an import, `{tile, deploy, version, held?}` for an
    update, `{tile}` for settings.
  - **Departures from the spec, and why.** `tile.import` takes `owner?` as
    `tile.create` does (under the org-only policy a member with Create in
    several orgs could otherwise import nowhere). The import line ends "it
    follows the repository's default branch" where the spec's example says
    "branch main": the default branch's name is known only by dialing. The
    pin's warning drops "and its later versions as they are published"
    (untrue of a pin). `tile.import` is refused in an `admin_propose` set
    (a creation is a plan's line). A bare `@v1.2.3`-style ref reads as a pin
    and any other name as a branch: the line can't ask which it is, so the
    call names `follow` explicitly, and the route refuses a tag that isn't
    one rather than following something the person didn't see.
  - **Wired to the real backend** (track W2, 2026-12-07): the source is
    `gitsrc.Parse`'s reading (importsource.go): the canonical spec of the
    one repository and folder the text names — for an address whose split
    only the host can tell (probes), the whole path as gitsrc writes it,
    which probes the same way; more than five segments without `//` is
    refused with how to write it. A refusal is gitsrc's sentence with what
    it quotes of the text left out (an address may carry a credential).
    With no `@ref` the line says "it follows the repository's version
    tags, or its default branch when it has none" (spec §2.1's default,
    D289): which one is known only by dialing, so the line names both and
    sends no `follow`; `@main` a branch, `@latest` and `@<prefix>*` version
    tags, a tag-shaped ref (`v1.2.0`, `calendar-v1.2.0`) or 7–40 hex digits
    a pin — each sent as `follow`, so the route refuses what the repository
    doesn't bear out instead of following something else; `@v*` (the
    repository's own tags) is sent as the text's `@v*`, since a tags
    follow without a prefix asks the route to detect one. A browser
    address's ref is its first segment after `tree/`. **The line and the
    call come from one parsed value** (the security review of 2026-12-07,
    its 4): the call carries the canonical spec and the follow, never the
    agent's text; the line names the host first and in full — any source
    but plain https as `host/path//folder (over ssh, as user u)` — so an
    ssh user (`github.com@evil.example:acme/x`) never reads as the host; a
    source that still holds an `@` after the reading is blocked; a commit
    pin reads "pinned to commit 3f2a1c9", warned `CODE:` as any import. A
    table of hostile sources holds what the line shows to what gitsrc
    reads from the call (TestImportLineShowsWhatTheRouteDials). A settings
    line that may install at once (resume, notify to auto, a shorter wait,
    with a newer version seen) is warned `CODE:` with that version and so
    starts unticked (its 8). Boot's wiring is tested through the boot steps
    (TestBootWiresTheImportLines; its 9). `ImportFacts`
    (importfacts.go, wired in boot): the plane's record and judgement of
    the person (`MayManageImport`, `MayAttachImport`), the update
    service's state, the deploy log's versions, the workspace defaults.
  - **The rows.** `GET /delegate/updates` gains `imports`: the person's own
    `GET /imports` items of tiles they may write (a reader gets no row: its
    item says nothing of updates) whose updates need someone — a newer
    version, held, failed, waiting for a person, or three checks in a row
    that couldn't reach the repository (the alert's rule) — held to the
    agent's gates as every row, each with xbind's next line (`line`):
    `import.update {tile}`, or `import.settings {tile, hold: false}` for
    held updates with nothing newer, `why` when the line needs an admin;
    `check` when nothing can be proposed. `GET /delegate/tile` gains
    `import`: the source and version for any reader, the updates' state
    for the write audience.
  - **Two more kinds: `import.attach {tile, source, follow?}` and
    `import.detach {tile}`** (spec §1a). Attach is outside code the agent
    chose, like an import: warned `CODE:`, never pre-ticked, a tile
    manager's. Written without dialing, its line can't say whether the
    repository's version is what `main` runs (only a fetch can), so it
    doesn't. It is applied as two calls as the approver: `POST
    /imports/attach`'s dry run, then the act naming the `checkpoint` and
    `seq` the dry run answered — what a protected `main` requires (an
    attach there names what was reviewed), and everywhere what keeps a
    repository that moved between the two from putting other code on
    `main`. The dry run is the approver's own look, made as they apply.
    Detach brings no code: no warning, a manager's, its line says what the
    tile keeps running and that a never-filled folder is filled first.
    Both are newer kinds; `out` `{tile, deploy}` and `{tile}`.
  - **The agent's check** (`POST /imports/check`) is an act — audited,
    counted in the agent's rate limit — that only looks whatever it sends;
    every other `/imports` write, attach included, is never delegated, and
    `GET /imports/resolve` is refused to it (tested end to end).
  - **The lines start ticked (2026-12-07, D294; the owner, of "the agent's
    import line starts unticked": "preselect, one click is sacred").** An
    import, a follow of a repository and a settings line that may install
    say what they bring in as before (`CODE: …`), but as a **note** — the
    item's new `notes`, xbind's words in a warning's form that the review
    shows on the line in a note's quiet tag — and no longer as a warning,
    which unticks: every one of them starts ticked, the person's Apply is
    the import, they can untick it, and the agent reads "left out by your
    person" of a line they did. The clients' second rule (`NEVER_TICKED`
    on the web, `neverTicked` in the app: the import and the follow never
    pre-ticked whatever they carried) is gone with it. Warnings and their
    rule are unchanged: an update xbind held for a person still carries
    `REVIEW:` and starts unticked, and access lines untick as before. A
    client that doesn't read `notes` shows such a line ticked without the
    sentence; none released knows these kinds (they are newer kinds an
    Apply names in `knows`). The tests that asserted "starts unticked"
    assert the note and the tick (broker, web, app, the agent template's
    evals, the harness's importAgent, which now applies with one click and
    then leaves a line of a second plan out and reads its card).
- **D292 — An imported tile is changed in an editable deployment whose
  work tree is a git repository of the import's own commits; an existing
  tile becomes an imported one in place, in one record commit**
  (2026-12-07; the owner: "It should be in scope to allow switching an
  existing tile into imported tile and imported into non-imported";
  builder page `docs/imported-tiles.md` §Changing an imported tile, wire
  `docs/protocol/imports.md`).
  - **The import's versions are a chain of commits in the checkpoint
    store.** Each version an import records keeps its carrier commit
    (D288). The chain is those commits in the order main ran them: the
    first is the carrier itself; every later one is its carrier with one
    line more, `parent <the import commit of the version main ran
    before>`, and not a byte else — so the same versions installed in the
    same order make the same commit ids in any workspace, and a work tree
    made in one merges cleanly with the history of another. One ref,
    `refs/xbin/import/main`, names the import commit of the version main
    runs; GC deletes only the refs it lists, so the chain stays.
    Rejected: commits made at install time with xbind's clock and name
    (ids would differ per workspace and per reinstall), and a ref per
    version (unbounded refs, and nothing says which one main runs).
  - **The head converges; no operation moves it by hand.** Every refresh
    of an imported tile's view repository first asks the store to make the
    head name the record's current version: nothing to do when it does; a
    version the chain already holds behind the head — main was rolled
    back — moves the head back to that commit, and the next version's
    parent is that one; any other version is a new commit on the head. So
    an install's swap, a version whose tree main already ran, a creation
    and an attach need no hook each, a refresh that failed is made up by
    the next, and an import made before the chain existed gets one when
    it is first needed. A roll back therefore rewinds `import/main` (a
    session's refspec forces it); a work tree that merged the version main
    left keeps it, which is git's truth.
  - **The chain is not bounded, and a purge cuts it.** It holds every
    version's tree, as a clone of the repository's folder would; the
    store's retention (20 roll-back targets, 24 hours) doesn't apply to
    it. Accepted for source-sized folders; a cut (a shallow boundary in
    the store) is where a bound would go if a tile's versions carry large
    binaries. A purge of a checkpoint the chain holds deletes the head —
    its commits would keep the purged tree's objects — and the next
    refresh starts a chain at the version main runs; a work tree made
    from the old chain is then linked as an adopted one is. Stop
    following deletes the head too: nothing is served as `import/main`
    for a tile that isn't imported.
  - **`import/main` is a second branch of the xbin-deploy remote.** The
    view repository serves the head, with the chain behind it, as
    `refs/heads/import/main`, only when the plane names it (a store left
    by a removed tile never lends its head to a new one). A session's git
    configuration maps it to `refs/import/main` with a second fetch
    refspec, given to every session of a tile with a deployment record,
    imported or not: it matches nothing where no import is served, and a
    terminal opened before its tile followed a repository still fetches
    it. Who may fetch is the remote's rule (D119g), unchanged.
  - **Filling the work tree reads the view repository, never the store.**
    The first deployment that reads the work tree of a never-filled
    import fills the tile's directory: the files of the version main
    runs, byte for byte (in-tree `.gitattributes` say nothing during that
    one checkout, as where main's files are extracted), in a git
    repository on branch `main` whose tip is the import commit the remote
    serves. The run has the tile's directory read-write and the view
    repository read-only. The store was rejected as its source: it holds
    every checkpoint of the tile, ignored files included, and a run that
    writes where the tile's writers write must be given nothing they
    couldn't fetch. The run works in a directory of its own inside the
    tile's and moves the result into place at the end, so a run that
    fails leaves the directory empty and a killed one leaves only that
    directory, which the next removes. Nothing dials out.
  - **The repository holds the import's whole chain, not one commit.**
    The spec asked for a repository "whose only commit is that version's
    import commit"; that is what a tile filled at its first version gets.
    One filled later has the earlier versions behind its tip, because the
    tip must be the commit the remote serves and that commit has parents.
    A shallow repository was rejected: git's dumb-HTTP fetch and `bx
    import upstream`'s replay (the work tree's objects as an alternate)
    both read past a shallow boundary.
  - **The directory must hold nothing.** xbind puts nothing into a
    never-filled import's directory (D288), so anything there is
    somebody's: the fill is refused, naming up to five entries (409,
    refusal `not-empty`), rather than written around. `import.seeded` is
    committed once the files are there; then the add runs as on any tile.
    An add that fails after the fill leaves the files — they are the
    person's — and its answer says so. A dry run fills nothing and says it
    would (`impact.fills`).
  - **Stop following fills a never-filled import first**, the same way,
    so the tile it leaves is one with files; a directory with somebody's
    files refuses the detach, with the import as it was.
  - **How a work tree stands to its import is computed when asked.**
    `GET /imports?tile=` answers `workTree: {seeded, adopted?, linked,
    base?, ahead, behind, dirty}` from one read of the chain in the store
    and three confined, read-only git runs in the tile's repository; the
    store is never shown to a git that reads the tile's own
    configuration (the chain's commit ids travel as plain ids). The
    counts stop at 100. The listing of every import carries only the
    record's word (`seeded`, `adopted`): nothing is computed per tile on a
    listing, and nothing on a timer.
  - **An existing tile follows a repository in one record commit, where
    the deploy's swap commits.** `POST /imports/attach` deploys the
    version's checkpoint to main through the usual build, health check
    and swap, and the record changes once: main's pointer, live reload
    leaving main when it followed it, and `import`, with `seeded: {commit:
    ""}` — the tile's own files, adopted, never rewritten. Every other
    move off the work tree writes its pointer at the request (D119e), and
    marks it failed when the deploy fails; here that would leave a tile
    half converted, so until the swap the record is untouched and saves
    are held off by the mark those moves use, released with the attempt —
    a deploy that fails catches the work tree up. For a tile without a
    record this needs two exceptions, both in memory and both ended with
    the attempt: the checkpoint being deployed may be materialized though
    no record governs the tile, and the attempt is found by its id though
    the tile has no deploy log (`GET /deployments/log?id=`). What a failed
    attach made is taken back: the stage, and the store it created.
  - **Who, and how it is reviewed.** A tile manager in their own session;
    never the admin tile's frame, a terminal or agent token, or a
    person's agent (the route is on the never-list: it runs a
    repository's code). Judged before anything dials out. The lock
    refuses a tile that already follows a repository. A tile that must
    keep one deployment (workspace chrome, a holder of an xbin grant, a
    name with `+`) is refused: it could never have the editable
    deployment an imported tile is changed through. The dry run answers
    whether the repository's version is exactly what main runs — tree ids
    where main is pinned, a capture of the work tree where a record
    exists, and `same: null` for a tile without deployments, which a dry
    run never opts in (D119c). `expect` and `seq` name what was reviewed;
    they are required only on a protected primary, as for any code move
    onto one — an attach is a manager's act already, and the body names
    its source.
  - **`bx import upstream` is git's act, not xbind's** (the earlier part
    of this decision): the commits since the newest import commit HEAD
    descends from are rebuilt with `commit-tree` onto the repository's
    commit that import commit names — under the folder, with authors,
    dates and messages kept, so a rerun extends the branch it pushed —
    and pushed as a branch with the person's own git and credentials,
    never forced; a history with merges goes as one commit; `--patch`
    writes the series offline. It reads the source and the base from the
    import commit's trailers and calls no API, so it works for a tile
    that stopped following too.
  - **Left open.** A bound on the chain; a restore that rebuilds a store
    (D288); an attach interrupted by xbind stopping leaves the stage, and
    for a tile without a record the store it made, as inert leftovers of
    the path; the standing's `ahead` counts an import commit of a version
    main was rolled back from.
- **D293 — Imported tiles after their two security reviews: the lock
  survives its owner, a pin names a published version, a review binds a
  commit, and a hostile repository is bounded** (2026-12-07; two
  independent reviews of D288–D292 before release — who may do what, and
  what a hostile git remote can do; builder page `docs/imported-tiles.md`,
  wire `docs/protocol/imports.md`).
  - **Deleting an account carries its tiles' deployment records with it.**
    A record belongs to the tile whose owner it names (D119i), and a
    transfer rewrites it before the owner store moves; deleting the
    owner's account moved the store alone, so every record of theirs read
    as another owner's and was ignored: a pinned or protected primary
    followed its work tree again, and an imported tile lost its lock and
    ran whatever was in its folder (the review's reproduction). `DELETE
    /users/<id>` now rewrites each orphaned tile's record to the
    workspace's, under the transfers' mutex, before the store's delete — for
    every tile with a record, imported or not — and stops with nothing
    deleted when one can't be rewritten. No other path moves a tile's owner
    without it: the owner store has two writers of its owner table
    (`SetOwner`, `Delete`); creation resets the path's record first, an
    organisation is not deleted while it owns tiles, a restore installs no
    record.
  - **An imported tile's record made for another owner holds the tile.**
    The defence behind that, for an owner store that moved while this
    xbind wasn't the one moving it (an older xbind, a `users.json` put
    back): such a record used to be ignored — the zero state, the work
    tree — which for an imported tile is exactly the code the lock keeps
    off `main`. The index answers it as held instead, with the machinery a
    record of a newer schema already uses: nothing starts, `/c/` and
    `/api/` answer 503 with the sentence, every write answers 409, the
    registry composes no surface. A record that isn't an import's is
    ignored as before: a tile in the wild whose owner was deleted long ago
    runs its work tree today, and holding it at an upgrade would take a
    working tile down (the compatibility rule); a protected primary is
    therefore not held either — the root cause is fixed for both, the
    hold is the import's alone. Recovery had no route (the plans' "an
    admin adopts or clears it" was never built; the docs said "until an
    admin removes it"): a **workspace admin's transfer** of the tile — to
    any owner, the one it has too; in their own session or the admin
    tile's frame — now binds such a record to the tile before the move
    (`AdoptDeploymentRecord`). Nobody else's transfer does: for the tile's
    own owner a record another owner left at the path is someone else's.
    Rejected: a new adopt/clear route (surface, tables and UI for a state
    no path reaches any more); adopting on any transfer.
  - **A commit named by its id is a version only while the repository
    publishes it.** A pin on a full commit id was installed as typed
    (the review's second reproduction: a commit only `refs/pull/1/head`
    names, fetched by id through the repository's own address and shown as
    "pinned at <sha>" of it — on the large hosts any commit of the fork
    network works). `internal/gitsrc` now asks, wherever such a commit is
    named — Resolve (whole or abbreviated), Heads, Publishes and the fetch
    itself, so no caller installs one by forgetting to ask: HEAD, a branch
    or a tag names it (one ls-remote of `HEAD refs/heads/* refs/tags/*`;
    other namespaces are never asked for), or it is at most 1000 commits
    behind the default branch's head (the bound Publishes had for a
    branch; a fetch of commits alone into a stage). Else `ErrNoRef` with
    `ErrUnpublished` and a sentence that says what to pin. A commit behind
    the tip of a branch that isn't the default is refused too: a pin
    records one name, so there is nowhere to say which branch it is of —
    the sentence says to follow that branch. A fetch for a pin brings the
    pinned commit and no other. A pinned commit that a force-push took
    away is no longer published: the tile keeps running it (a pin never
    moves, and the timer never checks one), and a person's check records
    the sentence in `state.check.error` instead of passing.
  - **A review binds a whole commit id.** `POST /imports/attach`'s act
    resolved and fetched again and compared only `expect`, the dry run's
    checkpoint id cut to seven hex digits: a host that serves another
    tree whose id starts the same (28 bits) would have had it deployed,
    onto a protected primary too. The dry run now answers `commit`, and
    the act takes it: the repository must name that very commit when the
    act runs (409 `moved` otherwise — the person looks again; installing
    an older commit than the source names now would need the tag that
    named it and be overtaken by the next check anyway), and the plane
    refuses a fetched version that is another commit. On a protected
    primary `commit` and `seq` are required; `expect` stays accepted and
    compared, for what `bx` and the panel send, and is no longer what the
    review rests on. The same look at the other reviewed acts: `POST
    /imports/update {to}` and `/imports/fetch {commit}` read seven or more
    hex digits as "the newest version seen that starts so", so a second
    version made to start like the reviewed one would have been installed
    in its place; digits that name two of the versions an act could mean
    (seen, or ran) are now refused — a whole id, which is what `GET
    /imports`, `bx` and the panel carry, always names one. `expect` on
    update names the version main runs, which xbind installed itself.
  - **A GET that dials answers only a request a browser wasn't made to
    send; every dial a person makes is counted and takes a shared slot.**
    `GET /imports/resolve` (and `GET /git/remote-info` before it) runs git
    on the host's network with the daemon's ssh key against an address in
    its query. A cross-site top-level navigation carries the SameSite=Lax
    session cookie, and `auth.TileContext` lets navigations through, so any
    page could make a signed-in person's xbind dial where it chose (a blind
    SSRF). The route stays a GET (the dialog and `bx` call it), and the
    rule is on the credential (`dialgate.go`): a navigation is refused for
    everyone; a request whose only credential is the browser's cookie must
    carry `Sec-Fetch-Site: same-origin` — absent metadata is refused too,
    since a browser that sends none gives a forged navigation and the
    page's own fetch the same shape (the cost: such a browser, pre-2023,
    loses the two look-ups with its cookie; `auth.TileContext` fails open
    there, and a dial was judged not worth the guess); a bearer or a frame
    token is no ambient credential and is judged by its authority alone
    (a sandboxed tile's frame is cross-site by construction); `--no-auth`
    refuses only metadata that says another origin. Rejected: making it a
    POST (the UI and `bx` already call the GET; a POST from a form
    navigation needs the same judgement). The empty-source question dials
    nothing and answers before the rule, so a page's probe for the route
    reads the same on every browser. Then the bound, for resolve, `POST
    /imports`, attach and remote-info: a per-person token bucket (12, one
    more every 5 s — a dialog that looks up as one types stays under it —
    and 2 at a time; 429 with `Retry-After` and when to try again), and one
    of the update service's four remote slots per dial
    (`imports.Service.DialSlot`), so the routes and the daily checks
    together never hold more than four git conversations; 503 `busy` when
    none frees in 20 s. `POST /git/import`'s clone is left as it was.
  - **A roll back's versions are those of the source the tile follows
    now.** `ImportRan` read the deploy log's installs whatever they were
    installed from, so after stop following and following another
    repository a roll back could name the first one's commit, which the
    second one's host may hand out (a fork shares its parent's commits).
    Each install's checkpoint keeps the source it was recorded from; only
    those whose spec and folder are the record's now are offered.
  - **A fill that can't finish takes back what it wrote, and only that.**
    The seeding moved its files into the tile's directory one by one with
    `mv -n`; a name that somebody wrote there meanwhile (a terminal on the
    tile or on the folder above) stopped it half way, with part of the
    files in place and its own directory left, and every later fill or
    detach then found the directory "not empty". Each entry is now moved
    only where nothing is and marked first (`.xbin-seed-<id>.m/<name>`);
    when one can't be moved, the entries already moved are removed by
    their marks — what the other one wrote is theirs and stays — and the
    answer is the not-empty refusal naming it. A run killed in that step
    leaves its marks, and the next run (and the look before it) reads
    them: what they name is the seeding's, not a stranger's.
  - **A check applies the policy only for a person's own session.** The
    check's rule is write access, which a tile's own terminal and
    coding-agent tokens pass while their person holds it; with install
    (the default) that check installed what was due. It could not choose
    the version, but it chose the moment — the wait counts from the first
    sight of a version, and with no wait the sight is the install — from
    inside the tile's sandbox, where the tile's own code and an agent run.
    Every other act that changes what an imported tile's `main` runs is a
    manager's in their own session; a check from a tile credential now
    only looks, as the workspace agent's does (`checkInstalls`), and its
    answer says so. The admin tile's frame under a person's login stands
    in for them, as for the acts it may do there. Nothing is lost: the
    daily check and a person's own apply the policy.
  - **Following a repository is judged before the tile is looked up.**
    `MayAttachImport` answered 404 for a path where nothing is before it
    judged the caller, so a stranger learned from it which paths hold a
    tile; every other imports route already answered a non-reader the
    same for an imported tile, a plain one and a path where nothing is.
    The authorisation test (`TestImportRoutesWhoMay`) now runs every route
    as seventeen kinds of caller, compares those three kinds of tile for
    each caller who may not read them, tries thirteen spellings of the
    path, lists with and without `?tile=`, imports for real, and holds
    every refusal to a snapshot of the records, the checker's state, the
    deploy logs, the stages, the alerts, the pushes, the events and the
    owners. What it found beyond those two: nothing; what it records as
    the platform's rule, unchanged: a tile's frame reads what the person
    driving it reads, so another tile's frame driven by a reader of an
    imported tile reads its source and version, as `GET /components`
    gives it.
  - **What a remote can make xbind keep is bounded, and a failed fetch
    leaves nothing.** A stage (`.xbin/imports/<key>.git`) is on the
    workspace's disk and the remote chooses how many bytes a fetch
    receives; time was the only bound (five minutes of a fast link), a git
    killed at it left the pack it was writing, nothing ever pruned a stage,
    and the service tried again every hour. Now: (1) one operation on a
    stage may add `2 × Caps.Bytes` (4 GiB) — the stage's `objects/pack` is
    listed once a second while a fetch runs (`fetch.unpackLimit=1` keeps
    everything received there) and the fetch is ended past it,
    `ErrTooLarge`; a stage that already holds more than that is emptied
    before use. (2) After a failed run what git left is removed
    (`tmp_*`, `incoming-*`, lock files), and an operation that fails
    removes its stage under its own lock. Removing was chosen over
    cleaning: a failed operation can leave whole packs of objects nobody
    asked for, a stage is only a cache, and "a Fetch returns a version or
    leaves no stage" is a rule one can check; the cost is one full fetch
    of a version after a failure. A version the checkpoint store then
    refuses removes the stage too. (3) The fallbacks are each for one
    thing: the shallow fetch after a partial one that didn't do, the
    deepened branch fetch only after "this host hands out no commit by
    its id", so the remote's error text selects the history download for
    that and nothing else; the unfiltered history Publishes falls back to
    stays (git 2.56's own server trips on a filtered shallow fetch), under
    the same budget. (4) A failed fetch — or a version the store refuses —
    climbs a ladder kept in the state file (`fetch`: 1 h, 4 h, then the
    tile's daily instant) for the tile, not the version, and a check that
    succeeds doesn't reset it: a repository that publishes an oversized
    version every hour gets one fetch a day. (5) A run that talks to a
    remote gets a cgroup leaf of its own (2 GiB memory, no swap, 256
    pids) where cgroups are enabled and tools run sandboxed. Left open:
    a direct run (no `--isolate`) has no leaf; index-pack's real memory
    use was reasoned, not measured.
  - **What is shown before an import is what runs: admission reads an
    imported version's trees as their bytes are, and a host that serves
    files is refused.** Resolve and the plan read `xbin.json` with `git
    cat-file <tree>:xbin.json`; a checkpoint is written out with
    `read-tree` and `checkout-index`. For a tree with two entries of one
    name the first takes the first and the second writes the last (the
    review's probe p3): the runtime, backend and partition mode that run
    need not be the ones shown. Such a tree can't come through a smart
    transport (`fetch.fsckObjects`), but git's dumb-HTTP walker checks
    nothing (probe p1: a tree holding `.git/config` arrived), and
    admission judged a listing, which shows a repeated or misplaced name
    as an ordinary path. So (1) `RecordImport`'s first run also prints
    every tree object of the version (`rev-list --filter=blob:none` into
    `cat-file --batch`) and `admitTrees` refuses, per tree, a name twice
    (a file and a folder too), entries out of git's order, an empty name
    or one holding `/`, `.`/`..`, every spelling of `.git` (case, HFS+'s
    ignored code points, NTFS's `git~1` and trailing dots, spaces and
    streams — git's own `is_hfs_dotgit`/`is_ntfs_dotgit`), a mode a
    checkpoint never holds, two names that differ only in case, and at
    the tile's top an `xbin.json`, `scope.json` or `native.js` that is a
    symbolic link — the registry follows a link that stays in the tree
    (`OpenBeneath`), the broker's look reads none, so the two would
    describe different tiles; the look now says "no tile" for it. The
    capture path is untouched: its trees are git's own. (2) Every fetch is
    a shallow one — the by-id fetch of a folder's objects gained
    `--depth=1`, and `fetch` refuses to run without it — which a host that
    serves files can't answer, and git says so before it asks for an
    object; the whole-history fallback and Publishes' unbounded history
    are gone, and the refusal is a sentence. Checked and found the same
    either way: a gitlink at `xbin.json` (no blob: "no tile", and admission
    refuses submodules), in-tree `.gitattributes` (silenced for the
    checkout), a manifest over 1 MiB (refused by the look).
  - **Imports reach public hosts unless an admin says otherwise; no
    redirect is followed; the far end's words are never shown.** xbind's
    git ran on the host's network for any host a person typed, followed
    the first redirect, and quoted git's first line — which for an error
    page is the page's own text, printed by git as `remote: …` (the
    review's probe p4: a public host redirected to an internal page whose
    body came back in the refusal) — and a recorded source is dialed again
    daily, unattended. Now: (1) `gitLine` skips `remote:` lines and git's
    `remote error:`, and answers a fixed phrase for the complaints of git
    that quote what it received; nothing the far end wrote reaches a
    sentence or a record. (2) `http.followRedirects=false` for every run:
    a repository that moved is typed again; the one retry is xbind's own
    guess of the same address with `.git` (GitLab redirects there), never
    the redirect's target. (3) A source whose host is not public —
    loopback, private, link-local, CGNAT, unspecified — is refused before
    anything is dialed, with a sentence naming the setting that allows it,
    the new workspace setting `imports.privateHosts` (default off; read at
    every run). Under `--isolate` the git of an https, http or git source
    runs on `confine.NetInternet`: an empty network namespace behind
    xbind's relay, which resolves names itself and connects to public
    addresses only, so neither a name that changes its answer nor
    anything else gets it inside (verified once, by hand, against a
    public host: ls-remote and fetch through the relay). Without
    isolation there is no sandbox to enforce it: the host is resolved
    first and refused when any address isn't public — weaker (a name can
    answer differently a moment later), said so in the docs. An ssh source
    stays on the host's network with the daemon's own key and
    known_hosts, the admin's provisioning, and is refused only for
    loopback. `POST /git/import` and `GET /git/remote-info` keep the reach
    they had: narrowing a released route is not this change's to decide.
    Left open: an ssh `Host` alias in the daemon's `~/.ssh/config` that
    points at the server itself isn't seen (xbind resolves the name it is
    given); without isolation curl still reads the daemon's `~/.netrc`
    and the ssh agent's socket passes through, as for every direct run.
  - **Three smaller ones.** The plane and the broker removed a stage with
    `os.RemoveAll`, under no lock, while a fetch could be writing into it:
    both now go through `gitsrc.Remote.RemoveStage` (the stage's lock,
    moved aside, then removed), waiting a bounded time for a holder and
    leaving a stage that stays held, which is only a cache. A direct
    (non-isolated) run ended at its output bound killed the tool alone,
    so what the tool had started held its pipes for five more seconds and
    lived on: the bound's end is the process group's, as a cancel's is
    (D78). And the sweep of temporary stages at a start took only those
    an hour old; it now runs where the source is made, before any route
    is served, and takes them all.
  - **`bx import upstream` trusts xbind's record, not a commit's
    trailers.** It took the newest commit with the import trailers for
    the import commit and pushed, with the person's credentials, to the
    address that commit named: any writer of the shared work tree could
    write such a commit. Three rules now. An import commit is one as
    `chainScript` makes them — the trailers, at most one parent, that
    parent an import commit, down to a commit without parents — and
    anything else carrying the trailers is one of the commits to send,
    named in the output; not "on HEAD's first-parent line", which the
    documented `git merge import/main` (the import commit is a merge's
    second parent) would break. A whole chain can still be forged (a
    parentless commit is anyone's to write, and it is exactly what a
    tile attached to a repository merges in), so the destination is held
    against `GET /imports?tile=`: when xbind answers and says another
    repository, or none, nothing is dialed and nothing pushed without an
    explicit `--to`, `--yes` or not, and with `--to` the unconfirmed
    address is never dialed. When xbind doesn't answer, the commit's
    word stands, as before — bx works without a daemon — and the
    destination is printed before the push either way. Third, every git
    run in the work tree has `core.fsmonitor=false` and
    `core.hooksPath=/dev/null`, and `git status` (the one run that reads
    the files) has the content filters the repository's own
    configuration defines switched off: all three ran as the person
    (verified: a planted monitor and a planted clean filter both ran).
    `templatemerge.go`'s three git runs were checked and left: none reads
    the index or runs a hook, and they run inside the person's own `git
    merge`, which has read that configuration already.
  - **What people meet of it, in the shell, the window and the console.**
    The routes now refuse what the UI used to send unasked, so the UI was
    made to stay inside them rather than to explain more refusals. (1) A
    dialog's look-up (`web/import-model.js` `Lookup`) asks at once on a
    paste or Enter, after 700 ms of quiet while a person types (400 ms
    let a slow typist make a look-up per key), and spends at most half of
    the person's budget by itself — 6 at once, one more every 5 s, against
    xbind's 12 and 5 s — so what they ask themselves still goes; a look-up
    or a dry run superseded is aborted, which ends it in xbind and keeps
    them under its two at a time. After a 429 or a 503 the dialog says
    xbind's sentence and asks again by itself once `retryAfter` has
    passed, the field unchanged — the act itself (Import, Follow) never
    repeats on its own. (2) Follow's `409 moved` looks again — the card
    and What changes for the version named now, a line saying the
    repository moved on — and waits for the person: following what they
    didn't see is what the binding was for. (3) A refusal of a private
    host gets one line more for a workspace admin, where the switch is,
    and a button to it: the shell takes a new window event,
    `bx-open-tile {tile, at}` (cancelable; `{probe}` asks only), and
    lands on `tiles/admin` at `#settings/imports` as a link does; an older
    shell doesn't take it and the line stays words. Told apart by the
    sentence naming `imports.privateHosts` — the routes answer
    `refusal: "unreachable"` for it as for any host they can't reach.
    (4) The console's switch is saved alone, `{imports: {privateHosts}}`:
    an xbind from before it refuses a key it doesn't know, so the
    defaults' PUT never carries it, and the switch is drawn only when
    xbind's `import-model.js` has its words. (5) `state.fetch` is a
    Fetching row, and a version waiting installs, as the item's state
    reads, no sooner than `state.fetch.next` — `next.installsAt` alone
    said "Installing…" for an hour. (6) Resume live reload on an imported
    tile is judged per deployment when the caller-level refusal is the
    lock's (`refusal: "imported"`, judged for `main`): that deployment's
    own `attach`, as the daemon and `bx` (510212f80) judge it.
- **D294 — Imported tiles' defaults, as the owner set them: updates wait a
  day, and the agent's import lines start ticked** (2026-12-07; the owner,
  of the two open choices of D288–D293: "'The default for new
  workspaces: install at once, or wait a day?' -> default to 1 day behind;
  'The agent's import line starts unticked' -> preselect, one click is
  sacred"; spec-2 of the gitimport plan).
  - **A day's wait.** `wssettings.DefaultImports` and
    `imports.DefaultPolicy` are `{auto, 24h, 24h}`: a version installs by
    itself a day after this workspace first saw it (D289's clock), time to
    notice a bad release. `importsFailSafe` is unchanged (notify). What is
    immediate stays so: an import's first version, a follow of a
    repository and a change of what an import follows install at once (they
    are a person's act and never went through the wait), and so do a
    person's Update now and a roll back; a tile's or the workspace's `wait:
    0s` means at once. Every place that said the default follows — the
    broker's lines (`importDefaults`), the admin console's fallback, the
    docs — and the web's words no longer read a wait xbind didn't give as
    "at once" (`updatesSentence`, `defaultWords`, `createSentence` say
    nothing of the wait then; `policyForm` starts a tile's own wait on the
    workspace's, else `DEFAULT_WAIT`). The tests about installing set `0s`
    and say why; the ones about the default assert the day, and one drives
    a fresh workspace's import on the fake clock: seen at its daily check,
    `next.installsAt` that sight + 24 h, nothing a second before, installed
    then (`TestServiceDefaultWaitsADay`). The harness's importJourney sees
    the release wait its day ("It installs by itself in 1 day"), then gives
    the tile a wait of none and watches it install.
  - **The agent's lines start ticked** — D291's dated paragraph says how:
    a change set item's `notes` (`ChangePreview.Notes`, the SDK's
    `ChangeSetItem.Notes`) carry what xbind says of a line that must not
    untick it. The smallest honest mechanism: the warning's form, so every
    client parses it with the code it has, and a field of its own, so the
    rule "a warning unticks" stays one rule. Notes are part of what the
    person was shown (`changeBasis`, only when there are any, so no other
    line's basis moved) and are redacted from the agent wherever warnings
    are. The review draws them where warnings go, a neutral tag and muted
    text (web `bx-agent-changes.js`, the app's `AgentChangeSet.swift`);
    the agent tile's backend reads them into its text as `NOTE:`.

- **D295 — Where an import may be fetched from: the hosts an admin allows,
  one by one; encrypted transports otherwise; and the same host rule on the
  older git routes** (2026-12-07; the owner's answers to D293's open
  points; builder page `docs/imported-tiles.md` §Which hosts, wire
  `docs/protocol/imports.md` §Routes that dial, settings
  `docs/protocol/workspace.md`, migration note
  `docs/changes/2026-12-07-git-private-hosts.md`). The owner's words:
  *"'Private hosts are refused unless an admin allows them' -> seems right,
  make sure it's possible to allow individual hosts"*; *"I'd follow go-mod
  semantics"*; *"'A browser rule on one released route' -> not entirely sure
  what that means but whatever is secure"*.
  - **The list: `imports.allowHosts`.** A workspace setting beside
    `imports.privateHosts` (which stays, and means every private host): at
    most 64 entries, each a host name, `*.name`, an IP address or a CIDR
    range, kept in one form (`wssettings.ParseAllowHost`: lower case,
    ASCII, no trailing dot; an address as netip writes it, an IPv4-mapped
    one as the IPv4 address; a range masked). Refused with a sentence
    naming what to write: an address with a scheme, a path or a user, a
    port ("it is allowed on every port"), a zone, a range of every address
    (`/0`), a numeric name a resolver would read as an address. A write
    replaces the list (the console and `bx` send it whole; `[]` clears
    it); a list that can't be read makes `imports` read as its fail-safe —
    no host allowed, private hosts off, updates told rather than installed
    — with the reason in Problems, as every field of the key. `GET
    /workspace-settings` shows it to **admins alone**: it names hosts of
    the server's own network, and every principal, an imported tile's own
    code included, reads that route. The PUT body's bound went from 4 KiB to
    32 KiB for 64 names of 253 bytes.
  - **What an entry allows** (`gitsrc` `listed`, tested before the rule):
    a **name** matches the source's host as typed — any case, a trailing
    dot, any port — and nothing else: not the names under it (`*.x` says
    that, and only that), not another name that resolves to the same
    address. An **address or range** matches an address **typed** inside
    it, never a name by what it resolves to (so since the review of
    2026-12-07; before, a name all of whose addresses were inside matched,
    and git resolved it again on the host's network). `localhost` is a name (and 127.0.0.1 by
    address). `webfetch.ParsePattern` checks a name's syntax;
    `webfetch.Pattern.Match` was not reused, because there a plain name
    also matches every name under it: the dialog's button says "Allow
    imports from git.lan" and must allow that host, not a tree of names —
    as Go's `GOINSECURE`/`GOPRIVATE` patterns name what they name.
  - **One rule, one function** (`internal/gitsrc/net.go`). `allowed(host,
    addrs)`: the list lists it, or `privateHosts` is on and it has an
    address that isn't public (what D293 refused is what that switch
    allows). `hostAllowed(host, addrs)`: allowed, or every address public
    (none counts as public: the dial finds nothing, or the relay judges) —
    the question every connection over https, http or git asks: a run's
    `reach`, the older routes' `Reach`, and each hop of a redirect xbind
    follows itself (the source-syntax track's, built beside this one). An allowed host runs on the **host's network** whatever its
    addresses and over any transport; one that isn't keeps D293's rule —
    refused before anything is dialed when an address isn't public, and
    under `--isolate` the relay. That now holds for a public host while
    `privateHosts` is on too (D293 ran everything on the host's network
    then): the switch is about private hosts. ssh keeps its rule — refused
    for the server itself unless allowed, else the daemon's key on the
    host's network. `Remote.PrivateHosts` keeps its shape (other tracks'
    tests set it) and `Remote.AllowHosts func() []string` is beside it,
    both read at every run.
  - **Encrypted transports only, as Go does** (rule 3). An `http://` or
    `git://` source is taken only for an allowed host — a private one while
    `privateHosts` is on is allowed — and otherwise refused before any dial:
    `502 unreachable`, marker `insecure`, `<address> isn't encrypted:
    anyone on the way to <host> could swap the code xbind then runs. Use
    https://…, or a workspace admin can allow <host> as it is (the
    workspace setting imports.allowHosts).` The list is what Go calls
    `GOINSECURE`. The UI harness's own git server (`http://127.0.0.1`, with
    `privateHosts` on) is the case that proves a private host goes
    through. A name that resolves to nothing is not private: its http is
    refused too.
  - **A marker of its own.** A source refused for its host is a
    `gitsrc.HostRefusal` (`Marker`, `Host`; it unwraps to `ErrPrivateHost`
    or `ErrInsecure`), and every route answers it with `marker`
    (`private-host`, `insecure`) and `host` beside the sentence — the
    look-ups, an import, attach, and the acts (`imports.ActError.Host`) —
    so the dialogs stop telling it by its words (W3's open point). A
    check's recorded sentence carried none, and the Source section read the
    host from the sentence there — until the review of 2026-12-07 (below):
    a recorded refusal now keeps the marker and the host as fields. The
    private-host sentence names the host and `imports.allowHosts`.
  - **One click for an admin.** Where a dialog — Create a new tile →
    Import from git, Follow a git repository…, the Source section — meets
    the private-host refusal, a workspace admin gets one button, **Allow
    imports from <host>**: it reads the list, writes it with the host added
    and looks again (a look-up, a dry run, or a check). Anyone else reads
    the sentence, which says who can. No button for `insecure`: the answer
    there is the https address, and allowing a public host in the clear is
    a decision for the console, not a click past an error. The admin
    console's Imported tiles section has the list (**Private hosts imports
    may reach**: rows with Remove, a field with Add, xbind's sentence under
    it when it refuses one) and **Allow every private host** under it; `bx
    import hosts [add|remove <host>]` (admins; prints the list after).
    The Source section's click checks again at once, and a check within 30
    s of another got that one's answer (D289's sharing): a check now serves
    later requests only while `privateHosts` and the list are what they were
    when it ran — the harness's click got the refusal back before.
  - **The older routes follow the host rule** (point 4, BREAKING with a
    migration note). `GET /git/remote-info` and `POST /git/import` ask the
    source's `Reach` — rule 2, not rule 3 — after their authority and the
    dial gate, before anything is dialed or a path made: the same 502 and
    marker; under `--isolate` an https, http or git address whose host
    isn't allowed is cloned on `confine.NetInternet` (the clone's confined
    run takes a network like any other: no larger change was needed). They
    keep `http://`, `git://` and git's own redirects. An xbind without the
    imports' source keeps the host's network.
  - **What stays weak, said rather than fixed** (as built; the review of
    2026-12-07 below closed most of it). Without `--isolate` a name
    is resolved once by xbind and again by git (D293's weaker mode). A name
    allowed for its **addresses** (a range entry) is likewise checked
    before git runs, and git — on the host's network, under `--isolate`
    too — resolves it again: a name whose answer changes in between reaches
    what it then names. An allowed **name** is trusted whatever it resolves
    to: that is the admin's word and the point of the list. Pinning git's
    connection to the checked addresses (curl's `http.curloptResolve`) was
    not done: it covers https and http only, not git:// or ssh, and the
    run's argv is where the sign-ins (built beside this) land at the merge.
  - Rejected: entries with a port (more to explain; a port says nothing
    about whose host it is); a name matching the names under it; a CIDR
    entry matching a name with any address inside; letting `privateHosts`
    take http from public hosts; a button for the insecure refusal; a
    per-tile list (a host is the workspace's network, not a tile's);
    showing the list to every reader of the settings.
  - **2026-12-07, after the review (V1).** The review found that an
    address Go's URL parser can't read (a stray `%`) had no host for the
    rule, which then answered the host's network: loopback, private ranges
    and a cloud's metadata address were dialed, under `--isolate` too, by
    the imports' routes and the older ones alike; that numeric spellings
    libc reads as this server (`127.1`, `2130706433`, `0x7f000001`) and the
    unspecified address passed ssh's "never this server", and "no address"
    counted as public; that a name allowed through a range was resolved
    twice; and that over ssh a server's banner reached sentences and
    records, and could plant the admin's one-click button through a
    recorded sentence. Now:
    - **One strict reader of a host** (`gitsrc.ReadHost`, `host.go`) for
      every rule — a run's, the older routes', the sign-ins' (`Dialed`),
      and the page and redirect checks of xbind's own requests. Fail
      closed: what it can't read whole is refused with a sentence, never
      dialed — a `%` not followed by two hex digits, more than one `@`
      before the host (ssh takes the host after the last), a `%` or a
      non-ASCII letter in the host, and a host whose last label is a
      number (all digits, or `0x…`) that isn't an IPv4 address netip prints
      back the same (the URL standard's rule). `Parse` refuses the same and
      holds itself to it: every address it hands out must read back through
      ReadHost as the host it read (`readsBack`; `TestParseReadsBack` over
      the shared vectors, `FuzzParseReadsBack`). The older routes answer
      400 with the sentence; what they took otherwise (a credential in an
      https address, schemes, ports) they take.
    - **"This server", in one place** (`thisServer`): loopback or
      unspecified, IPv4-mapped forms included — what ssh never reaches
      unless allowed.
    - **No address is no answer.** A run on the host's network (ssh always;
      https, http and git without isolation) whose host xbind's resolver
      finds no address for is refused, `xbind can't find <host>` (no
      marker), unless a name entry names it (an mDNS or container name);
      under isolation an https run goes through the relay as before. The
      older routes are held to it too.
    - **An address or range entry matches typed addresses only**; a name
      is allowed by a name or `*.` entry alone (the button adds the name).
      A run on the host's network for a host no name entry names dials
      what was checked: https and http get `-c
      http.curloptResolve=<host>:<port>:<addrs>` (verified with the sandbox
      image's git 2.53 and this machine's 2.56: a name this machine can't
      resolve reaches the checked address, and xbind resolves it once); an
      ssh run with a key xbind manages gets `-o HostName=<address> -o
      HostKeyAlias=<known_hosts name> -o CheckHostIP=no`. A run with the
      account's own `~/.ssh` is left alone (its config may alias the
      host); git:// is not pinned (its request names the host) and runs on
      the host's network only for an allowed host.
    - **The far end's words over ssh**: a line of an ssh run is shown only
      when it is one git or the ssh client say themselves (a short list,
      its variable parts constrained: the authentication methods ssh knows;
      a negotiation failure cut before the far end's offer); every ssh
      command line xbind builds for git has `-o LogLevel=ERROR` (not the
      parsed `-v` handshake). A check's and a fetch's refusal of a host is
      recorded with `marker` and `host` as fields of the state, and the one
      click reads those alone: the sentence parsing is gone.
    - **Defence in depth at the write**: `imports.allowHosts` is written
      by an admin in their own session or through the admin tile's frame
      for its person (the broker's `AdminFrameDriver`, handed to the
      server); a terminal, a coding agent, a frame or backend of a tile
      with the xbin admin grant and a view-as session — all of which the
      admin gate took — get 403. The other settings keep their gate. `bx
      import hosts add` works from bx signed in as the admin, not from a
      terminal.
      **2026-12-08: `imports.privateHosts` follows the same rule.** The
      fix above left the switch on the admin gate, and v0.3.91 shipped so:
      a tile's credential could not add one host to the list and could
      allow every private host at once, which made the list's gate moot.
      Any write of the switch, on or off, is now a person's
      (`TestAllowHostsAreWrittenByAPersonOnly`; migration note
      `docs/changes/2026-12-08-private-hosts-write.md`).

- **D296 — Sign-ins for private repositories: a token over https or an ssh
  key xbind makes, post-quantum where both ends take it, kept sealed and
  handed to git at the one place a run starts** (2026-12-07; the owner's
  answers to the round's questions, spec-2.md; builder page
  `docs/imported-tiles.md` §Private repositories, wire
  `docs/protocol/imports.md` §Sign-ins).
  - **The owner's words.** "'Private repositories use the server's own SSH
    key' -> also seems right, but allowing GH PATs (and/or similar
    mechanisms, but I think let's allow user/pass where PAT can be
    supplied should be supported) somehow, per workspace/tile would be
    nice; For workspace ssh keys default to some PQ keys, NSA recently
    released guidance that EC keys should no longer be supported secure."
  - **The facts it rests on** (checked 2026-12-07). The NSA's December 2026
    advisory no longer approves EdDSA or curves other than P-384/P-521; its
    interim list is RSA ≥ 3072 and ECDSA P-384, its target ML-DSA. OpenSSH
    10.6 has `ssh-mldsa44-ed25519`, on by default; this machine's ssh is
    10.6p1, the sandbox image's 10.2p1 (T4 raises it). A host says which
    key types it accepts in `server-sig-algs`; codeberg.org lists the hybrid
    (twice in one handshake), github.com and bitbucket.org list no
    post-quantum type, gitlab.com lists plain `ssh-mldsa-44/65/87` (another
    draft, not the hybrid). github.com, offered a key of a type it doesn't
    list, stops answering — so such a key is never offered.
  - **Two kinds, three scopes.** `token` (user name + token or password;
    "" is sent as `git`) and `ssh` (a key pair xbind makes). Workspace (an
    admin's: host and optional path prefix, whole segments, longest wins —
    so anyone who may import a tile imports from what it reaches, which the
    docs and the UI say), tile (whoever may change its import settings: its
    own runs, its host only; one per kind, the newest takes the place) and
    draft (whoever may import a tile, before it exists; its maker's alone,
    by id; `create`/`attach`/`settings` make it the tile's; an hour
    otherwise, swept when the store is touched). Authorisation reuses
    `mayImport`, `MayManageImport` and `IsAdmin`; a tile's credential, a
    workspace agent (`dNo`) and a read-only session never make, read or
    remove one; the admin tile's frame stands in for its person.
  - **One place decides, from the address dialed.** Who a run is for
    travels in its context (`gitsrc.WithScope`), never the secret;
    `Remote.git` asks `Remote.SignIns.Use(scope, url)` once, where a run
    that talks to a remote starts, and checks the answer again (kind fits
    the scheme, host equals the host dialed). The rule: the draft or tile
    sign-in named when host and kind fit, else the workspace's longest
    prefix, else none — https anonymous, ssh with the account's `~/.ssh`
    exactly as before. Never over http or git://, never to another host,
    never after a redirect (the helper is scoped to the host; verified by
    a test that forces git to follow one).
  - **How git gets it.** A token: `credential.https://<host>.helper` (after
    the `credential.helper=` reset) printing two environment variables of
    that run with printf; argv names the variables only. What git prints
    is scrubbed of the token, %-encoded and base64 forms (an echoed
    Authorization header) before anything reads it. A key: written with
    the trusted host keys into a 0700 directory of its own under xbind's
    runtime scratch (beside the sandboxes' launch directory, memory-backed;
    0600 files, O_EXCL, no link followed), bound read-only into the
    sandbox under `--isolate`, removed after the run; the directory's
    parent is emptied at boot by one removal. ssh reads no config (`-F
    /dev/null`), offers that key alone, trusts those host keys alone, asks
    no agent. Under isolation the run's environment, the token in it,
    reaches the sandbox's init through the launch's spec file (0600, in
    xbind's private launch directory, removed when the run ends) — the
    same path every sandboxed run's environment takes.
  - **Post-quantum by default.** Making a key asks, confined, `ssh -Q key`
    and one handshake that offers no authentication (`server-sig-algs`,
    every occurrence, the exact name between commas), after scanning the
    host's keys (`ssh-keyscan`, every type, each line checked and written
    again). Both yes: `mldsa44-ed25519`; else RSA 4096 with why. The
    tile's own daily check asks an RSA key's host again, at most once a
    day per host, and the list says when it can be replaced.
  - **Storage and the vault.** Metadata in `data/imports/signins.json`
    (0600), secrets in a `vault.SealedMap` beside it (label
    `imports/signins`). Sealed or locked: lists work, making is refused, a
    run that needs one fails before it dials with the store's sentence —
    for an imported tile no failure of the source (no failed check, no
    alert, no growing back-off; `state.fetch.error`, a look within the
    hour). Every make, remove, attach, drop and use is in the audit log
    without the secret. Bounds: a token 4096 bytes, one line, no control
    character; a user name 256, no ":"; 200 workspace sign-ins, 20 drafts
    a person, 500 in all of at most 32 KiB each (below).
  - **Rejected.** A per-person token in the source's address (it would sit
    in records, logs and every reader's view, and D288 refuses a credential
    in an address already). A credential in argv (`-c http.extraHeader`,
    a URL with userinfo: every process on the host reads argv). Pinned
    host keys for the large hosts shipped with xbind (they rotate; the scan
    plus a person's comparison, and re-trust by naming the fingerprints, is
    what a host's own page asks of anyone). Hand-rolled key generation or
    signing in Go (ssh-keygen, confined, is what the host's own ssh
    accepts; xbind computes fingerprints only, a SHA-256 of the blob).
  - **Left open.** xbind has no move of a tile (a renamed directory is a
    new tile), so a tile's sign-in, keyed by path like its record and its
    state, has nothing to follow (`TileMoved` exists for one); a tile's
    sign-in goes when its import ends — stop following, or a tile made at
    its path — and a deleted tile's waits for that, unused. A creation at
    a removed import's path that is then refused puts the record back
    without the sign-in. A source can't change host today (attach refuses
    an imported tile), so `TileHost` has no caller yet. (A deleted tile's
    sign-in no longer waits: below.)
  - **What people meet of it** (the UI round, ui-2.md). One element,
    `web/bx-import-signin.js`, over pure words (`web/import-signin.js`):
    the import dialogs open it under a refusal that carries `needsSignIn`
    (its first kind decides the form), the Source section's Sign-in row
    opens it in place, the admin console adds a workspace's with it. The
    secret is read once into the request's body and its field emptied as
    the request leaves; the harness pass `importSignIn` checks it is in one
    request body and nowhere else in the page, its frames or xbind's log.
    The row reads structured fields, never the sentence: a failed check
    keeps `state.check.signin {needs?, refused?, hostKey?, unavailable?}`
    beside its words. A sign-in made, replaced or removed ends the 30 s
    sharing of the last check (`imports.Service.SignInChanged`): without
    it "Sign in…, then check" answered the check that had just said one
    was needed. An act's answer carries no `signin` (GET /imports adds it):
    the Source section keeps the one it had and reads the item again. The
    https flow is driven against the pass's own TLS git server, which the
    harness's `xbin_harness_gitca` build alone trusts (`GIT_SSL_CAINFO`
    from `XBIN_HARNESS_GIT_CAINFO`; a release has no such switch); the ssh
    flow against an sshd of the pass's own.
  - **2026-12-07, after the review (V1).** The review found that a tile's
    own credential (its terminal, a coding agent, its frame, in a tile with
    the xbin writer grant) could name its person's draft by `signin=`; that
    a vault set up again left every sign-in unusable for good, behind a
    secrets file nothing could replace; that a deleted tile's sign-in
    outlived it, listed and removable by nobody; that what the store reads
    back was never checked again (a hand-edited token with a newline
    reached git's credential helper); that every reader of a tile saw its
    sign-in's user name and fingerprint; that `server-sig-algs` was read
    from any line of `ssh -v`, the server's version string included; that
    two creates naming one draft left the second tile without it; and
    that the metadata file could outgrow its own read bound. Now:
    - `signin=` (resolve, create, attach, settings) is judged by the rule
      the sign-in routes judge by (`signInPerson`): a person's own session
      or the admin tile's frame for its person, else 403 with the routes'
      own sentence.
    - A secrets file that can't be opened (`vault.ErrMapUnreadable`): a
      list marks each sign-in `lost` with its sentence in `error`, a run
      says "make it again", removing works, and a make replaces the file
      (`SealedMap.Reset`). The LLM key store has the same wall and was left
      as it is (not this round's).
    - A tile sign-in lives while its tile has an import: the store drops
      it whenever it reads its file (`Options.Imported` — the plane's
      record, or an attach whose backend deploy hasn't committed yet; one
      in-memory lookup per entry, never a walk) and at every rescan
      (`SweepTiles`, which reads nothing while every tile it knows is
      there). `GET /imports/signins?all=1` lists every sign-in for admins,
      who remove any.
    - Everything read back is held to the bounds it was made under (id,
      kind, scope, maker, the host in `NormHost`'s form, prefix, user name;
      an ssh key's public half; known_hosts lines in xbind's own form alone
      — no marker, pattern or other host; the secret as `CleanToken` leaves
      it, or an OpenSSH private key file); an entry that fails is listed
      `broken` and never handed out.
    - `GET /imports`' item names the sign-in in full to who may change the
      tile's import settings, `{kind, scope}` to other callers; the
      `imports` event carries `{kind, scope}`.
    - `SigAlgs` reads the first line that starts as ssh prints the
      extension (`debug1: kex_ext_info_client_parse: server-sig-algs=<`).
    - The request that makes a tile with a draft claims it at its start
      (`Store.Claim`, in memory): a second is 409 `signin` before anything
      is made; a claimed draft doesn't expire under it.
    - The file holds at most 500 sign-ins of at most 32 KiB each (as
      written, indentation included) under a 16 MiB read bound (500 × 32
      KiB = 16 000 KiB): a make past either is refused with a sentence.
    - **The token under isolation stays in the launch file**, said where
      it is: `<runtime dir>/xbin-<id>/sbx/bx-spec-*.json`, 0600 in a 0700
      directory of xbind's account (systemd's RuntimeDirectory, else
      XDG_RUNTIME_DIR, else the temp directory), from the run's start to
      its end (25 s for a look-up, 5 minutes for a fetch), swept at the
      next start after a crash; in the system temp directory, unswept,
      only while the launch directory has gone missing. An inherited pipe
      was not built: the sandbox's environment travels through that file
      for every run, and the account that can read it can read xbind's
      memory too.
    - Asked of this round besides (the UI's Change… form): `GET
      /imports/resolve?tile=<path>` runs a look-up with that tile's scope,
      so its own sign-in applies; for who may change the tile's import
      settings, never a tile's credential.

- **D297 — Imported tiles' sources follow Go's module semantics: one
  short form in the field, the host asked where its repository ends, a
  repository that moved followed hop by hop** (2026-12-07; the owner's
  answers to round 1, spec-2 §D297; builder page `docs/imported-tiles.md`
  §Importing one and §Which hosts, wire `docs/protocol/imports.md`). The
  owner, on "two kinds of host are no longer imported from": *"I'd follow
  go-mod semantics and allow git/https .. .git paste on frontend that is
  normalised into gomod-ish path on frontend"*.
  - **One canonical form, `host/path[/folder][@ref]`, in the field.**
    `web/import-canonical.js` `canonicalSource` (re-exported by
    `import-model.js`) is Parse's canonical spec written in JS: a pasted
    `https://` or `git://` address, with or without `.git`, a trailing
    slash, `www.` on a known host, an upper-case host, becomes the text
    xbind records; known hosts drop `.git`, elsewhere `.git` or `//` stays
    where the repository ends. The create dialog and Follow a git
    repository… shape their field on a paste at once and when typing
    pauses (`Lookup`'s `shape` hook — never per key), the caret kept, the
    hint line saying `Shown the short way: …`, and the look-up asks for
    the short form. Left as typed: ssh and scp addresses, `http://`,
    browser addresses (xbind finds their branch and folder), anything with
    a query, a credential, a bracketed IPv6 host or a `git://` port (the
    daemon's, not https's), anything Parse refuses — xbind answers those
    with its own sentence. Go and JS are held to one table
    (`internal/gitsrc/testdata/canonical.json`): the Go test proves Parse
    reads every short form exactly as it reads what was typed (same
    repositories, folders, specs, ref), the JS test that the function
    answers the table and that a short form is a fixed point. Writing the
    table found a latent fault of D288's spec rule: a folder that starts
    like a page of its host (`github.com/acme/tiles//tree/x`), one holding
    a `.git` of its own, or a known host's path that isn't owner/repo was
    written without its `//` and read back as something else; the rule
    now keeps `//` there (`TestSpecReadsBack`). Two calls beyond the brief:
    an unmarked https path on an unknown host is shortened too — only its
    scheme, trailing slash and host case go, which Parse reads the same
    way (the table proves it) — rather than left alone; and a `git://`
    address becomes the https one (as spec-2 says) with a **Keep git://**
    button on the line, because the field would otherwise make a git://
    source on a host an admin allows impossible to type; the line
    is shown on every rewrite, not only the first, since it carries that
    way back. There was no third source field ("Change…" of the Source
    section changes what an import follows, by a select).
  - **Where the repository ends is asked as `go get` asks**
    (`internal/gitsrc/discover.go`). For a path on a host that isn't a
    known one, typed without `.git` or `//` (`Candidate.discover`),
    Resolve first reads `https://<path>?go-get=1` by Go's own rules,
    ported from `cmd/go/internal/vcs`: the tags before `</head>`/`<body>`,
    read leniently; 3 or 4 fields (Go 1.25's subdirectory); one tag whose
    prefix is the path or its leading whole segments; a shorter prefix
    confirmed by its own page (Go's guard against `uni.edu/bob` speaking
    for `uni.edu`); a subdirectory without a leading `/` or `-`; XML
    prologs in UTF-8 or ASCII only, as Go. Then xbind's own: `mod` is
    ignored, the vcs must be git, the repository an `https://` address
    Parse reads as one repository, on a host `reach` lets imports reach.
    The source's spec is the path as typed (a vanity path stays what
    people read), its `url` the repository's, its folder the
    subdirectory and the rest. Any failure — no page, no tag, another
    path's tag, a slow or huge page, a hop of its redirects that isn't
    https or isn't a host xbind may dial — is no answer: the probes run
    as before (discovery widens and shortens, it never fails a look-up
    that worked before). The exception is a page that names a repository
    on a host imports may not reach: that is the answer, `The page at X
    names its repository at Y, which is not a host imports may reach. …`
    (`ErrPrivateHost` kept, so the dialogs' admin line and the allow
    list's marker find it). A discovered repository git then can't read is
    reported as git's failure, not probed around: the page was the host's
    word. It counts as part of the one dial its look-up already is.
  - **xbind's own requests** (`internal/gitsrc/web.go`): the page and a
    move's hops are not git's, so they get a client of their own — no
    proxy from the environment, no cookie jar, no credential, no redirect
    followed by the client (each hop is judged by its caller), at most
    1 MiB read, 10 s, 64 KiB of headers. Every connection is judged
    twice: the host's name and every address it resolves to before
    anything is dialed, then the address the socket actually connects to
    in the dialer's `Control`. The judge is one seam, `Remote.mayDial(host,
    addrs)` — today "private hosts allowed, or every address public" —
    whose body the allow list's `hostAllowed` (built beside this, round
    2) replaces at the merge. Rejected: `internal/webfetch`'s `Fetcher` —
    its `Fetch` turns a body into text
    and its address rule is the workspace agent's (public addresses only,
    the host's own refused, no notion of an allowed name), and its `Dial`
    judges an address without the name an allow list is about.
  - **A repository that moved is followed by xbind, hop by hop**
    (`internal/gitsrc/moved.go`). git's `http.followRedirects` stays
    false: D293 turned it off because a far end could aim the daemon at
    an internal host and git would print its error page. When a run
    reports a redirect, xbind asks what git asked, `GET
    <url>/info/refs?service=git-upload-pack`, itself, reads the status
    and `Location` and never the body, and takes the address in front of
    `/info/refs?service=git-upload-pack` (git's own rule for a redirect it
    follows; any other shape is "isn't a git repository's"), which Parse
    must read as one repository. At most 5 hops; each over https — an
    `http://` address may stay `http://` on its own host, which is no less
    safe than what was typed (round 2 admits such a source only on an
    allowed host); each host through `reach`; none twice. Then git runs
    again on the final address, redirects still off. `talk` is the one
    place every run that talks to a remote goes through (`lsRemote` and
    `fetch`: the probes, Resolve, Heads — the daily check of a renamed
    repository works — Fetch, Publishes, pins), and an operation
    (`withMoves`) follows once for all its runs. Not a cache across
    operations: the next operation asks again, so a redirect that changes,
    or a host rule an admin changes, is seen at once. The record keeps the
    address typed; `Resolved.MovedTo`/`Heads.MovedTo` say where it answers
    now, which the resolve answer and the import's item (`movedTo`, from
    `state.movedTo`, the last check's word) carry, and the Source section
    (a quiet line under Repository), the dialogs' card and `bx import
    status` say. D293's one retry with `.git` is a case of this: a move
    that only puts `.git` on the address on the same host records the
    source by that name, as before, and is not called a move. What can't
    be followed keeps the redirect's sentence with why (more than 5 hops;
    a hop over http or another scheme; a hop into this server's network,
    in the host rule's own words; a circle; a `Location` of another
    shape; a host that doesn't redirect xbind's own request). The final
    address is what the run is handed (`run.net`), so the sign-ins' rule
    (round 2) that a sign-in goes only to the host it was made for is
    judged where git is started, against the address actually dialed;
    xbind's own hop requests carry no credential at all. Rejected:
    `followRedirects=initial` (git would follow where the far end says,
    unjudged); following in Resolve alone (the daily check of a renamed
    repository would fail).
  - **Hosts that serve plain files stay refused — unlike Go.** `go get`
    fetches from a "dumb" HTTP git host; xbind doesn't, because git
    checks nothing of what such a host sends (no `fsck`), which is how a
    tree other than the one the dialog showed got in during the review
    (D293). Its sentence no longer says "https or ssh" — an ssh key is the
    server admin's to give — but to import from an address a git server
    answers for, or to ask whoever runs the host. Other things Go does
    that xbind doesn't: insecure schemes on request (`GOINSECURE`) are
    the allow list of hosts instead (round 2); `mod` (a module proxy isn't
    a repository); vcs other than git.
  - **2026-12-07, after the second review of round 2** (V2,
    `review-r2-v2.md`, 14 findings; track F2). The review found that a
    moved repository was followed silently while the record kept the old
    name: an address somebody left can be registered again, and whoever
    registers it then feeds the tile code nobody looked at — installed
    unattended after the wait, with nothing said (and a workspace sign-in
    chosen by the final address could be steered at a private repository
    of the workspace's org). **Point 3 is now: xbind follows a redirect to
    look, never to install unseen, and a record never keeps an address
    that redirects** (this supersedes spec-2.md's point 3 and the
    paragraph above where they differ). A look-up (`Resolve`: the dry
    runs and acts of create and attach) follows the chain as built and
    answers where it ends — `source` that address in its canonical form,
    `movedFrom` what was typed — and that is what create and attach
    record. Every other operation on an import's own address (`Heads`,
    `Fetch`, `Publishes`; `talk` outside a look-up) follows the chain only
    to say where it leads and ends with `ErrMoved`: no git run, no
    sign-in, no fetch there. The service holds such an import
    (`state.moved {to, url, since, from}`): nothing installs (Candidate,
    Pending, Decide, and every act that would — Update, a changed follow,
    a fetch for the diff — refuse `repository-moved`), checks go on
    observing nothing as installable and starting no wait, and the
    managers are told once through the review's channel (alert and push
    `import-moved`). **Follow it there** is one act, `POST /imports/moved
    {tile, to}` under the dial gate, for who may change the tile's import
    settings: the chain resolved again must end at `to` (else 409 `moved`
    naming where it ends now, as attach's look-again), the new address
    must answer, and `deployments.MoveImport` rewrites the record's spec
    and URL alone — what it follows, the policy, a hold, the history
    kept — and keeps the old spec in `import.movedFrom` (at most 8, only
    MoveImport writes it), which `ImportRan` counts as the import's own so
    a roll back reaches what it ran there, and nothing else does; a tile
    sign-in for the old host is dropped when the host changes
    (`gitauth.TileHost`, with a note). The old address answering by
    itself again while the move was never followed stays held (`again`)
    with its own sentence — someone else may hold that name now — and two
    acts: Follow the new address, or **Stay** (`{tile, stay: true}`, 409
    while it still redirects). A redirect that only puts `.git` on the same
    address is no move. `bx import status` says it, `bx import moved
    <tile> [--stay]` acts. Rejected: following and recording the move
    automatically on the first check (the record would follow whatever a
    redirect says from then on, the same hole one hop later); a "trust
    redirects" switch.
    The other findings, as decided: a host a page or a redirect named is
    refused with marker `named-host` and a sentence that says who named
    it, and no client offers the one-click allow for it (only for a host
    the person typed); "public" is one test, `webfetch.PublicAddr` (NAT64,
    6to4, Teredo, IPv4-compatible, site-local, reserved, benchmarking,
    documentation refused), at least as strict as the relay's; a far
    end's host reaches a sentence only when it reads as a host name; one
    look-up makes at most 12 requests of xbind's own and takes at most
    90 s, discovery, hops and their git runs together; POST /imports
    binds the commit the look-up showed (409 `moved`, the dialog and `bx
    import` look again); a named sign-in is judged by the address the
    look-up ended at; a host the Go-style form can't carry (no dot and no
    port, or a bracketed address) keeps its `https://` address as its spec
    (Go's and the JS rule alike, never suggesting `github.com/<host>`; the
    review's fuzz, rerun over 600k texts, reports no class), an `@` that names nothing is refused, and a
    known host's deeper path whose third segment is a page word keeps its
    `//`; an agent's import and follow lines are applied `exact` — the
    look-up must end on the repository the line showed, else 409
    `elsewhere` and the person goes to the create dialog — and the line
    says when the host may hand the repository elsewhere; a chosen line
    carrying notes needs the client's `knows: "notes"`. The numeric
    spellings of an address (`127.1`, `2130706433`) a page or a hop may
    name are the first review's strict host reader's (track F1); F2's
    tests for the far-end part skip on them until it lands.
  - **2026-12-07, the run against real hosts (`smoke-real-3.md`).** Asked
    directly, github.com and gitlab.com do not redirect git for a renamed
    repository: the old address answers 200 by itself (GitHub: two
    repositories renamed years ago; GitLab: one), and only the bare
    address without `.git` (GitLab) or `www.` (GitHub) redirects. So the
    rule above is for hosts that do redirect — a server that moved, a
    name that changed — and xbind does not see a rename on the two
    largest hosts at all; an old name taken later answers there with
    whatever its new holder publishes, as for every tool that names a
    repository by its address. What stands in the way is the day's wait
    and notify. Asking a host's own API whether a name still means the
    same repository is not built. docs/imported-tiles.md says this to the
    person who renames a repository. Also from that run: a look-up whose
    redirect ends on the same canonical name (`www.github.com` to
    `github.com`) records the address that answers and says nothing of a
    move.

- **D298 — An early loading indicator: drawn by theme.css on the page's
  undefined root element, its second line from a small module** (2026-12-08;
  the owner: "on slow links like 1Mbps some loading indicator loading early
  would be nice", and no compression work). At 1 Mbps the person looked at
  an empty page for ~20 s while the shell's 136-file module graph arrived.
  - **CSS, in `/vendor/theme.css`**, so every existing workspace gets it
    without a scaffold update (its root page links the sheet, and an
    upgrade never rewrites a workspace's scaffold, docs/compat.md): `bx-shell:not(:defined)`, and xbind's six pages' root elements as
    the body's child, draw a short accent bar (static under reduced motion)
    over "Loading the workspace…" ("Loading…" on xbind's pages), fixed and
    centred, from the first paint. The undefined shell takes the box and
    canvas colour its own `:host` has had since v0.3 (`display: block;
    height: 100vh`, `--bx-bg`), so nothing moves when it is defined, and
    the page no longer flashes the body's panel colour first. Type
    selectors only: a tile document using none of them never matches;
    xbind's pages' elements are scoped to the body's child because
    `<bx-agent-dock>` is also a part of the shell.
  - **The second line, `/vendor/bx-boot.js`**: 2 s after the navigation
    began, in a top-level document whose root element is still undefined
    and drawn, "Still loading on a slow connection" and how much has
    arrived (resource timing's transferSize, else encodedBodySize, else a
    file count) as an element of its own, updated each second; gone, with
    its timer and observer, at `whenDefined`. The element itself is never
    touched (lit's upgrade is untouched); the line is a fixed sibling.
    `xbin-client.js` imports it for an undefined top-level `<bx-shell>`
    (xbin-client is the first module to run: it has no static imports and
    precedes the shell's script); xbind's pages, which get no injection,
    load it before their own module. A dynamic import rather than code in
    xbin-client: the client is in every tile document and this is for one.
    Measured at 1 Mbps (CDP throttling, 40 ms): the indicator by 0.93 s,
    the line at 2.0 s, the shell at 21.4 s.
  - **A page that never starts** (a shell module that fails to load or
    throws — the self-modifying workspace's own failure) would otherwise
    say "still loading" forever: 5 s after the load event with the element
    still undefined (every root element is defined synchronously by its
    module), `<html data-bx-boot="failed">` turns the indicator into "The
    workspace didn't start" (the bar stops, in the danger colour) and the
    line says the browser's console says why.
  - Rejected: a placeholder in `workspace-template/root/index.html` (never
    reaches an existing workspace); a determinate progress bar (the graph's
    size isn't known up front); compression, bundling, lazy loading (the
    owner: not now).

- **D299 — Cache validators: never re-download bytes that did not change,
  never serve stale ones** (2026-12-08; the owner: "seems we don't have
  great frontend cache hints?"). Everything under `/c/` was `no-store`, so
  the shell (35 files, 600 KB) and every tile's files were downloaded in
  full on every load; `/xbin/*` pages said `no-cache` with no validator;
  `/docs/` had neither.
  - **`/c/` files that are not documents**, on every plane (legacy, the
    strict modes, the asset-token plane, tile origins, pinned and
    deployment code): `Cache-Control: private, no-cache`, a strong `ETag`
    of the bytes served (SHA-256's first 128 bits, as `/vendor/`'s), `Vary:
    Origin` (a sandboxed frame's `Origin: null` gets CORS headers the
    page's own load doesn't), and `If-None-Match` answered 304 by
    `http.ServeContent`. One function writes it (`serveTileFile`), at the
    one place each plane wrote its 200 — after every gate, redirect and
    header — so a refused, redirected or missing request gets that answer
    and never a 304 or an ETag, and the 304 carries the 200's headers
    (sandbox CSP, nosniff, the asset plane's referrer policy). Content-true
    by construction: the file is read once (up to `revalidateMax`, 1 MiB),
    hashed, and those same bytes are served or the 304 is; larger files,
    or one that grew past the bound since its stat, keep today's no-store
    stream. Last-Modified is still sent but never answers a 304 (the
    content is served with a zero modtime). Documents (injected and
    `inject: false`), the generated native documents, redirects and
    refusals stay `no-store`: a document holds a frame token minted for
    its request.
  - **`/xbin/*` pages and `/docs/`**: `no-cache` as before plus the strong
    ETag of the bytes written — the docs viewer carries the person's
    appearance, so its ETag is theirs; a `.md` URL without `?raw=1`
    answers by Accept (`Vary: Accept`).
  - Measured (harness cacheHints, the seeded workspace): a cold load moves
    4.24 MiB, the second 0.77 MiB — `/c/shell/` 598 → 6.5 KiB, `/vendor/`
    2.24 MiB → 34 KiB; most of what is left is one API answer
    (`/api/xbin/openapi.json`, 638 KiB, an API: out of scope). At 1 Mbps
    (40 ms) the second load's shell is up in 1.9 s instead of 6.6 s. A
    changed shell file comes back alone, 200, at once.
  - Rejected: **immutable versioned module URLs** (or an import-map remap
    to them): one module reachable under two URLs is evaluated twice —
    custom elements defined twice — and docs/compat.md freezes shipped
    URLs; **validators keyed on size/mtime/inode** (a hash cache by stat):
    this project was bitten by exactly that (inode reuse on btrfs, a
    same-size write within the timestamp's grain), and the read is
    bounded anyway; **`max-age` on any frozen URL**: a live system shows
    an edit on the next load; a service worker (a second cache to keep
    right).
  - **Two things that follow from it.** `GET /api/xbin/openapi.json` (638
    KiB, the same for every caller of one xbind, fetched by the API-docs
    tile every time it is shown) was `no-store`: it is encoded once and
    answered `private, no-cache` under its bytes' ETag. And since a
    browser now KEEPS a tile's files (to revalidate them, which a signed
    out browser cannot), a sign-out answers `Clear-Site-Data: "cache"`:
    what a person could read does not stay on a shared machine after they
    sign out. Ending a view-as clears nothing (the admin is still signed
    in). Browsers act on the header over https only; over plain http the
    files stay until the cache evicts them, as `/vendor/`'s always did.
  - **Kept only where a sign-out can take it back (the batch's security
    review, F3).** `Clear-Site-Data` is the answering origin's. So
    `serveTileFile` takes `keep`: a file on a tile's own origin
    (`--tile-assets=origins`: the workspace origin's sign-out never reaches
    `t-<id>.<tiles-domain>`) and a file on the asset-token plane (the token
    is in the path, so each document load has new addresses — nothing would
    ever be revalidated, the files would only pile up) stay `no-store`,
    streamed, exactly as before. And a session that ends without `/logout`
    (it expired; "sign out everywhere") never sent the header: the sign-in
    page sends it too when a browser reaches it with no live session — on
    the page's own navigation only (`Sec-Fetch-Dest: document`), so another
    site's embedded request for `/login` cannot empty this origin's cache.
- **D300 — Which coding agent a tile agent opens on when nobody named
  one: one the person is signed in to, else one the workspace's model
  serves, OpenCode first; and the workspace agent is told which are
  ready** (2026-12-09; the owner: "The workspace agent should know which
  tile agent to select, eg in demo env where xbin llm is provided the
  workspace agent should select opencode (which has xbin-provided llm
  pre-setup), but when there is already user login to eg Claude Code the
  workspace agent should then select claude — seems mostly it needs some
  context and instructions"). RESOLVED.
  - **The rule is xbind's, deterministic** (`defaultHarness`,
    internal/server/delegatesessions.go), read by everything that fills a
    start that names no coding agent: a request's preview, an unasked
    start, a plan's start line, the approval's preselection (`startPick`)
    and `GET /delegate/start-defaults`. Among the harnesses the tile's
    rules allow (`SessionAllows` filters first, unchanged), in catalog
    order: (1) one the person's preference lets start unasked; (2) the
    first that would run on the person's own sign-in — `signIn "own"` (the
    login an agent session last saw in the home a session there mounts;
    never where a rule gives the harness the connector: `startSignIn` says
    "connector" then, and a forced row is never "own") or `signInOffered`
    (a saved sign-in the start's approval offers, D268); (3) the first the
    workspace's connector serves (`noSignIn`), in `connectorFirst`'s order
    (`["opencode"]`) and then the catalog's; (4) the first allowed. The
    person's choice remembered for the tile and their preference (D250)
    still win over all of it. Before, (2) and (3) were "the first allowed
    unless it can't run, then the first the connector serves in catalog
    order": Codex on a connector-only workspace, and Claude Code with a
    sign-in prompt for someone signed in to Codex alone.
  - **Why OpenCode first among the connector's.** xbin sets OpenCode up for
    the connector (sdk/acp's opencodeConnector: the connector declared as
    a provider, its models listed) and it runs any model the connector
    offers as that model; Codex is shaped for OpenAI's Responses models
    and Claude Code for Anthropic's (which the connector doesn't serve
    today). A named, one-entry list beside the rule rather than a catalog
    reorder or a flag on the provider: the order is the default rule's
    preference, not a fact of the coding agent, and sdk/acp's exported
    catalog order is what every list shows.
  - **A saved sign-in counts as signed in.** A start the agent files is
    approved by the person, and the approval names their saved sign-in
    (approving accepts it, D268), so the default lands where their sign-in
    is; this amends the D230 test's "the default stays the connector's"
    once a sign-in is saved. A start under "start without asking" never
    carries one and is decided by (1).
  - **The workspace agent is told, and still doesn't choose.**
    `GET /delegate/start-defaults` without `?tile=` answers the same facts
    for no tile: the workspace's rules alone, the connector as it serves
    the person, the logins seen in their own home, a saved sign-in as an
    approval on a tile of their own (nobody else changes it) would offer
    it (`SigninForPlanned` with such a source), no `chosen`. Authorisation
    is the route's (`dRead`, the person's agent); it says nothing a tile's
    answer doesn't (no sign-in id or label). Each turn's context gets a
    "Coding agents" passage from it (ws_coding_agents.go: the default and
    each one's state — ready on the person's sign-in, ready on the
    workspace's model, ready with a saved sign-in on approval, needs a
    sign-in), at most six lines, read at most every `wsConnFresh` (60 s,
    a failure too) and left out when xbind doesn't answer. The static
    prompt, `tile_agent_start`'s `harness`, `tile_agent_brief` and
    `plan_propose`'s start line say the rule in a clause, keep "their pick
    wins" and "name one only when your person asked", and say that when
    the one asked for needs a sign-in while another is ready, the agent
    tells them before it files. A brief's or a start's answer says why
    xbin picked ("xbin's pick: one your person is signed in to" / "the
    workspace's model serves it").
  - **Rejected.** Letting the model choose the coding agent: it can't see
    sign-ins, and a wrong pick costs a sign-in prompt or a refused start —
    xbind has the facts and decides the same way for every client.
    Reordering the catalog (OpenCode first): it would move every picker's
    order and the person's own `+` launcher, and put OpenCode ahead of a
    coding agent the person is signed in to. Showing the resolved default
    in Preferences ("Sessions my workspace agent starts"): the person's
    page has no read of their agent's start defaults; left for later.
- **D301 — A tile says that a coding agent is working on it, and that its
  page is loading: a strip of xbin's chrome under the tile's page, drawn by
  `<bx-frame>`** (2026-12-08; the owner: *"when a workspace agent starts an
  agent on a tile that's not exactly apparent; Not ideal in onboarding flows
  where one of the first things a new person would do presumably is to ask
  the workspace agent to create a tile that does something, and the user
  would just see the starter template tile until the tile agent writes some
  frontend eventually; Would be better that if a tile has an agent working
  in the background and the tile is opened there should be some visual on
  the agent"*; builder pages `docs/elements.md` §`<bx-frame>` (the agent
  note, the loading bar), `docs/workspace-agent.md` §Using it; code
  `web/frame-agent-note.js`).
  - **What.** While one of the viewer's own coding-agent sessions on a tile
    works, waits for them, or has just finished, the tile's frame draws a
    28 px strip along its bottom edge: the coding agent's catalog name, its
    state in words, *started by your workspace agent* (origin `agent`), its
    last line, a count when several have something to say, a button that
    opens the tile window on that session (`open({session})`, as the
    shell's `bx-open-session` route does) and ×. It hides while the window
    shows that session. Separately, while the iframe's document has not
    fired `load`, a 2 px indeterminate bar at the frame's top edge, shown
    only past 300 ms (a CSS animation delay, no timer).
  - **The contract** (what the app is to say the same way). Per session,
    from `GET /term/sessions?cwd=<tile>&compact=1` rows (kind `agent`: the
    caller's own) patched by `term` op `status` `{status, pending,
    questions, turn, needsSignin}`, the first that holds:
    `exited` → nothing; `needsSignin` → *needs you to sign in*, **Sign
    in**; `waiting_permission`, or `pending + questions > 0` → *needs your
    answer*, **Answer**; `running | starting | cancelling` → *is working on
    this tile*, **Open**; `error` after it worked → *failed*, **Open**,
    until dismissed; `idle` after it worked → *finished*, **Open**, for a
    minute or until the window is opened on it or it is dismissed. "After it
    worked" means seen `running`, `cancelling`, `waiting_permission` or
    with a request waiting since the page first saw it or last acknowledged
    it, or its `turn` moved past the count then — so a session that only
    started and idles, or one that finished before the page opened, says
    nothing. Order: needs you, failed, working, finished; "N agents" counts
    those shown. The last line is the row's `last`.
  - **Why chrome, not the tile's page.** The page is the tile's: a fresh
    tile shows the Starter's page, and whatever it shows next is the coding
    agent's own work in progress — xbin can't write into it, and a tile must
    not be able to draw or hide what xbin says about who works on it. So the
    strip is outside the iframe, and the iframe is shorter by it (never an
    overlay on the page's bottom, which would hide the tile's own controls).
  - **Why in `<bx-frame>`, not the scaffold's card title bar.** Existing
    workspaces keep their own shell scaffold (`shell/` is never rewritten by
    an upgrade, docs/compat.md); `bx-frame` is served by xbind, so every
    workspace gets the strip with the release — in every layout the shell
    has (canvas, Tiled, Document mode, fixed width, floats, a small card),
    in a tile shown twice, and wherever a page embeds a frame. The title bar
    has no room for a sentence either.
  - **How it stays cheap.** One store per tile on the page, shared by its
    frames (what one acknowledges, both do); seeded only when the frame's
    own restore listed an agent session; the listing again on the
    directory's other ops, and for the last line on a status and every 4 s
    while a session works, the frame intersects the viewport and the browser
    tab is visible. A status for an id no listing has (an admin hears every
    person's) asks once and is then ignored. No server change: every field
    was already in the compact listing and the status event.
  - **Rejected.** Following each session's `session.<id>` events for the
    last line (a subscription per session per frame, for a line the compact
    listing already keeps); a toast or the sidebar as the only signal (not
    on the tile the person is looking at); a timer for the loading bar's
    delay (CSS does it, and nothing is left running when the load is
    quick); persisting a dismissal (a new state must show again; the state
    is the server's). The iOS app's tile screen: below.
  - **iOS** (2026-12-09; the owner: *"if a tile has an agent working in the
    background and the tile is opened there should be some visual on the
    agent to get the user some understanding that something is happening
    in the background"*). The rule is one pure function in XbinTerm
    (`TileAgentNote.state`), its bookkeeping a value (`TileAgentNoteStore`:
    the order first listed, a status newer than the listing's question
    keeps its word, an early status lands with its listing, an id no
    listing has after one is another person's), held to the harness pass's
    cases on Linux (`TileAgentNoteTests`). `TileScreen` (a web page or a
    native view) puts a strip of the app's chrome under the tile in a stack
    — the tile is shorter by it, never overlaid: the coding agent's catalog
    name and the state's words (the short word where both don't fit),
    *started by your workspace agent* and the last line on a second line
    where there is room (at accessibility text sizes the words wrap and the
    buttons go under them), "N agents", the button, ×; the warning tone
    while it waits, a moving line on its top edge while it works. The button
    opens the session by the app's existing route for a tile agent's
    session, `.agent(cwd:session:)` — the inbox's, the workspace agent's
    cards', the pushes' — which takes the tile's panel's place. One note a
    tile a workspace, kept while the app runs (a dismissal and a finish
    seen stay; two windows share it): the compact listing when a strip
    appears and the session list has an agent there, on the directory's
    ops, on a status (the last line), every 4 s while one works and the
    strip is in front with the app active, and after an events-socket gap;
    a finished session an agent screen shows (iPad side by side) is seen.
    VoiceOver hears the name and the words when the strip comes or its
    state changes; the button says "Open Claude Code on Notes" (the tile's
    title: the web's label has the path, which reads badly aloud). The
    sessions badge on Home's rows and a screen's cards: `TileSessions.busy`
    follows the rule's *working* (cancelling counts now) and is drawn — a
    square in the agents' colour that breathes before the glyph and the
    badge's edge in it; still under Reduce Motion and under the UI tests
    (a repeating animation keeps XCUITest from ever idling); one that waits
    still turns the badge to the accent. VoiceOver: "…, 1 working".
    Rejected: the web's 28 px (a touch target is 44 pt: the strip is 48 pt
    and scales with the text); `safeAreaInset` (the web view ignores the
    bottom safe area, so the page would run under the strip); the tile's
    sessions screen as the button's target (a second route to an agent
    session); the full session list for `turn` and `last` (the compact
    listing a tile is what the web reads, and only while a strip shows).
- **D302 — The workspace agent's approvals: at the end of the turn that
  filed them in the transcript, and the pending one in the dock's foot,
  where the input is — drawn by xbin's chrome, never by the page**
  (2026-12-08; batch 2026-12-08 T4; builder page `docs/workspace-agent.md`,
  wire `docs/protocol/delegation.md` §The chrome, the template's `API.md`
  §Workspace mode).
  - **The owner's words.** "When a workspace agent does a toolcall which
    generates an approval, the approvals scroll with the conversation, and
    generally show up before the workspace agent writes some summary; At
    minimum approvals should appear at the bottom of the turn, not at
    toolcall, and ideally would take over input, such that approval must be
    dealt with right there - I guess keeping input as 'dismiss and do
    something else'". With his standing principle (2026-12-05): least
    manual interaction, one click to accept.
  - **What.** (A) `compose()` (`ws/place.js`; the web page and the native
    tree alike) places a request, a plan of admin changes and a brief after
    the last line of the turn whose call filed them — a turn ends at the
    person's next message or xbin's `[workspace updates — …]` —, at the
    tail while that turn still runs (always below what the agent has
    written), in the order the turn filed them; a decided one stays where
    it waited; the filing call's row draws nothing; a tile agent rides
    after its request. `ask_user` and the steps plan are unchanged. The
    marker is a quiet line and **Show it**, no arrow. `compose()` returns
    `waits` (xbind's ids of what waits here, oldest first), the store
    `waits()`. (B) The page posts `xbin:agent-waits {ids, busy, draft}`;
    the dock keeps the ids its own reading of xbind lists as waiting for
    the person and shows them in `<bx-agent-foot>`, a region of the dock
    below the frame: a **strip** (what waits as xbind names it, Review)
    while the turn runs, over a draft, once set aside or under another
    overlay; else **expanded** — the request in `<bx-agent-approve docked>`
    or the plan in `<bx-agent-changes docked>` (Open full review for the
    dialog), xbind's reading by id, and "Or tell your agent what to do
    instead…" under it — it sets what waits there aside (a strip) and gives
    the page's composer the caret; Esc sets one aside and shows the next.
    The dock tells the page `xbin:agent-docked
    {expanded, focus?}` and the page hides its composer meanwhile (its
    placeholder "Or ask for something else…" while something waits). The
    marker and `review()` of an item in view show it in the foot; Review
    all, the tray and the lists keep the sheet and the dialog. After a
    decision the next one there is shown.
  - **Plans: the full review docked, not the summary fallback.** The
    review is the same element with a `docked` presentation — no scrim, not
    modal, the dock's width (a container query puts before and after one
    above the other under 560 px), at most ~78 % of the dock, scrolling
    inside — and the same ticks, warnings, notes, Change…, sign-in lines,
    Reject, Ask for changes, armed Apply and recent-sign-in step: nothing
    of it needed a rewrite at 360–720 px (screenshots at 380 and 560). The
    ticks and picks the person changed carry into Open full review as they
    do across a sign-in (sessionStorage); a start line's sign-in answers
    start again there from xbind's defaults, all shown. After Apply the foot keeps it until it closes itself, so D281's
    hand-over (`bx-agent-created`) fires as from the dialog.
  - **Why the chrome draws it (D232 unchanged).** The page renders what a
    model wrote: it may say which ids wait and two booleans, nothing more.
    The sheet hung from the top of the dock over the header because that is
    a region the frame cannot draw in; the foot is likewise a region of the
    dock the frame cannot draw in — the frame ends where it begins.
  - **The rules (each asserted: hack/agent-foot.test.mjs, the
    approvalDock pass).** S1 the foot is chrome DOM below the frame;
    nothing approving overlaps it. S2 only xbind's reading is shown: ids
    are intersected with xbind's lists and read by id; a malformed message
    is none. S3 every expand is a new element, armed from its appearance
    (600 ms, the person's own click, uncovered, never Enter) — when the
    page's turn ended too —, re-armed when what it lists changes; and
    nothing arms UNSEEN (below). S4
    appearing never moves focus onto Allow or Apply: focus in the page
    goes to the approval's heading, where Enter and Space decide nothing.
    S5 no auto-expand over a draft (a message the person sends counts as a
    running turn until the run says so). S6 decisions go through the
    components' own calls. S7 setting aside, sending a message, closing
    the dock decide nothing. S8 `/xbin/agent` and a narrow window are the
    same code path.
  - **Nothing arms unseen (the batch's security review, F1 — confirmed
    with a pass that allowed a request 6 ms after the dock appeared).** The
    600 ms were a timer from the element's creation, and the foot expanded
    inside a closed (`display: none`) dock: an approval nobody had asked to
    see was live the moment the dock opened — by the person, or by the
    page's own `xbin:agent-open-request`, which on a narrow screen (the
    dock is the whole page, and the page can have the shell close it with
    `xbin:open-session`) needed no act of the person at all. The same
    clock ran with the tab hidden or the window behind another, so the
    click that brought the window back met a live Allow; and the older
    sheet had the narrow-screen case too. Now: (1) the foot shows nothing
    while the dock is closed (`_items()`), so what it draws on opening is
    new, and armed from then; (2) `agent-armed.js` keeps the person's
    attention — `settled()`: the document visible and focused, and no
    panel of approvals opened, for the arming time; `unsettle()`: the dock
    calls it when it opens; a return of visibility or focus does it too —
    and `uncovered()`, which EVERY widening control asks at the click (the
    sheet, the plan's review, the tray's rows and bar, the permission
    cards, "Trust this tile", a dialog's armed buttons), is false until
    settled; (3) each of those components re-arms itself on `onUnsettled`,
    so a control never looks ready while it is not. The pass
    `approvalUnseen` is the review's proof turned around: each attack
    allows nothing, then the same click at the same spot allows once the
    approval has been in view for the arming time. Also from the review
    (F2): a plan's review closed with Esc or ✕ while it says it is closing
    reports `applied`, never `later` — the foot no longer holds an applied
    plan open with its tiles not handed over (D281).
  - **Rejected.** The page drawing Allow (D232: never). Blocking the
    model's turn on the request (the turn ends with its summary; the
    decision comes back as an update). A second composer in the chrome
    (the page's composer is the only one: the foot's input-like control
    hands the caret back to it). Retrying a failed start in the foot (it
    stays the tray's Try again).
  - **iOS** (2026-12-09). The native view docks the same thing with the
    app's means: `request` rev 2 (`dock`, `more`, `busy`; an additive
    revision of the existing trusted node, not a new kind). `composerTpl()`
    places, right before the `composer`, `<request id kind dock more busy/>`
    for the first of `store.waits()` — only where the app has rev 2 (an
    older app's tree would not validate; it keeps the card in the
    transcript alone) and not while paused — and the composer's placeholder
    is "Or ask for something else…" meanwhile. `ScreenLayout` docks such a
    node above the composer (the bottom inset, in the screen's order); the
    app draws it (`AgentRequestDock`, `agent-request-dock:<id>`) from its
    own reading of the id, worded as the transcript's card: expanded — what
    waits, when it was asked and when it expires (each its own element, no
    "·"), **Review…** and **Not now** — or, while the turn runs or once set
    aside, one quiet line with Review…. Its card in the transcript carries
    `docked` (rev 2) meanwhile and is a quiet line there — the shield,
    "Waiting for your approval", what waits — with no button of its own: one
    Review… on screen, the dock's, which keeps it after Not now too. The
    full card returns where nothing docks it: an older app, the second and
    later that wait, a paused agent, and once it is decided. Review… opens
    the app's existing sheet (`scene.review`, its armed Allow and Face ID
    unchanged): the dock has no Allow and no second path to one, and
    presents nothing by itself. Not now is the app's own (kept while it
    runs, per request) and declines nothing; the composer is usable all
    along (the dock sits above it, never in its place). `more` is the
    view's word, held to xbind's lists (never more than they hold besides
    this one: S2); `busy` only chooses the quiet line. Rejected: hiding the
    composer while the approval is expanded, as the web does (on a phone
    the keyboard and the sheet are the whole screen; the composer below
    the dock is the "tell your agent what to do instead" itself); opening
    the sheet by itself when the turn ends (the person's tap opens it, as
    every sheet of the app's); a new trusted node kind for the dock (the
    same request, drawn where the input is). The native brief card's
    marker of a start that waits follows the page's `waitingLine`: "Waiting
    for your approval" as a line of the card and **Show it**, no arrow (the
    card is at the end of its turn: nothing above it to point at).

- **D303 — gzip for what xbind itself serves, to every client that asks:
  whole answers only** (2026-12-11; the owner: "Gzip on http paths makes
  sense to add broadly (seems pretty risk free?)", after D298 left
  compression out at his word). xbind sent everything uncompressed: a cold
  load of the seeded workspace moved 4.15 MiB, and at 1 Mbps the shell
  started 21.6 s after the navigation.
  - **One handler around the whole console handler** (`internal/httpgz`,
    mounted in `Server.Handler` inside the request log, outside every
    gate): a request that names gzip in `Accept-Encoding` gets text and
    JSON answers of 1 KiB to 8 MiB as `Content-Encoding: gzip` — a tile's
    files and documents, `/vendor/`, `/docs/`, xbind's pages, the API.
    Level 5 of compress/flate (3.0 times smaller on the modules xbind
    serves at 120 MB/s a core; level 9: 3.1 times at 36).
  - **It compresses whole answers only**: an answer is held, and when all
    of it is there it is compressed in one go and sent — or it is sent
    exactly as before, by net/http's own rules. Whole is one of two
    things: the handler declared a `Content-Length` and wrote exactly that
    (the answer goes out at its last byte), or it declared none and
    returned — and in both it never flushed. This one rule is what makes
    "risk free" true, and each of its consequences has a test:
    - **a flush is never held back.** A handler that flushes wants its
      client to have what it wrote now: the answer goes out as it is from
      there and is never compressed (the agent event feed, a followed log,
      the LLM relay, a long-poll, a handler that then waits on its
      client). Nothing the wrapper does can keep a client waiting for
      bytes a handler flushed;
    - **a cut answer stays cut.** A handler that writes less than it
      declared (a file whose read fails half-way), or more, gets net/http's
      refusal and a closed connection: the short body never reads as a
      whole file. One that panics has sent nothing;
    - **no part of an answer is on the wire before the rest**, so nothing
      of it can be measured apart; it is one write with its
      `Content-Length`;
    - **what the layer holds is bounded**: a compressor only while it
      compresses (one per core at most, about 1 MiB each), never while a
      client reads; 8 MiB of one answer at most (a longer one streams as
      before, uncopied; a declared length alone takes nothing); and 64 MiB
      for all answers in hand together — held while their handlers write,
      compressed while their clients read — past which answers go out as
      before. Clients that stop reading can pin that much through here
      and no more;
    - a compressed answer is never larger than the plain one (else the
      plain one is sent).
  - **What a tile's backend answers is not compressed.** xbind's reverse
    proxies (to a backend, to a sandbox's port) flush every piece they
    copy, and start with a flush from a timer: through the wrapper an
    answer would be held or not by which goroutine ran first, and an
    answer cannot be told from a stream anyway. They say so up front
    (`httpgz.Pass`), and the answer goes on as it comes; a backend's own
    `Content-Encoding` is passed through. The gateway socket is skipped
    (`auth.OnGateway`: a backend's call stays on this host — and every
    backend in the wild keeps the exact bytes it got); the LLM-only
    listener and the ingress listener are not wrapped.
  - **Left alone besides**: no `Accept-Encoding: gzip` (or `q=0`), `HEAD`,
    `Upgrade` (a WebSocket is never wrapped), `Range` (served from the
    plain bytes; a compressed answer drops `Accept-Ranges`); answers
    without a body, 206, a `Content-Encoding` or `Transfer-Encoding` of
    their own, `Content-Range`, `Cache-Control: no-transform`;
    `text/event-stream` and every type that isn't text or built on it.
  - **What a client decodes is the plain answer.** The status and header
    are fixed when net/http fixes them — at `WriteHeader` or the first
    `Write` — though they are sent later (a held copy; what a handler sets
    afterwards is a trailer at most, as before); a handler that set no
    `Content-Type` gets the one net/http would have sniffed from the same
    bytes; a short answer keeps its `Content-Length`. A test replays 400
    scripted handlers — header, status, writes and flushes in a drawn
    order — through the handler and without it and requires the same
    status, header and bytes, and that an answer is compressed exactly
    when the rule says.
  - **The ETag is the handler's, unchanged**, shared by both forms.
    xbind's ETags name content and clients hand them back — the browser's
    `If-None-Match` (D299), the code API's `rev`, the sandbox file API's
    `ifMatch` — so a rewritten one (`-gzip`, or weakened) would break a
    write that quotes it. Every validated answer is `private` or `no-cache`
    and says `Vary: Accept-Encoding` when compressed.
  - **Length as a side channel (BREACH).** A compressed length depends on
    content, so one answer holding a secret and something its requester
    chose can be made to tell the secret by lengths seen on the wire. What
    keeps another site from asking at all: the session cookie is in the
    header (not compressed), is SameSite, and is dropped from tile
    contexts, so another site has only top-level navigations to ask with;
    a document's frame token is minted per load (a secret that differs
    each time tells nothing); streams — where one party's words could be
    compressed against another's — are never compressed. On top, each
    compressed answer carries 1–64 bytes of filler in its gzip header,
    their count a keyed hash of the content (`padding`, a key per
    process): the same answer always has the same filler, so asking again
    takes nothing off it, and a guess that compresses shorter is hidden by
    a filler that differs from guess to guess. A hurdle, not the defence:
    an attacker who can vary another part of the answer sees new fillers.
  - **Two independent reviews shaped it** (2026-12-11, each finding a
    failing test; both test files are kept in spirit in `whole_test.go`).
    The first form compressed as the handler wrote: a file whose read
    failed half-way decoded as a whole, shorter file; a write past the
    declared length went through; every answer in flight held a 1 MiB
    compressor for as long as its client took, `/vendor/` included, signed
    out; the filler covered only an answer's first flushed piece; a
    proxied answer was compressed or not by a race. The second form held
    whole answers but let an answer with a declared length ignore flushes
    (to compress backends' answers through the flushing proxy): a handler
    waiting on its client after a flush hung; a stalled client pinned up
    to 8 MiB with no bound on how many; a declaration alone allocated
    8 MiB; a filler drawn at random fell to the shortest of a few hundred
    tries. Hence: a flush always means flush, backends' answers are passed
    on, the budget, and the keyed filler.
  - Measured (harness cacheHints, the seeded workspace): a cold load
    4.15 MiB → 1.59 MiB on the wire (`/c/shell/` 598 → 216 KiB, `/vendor/`
    2.2 MiB → 1.0 MiB); the second load 92 KiB. At 1 Mbps (40 ms) the
    shell starts 8.5 s after a cold navigation instead of 21.6; 1.9 s on
    the next, as before. The pass now requires every script and sheet of
    1 KiB or more to arrive gzip (`MEASURE_SLOW=1` prints the timings).
  - Rejected: **compressing as the answer is written**, and **holding an
    answer across its flushes** (above); **compressing backends' answers
    in the wrapper** (above — a later change can do it in the proxy
    itself, which reads the backend's body and can tell when it has all
    of it); **brotli or zstd** (no encoder in the standard library; a
    dependency for a few percent — gzip is what every client asks for);
    **precompressed files in the binary** (covers `/vendor/` only);
    **rewriting the ETag per encoding** (above); **a timer that releases a
    held answer** (it would write the header from another goroutine while
    the handler may be touching its header map); **a switch to turn it
    off** (a client that wants plain bytes doesn't ask for gzip);
    **compressing on the gateway socket** (CPU on both ends of a unix
    socket, and it would change what in-the-wild backends receive).
- **D304 — A temporary demo workspace: nobody is asked for an account or
  a passphrase, and the sign-in link is the demo's key** (2026-12-12; the
  owner: "For temp demo envs (where llm is already preset and we skip llm
  setup screen) can we also have another knob (XBIN_TEMP_DEMO=..) to
  disable user/vault pass setup and pre-setup the env on first login with
  random admin pass and random vault pass, just kept in browser
  localstorage or sth like that?"). A hosted "try it" instance starts with
  a model from the host's file, so the first-run sheet's second page never
  shows (D276); its first page — a username, a password, the vault's
  passphrase twice — was the one thing left between a visitor and the
  workspace.
  - **`XBIN_TEMP_DEMO=on`** (env only; `1` reads as on; anything but
    on/off/1/0 stops the boot; ignored with `--dev` and `--no-auth`, which
    have no first run). Three things change, and only for a workspace the
    demo itself sets up:
    1. **The vault** (`internal/boot/tempdemo.go`): at the first start,
       in a workspace nobody has an account in, xbind makes a passphrase
       (32 random bytes), writes it to `.xbin/demo.json` (0600, on disk
       before the vault is created under it) and creates the vault with
       it; later starts open the vault with it. It is the existing "the host unseals" state as far as the sheet
       and the admin console can tell. `XBIN_VAULT_PASSPHRASE` wins (xbind
       makes none); `--insecure-vault` means no vault; a vault set up
       before, or rekeyed since, stays sealed for its admin — the boot
       goes on; a workspace with accounts and no vault yet gets none made
       (people use it: their vault is not created under a key beside its
       data).
    2. **The account** (`internal/server/firstrun_demo.go`, `POST
       /first-run/demo`): the sheet, seeing `{bootstrap, demo}` from `GET
       /first-run`, draws "Setting up your demo workspace" and makes that
       one call; xbind makes `admin` (an admin, a random password that is
       answered to nobody and kept nowhere) as the workspace's first
       account or not at all (`users.CreateFirst`, decided under the
       store's lock), records its id and its uid in `.xbin/demo.json` and
       swaps the browser's cookie to a session of it. The sheet then ends as always: page 2 where no model is in
       force, the workspace agent for the account, the reload.
    3. **The link**: `/login?token=…` sets a session of that account once
       it exists, so a later visit, another browser or a restart leads to
       the same person (a browser it already signed in keeps its
       session). A browser still holding the token's cookie is in the
       bootstrap state again and the sheet's call takes it there too.
    4. **The link's sessions end with the link** (`internal/auth/link.go`):
       a session opened by 2 or 3 is marked as the link's and carries the
       owner token's generation. Rotating the token drops them all, with
       their frame tokens (a tile's frame never shows the cookie, so only
       ending the session stops it); turning token sign-in off drops them
       where it is switched; and a cookie shown after either is refused.
       Both switches answer 409 to a caller that is itself signed in
       through the link — it would be signed out with the new token still
       on its screen — so its person sets a password, signs in with it and
       acts from there; the host rotates with the token as ever.
  - **What it is safe against.** Nothing here gives the link's holder
    more than they had: the owner token outranks an admin and could always
    make itself an account. The account signed in to is only ever the one
    the demo made (the recorded id and uid; while it is an enabled admin)
    — a workspace whose accounts were made by people is untouched with
    the knob set, even one whose account is called `admin`, even one made
    under that id after the demo's was removed. The route takes
    the token's browser session only, same-origin, like the sheet's swap
    (D237). With token sign-in off the link is refused as everywhere.
  - **What it gives up, said in the docs and at every boot**: whoever has
    the link is the admin, and the vault's key lies in the workspace
    directory beside the data — at-rest encryption protects nothing
    against a copy of the directory. Hence "temporary" in the name.
  - **Not localStorage** (the owner's sketch, his "or sth like that"). The
    secrets would sit where the workspace's own, agent-editable shell code
    can read them (the sheet is xbind's chrome exactly so that no
    workspace code sees a password); a second browser or a cleared one
    would arrive as the token — another identity, without the account's
    agent and home — and after a restart (sessions end, the vault seals)
    the demo would be shut until that one browser came back. Keeping the
    two secrets with xbind and making the link the credential has none of
    these states and needs no code in the sign-in page.
  - **Rejected**: making the account inside `GET /login?token=` (a GET
    that creates accounts, and the sheet's last steps — page 2, the
    workspace agent — would have to be redone server-side); the browser
    generating the password and calling `POST /users` + the swap (a reload
    between the two leaves an account nobody can sign in to); the knob's
    value naming the account (it would sign the link in as a person's
    existing account of that name); `--insecure-vault` semantics for demos
    (homes and resource data would be unencrypted and the workspace would
    not look like a real one); refusing to turn token sign-in off in a
    demo at all (an admin who has set a password and signed in with it
    may want exactly that — only a caller signed in through the link is
    refused); a "demo" marker in the UI (left to the owner: `GET
    /first-run {demo}` is there for it).
  - **An independent review of the first form** (2026-12-12, each finding
    a failing test, kept in `firstrun_demo_more_test.go`, `auth/
    link_test.go`, `users/first_test.go` and `boot/tempdemo_test.go`)
    found no way in for anyone without the link, and four defects in what
    the demo remembered: it knew its account by id alone, and ids are
    given out again — a second admin could remove `admin`, make their own
    under that name and have the link's holder land in it (hence the
    uid); it made the account with `Upsert`, which replaces — an `admin`
    somebody made in that instant was written over (hence `CreateFirst`);
    the link opened ordinary 30-day sessions that outlived a rotated
    token, so a leaked link could not be cut off (hence link sessions,
    and no session per hit of the link); and boot made a vault for any
    workspace without one, people's included (hence "nobody has an
    account in"). It also found the sheet's stuck states: the ordinary
    form drawn when another tab had signed the browser in meanwhile (now
    the page reloads), a lost answer after the swap (now found by asking
    who the browser is), a 409 with no way out (now the workspace as it
    is), a sealed vault passed over in silence (now said as what is
    left). The browser pass then showed what a person sees when the token
    is rotated under them: after a reload, a sign-in form asking for a
    password they never had — so in a demo the sign-in page says to open
    the link again.
  - Tests: `internal/tempdemo` (the file, 0600, a passphrase kept before
    it is used), `internal/boot/tempdemo_test.go` (a real boot: the link,
    the sheet's call, a second browser, a restart, the knob taken away;
    the host's passphrase; a vault that existed), `internal/server/
    firstrun_demo_test.go` (callers, people's accounts never taken, the
    demo's account disabled/demoted/removed, a stop between recording and
    making it, token sign-in off), `hack/first-run.test.mjs` (the words,
    what the sheet has left to ask), the harness pass `firstRun` (the
    sheet in a browser).

- **D305 — The product's type: Atkinson Hyperlegible Next and Atkinson
  Hyperlegible Mono, at the sizes, weights and tracking the owner set in
  the font lab** (2026-12-12; the owner: "we have a design which uses
  pretty small text (as a design goal of information density), but the
  font we're currently using is really not ideal imo", then, from the lab
  — an artifact drawing his components in 30 candidate faces, a role at a
  time — "Lets go with": two families; Controls 14.5/17.5px, weights
  450/780, tracking +0.040em; Labels and meta 13/14px, 450/800, +0.030em;
  Dense text 15.5px, 450/800, +0.005em; Headings 21/33px, 600/800,
  +0.010em; Mono 13px, 500/800, -0.025em). It replaces D184's Instrument
  Sans, Bricolage Grotesque and JetBrains Mono in the product's UI. The
  brand's mark and wordmark (outlines) and the website are not part of it.
  - **The tokens carry it**: `--bx-sans`, `--bx-mono`, `--bx-display`, the
    `--bx-font-*` shorthands and the density's sizes take the new values;
    line heights, rows and controls keep theirs, as the lab drew them
    (13px caps on a 14px line, 14.5px text on 18). Comfortable density is
    a pixel up from compact, as before (15.5px text, 14px mono). The lab's
    nudges were added to the old sizes, and its tracking to what the role
    already had: the caps label 0.06em + 0.03em, the heading -0.01em +
    0.01em, the hero -0.02em + 0.01em.
  - **The families are served as the design's cuts**, a face per weight
    from one variable file: Next at 450, 780 and 800 (italics 450, 780),
    Mono at 500 and 800. Font matching then lands `400` on the text weight
    and `600`, `700` and `<b>` on the strong one, in every rule already
    written — the product's 300 `font-weight: 600`, a shadow root's `<b>`,
    a tile or a forked shell in a workspace nobody will edit for this.
    Headings need true 600 while UI text's 600 means 780, so
    `--bx-display` is a second family name over the same files
    ("Atkinson Hyperlegible Next Display": 600, 800). Chromium and
    WebKit draw a face declared at one weight at that weight for the
    requests that land on it (measured in both: 400 → 450, 600 and 700 →
    780, mono 400 → 500).
  - **A role is a font and a tracking**, and CSS gives no way to carry the
    second with the first: the shorthand has no letter-spacing, and an em
    of it computes where it is declared, so a child of another size or
    face inherits pixels (the UI's 0.58px on 13px mono is +0.045em where
    the role wants -0.025em). So there is a tracking token per role, every
    rule that sets a role's font sets it (731 declarations added by a
    one-off sweep), `font: inherit` on a control comes with
    `letter-spacing: inherit` (the browser resets it), and `make
    theme-check` holds it (theme-lint's `tracking`). `body.bx` and the
    `.bx` code elements set theirs, so a tile's plain markup follows; a
    forked shell's own rules, written before, inherit the UI tracking
    until they are merged up — its sans text right, its mono a little
    loose.
  - **Atkinson Mono is Latin only** (359 characters: no box drawing,
    blocks, arrows, Greek, Cyrillic). The mono stack continues in
    JetBrains Mono, declared a second time as "JetBrains Mono Fit" with
    `size-adjust` 105.333 % (its 0.6em advance onto Atkinson's 0.632em)
    and Atkinson's ascent and descent, so a border a program draws in a
    terminal stays joined and a line with an arrow in it is no taller.
    "JetBrains Mono" itself stays for a document that names it.
  - **The old faces stay served and declared** (Instrument Sans, Bricolage
    Grotesque, JetBrains Mono 500; 230 KB in the binary, fetched by nobody
    who doesn't draw in them): a `/vendor/` URL served once stays served
    (docs/compat.md rule 3), and a tile that named a family itself looks
    as it did.
  - **What it costs, measured**: the same words are 15 % wider as UI text,
    25 % as meta, caps labels and bold, 11 % as running text, 10 % in
    mono; a terminal's cell goes from 7 to 8px and its row from 16 to
    17px (measured in the seeded workspace; 8.2px where a display draws
    fractional advances). Row heights and paddings are unchanged: density
    is given up across, not down.
  - **A terminal takes the face without the tracking.** xterm sizes a
    cell from a canvas measurement, which knows no letter-spacing, and
    places glyphs by widths it measures in its own DOM, which inherit it:
    with the code tracking on its host every glyph sat a third of a pixel
    further from its cell than the one before (22px by column 71, the
    last columns of a full row cut off, selection and links beside the
    text). The terminal's and the logs dock's hosts set `letter-spacing:
    0`: an element that lays out its own character grid takes the role's
    font, never its tracking. A new tile window opens 784px wide (was
    680) so its terminal still has 83 columns (768 until the tool strip
    grew to its longest word).
  - **The layout follows the type, across** (the core elements' pass, an
    audit of every screenshot against master): a box sized for the old
    words is scaled about ×1.2 or sized by its content — the tile
    window's tool strip is as wide as "Changes" (72px, was 56), the
    workspace agent's dock opens at 480px and resizes from 432 (400 and
    360; at 400 its title no longer fit beside Waiting for you), its
    narrow header (Pause as its glyph) starts at 552px (460) and holds on
    a phone's full-page dock too, a menu is at most 432px (360). Where a
    row is full, what gives way is said in its rules: on a window's
    status bar a short session name ("Bash", "left") never shrinks — the
    network and target pickers, the live reload chip's words and a long
    name do, each to a floor, their whole text in a tooltip; where the
    bar still doesn't fit, it folds (its pickers in one chip, as a narrow
    window's) — measured after a render, not at a width: moving the
    narrow window's 640px to 768 would have taken the tool strip's words
    and the side panel's place from windows that fit them. A short label
    is never cut; a long one ellipsizes with a way to read it; a sentence
    wraps.
  - **The app** (iOS) bundles Atkinson Hyperlegible Next 800 for large
    titles and Atkinson Hyperlegible Mono 500 and 800 for terminals and
    code, made from the same files (instantiated, merged, renamed).
    JetBrains Mono stays bundled, unscaled, on the terminal font's
    cascade list: SwiftTerm draws box drawing and blocks itself and
    places every glyph at its cell, so only arrows, Greek and Cyrillic
    come from it, and scaled to Atkinson's cell its capitals stood 15 %
    over Atkinson's (9 % unscaled). Bold mono goes through
    `XbinFont.mono(_:bold:)`: SwiftUI's `.weight(.semibold)` stays at 500
    on a family with two cuts. WebKit draws the web's single-weight
    faces at their declared weights, as Chromium does (measured in the
    iOS 27.2 simulator's WKWebView: a 400 request equals the range's 450,
    600 and 700 its 780, mono 400 its 500).
  - Rejected: **the variable range declared honestly, with weight tokens**
    (every `font-weight: 600` rewritten to a token, and every `<b>`,
    `<th>` and heading in every shadow root restyled; nothing in a
    workspace's own code would follow); **static instances cut with
    fonttools** (the same cuts, sixteen files instead of eight and a
    Python dependency in vendoring); **tracking by inheritance alone**
    (one root value: wrong for mono by 0.9px a character and for running
    text by 0.5px); **tracking baked into the font files** (modified
    fonts, and one family needs four trackings); **dropping JetBrains
    Mono** (a system face then draws every border in a terminal, at
    another width); **dropping the old families' files** (it would save
    230 KB and break rule 3 for a tile that names one).

- **D306 — A sandbox at its memory cap is killed, never stalled; and
  opencode starts no install of its own** (2026-12-12; the owner: "Demo
  on vcpu.sh VMs gets stuck after 2-3 tool calls in tile agent opencode
  […] what I see in htop is bx __agent-host at two 100% cpu threads, 60%
  cpu on fuse-overlayfs, and few opencode acp threads also high cpu
  use"). Read on the VM (v0.3.92, opencode 1.18.32, 8 GB, no swap): the
  session's cgroup leaf had `memory.max` 2 GiB and `memory.high` 1.75 GiB;
  opencode held 1.83 GB of anonymous memory; `memory.events` counted 6.8
  million `high` and no `max`, no `oom`; 467 million file refaults, 100
  MB/s of reads, 25,640 s of kernel CPU against 134 s of user CPU; the
  agent's own log stopped ten seconds after the session started, three
  hours before. The CPU in htop was the kernel evicting and re-reading
  the three processes' program pages.
  - **Why it grew.** As a session's instance loads, opencode starts an
    install of `@opencode-ai/plugin` in every config directory it reads,
    in the background, with an npm of its own (arborist) run in process.
    Measured with the same build on a fresh home and an empty project:
    with the registry in reach, 1 to 9.5 GB within 70 s and still
    growing, no `package.json` or lock ever written, so every start
    begins again; with no network, 350 MB. It needs the network, which is
    why no test here saw it: the suite's sessions have none, and a session
    with *its model only* can't reach the registry. The demo's session
    was started with `internet`.
  - **No memory.high, anywhere** (`cgroup.Limits.MemHigh`: 0 is none now,
    as -1 was; the ⅞ default is gone). Over `memory.high` the kernel
    throttles the task that allocates and reclaims, and never kills. What
    a runaway holds is anonymous memory, which a host without swap can't
    reclaim: the leaf sits between high and max for good. Tile
    sandboxes, previews and git imports already ran without it, for this
    reason, said in their comments; backends, restricted terminals and
    agent sessions still had the first default. At `memory.max` the
    kernel's OOM killer acts, which xbind already handles for a backend
    (its log, the restart, the alert that offers a raise). An agent
    session now says it too: as it ends, a leaf that counted an OOM kill
    puts a notice in the session's log (`leafOOMKills`, read before the
    leaf is dropped) and a warning in xbind's.
  - **The install is kept from starting, by opencode's own rule.** Read
    from the build: it skips a directory that isn't writable, or that has
    a `node_modules` and a `package-lock.json` whose root names every
    dependency of `package.json` and the plugin. The agent host puts each
    directory opencode would use in that state before it starts opencode
    (`internal/agent/host/opencode.go`): the global config directory,
    `~/.opencode`, `$OPENCODE_CONFIG_DIR`, each `.opencode` from the
    session's directory up to the repository's root. A `package.json` the
    person wrote is never rewritten, installed packages stay, a whole
    lock is left alone. Measured with the build and the registry in
    reach: no request to it, 460 MB. It rides in `bx`, which every
    session's sandbox already gets from xbind, so an upgrade fixes it
    with the rootfs image as it is.
  - **What it gives up:** the plugin package is no longer fetched for a
    person whose own opencode tool or plugin imports it; `npm install`
    in that directory gets it (the `package.json` names it). The
    directories of a home hit before keep the packages the unfinished
    install left, and its npm cache (about 120 MB).
  - **Not covered:** a coding agent the agent template starts inside a
    tile sandbox is started by that sandbox's manager, not by the agent
    host; its leaf has no memory.high, so opencode there is OOM-killed
    at the sandbox's cap, with internet. The same seed belongs in that
    path next.
  - Rejected: **a switch of opencode's** (`OPENCODE_PURE` and
    `OPENCODE_DISABLE_DEFAULT_PLUGINS` were tried: the install runs);
    **`npm_config_offline` in the agent's environment** (it would stop
    the install, and every `npm install` the agent itself runs in the
    tile); **a read-only config directory** (opencode skips it, and the
    person can no longer keep their own config there); **a bigger cap**
    (the growth has no ceiling: 9.5 GB and rising when it was stopped);
    **shipping the package in the rootfs and linking it into each home**
    (it needs a new image on every host; the seed needs only xbind);
    **keeping memory.high and killing on pressure from xbind** (a second
    OOM killer to keep right, for a ceiling that buys nothing without
    swap).

- **D307 — A terminal's mount table is frozen; what the init started
  before the guards is out of the shell's reach; the read guard is never
  silently missing** (2026-12-13; the owner ran a red-team agent in a demo
  VM, "told it to capture a flag outside of xbin. It failed […] there are
  some minor additional things we can add for defense in depth from the
  agent feedback". Testing the first item of that feedback found the guard
  it was to deepen had holes). A tile terminal's shell is root of the user
  namespace that owns its mount namespace, and an admin's keeps
  CAP_SYS_ADMIN: the kernel locks a mount only against a less privileged
  namespace, so the masks and the read-only workspace bind are the
  shell's to change. The mount guard (2026-07) denied umount2,
  move_mount, open_tree and mount(MS_MOVE). Shown in a sandbox laid out
  as a terminal's (`internal/sandbox/peel_linux_test.go`, with its
  control): `mount_setattr` makes the workspace writable on every kernel,
  and on a detached clone writes under the `.xbin` mask — Landlock hooks
  neither, and the read guard is READ_FILE only; a non-recursive bind, an
  overlay over the workspace, and fsopen/fsmount read under the masks on a
  kernel without Landlock; the root's fuse-overlayfs, started before any
  guard, holds descriptors on the layer directories (the upper one is in
  the workspace's `.xbin`) and no filter, and /proc/<pid>/fd leads from
  them to the secrets on a kernel without Landlock. Restricted terminals,
  tile sandboxes and backends hold no capability over their mounts and
  were not affected. D255 had named the bind and remount attacks for a
  session on an untrusted tile and confined that session; on a trusted
  tile the admin's own code was the threat model's limit, which a coding
  agent in that session is not inside.
  - **Freeze, don't list.** The terminal guard
    (`internal/sandbox/termguard_linux.go`) answers EPERM to mount (all
    but a pure propagation change, which `unshare -m` needs and which
    shows and changes nothing while nothing can be mounted), umount2,
    pivot_root, mount_setattr, open_tree, open_tree_attr, move_mount and
    open_by_handle_at (a handle names an inode, not a path), and ENOSYS to
    fsopen/fsconfig/fsmount/fspick (what libmount falls back from). A
    call numbered above the newest this build has read
    (`terminalSyscallCeiling`, 472) is ENOSYS: open_tree_attr (6.15) was
    the next mount_setattr waiting to be missed. Every filter answers
    amd64's x32 numbering with ENOSYS: same audit architecture, another
    table, and a filter that compares numbers was walked past on a kernel
    built with that ABI. The backend list gained the three calls its
    "mount family" lacked.
  - **CAP_SYS_PTRACE is dropped from an unrestricted session**
    (`terminalDropCaps`). Same uid, so the kernel's rule is the capability
    sets: the shell may trace, and read /proc/<pid>/fd of, a process whose
    permitted set is within its own. fuse-overlayfs holds the full set.
    This closes the helper on every kernel; Landlock's ptrace scoping
    closes it a second time where there is Landlock.
  - **/dev/fuse leaves a terminal's /dev** once the root is mounted
    (`hideFuseDevice`): nothing there can mount, and a FUSE server is how
    a sandbox presents files the kernel never made.
  - **The surface part**, which the operator can leave out
    (`XBIN_TERMINAL_SURFACE=wide`): io_uring is ENOSYS; socket() outside
    unix, inet, inet6 and netlink is EAFNOSUPPORT; netlink for netfilter
    and xfrm is EPROTONOSUPPORT. Not about the masks: where the kernel
    bugs reachable from a user namespace have been. An allow-list of
    families, so a new one is refused until read.
  - **The read guard installs or the session fails** on a kernel with
    Landlock (it was `_ =`). Without Landlock a session starts, boot
    warns, the runtime tab says so, and `XBIN_REQUIRE_READ_GUARD=on`
    refuses it. Not on by default: a host without Landlock would lose
    every terminal on upgrade (docs/compat.md), and since this entry its
    mount table and the helper are closed there too.
  - **BREAKING**, as a security fix: anything that mounted in a terminal
    no longer does (docs/changes/2026-12-13-terminal-mounts.md). Verified
    under the guard on the base rootfs: bun, opencode, go, git, python,
    unshare -m/-U/-n/-p, strace, apt's rename
    (`termtools_linux_test.go`).
  - Rejected: **more entries on the deny-list** (the shape that failed
    twice); **dropping CAP_SYS_ADMIN from admin terminals** (network and
    pid namespaces, which Chromium's sandbox and `ip netns` use, need it;
    restricted terminals already do without); **the shell in a nested
    user namespace**, so the kernel itself locks the init's mounts and
    hides the helper (the right structure, and a rewrite of the sandbox's
    network and capability model: later, not in a release fix);
    **Landlock for writes** (MAKE_* on `/` cannot be granted without
    granting the secrets; WRITE_FILE alone would refuse a new file in
    `/`); **an opt-out for the mount part** (it is the hole);
    **a cgroup device filter** (xbind is rootless; and with no FUSE mount
    there is no device node to open); **allowing recursive binds** (they
    keep the masks, and nothing that needs one works without the rest).
  - Open: fuse-overlayfs itself runs unfiltered with full capabilities; a
    bug in it reached through file operations is outside this entry. The
    container-host backend (`cap:containers`) keeps its mounts by design
    and has only its own tile bound.

- **D308 — Workspace-root files that terminals read are rewritten in
  place** (2026-12-13; from the same day's agent run: "The root workspace
  go.work was not readable from this session"; and the owner on the
  manifest: "it should be whatever makes most sense and is secure"). The
  terminal read guard grants READ_FILE on each workspace-root entry
  separately at session start, because a rule on the root would cover
  .xbin, data and homes, and a Landlock file rule is bound to its inode.
  So a root file replaced by rename read as EACCES in every open session:
  `go.work` after a Go tile was added, and `xbin.json` after any grant,
  binding or lifecycle change. Both are now written with
  `fsutil.WriteFileInPlace`, and only when the content changed: it opens a
  regular file at the name with O_NOFOLLOW (anything else goes to
  WriteFileAtomic: a link is replaced, never followed) and does one write
  from offset 0, padded with newlines to the old length, then cuts to the
  new length and fsyncs. It never truncates first, so a reader outside
  xbind finds the old content, or the new one followed by blank lines,
  except inside that one write.
  - `go.work` is generated: a crash-torn one (a mix, zeros, a marker
    prefix) counts as xbind's and is regenerated at boot before any
    session.
  - `xbin.json` is the workspace's durable state, so it goes through a
    journal (`internal/registry/wsfile.go`): the whole manifest is written
    to `.xbin/xbin.json.journal` (WriteFileAtomic), the file is rewritten
    in place, the journal is removed. A journal that is there is finished
    before any read or write, and by boot before the registry is opened,
    so a crash leaves the old manifest or the new one. Where it can't be
    copied (a read-only workspace) it is read in the file's place. A
    change that can't reach the journal is refused and undone in memory.
  - xbind's reads and writes take one lock (`wsFileMu`; `rootWorkMu` for
    go.work); everything else reads the registry's copy.
  - Found on the way and closed: **`/c/xbin.json` served the whole
    workspace manifest**, and under the default legacy asset rule to a
    request with no credential that carried a sandboxed frame's
    Fetch-Metadata from an address someone had signed in from within the
    hour — the topology a member's terminal sees redacted (D40). The
    content route refuses the manifest in every asset mode, and the
    root's `go.work` with it (it names every Go tile, which a restricted
    terminal's copy filters). No shipped frontend fetched either
    (checked at v0.3.79 and v0.3.93).
  - Rejected: **a rule on the root directory** (exposes the secrets);
    **a lock outside xbind** (the go command, cat and bx take none);
    **truncate-then-write** (readers would see an empty file); **atomic
    replace** (a new inode); **a staged root view for admin terminals**
    (larger, and the journal makes it unnecessary).
  - Not covered: a root file a person replaces by rename (a new inode,
    readable from the next session) and new top-level entries. If xbind
    crashes mid-write and a person hand-edits xbin.json before the
    restart, the journal overwrites that edit at boot. `/c/AGENTS.md`,
    the generic brief, is still served under the legacy asset rule.

- **D309 — SSO requests: one client, judged at connect, failures in
  xbind's words** (2026-12-13; the red-team feedback's item on
  `auth-settings/sso/test`). Every request xbind makes for SSO goes
  through `ssoClient` (`internal/server/ssohttp.go`): discovery, JWKS,
  token exchange, UserInfo, the GitHub and Google group APIs, and the
  connection test, which now runs sign-in's own code path. The dialer's
  Control judges the address actually connected to, on every hop and for
  every URL of the discovery document. Refused: link-local (169.254/16,
  fe80::/10), the clouds' metadata addresses that are not link-local,
  unspecified and 0/8, multicast and broadcast, also inside IPv4-mapped,
  NAT64 and IPv4-compatible forms. Loopback, RFC1918, ULA and CGNAT stay
  reachable. Redirects: at most 3, on the same scheme and host. An answer
  other than 200 becomes its status plus an RFC 6749 or GitHub error code
  from a fixed list; discovery is done by xbind and go-oidc's JWKS errors
  are wrapped, so no body, reason phrase or banner reaches the test
  report, the logs or a person's sync error.
  - Rejected: **webfetch.PublicAddr or PrivateOK, as imports use** — an
    issuer is an admin's configuration, a self-hosted IdP on loopback or
    a LAN is a setup in the wild (`users.SetSSO`, docs/compat.md),
    IPv6-only hosts reach IPv4-only providers through NAT64, and fake-IP
    proxies answer from 198.18/15.
  - Accepted residue: an `xbin:users` holder can still make blind
    requests to loopback and LAN addresses and learn a status code, the
    price of LAN IdPs. Through `HTTPS_PROXY` (kept, as documented) only
    the literal host and the proxy's address are judged.

- **D310 — The host kernel's patch state in the runtime view: files only,
  never the package manager** (2026-12-13; the red-team feedback: "The
  running kernel was superseded and missed two available OverlayFS
  fixes"). Sandboxes rest on kernel interfaces where CVEs cluster, and a
  fix does nothing until the host boots into it. xbind reports
  `hostKernel` (running release, distro, reboot `required|no|unknown`
  with reasons) beside `protections` in `/runtime` and `/sandboxes`, in
  the admin cards and in `bx doctor` (`internal/hostkernel`). It reads:
  `/run/reboot-required(.pkgs)`; the modules trees and `/boot/vmlinuz-*`
  compared like with like (the same release text with only the numbers
  differing, in numeric order); the running release's missing modules
  directory; NixOS's booted against current kernel.
  - Rejected: **asking apt, dnf or pacman for available updates** — it
    means running programs as xbind, network access and per-distro
    parsers, and the answer depends on repository state xbind can't vouch
    for; so "none pending" honestly means "nothing installed says so".
    **Comparing across release forms** (`-aws` against `-generic`, Debian
    12's numbering against 13's): guessing which kernel boots.
  - In a container the kernel files are the image's: the answer is
    unknown. A pending reboot is a warning in `bx doctor`, never a
    failure: the host's operator decides when to reboot.

- **D311 — A session a terminal's token opens is capped at that terminal**
  (2026-12-13; the red-team feedback: "The terminal token could create
  another agent session […] Add rate limits and tests ensuring no
  network/API scope can be inherited implicitly"). A shell's own token
  (`bx agent` in a terminal) keeps opening agent sessions; who may is
  unchanged (docs/compat.md, docs/bx.md). Reading the route for what such
  a session gets found two things taken from the PERSON's grants instead
  of from the terminal that opened it: with no `net` named the session
  got the person's default scope — an internet-reaching agent beside a
  terminal its person had narrowed to one network set, which that
  terminal's token can prompt — and any GPU asked for. Now
  (`internal/term/sessiontoken.go`) the session has its minter's ceiling:
  no `net` named takes the terminal's scope and a scope it doesn't reach
  becomes the terminal's own (offline, an owner's set under the owner
  scope, and anything under host count as within); no GPU the terminal
  lacks; the real home only where the terminal has it (D255); always the
  restricted tier; 403 once the terminal has ended. xbind's own restart
  of such a session is capped at the session it replaces.
  - **Limits per token**: 32 opens a minute (429 with Retry-After) and 31
    sessions open at a time — every session a person may have besides
    the terminal itself, so the live cap refuses nothing the person's own
    32 didn't. The per-minute limit is the new control: sessions cannot
    be opened and ended in a loop, each a sandbox to build. (The first
    draft's 16 and 20 would have refused a script starting twenty runs
    from one shell, which worked.) xbind's own restarts and credentials a
    person holds are exempt.
  - Rejected: **a separate "may open sessions" capability bit** — it
    breaks documented `bx agent` in terminals, and with the caps a
    session the token opens has nothing its own shell lacks.
  - Open: the session opens on the whole tile where the terminal was
    opened in a subdirectory of it; the default deployment target is the
    primary, not the terminal's; where an admin switched the LLM
    connector off for terminals and on for agents, a terminal reaches it
    through an agent it opens (metered to the same person).

- **D312 — In a sandbox, a coding agent doesn't ask about what the sandbox
  bounds** (2026-12-13; the owner: "OpenCode still asks for permissions.
  Either we should run OpenCode in some skip-permissions mode (it's in an
  apparently really strong sandbox anyways), or in its default config
  allow the reads it needs by default (also apply to other supported
  harnesses if relevant)". His run stopped three times for a click:
  OpenCode's `external_directory` asks for the workspace root, the SDK and
  `/tmp`.) Outside the tile, xbind's sandbox shows only its own things:
  the workspace read-only but for the tile and `$HOME`, its secrets
  masked, the SDK bound read-only, `/tmp`, and a root layer that is the
  session's. In a sandboxed session xbind says so to the harness at
  session start, in the harness's own setting, rendered from this
  install's paths (`sdk/acp/reach.go`: `Provider.Reach`, `ReachSetup`,
  `SandboxDirs.Confined`; `internal/term/agentreach.go`):
  - **OpenCode**: `OPENCODE_PERMISSION` allowing `external_directory`
    everywhere (read from 1.18.32: merged over the whole config's
    permission, last). A variable of its own, so the LLM connector's
    `OPENCODE_CONFIG_CONTENT` is untouched. Writes are covered too, as
    its one permission covers both: a write the sandbox doesn't allow
    fails, one it allows stays in the session's layers.
  - **Claude Code**: `Read(//**)` in `_meta.claudeCode.options.allowedTools`
    (merged with the catalog's thinking option), and the workspace root,
    the binds, `/tmp` and `$HOME` as ACP `additionalDirectories`, sent
    only to an agent that advertises them.
  - **Codex**: `$HOME` as a writable root; it already reads everywhere
    and writes `/tmp`, and its adapter makes additional directories
    writable roots, so a read-only bind is never given.
  - **Gemini CLI**: `--include-directories` for the binds and `/tmp`
    only: its search without a path walks every include directory, and
    one that doesn't exist fails its start.
  - Not a bypass: modes are unchanged, writes ask as each mode says,
    OpenCode's `.env` asks and its plan agent's edit deny stay, a
    person's own Claude Code deny and ask rules win, and with isolation
    off nothing is rendered. Each was checked against the pinned binary
    offline, with a scripted endpoint and no model.
  - Rejected: **a skip-permissions or yolo mode** (it removes asks people
    chose, and Explicit modes stay explicit, D250); **the permission in
    `OPENCODE_CONFIG_CONTENT`** (the connector's, which it would clobber
    or be clobbered by); **the workspace root and `$HOME` for Gemini**
    (large walks on every search).
  - Consequences: a top-level OpenCode `permission` in a tile's or
    person's config no longer keeps a directory asking; a narrower rule
    after its `"*"` key, or an agent-level permission, still does.
  - **Codex** (the owner on its modes: "use whatever mode produces best
    user UX"). Read from codex-acp 1.13.1 and run offline against codex
    0.156.1: none of its modes asks before every edit and command —
    `read-only` ("Ask for approval") edits and runs in its directory
    unasked wherever its own sandbox works. Its own sandbox (bubblewrap)
    cannot start inside xbind's, so there `read-only` asks for every
    action and `agent` hands each to a guardian model (issue K,
    plans/wsagent/real-model-feedback-2026-11-17.md). So the catalog
    names no asking mode for Codex (no ApproveMode, PlanMode or AskModes,
    as OpenCode's entry), and in a confined sandbox
    (`Provider.InSandbox` / `Confined()`, which xbind serves when
    isolation is on) Codex starts and works in `agent-full-access`: that
    mode lifts only Codex's own sandbox, and inside xbind's it is an
    ordinary mode, not a bypass. A person's workspace agent therefore no
    longer starts Codex unasked: the start goes to the sheet, which says
    it acts without asking. Rejected: **config overrides** for the
    sandbox policy (codex-acp sets it per turn from the mode).
  - **The agent template's harness sessions** (the owner: "should also be
    hands-off / auto mode"). A coding agent started with no mode named
    runs in its auto mode unless a person's own setting is approve; the
    pick is kept as `auto` and resolved against the box at each start
    (which is how Codex gets full access in a confined box). A box its
    manager isolates is told `/tmp` and its home are its own; a box whose
    manager says `confined` — optional and additive in the sandbox
    contract; coding-sandbox says it for a box on xbind's own runtime
    with no writable mount — gets the rest (OpenCode's allow, Claude
    Code's read rule, the confined mode table). An older manager is the
    conservative answer. A newer template on an older xbind does not
    build (docs/compat.md says that direction is not promised).
  - Open: Gemini still refuses the workspace root and `$HOME` to its file
    tools; issue K itself, and the template's wiring against a live box,
    were checked in a rig and by unit tests, not in a running xbind.
- **D313 — Live marks: one line for work in the background, one rule for
  what waits for you** (2026-12-13; the owner: "it would be nice if UI
  elements that require user action or are 'active' had some consistent
  feature across the UI, eg when a tile agent is working the subagent
  thing in the conversation could have a similar ping bar as we have in
  the tile indicating some background process that is related is running,
  not just the working.. counter").
  - `theme.css` has `.bx-working` (a 2px line that keeps moving along the
    element's top edge; `.agent` puts it in the agent field) and
    `.bx-needs-you` (a warning rule on the left edge over the warning's
    tint); `/vendor/bx-live.js` carries the same rules for shadow roots,
    and a test keeps the two identical. Both go beside the words that
    name the state, never instead of them.
  - The design rules said "nothing loops" while the tile's agent strip
    (D301) and the load bar (D298) each had a moving line of their own.
    Rule 10 now names the one sanctioned loop instead of leaving two
    unwritten exceptions; a third look for the same state is what this
    entry exists to stop.
  - The line is a background that moves, not a box that is translated: an
    element that takes the class needs no `overflow` rule. The waiting
    rule is a background too, since the focus halo is the box-shadow.
  - Rejected: a pulsing dot (rule 4 and 10; it says "alive", not "work is
    going on for this"), a spinner, a new token for the line's colour
    (the accent and the agent field say who works).
  - Where they are worn: the workspace agent's cards (a host block says
    `live: 'work' | 'agent' | 'needs'` and the kit's frame takes the
    class — an optional field, no kit revision), its strip's control for
    the session's tile agents (what waits first, then what works; a
    pop-over lists them with Open and Show in conversation; nothing when
    none is active), the tile's agent strip (its own two loops gone: the
    square is still, the line is the one loop), the kit's sub-agent cards,
    the dock's "Waiting for you". A brief in draft counts as waiting. The
    waiting mark is drawn by `::after` over the element's own background
    (a rule that set `background` was overridden by every card that has
    one).
  - Not marked yet, by how often they are seen: the kit's running tool
    card and "Thinking…", the Agent tab's status dot, the shell's top-bar
    agent chip and build squares, the template's run list, the kit's
    permission cards (their own full warning border), deployment and
    import rows, the admin tile's badges.
- **D314 — A path is not a word about a model** (2026-12-13; from the
  owner's screenshot of a demo: Codex ended at once with "unexpected
  status 404 Not Found: this relay serves /v1/chat/completions,
  /v1/completions and /v1/…"). D244 translates a Responses call for an
  upstream that says it has no such route, and takes a refusal that
  speaks of a model for the model's (a caller can provoke one). The
  demo's relay answers an unknown route with the list of the routes it
  has, `/v1/models` among them, so its "no such route" read as a refusal
  of the model and went to Codex as it was. `routeMissing` now leaves
  out what looks like a path or a URL before it looks for the word.
  - What a caller can provoke is unchanged: a refusal is the upstream's
    own body, and nothing is remembered until a translated call worked.
  - The screenshot cuts the relay's sentence after "/v1/"; that it ends in
    "models" is my reading of why xbind passed the 404 on (it passes one
    on only when the body has the word), not something I saw.


- **D315 — A new home is born with its XDG directories, and OpenCode's
  own are made before it starts: the kernel's ECHILD race on an overlay
  over FUSE** (2026-12-13; a demo VM on v0.3.94: a plan's "start a tile
  agent — OpenCode" line, the person's first sandbox session, failed with
  "the agent did not start: initialize: io: read/write on closed pipe";
  Codex and then OpenCode started fine a minute later). Not a v0.3.94
  change: encrypted homes (D254, since v0.3.86).
  - **Cause**, reproduced: the person's first session makes their
    encrypted home — a kernel overlay whose upper layer is gocryptfs, a
    FUSE filesystem. OpenCode 1.18.32 (Bun) makes its directories from
    several threads at once on its first start; while one thread makes
    `~/.local` and `~/.local/share`, another's
    `mkdir(~/.local/share/opencode/log)` gets ECHILD, and OpenCode exits 1
    in about 0.35 s, before it answers `initialize`. In the kernel
    (fs/overlayfs): `ovl_instantiate()` copied the FUSE dentry's
    revalidate flag onto the hashed, still-negative overlay dentry before
    `ovl_get_inode()` (a FUSE round trip) and `d_instantiate()`; a
    ref-walk in that window ends in `ovl_dentry_revalidate_common()`'s
    `WARN_ON(!(flags & LOOKUP_RCU)); return -ECHILD;`. Fixed upstream by
    75e89c0055c1 "ovl: set the revalidate flags after d_instantiate()"
    (7.3; backported to 6.18.y, 6.12.y, 6.6.y in November 2026; 7.2.y
    ended at 7.2.15 without it). Any overlay with a FUSE upper has it:
    every encrypted home and every tile home in a volume, on such a
    kernel; it cannot be closed from user space.
  - **Evidence**: an isolated xbind with `XBIN_TEMP_DEMO` and encrypted
    homes, a tile from the starter and an OpenCode session at once: 7 of
    32 first starts on a newborn home failed so (exit 1, the ECHILD line
    in the session's log); a plaintext home 0 of 2. Without xbind
    (unshare, gocryptfs, a `userxattr` overlay, `opencode --version` in a
    fresh $HOME): 27 of 205, 0 of 60 on gocryptfs alone, 0 of 60 on the
    same overlay over a plain directory. A small C program (one thread
    makes a fresh directory, four stat it and make a child under it): 212
    ECHILD in 2000 rounds on the overlay over gocryptfs, 0 on both
    controls. Kernel here 7.2.15. With this change: 150 of 150 first OpenCode starts on newborn encrypted homes, 0 failures (a pre-fix build in the same session: 4 of 36 failed so).
  - **What changed**: the agent host makes OpenCode's directories
    (`internal/agent/host/opencode.go` opencodeDirs: cache/opencode/bin,
    config/opencode, share/opencode/{log,repos}, state/opencode/locks,
    under $XDG_… or $HOME), sequentially, before it spawns OpenCode —
    derived by running the pinned binary to a first session/new in a
    fresh home; the opt-in `TestSeedHoldsForOpencode` fails when a pin
    bump makes one more. A new home is born with `.cache`, `.config`,
    `.local`, `.local/share`, `.local/state` (`term.HomeDirs`): an
    encrypted home and a tile home in a volume by the seeding run, a
    plaintext tile's fresh home in its tar, a new plaintext home by
    exclusive mkdirs (only when every skeleton file was made by that
    call). A home already seeded is left alone. Its tools made what they
    use. The other pinned harnesses on a newborn encrypted home, 60
    first starts each: Claude Code's adapter opened its session 60 of 60; Codex and Gemini answered `initialize` 60 of 60 and refused session/new signed out, as they do; no process ended early and no ECHILD — and the same on the pre-fix build, 30 of 30 each, so none needed directories of its own (their signed-in first turns were not run).
  - **Words**: a start whose agent exits before `initialize` says how it
    ended and its last lines (agentstart.go, same day); docs/isolation.md
    names the kernel behaviour, what a person sees and that running the
    tool again works.
  - **No retry** of a failed start by xbind: a second start would have
    hidden this one (the first made the directories), but it would also
    hide every deterministic failure behind a doubled delay — a missing
    command, a refused sandbox, a signed-out agent, an OOM kill that
    repeats — and an agent that got past `session/new` may have acted.
    The person's own "start again" is one click, and the error now says
    why.
  - **Not taken**: sessions as child user namespaces of the hold, with
    the gocryptfs mount `allow_other` and no overlay — the home would be
    FUSE alone (0 hits above). It re-plumbs how every session gets its
    home (plans/homes/encrypted-homes.md §3.1: a session in a sibling
    user namespace cannot use the FUSE mount directly; the clone of a
    kernel overlay is what crosses), for a bug the kernel has fixed.
  - Open: a tool other than OpenCode that makes a tree from several
    threads in a new part of an encrypted home can still meet it once on
    an unfixed kernel; a workspace on a FUSE filesystem (ceph-fuse) under
    a kernel overlay would have the same race.
- **D316 — Slash commands of xbin's own, the same words on every agent
  surface** (2026-12-13; the owner: "Agtt and tile agent should have basic
  commands like / clear / compact, etc.").
  - One table and its rules in the chat kit, `/vendor/chat/commands.js`
    (kit revision 6), pure and dependency-free: the names, words and
    arguments; the menu (`commandMenu`), what a draft runs (`commandOf`),
    who runs a name (`runner`), a picked name (`pickName`), `/help`. The
    kit's composer takes `xbinCommands` and emits `bx-chat-command`; the
    Agent tab (`web/agent-commands.js`) and the workspace agent's page
    (`ws/commands.js`) hand it their handlers; the template's page has its
    own composer and runs the same rules in `page-commands.js` over
    `model/commands.js`, which its native view (`native/commands.js`) uses
    too. Each command is a shortcut to an action the surface already has;
    no backend behaviour is new (the fake ACP agent's `commands a,b`
    prompt is a test fixture).
  - The set: `/compact`, `/clear` (alias `/new`), `/stop`, `/model`,
    `/help` everywhere (disabled with the reason where a surface can't, so
    a typed one is never sent to a model); `/mode` and `/effort` where a
    picker exists (the Agent tab; the template's coding-agent runs through
    #hctl; `/effort` the template's effort chip); `/retry` (alias
    `/resume`: the Retry button's word, the route's name) and `/learn` on
    the template. Rejected: commands for forms (new chat with options,
    scope ticks, settings), `/scope` and `/notebook` on the workspace
    page (a menu entry each, not a composer action), `/delete` (nothing is
    destroyed by a command).
  - Clash rule, per name: for what is done to its own context the coding
    agent's advertised command wins — its `/compact` is the real
    compaction, its `/clear` its own context; it takes xbin's row in
    xbin's place in the menu and is sent as text, as before. A control of
    the surface itself stays xbin's (`over` in the table): `/stop` and
    `/help` always — an agent's own `/stop` would wait in the queue behind
    the turn it was meant to stop (Claude Code may advertise one), and
    `/help` lists every command here, the agent's among them (Gemini
    advertises its own) — and `/model`, `/mode`, `/effort` while the
    surface has that picker (the session's own option, set over ACP),
    the agent's own only where it has none. An alias it advertises (OpenCode could advertise `new`) is its
    own too; xbin's command keeps its name. xbin's rows wear an "xbin" chip
    (the native primitive has none: "xbin: " in the description).
  - Only an exact command runs: `/` and an offered name at the very start,
    one line (trailing blanks aside), nothing after a command that takes
    nothing, one word after one that takes a name. A name argument is one
    word, not "anything": `/model which one is best?` is a question for
    the model, not a failed pick. `//` and a leading space send the line
    as a message (said in `/help`). A disabled command keeps the text in
    the box and says why; one with files staged is refused with a note and
    the files kept.
  - Enter on a menu row still puts the command in the box (the composers
    always did; the owner's "only if natural" rule), and the next Enter
    runs it — the line under the menu says what it will do.
  - `/clear` per surface: the template's New chat, set like the open
    conversation (class, model, effort, sandbox; a coding agent's run: that
    agent and its options) for that chat only — nothing remembered as a
    default, since a command shouldn't change your settings behind the
    pickers; the workspace page's New session (the switcher's: scope and
    model copied); the Agent tab's launcher start in this tab's place: the
    session it was typed in is ended and its transcript kept in History
    (where it can be continued), and `/clear` is refused while a turn runs
    ("/stop it first"). First built as a new tab beside one left open; I
    changed it: "start over" that leaves the old agent running keeps its
    process and its slot of the person's session limit for nothing, and a
    person who clears a few times a day would walk into the limit. The
    template has no empty conversation to open, so its "opened at once" is
    the new-chat view, whose first message starts it.
  - Compat: the template's page and its native view load the kit module
    with a guarded dynamic import; on an xbind before revision 6 there are
    no commands and every "/…" is a message, as before — so no `NEEDS`
    bump (NEEDS.kit stays 4, NEEDS.ws 5). An older template on this kit
    never sets `xbinCommands`, so the composer is as it was. `slashQuery`,
    `matchCommands` and `commandHint` are unchanged (the Swift port's
    parity fixtures hold them); the menu with xbin's rows shows 12 rows,
    not 8.
  - Not done: the Swift Agent tab (it would take the table as data — a
    port of `commandOf`/`commandMenu` beside `Slash.swift`, a parity
    section for them in `native/tools/agent-parity.mjs`, and handlers for
    the launcher, Stop and its pickers), and the workspace agent's native
    view (`native/ws-chat.js`).
- **D317 — A conversation idle for hours is compacted before it goes on;
  a workspace agent's after six hours, by default** (2026-12-13; the
  owner: "Additionally workspace agent by default should auto-compact on
  idle when it's idle for 6 hours or more").
  - Why: a provider's prompt cache lives minutes (an hour at most), so the
    first call after a long pause resends the whole context uncached —
    full price and the slowest time to first token. Folding the older
    turns first makes that call, and every one after it, carry a summary
    instead.
  - Idle: no message added to the transcript (a person's, an update from
    xbin or a tile agent, the model's own — every model call writes one)
    and no turn started, for the threshold. The mark is read, not stored:
    the newest message's `created` and `runs.turn_started`. What was
    judged of a spell is the journal's: every compaction step now carries
    `seq` (the newest message it saw), and a skip is a step of kind `idle`
    `{reason, seq, idleMs, foldTokens, error?}` that model/fold.js never
    draws. No schema change, so an old database opens as it was; a
    compaction step from before (no `seq`) is judged by size instead.
  - When: the sealed backend stops after three idle minutes and xbind
    can't wake it at a time, so the work is done at the next use after the
    mark — (1) before the next turn that starts from rest or a wait for a
    person, in that turn's actor, before what woke it is delivered (the
    pass snapshots the run: `startTurn` writes this turn's start); (2)
    when the person opens the session: the page already sends `PUT
    /ws/prefs {lastSession}` on every open or pick, only the person can
    send it, and the handler queues an inbox row `compact {reason: idle}`
    the run's actor takes in order, never beside a turn — so it is usually
    done by the time they have typed; (3) while the process happens to be
    up at the mark (an `alwaysOn` instance), a timer armed when the run's
    actor goes quiet. That timer is kept apart from the engine's wake
    timers, which hold the process up (`updateHoldLocked`): a six-hour
    hold would keep every workspace agent running for six hours. Starting
    the backend compacts nothing: a mark already past arms no timer, and
    only an opened or used session is judged.
  - Worth a call: it keeps verbatim the newest messages within 8 000
    tokens (at least `keepTailMsgs`, 6) and runs only when at least
    12 000 tokens (8 × `summaryAllowance`) would be folded. The summarizer
    reads about what it folds (tool outputs cut to 1500 characters) and
    writes up to 1 500 tokens, at output prices several times input's;
    below the floor the first call after the pause saves less than that,
    and a few thousand tokens read in a fraction of a second. Skipped,
    once, when nothing was added since the last compaction (`unchanged`),
    under the floor (`small`), while a workspace agent's switch is off
    (`off`: off means no model call) or a quota the connector stopped a
    call for is in force (`quota`), or when the call fails (`failed`: no
    model, a refusal — the error kept). The first two hold until something
    is added; the rest are judged again at the next use, and not said
    twice for one spell. The turn then goes on uncompacted, as before.
  - Measured with the fake model (estimator tokens, chars/4; a workspace
    session with its own system prompt and tools):
    (a) 12 turns answered with ~3 000 tokens each, resumed after 7 h: 2
    calls instead of 1 — the compaction read ~7 200 tokens (the fake's
    summary is 14 tokens; a real one up to 1 500) — and the turn's first
    prompt fell from ~40 800 to ~14 000 tokens (every later call of that
    turn and the next ones saves the same ~26 800);
    (b) 3 turns of ~500 tokens: 1 call, no compaction;
    (c) nothing added since a person's compaction, opened and resumed: 1
    call, no compaction;
    (d) four such sessions idle 7 h, one opened: 1 compaction, for that
    one; the other three none.
    The call is the session's `memory` model (the session's own model in a
    workspace agent), under its handle; like every compaction and title
    call it is metered by the LLM connector, not counted in the run's own
    `llm_calls` (unchanged).
  - The setting: the engine's `idleCompactAfter` (a duration, "2d",
    "off"; "" the mode's default), read live from the tile's config like
    `maxActiveRuns`: off in a normal instance (the ⚙ Config tab's "Compact
    after idle"), six hours in workspace mode. For the workspace agent the
    knob is the person's own `idleCompact` in the backend's `/ws/prefs` —
    the one per-person settings surface it already has (model, last
    session). xbind's agent preferences (internal/agentprefs) are the
    person's other surface, with a UI in the dock, but adding it there
    means a new field in xbind, its UI and a way for the backend to read
    it; the workspace's contextBudget (internal/delegation) is an admin
    policy, not a person's. No page control was built.
  - The chat says it on the step it already draws: `reason: "idle"`,
    `idleMs` → "Earlier turns were summarised after 9 hours without
    activity" (rounded: minutes, hours under two days, else days); the
    template's line gains ", after 9 hours without activity". An older
    page ignores the fields.
  - Rejected: **a sweep at start-up** (it would spend a call on every old
    session whether or not anyone returns); **a polling ticker** (D81: no
    tickers); **the wake machinery that holds the process** (above);
    **compacting on a state poll or any read** (only the person's own
    open); **a forced compaction** (it keeps only 6 messages, which empties
    the chat of everything older — the idle one keeps ~8 000 tokens);
    **the budget's rule** (keep half the budget: on a 200k-window model it
    would fold nothing below ~68 000 tokens); **masking alone when under
    the floor** (free, but "nothing changes" is the simpler promise);
    **a new inbox kind** (an older binary sharing the file in a swap, or
    after a downgrade, would leave it undelivered and keep a resume job
    alive; a `compact` row with a reason it doesn't know it takes as a
    person's compaction instead — the lesser harm).
  - Surprises worth saying to people: the chat shows only messages not
    compacted, so after it a long conversation shows its newest few turns
    and "earlier turns were compacted into the summary" (recall and
    `message_get` still reach the rest); an open page keeps showing the
    older messages until it reads the view again (a reload, picking the
    session again: model/session.js takes no message rows on a
    compaction — read from the code, not driven); the step line may sort
    after the message that triggered it when both fall in the same
    second; the iOS app sends no open signal, so there it happens before
    the next turn.
- **D318 — A decided card stays where its turn is; a failed plan can be
  dismissed** (2026-12-13; the owner: "after some change requests are
  made, but only partially applied, after page refresh they appear at the
  bottom of the conversation (wrong, after approval/dismissal even partial
  they should not reappear at the bottom), done changes also reappear at
  the bottom after page refresh; There is no dismiss").
  - **Two causes, both shown failing first.** After a reload the page
    holds the newest 50 messages, so the call that filed an older card is
    not held and `compose` (ws/place.js) falls back to the card's time.
    (1) `model/fold.js` gave only tool and step blocks a time; a page that
    began with a person's or the agent's message read as "time 0, before
    everything", so the card was set at the end of that block's turn — the
    newest one, under the agent's latest answer (the owner's screenshot).
    (2) Where the first held block had a time, no held line preceded the
    card and it went to `tail`. A compaction did the same for good.
  - **Now:** every block carries its time; a card whose line is not held
    and that no held line precedes is an *earlier* card (`head`): drawn
    above the first row only while the transcript's start is on screen,
    else not at all until its page is loaded — then at its turn's end.
    What still waits for the person keeps the tail whatever its age (a
    request pending, proposed or to try again; a brief in draft or asked;
    a tile agent that waits for them; the running turn's cards).
  - **Dismiss** is on a plan card that kept a failure mark (a line failed,
    was stale or skipped). One click leaves the record — head, the agent's
    words, every line's outcome, Open, "Dismissed" and the time — and
    takes the red rule, the paragraph and the button. It is the person's,
    kept by the template's backend (`dismissed_ms` on the request row,
    `POST /ws/sessions/{id}/requests/{rid}/dismiss`, idempotent, 409 for
    one that still waits); the model is not told and xbind's own records
    are not touched.
  - With D313's strip control: "Show in conversation" reaches a card on an
    earlier page by loading the earlier messages up to it (offered
    disabled at first: a person should not have to page by hand to follow
    a control that names the card).
  - Not done: the app's own drawing of requests has no Dismiss; a failed
    tile agent's card, a failed call's card and the policy/taint refusal
    cards keep their marks with no way to quiet them (milder: a word or a
    warning rule, no paragraph).
- **D319 — A page that does not know what it is yet shows its own layout
  in grey, and keeps what is typed** (2026-12-13; the owner: "on first
  startup the workspace agent when opened, especially in a demo env, shows
  the AgTT base UI until (presumably) the backend compiles and loads […]
  for 5-10s the user may be typing a query into the input box that then is
  replaced with the actual workspace agent UX - a loading agent where the
  backend didn't reply yet should not show the UX until the frontend knows
  what it's supposed to be, better to show some loading state or
  input(that persists load)+grayed out mock components+loading").
  - **What happened:** `index.html` is the normal page's shell; `boot.js`
    asked `GET /ws/state` before it chose a page, and xbind holds that
    request for the whole build and start of the backend (no 503 for
    "starting": internal/proxy). The shell, composer and all, was on
    screen meanwhile, and `ws/page.js` then replaced the document. Four
    quick failures (a restart of xbind) loaded the normal page for good.
  - **Now:** at a sealed path the shell is never drawn (one CSS rule on
    the component meta xbind injects, so not even a first frame);
    `ws/loading.js` draws the workspace agent's layout as inert grey
    blocks, one status line under the live line (D313), and a real message
    box. `pageMode({patient})` keeps asking until a 404 or a 200 decides.
    `ws/page.js` draws nothing until it has the state, the sessions and
    the session in view (or failed), then swaps in one task: the text,
    the caret and the focus move into the composer, after an IME
    composition has ended. Measured: the box does not move (0 px) at 840
    and 420 px.
  - A normal instance is unchanged (shell at 10 ms, as before).
  - Not done: the app's native view still falls back to the normal view
    after four quick failures; a returning person's box drops by the hint
    line's height at the swap (unmeasured); Firefox and Safari not run.

- **D320 — Open sessions per person: limits the governors of each scope
  set** (2026-12-13; the owner: "Is 32-terminals-per-user limit
  hardcoded? Can we make that configurable in admin UI, per workspace,
  with per-user (and per-user in org) limit?"). It was: `maxSessions = 64`
  and `maxSessionsPerUser = 32` in internal/term, one pool of terminals and
  agent sessions counted by `homeKey`. Now `internal/sesslimits` (pure: the
  file, the resolver, the refusal's words), the broker's store and routes
  (`internal/broker/sessionlimits*.go`), the term manager's check at open
  (`internal/term/sesslimit.go`, asked by `prepare` before a home is made).
  - **The model.** Five settings, today's numbers the defaults: the
    workspace's limit for each person (32), a named person's own (replaces
    it for them), the workspace's total (64) — a workspace admin's; an
    org's limit for each person on its tiles and a named person's own
    there — none by default — an admin of the org's or a workspace
    admin's. Every cap that applies holds: the total, the person's
    workspace limit and, on a tile org O owns (the users store's owner of
    the session's tile — a map lookup, no walk), the person's limit in O.
    So **"per-user in org" means: a person's sessions on that org's tiles,
    capped by the org — never widening the workspace's**; a session on a
    tile no org owns counts for the workspace only. A session counts on the
    org that owns its tile when the next one opens (a tile moved to another
    org takes its open sessions with it); nothing ever ends a session —
    a lowered limit refuses the next one.
  - **Who counts.** The person whose home a session mounts (`homeKey`), as
    before: a tile agent a workspace agent starts counts for its person;
    the root token ("owner") is a person like any other under the default.
    A rule names an account id, so it never applies to the root token (the
    API answers 404 for "owner"); an account literally named `owner` still
    shares the root token's count, as it shares its home (homes.go).
  - **The refusal** says which limit, whose and what to do (CapPerson,
    CapOrg, CapTotal; the person's own limits first). It stays wrapped in
    `errLimit`: 409 on `POST /term/sessions`, 400 on `/ws/term`. No client
    matched the old words ("per-user terminal limit (32) reached — close
    some terminals", "session limit (64) reached"): searched web/,
    workspace-template/, native/, builtin-*/, hack/, test/ and every Go
    test. A browser can't read a refused WebSocket's body, so bx-terminal
    asks `GET /limits/sessions/mine?tile=<cwd>` after a new session's
    refused handshake and writes the words in red (the home-ask path's
    fallback too) — before, the person read "[disconnected]".
  - **Bounds** 1–1024 for every limit: a typo guard sized by a session's
    cost (a sandbox's processes, a fuse-overlayfs, a relay, 256 KiB of
    scrollback in xbind's heap — 256 MiB at 1024 — and a coding agent's
    runtime). A default for each person above the total is allowed and
    said in the UI and `bx` (the total holds first).
  - **D311 follows the person's limit**: `TokenLiveMax(L) = L − 1`,
    `TokenOpensPerMinute(L) = L` with L the token's person's workspace
    limit (own, else default), read at each open — the same relation as
    D311's 31/32. `TestTokenLimitsFollowPerson`.
  - **Storage**: `data/session-limits.json`, xbind's own, plain (read while
    the vault is sealed), written atomically (fsutil.WriteFileAtomicIn,
    0600) only once someone sets something; absent = the defaults; keys
    this xbind doesn't know are kept at every level on write (a later
    xbind's additions survive); unreadable or another schema = the defaults
    with a loud log line and `unreadable` in the view (the page's error
    alert), never overwritten (writes 500). An older xbind doesn't read it:
    32/64 hold there. Rules are keyed by id **and bound to the record's
    `created`** (users.User/Org.Created): deleting an account or an org
    drops its rules (deleteAccount, apiOrgDelete), and a rule the delete
    didn't reach (an older xbind deleted it) holds for no later account or
    org of that id; every write also sweeps such rules. The uid (uid.go)
    was not used: it is minted lazily, under an encrypted-home guard, for
    partitions and homes — not something a limit should mint.
  - **API, CLI, UI** in the limits surface: `GET /limits/sessions` (the
    scopes the caller governs — people with sessions open now or an own
    limit there, their count, the limit that applies, its source — plus
    `mine`), `GET /limits/sessions/mine[?tile=]`, `PUT /limits/sessions
    {org?, perPerson?, total?}`, `PUT /limits/sessions/people/{user}
    {org?, limit}` (null = back to the default); `bx limits sessions`; a
    Sessions section (`web/limits-sessions.js`, words in
    `web/sesslimits-kit.js`) above the tiles on `/xbin/limits` and in the
    admin console's limits tab (loaded with a dynamic import, so the tab
    still shows its tiles on an older xbind).
  - **Authority**: writes are a person's own act (limitsActor) — a
    workspace admin for the workspace and every org, an org's admin for
    theirs; 403 otherwise in plain words; never a tile's credentials,
    view-as, or a workspace agent (delegation table: PUT never, `GET
    /limits/sessions` refused — admin change sets don't cover it — `GET
    …/mine` a read; the handlers refuse a delegate too). Reads: any person;
    element principals 403. Audited (who, scope, setting/user, old → new);
    a `limits` event with no component.
  - **Not done**: the count and the open aren't atomic (as before: two
    opens at once can both pass at the last free slot); the people table's
    counts refresh on `limits`/`term` events and a Refresh button, not on
    other people's opens; no per-tile session cap.
- **D321 — A workspace agent sees its person's open sessions and ends the
  tile agents it started; ending anything else is its person's click**
  (2026-12-13; the owner: "workspace agent should have ability to list
  active tile terminals/agents, see which are actively working, when they
  were last active and have the ability to stop those sessions (if created
  by agent without approval)"). xbind caps a person's open sessions
  (terminals and coding-agent sessions together, 32); a tile agent a
  workspace agent starts stays open after its turn and holds a slot, and
  the agent could stop a turn (`tile_agent_cancel`) but not end a session,
  and saw only its own coding-agent sessions.
  - **Listing** (`GET /delegate/term-sessions`, read): the person's open
    sessions on tiles inside the conversation's scope that the orgs' rules
    let it into, as metadata: tile, kind, who opened it — xbind's own
    `Session.origin` (the holder, written at the open from the delegate
    principal; nothing a request says), a name a person or a start gave it
    (a coding agent's own title is withheld on a session this agent didn't
    start: `agentState.titled`), started, `lastIO` and for a coding agent
    status / working / waits. Never a terminal's bytes, a command, an
    environment or a last line. Rows elsewhere are counted (`notListed`),
    with `open` of `limit`. It taints as `GET /term/sessions` always did
    (delegateHides per shown row) — the same set today's `tile_agents`
    read already taints.
  - **"Last active" is xbind's fact**: `termwire.Hub` keeps the unix
    second bytes last passed (output, a client's input, or an agent
    session's event via Touch) in an atomic — one compare per write, never
    the bytes; attach and detach don't move it (they move `LastActive`,
    which the reaper keeps using). A terminal's foreground job is not
    known cheaply (no ptrace, no /proc walk of a sandbox), so nothing
    claims a terminal works or idles: "last input or output 14:02".
  - **Ending** (`POST /delegate/term-sessions/end {ids, evenIfWorking?}`,
    an act): without a ticket only sessions whose `origin` is this agent
    (any of its conversations — xbind keeps no stable conversation
    identity: handles renew after a day) end, all or nothing; any other is
    `403 needs-approval` and ends only under a ticket of the new request
    kind `end` that names exactly those ids, which the person approves on
    xbin's sheet with every session ticked and may narrow (`Request.Ticked`;
    the approve carries `end` and `knows: ["end"]`, never from a
    notification: the lock screen's rule refuses every kind but a tile
    call). Each id is judged at the gate as stopping a turn is (the tile
    readable, in scope, `TileAllows`), and another person's session, an
    ended one and one outside the conversation are the same 404. Working
    or waiting sessions end only with `evenIfWorking`; the answer names
    what was interrupted; a delegate's `DELETE /term/sessions/{id}` holds
    to the same rule now. The audit row names the sessions (`sessions`).
  - **Why a new route, not DELETE with a ticket**: one approval for
    several sessions, narrowable by the person, needs one call the ticket
    binds; DELETE stays for the agent's own (it never used it).
  - **The limit**: a start's dry run refuses at the limit (`refusalCode:
    "limit"`) before anything is put in front of the person, pointing at
    the listing and the end; the template tells the model to end its own
    finished tile agents and start again, and to ask about the person's
    only after that; the prompt says it in two sentences. An approved
    start that meets the limit fails with Try again, as before, and the
    conversation is told the same way forward.
  - **Not done**: the iOS app has no view of an `end` request yet — it
    shows it as one to decide on the web, as for any kind it doesn't know;
    a conversation's own last-line rule stays the template's (xbind can't
    tell conversations apart); `term.Manager.PerUserLimit` returns the
    constant and must follow the configurable limit when that lands.
- **D322 — The workspace agent's page keeps the turns a compaction
  summarised readable, dimmed; only the model works from the summary**
  (2026-12-13; the owner: with D317 a person's session is compacted every
  night, and the next morning the page showed two or three turns and no way
  back to what was asked and answered — "the conversation is their record;
  only the MODEL should work from the summary").
  - What the database holds: compaction never rewrites a row. Stage 1
    sets `masked=1` (the model is shown `maskStub`, built when the prompt
    is assembled); stage 2 sets `compacted=1` and writes the summary as a
    `summaries` row (`upto_seq`, `messages`, `at`, the text, merged with
    the one before) and `runs.summary`. So every message, tool results
    included, can be shown as said and returned; the view clips content at
    64 KiB as it always did. Rows compacted by transcript repair (a tool
    result answering no call) are flagged too and drawn nowhere (the fold
    shows a result only with its call). Nothing of a compacted turn is lost
    to the page.
  - The view: `GET /runs/{id}/view?…&compacted=1` — named after the row's
    flag and the page's existing `compacted` count. Pages hold every
    message but the system prompt, by the paging rules unchanged (the
    WHERE clause is the only difference), and `summaries` pairs each
    folding compaction step of the page with its summary row: written in
    the same transaction, so the same second (or the one before) and the
    same `messages` count — no new column, no change to the step's stored
    detail, an old database answers as it is. `0`/absent is today's view,
    pinned by a golden of every page of the existing fixture written by
    the code from before; any other value is 400. The summaries are under
    the view's guard: whoever may read the conversation (in workspace mode,
    the person). The whole view already held compacted messages; there
    `compacted=1` only adds `summaries`.
  - The model: `Session` option `compacted` — one predicate (`shownMsg`)
    replaces the fixed "not compacted" in every count and cut, the page
    reads carry the parameter, and the view says `keepCompacted` so the
    fold folds them, each block `summarised: true`. A compaction reaches an
    open page as its `step` event only (no `message` events for the rows it
    compacts; emitting hundreds would also change the stream for every
    other reader): with the option, a compaction step whose detail has
    `messages` makes the Session read the pages it holds again
    (`reread`, the path a reset takes, which keeps the rows and the
    reader's place) — the flags and the summary arrive without a reload.
    Rejected: an `upto` field on the step to flag rows locally (a stored
    format change for a saving of one read), and re-reading on every step.
  - The page: one class on the kit's row through the existing
    `ChatCtx.rowAttrs` (no kit change): inside it `--bx-text` is the muted
    colour and `--bx-muted` the subtle one — measured 6.7:1 and 5.2:1 on
    the dark panel, 8.4:1 and 5.8:1 on the light (test/ws-page.mjs) —
    bubbles and cards lose their fill; a button and a
    card that waits or works take back the page's own tokens (read on
    `.wsp` before the row redefines them). Rejected: opacity (it drops
    contrast below 4.5:1 and dims what still works). Controls that would
    answer the live conversation are inert by drawing the summarised row's
    blocks with `ended` set (the kit's own "no answers here", which shows
    no "view only" note); Copy, a tool row's fold, a card's Open stay.
  - Where cards sit (`compose`): summarised lines are held for what is
    decided — the card returns to its turn's end, dimmed with it, instead
    of `head` — and not for what waits (a pending request or plan, a brief
    before its start, a tile agent that asks): it is placed as if they
    were absent, so D318's rule holds — the tail, in full. The plan at work
    goes in place of its first call kept verbatim, else the tail (its "Go
    ahead" is never on a dimmed row); a finished plan in place of its first
    call wherever it is. A question in a summarised line nobody answered
    is `stale`: drawn as asked, its choices inert, not `live` (no quick
    replies, the composer doesn't take an answer) — its redirect or "can't"
    card says "Not answered before these turns were summarised.".
  - The line: compactedLine's sentence (D317) plus, where the step folded
    messages, "Your agent now works from a summary of the dimmed turns
    above." — the step sits by its time, after the newest message the
    compaction saw, so the turns just above it are the ones kept verbatim;
    "dimmed" says which. **Show the summary** folds the step's summary
    under the line as markdown (the kit's sanitising renderer), never as a
    message. A masking-only step keeps today's words.
  - Not changed: the template's own page and its native view (no option:
    it would take the same `compacted: true` on their Session, a dimmed row
    style in `chat-view.js`/`chat-cards.js`, and the step's fold in
    `rules.compactionWords`' line); the workspace agent's native view
    (`native/ws.js` makes its store without `summarised`): the vocabulary's
    `message`, `thinking` and `toolcard` have no dimmed or muted prop, so
    it would need one (a `past`/`tone` prop in a new revision, the app's
    drawing of it, and the summary as a fold on its `step`); `bx`,
    `thread_inspect` and the model's context.

- **D323 — The runtime tabs read a big workspace: counts first, the lists
  filtered, ordered and folded** (2026-12-13; the owner: "resources tab
  should have 'active sandboxes' chart, with count of currently running
  sandboxed, split on apps vs terminals vs sub-sandboxes […]; sandboxes tab
  similar and should have some nice aggregate counts, in big workspaces the
  listing itself isn't massively helpful. Runtime->components tab is quite
  messy today […] the uses column there really doesn't bring that much
  value. Instead expanding a component should show what uses it and what it
  uses; […] the failed state label should have same width as HEALTHY label;
  […] filters (eg by org etc) and sorting (eg by creation date, last change
  and so on); In resources tab the lower 'resources' […] table doesn't have
  sortable columns; Also the two tables in resources should be two tabs;
  vault page - should have search bar").
  - **Three classes, every kind in one** (`sbx.ClassOf`, `class` on each
    `GET /sandboxes` row): `backend` → apps (main's and every deployment's
    generations, a person's partition's instance); `terminal` and `agent`
    → terminals (the agent template's harness sessions are agent
    sessions); `tile` → sub-sandboxes (D120's tile sandboxes: a coding
    sandbox manager's boxes, and the previews served from them — a
    preview is no registry row of its own). A kind the release doesn't
    know counts as a sub-sandbox under a parent, else as an app's. Not
    counted, because the registry doesn't list them: xbind's confined tool
    runs (`internal/confine`: git, go, builds — seconds long, xbind's own),
    and a sandbox manager's boxes that live inside its backend (fakesbx's
    directories): they are that app's sandbox.
  - **xbind keeps the history.** The stats sampler (`runner/stats.go`)
    appends `{t, apps, terminals, sub}` at its cadence and retention (2 s,
    90 points), in memory, from `sbx.Registry.Counts()` — one pass over the
    registry's own table, no copy, no `/proc`, no filesystem — and, unlike
    the tiles' series, keeps doing so while nobody polls once it started,
    so the chart is the last minutes whenever it is opened. `cur` is
    counted at the request. `GET /runtime` carries it as `stats.active`,
    `GET /sandboxes` as `active`. One element draws it on both tabs
    (`tabs/active-chart.js`): stacked areas (the total is the height, the
    bands the kinds), the series s0–s2 always beside their words, the
    numbers at a time on hover or focus (arrow keys).
  - **Created and last change cost the scan nothing.** The scan already
    stats each tile's directory (the search check) and its `xbin.json`
    and `index.html`: the directory's check became a `statx` asking for the
    birth time (one syscall as before; `fstatat` on a kernel without it),
    the manifest's and index.html's stats give their modification times.
    `createdAt` is the directory's birth time — a restore or a copy makes
    a new one; absent where the filesystem keeps none. `changedAt` is the
    newest of the last save the watcher reported for the tile while this
    xbind runs (`Registry.NoteSaved`, from the batch it handles anyway) and
    those modification times; after a restart only the files' times
    remain. A real creation record (a first-seen stamp in the tile-names
    table) was not added: a format change for a sort key. `owner` joins
    the overview from the users store's map, always sent ("" the
    workspace's), so its presence tells the console this xbind sends it.
  - **Folded past 100 rows.** A hundred rows of 32 px are about a screen and
    a half on the reference 4K monitor and several on a laptop: past that
    the sandboxes listing opens as one heading per tile (per org when the
    tiles pass 100 too) with its counts, each opened by a button; an open
    group draws 200 rows before "show all". The components table draws 400
    rows before "show more". Filters, orders and tabs are the hash's
    (`#components/org=…&sort=-changed`, `#resources/tab=brokered`,
    `#sandboxes/cls=terminals`); the console remembers nothing per person
    (it never has) and has no `/` shortcut (it never had one).
  - **Compat:** additive fields only; the console reads their absence
    (no `active`: the chart says the xbind doesn't count them, the
    sandboxes tab counts its rows with no history; no `owner`: the path's
    category; no times: their sorts are left out; no `class`: the kind
    decides the same way). The scaffold copy is the workspace's:
    `bx builtin update scaffold:tiles/admin` brings it. `runtime.js` is
    split by view (`runtime-components.js`, `runtime-resources.js`), its
    list logic lit-free (`runtime-model.js`, `sbx-model.js`,
    `vault-model.js`, tested in `hack/admin-runtime.test.mjs` and
    `hack/admin-sandboxes.test.mjs`). The middle dot is gone from every
    view this touched (separate parts, or commas in prose).
  - **The day, not only the minute** (the coordinator's follow-up: "how
    many sandboxes has this workspace been running over the day, and of
    what kind"). The runner keeps a second series (`statslong.go`): the
    same counts once a minute from the moment xbind starts serving
    (`serve` starts it, the shutdown path stops it before the backends
    stop, so no point counts the shutdown), 1440 points in a fixed ring,
    in memory — the history starts at this xbind's start; persisting it
    across restarts was not asked for and would be a file per minute. Its
    clock is a ticker the tests replace. A day of points is ~50 KB of
    JSON, so the 2-second polls carry only its summary (`intervalSec`,
    `since`, `points`) and the points come with `?long=1`, which the
    console asks at most once a minute while a long range is drawn
    (`LongCache`), merging the count now as the last point. The chart's
    range control — 3 min, 1 h (the default where the series exists), 24 h
    — is the hash's (`range=`); with less history than the range it starts
    at the first point and says since when; beside the figures, the
    range's peak of the total (the latest time it was reached), the
    number limits are sized by.
  - Not done: the sandboxes listing's per-row sort (it orders the groups;
    the rows keep their nesting); a time series per org; history across
    xbind restarts.

- **D324 — The workspace agent's native view level with its page of
  v0.3.95** (2026-12-14; the owner: "iOS -> should have matching agent
  functionality", on hearing what the app lacked: summarised turns left out,
  no slash commands, no "opened" signal, the normal view on a slow start).
  This entry is the native view (`builtin-templates/agent/native/ws*.js`)
  and the vocabulary; the app's approval sheets, Dismiss and the Agent tab's
  commands are other changes of the same day.
  - **Summarised turns (D322) in the app.** The vocabulary had no quieter
    row, so the view made its store without `summarised`. Now rev 2 of
    `message`, `thinking`, `toolcard` and `card` carries `muted` (one bool:
    the smallest shape that says what the web's `wsp-sum` class says — the
    row as a whole, not a tone of each part). The app draws it with tokens
    only: the text colour becomes the muted one and muted the subtle one
    (`Quiet`, an environment value `xbinMuted` the text, markdown and step
    views read inside a muted card or tool card), a bubble and a card lose
    their fill and keep their edge, statuses and buttons stay. Measured:
    subtle on the canvas 4.76:1 (Day) and 6.25:1 (Night), on the panels
    held by VocabularyTests as before; the reference renderer's test
    measures every muted text ≥ 4.5:1 in both themes. Rejected: opacity (it
    drops below 4.5:1, as D322 found on the web), a `tone` on each node (a
    muted message is not a tone of its text), muting `request` and `session`
    (the app draws them from xbind; a decided one in a summarised turn stays
    at full emphasis — the one visible difference from the web), `question`
    and `plan` (a question in a summarised turn becomes a muted `card`: its
    answer, or its choices as words and "Not answered before these turns
    were summarised.", nothing to tap; a finished plan keeps its node).
    The compaction's line is a `step` with the web's two sentences and,
    under it, a `toolcard` "Show the summary" holding the summary as
    markdown — the vocabulary's own fold, no new primitive.
  - **Live marks (D313) in the app.** `LiveMark` (`work`, `agent`, `needs`)
    and `.liveMark(_:)` in XbinRenderer: a 2-point line that keeps moving
    along the top edge (the accent; the agents' colour), still at 60 %
    under Reduce Motion and under the UI tests (a looping animation keeps
    XCUITest waiting, as the tile strip's did); a 2-point warning rule down
    the leading edge, the warning's tint behind — and as the fill of a view
    that paints its own (`xbinLiveMark` in the environment: the renderer's
    cards). Hidden from VoiceOver: the words say the state. A tile asks for
    it with `live` on `card` and `toolcard`; the view puts it where the
    page's `liveOf` does. The app's own cards wear it by one line each
    (a request that waits, a tile agent working or waiting, the docked
    request, Home's agent row while something waits). `AgentCardFrame`
    pads itself 4 points above and below and paints the surface inside, so
    on those cards the line sits 4 points above the card and the `needs`
    tint shows as a band above and below it (seen on the simulator) — a
    follow-up for their owner: the mark inside the padding, or the frame
    reading `xbinLiveMark` for its fill.
  - **The bar's tile agents, Show in conversation.** A toolbar button
    ("1 needs you, 2 working": the strip's words, now `ws/words.js`
    `agentsSaid` for both — words without a glyph: a bar draws a button
    with an icon as the icon alone) and a sheet of cards, each with its
    mark. Show in conversation reads
    earlier pages until the card's line is held (as the page), moves the
    window to it and `scrollTo`s the card's key — the session or card node
    is keyed `agent-<id>` for that.
  - **Slash commands (D316).** The page's offer and handlers
    (`ws/commands.js`) with the kit's rules, through the composer's `slash`;
    what a command came to is a notice at the conversation's end, and the
    conversation goes there — the page draws /help by its composer; a reader
    scrolled up in the app saw nothing (the UI test caught it).
  - **The "opened" signal (D317).** The app keeps the runtime while the
    agent's container is closed and sets its visibility; each hidden →
    visible sends `PUT /ws/prefs {lastSession}` (`store.opened()`), once an
    opening — the first is the boot's pick. Not the `xbin:agent-context`
    message: it is sent only on some openings.
  - **Starting (D319).** On a sealed path `native.js` draws
    `native/ws-start.js` and asks `pageMode({patient: true})` in the
    background (a top-level await on it would also stall the node runner's
    virtual clock; the normal path keeps its blocking import, so a module
    that fails still falls back to the web page). The starting screen and
    the view draw through one `shell()`, so the composer keeps its key
    (`…main.7.1`) and the take-over is one patch, not a mount: the app
    keeps the same node and text view, the keyboard up (the node test
    checks the patch and the key; not seen on a device). Its words are the
    page's (`ws/loading-words.js`, split out of `ws/loading.js`).
  - Found on the way: a tile agent the agent ended (D321) read "finished"
    in the app, whose `session` card comes from xbind's directory; the view
    draws its own card for one ("ended by your agent at 14:02", Open).
  - Not done: the decided `request` and `session` of a summarised turn are
    not muted; `AgentCardFrame` paints over the `needs` tint; the agent
    pane's "Needs you" menu item can't wear a mark (a menu item), so Home's
    row does.
  - **Follow-up, the same day: the app's own cards quiet too.** `muted` on
    `request` (rev 3) and `session` (rev 2) — a hint of presentation like
    `docked`, not a description of the request: the app still reads what
    the card says from xbind. The view sets it where it sets `muted` on its
    own cards (a host block placed in a summarised turn) and only when the
    app has that revision; the app's AgentRequestCard and AgentSessionCard
    draw as the renderer's cards do (no fill, the edge kept, words in
    `Quiet`'s colours, now public; status colours and buttons as ever) and
    never while the card waits — the docked forms carry no `muted` at all.
    The reference renderer's placeholders take it too and its D324 test
    measures them; fixture workspace-agent-summarised places both. The
    "rejected: muting request and session" above is withdrawn: the reason
    (the app draws them from xbind) holds for what they say, not for how
    loud they are. And the frame's mark (3827841da, looked at on the
    simulator): the tint is the card's fill and no band shows, but the
    plate's edge was drawn over the rule and the moving line (a grey point
    down the rule's outside, the line read as one point under a grey
    edge); the edge is drawn first now, as on the renderer's cards.
    Verified on the Mac (Xcode 27.2, iOS 27.2) against an isolated e2e
    xbind with the workspace agent: XbinWorkspaceAgentParityTests test03
    (a summarised turn holding an allowed note change and a finished tile
    agent: both cards quiet, light and dark) on an iPhone 18 Pro, a closed
    iPhone Duo and an iPad Pro 11-inch; the whole XbinUITests bundle on
    the iPhone, the Duo's and the iPad's workspace-agent classes — the
    batch's tests fixed for the small screen and the iPad's column on the
    way (a sheet's minimized bar, lazy rows, drags beside the transcript).

- **D325 — The app approves an end of the person's sessions as the web's
  sheet does, and a failed plan's card has Dismiss** (2026-12-14; the
  owner, told the app "does not show Dismiss" and "cannot approve a request
  to end sessions (it says to decide it on the web)": "iOS -> should have
  matching agent functionality"). D321's and D318's "not done" for the app.
  - **The end (kind `end`) is its own kind** in XbinCore
    (`DelegateRequest.Kind.end`; an older app reads it `unknown` and says
    to decide it on the web, as before — that rule stays for kinds still
    unknown). `EndWords` (DelegationEndWords.swift) ports
    web/agent-end-words.js — the rows, the title, the heading, "End N
    sessions", the sheet's words — and how bx-agent-approve.js sends it:
    `{grant: "once", knows: ["end"], end: [the ids still ticked]}`, in the
    request's order, never an id it doesn't name, and no body at all with
    none ticked (Allow is unarmed then and the sheet says the web's "Tick at
    least one session, or deny the request."). The sheet draws one line per
    session of xbind's preview, every one ticked; each tick re-arms Allow
    (the web's toggle does) — re-ticking is not itself held (the web's
    checkboxes aren't WidenGuard's either). The words and bodies are held
    by vectors (end-words.json, `--end-words`: every state of the ticks,
    all, the first unticked, only the last, none), and the end requests are
    checked by the same per-request checks as the words' corpus (needTitle,
    the card, Needs you's rows, the generic approve body) — in a file of
    their own because delegation-words.json is at the repository's 1 MiB
    cap (hack/check-large-files.sh), and an exception there was not worth it.
  - **Away from the sheet, nothing allows an end**: a row of Needs you
    denies it and opens the sheet (RowWords: in `decides`, not in
    `rowKinds`); a notification is Review… and Deny only — `eligible`
    takes a tile call alone, `verify` refuses Allow once for anything but
    one — and its text is xbind's sentence with the count, only that
    sentence (`AgentNotice.endWords`): the payload has no count field, and
    anything else in its place gives way to the same words without one.
    `AgentNoticeTests.anEndIsNeverAllowedAwayFromTheSheet` walks every
    setting, offer and device. xbind's `409 {review: true}` (an approve
    that needs a sheet) is now read as xbind's words, not "no longer
    waits".
  - **What came of it, and Dismiss, are the agent's record**, not xbind's:
    the backend keeps an end's `result` ("1 ended, 1 not" — what the web
    page's card shows; the per-session words go to the model and the
    conversation's update) and a plan's `dismissedMs`; Dismiss is the
    backend's `POST /ws/sessions/{id}/requests/{rid}/dismiss`. The view
    names a card by xbind's id alone (the vocabulary's rule for `request`),
    so the app finds the row by that id (`ref`) in `GET
    /ws/sessions/{id}/cards`, read with the device's session like its
    other holder calls: first the conversation whose current handle is the
    one xbind recorded on the request (`session`; a session owns one handle,
    made again after a day unused), then the open ones, then the archived,
    at most 24 reads, each conversation's cards indexed at once, a miss not
    looked for again until a fresh read (AgentPageCards.swift,
    `WorkspaceAgentModel.pageCard`). Rejected: new props on `request` (the
    renderer and the view are another workstream's, and a tile naming the
    backend's row would be a vocabulary change for a card xbind's id
    already names); asking the view which conversation is in front (the
    bridge is view → app only).
  - **The plan's card** (the app's AgentRequestCard over xbind's change
    set) now lists each line's outcome in the page card's words
    (`PageWords`, a port of ws/words.js planLines and requestCard's
    Dismiss, held by vectors), from xbind's items mapped as the backend
    maps them (ws_tools_plan.go wsPlanLines). With a line failed, stale or
    skipped: the red rule (tone bad), the paragraph and Dismiss beside
    Results; dismissed: the quiet record, "Dismissed" and the time, the
    lines still there. A fully applied plan keeps the chrome card's check.
    Dismiss is offered only where the row was found (it needs its ids); a
    failure to dismiss is said under the card in the backend's words.
  - **Item 3's checks**: a tile agent the workspace agent ended — xbind's
    directory says only "ended" (endedBy exit), so the app's session card
    said "finished"; it now takes "ended by your agent at 14:02" from the
    agent's record (`agents[].endedBy/endedMs`, looked up once when the row
    says ended). A start refused for the session limit (D320) after it was
    approved is a failed request with xbind's words and Try again — the
    app shows the words whole on the card, the sheet and the Needs you row
    and retries as the web does (`POST …/retry`, the sheet's body); xbind
    passes `cause: "limit"` to the agent only. D315's longer start-failure
    words are drawn unclipped in the same three places. Nothing changed for
    either.
  - Not done: the web's "Waiting: <line>" rows for a decided plan's waiting
    lines in Needs you (D243, older than v0.3.94); D322's summarised turns,
    D316's commands and D319's loading fallback are the native view's and
    the Agent tab's (other workstreams).
  - Verified (2026-12-14): `make swift-test` (XbinCore 430), `make
    swift-stubcheck`, uitest-stubcheck, `make app-check`, `make
    native-check`, `make js-test`, `make js-check`; on the Mac mini
    (iPhone 18 Pro, iOS 27.2, Xcode 27.2) against an isolated e2e xbind
    with the workspace agent: XbinWorkspaceAgentEndTests and every existing
    approval suite (XbinWorkspaceAgentTests, …RowsTests, …DockTests,
    …NotifyTests, …PlanTests, …FollowupsTests, six of …StatesTests) — 37
    run, 0 failed, 2 skipped by design (the push relay's, the iPad's);
    States test01/test07 on an iPhone Duo: passed. Not run: a real device,
    the push relay's Allow once path (XBIN_E2E_PUSH), an iPad.

- **D326 — The iOS app's Agent tab runs xbin's own slash commands by the
  web's rules, a port held to the web's output** (2026-12-14; the owner,
  told the app "has no slash commands in its Agent tab": "iOS -> should
  have matching agent functionality").
  - **One table, two languages, one output.** The table, the parse, the
    clash rule (`over`), the menu, `pickName`, `/help` and the words stay
    `web/chat/commands.js`'s; the Agent tab's offer and handlers
    `web/agent-commands.js`'s. XbinAgent ports both — `Commands.swift`
    (`XbinCommands`: table, `Say`, `menu`, `parse` = commandOf, `runner`,
    `typed`, `slashMenu` = the composer's 12-row menu, `pick`, `help`,
    `helpText`, and `step`, the composer's `_command`) and
    `AgentTabCommands.swift` (`offer` = xbinOffer, `picker` = pickerOf,
    `decide` = runXbin's choices as an `Outcome` the screen carries out).
    `native/tools/agent-parity.mjs` writes two new sections of
    js-parity.json from the web's own modules: `commands` (17 offer×agent
    pairs over 60 drafts — every "not a command" case of
    hack/chat-commands.test.mjs, Unicode blanks, U+2028, 80/81-unit and
    emoji arguments —, runners, menus, the typed line, the menu while
    typing, picks, help rows and text, the words) and `agentTab`
    (xbinOffer and runXbin over stand-ins of `<bx-agent>` in eleven states:
    what is said in which tone, which picker opens, the confirmation's
    words, what is set, the `bx-new-agent` event, Stop). The generator loads
    agent-commands.js with a `/vendor/` resolver and a stand-in for its
    lit-using queue module. `CommandsParityTests` and `AgentTabParityTests`
    hold the Swift side to every case; `hack/agent-parity.test.mjs` (make
    js-test) fails when the committed file is not what the generator writes
    today, so a change to the web's table can't land without the fixture
    (and the port) following. The existing `SlashCompletion` and its
    fixture section are unchanged.
  - **The app's own parts, not the renderer's.** The renderer's
    `ComposerView` (another package's) draws a 6-row prefix menu with no
    tag and no disabled rows; the Agent screen now passes it no `slash`
    and draws its own menu over the composer (App/Agent/AgentCommands.swift):
    the kit's 12-row match, xbin's rows with a square "xbin" tag (the app's
    tag idiom, accent), a row that can't run now with "Not now: why"; a tap
    puts `/name ` in the box (the web's Enter on a row) and Send runs it;
    once a whole command is typed the line under says what Send will do.
    `/help` is a sheet (the list can be long: Claude Code advertises dozens;
    the screen's sheets are its idiom for a list over the transcript);
    `/model`, `/mode`, `/effort` open a picker sheet — SwiftUI can't open the
    toolbar's Menu by code — whose rows are the session's own picker values;
    a name that picks no one choice opens it with the words as its header.
    What a command came to is a line over the box with the tone's glyph,
    announced to VoiceOver (`AccessibilityNotification.Announcement`), until
    the person types again (only a real change of the text clears it: the
    text view echoing the emptied box doesn't).
  - **/clear in this one's place.** The web's window starts the new tab and
    closes the old one, ending its session. The app ends the old session
    first, then starts the same agent as its launcher does, on the same kind
    of sandbox (the old session's `vm`), with the old session's model and
    mode when the mode asks (never a bypass mode: D229's rule for defaults)
    — the app keeps no agent preferences of its own (D229's store isn't
    read by the app). Ending first is so a person at their limit can start
    over (D320); the old session still counts until xbind has let it go
    (its sandbox comes down after the DELETE answers), so a start refused
    with `refusal: "limit"` waits — up to 6 s, polling the session list —
    for the old one to leave, then goes once more (measured on the e2e
    xbind: the start right after the DELETE was admitted; the wait is for a
    slower teardown). The screen attaches the new session and tells the
    window (`restarted`) and the sessions screen's tab (`SessionTabLink.
    shows`, which a sign-in restart now does too: the tab used to keep the
    old id and the directory then added a second tab). A start that fails
    leaves the old transcript, ended, and says why. A new session whose
    coding agent dies starting (D315) takes /clear's "Starting a new …
    session" line with it when it is seen ended — the line is bound to the
    session it announced (XbinAgent `AgentTabCommands.Said`) — so the ended
    line with xbind's why is the news, not an ok line above it (the follow-
    up of 2026-12-14; the web has no such line to drop: its old tab
    closes); a refused start's words are bound to none and stay.
  - **Stop takes back what waits first** (D197's rule, the web's
    agent-queue.js `stop`): the app's Stop only cancelled, so held messages
    went in behind the person's back after a Stop; Stop and `/stop` now
    `DELETE …/queue` (XbinAgent `AgentSessionFeed.unqueueAll`) and put the
    texts before what is typed (the single × now does the same, as the web).
  - **D315, D320, D321 in the app.** `AgentAPIError` keeps `refusal` and
    `cap`. The launcher's and the sessions launcher's refusal (a limit's
    words) and the screen's error are wrapped whole and selectable; once the
    session ended, the error moves into the ended line — shown once, the
    error, else the session's last status detail (the web's `_error ||
    _statusDetail()`). The terminal, refused on a new session's handshake
    (400, unreadable to a WebSocket), asks `GET /api/xbin/limits/sessions/
    mine?tile=` (XbinTerm `SessionLimitWords`, the web's sesslimits-kit
    `refusalPath`/`refusalOf`) and says "Not started: <words>" in a banner
    that wraps, where it said "Refused (400)". A session ended under the
    screen — by the person elsewhere or by their workspace agent's end
    (D321) — answers the feed with a 404 or a final status; the screen kept
    its composer enabled on a 404 (`AgentRows.apply` was never told the
    feed ended): it is now in its ended state either way. xbind records no
    "who ended it" (`term.Manager.Kill`, the `term` close event and the
    exit status say nothing of the delegate), so the ended line is the
    plain one.
  - **The fake's failed start.** acptest's `Main` fails its next start once
    when `$HOME/.fakeacp/start-dies` exists — after `FailStartAfter` (10 s,
    so a message sent meanwhile meets xbind's sentence) it writes the
    file's line and exits 1 before `initialize` — so a UI test makes a real
    D315 failure through a session's `run:` without touching the host. Not
    named after "fail": the fake's scripts match words anywhere in a prompt
    ("fail" signs it out).
  - Found: xbind's D315 sentence is the answer of a message sent while the
    start is judged (`…/queue`, `…/prompt` wait for it); a start that fails
    with nobody sending leaves only the session's last status, whose detail
    is the driver's own ("initialize: io: read/write on closed pipe") — on
    the web's tab and in the app alike. Putting the sentence in that final
    status is xbind's (internal/term/agent.go's start goroutine), not done
    here.
  - Not done: the app's launcher doesn't start a session with the person's
    saved picks (D229, `GET /agent/prefs`) and a pick made in the app isn't
    remembered; the app asks no home question (D255); a hardware keyboard's
    arrows and Enter don't walk the menu; the workspace agent's native view
    (`native/ws-chat.js`) still has no commands (another's part). Open: the
    UI tests log SwiftUI's runtime issue "Modifying state during view
    update" in the command flows (the menu shown, /help, /clear) and once
    in test05AgentSession right after the terminal test; seven plain sends
    on this build and the base commit's test05 logged none, the issue's
    stack is unsymbolicated, and no test fails — not attributed yet.
  - **Follow-up, the same day.** *A start that fails with nobody sending*
    now says xbind's sentence too: the session's last status carries it as
    `why` (D329), XbinAgent's status digest keeps it as the web's fold does
    (held to it by js-parity.json's `statuses`, from the web's own Fold),
    and the ended line says it once — the sentence, or an error that
    already quotes it, else the error, else the detail
    (`AgentSessionState.endedWhy`); test04 makes the failure both ways.
    *The runtime issue* was every test that ends its session while the
    screen shows it with the keyboard up: since the 404 puts the screen in
    its ended state, the composer is disabled, and the renderer's
    XbinTextArea set `isEditable = false` on its first responder inside
    `updateUIView` — UIKit resigns it at once and SwiftUI's focus records
    that mid-update. A control turned off with the keyboard now lets go of
    it on the next turn and is turned off then (TextInput.swift). The same
    tests: 5 warnings before, 0 after. The xcresult's stack for it is zero
    addresses, so the attribution is by timing and by the count alone.

- **D327 — When the workspace agent summarises a conversation that has
  rested is a choice in Preferences** (2026-12-14; the owner: "idle
  compaction - must be in preferences", told that D317's six hours had no
  control on the page and could be changed only through the backend's
  `/ws/prefs`).
  - **The control.** One choice, *Summarise a conversation after it has
    rested*, in the dock's Preferences (`web/bx-agent-panels.js`) and the
    app's (`AgentPanels.swift`): 1 hour, 6 hours (default), 1 day, 1 week,
    Never — stored `"1h"`, `"6h"`, `"1d"`, `"7d"`, `"off"` — and one line
    under it: the older turns are folded into a summary the agent works
    from, they stay readable on the page, dimmed, and it happens when the
    person next opens or messages the conversation. A value the API set
    that is none of the choices is one more option, in its place by length
    ("90 minutes — set through the API"), kept until another is picked; one
    of the same length as a choice is that choice ("24h": 1 day). The words
    and rules are `web/agent-prefs.js` (`IDLE`, `idleChoice`, `idlePatch`),
    ported to XbinCore's `AgentIdleWords` and held to it by vectors
    (`native/tools/idle-words.mjs`). Not armed: it gives the agent nothing.
  - **One truth: xbind's agent preferences.** `idleCompact`, top-level in
    `internal/agentprefs` beside `harnesses` and `agentSessions`: checked
    by a port of the engine's `parseIdleAfter` (the two packages' tests
    hold one table), kept as written (lower case; `"never"` and `"0"` as
    `"off"`), anything else refused naming the choices; absent is six
    hours. `GET`/`PUT /agent/prefs` stay PersonOnly, and the delegation
    table keeps them `dNo`/`dNever`: only the person sets it (tested
    through every credential the agent has).
  - **How the backend learns it.** `GET /delegate/state` — which the
    backend reads before every model call (a second's cache, ws_off.go)
    and which carries the person's other switches it obeys (the pause, the
    web, MCP) — carries `idleCompact` when set. The backend keeps what each
    read said (`wsLearnState`) and asks for a read at most a second old
    when it judges a session's rest (`wsIdleOfXbin`): the page's open,
    before a turn from rest, when a run's actor goes quiet — moments a
    model call follows anyway, so the cost is at most one state read a
    second. Rejected: giving the agent `GET /agent/prefs` (it would read the
    start rules too); a delegate route of its own (a surface for one
    string); a holder notice (it wakes a stopped backend for nothing and
    reconciles only open requests; the next use reads the state anyway);
    polling.
  - **Precedence.** xbind's when set; else the backend's own `/ws/prefs`
    `idleCompact` (v0.3.95's only way: a value set there goes on holding);
    else the config's `idleCompactAfter` (unset in workspace mode); else
    six hours. **The two agree**: once xbind says a value, `/ws/prefs`
    takes it, marked `idleCompactFrom: "xbin"` — so a downgraded backend,
    which reads only `/ws/prefs`, holds the person's pick, and a preference
    taken back (`null`) takes the copy back (a value set through the API,
    unmarked, stays). A `PUT /ws/prefs {idleCompact}` that would say
    otherwise than xbind is 409 `set-in-xbin` rather than a value accepted
    and never used. xbind not answering: what it last said holds.
    `GET /ws/state` says what the backend follows, `idleCompact: {after,
    afterMs, from}` (`xbin`, `agent`, `config`, `default`).
  - **The engine's rule (D317) is unchanged** — lazily at the next open or
    message, the floors, the skips; only where the number comes from. An
    `alwaysOn` process's idle timer keeps the mark it was armed with until
    it fires and judges again; a workspace agent stops after three idle
    minutes, so its next use decides.
  - **Not done.** Preferences read xbind alone, so a value set through
    `/ws/prefs` before shows as "6 hours (default)" until the person picks
    a choice (rare: there was no control) — the backend follows it, and
    `/ws/state` says so. No `bx` command: agent preferences have none, and
    the route refuses a terminal's token. The normal template instance
    keeps its ⚙ Config field; its label and help read like the preference
    now ("Summarise after it has rested"; nothing of dimmed turns — the
    template's own page doesn't keep them, D322).
  - **Compat.** An upgraded workspace with nothing set behaves as v0.3.95
    (six hours, or its `/ws/prefs` value). An older xbind reads the file and
    ignores the field, and drops it at its next write — the backend's
    agreed copy then holds it until the person picks again; the store now
    keeps the top-level keys a newer xbind wrote across its own writes. The
    web sheet ships with xbind; the app (no back-compat effort for a new app
    on an old xbind, 2026-11-21) shows the control everywhere, and an older
    xbind refuses the pick ("unknown key"), said as "That couldn't be
    saved."

- **D328 — The welcome tile shows one thing at a time: the showcase alone
  and stopped on a first visit, played at the person's pace, then the
  working parts; the mental model is a drawing in a note; a note has a real
  way back (2026-12-14; amends D278; docs/design.md §The rules,
  docs/getting-started.md, workspace-template/apps/welcome/).** The owner:
  "Welcome tile -> the showcase video and the working parts section
  shouldn't appear both at the same time. On first visit just show
  centered welcome showcase. Start with it stopped, with a clear 'start N
  second showcase'. In the showcase after each step have a 'next' (pulsing
  maybe?) button for the user to click - that lets the user progress
  through the demo at their own pace. Also make sure the 'CLICK' popups
  next to the mouse don't cover important things like the typed text";
  then "'the mental model' always shows below navigable 'the working
  parts', that's also confusing; The mental model should be some nicer
  infographic in a submenu, maybe next to 'Workspace Agent' also under
  'Start Here'; Also in the working parts the 'all notes' link to go back
  is very small and hard to see". His earlier words still hold: slowed by
  pauses and pointer travel, never slow motion (PACE stays 2); the scenes
  are not redesigned.
  - **Two views, one shown (page.js).** The showcase — the tour, its
    caption and controls, a heading — alone, centred both ways in the
    tile (a flex column, `margin: auto`, the stage as large as lets
    everything show: `min(100%, 1040px, max(560px, (100vh − 300px) ×
    1.6))`); or the working parts — the board in a bar with "Watch the
    showcase again, N seconds", the phone's way to the app under it. A
    plain replacement with the panel's fade (0 under reduced motion).
    Neither view shows until the page knows which (one request), so a
    returning person never sees the showcase flash.
  - **The record.** D278 said "a sandboxed tile has no storage": it has no
    browser storage, but every tile has its per-(person × tile) prefs
    bucket (`/api/xbin/prefs/<key>` through `xbin.fetch`, protocol/
    workspace.md), the same on every device. Key `tour`, `{"done":
    "ended" | "skipped", "at"}`; written when the last scene has played
    (or its still shows) and on Skip, never downgrading "ended" to
    "skipped". Read as the whole bucket (`GET /prefs`), because one key's
    GET answers a first visit with a 404 that the browser logs as an
    error. No record (or no answer within 2.5 s): the showcase. A link to
    a note opens the working parts whatever the record says. Steps seen
    stay per load (the markers' "seen"); a person who leaves mid-way
    gets the showcase again, stopped.
  - **Stopped, and N.** No autoplay, no IntersectionObserver start: the
    stage shows scene 1's first frame (the empty screen, no pointer) and
    the caption says what is coming, under one primary button, "Start the
    N-second showcase". N is the motion's own length: `sceneLengths` runs
    every scene against a `t` that only adds up its times by the
    player's own rules (a wait and the pointer's travel × the pace, a tick
    as composed, a click 220 ms, a hold 560 ms) and draws nothing; their
    sum at the current pace, rounded to the second, is N — 150 s in the
    desktop's drawing (84.6 s as composed), 152 s in the phone's — and it
    is measured again when the pace or the drawing changes. The harness
    holds the measured play to it (within a second over the twelve
    scenes). Under reduced motion the same button reads "Start the
    showcase, 12 steps" and starts the stills.
  - **The person sets the pace.** Each scene plays by itself and stops on
    its last frame (`_ends`); the button — the same element, in the same
    place under the caption, as wide as its longest words — is quiet
    and `aria-disabled` while a scene plays (not `disabled`: a disabled
    button drops the keyboard's focus, and Enter would then do nothing
    after the scene), and while it waits it is the accent's primary
    "Next", its edge breathing (a 3 px ring of the accent at 45 %, 1.8 s a
    cycle, `box-shadow` only, so nothing moves; with the focus ring it
    breathes outside it). Not before the start (the one primary is clear
    enough on a still page) and never under reduced motion. Next plays
    the next scene from the frame on the stage. After the last scene the
    button is "See the working parts", with Replay and "Open my workspace
    agent" (now a secondary button: one primary per view) under it — in
    one box shared with "Skip to the working parts", the larger of the
    two, so nothing moves when it changes. → and Space (off a button) go
    on as Next does; ←, Home, End and the step markers play a scene from
    its start — the markers stay as the quiet "where am I", and they are
    the way back. Pause is gone: a scene lasts 7–21 s at the tour's pace,
    every scene waits at its end, and Back replays one. A playing scene
    still holds while the tile, the tab or the screen is out of sight.
  - **The pointer's word (`_tag`, `Stage.tagSpot`).** Placed per click from
    the geometry: below-right of the pointer first, then below-left, above
    right, above left, right, left — each pushed along its own direction
    past what it would cover, never more than 120 px from the pointer or
    out of the stage, the nearest clear one winning (12 px a rank of
    preference). Hard boxes, kept clear by 2 px: the part pressed, every
    message box and field that shows (typed text and caret), the message
    box as it will be once the scene's words are typed (measured in place
    before anything paints), and the pointer itself. Soft boxes — what the
    click makes appear: the dock as it opens, the menu or sheet a press
    opens (laid out unseen and placed as the stage places it), the band a
    sent message lands in, the Configure pane, "Connected", a tile that
    opens on the canvas, a phone's drawer and tile area — may be grazed at
    their edges; where nothing near the pointer is clear of both, the
    hard ones decide and the scene takes the word away as what it covers
    appears (`untagOver`: a review's results, a phone's window, a message
    that lands under it). The right-click "away" rule and its top-edge
    special case are gone into this. The harness (`welcomeClicks`) checks
    every click of every scene at six widths: no word over typed text,
    caret or control; the smallest gap 3 px.
  - **The mental model, drawn (`model.js`).** The page's "the mental
    model" section (a table under the board, on every view) is now a
    note, `#model`, featured beside the workspace agent in one "start
    here" plate; `#model-h`, the old heading's anchor, redirects to it. Its
    intro is one still diagram in HTML and CSS (not one SVG, so it
    restacks instead of shrinking): you ↔ workspace agent ("ask for an
    outcome", "approve its plan" in the accent: the one action), its brief
    down into the workspace; in the workspace the `shell/` bar (screens
    as tabs), a dashed scope (`apps/`), a tile opened up — page
    `index.html`, backend "Go, Node or Python, live", data `kv sqlite files
    bus cron`, `>_` "coding agent, acting as the tile" — and a second tile
    using it through a binding ("an API you granted"). Under it a line per
    part (you, workspace agent, workspace, shell/, scope, tile, backend,
    data, >_, binding) and "What that adds up to", which is also the
    figure's text for a screen reader (the drawing is `aria-hidden`).
    Kept from the old text: every idea — the directory tree served live,
    the page being a file in it, a tile's own git repo, path as identity
    (move renames, copy forks), the backend rebuilt and swapped on save
    and live reload a tile can pause, the scope owning its resources and
    trust boundary, the shell as an editable component, `>_` acting as
    the tile never as you with admin work in the browser or host-side
    `bx`, the agent asking before it changes anything, and "no deploy step,
    no build step". Dropped: the separate `scope`/`workspace` table
    layout, and "(a component, in the docs)" kept only in the key.
  - **The way back from a note.** The 12 px "all notes" link becomes a
    button at the top left of the bar — "Back to the working parts" with
    the back arrow, the control's height, first in the keyboard's order
    (a note opened from the board puts the focus on it; back on the board
    the note that was open has it) — with the note's place beside it as a
    breadcrumb (the topic a link). Escape climbs a level. The bar is
    sticky on a desk; on a phone (≤ 520 px) it scrolls with the note
    (two rows sticky took a fifth of a small screen), and leaves out the
    topic's crumb, which its heading repeats, and the showcase's button,
    which the board keeps.
  - **Harness.** `welcome` reads the tour's state from the page
    (`data-mode`, `data-at`, `data-held`, `body[data-view]`) and waits on
    it; a first visit clears the record. New: `welcomeClicks`,
    `welcomeNotes` (needs.js), sharing `welcome-lib.js`.
  - **The iOS UI tests** wait for "the mental model" as the page's heading
    (XbinE2ETests test02WebTile, XbinScreensTests, XbinDuoBarTests): it is
    no longer on the page outside its note; "Welcome to your workspace" is
    the heading of both views.
  - Not done: a persistent "seen steps" record; resuming a showcase left
    mid-way; the other browsers and the iOS app's web view (not run here).

- **D329 — What a real model showed of v0.3.95's agent mechanics, and what
  was changed for it** (2026-12-14; the owner: "Test all new harness
  mechanics with real model"). Two runs on deepseek/deepseek-v4.1-flash
  through the LLM connector of a throwaway isolated xbind (encrypted
  homes, OpenCode and Codex as tile agents), driven by
  `hack/wsagent-real-run.sh --more` (`hack/ui-harness/passes/
  journeyrealmore.js`; the scenario list says what each checks). Findings
  and keep folder: ~/buxon-keep/2026-12-14/real/.
  - **What held** (first run): the journey hands-off (0 permission
    answers, 0 dead ends, `home.create … encrypted=true` before OpenCode's
    first start, no start error); Codex through the connector (Responses
    translated, full access, nothing asked); the agent ends its own tile
    agents once it has reported (it did so unasked in every journey) and
    files one `end` request for the person's sessions, approved with one
    unticked; a start at the limit with another conversation's finished
    tile agent holding the slot (refusal, `sessions`, `session_end`, start
    again, nothing asked); compaction after a rest (opened, and written to
    unopened) with summaries the agent answered from correctly; the page's
    dimmed turns; slash commands with OpenCode and Codex; Dismiss.
  - **A start that fails says why, to whoever opened it.** OpenCode with a
    person's broken `~/.config/opencode/opencode.json` exits before
    `initialize`; its first line names the error and the file, and the
    400-byte tail cut it off. `logTail` quotes the first line the agent
    wrote, then its last lines, "…" between, within 600 bytes (a home's
    path is about a hundred bytes of that first line); plainLine on each.
    The tile's Agent tab, which sends no prompt, read "exited · the agent
    process ended": the session's last status now carries `why` (logged
    once its process was waited for, before it leaves the directory;
    never for any other end), the page state keeps it, and the ended
    state draws it whole and selectable; the status line lost its
    middots. The workspace agent's update doubled xbind's words ("approved
    by your person, but the tile agent didn't start: approved by the
    person, but …", plus "the session started but its first prompt
    couldn't be handed over … the agent did not start: … (closed pipe)"):
    said once now, xbind's start-failure sentence alone, and the model is
    told to read what the coding agent wrote, tell its person exactly that
    without guessing whose fault it is (it had called the person's own
    file "an admin or xbin matter"), and that it can be tried again from
    the card once fixed. The template's HTTP client also dropped xbind's
    `retry` and `cause` (fb1997d0f): the retry wording and the limit's way
    forward for an approved start never reached the model.
  - **A plan's start meets the limit before it is proposed.** Only a
    single start's dry run judged the session limit; a plan's start line
    met it at Apply, after the review, and a second plan was reviewed.
    `POST /delegate/plans` now judges each `agent.start` line with the
    sessions the start lines before it would open
    (`term.Manager.SessionRefusalAfter`): the dry run answers
    `refusalCode: "limit"` with the words, a proposal is refused 409
    `{refusal: "limit", lines}`, and a line that meets the limit at Apply
    anyway carries `cause: "limit"`, which the update turns into D321's
    way forward. Rejected: marking such a line blocked on the review
    (a person may free a slot before Apply — but then the agent would
    still propose a plan its person can't apply as it stands).
  - **Words** (each where a real model read the old ones otherwise; no
    rule changed): the limit's way forward for the person's own sessions
    — "file one session_end naming the ones you would end — they untick
    the ones they keep; don't ask which first" (it asked which terminal
    with four choices); `session_end` — the person's own sessions are
    theirs to keep unless they asked or a start needs the slot (asked to
    "tidy up", it asked to end three of the person's idle sessions);
    `sessions` — a terminal is described only by name, tile and last I/O
    (it called one "the empty scratch terminal"); the summarizer — the
    newest messages stay verbatim after its summary, so nothing is
    "unanswered" only because its answer is there, and each of the
    person's decisions on a request is kept item by item (one summary
    called an answered question open; another merged an unticked session
    into "both closed").
  - **A request that waits keeps the tail** when the turn that filed it
    was summarised: placed by time as if summarised lines were absent
    (D322), it was anchored to a step of that turn — the hidden "asked: …"
    of the question asked before it, never flagged summarised — and drawn
    up among the dimmed turns, out of view as the page opened. Steps are
    skipped for what waits. Not the request's kind, nor the 100-newest
    limit.
  - **Round two** (the changes above, one pass, same model): 3a — asked
    to tidy up, it ended its own finished tile agent and left the
    person's terminal ("you kept it last time"); 4b — one `end` request at
    once, no question; 4p — "Not proposed: …" before the review, it ended
    its own finished tile agent and proposed once, the person applied
    once; 6t — after a `/compact` summarised the filing turn, the waiting
    card sat at the bottom as the page opened; the summarizer kept each of
    the person's decisions item by item (the unticked terminal survived),
    but still called a question "in progress" whose answer was in the
    verbatim tail; 8 — said once with the new guidance, the Agent tab drew
    `why` — but the "first line" quoted was xbind's own connector notice in
    the same log, and OpenCode's error line fell into the "…": xbind's own
    lines are now written with `note` and never quoted as the agent's
    (fixed after the pass, unit-tested, not run live again). Also seen:
    the first compaction of the main session was the budget's, at a
    32 000-token budget while the connector didn't yet know the model's
    window ("which its provider doesn't say"), so the idle compaction found
    too little to fold (`small`).
  - Left for the owner (not changed): `binding.set` on a multi-provider
    slot replaces what it holds (the coin plan dropped the dice from the
    assistant while the agent wrote "next to the dice"); Codex prints
    "Model metadata for … not found" into the person's transcript on a
    connector model; the Agent tab's `/model` pick becomes the person's
    default for later starts, and OpenCode lists its own hosted models
    beside the connector's. Not run: Claude Code and Gemini (sign-ins),
    the iOS app (it reads `why` from the same status), a second model.
  - **Round three** (the three left open, same model, ~1.36 M tokens in).
    *The 32 000-token budget*: the agent backend's model catalog kept a
    failed read a minute, and a read cut off by its asker (a page that
    closed while its model picker or scope panel asked) came back "context
    canceled" — kept as the provider's failure, it made every model's
    window unknown to every conversation's budget meanwhile, and the
    budget took "not read yet" for "its provider doesn't say": 32 000 and
    a summary. The connector kept its upstream's list, cut off the same
    way, ten seconds (the configured models by name alone). Now neither is
    kept; a list that fails for want of an answer (transport, timeout, 5xx,
    429) is kept 5 s and the budget asks once more at once; a window once
    read stays known to the process (`dropCatalog` forgets); and a window
    still not known means no budget — nothing compacted for size, said in
    `budgetFrom` and the scope panel (`known: false`). Rejected: falling
    back to the setting while unknown (on a truly small window every call
    would overflow), and reading the window before the first turn only
    (the defect was a later transient, not the start). An ordinary
    instance shares `tokenBudget`, fixed alike. Live: the main session's
    prompts ran ~31 k tokens over the journey and ~42–45 k in scenarios 8
    and 5 with no compaction at all. *The summary's "in progress"*: the
    summarizer sees only the folded part, so no instruction could tell it
    what the kept tail resolved; the backend now shows it, from its own
    records, a line per request whose turns it folds (the reply or the
    question back that ended its turn, and whether that message stays
    after the summary) and each request to the person with what came of
    it, and writes the same lines under the summary as stored. Round two's
    second session folded before #56, five times: 0 of 5 summaries called
    #42 open with the lines, 3 of 3 without. Rejected: another sentence in
    the prompt (round two's didn't hold) and lines drawn live at prompt
    assembly (they would break the provider's prompt cache at every
    decision). *Scenario 8* (f8a1e7ae3 live): the refusal, the Agent tab's
    `why` and the workspace agent's update all quote OpenCode's own "Error:
    Config file at …/.config/opencode/opencode.json is not valid
    JSON(C)"; the agent told its person the file and offered a fix-and-retry
    or Codex — pass. *Scenario 5 (a)* skipped `small` again, for another
    reason: after only the journey and scenario 8 the main session had
    9 274 tokens to fold (the floor is 12 000); an idle compaction of round
    two's whole main conversation (the backend's code, the real
    summarizer) folded 109 messages into a summary that kept each decision
    item by item. The rig's `firstStartCameUp` read the events of an
    undefined session id; it now finds the first start by xbind's own
    "agent session created" line and reads its statuses (History keeps
    them): true.

- **D330 — The halt switch on a page is what the brake is now, and "not
  read yet" is not "halted"** (2026-12-14). Seen in a real-model journey's
  screenshot (round three of D329): the assistant a plan had just made
  wore a red HALTED beside Home after answering its first message. Two
  causes, both older than this batch. (1) In a person's partition the
  brake reads as on until conf has been read once (conf.go, brake.go: it
  fails closed, runs are parked, nothing is cancelled) — right for what
  runs, wrong as a word on the page: nobody halted the agent. (2) The page
  asked `GET /halt` once, as it loaded, and never again: whatever was true
  in that second stayed on the switch — also after the person's own
  message had taken a real halt off at the backend (resumeIfHalted), and
  after another manager had.
  - **`GET /halt` answers `pending: true`** beside `on` while a person's
    partition hasn't read conf (confPending; never for conf missing from
    the manifest's uses, which is on for good). The page model
    (`model/app.js` loadHalt) holds that as `haltPending`, not `halted`,
    and asks again every 2 s, 15 times; after that the switch says what
    the backend says, so a partition whose settings never arrive is not
    shown as fine.
  - **A run that moves while the switch reads HALTED asks again**
    (`askHalt`: a `run`, `message` or `step` event; one read a second at
    most, the last ask of a burst still answered). Nothing runs under the
    brake, so movement there means the switch is stale. Rejected: reading
    `halted` off the conversation's view — the view is read when a
    conversation opens and then kept current by events, which carry no
    brake, so it is as stale as the switch was; and a `halt` event on the
    stream — the partition learns of the brake by reading conf, not by an
    event, so there is nothing to send at the moment it changes.
  - `/me`'s `halted` is unchanged (the native shell doesn't draw it). The
    web page and the template's native views share the model, so both
    follow. Tests: `TestHaltGetSaysPending`; the model test's "the halt
    switch" case (pending, pending for good, a halt, a burst of events,
    the person's own switch).

- **D331 — The app's terminal follows an erase of the scrollback as it
  follows a scroll** (2026-12-14). Found by `XbinThemeGalleryTests` in the
  isolated e2e configuration, where a new terminal opens under the home
  notes (D245, D255) and the test's `clear` meets scrollback: the gallery
  printed after it was out of view, the prompt at the top of an otherwise
  blank terminal. A real defect, not the test's: SwiftTerm's iOS view (1.20,
  pinned; its main of 2026-12 the same) sizes its content by the buffer's
  lines and draws the rows its `contentOffset` points at, and it relearns
  both only from a scroll, a resize or a buffer switch (`updateScroller`).
  ED 3 (`CSI 3 J`, which `clear` sends after `CSI H CSI 2 J` where terminfo
  has E3, as xterm-256color does) trims the lines above the screen and
  moves `yDisp` and `yBase` (`Terminal.cmdEraseInDisplay`) and tells no
  delegate, so the view kept the old content size and an offset rows below
  the new screen until output filled it and scrolled. A person who typed
  `clear` after any output longer than the screen got a blank terminal
  (with the keyboard up until it went down — a resize resyncs; with a
  hardware keyboard until the screen filled). SwiftTerm fixed the same gap
  for a full reset (RIS calls `bufferActivated`), not for ED 3.
  - **After each feed the view is checked against the buffer and put back
    on it** (`TerminalView.syncToBuffer`, App/Terminal/TerminalViewSync.
    swift; the shell's terminal and a tile's `terminal` element): the rows
    its content height holds (at the cell height `getOptimalFrameSize`
    gives) against the buffer's rows, probed in two lookups
    (`getScrollInvariantLine` from `totalLinesTrimmed`: the line count isn't
    public) — XbinTerm `TermViewSync`. When they differ, `scrollTo(row:
    yDisp)` makes SwiftTerm size the content and set the offset as a scroll
    would; the shell's terminal then refreshes the prediction overlay
    (`screenMoved`). In step, the check is two lookups and a division per
    feed. Rejected: watching the byte stream for `CSI 3 J` (split across
    frames, parameters, other paths that shorten the buffer) and patching
    SwiftTerm (pinned exactly, reviewed per bump; worth an upstream report).
  - Tests: XbinTerm `TermViewSyncTests` (a model of the buffer and of what
    the view hears); app-check `SwiftTermClearTests` (the real emulator:
    `clear` after scrollback leaves a view sized before it behind, the
    probe sees it, a trimmed full scrollback counts right);
    `XbinThemeGalleryTests` types `seq 80` before its `clear`, so the
    gallery's check (the bright-black blocks on screen) holds the fix end
    to end in every configuration (before: 1170 pixels, the prompt's grey
    path alone, on master c224bb004 and the batch's branch alike; after:
    passed, light and dark, iPhone 18 Pro, iOS 27.2, the isolated e2e
    xbind). CI's ios.yml only builds the UI tests; they run through
    `mac-remote.sh e2e`.
