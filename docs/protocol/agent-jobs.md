# Protocol: scheduled tile-agent jobs

A **scheduled job** is a prompt xbind runs as a tile agent turn on a
schedule: a new session of xbin Agent on the job's tile, as its owner,
with nobody connected (D346). What a job is, who it runs as and what it can
touch: [agent-jobs.md](../agent-jobs.md). The agent's side — proposing a
job from a session: [agent-tools.md](../agent-tools.md#scheduled-jobs).

Who calls what:

- **A person in their own signed-in session** — a browser, the app, an
  enrolled device — reads, creates, changes, switches on and off, runs
  now and removes their own jobs. Changing a job, switching it on or off
  and running it now are such a session's **alone**: never a terminal's or
  an agent session's token, a tile's frame or backend, view-as, the
  person's workspace agent or the root token (403; these four routes are
  PersonOnly too).
- **A terminal's token** — a shell's, or an agent session's `XBIN_TOKEN` —
  reads its person's jobs on its own tile, creates one there as a
  **proposal** (it runs nothing until the person enables it) and removes
  one there: exactly the door's tools. `bx agent jobs` in a terminal.
- **View-as** reads; every write of it is refused.

Everyone sees their own jobs only: another person's job is 404.

```
GET    /agent/jobs                      a person (view-as reads), a terminal's token (its tile); ?tile= narrows. {jobs, on, minEvery, maxPerTile, defaultLimitMinutes, maxLimitMinutes, timezone}
POST   /agent/jobs                      a person (on or off), a terminal's token (a proposal on its tile). {tile, name, cadence, prompt, timezone?, model?, deployment?, limitMinutes?, notify?, state?} → the job
GET    /agent/jobs/<id>                 a person, a terminal's token (its tile's). the job, its last runs
PATCH  /agent/jobs/<id>                 a person's own session alone. {name?, cadence?, timezone?, prompt?, model?, deployment?, limitMinutes?, notify?} → the job
DELETE /agent/jobs/<id>                 a person, a terminal's token (its tile's). → {removed}; a run under way ends with it
POST   /agent/jobs/<id>/on              a person's own session alone. {timezone?}: switch on — enable a proposal → the job
POST   /agent/jobs/<id>/off             a person's own session alone. → the job
POST   /agent/jobs/<id>/run             a person's own session alone. run now (judged now; 409 with the reason) → the job
```

## A job

```
{ id, tile, owner,          // owner: the person's user id
  name,                     // one line, at most 80 bytes
  cadence,                  // "0 9 * * 1-5" (5 fields: minute hour day-of-month month day-of-week),
                            //  "@every 6h", or @hourly | @daily | @weekly | @monthly | @yearly
  timezone?,                // IANA zone the cadence is read in; absent: xbind's own (the list's timezone)
  every,                    // the cadence in words: "on weekdays at 09:00", "every 6 hours"
  prompt,                   // what each run is asked (at most 16 KiB)
  model?,                   // the model a run's session starts on; absent: the connector's default
  deployment?,              // the tile's deployment a run's session is bound to; absent: the default
  limitMinutes,             // a run's time limit: 1–120, 30 by default
  notify,                   // when its person is told of a run (D347): "failures" — a failed, stopped or
                            //   needs-you run, and what its agent tells them (notify_user); a new job's default —
                            //   or "always", every run's end (a job from before D347 answers "always")
  state,                    // proposed | on | off
  by,                       // person | agent (the door's schedule_propose) | terminal (bx in a terminal)
  proposedIn?,              // the session an agent proposed it in
  created, updated, enabled?, covered?,   // RFC 3339; covered: every due time up to it was taken
  next?,                    // the next due time (only while on)
  queued?,                  // a due run waits for a slot (at most 4 runs at once in the workspace)
  needsYou?,                // it waits for its person: a proposal, or a run whose agent asked something
  offWhy?,                  // xbind switched it off: three skips in a row for this reason
  skips?,                   // skips in a row for the same reason, so far
  running?: run,            // the run under way
  runs: [run] }             // its last 20 runs and skips, newest first

run: { id,
  trigger,                  // schedule | missed (a due time that passed while xbind was down) | now
  due?,                     // the due time it is for (absent: Run now)
  start, end?,
  outcome,                  // running | needs-you | finished | failed | stopped | skipped
  reason?,                  // why it failed, stopped or was skipped, in words
  summary?,                 // the agent's last answer (at most 4 KiB)
  session?,                 // its session: live while it runs (/term/sessions/<id>), then in
                            //  GET /agent/history under the same id; absent: no session started
  needsYou? }               // its agent asked its person at some point
```

`POST /agent/jobs` from a person makes the job **on** unless it says
`state: "off"`; a person makes no proposal. From a terminal's token it is
always a proposal on the token's own tile: `state` absent or `proposed`,
`tile` absent or the token's own (403 otherwise).

Refusals, each with a sentence in `error`: 400 a cadence whose due times
come closer than 15 minutes apart, or never come (`*/5 * * * *`, `@every
10m`, `0 0 30 2 *`), a time zone that isn't one, a field out of its bounds
or unknown; 403 a caller this route isn't for, or a tile the person may not
open a terminal on (creating, switching on); 404 no such tile, or not the
caller's job; 409 the person has 8 jobs on the tile already, the workspace
setting `agentJobs` is off (nothing can be created or switched on), a Run
now that can't run now (with the check that failed), a run already waiting
for its turn.

`POST /agent/jobs/<id>/on` takes `{timezone}`: the enabling person's zone
(the web page sends the browser's), used when the job names none — a
proposal's. A job switched on counts its due times from then: nothing it
missed while off or proposed is run. A new cadence of a job that is on
counts from the change, too.

## Runs

At every due time, and at Run now, xbind makes these checks at the moment
the run starts, in this order; the first that fails is the run's `reason`
and no session is started (`outcome: skipped`):

1. the job is on;
2. its previous run ended;
3. the workspace setting `agentJobs` is on;
4. its owner still exists and is enabled;
5. the tile exists and is enabled;
6. the owner may still open a terminal on the tile;
7. xbin Agent can serve the owner there (the tile's coding-agent rules
   allow it; a model is connected that they may use).

Three skips in a row for the same reason switch the job off (`offWhy`), and
its owner is told once; the workspace setting being off never counts
toward that. A due time is taken once: a restart doesn't run it again; due
times that passed while xbind was down are **one** run at its start
(`trigger: missed`), within 30 seconds of it.

A run that passed is a session of the owner's: `POST /term/sessions` as
they would make it on the tile by default — provider `xbin` in its mode
`auto`, the job's model and deployment, no saved sign-in, nothing a default
session of theirs wouldn't have — whose row and history entry carry
`job: <id>`. Its first message is the job's prompt, shown in the transcript
as sent by a scheduled job (`message.delta` `from: "schedule"`). It ends:

- `finished` — the turn ended; `summary` is the agent's last answer;
- `failed` — the turn ended in an error, the session ended mid-turn, or it
  couldn't start (`reason`);
- `stopped` — its time limit cancelled the turn (the session is ended if the
  turn doesn't end 30 seconds later), or a person stopped it.

While its agent waits for an answer (a permission request, a question),
`running.outcome` is `needs-you` and `needsYou` is true; the person answers
in the session itself, like any. Then the session is ended — its transcript
stays in `GET /agent/history` (a job's runs are kept apart from the
person's own sessions: the newest 10 of each job) — and the owner gets one
push (kind `agent.turn`, link `agent/<session>`; a run that waited for them
was pushed when it began to wait, under the same collapse id, which the
end's replaces). A skip pushes nothing, but the "switched off" one.

## The event

```
{"type":"agent-jobs","component":"apps/crm","data":{"op":"changed","id":"3f…","tile":"apps/crm","owner":"alice","state":"on"}}
```

`op` is `changed` (the job, or a run of it: started, waiting for its
person, ended, skipped) or `removed`. Only its owner's sockets hear it;
re-read `GET /agent/jobs/<id>`.

## What an app needs

The routes above and the event; the cadence's words (`every`) and the next
due time (`next`) are xbind's, so no client parses a cron expression. A
session's row (`GET /term/sessions`) and a past session's meta (`GET
/agent/history`) carry `job` when the session is a run of one.
