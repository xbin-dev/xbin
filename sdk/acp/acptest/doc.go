// Package acptest is a scripted ACP agent for testing ACP clients: it
// speaks ACP v1 over a reader/writer pair (or stdio) the way the real
// adapters (claude-agent-acp, codex-acp, gemini) do and plays a script
// chosen by words in the prompt. It is xbind's test agent (hack/fakeacp is
// `func main() { acptest.Main() }`, provider "fake" when xbind runs with
// XBIN_AGENT_FAKE) and a builder's: drive Serve over io.Pipe, or start a
// test binary as the agent (MainIfAdapter, Command).
//
// Scripts, by the first match in this order (a word matches anywhere in
// the prompt's text, a prefix only at its start):
//
//	mcp [<tool> <json>]  (a prefix; the prompt's first line) the MCP client of each server the
//	            session was given (session/new's or session/load's
//	            mcpServers): it starts it as an agent starts a stdio server
//	            (the command and args, exactly its env — none, as Codex),
//	            sends initialize (2025-06-18), notifications/initialized and
//	            tools/list, and tools/call with <json> when a tool is named —
//	            a tool call of its own then (title mcp__<server>__<tool>,
//	            rawInput <json>, completed or failed with the answer);
//	            a chunk a server: "mcp <name>: server=<its name> protocol=<rev>
//	            tools=<a,b> instructions=<n> | <tool>: [error ]<text>" (its
//	            first 4000 bytes; "mcp: no servers" when it has none)
//	mcp-instructions  the same client's first calls, and a chunk a server:
//	            "mcp <name>: instructions: <its instructions>" (the first
//	            4000 bytes) — what the server tells an agent at its start
//	mcp-cancel <ms> <tool> <json>  the same, its tools/call cancelled <ms>
//	            after it was sent (notifications/cancelled): "| <tool>:
//	            cancelled (no answer)", or "answered after cancel: …"
//	fakeacp-steps: <cmd> ||| <cmd> …  (anywhere in the prompt; the rest of
//	            that line) a coding agent's work in an asking mode: for each
//	            command an execute tool_call and a session/request_permission
//	            (once/always/no), then the command in a client terminal
//	            (terminal/create `sh -c`), its output and exit on the call.
//	            "always" asks no more this turn; "no" fails that call and
//	            ends the turn "denied step N"; a failing command ends it
//	            "step N failed …"; modes auto and yolo ask nothing. Ends
//	            "steps done: <the last output>"
//	ask-withdraw <file>  Claude's AskUserQuestion (a tool_call and an
//	            elicitation/create, one single-select) that the agent withdraws
//	            ($/cancel_request) once <file> — named after the word's last
//	            use — exists (polled; none named: at once): the call fails,
//	            then "withdrew the question"; answered first, as ask… below
//	perm-edit…  (a prefix) an edit tool_call (a diff for hello.txt) and a
//	            session/request_permission — skipped in modes auto and yolo;
//	            selected → the edit completes, "edited hello.txt"
//	todo…       (a prefix) three `plan` updates 200 ms apart (3 entries:
//	            pending → one in progress → all completed), then "todo done"
//	detach…     (a prefix; with --steer) a chunk "waiting for a steer", then
//	            nothing until a steer comes: the prompt is answered end_turn
//	            first, then the steer startedNewTurn (whatever idleBehavior
//	            it asked for), and the steered text's script plays as a
//	            turn of the agent's own, with no prompt to answer — codex-acp
//	            when a steer lands just after its turn ended (a detached
//	            turn: acp.DetachedTurn). session/cancel ends it as stall's
//	stall…      (a prefix) a chunk "stalling", then nothing until
//	            session/cancel (handoff and reattach tests)
//	cards…      (a prefix) one completed call of each kind — read, edit (a
//	            diff for hello.txt), delete, move, search, execute (terminal
//	            output + exit 0), fetch, think, other — then "cards done"
//	shots N     (a prefix; default 6) a coding agent checking its work by
//	            eye, N times: an execute call (bx preview --out shot-<i>.png,
//	            exit 0) and a read call of the picture completed with it as an
//	            image content block — 256 KiB of PNG bytes in base64, as
//	            claude-agent-acp answers a Read of an image — then "shots: N
//	            pictures"
//	media       (a prefix) an agent looking at pictures, one read call in each
//	            adapter's shape: Claude Code's (the picture in content and
//	            again in rawOutput), OpenCode's (a word and the picture),
//	            Codex's (a resource_link alone), xbin Agent's (its words
//	            alone), an SVG said to be a PNG, and a Task with two of its
//	            own; then "media: looked at them"
//	media big N KB  (a prefix) N such reads of Claude Code's, each a PNG of
//	            noise of about KB KiB (default 30 of 2048)
//	media relative (a prefix) a read of design/icon.png by that path alone,
//	            its answer words only: nothing says from which directory (one
//	            of a session's several tiles)
//	media json  (a prefix) a tool call whose arguments and answer are small
//	            JSON, one whose answer is long, and a read of a source file
//	workday N   (a prefix; default 40) a conversation that weighs what a day's
//	            work does: N steps of a message, a source file read, a
//	            command's output and an edit; every fourth looks at a
//	            screenshot of 1–2 MB, every twelfth is a sub-agent with
//	            twelve reads; then "workday: N steps"
//	steer…      (a prefix) a slow turn (ten ticks 200 ms apart) that reports
//	            each steer it received, then "steers: ‹a› | ‹b›" (or "none")
//	rpcerr      the prompt fails with -32603 "Internal error: this demo's
//	            request budget (300) is used up" and nothing else: the next
//	            prompt runs (a turn's error must not outlive it on a page)
//	fail        pushes _auth/status_update{kind:none}, then the prompt fails
//	            with -32000 (auth required) — a signed-out agent, as Claude does
//	crash       exits 3 mid-turn (Serve returns an *ExitError)
//	paras N     (a prefix) one agent message of N paragraphs, a chunk each,
//	            250 ms apart (a selection in the first survives the rest)
//	chatty N    (a prefix) an execute call whose output streams as N
//	            _meta.terminal_output_delta chunks back to back (the daemon
//	            coalesces them), then completes
//	recap…      (a prefix) an execute call (id "recap") whose output streams
//	            as two deltas, then ONE update that carries the whole output
//	            so far (terminal_output — with a first line no delta said)
//	            and a further delta (terminal_output_delta) at once, then
//	            exit 0 and "recap done": a tool record takes the whole
//	            output and then the delta
//	long N      (a prefix) N units back to back, a long transcript for the
//	            Agent tab's windowing (D124): a markdown message (heading,
//	            list, code fence), an edit tool_call carrying a ~30-line diff,
//	            its completion; every tenth unit starts with a thought.
//	            "long N write": each unit also writes its file<i>.go in the
//	            session's directory before its call completes (a burst of
//	            edits on disk, for the snapshots' queue)
//	burst       fifty one-character chunks back to back (the daemon coalesces them)
//	slow        ten chunks 200 ms apart (cancel lands mid-turn)
//	ask…        (a prefix) Claude's AskUserQuestion: a tool_call, then
//	            elicitation/create (form: a single-select with descriptions, a
//	            multi-select, each with its "Other" box, as claude-agent-acp
//	            builds it); accept → "answers: <content json>", decline →
//	            "skipped", cancel → the turn ends cancelled
//	subagent…   (a prefix) Claude's Task call: a tool_call (name Task, kind
//	            think, _meta.claudeCode.subagent) and, tagged with its id as
//	            _meta.claudeCode.parentToolUseId, the subagent's thought, a Read
//	            call and its text; then the Task completes with its answer
//	workflow [stall] [N]
//	            (a prefix) xbin Agent running a workflow of N agents (default 3):
//	            a tool_call (name workflow) and N updates back to back, each with
//	            the whole view (_meta.xbin.workflow) and the same in words as
//	            its content; then the call completes with the last view and
//	            "the workflow is done" — with stall it runs on, saying
//	            nothing, until session/cancel
//	think…      (a prefix) six agent_thought_chunks 300 ms apart, then a chunk
//	            "thought it through"
//	think long… (a prefix) a long thought: 200 agent_thought_chunks, a paragraph
//	            each, 100 ms apart (cancel ends it), then a chunk "thought
//	            long about it"
//	plan…       (a prefix) Claude's plan approval: an ExitPlanMode tool_call
//	            (kind switch_mode, the plan as text content + rawInput.plan) and
//	            a request_permission with its mode options (two allow_always)
//	            and _meta.permission.title "Ready to code?"; approve →
//	            "plan approved: <option>", reject → the turn ends cancelled
//	perm2…      (a prefix) two calls that ask at once, as Claude's parallel
//	            tool calls do: tool_calls t1 (run ls, execute) and t2 (rm -rf
//	            build, delete), then both session/request_permission
//	            (once/always/no; ids "perm2-<n>"), the second sent before the
//	            first is answered; the turn waits for both — an allow
//	            completes its call, no fails it, then "perm2: ‹t1's option›
//	            ‹t2's option›"; a cancelled one fails both and ends the turn
//	            cancelled; mode yolo skips the requests ("perm2: yolo yolo")
//	permset…    (a prefix) ten calls that ask at once: ten tool_calls
//	            (three "npm test", edits, other commands, a fetch, and
//	            "rm -rf build" whose request says _meta.permission
//	            defaultToNo with a description), then ten
//	            session/request_permission (once/always/no; ids
//	            "permset-<n>"), all out before any answer; "late <file>"
//	            adds an eleventh ("git status") once <file> exists. The
//	            turn waits for every answer, then "permset: ‹each option›"
//	            in order; a cancelled one fails them all and ends the turn
//	            cancelled; mode yolo asks nothing ("permset: yolo")
//	perm        a tool_call + session/request_permission (once/always/no);
//	            selected → the tool completes, cancelled → the turn ends
//	            cancelled; mode yolo skips the request
//	run: <cmd>  terminal/create `sh -c '<cmd>'` → "run: <output>", wrapped
//	            like a real adapter's shell call: an execute tool_call
//	            (rawInput.command) completed with _meta.terminal_output +
//	            terminal_exit (failed on a non-zero exit)
//	term        terminal/create `sh -c 'echo hi; printenv FAKE_API_KEY | wc -c'`,
//	            wait, output → a chunk "term: <output>"
//	llm-call T  (a prefix) one Chat Completions call to the LLM connector the
//	            agent's environment names (XBIN_LLM_URL, XBIN_LLM_KEY — what a
//	            host injects for acp.Fake's Connector), with T as the user
//	            message and FAKEACP_LLM_MODEL as the model: a chunk "llm:
//	            <the answer>", "llm: no connector" without the variables, or
//	            "llm: error <status> <code>"
//	printenv N  (a prefix) the agent's own environment variable N, as
//	            Claude Code's Bash tool (a child of the agent) prints it: an
//	            execute tool_call completed with the value as its text, the
//	            line "hook: N=<value>" on stderr, then a chunk "printenv: <value>"
//	spill N     (a prefix) the agent's variable N getting out by accident:
//	            chunks of five characters of it, a chunk with one character
//	            per line, an execute tool_call completed with its base64,
//	            the line "hook: <hex>" on stderr, then a chunk "spilled"
//	whoami…     (a prefix) a chunk "account: <token …last4 | home | none>":
//	            the sign-in a turn uses (--require-login's rules below)
//	env         a chunk "HOME=<home> key=<yes|no> settings=<~/.claude/settings.json
//	            via fs/read_text_file> model=<the model option>"
//	write       fs/write_text_file <cwd>/fake-wrote.txt
//	commands L  (a prefix: "commands " and a comma-separated list, "none"
//	            for none) advertises exactly those slash commands from now
//	            on (available_commands_update, as Claude Code's
//	            commands_changed does), then a chunk "commands: L"
//	(default)   one agent_message_chunk "echo: <text>" — plus, for a prompt
//	            with attachments, a description of each non-text block
//	            ([image <type> <n>B], [resource <name> <n>B], [file <name>
//	            <n>B] read from the linked path) — usage, end_turn
//
// A turn that ends normally reports usage and, the first time, a
// session_info_update title. After session/new the agent advertises three
// slash commands (review, compact, init). session/cancel ends the turn with
// stopReason cancelled. The session advertises modes ask and yolo and one
// config option, `model` (fake-default | fake-fast), settable with
// session/set_config_option (the response carries the refreshed list, and a
// config_option_update follows). It advertises promptCapabilities image +
// embeddedContext and loadSession: session/load replays one canned earlier
// turn ("resumed <id>" and the agent's echo) before answering.
//
// With XBIN_AGENT_MODE=analyst in its environment it plays xbin Agent's
// analyst mode instead (analyst.go, D356): initialize, session/new (the
// analysis in its _meta) and session/prompt only, the task played as a
// scripted analyst through the door named in session/new; with --trace it
// also keeps the analyses handed to it (_xbin/trace/keep, analyses,
// analysis) beside the session in the state folder.
//
// A start that fails (Main only): when $HOME/.fakeacp/start-dies exists the
// program removes it, waits FailStartAfter, writes its text to stderr and
// exits 1 before it answers initialize — once, as a coding agent that dies
// on its first start does (D315). A session's `run: <cmd>` can write it, so
// a UI test makes the next start fail without touching the host (its
// prompt must not hold a word that picks another script first: "fail",
// "crash", "perm"…).
//
// The flags (Options; unknown flags are ignored) change only what they
// name; without them every script above plays exactly as hack/fakeacp's did
// (testdata/golden):
//
//	--steer          advertises _meta.steering.supported and serves
//	                 _session/steering: during a turn → injected (the turn's
//	                 next chunk is "steered: ‹text›"); idle with
//	                 idleBehavior promptRequired → promptRequired; idle
//	                 otherwise → startedNewTurn (a turn answering "echo: ‹text›")
//	--auto-mode      the modes gain auto (between ask and yolo): auto skips an
//	                 edit's permission request and still asks for others
//	--require-login  signed in only while $HOME/.fakeacp/credentials exists
//	                 (read at start, after authenticate, and by a prompt while
//	                 signed out); signed out, a prompt pushes
//	                 _auth/status_update{kind:none} and fails -32000. The auth
//	                 methods become fake-login (terminal, args ["login"]),
//	                 fake-api-key (_meta["api-key"]) and fake-device (a device
//	                 code through URL elicitation). As Claude Code does, a
//	                 credential in the environment outranks $HOME's:
//	                 CLAUDE_CODE_OAUTH_TOKEN (else ANTHROPIC_API_KEY) signs
//	                 every prompt in, and one holding "refused" fails every
//	                 prompt (-32000, the sign-out status first; its message
//	                 echoes the token, as a careless adapter's might); with an
//	                 OAuth token, session/new and session/load are followed by
//	                 _auth/status_update{kind:none}, as claude-agent-acp
//	                 0.81's `claude auth status` probe reports one (0.117.1
//	                 reports it as kind account)
//	--codex-auth    (with --require-login) signs in as codex does (0.156,
//	                0.177.4):
//	                signed in when ${CODEX_HOME:-$HOME/.codex}/auth.json held
//	                a key at start, or once fake-api-key's authenticate gave
//	                one — written to that file and kept in memory, so
//	                removing the file doesn't sign the running agent out; no
//	                key from the environment; session/new and session/load
//	                refused signed out (-32000); `whoami` says "key …<last 4>"
//	--fail-file=P   while P holds a line, every prompt fails as rpcerr does
//	                 with that line ("Internal error: <line>"), read at each
//	                 prompt: a cause that holds until the test removes it
//	--steps-file=P  a prompt that carries no "fakeacp-steps:" line plays the
//	                 steps P holds (its first line, <cmd> ||| <cmd> …; read at
//	                 each prompt; no file or an empty one: nothing changes) —
//	                 for prompts the test doesn't write, as a brief a real
//	                 model wrote (test/isolated's real-model run)
//	--persist       sessions get their own ids; every session's updates (and
//	                 its prompts, as user_message_chunk) are appended to
//	                 $HOME/.fakeacp/sessions/<id>.jsonl, and session/load
//	                 replays exactly those instead of the canned turn
//	--device-ms=N    the device-code sign-in completes N ms after the client
//	                 accepts the URL (default 1000)
//	--device-url=U   the page the device code sends the person to (default
//	                 https://example.invalid/device)
//	--device-refuse  fake-device is refused as a ChatGPT account with device
//	                 codes switched off is (codex-acp 2.15.0's words)
//
// authenticate (with --require-login): fake-api-key takes
// _meta["api-key"].apiKey, codex-acp's shape, or _meta["api-key"] as the key
// itself, gemini-cli's (empty → -32602 "no key", "bad" → "invalid API
// key", else it writes the credentials file — the method and which shape
// came, never the key); fake-device
// needs the client's elicitation.url, sends elicitation/create {mode:"url"}
// and, N ms after the client accepts, writes the file (with --codex-auth
// a ChatGPT login in auth.json, its tokens FakeJWT, and codex-acp's words:
// "Sign in to ChatGPT and enter this code: FAKE-12345"), sends
// elicitation/complete and answers; a declined question or the client's
// $/cancel_request for the authenticate cancels it — the file
// $HOME/.fakeacp/login-cancelled stands for codex-acp's
// account/login/cancel — and answers as codex-acp does; any other method (and, without the
// flag, every method) answers {} as before.
//
// `fakeacp login` (Login) is the terminal sign-in: it asks for a code and
// writes the credentials file for "fake-code".
package acptest
