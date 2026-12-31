# bx — the workspace CLI

`bx` is on PATH in every xbin terminal. It talks to xbind with the
session's credentials (`XBIN_URL` + `XBIN_TOKEN` — in a terminal, a token
scoped to that terminal's tile; on the host, the owner token) and does local
scaffolding. Anything bx does, you can also do with curl
([protocol.md](/docs/protocol.md)) or plain file edits — bx is convenience,
not magic.

```
bx ls                                  list components (runtime, exposed roles, manifest errors;
                                       an imported tile: its source and version)
bx system [<name>]                     xbin's system components (docs/sealed.md): each
                                       one's state (ready, running, held and why, off),
                                       and with <name> its version, data format,
                                       connections and who has access. Admins. The
                                       tile commands take a system component's path
                                       where they apply — bx logs xbin/<name>,
                                       bx status, bx access, bx bind <slot>=<provider>,
                                       bx enable|disable, bx limits — and bx ls
                                       doesn't list them
bx status [<component>] [--all]         backend states (building/healthy/failed, generations);
                                       --all = workspace-wide, else this terminal's tile;
                                       <tile>+<name> or --deployment <name>: one tile
                                       deployment's (docs/tile-deployments.md); a backend
                                       that never reached Serve gets a hint line
                                       (docs/sdk.md#startup); a failed start xbind will
                                       try again reads "failed · retrying in 48s (2 of 3)";
                                       notify: how the last notification the tile sent
                                       could be better (docs/sdk.md §Notifying a person)
bx new <path> [--runtime R] [--expose] [--title "Pretty Name"] [--owner user:U|org:O]
                                       scaffold a component you'll own, at any
                                       free path outside tiles/ and others'
                                       scopes (org-owned needs the org's
                                       Create knob; D25, D82)
bx tile ls | import <name> [as <path>] list/install builtin tiles
bx tile delete <tile> [--wipe-now] [--yes <tile>] [--dry-run] [--json]
                                       delete a tile (its managers, in their own
                                       session): what it stops, unbinds and keeps
                                       shown first, then its path typed; restorable
                                       in place until its wipe (§Deleting a tile)
bx tile deleted [--json]               deleted tiles: id, state, by whom, when, the
                                       wipe date and the wipe's state
bx tile restore <id|tile> [--no-rebind] [--json]
                                       put one back, then re-apply its bindings and
                                       grants as you
bx tile wipe <id|tile> [--yes <tile>]  a workspace admin: wipe it now, no way back
bx tile postpone <id|tile> --days N    a workspace admin: its wipe N (1 to 30) days later
bx tile archive <id|tile> [-o <file>] [--password-file <f> | --generate-password]
                [--gpg-key-file <f>] [--mine] [--force]
                                       download its recovery archive (a tar)
bx tile disable | enable <tile>        the same as bx disable | enable
bx template ls | new <source> [as <path>] [--no-partition] | updates
                                       list/instantiate template components (blueprints);
                                       --no-partition: the copy doesn't start in
                                       the template's partition mode (docs/partitions.md)
bx template merge-manifest [--marker-size N] [--rename FROM=TO] BASE OURS THEIRS
                                       git's merge driver for a template instance's
                                       xbin.json, which xbind names in the
                                       instance's repo — git runs it, you don't:
                                       where the line merge of the template's
                                       change conflicts, merges by keys
                                       (docs/overview/03-components.md §Templates)
bx builtin updates | update <id> [--replace|--merge|--safe|--pr]
                                       offer/apply newer embedded scaffold + tiles;
                                       also lists/installs MISSING essential tiles
                                       (upgraded workspaces predating them, D41);
                                       every mode keeps each xbin.json's installed
                                       "partition" and prints a note when upstream
                                       asks otherwise (docs/partitions.md).
                                       --safe never overwrites your edits: it
                                       merges when every file merges cleanly, and
                                       otherwise writes nothing and files the
                                       update as --pr does (D248; what a workspace
                                       agent's builtin.update line applies)
bx user ls | add <id> [flags] | set <id> [flags] | invite <id> | signout <id> [--devices] | rm <id>
                                       manage users (admin/xbin:users); add with
                                       an empty password (or --invite) prints a
                                       single-use invite link (D22); --email
                                       binds an SSO identity (docs/auth.md §SSO);
                                       add --sso --email a@b pre-provisions an
                                       SSO-only account (no password, no link;
                                       D52); add --org o[:level[:create[:admin]]]
                                       (repeatable) joins orgs at creation;
                                       signout ends every session, terminal
                                       and frame token ("sign out everywhere",
                                       D53) — app devices stay enrolled unless
                                       --devices removes them too; set
                                       --disable/--enable pauses/restores the
                                       whole account (D34). ls shows last sign-in,
                                       a * on admins/memberships that come from
                                       IdP-group rules. --create (path patterns)
                                       is deprecated and ignored (D82). The
                                       personal plane (D88): --no-personal-tiles
                                       / --personal-tiles, --no-terminal /
                                       --allow-terminal, --sets / --net-sets
                                       s,+s,-s (sets for the tiles they own)
                                       --max-devices n|default: app devices
                                       they may pair, over the workspace's
                                       (bx app limit; D204)
bx app limit [<n>]                     app devices one person may pair (admin):
                                       show the workspace default, the people
                                       at it and the overrides, or set it (1–32;
                                       enforced when a device is added)
bx app tunnel [status] | on | off | test
                                       the xbin app's iroh tunnel (admin, D204;
                                       docs/app-tunnel.md): its state, relay,
                                       devices, and how many of the open
                                       connections have a post-quantum key
                                       exchange; test dials it through the relay
bx app tunnel relay n0|<https-url>     n0's public relays, or a self-hosted
                                       iroh-relay (restarts the tunnel)
bx app tunnel token generate-next | set-next <t> | promote | drop-next | set-current <t> | clear
                                       a custom relay's access token: stage the
                                       next one (generate-next prints it once),
                                       promote it when devices synced
bx app tunnel only on|off              refuse the app's traffic outside the
                                       tunnel (iroh-only); says how many devices
                                       it locks out
bx push [status] [--json]              phone notifications (D393): on or off for
                                       the workspace and why, in xbind's words;
                                       your phones, each with its last try and
                                       result; an admin also sees the relay, its
                                       key check, the counts and the last errors
bx push on | off                       turn them on (the relay and key kept from
                                       before, else the default relay) or off
                                       for everyone in the workspace (admin)
bx push test [--json]                  a test notification to your phones and
                                       each one's answer; exit 1 when none
                                       accepted it (or xbind refused: its words)
bx push log [--json]                   what became of your last notifications:
                                       when, from, what happened
bx defaults [set …]                    provisioning defaults (admin): what every
                                       NEW account starts with — --tiles p=level,
                                       --org o[:level[:create]]
                                       (repeatable), --term-api/--term-net —
                                       plus --default-tiles (the D27 baseline)
                                       and --tile-creation any|org-only (D52);
                                       seed --no-personal-tiles/--no-terminal
                                       /--sets/--net-sets, and the LIVE personal
                                       defaults --personal-sets /
                                       --personal-net-sets (D88)
bx org ls|add|set|rm <id> [flags]      organizations (docs/auth.md, D24-D28)
bx org member <org> [<user> --level L [--create] [--admin]
                     [--suspend|--unsuspend] [--detach] | rm <user>]
                                       one membership per call (org admins too);
                                       --detach turns an IdP-synced membership
                                       manual (suspend: D34; sync: D53)
bx org sso-groups <org> [--add g[:level[:create[:admin]]]]… [--rm g]… [--set '<json>']
                                       IdP-group → membership rules (ws-admin):
                                       Google group email, GitHub org/team-slug,
                                       or the OIDC claim value; applied at each
                                       member's next SSO sign-in (D53)
bx org set <id> [--sets +s|-s] [--net +n|-n] [--allow +t|-t]   delegation + network sets (ws-admin)
bx netset ls | set <name> [--rules a,b|--add r|--rm r] | rm <name>
                                       organisation network sets (D54): named
                                       reach rules — internet, internet:<host|
                                       host-glob|ip|cidr>[:port], lan:<cidr>,
                                       host, provider:<tile-glob> — attached to
                                       orgs with `bx org set --net +<name>`; for
                                       an org's own tiles the union is the
                                       ceiling on net bindings, what its admins
                                       may bind without asking, the default
                                       binding `org`, and the egress of terminals
                                       opened on them (docs/auth.md §Network sets)
bx org policy [<org>] [--set '<json>'] policy-ceiling rows (workspace / org)
bx owner <tile> [--transfer user:U|org:O|workspace]   tile ownership (D24)
bx chrome [ls] | approve <tile> | revoke <tile>
                                       trusted chrome (admin, D118): tiles whose
                                       xbin.json asks for chrome, and approvals
bx llm [status] [--json]               the LLM connector (D226; docs/llm.md):
                                       upstreams, default models, who may call,
                                       your quota — locked settings read "set
                                       by your host"
bx llm upstream add <name> <base-url> [--key-file <f> | --key-stdin | --no-key]
          [--models a,b] [--private] [--price <model>=<in>:<out>[:<cached-in>]]…
          [--responses-via auto|upstream|chat]
          | set <name> [--url <u>] [--models a,b | --any-model] [--private | --public] [--key… | --no-key] [--price …]
            [--responses-via …]  (chat: Responses calls are translated for an upstream that has only chat completions, D244)
            [--reasoning <model>=openai|toggle|deepseek|none|maker|<levels>[/<default>]|-]…  (a model's reasoning effort, D249)
            [--window <model>=<tokens> | <model>=]…  (a model's context window, over what its provider's list says)
          | rm <name> | test <name> [<model>] | replay-reset <name> [<model>]
                                       its providers (admin): the key goes to
                                       the vault; test makes a one-line call
bx llm models [--json]                 the models it offers, each with its
                                       reasoning effort when described
bx llm default [set <model> [--role <role>] | unset [--role <role>]]
bx llm alias [set <alias> <model> | rm <alias>] | on | off | people admins|everyone|nobody
          | concurrency <n> | hold <seconds>|off|default
                                       default models (xbin/default, xbin/<role>),
                                       model aliases ("*": every unknown name),
                                       the switches, calls in flight per caller,
                                       how long a rate-limited call is held
                                       (admin)
bx llm sessions [agents=on|off] [terminals=on|off] [openai-env=on|off] [keep=on|off]
                                       what coding agents and terminals get of
                                       it (admin; no argument: print)
bx llm usage [--month] [--from <day>] [--to <day>] [--user <id>] [--component <tile>] [--json]
                                       what was used: yours, or everyone's (admin)
bx llm quota [show [<user>]] | set <default|workspace|user:<id>|org:<id>>
          [tokens/day=<n>] [tokens/month=<n>] [cost/day=<usd>] [cost/month=<usd>] [action=stop|warn]
          | rm <default|workspace|user:<id>|org:<id>>
                                       quotas per UTC day and month (admin)
bx limits [ls] [--pending] [--at-cap] [--json] | show <tile> [--json]
                                       tiles' resource limits (D203): what each
                                       may use, what its manifest asks, which
                                       met a cap
bx limits approve <tile> [<kind>…] | raise <tile> <kind> [+25%|+50%|+100%|<size>]
          [--restart] [--force] | set <tile> <kind> <size> [--force]
          | reset <tile> <kind> | dismiss <tile> <kind>
                                       an approver's decisions (--scope <s> in
                                       place of the tile: a scope's disk)
bx limits sessions [--org <org>] [--json] | mine [--tile <t>] [--json]
                                       open sessions per person (D320): each
                                       scope you govern, or your own
bx limits sessions per-person <n|default> [--org <org>] | total <n|default>
          | person <user> <n|default> [--org <org>]
                                       set a scope's session limits
bx tile-names [--json] [<path>]        storage names (admin): the directories xbind
                                       keeps inert for theirs, contested names, state
                                       no claim explains, what creates moved aside
                                       (.xbin/aside: path, time, size); with <path>
                                       who owns its storage name and scope data key
                                       (docs/elements.md §Tile paths and the names
                                       xbind keeps)
bx tile-names assign [--force] <path>  give <path> its names and what is stored under
                                       them, from their holder or the paths contesting
                                       them; --force when a registered tile holds them
                                       (it stops being one) (admin)
bx tile-names release <path>           drop a removed tile's names: the next tile a
                                       creation route makes there takes what they name
                                       (admin)
bx org limits <org> [--set memory=8G,disk=500G,…] [--rm <kind>]
                                       an org's per-tile ceilings (workspace
                                       admin)
bx org agents [<org>] [--pin] [--workspace-agent on|off] [--harnesses any|none|<id,…>]
              [--models any|private|none|<id,…>] [--web ask|allow|never] [--mcp any|listed|org|never]
              [--credentials own-first|connector-first|connector-only]
                                       what agents may do on an org's tiles
                                       (D229); --pin: the rules its admins
                                       can't loosen; no org: the workspace's
                                       bounds
bx policies [ls] [--json] | set partition-consent|credential-reset-confirm on|off
                                       alias of bx settings for the partitioned
                                       tiles' two switches (v0.3.66's; D180)
bx partition switch <tile> [--dry-run] [--confirm <tile>] [--yes] [--json]
bx partition keep <tile> [--json]     decide a tile's partition mode switch
                                       request (a tile manager): switch deletes
                                       all its data, keep deletes nothing
bx partition mail ls [--after <id>] [--limit n] [--json] | mail ack <id>...
                                       the partition mail inbox of the
                                       partition bx runs in (a person's
                                       terminal on a partitioned tile; its
                                       root terminal reads global's)
bx partition consent <from> <to> [--revoke] | consent ls [--json]
                                       let partitioned tile <from> use your data
                                       in <to> (while the workspace asks people
                                       first), or take it back
bx partition ledger [<tile>] [--days n] [--json]
                                       your partitions' egress ledger (counts)
bx partition ls [<tile>] [--json]      partitioned tiles, or one tile's partitions
bx partition stop|reset <tile> [--user <id>] [--yes]
                                       stop a partition's instance, or delete its data
bx partition purge [<tile>] [--partition <id>] [--yes]
                                       delete orphaned partitions now (admin);
                                       without --yes, list what it would delete
bx partition limits [<tile>] [--max-running n] [--partition-bytes n]
bx partition share-log <tile> [--days n] [--stop]
                                       share your partition's log with its managers
bx partition credential <id> allow|refuse
                                       answer a credential an admin made for you
bx partition reviewed <tile> on|off    run reviewed code only (admin)
bx settings [ls] [--json] | set <name> on|off… | set --<name>[=true|false]…
                                       the workspace settings (D175, D180), by
                                       topic: terminals (base-auto-update),
                                       partitioned tiles (partition-consent,
                                       credential-reset-confirm), coding agents
                                       (harness-auto-update, D339;
                                       agent-turn-hold, D344); set: admin
bx harness [list] [--json] | check | update <id> [--no-wait] | use <id> builtin|<release> | auto on|off
                                       the coding agents' versions (D339,
                                       docs/harnesses.md): what runs — built
                                       in, or a release installed here —, the
                                       latest, update (follows the install to
                                       its end; --no-wait returns at once),
                                       switch back, auto-update; a workspace
                                       admin signed in as them (not a tile
                                       terminal's token)
bx permset ls|set|rm <name> [--allow a,b] [--term-net]  permission sets (D28)
bx access <tile> [set|rm user:…|org:…=level | request [level] | approve <user> [level]]
                                       per-tile access entries — exact entries
                                       are authoritative (D31); user level
                                       `none` = explicit exclude; request files
                                       a human access request, approve grants
                                       it (D36; pending requests show in the
                                       plain listing)
bx logs [-f] [<component>]             backend logs (tail -f style with -f);
                                       <tile>+<name> or --deployment <name>: a
                                       tile deployment's log; on a partitioned
                                       tile --global (the global instance's) or
                                       --user <id> (a person's shared log)
bx build [<tile>] [--json]             build and reload a tile now, and wait
                                       (D344): built — its generation, the time,
                                       its first log lines — or why not: the
                                       phase (build | start) and the compiler's
                                       or the start's words; the generation
                                       before it keeps serving. Default: this
                                       terminal's tile. A tile a coding agent
                                       works on stays held (its saves wait for
                                       the turn's end; what waited is built).
                                       Exit 1 when the build failed, 3 refused,
                                       6 an xbind without it. Who may: who may
                                       reload it now (terminal level, the tile's
                                       own terminal and agent sessions;
                                       docs/protocol/runtime.md §Build now and
                                       the turn hold)
bx live-reload [<tile>] [--json]       where saves go: live reload's target or
                                       paused (by whom, when), what each
                                       deployment runs (docs/tile-deployments.md)
bx live-reload pause|now|resume [<tile>] [--to <name>]
                                       keep the tile on the code it runs while
                                       you edit · ship the work tree once ·
                                       follow every save again
bx live-reload attach [<tile>] --to <name>
                                       move live reload to another deployment
bx deploy [<tile>] --to <name> [--checkpoint c:<id>]
                                       put a fresh checkpoint of the work tree
                                       (or c:<id>) on it
bx rollback [<tile>] --to <name> [--checkpoint c:<id>]
                                       back to the previous checkpoint in its
                                       deploy log
bx promote [<tile>] <from> <to>        give <to> exactly <from>'s code; its
                                       data stays
bx deployment ls|add|rm|primary|protect|seed|reset|vault-copy|set|edge|run-now|log|diff …
                                       a tile's deployments (§Tile deployments);
                                       changing commands take --dry-run, --yes,
                                       --json, --no-wait
bx code prs [<component>|--from] [--all|--state=S]
                                       change proposals ("code PRs"): a tile's
                                       inbox (defaults to this terminal's tile),
                                       or --from = your outgoing ones
bx code pr <target> --title <t> [-m <msg>] [--base <rev>] <patch.mbox>…
                                       propose changes to a tile you can read
bx code pr show|fetch|comment|close <n> [<component>] [flags]
                                       review · fetch the series · discuss ·
                                       close (--merged|--rejected|--withdrawn)
bx import <source> [as <path>] [--follow branch:<name>|tags|pin:<ref>] [--notify|--auto] [--wait 24h] [--owner org:<id>]
                                       import a git repository, or a folder of
                                       one, as a tile whose code stays the
                                       repository's (docs/imported-tiles.md);
                                       says what it would make (the source
                                       the short way xbind records it), then
                                       asks
bx import ls                           every imported tile you can see: its
                                       source, version and state
bx import status [<tile>]              one import in full: what it follows,
                                       the version main runs, how updates
                                       install, the last check, what waits;
                                       where the repository answers now when
                                       it moved
bx import check [<tile>]               ask the repository for a newer version
                                       now; the update policy then applies
bx import update [<tile>] [--to <version>]
                                       install the newest version seen, or
                                       <version>; one it ran before is a roll
                                       back, and holds updates there
bx import hold|resume [<tile>]         stop updates at the version main runs,
                                       or let them go on
bx import set [<tile>] [--follow …] [--notify|--auto|--default] [--wait <duration>]
                                       what it follows, and how its updates
                                       install (--default: the workspace's)
bx import detach [<tile>]              stop following the repository: main
                                       keeps its version, as an ordinary tile
bx import attach <source> [<tile>] [--follow …] [--notify|--auto] [--wait <duration>]
                                       make an existing tile follow a
                                       repository; says what changes first
bx import moved [<tile>] [--stay]      its repository moved: follow it there,
                                       or stay with the old address once it
                                       answers by itself again
bx import hosts [add|remove <host>]    the hosts imports may reach whatever
                                       their addresses, over http and git://
                                       too (admins); add or remove one
bx import signin <tile> | --workspace <host>[/<prefix>] [--user <name>]
                                       a user name and a token (or password)
                                       for a private repository over https:
                                       the tile's own, or (admins) every
                                       import under host/prefix; the token
                                       from stdin, or a prompt that doesn't
                                       show it — never the command line
bx import key <tile> | --workspace <host>[/<prefix>] [--type auto|mldsa44-ed25519|rsa4096]
                                       an ssh key xbind makes: prints its
                                       public half to add at the host and the
                                       host's keys it trusts
bx import signins [<tile>]             the sign-ins you can see
bx import signout <id>                 remove a sign-in
bx import hostkey <id> [--trust]       an ssh sign-in's host keys now, beside
                                       the ones it trusts; --trust trusts them
bx import upstream [--to <address>] [--branch <name>] [--squash] [--patch [<file>]] [--dry-run] [--yes]
                                       in an imported tile's work tree: send the
                                       commits made since its version to the
                                       tile's repository as a branch (default
                                       xbin/<tile>) with your own git and
                                       credentials, and print where to open the
                                       pull request; --to: another address (ssh,
                                       a fork); --squash: as one commit;
                                       --patch: write them as a patch series
                                       instead. Asks xbind nothing
bx import upstream --new-folder <folder> --to <address> [--onto <branch>] [--branch <name>]
                   [--squash] [--patch [<file>]] [--dry-run] [--yes]
                                       in a tile that isn't imported: send its
                                       history as a new folder of that
                                       repository, on top of --onto (default its
                                       default branch); then merge it, tag a
                                       release and make the tile follow it
bx api <component> [API-<part>.md]    roles + API.md — how to integrate with it;
                                       with a part an API.md names (split out
                                       beside it), that file
bx grants                              grant table + pending requests (a
                                       partitioned tile's on another's people's
                                       data: whose data it would reach)
bx grant <caller> <target>:<role>      approve/add a grant
bx grant --revoke <caller> <target>:<role>
bx iface                               interface requests, providers, bindings
bx bind <comp> <slot>=<p> | <slot>+=<p[#i]> | <slot>-=<p[#i]>
                                       wire interface slots (# = provider instance)
bx bind --personal [--unset] <tile> <slot>=<your tile> [--json]
                                       wire a tile you own into your own partition
                                       of a partitioned tile; alone: list them
bx expose <tile> <slot>=<source> [--host H|--zone '*.Z'|--listen :P] [--add]
                                       publish an exposed endpoint (docs/ingress.md);
                                       --add adds a route (another hostname or
                                       host port) instead of replacing them
bx unexpose <tile> <slot> [--host H|--zone '*.Z'|--listen :P]
                                       remove that route, or every route
bx ingress [routes]                    published endpoints + live routes/listeners
bx vault status|unseal|seal|rekey      encryption-at-rest barrier; seal also
                                       ends the sessions on encrypted homes
                                       (waits up to 5 min; the vault is
                                       sealed first either way) and fails
                                       when a home's hold, or a resource's
                                       decrypted view, could not be ended
                                       (docs/isolation.md, docs/resources.md)
bx vault ls|set|rm <component> [key] [value]
                                       write-only management — values are
                                       readable only by the tile's backend
                                       (D30; `get` lists/403s for humans)
bx homes status                        where each person's home is kept:
                                       encrypted, or not yet and why; kept
                                       volumes; problems (admin; fails when
                                       there is one — docs/protocol/homes.md);
                                       how many of the person's homes on
                                       tiles the volume holds, and their
                                       unencrypted tile homes from before
                                       (kept, not carried over); the
                                       unencrypted homes kept on this host
                                       (person, path, size, since) with how
                                       to hand a file to its person and how
                                       to remove one; encrypted homes of
                                       deleted accounts
bx agent run [--tile p]… [--provider xbin|claude|codex|gemini|opencode] [--mode m] [--model m] [--option id=v] [--net s] [--vm] [--llm connector|own] "<prompt>"
                                       an AGENT SESSION on a tile: the coding
                                       agent runs in the tile's sandbox, its
                                       stream lands here (D74); no --provider:
                                       the one xbind says is the default
                                       (xbin Agent where it can run, D342);
                                       --vm: in a VM
                                       sandbox, root in its own kernel (D89);
                                       --llm: the workspace's LLM connector or
                                       your own sign-in serves it (default:
                                       your saved choice, then the workspace's);
                                       --deployment <name> (or --tile p+<name>):
                                       its calls reach that tile deployment;
                                       --tile more than once: one session on
                                       all of them (docs/several-tiles.md)
bx agent send <id> "<text>" | permit <id> <pid> once|always|deny|<option>
                                       prompt a running one · answer a
                                       permission request (first answer wins)
bx agent send --queue | --interrupt <id> "<text>"
                                       send it whatever the agent is doing
                                       (D197): into the running turn where
                                       the agent takes messages mid-turn,
                                       else held until the turn ends;
                                       --interrupt stops the turn, then
                                       sends it
bx agent unqueue <id> [<queued id>]    take held messages back (prints them)
bx agent attach <id> [--since n] | ls [--tile p] | stop <id>
                                       replay + follow · list yours · end one
bx agent set <id> <option> <value>    change a setting the agent offers
                                       (model, effort, …) for its next turn
bx agent connection [--model m] [--orgs a,b] [--tiles x,y] [--what-if m]
                                       what a workspace agent session with
                                       that model and scope is connected to,
                                       and why not (D229)
bx agent history [--tile p]            your PAST sessions — the transcripts
                                       kept when one ended (resumable or
                                       read-only per the agent)
bx agent resume <past-id> ["<prompt>"] reopen one: the agent replays the
                                       earlier turns, then continues
bx agent jobs list [--tile p] | show <id>
                                       your SCHEDULED JOBS (D346,
                                       docs/agent-jobs.md): state, cadence in
                                       words, next run, last outcome; show:
                                       the prompt and the last runs
bx agent jobs add --name n --cadence "0 9 * * 1-5" [--tile p] [--deployment d] [--limit min] [--model m] [--timezone z] [--notify always|failures] [--off] "<prompt>"
                                       a job that runs the prompt as an xbin
                                       Agent session of yours on its cadence
                                       (5-field cron or "@every 6h"; runs at
                                       least 15 minutes apart). In a terminal
                                       — a shell's or an agent session's
                                       token — it is a PROPOSAL on that tile,
                                       which runs nothing until you enable it.
                                       --notify: when you are told of a run
                                       (D347): failures (the default: failed,
                                       stopped or waiting runs, and what its
                                       agent tells you) or always (every
                                       run's end)
bx agent jobs on | off | run | remove <id>
                                       switch on (enable a proposal) · off ·
                                       run now · remove — on, off and run
                                       only signed in as yourself: never with
                                       a terminal's token
bx agent jobs notify <id> always|failures
                                       when you are told of its runs (D347;
                                       signed in as yourself)
bx cron ls                             scheduled jobs
bx enable | disable <component>        lifecycle: pause/resume a tile (docs/overview/14-lifecycle.md;
                                       also bx tile enable | disable):
                                       a disabled tile leaves every screen and
                                       listing until enabled; its terminals and
                                       agent sessions keep working (D351)
                                       — not live reload: see bx live-reload
bx hide | unhide <component>           hidden = disabled (D42); the shell lists
                                       neither since D351
bx offload <component> [--full]        archive + free local bytes (--full incl. source)
bx backup <component>                  snapshot to the bound @archive provider;
                                       a partitioned tile's people's
                                       partitions too — exits 1 when one
                                       isn't backed up (the tile's own
                                       archive is), warns when none can be
                                       (plaintext-vault mode), and names what
                                       the backup lacks because it can't be
                                       read (docs/overview/14-lifecycle.md)
bx backups <component>                 list archived versions; incomplete: a
                                       part of the data couldn't be read when
                                       it was made
bx restore <component> [--version V] [--file PATH] [--confirm DATE]
                                       restore a whole version, or one file;
                                       a backup older than the tile's last
                                       partition mode switch restores only
                                       with --confirm <the switch's date>
                                       (docs/partitions.md §Backups); an
                                       xbind without partitions refuses
                                       --confirm (run it without). Warns about
                                       what it couldn't bring back, and about
                                       a file with zeros where it couldn't be
                                       read when it was backed up
bx backups <tile> --partition [--user ID] [--partition-id u-…]
                                       a person's partition's archived
                                       versions: your own (your id now), or
                                       (an admin) anyone's, an earlier
                                       holder's included
bx restore <tile> --partition [--user ID] [--version V] [--partition-id u-…]
           [--to ID] [--dry-run] [--yes] [--json]
                                       replace a person's partition — its
                                       data, vault and registrations — with
                                       its backup; asks you to type
                                       "<tile> user:<id>" unless --yes; your
                                       own from your own session, anyone's
                                       as an admin; an earlier holder's
                                       (--partition-id, the id deleted and
                                       recreated since) only an admin, with
                                       --to <the id>; exits 6 against an
                                       xbind without it
bx backup-schedule [<component> --every 24h|--cron "…" [--keep N]|--rm]
                                       owner-scheduled backups
bx backup keys status                  are archives sealed; keys in no export
                                       yet; the last export; erasures since
bx backup keys export > keys.xbk       the disaster-recovery key bundle
                                       (an admin in their own session):
                                       useless without the vault
                                       passphrase, the workspace's data key
                                       with the passphrase in force now —
                                       keep them apart; re-export after
                                       erasures and passphrase changes, and
                                       destroy older bundles
bx backup keys import keys.xbk         another workspace's backup keys, so
                                       this one restores its sealed archives
                                       (prompts for that workspace's vault
                                       passphrase; piped: one line on stdin)
bx backup erase <tile> --data|--all [--yes]
                                       crypto-erase a tile's backups in every
                                       archive: --data its data keys (source
                                       stays restorable), --all every key;
                                       asks for the tile's path unless --yes;
                                       says what no key erases (plain
                                       archives made before sealing, a
                                       non-root tile's data: its root's)
bx doctor                              workspace health checks
bx fix assets [<tile>] [--write] [--dir PATH]
                                       rewrite a tile's absolute /c/ asset URLs
                                       to relative ones (strict tile asset
                                       gating); dry run unless --write
bx native tree <tile> [--data d.json] [--steps s.json]
           [--widget [--size small|wide]]
                                       the tile's rendered native UI as tree
                                       JSON (cheapest, diffable); --widget:
                                       its widget's tree
bx lint --native [tile…] [--static] [--json]
                                       check native UIs (the screen and the
                                       widget at both sizes): static checks +
                                       a headless run; no tile = the whole
                                       workspace, with its native coverage
bx preview [<tile>[?query][#at]] [--viewport WxH] [--out f.png] [--text] [--json]
bx preview --screen <name|id> [--tile <tile>] [--shell] [--wait ms] [--full]
bx preview --status                    the tile (or a screen) as YOU see it,
                                       rendered by xbind: a picture + a text
                                       rendering; --status: can it render here
bx preview --native <tile> [--dark] [--size 390x844] [--large-text]
           [--data d.json] [--steps s.json] [--full] [--out shot.png]
           [--widget [--size small|wide]]
                                       a picture of the native UI, drawn by
                                       the reference renderer; --widget: of
                                       its widget's card
bx icon [<tile>] [--look <dir>] [--out f.png] [--size 512] [--ground day|night] [--json]
                                       what xbind makes of the tile's icon.svg
                                       or icon.png: the file, an icon or why
                                       not, notes on what draws nothing, each
                                       size, the design profile's findings
                                       and the nearest icons (D369), and the
                                       pictures to look at (look-16.png, in
                                       --look); --out writes the PNG xbind
                                       serves. Exit 1: no usable icon (D368);
                                       3: design findings
```

## Notes per command

**`bx new`** — runtimes: `go` (module + `backend/main.go` + SDK wiring via
the generated go.work), `node`, `python`, `static` (default). `cgi` was
removed ([changes/2026-09-27-cgi-removed.md](/docs/changes/2026-09-27-cgi-removed.md))
and is refused. `--expose` adds a roles block to the manifest and the
standard `API.md` skeleton. Never overwrites existing files. The path may
not hold `+` in any segment (`<tile>+<name>` is a tile deployment's URL):
refused for everyone, locally and through the API, like every other way a
tile is created
([changes/2026-09-28-plus-in-tile-names.md](/docs/changes/2026-09-28-plus-in-tile-names.md)).
After scaffolding, frame it somewhere:
`<bx-frame src="apps/thing"></bx-frame>`.

**`bx grant`** — the role goes after the *last* colon, so resource targets
read naturally: `bx grant apps/email res:apps/calendar/bus:reader`.
Grants are rows in the workspace `xbin.json`; revoking is deleting the row.
Approving a partitioned tile's grant on another partitioned tile's people's
data prints, on stderr, whose data its code will now reach
([partitions.md](/docs/partitions.md)); so does `bx bind` wiring a
partitioned tile's http slot to another partitioned tile.

**`bx bind`** — wires a component's interface slots (docs/overview/11-interfaces.md).
Net slots take the builtin refs `internet`, `host`, `lan:<cidr>` — or the
FILTERED form `internet:<host|ip|cidr>[:port][,…]` (D35), restricting egress
to the named destinations (hostnames enforced by the relay's DNS pinning) —
plus `org` and `none` (D54): on an org-owned tile whose org has network
sets the slot **defaults to `org`** (the live union of the sets; `bx iface`
shows it as satisfied) and any explicit ref must be inside the sets — the
server refuses others naming the set; `none` pins a tile offline;
`set:<name>` binds one named network set (workspace admin only; inside the
org's sets on org tiles; provider-only sets refused — D65). A binding
that a later set edit or transfer leaves outside the sets goes **inert**
(`bx iface` / `bx status` say why).
`slot=provider` replaces; on a `multi:true` http slot `slot+=ref` adds and
`slot-=ref` removes, where a ref is `provider[#instance]` — instances are the
runtime-registered sub-slots of a provider (`bx iface` lists them).
`bx bind --personal <tile> <slot>=<provider>` makes a **personal bind**
([partitions.md §Bind types](/docs/partitions.md)): a tile you own
personally, wired into your own partition of a partitioned tile only — run
it with your own sign-in, not from a tile's terminal; an admin can't (an
admin's bind is always global: `bx bind`). `--unset` removes it;
`bx bind --personal` alone lists yours (an admin's: everyone's).

**`bx code pr`** — the cross-tile suggestion channel (D48).
You can *read* sibling tiles but write only your own, so changes to another
tile travel as a PR: clone its repo out of the read-only mount, commit,
`git format-patch`, file the series. Opening needs no approval — the
capability to suggest is exactly the capability to read, and xbind never
applies a patch; the *target's* terminal/agent reviews the diff and runs
`git am --3way` itself. Typical flows:

```sh
# suggest (from your tile's terminal):
git clone "$XBIN_WORKSPACE/apps/b" /tmp/b && cd /tmp/b
# …edit, commit…
git format-patch --base=auto origin/main..HEAD
bx code pr apps/b --title "fix overflow" -m "why + how tested" 000*.patch

# receive (in apps/b's terminal):
bx code prs                                  # inbox (open PRs)
bx code pr show 3                            # message, thread, base rev
bx code pr fetch 3 | git apply --stat --check # review the shape FIRST
bx code pr fetch 3 | git am --3way           # apply with authorship kept
bx code pr close 3 --merged -m "applied as $(git rev-parse --short HEAD)"
bx code pr close 3 --rejected -m "why"       # or push back
```

`--merged`/`--rejected` are the target side's call, `--withdrawn` the
author's; comments go both ways and both agents should read them.

**`bx import`** — imported tiles (D288–D290,
[imported-tiles.md](/docs/imported-tiles.md)): a tile whose code is a git
repository's, or a folder of one, and whose `main` changes only by an
**update** to a newer **version** of that **source** (a version shows as its
tag, else its 7-digit commit). The calls are
[protocol/imports.md](/docs/protocol/imports.md)'s.

- **The source** is what you'd type in the shell's Import from git field:
  `github.com/owner/repo[/folder…][@ref]`, a git address (`https://…`,
  `ssh://…`, `git@host:owner/repo.git`, the folder after `.git/` or `//`),
  or a browser address of the folder. Without `@ref` it follows the
  repository's version tags when it has any, else its default branch;
  `--follow branch:<name>`, `tags` or `pin:<tag or commit>` chooses. Text
  with neither `/` nor `:` is no address: bx refuses it (exit 2) without
  asking xbind, so a mistyped command never reaches a repository's host.
- **`bx import <source> [as <path>]`** asks xbind what it would make (a dry
  run: the path, the version, the grants it asks for, notes), prints it,
  asks `Import github.com/acme/tiles/calendar as apps/calendar? [y/N]`,
  then imports it at the path the dry run named and waits on its first
  deploy. `--notify` (you install updates yourself) or `--auto` (they
  install by themselves) and `--wait <duration>` (`0s`, `24h`, `3d`: how
  long a version must have been seen before it installs by itself) set the
  tile's own policy; without them it takes the workspace's. `--owner`
  is `bx new`'s.
- **`[<tile>]`** defaults to the terminal's tile (`$XBIN_COMPONENT`), as
  `bx deploy [<tile>]` does; on the host, name it.
- **`bx import ls`** has the columns Tile, Source, Version and State: `Up to
  date`, `Installs in 19 hours`, `Waiting for a person` (the tile's mode is
  notify, or the version needs a review), `Held`, `Failed`, `Can't reach the
  repository`, `Pinned`, `Installing`. Someone who reads a tile without
  writing it sees its source and version, and `-` for its state. **`bx
  import status`** says the same in full, each state with what to do.
- **`bx import check`** asks the repository now (one `git ls-remote` on
  xbind's side) and applies the policy, so an update that is due may start;
  bx then waits on it. A check that fails exits 1 with the reason. **In a
  tile's own terminal the check only looks**, and says so: nothing in a
  tile's sandbox makes its `main` change. Run it with your own credential,
  or press Check for updates in the tile's window.
- **`bx import update`** reads the import first and asks `Update apps/cal
  from 3f2a1c9 to 8c1d2aa? [y/N]`, naming the newest version seen (or
  `--to`'s); with nothing newer it says so and sends nothing. It sends the
  commit main ran when it asked, so if main moved meanwhile xbind refuses
  (exit 3) instead of installing over it. `--to` a version the import ran
  before — neither the newest seen, nor one seen, nor the one running — is a
  **roll back**: it asks `Roll apps/cal back to 1e9d0aa and hold updates
  there? [y/N]`, and updates stay **held** there until `bx import resume`.
- **`bx import set`** changes what the import follows and its policy; a
  policy goes whole, so the one of mode and wait you don't give stays the
  tile's own. `--default` puts both back to the workspace's. A new
  `--follow` checks at once, and its head installs. **`bx import detach`**
  stops following: main keeps running its version as an ordinary pinned
  deployment (`bx live-reload resume` makes the tile plain again); it can't
  be undone, only imported again.
- **`bx import attach <source> [<tile>]`** makes an existing tile follow a
  repository, in place: its path, data, grants and files stay. The dry run
  says what main will run instead and whether that is identical to what it
  runs now or how many files differ; after it, main runs the repository's
  version and updates with it. Your files are not linked to the
  repository's history until you run, once, in the tile's terminal: `git
  fetch xbin-deploy && git merge --allow-unrelated-histories import/main`.
- **A repository that moved** (docs/imported-tiles.md §A repository that
  moved): `bx import` and `bx import attach` follow a source that redirects
  to where it is, say `<typed> answers at <new> now.`, and record the new
  address. An imported tile whose address starts to redirect installs
  nothing; `bx import status` says `The repository moved: <old> answers at
  <new> now. Updates wait until you follow it there.` and **`bx import
  moved <tile>`** follows it there (asking first, `--yes` without a
  terminal): the record's address becomes the new one, and it is checked
  at once. When the old address answers by itself again, status says so —
  someone else may hold that name now — and `bx import moved <tile>`
  follows the new address while `--stay` keeps the old one and lets
  updates resume. `bx import update` is refused (exit 3) while it is held
  so.
- **`bx import <source>`** sends the version its dry run showed: when the
  repository names another one by then, xbind refuses, bx prints why and
  asks once more for what it names now.
- **`bx import hosts`** (workspace admins) lists the hosts imports may
  reach whatever their addresses — the workspace setting
  `imports.allowHosts` (docs/imported-tiles.md §Which hosts) — and says
  when every private host is allowed too; `bx import hosts add <host>` and
  `bx import hosts remove <host>` send the whole list with one host added or
  taken off, and print the list xbind keeps. A host is a name
  (`git.corp.example`), `*.corp.example`, an address or a range
  (`10.0.0.0/8`: an address typed in it, never a name that resolves
  there); xbind's sentence says why it refuses one (exit 1). Anyone
  else: exit 3. They don't ask first: one host is the whole change. `add`
  and `remove` change the list only as the admin themselves — bx signed in
  with the admin's own session or device, or the root token — never from
  a terminal's or a coding agent's credential: there xbind answers 403
  with a sentence that says so (the review of 2026-12-07).
- **Sign-ins for private repositories** (D296; [imported-tiles.md
  §Private repositories](/docs/imported-tiles.md#private-repositories)).
  `bx import signin <tile>` keeps a user name (`--user`, default `git`)
  and a token for the tile's own runs; `--workspace github.com/acme` (an
  admin's) for every import under that host and path. The token is read
  from stdin when that isn't a terminal (its first line), else at a prompt
  that doesn't show it; a `--token`, `--password` or `--secret` flag is
  refused (exit 2) with why — a command line is seen by every process on
  the machine and kept in shell history — and nothing is sent. `bx import
  key` asks xbind to make an ssh key and prints its public half to add at
  the host (a deploy key, or a key of a user who can read the repository),
  its fingerprint, and the host's keys it trusts; the key is post-quantum
  (`ssh-mldsa44-ed25519`) when this server's ssh and the host both take
  it, otherwise RSA 4096 and the line says why. `bx import signins` lists
  them (a tile's, or the workspace's and your own drafts); `bx import
  signout <id>` removes one (asks, or `--yes`). `bx import hostkey <id>`
  shows the keys the host presents now beside the trusted ones (exit 3 when
  they differ); `--trust` trusts the ones it has now, after you compared
  them with what the host publishes. Nothing bx prints carries a token.
- Changing commands (an import, `update`, `hold`, `resume`, `set`,
  `detach`, `attach`) ask on a terminal, or need `--yes` (without either:
  exit 4, and only what they read was sent); `--dry-run` says what would
  happen and changes nothing. An act that starts a deploy waits on it as
  `bx deploy` does (its phases on stderr); `--no-wait` returns at once.
  `--json` prints the answer of the last call as xbind sent it; the words
  go to stderr.
- Exit codes are `bx deploy`'s: 1 failed (a deploy that didn't go through:
  main keeps what it ran), 2 usage, 3 refused (403; a tile manager's act
  from someone who isn't one, or from a tile's terminal, which is not a
  person's own session; the refusals `moved`, `busy`, `pinned`,
  `unknown-version`, `review`, `imported`, `held`), 4 not confirmed. A
  refusal `up-to-date` exits 0, saying so. An xbind without imported tiles
  says `this xbind doesn't import tiles from git repositories; upgrade
  xbind` (exit 1); one without `attach` says so for it alone.

**`bx import upstream`** — getting a change to an imported tile into its
repository (D292). An imported tile's code is a git repository's (or a
folder of one), and nobody changes it in the workspace; once an editable
deployment has filled the tile's work tree, that work tree is a small git
repository whose first commit is the version the tile runs — the *import
commit* xbind writes (message `Import <source>@<version>`, trailers
`Xbin-Import-Source`, `Xbin-Import-Commit`, `Xbin-Import-Folder`). Commit
your change there and run `bx import upstream` in the tile's terminal:

- It takes the commits since the newest import commit HEAD descends from
  (a newer version merged in with `git fetch xbin-deploy && git merge
  import/main` is the one it starts from) and replays them onto the
  repository's own commit that import commit names — under the folder, for
  a folder import — in a temporary repository under `$TMPDIR` that it
  removes however it ends. Each commit keeps its author, committer, dates
  and message byte for byte, so the same commits replay to the same
  commits: a second run after more work extends the branch the first one
  pushed. When the history since holds a merge, they go as **one** commit
  of their combined change, whose message lists their subjects; the output
  says so. `--squash` sends one commit anyway.
- It reads that one commit from the repository (shallow, by its id; from a
  host that refuses that, the default branch, deepened up to 1000
  commits), checks the import commit holds exactly the folder's files
  there, and pushes: to `--to` (default the repository's address —
  `https://github.com/acme/tiles` for a `github.com/acme/tiles/calendar`
  source; give your ssh address, `git@github.com:acme/tiles.git`, to push
  over ssh, or your fork's when you can't push to the repository), as
  `--branch` (default `xbin/<tile>`). It never forces: a branch of that
  name these commits don't extend is refused (exit 3) — name another with
  `--branch`. A fork that doesn't have the version yet is refused too (sync
  it at the host first). It asks `Push 2 commits to github.com/acme/tiles
  as xbin/calendar? [y/N]` on a terminal, and needs `--yes` without one
  (exit 4).
- It prints the page to open the pull request at: github.com
  (`…/compare/<default branch>...<branch>?expand=1`, with `owner:branch`
  from a fork), GitLab hosts (`…/-/merge_requests/new?…`), Gitea and
  Forgejo hosts such as codeberg.org (`…/compare/<default>...<branch>`);
  for any other host, the branch to open it from.
- `--patch [<file>]` writes the series instead — an mbox, on stdout
  without a file — with the repository's paths, so plain `git am` applies
  it in a clone of the repository; it reads nothing from the network and
  pushes nothing. `--dry-run` reads the repository, says what it would
  send and where, and changes nothing.
- Refused, with what to do: a directory whose history has no import
  commit; nothing since the import; uncommitted changes (they would be
  left out — `--dry-run` goes on and names them, and files git doesn't
  track are named either way).
- A tile that was made here and follows a repository since kept its own
  files and history, so it has no import commit behind it until you link
  it once: `git fetch xbin-deploy && git merge --allow-unrelated-histories
  import/main`. From then on the command works as in a folder xbind
  filled ([imported-tiles.md](/docs/imported-tiles.md#making-an-existing-tile-follow-a-repository)).
- Credentials are your git's — ssh agent, credential helper. bx never
  asks for one, keeps one or puts one on a command line, and refuses an
  address with one in it; without a terminal, git is told not to prompt.
  It all runs as plain git in your environment.
- **What it takes on trust** (D293). The work tree is shared with the
  tile's other writers and its agents, and the commits go out with *your*
  credentials, so:
  - an import commit is one **as xbind makes them**: it carries the
    trailers, has at most one parent, and that parent is an import commit
    too, down to a commit without parents. A commit that merely carries
    the trailers is one of the commits to send, and the output says so
    (`Note: 1a2b3c4 … carries an import's trailers … but is not an import
    commit xbind made`);
  - the destination is printed before anything is pushed (`Destination:
    github.com/acme/tiles, branch xbin/calendar`), and checked against
    what xbind says the tile follows — the one thing xbind is asked (`GET
    /imports?tile=`, a read). **When the import commit names another
    repository than the tile follows, or the tile follows none now (after
    Stop following), nothing is dialed or pushed until you name the
    destination with `--to`, `--yes` or not** (exit 3; the message gives
    both addresses). With `--to`, the version is read from there too.
    When xbind can't be asked — no daemon in reach, an older one — the
    import commit's word is taken; `--patch`, which dials nothing, never
    asks;
  - nothing the work tree's `.git/config` names runs: every git run there
    has the file-system monitor and hooks off, and `git status` runs
    without the content filters that file defines (yours, from your own
    git configuration — git-lfs — stay).

**`bx import upstream --new-folder <folder> --to <address>`** — putting a
tile that isn't imported into a repository as a new folder (a monorepo's
`tiles/calendar`, say), so the tile can then follow that repository
(D292). Run it in the tile's terminal; the work tree is the tile's own
git repository, with no import commit behind HEAD.

- It reads the head of `--onto` (default the repository's default branch)
  shallowly and replays the tile's **whole history** on top of it: each
  commit's tree is that head's tree with `<folder>` set to the commit's own
  files, so the first commit adds the folder and nothing else of the
  repository changes. A linear history goes one commit per commit, authors,
  dates and messages kept; a history with merges (a template's, say) goes
  as one commit holding HEAD's files, whose message lists the subjects, and
  the output says so; `--squash` asks for one commit anyway (a long or
  messy history). A repository with no commits at all gets the tile's
  history as its first.
- Pushing, `--branch` (default `xbin/<tile>`), never forcing, the
  question or `--yes`, the pull-request page, `--patch` (a series that adds
  the folder, made without reaching the repository) and `--dry-run` are
  as above, with the same exit codes.
- After the push it prints the next steps: merge the branch, tag a release
  (`<folder>/v1.0.0`, or `v1.0.0`: an import follows the repository's
  version tags), then make the tile follow the repository with
  `bx import attach <host/owner/repo/folder>`.
- Refused, each with a sentence: no `--to` (unless `--patch`); a folder
  that isn't a clean relative path (`..`, `.`, `.git`, a leading `/`, an
  empty part); a folder the branch already has (to send changes to it, the
  tile must follow that repository first); a work tree that *was* made
  from an import (plain `bx import upstream` sends its changes); no
  commits; uncommitted changes. Files git doesn't track and what it
  ignores are not sent, and the output names them.

**`bx vault set`** — with no value argument, reads the secret from stdin
(so it stays out of shell history):
`pass show imap | bx vault set apps/email imap-pass`.

**`bx vault unseal`** — prompts for the passphrase without echo (or reads it
piped). First run **creates** the encryption barrier and encrypts existing
plaintext; later runs unlock it after a restart. This is how you bring an
env-less production instance online: boot leaves the vault locked, then an
admin unseals once after login (the admin tile's vault tab does the same
in the UI). `bx vault rekey` changes the passphrase (re-wraps the data key —
nothing re-encrypted). `bx vault status` reports the mode
(unsealed / sealed / plaintext / unconfigured); the boot modes are in
docs/auth.md §vault.

**`bx doctor`** — checks: xbind reachable; manifest parse errors;
directories not registered as tiles for their storage names (the alerts of
kind `tile-name`); dangling `deps`; `expose` without `API.md`; roles without descriptions; ownership/org
sanity (orphaned owner entries, admin-less or member-less orgs, allowance
entries that can never match, dead defaultTiles/share patterns); network
sets (unknown attachments, rules that can't parse, orgs granted HOST
networking, inert net bindings); chrome requests no admin approved (those
tiles run sandboxed) and approvals naming no component; tiles whose name
holds `+` (which can't get deployments; no new name may hold one); go.work
ownership; Go tiles that build with older dependency versions since each
builds with its own `go.mod` (D166), with the `require` lines that keep what
each had and what changed (admin credentials: `GET
/api/xbin/go-build-versions`; a dismissed one is a note, as is a tile the
check couldn't compare — [the migration
note](/docs/changes/2026-09-30-go-build-workspace.md)); strict tile asset gating (tiles whose absolute `/c/` URLs, `inject:false` or escaping symlinks
the strict modes refuse — from `GET /api/xbin/tile-assets`; under the
default legacy mode these are what the coming enforcement will refuse);
partitioned tiles holding a grant on another partitioned tile's people's
data, with whose data their code reaches and how many people used each edge
in 30 days (admin credentials; [partitions.md](/docs/partitions.md));
how near the server is to its ends, as xbind counts it (admin credentials:
`GET /api/xbin/capacity`, [the server's
figures](/docs/protocol/runtime.md)): `✗ capacity: …` for each figure that is
at 80 % of its limit now (FUSE mounts, the backends' memory, people's instances
where an admin set how many may run), with the numbers and what can be done;
`! capacity: …`, a warning that is never counted as a problem, for one that was
in the last 30 days, with the time; and one `✓` line with the others;
the host kernel in one line, as xbind reads it on the host (admin
credentials: `GET /api/xbin/runtime`'s `host.hostKernel`): `! host kernel
<release>: reboot pending: <what says so>` when a newer kernel of its kind
is installed, `/run/reboot-required` exists or its modules are gone — a
warning, never counted as a problem — `✓ … no reboot pending`, or `· …
reboot state unknown: <why>`; installed kernels only, never updates not yet
installed ([isolation.md](/docs/isolation.md), "Host kernel");
the tiles whose backends use what the next release refuses them, all in one `!`
line that is never counted as a problem (admin credentials: `GET
/api/xbin/runtime`'s `refusedNext`; [the migration
note](/docs/changes/2026-12-30-kernel-interfaces.md));
host inotify budget; toolchains present for the runtimes in use.
Run it first when something "doesn't reload".

**`bx chrome`** — trusted workspace chrome ([auth.md §Who is
calling](/docs/auth.md), D118). A tile whose xbin.json says `"chrome": true`
runs unsandboxed — with the session cookie, acting as whoever opens it —
only once a workspace admin approves it; until then it runs sandboxed.
`bx chrome` lists every tile that asks and every approval, with its state;
`approve <tile>` needs a component at the path; `revoke <tile>` withdraws an
approval (also a removed tile's). Admin credentials (`GET`/`PUT
/api/xbin/chrome`). Approving a tile trusts every writer of it — its
terminal users and their coding agents — as much as the shell.

**`bx llm`** — the workspace's LLM connector (D226,
[llm.md](/docs/llm.md); routes: [protocol/llm.md](/docs/protocol/llm.md)).
`bx llm` prints it as you meet it: whether you may call it and at which
URL, your quota's limits with what is used and when each resets; for a
workspace admin also the upstreams, default models, aliases and switches
(`bx llm sessions` sets the three for coding agents and terminals:
[llm.md](/docs/llm.md) §Coding agents and terminals),
each marked `[set by your host]` when the host's deployment file
(`XBIN_LLM_CONFIG`) holds it — changing one of those is refused (409).
`upstream add <name> <base-url>` adds a provider (an OpenAI-compatible API,
with or without `/v1` in the URL) and asks for its key without echo; pass
`--key-file <f>` or `--key-stdin` in a script, `--no-key` for a server that
takes none. A key is never taken from the command line (it would stay in
the shell's history and show in process listings): `--key` is refused.
The key is stored in xbind's vault and never printed again: the listing
shows its last four characters. `upstream set --url` to another scheme,
host or port removes the stored key unless the same command gives one — a
key is only sent to the address it was set for — and prints a note. `--models a,b` limits what the upstream offers
(`--any-model` on `set` lifts the list: its own `/models` and any name pass
through); `--private` marks it for org constraints; `--price
gpt-5=1.25:10:0.125` prices a model in USD per million input, output and
cached-input tokens (`--price '*=5:15'`: every model without a price of its
own). `--reasoning 'deepseek*=deepseek'` describes a model's (or a
family's) reasoning effort with a preset — `openai`, `toggle`, `deepseek`,
`none` — or with the levels it takes, `--reasoning
'z-ai/glm-5.2=none,medium,high,xhigh/high'` (`none` among them: it can be
turned off; `/high`: its default), and `--reasoning <model>=-` forgets it
([llm.md](/docs/llm.md) §Reasoning effort); `bx llm` lists an upstream's entries and `bx llm
models` each model's "Reasoning: Low · High · Max (default High; can be
off) · from the upstream" — or, for a model xbin's table knows on an
upstream that is not its maker's API, "not described — xbin knows the
maker's levels: …" with the `--reasoning '<model>=maker'` that adopts them
(the record `/xbin/llm`'s *Use these* stores: the maker's levels, default
and aliases). `--window gpt-5=1048576` (or `256k`, `1M`: thousands and
millions; `'gpt-5*=…'` a family) sets a model's context window for a
provider whose model list says none, or says it wrong — it wins over the
provider's, and the workspace agent sizes its conversations by it — and
`--window <model>=` removes it; the others stay (1 024 to 100 000 000
tokens; [llm.md](/docs/llm.md) §Context windows). `bx llm`
lists an upstream's windows ("window gpt-5: 1048576 tokens"); it
also says which models a translated call no longer sends their reasoning
back to (their upstream refused it); `upstream replay-reset <name>
[<model>]` sends it again. `upstream test <name> [<model>]` makes the smallest call through it —
metered to you, held by your quota, refused while the connector is off —
and exits non-zero with the provider's message when it fails. `default set <model>` sets the model of a call that names
none (`xbin/default`); `--role agent|harness|<any>` sets `xbin/<role>`.
`alias set <alias> <model>` maps a name clients send (`'*'`: every name
nothing else resolves). `people everyone|admins|nobody` says which
signed-in people may call directly — tiles are admitted by binding their
slot: `bx bind <tile> <slot>=xbin:llm`. `concurrency <n>` sets how many
calls one caller may have in flight (16 unless set). `hold <seconds>` sets
how long a call that meets a short-term rate limit — the provider's, or
its caller's calls in flight at that cap — is held and tried again before
it is refused (180 unless set, at most 600; `off` refuses at once, as
before D333; `default` goes back to 180). `usage` prints the counters per day
(`--month`: per month): your own, or — a workspace admin — everyone's,
narrowed with `--user`, `--component`; a `+` after a cost means some calls
used a model without a price. `quota set` takes a target (`default`: each
person; `workspace`: everyone together; `user:<id>`; `org:<id>`) and limits
as `tokens/day=2M`, `tokens/month=…`, `cost/day=…`, `cost/month=…` (numbers
take `k`, `M`; `unlimited` lifts a limit) with `action=stop|warn`; `quota
show <user>` prints that person's limits as they stand. `--json` on status,
models, usage and quota show prints the API's answer.

**`bx push`** — phone notifications (D393; the routes:
[protocol/devices.md](/docs/protocol/devices.md) §Push notifications), what
the devices page's Phone notifications shows (`/xbin/devices#push`).
Every sentence it prints is xbind's own. `bx push` (or `status`) prints
whether push is on for the workspace and, when it isn't, why; then your
phones — each by the name of the device it signs in as (else its id), what
it takes, its last try, how many were sent and failed, and its last
result, with `[needs a new handle]` when the app must register again. For
a workspace admin it also prints the relay (and that the environment sets
it, `XBIN_PUSH_RELAY` with `XBIN_PUSH_RELAY_KEY`), the key's last check
or what the check found, the counts (sent, failed, held back, dropped)
and since when, how many phones the workspace has, and the last errors (when, who, which phone, what
happened). `bx push on` is `PUT /push/config {}`: the relay and key
stored before, else the default relay (`XBIN_PUSH_RELAY`); `bx push off`
keeps the key and every registration, so `on` brings them back with
nothing to do on the phones. Both are refused (exit 1, xbind's words)
when the environment sets the relay, and to anyone who isn't an admin.
`bx push test` sends you a test notification and prints each phone's
answer; it exits 1 when no phone accepted it, and with xbind's words when
xbind refused it (push off, no phone registered, every phone waiting for
a new handle). `bx push log` lists your last notifications, newest first:
when, from (a tile, `xbin`, your workspace agent), what happened, and on
lines of their own an alert taken back from your phone since and a phone
a send to several missed. `--json` prints the answer as xbind sent it —
for `status` `{status, config?}`, for `log` the log, for `test` its 202.
Against an xbind without `GET /push/status`, `status` and `log` say so
(exit 1); `on`, `off` and `test` work as its routes do — its test answers
only how many phones it queued for, and says so.

**`bx limits`** — tiles' resource limits (D203, [isolation.md §Resource
limits](/docs/isolation.md)): a tile's manifest asks for more memory, scope
disk or sandbox room than the defaults (`"limits"`, `vm` sizes), and an
approver decides — a workspace admin, or an admin of the owning org up to the
org's per-tile ceiling. `bx limits` lists the raised, pending and at-cap
limits you can see (`--pending`, `--at-cap` narrow it); `show <tile>` prints
each kind — effective, default, decisions, ask, usage and, for approvers, the
+25/+50/+100 % choices with whether each fits. `approve` grants the
manifest's pending asks (all, or the kinds named); `raise` adds a percentage
of the current limit (+50 % without one) or sets a size; `set` sets a value
outright; `reset` goes back to the default (the tile's managers may);
`dismiss` clears a cap hit for everyone. Kinds: `memory`, `disk` (the
scope's quota: name the tile that roots it, or `--scope <path>`; `--scope
workspace` for the workspace scope), `vm-memory`, `vm-vcpus`,
`sandbox-memory`, `sandbox-vcpus`, `sandbox-disk`. `--restart` restarts
the backend so a size that applies at its next start (a VM's) applies now;
`--force` (a workspace admin) grants past what fits. **`bx org limits
<org>`** prints an org's ceilings; `--set kind=size,…` and `--rm <kind>`
change them (`PUT /api/xbin/orgs/<org>/limits`). Every command exits 6
against an xbind without tile limits. The page `/xbin/limits` does the same
in a browser.

**`bx limits sessions`** — the limits on open sessions per person (D320,
[isolation.md §Sessions per person](/docs/isolation.md)): terminals and
agent sessions together. `bx limits sessions` prints each scope you govern —
the workspace's (a workspace admin: the limit for each person and the total,
with the use beside them) and each org's you admin (the limit for each person
on its tiles) — and in each the people with sessions open now or a limit of
their own: open, the limit that applies, and where it comes from (the
default, own, the org's); `--org <org>` narrows it to one org. Governing
none, it prints your own, as `mine` does; `mine --tile <t>` adds whether a
new session there would open, and the refusal's words if not. `per-person
<n>` and `total <n>` set the workspace's (`--org <org>`: the org's for each
person on its tiles; total is the workspace's alone), `person <user> <n>` a
person's own limit (with `--org`, on that org's tiles); `default` (or
`none`) goes back to the default — an org's: none. n is 1–1024. A lower
limit ends no session. Every command exits 6 against an xbind without
session limits (`GET`/`PUT /api/xbin/limits/sessions…`).

**`bx org agents`** — org constraints on agents (D229,
[auth.md](/docs/auth.md) §Agent constraints). `bx org agents <org>` prints
an org's rules; a flag sets one and leaves the others
(`PUT /api/xbin/orgs/<org>/agents`): `--workspace-agent on|off`,
`--harnesses any|none|claude,codex`, `--models
any|private|none|local,hosted/small`, `--web ask|allow|never` and `--mcp
any|listed|org|never` (what a workspace agent's conversation that holds the org's data
may do on the web and with MCP servers, D239, D240; printed when set). `--pin` reads and sets the rules a workspace admin
pins on the org instead (`…/agents/pin`): its own admins narrow below
them, never loosen them. With no org it reads and sets the workspace's
bounds (`/api/xbin/agents/policy`), which also take `--credentials
own-first|connector-first|connector-only`. An org's list must sit within
its pin and the bounds. A `models` rule other than `any` also makes agent
sessions on the org's tiles run on the LLM connector only. `bx agent connection --model hosted/big` prints what a workspace
agent session with that model is connected to — the totals, then each org
and tile with its state and the reason it is blocked; `--orgs` and
`--tiles` are the session's scope, `--what-if <model>` adds what a model
change would connect and disconnect. `--json` prints the API's answer.
Exits 6 against an xbind without agent constraints.

**`bx policies`** — an alias, kept from v0.3.66: the partitioned tiles'
two switches are workspace settings since D180 (**`bx settings`**, below).
Every invocation it took still works the same — `bx policies` prints the
two switches (`--json`: the `GET /api/xbin/workspace-policies` answer, the
alias route), `bx policies set partition-consent|credential-reset-confirm
on|off` changes one (admin) — and each prints one line on stderr pointing
to `bx settings`.

**`bx partition switch|keep <tile>`** — decide a partition mode switch
request ([partitions.md §The mode](/docs/partitions.md)): a tile that holds
data whose code asks for another `partition` is paused until a tile manager
— the tile's owner, an admin of its owning org, or a workspace admin, with
bx on the root token or their own login (a tile's terminal can't decide) —
does one of two things. `keep` records "keep the current mode": the tile
runs again at once and nothing is deleted (the code keeps asking, and
`switch` stays possible). `switch` first shows what it deletes — data
namespaces, people's partitions, vault keys, registrations, bytes and backup
keys — and what it keeps, then asks for the tile's path (`--confirm <tile>`
answers without asking; `--dry-run` only shows). It then deletes the tile's
data and takes the mode the code asks for; everyone whose partition was
deleted is told. Adding `"global"` to a partitioned tile deletes nothing;
removing it deletes only the global instance's data and the shared
resources. A switch to user partitions needs xbind's `--isolate`; if the
tile binds sandbox managers that don't keep people apart (their hello lacks
`partitions`), it is refused unless `--yes`. Both read the request from the
tile's `/components` row and send it back, so a request that changed
meanwhile is refused rather than decided blind. They exit 6 against an
xbind without partitioned tiles (one older than them: its rows carry no
partition and it lacks the route). The typed confirmation's prompt goes to
stderr, so `--json` keeps stdout to the JSON answer.

**`bx partition mail ls|ack`** — partition mail
([partitions.md §Partition mail](/docs/partitions.md)) from where it is
read: in your terminal on a partitioned tile, your partition's inbox (the
terminal's credential is your partition's); in the tile's root terminal
(or an agent session acting as global), or with the global instance's
backend token, the global instance's. `ls` lists the waiting items, oldest
first, one row each (`--limit`, default 100; when more wait it prints the
`--after <id>` to read on with; `--json` prints the answer); `ack <id>…`
removes items. Nobody else reads an inbox: an admin's login or the root
token gets 403. It exits 6 against an xbind without partition mail.

**`bx partition consent|ledger`** — calls between partitioned tiles
([partitions.md §Calls between partitioned tiles](/docs/partitions.md)).
While the workspace setting `partition-consent` is on (`bx settings`), a
partitioned tile reaches your data in another partitioned tile only once
you allow it: `bx partition consent <from> <to>` does, `--revoke` takes it
back (at once: `<from>`'s backend instance of you is stopped; it says so
when there was nothing to take back), and `consent ls` lists your consents
and the edges you were asked about. Both are your own acts: bx with your
login, never a tile's terminal. `bx partition ledger` prints your
partitions' egress ledger — per day, how often each of your partitions
called or reached another tile, never what it sent — for one tile or all
(`--days`, default 30); with a tile, its managers also get its totals
(personal tiles unnamed), and admins every person's totals. Both exit 6
against an xbind without them, naming the route it lacks.

**`bx partition ls|stop|reset|purge|limits|share-log|credential|reviewed`** —
operating people's partitions ([partitions.md §Operating people's
partitions](/docs/partitions.md)). `ls` lists the partitioned tiles (and
your partition of each), or one tile's partitions: yours; totals for its
writers and managers; every person's metadata for admins (never what a
partition holds), its orphans and its trust warnings. `stop` stops a
partition's instance — yours by default, anyone's (`--user`) for a tile
manager or admin; its data stays. `reset` deletes a partition's data —
yours, or anyone's for an admin, who tells them — after you type
`<tile> user:<id>` (`--yes` answers for you); its backup keys are erased.
`purge` (admin) deletes orphaned partitions — their person deleted, their
tile removed — now instead of 30 days later: without `--yes` it lists what
it would delete (and exits 1), `--partition <id>` picks one. `limits` shows how
many of a tile's people run at once and how many there is memory for, and what
each may keep; `--max-running n` sets a number in memory's place (0 clears it)
and `--partition-bytes n` each partition's byte ceiling (admins; a tile manager's
only lower their tile's). `share-log` lets the tile's managers and admins read
your partition's backend log for `--days` (1–14, default 7; they read it
with `GET /api/xbin/logs?component=<tile>&user=<id>`), `--stop` ends it. `credential` answers a
sign-in link, password or SSO email an admin made for you while the
workspace asks people first (`bx settings`: credential-reset-confirm);
`bx partition ls` prints the ones waiting; a link already used answers
"already effective". `reviewed <tile> on|off` (admins) sets the tile to run
reviewed code only: its primary and every provider bound to it must be
protected, and stay so while it is on. All are your own acts — bx with
your login or the root token, never a tile's terminal — and exit 6 against
an xbind without them. In a partition's terminal, `bx status` prints
`partition: user:<id>` and `bx logs` reads your partition's own log
(`--global` there reads the global instance's if you can change the tile's
code: write level on it); elsewhere `bx logs <tile> --global` reads a
partitioned tile's global instance's log and `--user <id>` a person's partition's log while they
share it (both from xbind).
`bx doctor` reports tiles waiting for a mode decision, partitioned tiles
without `--isolate`, who can change a partitioned tile's code while it runs
live, its global binds, tiles bound to one without a global instance,
sandbox managers that don't keep people apart, files the tile's own
repository doesn't track (xbind lists them, with a confined git), caps its
people's partitions met in the last day, and orphaned partitions (with the
`bx partition purge … --partition <id> --yes` that deletes each).

**`bx settings`** — the workspace settings (D175, D180): every
workspace-wide switch an admin sets, the same ones as the admin console's
workspace → settings tab, grouped by topic. `bx settings` prints them
(`--json`: the `GET /api/xbin/workspace-settings` answer); `bx settings
set <name> on|off` changes one (`true|false` too; several pairs set
several at once), and so does the flag form `--<name>[=true|false]` /
`--no-<name>` (`--base-auto-update=false`, `--no-base-auto-update`, as
before). Reads need any credential — the partitioned tiles' switches a
person's (their session, or a terminal or agent session they drive) or an
admin's; other tile code doesn't see them — and a change is an admin's.

- **Terminals — `base-auto-update`**, on by default: a tile's terminal
  layer built on an older base image moves to the current base at its next
  session start: everything outside the workspace files and `$HOME` is
  reset, for good (installed packages, `/etc`, `/var`, `/opt`…, a VM
  terminal's disk), and a running terminal keeps its base until it ends
  ([09-terminals.md](/docs/overview/09-terminals.md) §Base images). Off, a
  layer stays on its base and the terminal window offers the update.
- **Partitioned tiles** (tiles where each person has their own data;
  PD-55), both off by default, changing nothing for tiles that aren't
  partitioned: **`partition-consent`** — ask each person before another
  partitioned tile uses their data ([partitions.md §Calls between
  partitioned tiles](/docs/partitions.md)); **`credential-reset-confirm`**
  — a sign-in link, password or SSO email an admin sets for someone who
  holds partitions works only after they confirm, or 24 h after they're
  notified.

Against an older xbind bx reads what it has: v0.3.66 keeps the partitioned
tiles' switches at `/workspace-policies` (bx reads and sets them there),
an xbind before partitions has none, one before D175 no settings at all —
each group says so.

**`bx fix assets`** — the codemod for strict tile asset gating
([auth.md §Tile asset gating](/docs/auth.md), [elements.md §Asset
URLs](/docs/elements.md)). It rewrites a tile's absolute `/c/` URLs in HTML
attributes (`src`, `href`, `srcset`, …), `<style>`/`style=""` and `.css`
files (`url()`, `@import`), the document's own import map, and module
`import` specifiers to **relative** URLs — which resolve to the very same
path in every mode, so the tile loads exactly what it loaded before, now
with a credential. It never edits other JavaScript strings, references to
workspace chrome, or documents that set their own `<base>`: those are
listed under "needs a look" with what to do. Dry run by default (prints
`file:line:col  old → new`); `--write` applies (atomically, refusing files
that changed since the scan). The tile defaults to the terminal's own; the
files are found under the workspace root, in the tile's terminal from the
working directory up, or at `--dir`. Symlinked files are fixed at their
target.

**`bx agent`** — drives an **agent session** (docs/overview/09-terminals.md
§Agent sessions): `run` opens one on a tile (inside a tile's terminal the
tile is implied and the terminal's own token is accepted for it — not
inside an agent session's sandbox: an agent's token opens and drives no
agent session, D97; the session then has no more than that terminal: its
network scope unless `--net` names a narrower one, no GPU it hasn't, and
at most 31 such sessions open per terminal, 32 started a minute — past
either the command fails with the 429's reason), sends the
prompt and follows the stream until the turn ends — exit 0 on `end_turn`,
3 on a refusal or error, 130 when cancelled. Kill the client any time: the
session keeps running, `bx agent attach <id>` replays it from the start
(`--since <seq>` from a cursor) and continues live, also in the session that takes
its place when it is opened again (more tiles, another sign-in). A permission request
prints as a block naming the answer command — `bx agent permit <id> <pid>
once|always|deny` — and, when stdin is a terminal, a line `a` / `s` / `d`
answers the latest one. `always` is **allow for the session**: later
requests of the same kind and title are answered automatically; nothing is
written to `xbin.json`. Any of the request's own option ids works as the
answer too. A **plan approval** (Claude's "Ready to code?") prints the plan
and its choices — they are modes ("Yes, and use auto mode", "No, keep
planning"), so answer with an option id (`a` / `d` still work); it is never
remembered for the session. A **question** from the agent (Claude's
AskUserQuestion) prints with its fields; it is answered in the Agent tab (or
`POST …/elicitations/<eid>`, docs/protocol/agents.md). The agent authenticates from its `$HOME` — the same
per-user home a shell terminal gets — so a `claude auth login` (or `codex
login`, `opencode auth login`, …) done once in a shell terminal, or the
Agent tab's guided sign-in (a link and a pasted code, D178), signs the
agent in on every tile; no per-tile API key, no vault. Bypass modes
(`bypassPermissions`, `agent-full-access`, `yolo`) are never defaults: pass
`--mode` explicitly. The agent's own settings — the model, the reasoning
effort, whatever it advertises — are shown on the `[ready]` line
(`[ready] mode default · model default · effort default`); pick one at
start with `--model sonnet` / `--option effort=high`, or change it mid-session
with `bx agent set <id> model sonnet` (applies to the next turn).
`XBIN_AGENT_PROVIDER` sets the default provider; without it `bx agent run`
names none and xbind starts the one a start that names none opens on —
your saved default coding agent, else xbin Agent where it can run, else
the first the tile offers (GET /agent/providers' `default`, D342; it was
`claude` before). A session's
transcript outlives it: once it took a prompt and ended (or the daemon
stopped), `bx agent history` lists it — `resumable` when the agent can reopen
its own session, else `read-only` — and `bx agent resume <past-id>
["<prompt>"]` continues it on the same tile (provider, mode and name carry
over; the agent replays the earlier turns first). The Agent tab shows the same
list under **Recent sessions**. `--tile` more than once opens **one session on
all of those tiles**, starting in the first ([several-tiles.md](/docs/several-tiles.md));
`ls` and `history` show its other tiles in the row, `--tile <one of them>` finds it,
and `resume` asks for the same tiles again. In a terminal it takes that session's own
tiles only: one on `apps/orders` alone can't start one that has `apps/shop` too (403,
"this session doesn't have that tile"). *Add tiles* in the tile's window can, and a `bx`
that is signed in as you.

**In a session on several tiles** (`$XBIN_TILES` is set) a command acts as one of
them, with its token: the tile it names, else the one the working directory lies in,
else `$XBIN_COMPONENT`, the first. `bx -t <tile> <command> …` names it where the
command has no place for one. In every other session the directory says nothing.
`bx token [<tile>]` prints the session's token for its tile, and outside a session on
several it is `$XBIN_TOKEN`.

**Icons** (`bx icon`; D368, [elements.md](/docs/elements.md#tile-icon),
[protocol/tiles.md](/docs/protocol/tiles.md#tile-icons)) — what xbind
makes of a tile's icon: `GET /api/xbin/tile-icon/check`, which draws the
icon when it isn't drawn yet. It prints the file found (`icon.svg` wins
over `icon.png`), `ok` with the icon's tag and how long making it took and
each size's bytes — or `no icon:` and why (an SVG's problem with its
line) — and the SVG's notes (text, images, scripts, another file's shapes:
drawn as nothing). A tile without either file gets the two files' rules,
the letter of the fallback it shows meanwhile, and where the brief for
drawing one is. Then what the design profile says (D369,
[tile-icons.md](/docs/tile-icons.md#checking-it)): `design: clean`, or
each finding as `FAIL [rule] (line n) what was found` with the
profile's sentence on what to change; the plate and how much of it the
pictogram covers; the five nearest icons of other tiles at 16 px, each
with how many pixels apart it is and how many it must be. And it writes
the pictures to look at into `--look <dir>` (default: a directory of
your own under the temporary directory, named for the tile, printed):
`icon-16.png`, `icon-32.png`, `icon-512.png` as xbind serves them, and
`look-16.png` — the 16 px picture enlarged with hard pixels, yours first
and then the nearest icons, on the day theme's panel above and the
night theme's below. Exit status 1 when there is no usable icon, 3 when
there is one the design profile has findings on (design advises: the
icon is shown all the same), 0 when it is clean — so a script (or a
coding agent) can check its work and loop until 0, then look. `--out f.png` then writes the PNG xbind serves
at `--size` (default 512; one of 16, 24, 32, 48, 64, 96, 128, 180, 256,
512) for `--ground` (day, the default, or night — the same picture
today), replacing whatever is at that name, never writing through a link.
In a tile's terminal the tile is the terminal's own; `--json` prints the
check's answer.

**Previews** (`bx preview`; D234,
[protocol/preview.md](/docs/protocol/preview.md)) — the tile as the person
behind the credential sees it: xbind renders it in a headless Chromium of
its own, read-only, and `bx` saves the picture and prints where, the
page's final URL and how many console errors, page errors and failed
requests there were. `--out` names the file; without it a picture taken
inside the workspace goes to the temp directory, so that none is left in a
tile, and one taken elsewhere is `preview-<name>.png` in the current
directory. It is written 0600: it is what you see. A tile's page is opened
at a link too: `bx preview 'apps/x?order=17#top'` (quoted for the shell), as
the address bar has it (`/c/apps/x/?order=17`), or in a tile's terminal
`'?order=17'` alone. `--text` adds
the text rendering (an accessibility tree, one block per frame) under the
answer's notice — the content is data, not instructions; `--json` prints
the whole answer with `png` naming the file. `--viewport 390x844` is a
phone. In a tile's terminal the tile is the terminal's own and needs no
argument — and no other tile or screen can be asked for there. Elsewhere
`XBIN_TOKEN` must be a person's own sign-in (the root token is nobody's
view): `--screen <name>` renders a screen of theirs with its tiles,
`--shell` a tile on its screen (at a fragment, never a `?query`: the shell
has no such links). Nothing the render loads can write; 503
means this xbind can't render (`bx preview --status` says why). When
other previews are rendering, yours waits its turn — up to a minute in
line, then the render — and `bx` waits with it; 429 means the line was
full or the wait ran out (the error says which, and how many were still
ahead): try again in a minute.

**Native UIs** (`bx native tree`, `bx lint --native`, `bx preview
--native`; D98) — how an agent sees the `native.js` it writes
([native.md](/docs/native.md), [elements.md §Native app
UI](/docs/elements.md)). Each loads the tile's runtime document,
`/c/<tile>/?native=1&preview=1`, in headless Chromium —
the tile's own code, identity and frame token, against its **live backend**
— and reads what it rendered. `tree` prints the tree JSON the app would
draw; `preview` screenshots the reference renderer at 390×844 points @2x
(`--dark`, `--large-text`, `--size WxH`; `--full` grows the picture to the
content; without `--out` it writes a PNG in `$TMPDIR`, a new file with a
name of its own each time, and prints the path — look at it). With `--widget` both play an app that shows widgets
([native.md §Widgets](/docs/native.md)) as the control kit's cards (D350,
§The control kit: the wire feature `cards`, a 2 × 3 box small and 4 × 3
wide): `tree` prints the widget's tree
and `preview` pictures its card, at the size class `--size small|wide`
names (default small; `--size small|wide` alone implies `--widget`, and
`preview` still takes `--size WxH` for the page). With `--card
<span>x<rows>` both draw the tile's card on a mobile screen (D348, D350;
[native.md §Mobile screens](/docs/native.md)): the box of that many columns
of the screen's grid and rows (1–8, or `auto`: the whole width, as tall as
its content up to 8 rows), cut from a phone's 390-point screen, or from a
screen `--width <pt>` wide (820 is an iPad: 8 columns) — the preview's
`&card=` and `&width=`. `tree` prints the card's tree, `preview` pictures
the card's body (the box under the 28-point title bar the app draws, its
content inset 8 points) with a margin of the page round it, and both say on
stderr when the drawn content doesn't fit the box. `--card` and `--widget`
are two ways to draw the card — for an app with mobile screens, for one
before them — so they don't go together. `lint` adds static checks
and reports:

- the entry exists (a broken `native` declaration in `xbin.json` is an
  error);
- every module of the tile's parses (`node --check`, when node is there)
  and every import resolves the way the runtime document resolves it
  (relative modules in the tile, `/vendor/…`, bare names through the import
  map), and something imports `/vendor/xb-native.js`;
- raw colours (`tone="#f00"`, `rgb(…)`, a `'#ff3b30'` literal in the entry)
  where the vocabulary takes tokens;
- the runtime's errors and diagnostics (unknown primitives or props, bad
  tokens, uncaught exceptions, a module that fails to load), page errors —
  the widget's included: lint renders it small, then wide, and a finding
  about it starts with `widget` (`widget-tag`: a primitive a widget may not
  use); `bad-action`, an action the runtime dropped because the app would
  refuse it, is an error;
- **the card**, for a tile with a `"mobile"` key (D348, D350): lint draws
  it at each box the tile declares — its proposed `card` size (else 2 × 3),
  then its `min` and `max`, an `auto` one last — resizing it in place as the
  app does when a person resizes a card (`xbin.native.on('card')`), and
  says per box (`card 2x3`) whether the content fits at the default text
  size (`ok … fits: 140 × 88 pt of content in its 167 × 104 pt box`) or is
  clipped (a warning, with both sizes — for `auto`, past its 8 rows), and
  whether the card ended in a `cardState` (`error` warns). A tile with no
  `"mobile"` key keeps the two widget size classes;
- **actions the app would refuse** (D350, [native.md
  §Actions](/docs/native.md)): every `action` of the card's and the
  screen's trees (each `kv` row's too) is checked as the app checks it,
  with the workspace's tiles — a call to a nested tile's API, say, which
  the runtime can't know — and a refused one is an error naming the node's
  key, its primitive and why (`card action refused: <button "Reset">
  action: call.path …`);
- how long the first tree took (after about 6 s without one the app says
  "Still loading" and offers the web page; an app before D348 fell back to
  it after 5 s), the tree's size, and which app revision each primitive and
  feature flag needs;
- the manifest's `"mobile"` key (D348): a part xbind left out is a warning
  (`mobile: …`), and the card entry's imports are checked like the entry's;
- the tile's pack (D349, [native.md §Packs](/docs/native.md)): its files and
  size, each file it skips (a warning, with why: it loads by URL, uncached;
  one the card entry loads says so) and each `import()` it couldn't follow
  (name its targets in `"mobile": {"files"}`) — from an xbind that serves
  packs. A card entry the pack doesn't hold, or doesn't name as its
  `screen`, is an error: the app can't keep the card on the device (the
  headless run still goes ahead).

With no tile, `lint` checks every native tile and ends with the
workspace's **native coverage** (which tiles have a native UI, which render
cleanly, which are web only). It exits 1 on any error; `--json` prints the
report as JSON. The headless run needs `node` and Playwright's Chromium —
the terminal rootfs has both; elsewhere `npm i -g playwright && npx
playwright install chromium`, or `PLAYWRIGHT_DIR` naming a directory whose
`node_modules` has playwright. Without them `tree` and `preview` fail with
that message and `lint` keeps its static checks (`--static` asks for just
those).

`--data` replays a fixture instead of the live backend — a `data.json` (or
a fixture directory holding one, plus an optional `steps.json`), the format
the xbin repository's native fixtures use: `routes` maps `"METHOD
/path?query"`, `"METHOD /path"` or `"/path"` to a response `{status?, json |
text | sse: [{event?, id?, data}], headers?, delay?, error?}` (an array
answers successive calls in turn), and those routes answer the tile's
`/api/` calls — written for the fixture's `self` (default `apps/tile`), they
also match `/api/<tile>/…`; an unanswered call gets a 404 and is reported.
`now` (ms since the epoch) pins the clock, `tz`/`locale` set the browser's.
`--steps` (or the data's own `steps`) then drives it, naming nodes by the
keys `bx native tree` prints: `{"tap": key}`, `{"input": [key, value]}`,
`{"event": [key, type, payload]}`, `{"wait": ms}`, `{"visibility": …}`,
`{"resolve": [id, value]}`, `{"widgetSize": "wide"}` (a `bus` step is
skipped with a warning); `"target": "widget"` on a `tap`/`input`/`event`
step acts on the widget's tree. Steps
work without `--data` too, and against the live backend they are real
actions — a tap on "+1" increments the counter. Credentials: bx lends its own (the terminal's `XBIN_TOKEN`, or the
owner token on the host) only to the tile's document and files; the tile's
code talks to xbind with the frame token that document was minted, exactly
as in the app, and never holds bx's token. Several tiles in one run (`lint
--native` with no tile, or naming several) run one after another, each in
a browser of its own behind a proxy that lends to that tile alone — one
tile's page can't reach another's document with bx's credential. So a tile's terminal previews
that tile with its live data; another tile opened from there loads without
a frame token (one is minted only for the tile itself or a human), so its
API calls fail — give it `--data`, or run bx on the host.

```sh
bx lint --native                          # the workspace: problems + coverage
bx native tree apps/counter               # what the app would draw
bx preview --native apps/counter --dark --out /tmp/counter.png
bx preview --native apps/counter --data fixtures/busy.json --out /tmp/busy.png
bx native tree apps/counter --widget --size wide   # the widget, wide
bx preview --native apps/counter --widget --out /tmp/counter-card.png
bx native tree apps/counter --card 2x3             # its card on a phone's mobile screen
bx preview --native apps/counter --card 4xauto --width 820 --dark --out /tmp/card-ipad.png
```

**`bx logs`** — of the tile it names, else of the terminal's own, as every
command. It reads `.xbin/log/<compkey>.log` directly where it can see
it; in an isolated terminal, where `.xbin` is masked, it streams `GET
/api/xbin/logs` instead (the whole log up to 1 MiB; `-f` the last 64 KiB,
then everything appended). Each backend generation is delimited by a
`--- gen N start …` line, and a failed deploy of a checkpoint by
`--- deploy of c:<id> failed <time> ---` followed by the compiler output.
That file is `main`'s log. Another tile deployment's log is xbind's own:
`bx logs apps/crm+dev` (or `--deployment dev`; in a terminal that targets a
deployment, `$XBIN_DEPLOYMENT` is the default) streams it from `GET
/api/xbin/logs?deployment=`, and the output names it. `bx status` takes the
same `+<name>` and `--deployment`, and prints a `deployments` line for a tile
that has any. bx sends `<tile>+<name>` as the tile and `deployment=`, never
as one query value (a `+` in a query string reads as a space); a tile whose
own name holds `+` (created before `+` was refused in tile names) is read by
that name when it sits in the workspace, or when no deployment answers.

## Tile deployments: live reload, deploy, promote

The commands of [tile-deployments.md](/docs/tile-deployments.md): pausing a
tile's live reload, Reload now, resuming, a tile's named deployments,
deploying a checkpoint, promoting, rolling back, and what tile managers
decide. `<tile>+<name>` works wherever `<tile> <name>` does.

```sh
bx live-reload                      # where this tile's saves go
bx live-reload pause                # the target keeps the code it runs; saves stop reaching it
bx live-reload now                  # ship the work tree once to where live reload last was; it stays pinned
bx live-reload resume [--to dev]    # a deployment follows every save again
bx live-reload attach --to dev      # while live reload is on: move it to dev (the one it leaves is pinned)
bx deploy --to dev                  # a fresh checkpoint of the work tree onto dev
bx rollback --to main               # main's previous checkpoint from its deploy log
bx rollback apps/crm --to main --checkpoint c:1e9d0aa
bx promote dev main                 # main gets exactly dev's code; its data stays
```

```
bx deployment ls [<tile>]           what each deployment runs, its status and data, "← this
                                    terminal"; no tile and no $XBIN_COMPONENT: every tile with
                                    deployments
bx deployment add [<tile>] <name> [--from work-tree|primary|c:<id>] [--seed] [--attach]
                  [--branch <b> | --new-branch <b>] [--other-branch]
                                    --branch: <name> requires branch <b>; --new-branch: create <b>
                                    in the tile at its HEAD, check it out, and require it
bx deployment branch [<tile>] <name> <b> | --clear
                                    the work tree's branch <name> requires, or none
bx deployment rm [<tile>] <name>
bx deployment primary [<tile>] --to <name>      (or: primary <tile> <name>)
bx deployment protect [<tile>] on|off
bx deployment seed [<tile>] <name> [--stop]
bx deployment reset [<tile>] <name> [--vault]
bx deployment vault-copy [<tile>] <name> --keys k1,k2 | --all
bx deployment set [<tile>] <name> [--deliveries on|off] [--always-on on|off]
                  [--mem <MiB>|default] [--pids <n>|default] [--disk <GiB>|default]
                                    the deliveries, always-on and limits routes, in that order,
                                    stopping at the first refusal; --json prints the last answer
bx deployment edge [<tile>] [<edge> read|block|inherit|default]
                                    no edge: the tile's edges (slot:<name>, grant:<target>),
                                    their policies, refused and clamped counts
bx deployment run-now [<tile>] <name> <job>
bx deployment log [<tile>] [<name>] [--limit <n>]
bx deployment diff [<tile>] [<from> [<to>]] [--stat] [--path <file>]
                                    from/to: a deployment, c:<id> or work-tree; defaults: the
                                    primary, and the work tree; --json is the --stat answer
bx status|logs <tile>+<name>        also --deployment <name>: that deployment's status or log
bx agent run --deployment <name> …  an agent session whose calls reach that deployment
```

- **Which tile.** The tile is the first positional only when the command has
  its full count of positionals; otherwise it is `$XBIN_COMPONENT`, the
  terminal's own. A positional containing `/` or `+` is always a tile ref, and
  `<tile>+<name>` also fills a missing `--to`. With neither, bx asks
  `which tile?` and exits 2.
- **Which deployment.** A read — `bx status`, `bx logs`, `bx deployment log`
  — on the terminal's own tile defaults to `$XBIN_DEPLOYMENT`, this
  session's target, and its output names the deployment (`apps/crm+dev`). A
  command that changes something never takes its deployment from a
  variable: `deploy` and `rollback` need `--to` (or the qualifier), and
  `promote` names both deployments.
- **Before acting**, every changing command reads the tile's state; if the
  operation isn't allowed it prints why and exits without sending anything.
  Then it sends a dry run of the exact request and prints the report —
  `Code`, `Data`, `Pauses`, `Affects` — naming the checkpoint it will ship.
  The request that follows carries that checkpoint, so what the report showed
  is what ships (a changed work tree answers 409 instead); onto a protected
  primary it also carries the state's `seq`.
- **Confirmation.** Guarded commands ask the operation's question
  (`Promote dev → main? [y/N]`) on a terminal: every code move onto the
  primary — `deploy`, `promote` and `rollback` to it, and `live-reload now`,
  `resume` or `attach` when they change what it runs — and `deployment rm`,
  `primary`, `protect`, `seed`, `reset`, `vault-copy` and `add --seed`.
  Without a terminal they need `--yes`, else bx prints the report and exits
  4: `--yes` is an agent's statement that the user asked, and it also sends
  the route's `confirm` token. Other changing commands print the report and
  proceed. `--dry-run` prints the report and changes nothing.
- **Waiting.** A code move waits for the deploy's result, printing each phase
  to stderr (`apps/crm: deploy 42 main c:7b19e02 … build … start … swap …
  ok (38s)`), for at most 20 minutes; `--no-wait` returns once the request is
  accepted. Commands that move live reload end by saying where saves go.
- **`--json`** prints the route's answer verbatim — the operation's `{state,
  deploy}` as soon as it arrives — as the only thing on stdout; the report,
  the phases and the result go to stderr, and the outcome is the exit code.
- **Assigned branches** (an xbind listing `branches/1`; bx refuses `--branch`,
  `--new-branch` and `deployment branch` against an older one, exit 1).
  `live-reload resume`, `attach` and `now`, `deploy` of the work tree and
  `deployment add` from it refuse a work tree on another branch than the
  deployment requires (the server's 409 names both); `--other-branch` takes
  the work tree's branch this time — kept, for resume and attach, until live
  reload moves or the branch changes again. `bx live-reload` and `bx
  deployment ls` show each deployment's branch and the work tree's
  ([tile-deployments.md](/docs/tile-deployments.md) §Assigned branches).
- **Imported tiles** ([imported-tiles.md](/docs/imported-tiles.md)). `bx
  deployment add <name> --attach` on a tile whose code is a git
  repository's fills the tile's folder first when it was never filled: the
  report's `Files` line says what it is filled from, `--dry-run` fills
  nothing, and a folder that holds somebody's files is refused (exit 3),
  naming them. Every command that would put other code on such a tile's
  `main` exits 3 with the server's sentence.
- **Tile managers' acts** (`primary`, `protect`, `seed`, `vault-copy`,
  `set`, `edge`) run from the host with the root token, or in a human
  session; never from a tile terminal. The root token is a person's
  credential, so `bx deployment protect apps/crm on` or `bx deployment
  primary apps/crm --to dev` on the host (the owner token, `.xbin/token`)
  passes the manager gate for every tile. From a tile's terminal — the admin
  tile's included — bx is refused (exit 3) and says to use the terminal
  window's Deployments panel as a tile manager, or bx on the host. Protection,
  reassigning the primary, deliveries and alwaysOn are also in the admin
  console's runtime → deployments tab ([auth.md](/docs/auth.md) §Tile
  deployments).

| Exit | Meaning | An agent reads it as |
|---|---|---|
| 0 | done: the deploy finished `ok`, nothing needed doing, a dry run, or `--no-wait` and the request was accepted | — |
| 1 | failed: a deploy that ran and failed (the deployment keeps its previous code), an invalid state, a network error, any other refusal | read the message, fix, retry |
| 2 | usage | fix the command |
| 3 | refused by authority or policy (HTTP 403, or a permission the state says is off) | not yours to do: tell the user who can (the message names them) |
| 4 | not confirmed: declined, or no terminal and no `--yes` | ask the user |
| 5 | still running when bx stopped waiting | check later with `bx deployment log` |
| 6 | this xbind has no tile deployments (`this xbind has no tile deployments (no /api/xbin/deployments); upgrade xbind`) | don't retry here |

Every other command keeps exiting 1 on any error and 2 on usage, but
those of [§Deleting a tile](#deleting-a-tile).

## Deleting a tile

A tile's managers — its owner, its org's admins, a workspace admin — delete
it in their own session: bx with a login, or on the host with the root
token. xbind refuses a tile's credential, a terminal's or an agent
session's token, cron, the bus, view-as and the workspace agent (403), and
bx prints its words as they are, exit 3. What deleting does, and what is
kept: [protocol/tiles.md §Deleting a tile](/docs/protocol/tiles.md).

```sh
bx tile delete apps/crm                  # the preview, then: Type the tile's path to delete it
bx tile delete apps/crm --yes apps/crm   # no question: --yes repeats the path exactly
bx tile deleted                          # the records you may restore (an admin: every one)
bx tile restore apps/crm                 # back in place; its bindings and grants re-applied
bx tile archive apps/crm --generate-password -o crm.tar
```

- **The preview first.** `bx tile delete` reads `GET
  /tiles/delete-preview` and prints what the delete does: every binding to
  the tile and of its own and every grant naming it, by name (all unbound
  and revoked, recorded, offered back on a restore), what stops (jobs,
  deployments), the people with an entry for it and the partitions it
  holds, its warnings (ARCHIVER, PUBLIC, PEOPLE'S DATA, IMPORTED, NO DATA OF
  ITS OWN, NEEDS AN ADMIN), the wipe date (absolute, and "in 7 days") and
  what is kept; a binding or grant only a workspace admin may put back
  after your restore is marked so on its line. A
  tile this xbind can't delete prints the refusal and exits 1 before asking
  anything. `--dry-run` stops there; with `--json` the preview is stdout.
- **Confirmation.** On a terminal bx asks for the tile's path, typed.
  `--yes <tile>` repeats it instead — an agent's statement that the user
  asked; a `--yes` that isn't the path is a usage error and nothing is
  sent. With neither a terminal nor `--yes`, bx exits 4 having deleted
  nothing. `--wipe-now` (a workspace admin) asks for the path a second
  time, saying that the data is wiped at once — no restore, no recovery
  archive, its archived backups unreadable; with `--yes` it sends the
  path as both `confirm` and `confirmWipe`.
- **Which record.** `restore`, `wipe`, `postpone` and `archive` take a
  record id (`d20261216T120000Z-0a1b2c3d`, from `bx tile deleted`) or a
  tile's path, which stands for that path's one record in state
  `deleted`; a path with several is a usage error listing their ids.
- **Restore re-binds.** After the restore, bx re-applies every binding
  and grant it offers, as you, through `POST /bindings` (`add`: one ref
  appended to the slot, with its host, zone or listen) and `POST /grants`,
  under their ordinary checks: one line each, `re-applied …` or `not
  re-applied: … — <the server's reason>`. An entry the offer says you may
  not re-apply (`may: false`) is never sent: it is listed as `left unbound:
  …` or `not granted again: …` with xbind's words ("needs a workspace
  admin: …" when an admin may), and is no failure; entries only a workspace
  admin puts back are listed as such. A row refused exits 1 once every row
  was tried — the tile itself is back. `--no-rebind` lists the offer and
  applies nothing.
- **Wipe and postpone** (a workspace admin). `bx tile wipe` says what is
  destroyed — its encryption keys and with them its data; its archived
  backups become unreadable; nothing restores it or downloads its archive
  afterwards — and asks for the path typed, or `--yes <tile>`; without
  either, exit 4. `bx tile postpone --days N` moves the wipe 1 to 30 days
  later; any other N is a usage error, sent nowhere.
- **The recovery archive.** `bx tile archive` asks xbind for a one-time
  link (60 seconds, single use, bound to bx's credential) and streams the
  tar to `-o <file>` — by default the name xbind gives, else
  `<tile-with-dashes>-<id>.tar`, in the current directory — through a
  temporary file beside it, renamed once whole: a download cut short
  leaves nothing (run the command again: the link is used). An existing
  file is refused unless `--force`. No flag takes a password on the
  command line: `--password-file <f>` (`-` reads stdin; one trailing
  newline is dropped) or `--generate-password`, which makes a 150-bit
  password (6 groups of 5 from `0-9a-z` without i, l, o, u) and prints it
  once on stderr — xbin does not keep it: store it then, or the archive
  can't be opened. The password goes in the request body only, never in a
  URL. `--gpg-key-file <f>` encrypts to an armored OpenPGP public key (an
  xbind that doesn't offer it: "this xbind does not encrypt to a GPG
  key"); `--mine` downloads your own partition of a partitioned tile.
- **`--json`** (every one but `archive`, whose stdout is one `wrote <file>`
  line) prints the route's answer verbatim as stdout's only content; the
  rest goes to stderr. `bx tile disable | enable` are `bx disable | enable`
  by another name.

| Exit | Meaning |
|---|---|
| 0 | done, or a dry run |
| 1 | refused by the server (its words), a preview's refusal, a re-binding not re-applied, a download that failed |
| 2 | usage: a `--yes` that isn't the path, `--days` out of 1 to 30, several records for a path, a password flag |
| 3 | refused by authority (HTTP 403): not yours, or not from this credential |
| 4 | not confirmed: mistyped, or no terminal and no `--yes` |
| 6 | this xbind doesn't offer the act yet: `this xbind does not offer <act> yet (update xbind)` |

## Unknown flags

A flag a command does not know is an error (`unknown flag --x`), so a typo
never turns into a positional argument or a silent no-op. Four commands
used to ignore unknown flags — `bx restore`, `bx backup-schedule`,
`bx builtin update`, `bx org add` — and for one release they print a
warning on stderr and carry on, so scripts get told before they break; the
next release makes them errors like every other command. A flag that
needs a value and is last on the line is `--x needs a value`, never a crash.

## Environment

| Var | Default | Meaning |
|-----|---------|---------|
| `XBIN_URL` | `http://127.0.0.1:8642` | xbind address |
| `XBIN_TOKEN` | (set in terminals) | bearer token — tile-scoped in terminals; the owner token on the host (`.xbin/token`) |
| `XBIN_WORKSPACE` | walk up from cwd to a dir with `xbin.json` + `.xbin` | workspace root |
| `XBIN_TILES` | (set in a session on several tiles) | each of its tiles and its token, as JSON (`""`: without the tile API); `bx` picks from it ([several-tiles.md](/docs/several-tiles.md)) |
| `XBIN_COMPONENT` | (set in terminals) | the terminal's tile: the default tile of `bx status`, `bx logs`, `bx live-reload`, `bx deploy`, `bx promote`, `bx rollback`, `bx deployment` |
| `XBIN_DEPLOYMENT` | (set in terminals that target a tile deployment other than the primary) | the session's target: the default deployment of `bx status`, `bx logs` and `bx deployment log` on the terminal's tile; unset means the primary. Never the target of a changing command |

**On the host** (a root/operator shell — not a xbin terminal) nothing is
injected, so `bx` reads the workspace **owner token** from `.xbin/token` — which
requires being able to read that 0600 file, i.e. run as root or the `xbin` user:

```
sudo -u xbin bx ls
```

It locates the workspace via `XBIN_WORKSPACE`, else by walking up from the
current directory, else the default `/opt/xbin/workspace`. A non-privileged user
can't read the token, so `bx` there stays unauthenticated (by design). To point
at a non-default listener, also set `XBIN_URL`.
