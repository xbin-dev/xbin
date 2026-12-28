# Scheduled jobs

A **scheduled job** is a prompt that xbind runs on a tile on a schedule, as
a turn of xbin Agent: "every weekday at 09:00, check the dependencies and
open a change proposal for what is out of date", "every 6 hours, read the
backend's logs on `dev` and summarise new errors". Each run is a new tile
agent session of the job's owner that xbind starts with nobody connected,
works until its turn ends, and closes; its transcript stays in the tile's
history like any session's (D346).

The routes: [protocol/agent-jobs.md](/docs/protocol/agent-jobs.md). How an
agent proposes one: [agent-tools.md](/docs/agent-tools.md#scheduled-jobs).

## Where they are

- In the tile's window: **Scheduled** in the tool strip opens the tile's
  jobs — yours — as a table: name, cadence in words ("every day at 09:00"),
  next run, the last outcome and when, a switch, **Run now**. A row opens
  the job: its prompt, cadence, time zone, deployment, time limit, when it
  notifies you, and its last runs, each with a link to its session in
  history. **New job** makes one. The window's start page shows the table too; a job's runs are listed
  under their job, not among the start page's recent sessions.
- Settings › Coding agents: all your jobs across tiles, with their
  switches.
- `bx agent jobs list | add | show | on | off | run | remove | notify`
  ([bx.md](/docs/bx.md#agent-sessions)).
- A notification about a job links to it (`agent-jobs/<id>`, D347): in the
  web it opens the tile's window on **Scheduled** with the job open
  (`?tile=<tile>&job=<id>`).

## What a job is

| | |
|---|---|
| tile | where it runs; a job is one person's on one tile |
| name | one line |
| cadence | a 5-field cron expression — minute, hour, day of month, month, day of week: `0 9 * * 1-5` — or `@every <duration>` (`@every 6h`), or `@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly` |
| time zone | the zone the cadence is read in: yours, taken from your browser when you create or enable a job (else xbind's own) |
| prompt | what each run is asked — complete on its own: a run remembers nothing of earlier runs or of the conversation a job was proposed in |
| deployment | optional: the tile's deployment a run's session works on, `dev` say |
| model | optional: the model a run starts on; else the workspace's default for coding agents |
| time limit | how long a run may take: 30 minutes, at most 2 hours |
| notify | when you are told of a run (D347, below): **failures** — and whatever its agent tells you — the default of a new job; or **always**, every run's end — a job made before this setting existed keeps that |
| state | **proposed** (an agent proposed it; it runs nothing), **on**, **off** |

## Who it runs as, and what it can touch

A run is **your session**, opened as you would open one on the tile
yourself, by default, and no wider:

- the coding agent is **xbin Agent**, on the workspace's language models
  (the LLM connector) — counted in your model quota and in your open
  sessions, like a session you open;
- in its hands-off mode ("Work without asking"): nobody is there to approve
  a step, and the tile's sandbox bounds what it reaches;
- with the network, tile API and home a session of yours on that tile gets
  by default, its deployment as the job names it;
- **never with a saved sign-in** of yours (Claude Code, Codex…): a run
  is xbind acting for you on a schedule, not you at a client, and a saved
  sign-in goes only into a session you open yourself. A sub-agent it
  starts runs on the workspace's models too.

At every run, at the moment it starts, xbind checks — and skips the run,
saying why, when one fails:

1. the job is on;
2. its previous run has ended (one run of a job at a time);
3. scheduled jobs are on for the workspace (the setting below);
4. your account still exists and is enabled;
5. the tile exists and is enabled;
6. you may still open a terminal on the tile — the level starting its
   agent needs;
7. xbin Agent can run for you there: the tile's coding-agent rules allow
   it, and a model is connected that you may use.

**Three skips in a row for the same reason switch the job off**, and you
get one notification saying why. (Scheduled jobs being off for the
workspace never counts toward that: your jobs wait for it to come back.)
Losing access to a tile means its jobs stop running for you — xbind never
starts a session you couldn't start yourself.

## A run's changes go live like any turn's

A run is a turn of a coding agent like yours. While it works the tile is
**held** like during any agent turn — its saves reload and rebuild nothing
— and when its turn ends **the tile reloads and rebuilds once** if it
changed ([agent-tools.md](/docs/agent-tools.md)). On a tile without
deployments that means **a run's changes go live for everyone at the end of
its turn**, with nobody watching. If a job must not touch what people use,
bind it to a deployment — `dev` — and promote what it did yourself
([tile-deployments.md](/docs/tile-deployments.md)).

## How a run ends

- **Finished** — its turn ended; the agent's last answer is the run's
  summary, on the job.
- **Failed** — its turn ended in an error, its session ended mid-turn, or it
  couldn't start; the reason is on the job.
- **Stopped** — its time limit cancelled the turn, or someone stopped it.
- **Needs you** — while it runs, its agent asked you something (a question,
  a permission): the job shows the needs-you mark and you get a
  notification; open its session and answer there. A run that waits past
  its time limit is stopped.

Its session is then closed and kept in the tile's history (a job's runs are
kept apart from your own sessions: its newest 10).

## When you are told (D347)

A job's **notify** setting says which runs you hear about — in your
notifications, on the web and on your phone. One that says a run finished
is quiet; the others stand in front of you until the thing is done or you
put them away (D438):

- **Failures, and when its agent tells you** (`failures`, a new job's
  default, preselected): a run that **fails** or is **stopped** at its
  limit, and one that **needs you**. What a run asked ends with your answer,
  given anywhere, or with the run. A job has one failure standing, its
  latest: a run of it that finishes ends it, and so do **Run now** and
  deleting the job. A run that finishes quietly tells nobody — its summary is on
  the job. Its agent tells you itself, with the door's
  [`notify_user`](/docs/agent-tools.md#notify_user), at the level it
  picks, when what the job looks for is there: a run's prompt ends with a
  line saying so ("… hears of it only if it goes wrong or you ask them something.
  When what this job looks for is there, tell them with xbin's notify_user
  tool — and only then."). Write the prompt as the condition: "tell me when
  ACME's price is below 100".
- **Every run's end** (`always`): **one notification** for each run — how
  it ended, its summary's first line, quiet when it finished (or you stopped
  it) — or that it waits for you, which its end then replaces. The run's prompt says so, and that `notify_user` isn't
  needed. A job made before the setting existed keeps this.

**A run knows what earlier ones told you.** It is a session of its own, so its
prompt also names what the job's runs told you with `notify_user` and none has
said is done, and what they told you quietly in the last week ("Earlier runs told
alice, and haven't said that it is done: acme-below-100 (…, 26 h ago)."): the run
that finds it settled ends it, with the key and `done: true`, and nothing is told
twice. It doesn't say whether you opened or put away any of it. Only this job's,
and only to its own runs.

A skipped run notifies nothing, except the "switched off" one, whichever
the setting; that one ends when the job is on again. Change it on the job (Notify me), or `bx agent jobs notify <id>
failures|always`. Notifications about a job are grouped under it
(`agent-jobs/<id>`); a run's own `notify_user` calls are grouped under its
session.

## When it runs

- At its due times, in its time zone. A run that is due while the previous
  one still goes on is skipped (see above).
- **Runs are at least 15 minutes apart**: a cadence that comes due more
  often (`*/5 * * * *`, `@every 10m`) is refused, with a sentence.
- A run that fell due while xbind was down runs **once** when it starts
  again — not once per due time it missed — within half a minute of it.
- A job you switch on (or whose cadence you change) counts from then:
  nothing it would have run while it was off runs.
- At most 4 runs run at once in the workspace; the rest wait their turn, in
  the order they came due, and are checked again when it comes.
- **Run now** runs a job at once, outside its schedule, checked the same
  way (it says why when it can't).

## Limits

| | |
|---|---|
| jobs a person has on one tile | 8, whatever their state |
| gap between two runs | at least 15 minutes |
| runs of one job at a time | 1 |
| runs at once in the workspace | 4 |
| time limit of a run | 30 minutes by default, at most 2 hours |
| prompt | 16 KiB |
| runs kept on a job | the last 20 (and skips) |

## How an agent proposes one

An xbin Agent session can **propose** a job on its tile for its person with
the door's tool `schedule_propose`
([agent-tools.md](/docs/agent-tools.md#scheduled-jobs)). A proposal runs
nothing. It shows in the conversation as a card — the job's name, its
cadence in words, the prompt's first lines — with **Enable** as the one
click, and in the tile's Scheduled table as **Proposed**, with the needs-you
mark. **Only you can enable it**, in your own signed-in session: no agent,
terminal or tile can switch a job on, change what it runs, or run it now.
`bx agent jobs add` in a terminal makes a proposal the same way.

## For admins

One workspace setting, **agentJobs** (on by default): the settings
window's Workspace › Coding agents, or `bx settings agent-jobs on|off`. Off,
no scheduled job runs and none can be created or switched on; runs under way
go on to their end.
