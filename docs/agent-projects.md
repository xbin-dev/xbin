# The agent's projects

A project is a coding sandbox, its repos, and a conversation per task, each
on a branch of its own. **Projects** in the agent's list opens them; a
project's page has its status, a board of its tasks and its coordinator.
The template's `API-projects.md` has the routes.

![The coordinator makes tasks; each works in a worktree and ends in a pull request or an answer](img/agent-projects.svg)

## Status

The strip over the board, one cell for each part. **Status** folds it to a
line, kept for you.

| Cell | What it counts |
|---|---|
| Coordinator | what it does now, what woke it last, its turns today, the tasks it made in 7 days |
| Worker agents | one per task: the agent's own model, or a coding agent it drives. *Slots*: how many are at work, of how many the policy lets work at once |
| Subagents | what a worker or the coordinator started for part of its work. Finished and failed ones count for 24 hours |
| Tokens | prompt and completion of all of them, as the model's provider counted them, a day by the hour or a week by the day. Coding agents report a cost and no tokens: it is on its own line |
| Source control | the project's own open pull requests, those whose checks fail or that wait for a review, open issues, what merged in 7 days, and the checks of each default branch |
| Sandbox | its state, the commands running in it, its size and disk, CPU (percent of one core) and memory over the last hour |

## Coordinator

Your agent for the project. It turns issues and your requests into tasks,
starts them, follows their CI and reviews, and tells you what needs you. It
never merges, and it never answers a task's question for you.

It works in turns. Between them it is idle, and wakes for what its line
lists: a CI result, a review, a new issue, your message. The bar at the
bottom of the page writes to it, never to a new chat; your first message
starts it. **Goal** is what it works towards, in its own words.

The page shows its newest messages. **Open chat** opens the whole
conversation, with every tool call. The bar between the board and the
coordinator shares the height between them: drag it, or use the arrow keys;
a double-click puts it back.

## Tasks

A task is a conversation with a branch. The board has a column for each
state: queued, working, needs you, in a pull request, done.

- **Size**. A *small* task works in a git worktree of the project's sandbox.
  A *big* one gets a sandbox of its own, forked from a snapshot of the
  project's. **Fork base now** takes that snapshot; the sandbox stops while
  it is taken, and running tasks wait.
- **It delivers** a pull request, or its answer and no pull request.
- **Who works on it**: the agent itself, or a coding agent.
- **From issues** makes a task of each issue you pick, at most 20 at once.
  Anyone may have written an issue: its text reaches the task as untrusted.

When a task's turn has ended and nothing decides what follows, it is *to
settle*: its coordinator marks it done, sends it on, or hands it to you. You
can do the same with **Mark done** and **Back to work**. A done task whose
workspace was cleaned up is followed by a new task, with its answer attached.

A task whose workspace could not be prepared says why, and **Retry** runs
the failed steps again.

## Sandbox

One coding sandbox holds the project's repos, and every small task works in
it. It is private and yours, because the project's credentials are yours.

- **Warm** starts it, fetches the repos and refreshes the credentials now,
  so that the next task starts at once.
- **Recreate sandbox** makes a new one, with another manager, image, size or
  network if you pick them. The repos are cloned again, and open tasks are
  prepared again from their pushed branches. What was never pushed is not in
  the new one: the old sandbox stays as it is, without the project's
  credentials, unless it is already gone.

## Policy

A project's settings say how its tasks work: how many at once, who works on
them, their branches and pull requests, what reaches them of CI and reviews,
their ports and their cleanup.

- **Class of new tasks**: never one with internal reach.
- **When a task's coding agent asks for a permission**: *ask* stops the task
  until you answer. *Allow* approves everything it asks for. It still works
  only in the project's sandbox, but its credentials can push: the task's
  branch is a convention, and what stops a push to another one is the
  repo's branch protection.
- **Instructions for every task** come after the repos' own `AGENTS.md`.
- **Setup script** (of a repo) runs first in each task's checkout.

## Wiki

The project's shared notes: how to build and test, where things are, traps
and decisions. The coordinator and its research write it, tasks read it, and
people can edit it. Every version is kept.

In a **dream round** a task spends a turn of its own on adding what it
learned: once when its pull request opens, and at its end if it had three
more turns since. It never comes before a person's answer. The policy turns
dream rounds off.

## Team projects

![A team project and its members' halves](img/agent-team-project.svg)

Where each person has a space of their own
([partitions.md](/docs/partitions.md)), a project there is its owner's
alone. A *team project* lives in the shared space and holds the repos, the
policy and the members. It has no tasks and no coordinator.

**Work on this** makes your half of it, in your space: your sandbox, your
tasks, your sign-in. What the team's definition runs in your half (setup
scripts, instructions, checks, whom it works as) is shown to you first, and
again whenever the team changes it. Until you accept a change, your tasks
run what you accepted before.

The **team board** lists every member's tasks. Only a task's own member can
open its conversation.

A **seed sandbox** is one the owner shares with the team: members' new
sandboxes fork from it. It holds no sign-in.

## Signing in

To push as you, the project needs your sign-in at the provider: a code to
enter on its page. Only you are shown the code. **Forget** removes the
sign-in, and first the credentials it gave your projects' sandboxes. Without
one, and in the shared space, projects work as the provider's bot.
