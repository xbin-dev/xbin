# The agent's automations

Conversations that start without anyone typing. **Automations** in the
agent's list opens them, with what is new since you looked. In the app they are
one list: what needs you first, then by when each runs next; a swipe runs one
now, pauses it or deletes it. **New** makes a
schedule, a watcher or a trigger; a channel appears by itself.

![A schedule, a watcher, a channel or a trigger starts a conversation in its class](img/agent-automations.svg)

Each has a class ([agent-chat.md](/docs/agent-chat.md#class)): the tools its
runs get. The class is chosen when the automation is made. Its owner runs,
edits and restarts it. A manager can switch another person's off, or delete
it, and sees only a summary of it.

## Schedules

Work at a time, or again and again: a cadence from the list, or a cron line
of your own (`0 9 * * *`, `@every 30m`). A cron line is read on the clock of the
machine xbin runs on; `CRON_TZ=Europe/Warsaw 0 9 * * *` names another. In the
app you pick days and a time, which are your own clock's wherever xbin runs.
Where a line's clock isn't yours, its words say so: "Every day at 09:00, New
York time". Each run is a new conversation, or
one thread that goes on from the last run. **Start afresh** gives a thread a
new conversation at its next run; the old one stays.

## Watchers

A watcher looks at something again and again, and speaks up only when it has
changed. Rounds with nothing new are not kept.

## Channels

A chat platform's bot, answered by this agent. A tile made from the
`agent-messaging-bridge` template connects the platform: bind it to this
agent, and its channel is listed here ([agent-inbox.md](/docs/agent-inbox.md)
is the contract between the two). Until a manager **claims** it, the bot
ignores every message. Claiming makes its conversations yours, or your
team's, under the rules you set. They can be changed at any time.

![Who may talk to the bot, and the class each gets](img/agent-channel.svg)

- **Pairing**. A new person who writes to the bot gets a code, valid for an
  hour. With an account here they link it themselves, on the bridge's page.
  Otherwise they tell you the code, and you approve it.
- **People**. Someone linked speaks as themselves until they are unlinked.
  Someone you forget pairs again next time.
- **Trusted**. Every reply in a chat leaves the workspace. So a conversation
  there runs in a class that reaches outside and has no internal systems. The
  rules can let trusted people and groups reach internal systems all the
  same: what their conversations hold can then be in a reply. Trusted people
  can also approve a tool call, with `/approve`.
- **Sessions**. Each direct message and each thread is a conversation of its
  own. `/new` in the chat starts it afresh.
- **Not delivered** lists the replies the platform refused, with Retry.

## Triggers

Work when something happens: an event on a bus this agent may read, or a push
from a tile bound to it, such as a webhooks tile. A trigger takes the topics
that start with what you give, at most so many an hour.

In *What to do with each event*, `{{topic}}` and `{{text}}` stand for the
event's. The event's data comes after your words, marked as data.

- A bus needs a grant: `{ "target": "res:apps/cal/bus", "role": "reader" }`
  in the `uses` of the agent's `xbin.json`, approved.
- A tile that pushes needs a bind: `bx bind apps/webhooks agents=apps/agent`.

Two rules keep internal data inside, and outside data from steering it:

- A trigger whose answers leave the workspace (a class that reaches outside,
  or answers announced in a chat) takes **public** data only.
- A class that can move internal data out never takes public data.

An event of a bus is always private. Pushes that no trigger took are listed
too: **Create a trigger** starts from one.
