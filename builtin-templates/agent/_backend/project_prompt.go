// project_prompt.go — a task's brief (API-projects.md §The workspace, "What a task
// is told"): the # Project section of a built-in task's system prompt,
// after the sandbox's (context.go), and the same words at the start of a
// coding agent's first prompt (it has no system prompt of ours). Built from
// the database only and stable from turn to turn, so the prompt cache stays
// warm. Text from outside — the setup's output — is clipped, redacted and
// framed as untrusted.
package main

import (
	"fmt"
	"strings"
)

// projectPrompt is task k's # Project section (sub: for a subagent of it).
func projectPrompt(d *DB, p *Project, k *ProjectTask, sub bool) string {
	pol := policyOf(p.Policy)
	var b strings.Builder
	// a task started from an issue may carry the issue's title (createTask's
	// default): text from outside, so it is left out of this line and
	// framed with the issue below
	title := ""
	if k.Issue == nil {
		title = fmt.Sprintf(": %q", k.Title)
	}
	// "task 3", never "task #3": an agent copies what it reads, and #3 in a
	// repo links to its issue 3 (D283)
	if sub {
		fmt.Fprintf(&b, "# Project\nYou work for task %d of the project %q%s.\n", k.N, p.Name, title)
	} else {
		fmt.Fprintf(&b, "%s%s (%s).\n", briefOpening(p, k), title, orStr(k.Size, sizeSmall))
	}
	if k.answerTask() { // it delivers its answer (D272): no pull request is opened from it
		fmt.Fprintf(&b, "Branch: %s — stay on it. This task delivers its answer, not a pull request: your final message is its result, and "+
			"the platform opens no pull request from it. With nothing to push and nothing to wait for, your final message is the result and the task "+
			"settles itself to done (unless you ask a person a question). Never run `gh pr create`, never switch to or create another branch, never push the "+
			"default branch, never merge.\n", k.Branch)
		b.WriteString(scmNumbersRule + "\n")
	} else {
		fmt.Fprintf(&b, "Branch: %s — stay on it: commit to it and push it (`git push`). %s Never run `gh pr create`, never switch to or create "+
			"another branch, never push the default branch, never merge: a person reviews and merges.\n", k.Branch, prWho(pol))
		b.WriteString(scmNumbersRule + " Your commit messages become the pull request's description.\n")
	}
	repos, _ := d.projectRepos(p.ID)
	cos := map[string]ProjectCheckout{}
	for _, c := range d.checkouts(k.ID) {
		cos[c.Repo] = c
	}
	if k.Dir != "" {
		fmt.Fprintf(&b, "Workspace: %s", k.Dir)
		if cwd := k.cwd(); cwd != k.Dir {
			fmt.Fprintf(&b, " (you start in %s)", cwd)
		}
		b.WriteString("\n")
	}
	for _, slug := range k.Repos {
		for _, r := range repos {
			if r.Slug != slug {
				continue
			}
			path := cos[slug].Path
			if path == "" && k.Dir != "" {
				path = k.Dir + "/" + slug
			}
			fmt.Fprintf(&b, "- %s: %s (its default branch: %s", r.Repo, orStr(path, "being prepared"), orStr(r.DefaultBranch, "unknown"))
			if br := taskBranchIn(k, r.Repo); br != k.Branch {
				fmt.Fprintf(&b, "; the task's branch here: %s, its pull request's", br) // a PR linked to the task
			}
			b.WriteString(")\n")
		}
	}
	b.WriteString("Each repo's AGENTS.md / CLAUDE.md governs how to work in it — read it first.\n")
	if k.PortsBase > 0 {
		fmt.Fprintf(&b, "Ports: listen only on %d–%d ($PORT is %d); other tasks use the others.\n", k.PortsBase, k.PortsBase+pol.Ports.Span-1, k.PortsBase)
	}
	if k.Issue != nil {
		fmt.Fprintf(&b, "It starts from the issue %s#%d. The task's title (it may be the issue's):\n%s\n", k.Issue.Repo, k.Issue.Number,
			untrusted(p.Host, "the task's title", oneLineTitle(k.Title)))
	}
	if s := strings.TrimSpace(pol.Instructions); s != "" {
		fmt.Fprintf(&b, "\nThe project's instructions:\n%s\n", s)
	}
	if len(pol.Checks) > 0 {
		b.WriteString("\nBefore you push, run:\n")
		for _, c := range pol.Checks {
			fmt.Fprintf(&b, "- `%s`\n", c)
		}
	}
	if !k.answerTask() && pol.CI.AutoFix {
		// (worded without "fail": the tests' coding agent, sdk/acp/acptest, plays a signed-out turn for a prompt that has it)
		b.WriteString("\nCI: once your pull request is open, the platform wakes you when the checks on your head commit settle: with the red " +
			"jobs and their logs to fix, or that all passed. So don't wait for checks and don't poll them: end your turn when your work is " +
			"pushed, and say that its checks are still running if they are.\n")
	}
	if s := strings.TrimSpace(pol.PRConventions); s != "" {
		fmt.Fprintf(&b, "\nPull request conventions:\n%s\n", s)
	}
	if setup := setupOutcome(d, k); setup != "" {
		b.WriteString("\n" + setup)
	}
	b.WriteString(wikiBrief(d, p, k, sub)) // the wiki's index, as at the task's start (project_wiki_prompt.go)
	return strings.TrimRight(b.String(), "\n")
}

// scmNumbersRule is what a task is told about the numbers it writes where
// the repo's readers see them (D283): once, in its brief. Its words, and
// the line after it, avoid the fake coding agent's script words (acptest
// turn: fail, crash, write, env, term, perm…) — a coding agent's first
// prompt carries the brief.
const scmNumbersRule = "Task numbers are this project's own: people reading the repos don't know them, and #N there links to an unrelated " +
	"issue or pull request. Never put a task number in a commit message, pull request or comment — describe the change itself; " +
	"#N only for a real issue or pull request of that repo."

// prWho is who opens a task's pull request, in the brief's words.
func prWho(pol ProjectPolicy) string {
	if pol.AutoPR == "draft" || pol.AutoPR == "ready" {
		return "When your turn ends the platform opens its pull request from it."
	}
	return "The platform opens its pull request from it when a person asks."
}

// setupOutcome is what the task is told about its repos' setup scripts:
// nothing when none ran or all succeeded; a failure's tail, framed (a
// failed setup doesn't stop the task — it may fix it).
func setupOutcome(d *DB, k *ProjectTask) string {
	var failed []string
	for _, c := range d.checkouts(k.ID) {
		if c.SetupExit != nil && *c.SetupExit != 0 {
			failed = append(failed, fmt.Sprintf("%s (exit %d)", c.Repo, *c.SetupExit))
		}
	}
	if len(failed) == 0 {
		return ""
	}
	s := "The setup script failed for " + strings.Join(failed, ", ") + "; the workspace is there, but may be incomplete."
	if k.SetupTail != "" {
		s += "\n" + untrusted("the setup script's output", "the end of what it printed", k.SetupTail)
	}
	return s + "\n"
}

// briefOpening is how task k's brief opens (projectPrompt; briefedAlready
// knows a briefed start by it).
func briefOpening(p *Project, k *ProjectTask) string {
	return fmt.Sprintf("# Project\nThis conversation is task %d of the project %q", k.N, p.Name)
}

// harnessBrief is a coding agent's first prompt: the same brief, then the
// task's own text last.
func harnessBrief(d *DB, p *Project, k *ProjectTask, text string) string {
	return projectPrompt(d, p, k, false) + "\n\n# Your task\n" + text
}

// oneLineTitle is a title on one line.
func oneLineTitle(s string) string { return strings.Join(strings.Fields(s), " ") }
