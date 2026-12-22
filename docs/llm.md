# The LLM connector

xbind has an LLM connector built in (D226): one OpenAI-compatible endpoint
in front of the model providers a workspace uses, so its tiles, agents and
coding tools share one LLM setup — the keys in one place, every call metered
to the person it was made for, quotas where an admin or a host wants them.

It is off until someone configures it. A workspace that never adds an
upstream sees nothing new: the routes answer "not configured", no picker
offers the connector, and no session's environment changes.

- endpoint: `/api/xbin/llm/v1` — `chat/completions`, `responses`, `models`
  ([protocol/llm.md](/docs/protocol/llm.md))
- coding agents and terminals are pointed at it by default (§Coding agents
  and terminals)
- page: `/xbin/llm` — an admin configures it there; everyone else reads
  their own usage and quota
- admin console: workspace → LLM (the same page, inside the console)
- binding ref: `xbin:llm` (the provider of the `openai` service)
- CLI: `bx llm` ([bx.md](/docs/bx.md))
- host configuration: `XBIN_LLM_CONFIG` ([config.md](/docs/config.md))

The optional `llm-gw` tile is unchanged and still works. A tile binds its
`llm` slot to either, or (a multi slot) to both.

## Setting it up (admins)

**On a new workspace, the first-run sheet does it** (D276): when no model
is in force, its second page, *Connect a language model*, asks the owner
for a provider — **OpenAI**, **OpenRouter** (the two this page's examples
and the connector's tests use), or **Other**, any OpenAI-compatible base
URL (a local server needs no key) — and its API key, connects (the
upstream is named after the provider: `openai`, `openrouter`, or the
address's host — `local` for a loopback or IP address), lists the
provider's models and sets the default model the owner picks, one
preselected; a refused key, an address that answers nothing or an empty
list is said in place and nothing of it is kept. It uses the routes below
(`PUT /llm/upstreams/{name}`, `GET /llm/v1/models`, `POST
…/test`, `PUT /llm/config`) and keeps the key in the vault, which it sets
up or opens first when it can't hold one yet. It has no skip, and it never
shows where the host's file (§The host's file) brings a model — a hosted
workspace's start ([auth.md §Owner login mechanics](/docs/auth.md#owner-login-mechanics)).

Afterwards, or on a workspace made before it: open **`/xbin/llm`** — or the admin console's **workspace → LLM**, which is
the same page — or use `bx llm`. Until a provider exists, the admin console
shows one card, *Set up an LLM for this workspace*, that leads there, and
an admin's shell a banner saying the same (admins only; **dismiss** — in
either, or *Stop reminding* on the page — ends it for the workspace). The page, top to
bottom:

1. **Status** — not set up, on, or off; the endpoint; a note when the
   vault is sealed or a default names a model that doesn't exist. *Connector
   on* refuses every call when unticked.
2. **Providers** — *Add a provider*: a name, the base URL, the API key (a
   masked field; once saved the key is never shown again — the row reads
   its last four characters), the models, the `private` mark and prices.
   Changing a provider's scheme, host or port drops its stored key — a key
   is only ever sent to the address it was set for — so the form asks for
   the key again (or for *remove the key*). **Test** makes the smallest
   call through the provider and answers in the row; it is a call like any
   other (refused while the connector is off or at your quota), except that
   it is never held for a rate limit: it says what the provider says now.
   While a model's calls are held for a rate limit, the row says so.
3. **Models** — the default model, the model of each role (`xbin/agent`,
   `xbin/harness`, or a role you add) and aliases; one *Save models*.
4. **Who may call directly** — admins (the default), everyone, nobody;
   *Calls at once*, how many calls one caller may have in flight; and
   *Rate limits*, how many seconds a rate-limited call is held and tried
   again (§When the provider rate-limits).
5. **Quotas** — the workspace total, the default for each person, and
   overrides per person and per organisation; each limit *stops calls* or
   *warns only*. A person's quota is also in the console's users → *LLM
   quota…*, an org's on its page. Where your host sets the default, it is
   a ceiling: the per-person and per-org forms say so, show it in each
   field and refuse a higher limit, which would give nothing.
6. **Usage** — this month per person, per component and per model, today
   and the month so far, tokens and cost; a click on a column header
   sorts. `~` and *estimated* mark requests whose answer ended without the
   provider's own count; *unknown models* is every name neither a
   provider's list nor the configuration has; *unpriced* requests count
   for no cost limit.

What a write did beyond what was asked — a key removed with its address —
is shown at the top of the page until the next write.

A setting your host's deployment file holds (§The host's file, below) is
read-only, marked **Set by your host**; a connector the host locks entirely says so at the top of the
page.

The same from a terminal:

```sh
bx llm upstream add openai https://api.openai.com/v1     # asks for the key (never on the command line)
bx llm upstream test openai gpt-5                        # a one-line call through it
bx llm default set openai/gpt-5                          # the model of a call that names none
bx llm default set openai/gpt-5-mini --role harness      # xbin/harness
bx bind apps/agent llm=xbin:llm                          # let a tile use it
bx llm                                                   # what is in force
```

An **upstream** is one provider: a name (`openai`, `local`, …), the base URL
of its OpenAI-compatible API (with or without `/v1`), its key, and
optionally:

- `models` — the models offered through it. Empty (the default) passes the
  provider's own `/models` list and any model name through.
  A listed model's entry in `GET /v1/models` carries what the upstream's
  own list says of it (its context window, which the agent template sizes
  its context by) when the upstream has such a list; its name alone when
  it answers that it has none (its `404`). While its list can't be read —
  no answer, a timeout, its `5xx` or `429` — the last list it answered is
  kept (§Context windows); one it never answered marks the models
  `described: false`, not known yet. (A list the upstream was still being
  asked for when the caller of `GET /v1/models` went away is not kept: the
  next listing asks again, D329.)
- `private` — marks an upstream that keeps prompts inside your
  organisation. Nothing filters on it yet; org constraints will.
- `responsesVia` — how a Responses call for its models is served: `auto`
  (the default), `upstream` or `chat` (§Responses on a chat-only upstream).
- `prices` — `{<model>: {in, out, cachedIn?}}` in USD per million tokens,
  for the cost counters and cost quotas. `"gpt-5*"` prices a family. A
  provider that reports the cost of a call itself (OpenRouter) is believed
  when no price is set.
- `reasoning` — `{<model>: {preset} | record}`: how its models' reasoning
  effort works, keyed like `prices` (§Reasoning effort).
- `windows` — `{<model>: <tokens>}`: its models' context windows, keyed
  like `prices`, for a provider whose model list says none or says it
  wrong (§Context windows).

Upstream URLs come only from this configuration, never from a request, and
a provider's redirect is never followed. A key is only ever sent to the
address it was set for: change an upstream's scheme, host or port without
giving its key again and the stored key is removed (the answer's `notices`
say so).

`bx llm upstream test` makes the smallest call there is (one word in, one
token out). It is a call like any other: metered to you, held by your
quota and the workspace's, and refused while the connector is off.

### Responses on a chat-only upstream

Many OpenAI-compatible providers and gateways — OpenRouter-style
aggregators, most local model servers — serve `POST /chat/completions` and
have no Responses API. The connector's `/v1/responses` works on them all
the same (D244): for such an upstream it **translates** — the request is
rewritten as a chat completion, and the answer is rewritten back, a
stream event by event as it arrives. So a client that speaks Responses
only (Codex) runs on any OpenAI-compatible upstream, and a tile need not
know which wire a provider has.

- **Found by itself.** With `responsesVia: "auto"` (the default) a
  Responses call is sent to the upstream's own `/responses`; when it
  answers that it has no such route — a `404`, `405` or `501` whose own
  body doesn't speak of a model, judged as the upstream sent it (a path
  or a URL in it, like the `/v1/models` of a gateway that lists the routes
  it has, is not a word about a model) — the call is made again as a chat
  completion. Only when that translated call
  **works** is it remembered, for that model, for ten minutes (then the
  upstream is asked again): a refusal alone is something any caller can
  provoke by naming a model the upstream doesn't have, and must never
  change how other people's calls are served. The provider's row on
  `/xbin/llm` says "Responses: translated — detected 14:02" with a
  **reset**, and `GET /llm/config` `translating: true, translatingSince`;
  setting `responsesVia` again (to `auto` too) forgets what was found.
  An explicit setting always wins over detection: `"chat"` always
  translates and never asks; `"upstream"` never translates — the
  upstream's `404` is the caller's. `bx llm upstream set <name>
  --responses-via chat`.
- **Nothing vanishes silently.** A field is translated, refused, or
  dropped and named:

  | of the request | what happens |
  |---|---|
  | `instructions`, `input` (messages with text; images in user messages; function and custom tool calls and their outputs, calls into a namespace among them), function tools, tool namespaces, `tool_choice` (`auto`, `none`, `required`, one function, `allowed_tools` — only those tools are offered), `parallel_tool_calls`, `max_output_tokens`, `temperature`, `top_p`, `seed`, `user`, `top_logprobs` (with `logprobs`), `text.format` (JSON object or schema) | translated |
  | `reasoning.effort` | `reasoning_effort`, mapped onto the model's own levels when something describes it (§Reasoning effort); dropped, named, for a model without reasoning; as it came for any other |
  | a `custom` (free-form) tool | a function tool with one string argument, `input`; its call comes back as a `custom_tool_call` |
  | a `namespace` of tools — Codex offers each MCP server's tools so (xbind's own, `mcp__xbin`, among them: [agent-tools.md](/docs/agent-tools.md)), and its own sub-agent and goal tools | each function or custom tool in it is a chat function named `<namespace>__<tool>` (`mcp__xbin__xbin_docs`) — or, when that name is taken (by a plain tool of the request, by another namespace's tool) or is no chat function name (over 64 characters, a character outside `A-Z a-z 0-9 _ -`), the same shortened (the namespace first), cleaned, and ended with `_` and 8 hex digits of a hash; plain tools keep their names, and the same tools get the same names in every request. A call the model makes to one comes back as the namespace's: the tool's own `name` and its `namespace`, in a `function_call` (a `custom_tool_call` for a free-form tool); such a call sent again in `input` goes to the upstream under the name its tool has. The namespaces' descriptions (an MCP server's instructions) are sent once, in a system message after the system messages the conversation begins with (the instructions, a leading developer message), for the namespaces whose tools are offered, and each tool's description begins with `[tool group <namespace>]`. `tool_choice` and `allowed_tools` name such a tool by its `name` and `namespace`. A tool in a namespace that is neither a function nor a custom tool (a namespace in a namespace, a hosted tool) is dropped, named `tools.namespace.<type>`; a namespace with no tools sends nothing. Chat takes at most 128 functions: tools of namespaces past that are left out — those marked `defer_loading` first, then the last listed, never the one `tool_choice` names — named `tools.namespace.overflow` (plain tools are never left out) |
  | `defer_loading` on a function | not applied: the function is offered like any other (chat has no tool search; a `tool_search` tool is dropped, named) |
  | an image in a tool's output | follows the tool messages in a user message that names the call (a chat tool message carries text only) |
  | `previous_response_id`, `conversation`, `prompt` (stored prompt) | **refused** — OpenAI's own service: send the conversation in `input` |
  | a hosted tool the caller **requires** (`tool_choice` of a hosted type; `required`, or `allowed_tools` in mode `required`, with no function tool left) | **refused** |
  | content chat can't carry: an item reference, a file (`input_file`, an image by file id), an image outside a user message, content that is neither a string nor a list of parts | **refused** |
  | `truncation: "auto"` | not applied (dropped, named); when the request then is over the model's context the refusal is `400 xbin_llm_translate` and says so, with the upstream's sentence |
  | hosted tools merely offered (`web_search`, `file_search`, `local_shell`, `mcp`, `image_generation`, `tool_search`, the code interpreter …) | dropped, named `tools.<type>` |
  | `metadata`, `include`, `store: true`, `reasoning.summary`, `text.verbosity`, `prompt_cache_key`, `service_tier`, `max_tool_calls`, `safety_identifier`, `stream_options`, and any field this table doesn't list | dropped, named |
  | a `reasoning` item in `input` that this translation made of the same upstream's same model's answer (its id `rs_<tag>_…`, a summary and nothing else) | sent back: `reasoning_content` on the assistant message after it (D249) — unless the model's record says `"replay": "never"` |
  | any other `reasoning` item — a provider's own (encrypted), another model's, another upstream's (the same model id elsewhere is not the same model) | dropped, named `input.reasoning` |

  A refusal is `400 xbin_llm_translate`, names the field, says "this
  upstream has chat completions only", and is made before anything is
  sent. What was dropped is listed — sorted, comma-separated — in the
  answer's **`X-XBin-LLM-Dropped`** header (`metadata,include,
  tools.web_search`); no header, nothing dropped. (A name that is no
  plain field name, and any past the first 24, reads `other`. xbind's log
  says once per upstream what its translated calls leave out.)
- **Reasoning goes back to its model.** The reasoning item an answer
  carries (the chat completion's `reasoning_content` or `reasoning`, as a
  summary) is tagged with the upstream and model that produced it; sent
  again in a later request's `input` — Codex does — it rides back to that
  model on its assistant message, as DeepSeek, Kimi K3, GLM and MiniMax
  ask when tools are in play (DeepSeek's API refuses, `400`, a tool call's
  follow-up without it). This holds for every model, described or not
  (§Reasoning effort). An upstream that refuses the field (a `400` that
  isn't about the context's size) gets the request once more without it,
  and the answer names `input.reasoning`. Only when its refusal named the
  field (`reasoning_content`) and the request without it worked is that
  remembered — in memory, for **that caller** (the calling tile and the
  person it acts for, or the person calling directly), that upstream (at
  its address) and that model: that caller's later calls send none (and
  name `input.reasoning`); the model's row on `/xbin/llm` says *replay off
  for N callers since …: the upstream refused reasoning_content* with a
  **Reset** (`POST …/upstreams/<name>/replay-reset`, `bx llm upstream
  replay-reset`), and a restart or any change of the upstream forgets it
  (at most 1024 entries; the least recently used goes first). "Named" is
  read from the provider's parsed error alone — its `param`, its `code`,
  or its message naming the field outside any quoted text (a quoted span
  counts only when it is the field alone) — never from the raw body, so
  request text a provider echoes back is no evidence. **What one caller can
  and cannot cause**: a caller can switch replay off for its own calls (say
  by sending reasoning items that make the upstream refuse) — never for
  another caller's, which keep sending their reasoning; it cannot make the
  connector remember a refusal that didn't name the field, nor one whose
  retry failed. An entry that says only `{"replay": "never"}` stops it for
  every caller, and changes nothing else.
- **Of the answer**: streamed text, reasoning text (as a reasoning
  summary), tool calls — several in one answer, also from a provider that
  numbers every call `0` and tells them apart by id; a call into a
  namespace with its `namespace` — a refusal
  (`message.refusal` → a `refusal` content part, `response.refusal.delta`),
  and usage, cached and reasoning tokens included. The response object
  echoes the request's `tools` and `parallel_tool_calls`. Metering reads
  the chat completion's own usage: one call, one row.
- **Errors pass as they are.** An upstream's refusal of the chat
  completion — a context-length error, a rate limit — is an OpenAI-shaped
  error on either wire. An error inside a stream, or a stream that breaks
  off, ends the answer with `response.failed`; an answer cut by the
  output limit or by the provider's content filter ends
  `response.incomplete` (`max_output_tokens`, `content_filter`).
- **A translation holds back a bounded amount** (the relay itself holds
  nothing): a plain chat completion of more than 32 MiB is `502
  xbin_llm_translate`, and a stream whose one line passes 8 MiB ends
  `response.failed`.

The other direction is not translated: a chat-completions call for an
upstream that has only a Responses API is that upstream's `404`.

### Model names

A model is named `<upstream>/<model>`. What the `model` of a request
resolves to, first match wins:

1. no model, or `xbin/default` → the default model; `xbin/<role>` → that
   role's model (`agent`: the workspace agent, `harness`: coding harnesses,
   or any role you add), else the default;
2. `<upstream>/<model>` → that upstream. With a `models` list the model
   must be on it; without one the provider judges the name;
3. a bare name on exactly one upstream's `models` list → that upstream;
4. an alias → its target;
5. any other name, when the workspace has a single upstream that passes
   names through → that upstream;
6. anything else → the alias `*`, when you set one;
7. otherwise the call is refused with `404 model_not_found`.

An unknown name is never silently mapped to the default: a client that asked
for one model isn't billed for another unless an admin said so. Coding CLIs
send their own model names; map them with aliases
(`bx llm alias set gpt-6-astra openai/gpt-5`), or catch every unknown name
with `bx llm alias set '*' openai/gpt-5`.

An alias adds a name; it never takes one over. A name under an upstream
(`openai/…`) or on an upstream's `models` list always means that model, so
an alias can't be given such a name (400), and one that ends up shadowed —
an upstream added later, by you or by your host — is simply never used
(the configuration's `problems` say so).

A model name is at most 200 characters, without spaces. On an upstream that
passes names through, a call is metered and logged under its model's name
only when the upstream's own `/models` list has it; every other name —
whether the provider answered it or refused it — is counted together as
`<upstream>/(unknown)`. A caller chooses what it asks for, never how many
rows your usage has.

`GET /api/xbin/llm/v1/models` lists every upstream's models, the aliases
and `xbin/default`, `xbin/<role>`.

### Reasoning effort

How hard a model thinks before it answers is one word on one ladder —
OpenAI's: `none · minimal · low · medium · high · xhigh · max`, cheapest
first (D249). Callers say it as they always have: chat's
`reasoning_effort`, Responses' `reasoning.effort`. Models take a subset of
it, with a default of their own; some can't be turned off; some have no
reasoning at all. What the connector knows of an upstream's model is its
**record**, on the model in `GET /v1/models` as `effort`:

```jsonc
"effort": {
  "supported_levels": ["low", "high", "max"],  // the levels it takes, cheapest first ([] = no reasoning)
  "default_level": "high",                     // what it does when nothing is sent
  "can_disable": true,                         // "none" turns its reasoning off
  "thinks_by_default": true,
  "aliases": {"minimal": "low", "medium": "high", "xhigh": "high"},  // the provider's own mapping
  "source": "upstream"                         // upstream | xbin | admin | host — shown, never sent
}
```

**Where a record comes from**, the first that has one:

1. **the host's file or the admin's entry** — the upstream's `reasoning`,
   keyed like `prices` (an exact id, the id after its last `/`, the longest
   `prefix*`): an entry is the whole truth for its models. An admin
   describes a model on `/xbin/llm` (*models…* on a provider, then
   *describe…*): the levels it takes, ticked; whether it can be turned off;
   its default — a preset pre-ticks them: OpenAI-style (low · medium ·
   high, default medium), on / off, DeepSeek-style (low · high · max,
   default high, medium → high), no reasoning. The same with `bx llm
   upstream set <name> --reasoning '<model>=<preset>'` (`openai`,
   `toggle`, `deepseek`, `none`) or `--reasoning
   'z-ai/glm-5.2=none,medium,high,xhigh/high'` (the levels; `none` among
   them: it can be turned off; `/high`: its default); `-` forgets the entry.
   A router can take a model's levels differently from its maker's own API
   — one served `glm-5.2` refusing `low`, which GLM's own API takes — and
   only an entry here says so. An entry of only `{"replay": "never"}`
   turns replay off and says nothing of levels. The host's file may write
   records whole, locked with its upstream;
2. **the upstream's own model list** — DeepSeek's `effort`, OpenRouter's
   `reasoning`: the levels it lists apply on any upstream (they are that
   upstream's own words). It is the provider's data, so only ladder words,
   booleans and a short alias map are read from it — never more, and a
   member that is no record is removed from the list. A list says a model
   **reasons** (a router that names `reasoning` among a model's
   `supported_features`: `"reasons": true`, its levels unknown — no
   control), never that it has none: an empty or `none`-only level list,
   like a list's silence, is unknown (a router can leave
   `reasoning_effort` out of a model that takes it);
3. **xbind's table** (`internal/llm/effort_table.json`), written from the
   providers' own pages and refreshed by releases — **on the maker's own
   API only**: each family names its maker's API hosts (`api.deepseek.com`,
   `api.x.ai`, `generativelanguage.googleapis.com`, `api.moonshot.ai`,
   `api.z.ai`, `api.minimax.io`, `api.mistral.ai`), compared exactly with
   the upstream's base URL. DeepSeek's API, xAI Grok 4.5–4.7, Gemini 4's
   two thinking models, Kimi K3, GLM-5.2 and 5.3, MiniMax M3.1-Flash,
   Mistral Small 4, Medium 3.5 and Large 4. A family whose levels its
   provider's page doesn't state is not in it (OpenAI's — its guide gives
   defaults, not each model's levels — Gemini 2.5 and 3), nor one whose API
   host can't be named (Qwen's Model Studio hosts are per workspace). The
   upstream's own words are laid over it member by member.

   On **any other upstream** — a router, a local server, a company's
   gateway — the same model id may take other levels, so a table match is
   only a **suggestion**: the model stays undescribed (no control, its
   requests relayed as they came), and its model object carries
   `xbin_effort_suggestion` (the maker's record). `/xbin/llm` says *not
   described — xbin knows the maker's levels: Low · High · Max* with
   **Use these** (an admin's entry, made of them: levels, default, aliases)
   and *describe…*; `bx llm upstream set <name> --reasoning
   '<model>=maker'` stores the same record.

The record a call is mapped by is the one the model list gives: for an
upstream that passes names through, its list is read for the call's
metering anyway, so its levels apply from the first call; for one with a
`models` list, the upstream's own list is read when models are listed
(`GET /v1/models` — `/xbin/llm`, a tile's model picker) and, until then,
calls are mapped by entries and the maker's table alone. A call never makes
a request of its own for it.

**A model nothing describes is relayed exactly as before**: no member
added, none rewritten, no header — byte for byte what xbind sent before
(the translation's own reasoning items aside: they go back to their model
whatever describes it, §Responses on a chat-only upstream). For a described
model:

- a level the model takes passes;
- else the provider's own alias for it (`medium` on DeepSeek is `high`);
- else the highest level the model has at or below it; else its lowest —
  never off;
- `none` turns reasoning off where the model can be, passes as it came
  where that isn't known, and is its lowest level where it can't;
- a word that isn't on the ladder (`ultra`) passes untouched;
- a model whose record says it has **no reasoning** gets no effort: the
  caller's is left out (strict providers refuse it) and named in
  `X-XBin-LLM-Dropped`.

The same rule draws the agent template's effort control (one set of test
vectors, `internal/llm/testdata/effort_mapping.json`, holds both to it).

The answer says what was sent — **`X-XBin-LLM-Effort`**: `high`, `high;
asked=medium` when the level was mapped, `none; asked=high; can't` for a
model without reasoning — on both wires, streamed or not, translated or
not; only on a call that carried an effort. Reasoning tokens are output
tokens: metered and priced as they always were.

A record's `scale`, `budget` and `send` members (a numeric knob, a token
budget, a request patch for a model whose wire isn't OpenAI's) are read
from the host's file and kept, but not acted on yet: a model that needs
one of them to be usable is treated as undescribed. The admin's API takes
no `send` patch.

**Thinking stays in context.** A model's reasoning goes back to it on later
turns — the agent template does it for every model that returned any, on
the field it came in, and the translation for its own reasoning items
(§Responses on a chat-only upstream) — only ever to the same upstream and
model that produced it: never across a model switch. Every answer names the
model the connector called (**`X-XBin-LLM-Model`**: `<upstream>/<model>`,
an alias's target); a request that sends a model's reasoning back may name
it (**`X-XBin-LLM-Expect-Model`**), and when the request's model now leads
to another (an alias was pointed elsewhere) it is refused, `409
xbin_llm_model_moved`, before any upstream call — the agent template then
sends it once more without the reasoning. Reasoning is input: it counts
toward a conversation's context and its compaction, and is billed as input
by the provider. A record may say `"replay": "never"` for a model whose
endpoint refuses the field — the escape hatch for an endpoint that 400s on
it.

### Context windows

A model's **context window** — how many tokens of input it takes — is what
the workspace agent sizes a conversation by: it keeps at most what the
window allows (64 000 tokens below it) and summarises the oldest turns past
that; for a model whose provider doesn't say a window it assumes a budget —
32 000 tokens, or its own instructions and tools and 24 000 tokens of
conversation where that is more (about 55 000 for the workspace agent) —
and while a window isn't known yet (`described: false`, below) it folds
nothing for size ([protocol/delegation.md](/docs/protocol/delegation.md)).
The agent's page shows the window and where xbin has it from beside the
model. The
tile window's assistant and a coding agent session's model list read it
too. Each model in `GET /api/xbin/llm/v1/models` says it as
**`contextWindow`** (tokens) with **`contextWindowFrom`**:

- `"admin"` — an upstream's **`windows`** table, set on `/xbin/llm` (the
  provider's editor: *context windows*, model or family and tokens), with
  `bx llm upstream set <name> --window <model>=<tokens>` or the host's
  file. It wins over the provider's list;
- `"upstream"` — the provider's own model list, whichever of its members
  said it (`context_length`, `max_input_tokens`, …: they stay on the
  object as the provider wrote them). A model you configured by a name the
  provider lists only as an alias — its list names
  `deepseek/deepseek-v4.1-flash-1214` with `"aliases":
  ["deepseek/deepseek-v4.1-flash"]` — takes that model's object;
- neither member — nothing says one.

Set one for a provider whose list has no windows (OpenAI's own list, many
gateways, a local server), or one that says a smaller window than the model
takes: the workspace agent then keeps a conversation as long as the model
allows instead of an assumed budget. `"gpt-5*"` sets a family; an entry for an
exact name wins over a family's. A window is 1 024 to 100 000 000 tokens,
at most 256 entries an upstream. An alias and `xbin/<role>` carry their
target's window. *models…* on a provider's row lists each of its models
with its window and where it comes from: `provider`, `admin` (`host` for
the host's file), `not listed` (the provider's list says none), `not read
yet`.

**A list that can't be read is kept.** The connector asks a provider for
its list at most once a minute, and ten seconds after a failure. When a
read fails for want of an answer — no connection, a timeout, the provider's
`5xx`, `408` or `429` (a relay rate-limiting its `/models`) — the last list
it answered stays in force, windows included, for as long as the
upstream's address and key are the same; `upstream_errors` still names
the failure, so an admin sees the list is stale. A provider that has
**never** answered a list that way (since xbind started, or since its
address or key changed — a change of other settings keeps the list) is
*not read yet*: its
listed models carry **`described: false`** (unless `windows` gives the
model one), and so does an alias to one; the answer's
**`upstreams_not_read`** names it — a model under it that isn't listed (a
provider without a `models` list lists nothing then) isn't known yet. The
workspace agent folds nothing for size while a window isn't known yet,
rather than taking it for one the provider doesn't say. A provider whose
own answer refuses a list (`404`, `401`, a body that is no list) answered:
its listed models are plain names.

### Who may call

- **A tile**, when one of its `openai` slots is bound to `xbin:llm`. The
  binding is the authorization, as for any provider; nothing else lets tile
  code call the connector. Binding it is a workspace admin's act (its calls
  spend the workspace's quota), and pickers offer it once an upstream
  exists.
- **A person directly** (a browser session, the app, `bx` or `curl` with
  their own sign-in), by the **people switch**: `admins` (the default),
  `everyone` or `nobody` — `bx llm people everyone`.
- **A person, for a tile** (D287) — the tile window's assistant, which
  runs in their browser, sends **`X-XBin-LLM-Tile: <tile>`**. With
  terminal level on that tile, and agent sessions offered the connector
  (`bx llm sessions agents=on`, the default), the call is admitted
  whatever the people switch says — it is what the person's agent
  session on that tile could do — and it is the tile's call for the
  person: metered to both, held to the tile's orgs' model rules (its model
  list too), like a key minted for a session there. Without terminal
  level, or with agent sessions off, the header changes nothing: the
  people switch decides, and the call is never metered to that tile.
- **An LLM key** — a narrow credential good for these routes only
  ([auth.md](/docs/auth.md) §LLM keys). xbind gives one to each agent
  session and terminal it points at the connector, and a bound tile asks
  for one for a coding tool it runs in a sandbox (§Coding agents and
  terminals). A key stops when its person is disabled or deleted, loses
  the tile it was made for, or — a key a tile asked for under its binding
  — the tile is unbound.

`bx llm off` stops every call; `bx llm on` resumes.

**One caller, so many calls at once.** A person (or, for calls nobody acts
in, a tile) may have 16 calls in flight; the next one waits for one of them
to end — in the order the calls came, for up to the rate-limit hold (three
minutes unless set, §When the provider rate-limits) — and only then is it
answered `429 xbin_llm_busy` with `Retry-After: 1`. `bx llm concurrency
<n>` changes the 16; with holding off (`bx llm hold off`) the next call is
refused at once, as before.

### When the provider rate-limits

A provider (or a relay in front of one) that refuses a call for a
short-term rate limit — "token rate limit (1000000/min) reached" — would
otherwise fail the call in whatever runs it: an agent's turn stops, a
coding CLI shows the error. The connector **holds such a call and makes it
again itself** (D333), so a busy demo slows down instead of breaking:

- **What is held**: the provider's `429`, or its `503`/`529` that says
  when to come back (`Retry-After`), unless its body says a limit that
  waiting won't lift — a used-up quota or credit balance
  (`insufficient_quota`, "exceeded your current quota", "credit balance",
  …), or one request too large for the limit itself. Those, and any other
  error, are answered at once, as before. Only a refusal is held: an answer
  that started streaming is never made again.
- **How long between tries**: what the refusal states (`Retry-After` in
  seconds or as a date, `retry-after-ms`, `x-ratelimit-reset-tokens` /
  `-requests`), else 1, 2, 4, 8, 15, then 30 s each time, a little less at
  random.
- **For how long in all**: three minutes unless an admin sets otherwise
  (`bx llm hold <seconds>`, `/xbin/llm` → *Rate limits*; at most 600; `off`
  passes every refusal on at once, as before) — under the five minutes a
  client commonly waits for an answer to start. A refusal that asks for a
  longer wait than what is left is answered at once, its `Retry-After`
  passed on, and so is the last refusal once the time is up.
- **One at a time when it lifts**: the calls for one model of one provider
  wait together. While its limit holds, a new call waits with them instead
  of spending a round trip on a refusal; when the wait is over the earliest
  goes alone, and only when it gets through do the rest follow, in the
  order they came. Another model's calls are not held by it.
- **What the caller sees**: the call simply takes longer. Its answer — the
  model's, or the refusal the time ran out on — carries `X-XBin-LLM-Held:
  <milliseconds>; tries=<n>`: how long it waited (for the limit, or for a
  slot among its caller's calls in flight) and how many times the provider
  was asked (`0` when it never got that far). A call that wasn't held has
  no such header. A held call is metered once, for the try that answered,
  and keeps its place among its caller's calls in flight while it waits; a
  client that goes away ends the wait at once and nothing more is sent.
- **What an admin sees**: on `/xbin/llm` a provider's row lists the models
  whose calls wait right now, how many, and until when.

The `llm-gw` tile holds calls by the same rule (its own copy: three
minutes, not a setting); a workspace's copy of the tile changes only when
its owner updates it.

**A tile's non-primary deployments** ([tile-deployments.md](/docs/tile-deployments.md))
use the binding by the tile's edge policy, like a slot bound to a provider
tile ([auth.md](/docs/auth.md), the edge policy): `read` by default — they
can list models and read the connector's status, and their calls are
refused (`403 xbin_llm_edge`) — or `block`, which a tile manager sets in
the Deployments panel. Run model calls from the primary.

**Adding an upstream is an admin's power over the host's network.** xbind
itself calls the address you give — a provider on the internet, a model
server on the LAN, something on the host's loopback — and relays what it
answers to whoever may call the connector. Private and loopback addresses
are allowed on purpose (local model servers are a main use), so treat "may
add upstreams" as "may make xbind reach that address". A host that doesn't
want its workspace admins to have it sets `"lockAll": true` in its file
(below): then nobody adds or changes an upstream through the API.

### Workspace agents: the session's model, and no other

A person's **workspace agent** (a delegation holder,
[auth.md](/docs/auth.md) §Delegation) calls the connector from its
person's partition like any bound tile — with one more rule. Every call
carries **`X-XBin-Agent-Session: <id>`**, the agent session xbind issued
for the conversation
([protocol/delegation.md](/docs/protocol/delegation.md) §Agent sessions),
and the connector serves it **only on that session's model**:

- no header, an expired session, or another person's: `403
  xbin_llm_policy`;
- a model other than the session's `<upstream>/<model>`: `403
  xbin_llm_policy` — change the session's model first (`PATCH
  /delegate/sessions/<id>`), which every org whose data the conversation
  has seen must allow;
- a model such an org no longer allows (its rules changed since): `403`.

That is what makes an org's model rule hold for a workspace agent: the
model its tiles' data is judged against at the delegate gate is the model
the conversation's text is really sent to — an analysis of the
conversation (Diagnose context's Why and Summarise, D365) included: its
calls run under the conversation's session too. `GET /llm/v1/models` lists, for
such a caller, the session's model.

## Using it from a tile

Declare a slot for the `openai` service and let an admin bind it — the same
manifest a tile writes for `llm-gw`:

```jsonc
"interfaces": { "llm": { "kind": "http", "service": "openai" } }
```

Bound to `xbin:llm`, the tile gets the connector's address the way it gets
any provider's ([overview/11-interfaces.md](/docs/overview/11-interfaces.md)):
`XBIN_IFACE_LLM_URL=http://xbin/api/xbin/llm` in its backend (a multi slot:
a `{provider: "xbin:llm", url, service}` row in `XBIN_IFACE_LLM`),
`xbin.iface('llm').url` = `/api/xbin/llm` in its frontend. Append
`/v1/chat/completions`, `/v1/responses` or `/v1/models`, and call it with
the SDK's client (`xbin.Client()`) or `xbin.fetch` — the tile's own
credential is the key; send no other.

```go
req, _ := http.NewRequestWithContext(ctx, "POST", os.Getenv("XBIN_IFACE_LLM_URL")+"/v1/chat/completions", body)
req.Header.Set("Content-Type", "application/json")
resp, err := xbin.Client().Do(req) // streams as the model answers
```

- The body is OpenAI's: every member you send reaches the provider (written
  anew, each once — a member sent twice goes out with its last value). Two
  are rewritten: `model` (to the provider's own name) and, on a streamed
  chat completion, `stream_options.include_usage` (always true — the stream
  ends with a usage chunk whose `choices` is empty). `stream` must be
  `true` or `false`; a Responses call with `background: true` is refused,
  since its answer — and its usage — would never pass through.
- The answer streams as it arrives. Closing the request ends the provider's
  call a few seconds later (see Usage: a call you abandon is still
  metered).
- Errors are OpenAI-shaped (`{"error": {"message", "type", "code"}}`), so an
  OpenAI SDK pointed at the URL shows them.
- `GET <url>/preferred?use=<role>` answers `{use, model}` — the convention
  `llm-gw` has, so a tile that asks its provider for the default model works
  bound to either.
- A call the provider rate-limits for a moment is held and made again by
  the connector, for up to three minutes, instead of failing (§When the
  provider rate-limits); an answer that was held says so in
  `X-XBin-LLM-Held`.
- The Go types for both wires, usage and prices are in the SDK:
  `github.com/xbin-dev/xbin/sdk/llm`.

Each call is metered to **the person acting** and to **the tile**: the
person of a partition's backend ([partitions.md](/docs/partitions.md)), the
person driving a frame, a terminal or an agent session. A backend that
serves everyone (not a person's partition) acts for nobody: its calls are
metered to the tile and held by the workspace quota only.

**An analysis is model calls on the asker's quota** (D356): "Summarise this
trajectory" and "Ask why" in the "Diagnose context" debugger
([protocol/trace.md](/docs/protocol/trace.md) §analyses) run as the agent's
own `analyst` class — in an agent template instance, its own engine, on the
model the person picked from what its `llm` slot offers (the conversation's
own by default). Its calls are metered as every call of that backend: to
the person it acts for (their partition, their workspace agent) and to the
tile, held by their quota and the workspace's. Each analysis has a ceiling
of model calls and prompt tokens, said to the person before it starts and
held at every call (a "why": 16 calls, 600,000 tokens; an overview: 20
calls and 800,000 tokens, plus 6 calls and 100,000 tokens per window of a
long trajectory — at most 24 windows).

An analysis of a **tile agent session** (the Agent tab's debugger: xbin
Agent's sessions, and the coding agents' whose requests this connector
kept) runs in a hidden session xbind starts for it
([protocol/agents.md](/docs/protocol/agents.md) §The analysis session): its
calls are made through this connector with a key minted for that session,
**metered to the person who asked and to the session's tile**, held by
their quota and the workspace's like any session of theirs, on the model
they picked from those this connector offers them there (the session's own
by default, else the workspace's default). Its ceiling is said before it
starts and held at every call (a "why": 16 calls, 600,000 prompt tokens;
an overview: 20 calls and 800,000 tokens, 30 and 1,200,000 for a session
of more than 60 calls — it reads a long one in one run, no windows). Its
requests are not kept for Diagnose context (an analysis is xbin Agent's,
which keeps none here); what it wrote is kept with the session it is about
— xbin Agent's in that session's own database, a captured session's sealed
beside its capture and deleted with it.

## Coding agents and terminals

Once the connector serves calls, the coding tools people run on tiles are
pointed at it — no sign-in, no setup — unless the person has a sign-in of
their own, which keeps working.

```sh
bx llm default set openai/gpt-5-mini --role harness   # the model harnesses start on
bx llm sessions                                       # what is in force
bx org agents --credentials connector                 # the connector, whatever people are signed in to
bx llm sessions agents=off                            # agent sessions get nothing of it
bx llm sessions terminals=off openai-env=on           # the terminal switches
```

### Agent sessions

An agent session (the Agent tab, `bx agent run`) starts its CLI with the
connector in its environment. What each harness gets:

| Harness | Through the connector | What xbind sets |
|---|---|---|
| xbin Agent | only — it has no sign-in of its own (D342) | `XBIN_LLM_URL`, `XBIN_LLM_KEY` (the session's key), `XBIN_LLM_MODEL` (the default model) and `XBIN_LLM_MODELS` (the models offered with their context windows, and `images: true` where the provider's list says one takes them, as JSON) — always: the connector alone serves it, as under `connector-only` below, whatever anyone chose. Where the connector can't serve the person (none set up, `agents=off`, no model they may use on that tile) it is unavailable, and said so with what an admin does |
| OpenCode | yes — beside the person's own providers | an inline config (`OPENCODE_CONFIG_CONTENT`) declaring the provider **LLM by xbin** with the connector's models, so they can always be picked — one whose provider's list says it takes images (`input_modalities`) declared so: OpenCode keeps a picture from a model it isn't told that of; its `model` — what makes it the session's default — only when the connector serves the session |
| Codex | yes — in place of a sign-in; on an upstream without a Responses API through the connector's translation (§Responses on a chat-only upstream) | codex-acp's gateway sign-in (`DEFAULT_AUTH_REQUEST`) and the connector as the session's model provider, with its model (`CODEX_CONFIG`, `MODEL_PROVIDER`) — over the person's `config.toml` — only when the connector serves the session |
| Claude Code | not yet | nothing: it speaks Anthropic's Messages wire, which the connector doesn't relay yet. It runs on the person's own sign-in |
| Gemini CLI | no | nothing: it has no OpenAI-compatible mode. Own sign-in only |

**Who serves a session**, first that says so:

1. the session's own choice — `llm: "connector" | "own"` on `POST
   /term/sessions`, `bx agent run --llm`;
2. the person's saved choice for that harness (`credentials` in their
   agent preferences, [protocol/agents.md](/docs/protocol/agents.md)
   §Agent preferences);
3. the workspace's credential mode (the agents policy, `bx org agents
   --credentials`; [auth.md](/docs/auth.md) §Agent constraints):
   `own-first` (the default) — the person's own sign-in when the session
   finds one in their `$HOME` (`opencode auth login`, `codex login --device-auth`; a
   provider key in the environment counts), else the connector;
   `connector-first` — the connector, unless a person or a session says
   their own.

`connector-only` is not a default but a rule: the connector serves,
whatever a person is signed in to or a session asks for, and a harness the
connector can't serve doesn't start (403, with the reason). The workspace
can set it, and **an org's model rule sets it on the org's tiles**: where
only private models (or a list of them) may see a tile's code, a coding
agent on its own sign-in would send that code to a model xbind can't see.
The connector then holds the rule on every call: a session's key carries
its tile, and a call for a model the tile's orgs don't allow is refused
(`403 xbin_llm_policy`), whatever the CLI asks for; the models a session is
offered, and the one it starts on, are the allowed ones.

**Where only the connector may serve, nothing fails open.** Under the rule:

- a session that can't be given the connector — no key could be made, no
  address to reach it at, nothing to configure its CLI with — does not
  open (`403`, with the rule and what is missing); it never opens on
  something else;
- the agent host must answer that the connector serves. One that answers
  otherwise, or nothing, has its session ended with the reason in the
  transcript; a session's row says `llm: "connector"` only after that
  answer, and the host gives it once;
- the CLI is configured so that nothing else can be picked: OpenCode's
  inline configuration names the connector's provider alone
  (`enabled_providers: ["xbin"]`), so neither a sign-in, a provider in the
  person's config nor OpenCode's free models appear in its list or can be
  set — unless a config file names `enabled_providers` or
  `disabled_providers` itself: OpenCode 2.5.1 ranks a file's lists (the
  person's global `opencode.json`, a tile's) above the inline one
  (1.18.32 didn't), and could then open the session on another provider's
  model. So the model an OpenCode session opens on is checked too, with
  every model it offers beside it (another provider's model in that list
  means another provider is enabled, and an agent defined in the tile
  could name it): one that isn't the connector's ends the session, with
  the model named in its transcript, before any prompt. Codex's session config names the
  connector as its model provider, over whatever `~/.codex/config.toml`
  or a project's names (this holds whenever the connector serves Codex,
  rule or not; checked again with codex-acp 2.15.0);
- a model a client asks a session to switch to — in `options`/`model` at
  the start, or `POST …/options` later — must be one of the connector's
  for that person and tile (`403` otherwise).

What the rule holds is the *session xbind starts and its calls through the
connector*. It does not stop a person from running a CLI on their own
sign-in in a plain terminal on the same tile — the terminal is theirs, and
has the network its tile's rules give it; an org that must keep code from
other models also sets the tile's `net` rules. And the configuration is the
CLI's own: someone with a shell in the session's sandbox can change what
that sandbox's CLI reads (the call policy on the connector's side, which
they can't change, is the control that doesn't depend on it).

Without the rule, a personal or project OpenCode config that sets its own
`enabled_providers` and leaves `xbin` out keeps OpenCode off the connector
even when the session asked for it: the list is theirs, and xbind doesn't
override it unless the rule says so.

The `agents` switch (`bx llm sessions agents=off`) takes the connector away
from agent sessions altogether.

So with `own-first` a person who signed OpenCode in keeps their models as
the default and gains the connector's in the picker, and a person with no
sign-in gets the connector's model — never, silently, OpenCode's own free
third-party models. Asking for the connector where it can't serve (Claude
Code, no default model) is refused with the reason; it is never dropped
quietly.

The session says what it runs on: a first line in the transcript when the
connector serves it, `llm: "connector" | "own"` in its row, and `GET
/agent/providers` tells a launcher beforehand, per harness
([protocol/agents.md](/docs/protocol/agents.md)). Where nothing holds the
CLI to the connector — no rule gives the session the connector alone, and
the harness keeps the person's and the project's own providers (OpenCode;
see above) — the row adds `llmOffered: true` and the first line says the
connector is *offered* as the default model. The Agent tab follows it: a
session's header says "on the workspace connector" only when the rule
holds it there or the harness's connector settings replace the person's
(Codex), else "offered: workspace connector"; and its launcher, before any
session has started, says "on" only when the rule is forced (`llm.forced`
on the provider's row) and "offered" otherwise.

The default model is `xbin/harness` — the `harness` role's model, else the
default model, else the first model an upstream lists — resolved when the
session starts. Only models whose ids are plain model names (letters,
digits and `. _ : / @ + ~ = , -`) are offered to a CLI: an upstream's list
is data, and an id with braces, quotes or spaces is never written into a
CLI's configuration (OpenCode's substitutes `{env:…}` and `{file:…}`); such
a model stays callable by its name. Codex has no metadata for a model it
doesn't know and says so in its answers ("Model metadata … not found") —
its one place for it is a catalog file in its own versioned format that
replaces its whole model list (`model_catalog_json`), which xbind does not
write; its own model names stay in its picker and work when an upstream
serves them or an alias maps them (§Model names).

### Terminals

A tile terminal gets, while the `terminals` switch is on (the default):

- `XBIN_LLM_URL` — the connector's OpenAI base URL as the terminal reaches
  it (`$XBIN_URL/api/xbin/llm/v1`);
- `XBIN_LLM_KEY` — the terminal's own LLM key.

```sh
curl -s "$XBIN_LLM_URL/chat/completions" -H "Authorization: Bearer $XBIN_LLM_KEY" \
  -H 'Content-Type: application/json' -d '{"messages":[{"role":"user","content":"hello"}]}'
OPENAI_BASE_URL=$XBIN_LLM_URL OPENAI_API_KEY=$XBIN_LLM_KEY some-tool   # one tool, on purpose
```

`OPENAI_BASE_URL` and `OPENAI_API_KEY` — the pair most tools read — are set
only with the `openaiEnv` switch (`bx llm sessions openai-env=on`), off by
default: everything started in the terminal inherits its environment, and a
tool that reads the key but not the base URL sends the key to OpenAI. A
person whose terminals hold no tile API token (no `termApi` grant) gets no
LLM key in one either; a guided sign-in's shell gets none.

### The tile window's assistant

The tile window's **Assistant** (D287) — **Assist** in its tool strip,
**Assistant** in a file's head, Ctrl/Cmd+L and Ctrl/Cmd+K in the editor —
calls the connector from the person's browser, with no key: each call is
the person's own (their session) and names the tile in `X-XBin-LLM-Tile`
(§Who may call). So:

- **Who may use it:** a person with terminal level on the tile, while the
  `agents` switch is on (`bx llm sessions agents=on`, the default) — the
  people switch doesn't matter then. Their calls are metered to them and
  the tile and held to the tile's orgs' model rules, as their agent
  session's on that tile would be. Anyone else only as the people switch
  admits them (by default: admins); a person who may only read the tile is
  then served as a reader — the assistant explains and proposes no change.
- **What an admin sets:** an upstream and a default model (the panel's
  model picker preselects the default; a person may pick another the
  tile's rules allow), the `agents` switch, quotas (§Quotas) — nothing
  else. Off, not set up, refused or over a limit, the panel says why in
  plain words and what an admin changes.
- **What it may do:** read the tile's files and propose changes, which the
  person accepts or rejects in the editor; nothing is written before that.
  It runs no command: that is the Agent tab's coding agents.

### The key

Every session has an **LLM key** of its own (`xbl_…`,
[auth.md](/docs/auth.md) §LLM keys) — never its terminal token, which is
the tile's API credential:

- good for `/api/xbin/llm/v1/…` only; anywhere else it is a `401`;
- metered to the person who opened the session and to the tile, and held
  by that person's quota;
- minted when the session opens, revoked when it ends — closed, crashed,
  restarted (the new session has a new key), xbind stopped. A resumed
  session gets a fresh one;
- an agent session's is in the agent's own environment only — not in the
  sandbox's, and not in the terminals the agent opens through xbind.
  Where the person's own sign-in serves a harness that takes the connector
  *in place of* a sign-in (Codex), the key is revoked at once.

Coding tools keep things: **Codex writes its environment, the key in it, to
`~/.codex/shell_snapshots/`**, and xbind does not clean a person's home.
What stays there is a key that stopped working when its session ended; for
as long as the session lives, whatever else reads that home (the person's
other terminals) could spend their quota with it — which a terminal of
theirs can already do with its own key.

What xbind itself keeps of a session's output masks LLM keys by their
shape (`xbl_[redacted]`): the session's log (`GET
/api/xbin/term/sessions/<id>/log` — the agent's stderr, where a hook may
print the environment) and the last lines xbind logs of a session that
died at start. A conversation's transcript is the person's own and is not
rewritten.

### The network path

The connector is reached at xbind's own address (`XBIN_URL`), which a
session's sandbox reaches whatever network scope it has — the tile's `net`
rules never block it. A session with **no network** (`net: none`) has no
route to xbind; it reaches the connector, and only the connector, through
one door: a port of its sandbox's gateway — `XBIN_LLM_URL` is then
`http://10.0.2.2:4180/v1` — forwarded to xbind's **LLM-only listener**,
which serves the three model routes to an LLM key and nothing else. "Its
model and no internet" is a complete session: nothing else of xbind, no
DNS, no other address answers there. (An xbind without the listener — it
could not open its socket — gives such a session no key and says so.)

A session that targets a **tile deployment other than the primary**
([tile-deployments.md](/docs/tile-deployments.md)) gets a key like any
other, which names that deployment; its calls are the person's — metered
to them, under the tile's model rule — and are not held to the tile's edge
policy, which governs what the deployment's own *backend* may use (a key
that backend asks for is: §Sandboxes made by a sandbox manager).

A provider's short-term rate limit, and too many of the person's calls at
once, are first waited out by the connector (§When the provider
rate-limits): the session's CLI sees a slower answer, not an error.
When the connector refuses an agent session's call — a quota reached
(`xbin_llm_quota_exceeded`), too many calls at once for longer than the
hold (`xbin_llm_busy`), a model nothing serves (`model_not_found`), a
provider's own error — xbind
says so in the session, as a line of its own with the code and the
message: a coding CLI often keeps such an answer to itself (OpenCode waits
out a `429`'s `Retry-After` in silence, until midnight UTC for a daily
quota). The line is said once per kind while the CLI keeps retrying; the
turn is the person's to cancel. A terminal's tools show the answer
themselves.

### Sandboxes made by a sandbox manager

A coding agent the agent template runs lives in a sandbox a manager tile
made ([sandbox-manager.md](/docs/sandbox-manager.md)), which by design
reaches nothing of xbind. Two things connect it:

- **the sandbox** is created with the connector asked for (`llm: true` in
  the manager's create request; on xbind's own runtime `net.llm`). xbind
  then forwards one port of the sandbox's gateway —
  `http://10.0.2.2:4180/v1` — to its **LLM-only listener**: the three
  model routes for an LLM key, nothing else of xbind, with any egress
  class, `none` included. The sandbox's row names the address (`llm.url`);
  a manager or an xbind that doesn't know the field leaves it out, and the
  consumer runs the agent on its own sign-in;
- **the key** is the consumer's *backend's* to ask for: a tile whose `llm`
  slot is bound to `xbin:llm` calls `xbin.LLMKeyFor`
  ([sdk.md](/docs/sdk.md); `POST /api/xbin/llm/keys`) with its own
  credential, for the person it acts for (its partition's; nobody for a
  backend that serves everyone), hands the key to the agent as an exec's
  environment, and revokes it when the run ends. Its frame, a terminal and
  an agent session on the tile get none (`403`): a credential a browser or
  a shell holds must not become a key that outlives it. Such a key lives a
  day at most and is renewed by its backend for a run that goes on
  (`xbin.RenewLLMKey`); a tile holds at most 64 live keys for one person
  and 512 in all (`429 xbin_llm_keys`); it names the backend's deployment
  and is held to the tile's edge policy for that deployment on every call.

The agent template does both: bind its `llm` slot to `xbin:llm` and a
coding agent with no sign-in of its own — none saved by the person, none in
the sandbox — starts on the connector, provided the workspace set a model
for coding agents (with none, it says so and runs on its own sign-in: a CLI
left to pick its own model would not be on the connector at all). In a
sandbox with **no egress** the connector is the one thing reachable, so the
agent runs on it whatever sign-in the sandbox holds — or doesn't start,
with the reason.

One thing a consumer and its people should know: **a sandbox shared
between people shares its processes' environment.** A member who can run
commands in a sandbox can read the environment of a coding agent another
member's run started there, its LLM key included — for as long as that run
lives, they could spend that person's quota with it. It is the same reach
they have to every file in the sandbox; share a sandbox with people you
would share the run with.

## Usage

```sh
bx llm usage                       # this month so far, per day
bx llm usage --month --user bob    # per month, one person (admins)
```

Counters per UTC day, person, tile and model: requests, input and output
tokens, cached and reasoning tokens, and cost where the model has a price.
The counters are counts only — never a prompt, an answer or a key. A person
reads their own rows (`GET /api/xbin/llm/usage`), a workspace admin
everyone's. They live in `data/llm/usage/<YYYY-MM>.json`, 24 months of
them. What an agent session sent is kept elsewhere, with the session and
for its person alone: [What is kept of an agent session's
calls](#what-is-kept-of-an-agent-sessions-calls).

## What is kept of an agent session's calls

The connector keeps no bodies of its own. **An agent session's model
requests** — a coding agent of a tile agent session (Codex, OpenCode, …)
on a key minted for that session — **are kept with that session, for its
person's "Diagnose context"** (D354, [protocol/trace.md](protocol/trace.md)):
exactly what the coding agent sent and exactly what the connector sent on
(after translation, a namespace's tools, the model rewrite), each call's
attempts and timing, and what came back (its text, its reasoning, the tool
calls it asked for, its usage with cached tokens).

- **For its person alone.** Only the session's own person, signed in as
  themselves, reads them: no workspace admin — whatever pass they have to
  a session elsewhere — nobody viewing the workspace as the person, no
  tile's credential and no session's (a terminal's or an agent session's
  token, an LLM key) — not even the session's own.
- **Sealed.** Every byte of them is encrypted (AES-256-GCM) before it
  reaches the disk, under a key the workspace's vault derives for that
  person's account; nothing of a request is on disk in the clear at any
  moment. With the vault sealed nothing more is kept (the calls made
  meanwhile are listed as not kept) and nothing kept can be read; a
  workspace with no vault (`--insecure-vault`, `--no-auth`) keeps none.
  It is the vault's boundary, as for encrypted homes
  ([isolation.md](/docs/isolation.md#your-home-and-what-the-host-sees)): a
  stolen disk or a copy of the workspace gives ciphertext; xbind's own
  user, while the vault is open, is inside it.
- **Deleted with the session.** They live beside the session's history
  entry (`data/agent-trace/`, as the entry is under `data/agent-history/`)
  and go with it: deleting the entry, the history keeping only the newest
  20 per person and tile, a resume replacing it, a session that never took
  a prompt. At most 64 MiB a session: past it, the oldest calls' own parts
  go first, and those requests say they can no longer be shown whole.
- **Its analyses with it.** What "Summarise" and "Why?" wrote of such a
  session (it quotes the requests) is kept the same way: sealed under the
  same key, beside the capture (`<id>.analyses/`, one file per analysis,
  the newest 20), read under the same rule, and deleted on every path the
  capture is (D356, [protocol/trace.md](/docs/protocol/trace.md)
  §analyses).
- **Switchable off.** Each person: Settings, You, Coding agents, "Keep my
  agent sessions' model requests for Diagnose context" (on by default;
  agent preferences `keepRequests`) — switched off, a session started then
  keeps nothing, running ones stop keeping, and one click deletes what was
  kept (`DELETE /api/xbin/agent/requests`). The workspace: Settings,
  Workspace, Coding agents (`bx llm sessions keep=off`; the connector's
  `sessions.keep`) — off, nobody's is kept from then on. Each agent
  session says in its transcript, when it starts on the connector, whether
  its requests are kept.
- **Not these.** xbin Agent's calls are kept by its own engine, in its own
  store (protocol/trace.md); a coding agent on its own sign-in never
  reaches the connector; a terminal's key and a component's are kept for
  no session.

**A call you abandon is not free.** Providers report a call's usage at the
end of its answer and bill what they generated. So when a client goes away
(or stops reading for two minutes), the connector keeps reading the
provider's answer for a grace of 5 seconds (`XBIN_LLM_CANCEL_GRACE`) to
catch that usage, then ends the provider's call. If the usage came, the
call is metered exactly. If it didn't, the call is charged an **estimate**
— one input token per four bytes of the request, one output token per
stream event relayed (per four bytes of a plain answer) — and the row
counts it under `estimated`. The same estimate covers a provider that
reports no usage at all. Quotas see estimates like any other use.

**Backups.** `data/llm/` — the settings, the sealed keys and the usage
files — is the daemon's own state, like the rest of `data/` outside tiles'
resources: no tile backup contains it, and restoring a tile changes none of
it. Whoever backs up the workspace directory backs it up. After restoring
that directory, settings and usage are as they were; `keys.json` opens only
with the vault barrier it was sealed under (the same `data/vault/`
restored, unsealed with its passphrase) — otherwise upstreams read "its key
is missing" and the keys are set again.

## Quotas

```sh
bx llm quota set default tokens/day=2M cost/month=50     # each person
bx llm quota set user:bob tokens/day=unlimited           # one person
bx llm quota set org:interns tokens/day=200k action=warn # an org's members
bx llm quota set workspace cost/month=500                # everyone together
bx llm quota show bob                                    # bob's limits as they stand
```

A quota limits tokens (input + output) and cost (USD) per UTC day and per
UTC month. Reaching a limit either **stops** the person's calls (the
default) — `429` in OpenAI's error shape, naming the quota and when it
resets — or **warns**: the call goes through with an `X-XBin-LLM-Quota`
header, and the person's status (`bx llm`, `GET /api/xbin/llm`) shows it.

Whose quota applies to a person, each limit on its own:

1. their own override (`user:<id>`), whichever way it points;
2. else their orgs' overrides: the **most generous** any of their orgs
   sets for that limit (`unlimited` beats every number);
3. else the default.

An org override replaces the default for its members; a person in several
orgs gets the best of them, as with access. The `workspace` quota is checked
for every call as well, and is the only one for calls nobody acts in.

A quota is checked before a call starts, against what is already metered:
the calls in flight when a limit is reached finish. A limit can therefore
be passed by at most what one caller's calls in flight use — 16 calls by
default (`bx llm concurrency`).

**Cost quotas and models without a price.** A cost limit counts the calls
whose model has a price: the upstream's `prices` (an entry `"*"` prices
every model the table doesn't name: `bx llm upstream set openai --price
'*=5:15'`), else what the provider itself reported. A call on a model with
no price at all counts for nothing toward a cost limit; it is marked
`unpriced` in usage, token limits still hold it, and while cost limits are
in force and such calls exist this month, workspace admins see one alert
naming the models.

### When a limit is reached

- **The person** reads it on `/xbin/llm` — their own page shows each limit
  as a bar and says in a sentence what ran out and when it is back — and
  in the refusal of their call (`429`, a stopping limit) or its
  `X-XBin-LLM-Quota` header (a warning one). `GET /api/xbin/llm` answers a
  person's own `quota` whether or not the people switch admits their
  direct calls: the calls tiles make for them count against the same
  limits.
- **The workspace's admins** get an alert (`GET /api/xbin/alerts`, kind
  `llm-quota`; a banner in an admin's shell, the admin console's alert bar)
  naming
  the person, the limit, where it comes from — their own quota, an org's,
  the default — whether their calls are refused or only warned about, when
  it resets, and `/xbin/llm`. A workspace quota that refuses every call is
  critical. More than five people at a limit are one alert. It goes when
  the window resets or the quota is raised.

## Keys and the vault

A key an admin sets is stored in xbind's vault — sealed in
`data/llm/keys.json` under the vault barrier ([auth.md](/docs/auth.md)
§Encryption at rest) — and never answered by any API: reads show whether a
key is set and, while the vault is open, its last four characters.

| Vault | What the connector does |
|---|---|
| open | keys are read and stored |
| sealed | calls to an upstream whose key is in the vault answer `503 xbin_vault_sealed` until an admin unseals; setting a key is refused; nothing decrypted is kept across a seal. Upstreams of the host's file keep working (their keys are files) |
| not set up (production before `bx vault unseal`) | as sealed; a key is never written in the clear where a vault is meant to exist |
| plaintext (`--insecure-vault`, `--no-auth`) | keys are kept in the clear, mode 0600, like every vault file in that mode, and sealed by the first read after a vault is set up |

No request or response body is ever logged, and no key; an agent
session's requests are kept only as [above](#what-is-kept-of-an-agent-sessions-calls),
sealed. A provider's
refusal of the workspace's key reaches the caller as a `502` of the
connector's own, never as the caller's `401`.

## The host's file (`XBIN_LLM_CONFIG`)

Whoever runs xbind can configure the connector from a file, and what the
file sets is **locked**: the page and the admin console show it read-only
with **Set by your host** and its controls disabled, and the admin API
refuses to change it. A hosted instance uses it to
bring its own models and hold quotas the workspace's admins can't lift.

```jsonc
// XBIN_LLM_CONFIG=/etc/xbin/llm.jsonc
{
  "people": "everyone",
  "upstreams": {
    "house": {
      "baseURL": "https://llm.internal.example/v1",
      "keyFile": "llm.key",              // relative to this file; one line
      "models": ["gpt-5", "gpt-5-mini"],
      "private": true,
      "prices": { "gpt-5": { "in": 1.25, "out": 10, "cachedIn": 0.125 } },
      "windows": { "gpt-5*": 400000 }    // context windows its list doesn't say (§Context windows)
    }
  },
  "defaults": { "model": "house/gpt-5", "roles": { "harness": "house/gpt-5-mini" } },
  "aliases": { "*": "house/gpt-5" },
  "sessions": { "agents": true, "openaiEnv": false, "keep": true },
  "quotas": {
    "workspace": { "costPerMonth": 500 },
    "default": { "tokensPerDay": 2000000 }   // a ceiling: admins may narrow it per user or org
  },
  "workspaceAgent": { "enabled": true, "who": "admins" },  // not the connector's: workspace agents (below)
  "agentSignIns": true,                  // nor this: people may save coding-agent sign-ins (below)
  "agentSignInTrust": true               // …and may trust a tile that isn't only theirs (below)
  // "lockAll": true                      // every setting is the host's
}
```

- The settings are the admin API's (`enabled`, `people`, `upstreams`,
  `defaults`, `aliases`, `sessions`, `quotas`), with a key named by file
  (`keyFile`).
- **What it sets is locked, piece by piece**: `enabled`, `people`, each
  upstream it defines, the default model, each role and alias it names,
  each `sessions` switch it sets (`agents`, `terminals`, `openaiEnv`,
  `keep`),
  and each part of `quotas` it mentions (`workspace`, `default`, `users`,
  `orgs` — an empty `{}` locks that part with nothing in it). What it
  leaves out stays the admin's: their own upstreams, other aliases, the
  quota parts it didn't mention.
- `"lockAll": true` makes every setting the host's: the admin's own
  settings and upstreams are not in force, and what the file leaves out
  keeps its default.
- **The host's quotas are a ceiling.** `quotas.workspace` holds everyone
  and nothing lifts it. `quotas.default` holds each person, and the
  workspace's admins can only narrow it: a per-user or per-org entry of
  theirs that is lower applies (it may warn at its own value; the host's
  limit still stops), one that is higher or `unlimited` gives nothing. The
  host's own `users` and `orgs` entries are the host's to give and may
  exceed its default.
- `concurrency` (calls in flight per caller) and `rateLimitHold` (how
  long a rate-limited call is held, seconds) are lockable like the rest.
- The file is read at boot — xbind does not start with a file it can't
  read, so a host never runs without the limits it wrote — and again when
  it or a key file changes (looked at every couple of seconds while the
  connector is used). A change that is invalid is refused: the last good
  file stays in force, xbind's log says why, and the admin's view says the
  host's configuration could not be read.
- Reads mark each locked setting: `locks: {"defaults.model": {"locked":
  true, "reason": "set by your host"}}`; a write to one answers `409` with
  the settings it named.
- **`workspaceAgent`** (D237) is the file's one key that isn't the
  connector's: the host's say over workspace agents
  ([workspace-agent.md §Set by your host](/docs/workspace-agent.md#set-by-your-host)),
  read, validated and reloaded with the rest of the file and locked the
  same way. `false` locks them off; `true` locks them on and leaves who
  gets one to the admins; `{"enabled": true, "who": "admins" |
  "everyone"}` locks who too — `"admins"`: every admin account has an
  agent of its own (those there when the key appears, and each made
  after; taken back when they stop being admins). What the key wrote is
  taken back when it changes or goes, and nothing else. Its `web` and
  `mcp` members are the workspace agents' web and MCP policy (D239): a mode
  there is a preset and a ceiling an admin may narrow, not a lock;
  without `enabled` the switch stays the admins'. `contextBudget` (D246)
  is the same kind of preset and ceiling for how much of a conversation a
  workspace agent keeps (tokens, 32 000 to 10 000 000; the default
  1 000 000) — which is not a spend limit: this file's `quotas` and the
  admins' are. `lockAll` doesn't touch the key.
- **`agentSignIns`** (D230) is its sibling: `true` or `false` sets — and
  locks — whether people may save coding-agent sign-ins
  ([agent-signins.md](/docs/agent-signins.md)). Absent, the switch is the
  admins' (`PUT /agent/signins/policy`). `lockAll` doesn't touch it.
- **`agentSignInTrust`** is the same for the switch beside it: whether
  people may trust a tile whose source isn't only their own and have
  their saved sign-in used there (`policy.trust`). `false`: a saved
  sign-in is used only on a tile that is its person's alone, and the
  sessions that ran on someone's trust are ended — also when the file
  changes under a running xbind. Absent, the admins decide (allowed by
  default).

## Limits today

- Responses calls for an upstream without a Responses API are translated
  to chat completions (§Responses on a chat-only upstream); OpenAI's
  stored conversations and hosted tools don't exist there.
- One upstream kind: OpenAI-compatible APIs. Anthropic's Messages wire is
  not relayed yet; Claude models are reachable through a provider that
  serves them on the OpenAI wire.
- The `llm-gw` tile can't be an upstream yet (the connector has no identity
  to call a tile with); bind tiles to one or the other.
- The connector retries only a short-term rate limit (§When the provider
  rate-limits): a provider's `5xx` passes with its `Retry-After`, and the
  client's own retry applies. Quotas are never waited for: the shortest is
  a day.
- Responses calls run in the background (`background: true`) are refused.
- Reasoning effort is mapped onto a model's levels; there is no ceiling per
  upstream yet, no token-budget or numeric (1–100) knob, and no request
  patch for a model whose wire isn't OpenAI's (§Reasoning effort).
- Claude Code and Gemini CLI can't run on the connector yet (their wires
  aren't relayed), and a session with no network can't reach it.
- A person is told about their quota on `/xbin/llm` and in their calls'
  answers; their shell has no banner for it (the alert is the admins').
- Calls a tile makes for nobody in particular are held by the workspace
  total only; usage lists them as their own row, *no person*.
