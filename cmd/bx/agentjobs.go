package main

// agentjobs.go — `bx agent jobs …`: scheduled tile-agent jobs (D346,
// docs/agent-jobs.md). A person (bx signed in as them) lists, adds,
// shows, switches on and off, runs now and removes their jobs; in a
// terminal — a shell's or an agent session's token — it lists its person's
// jobs on its tile, adds one as a proposal (which runs nothing until the
// person enables it) and removes one: xbind decides, bx says what came back.

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const jobsUsage = "usage: bx agent jobs list [--tile T] | add --name N --cadence C [--tile T] [--deployment D] [--limit MIN] [--model M] [--timezone Z] [--notify always|failures] [--off] \"<prompt>\" | show|on|off|run|remove <id> | notify <id> always|failures"

type jobRun struct {
	ID, Trigger, Due, Start, End, Outcome, Reason, Summary, Session string
}

type jobView struct {
	ID, Tile, Owner, Name, Cadence, Timezone, Prompt, Model, Deployment, State, By, Every, Next, OffWhy, Notify string
	Limit                                                                                                       int     `json:"limitMinutes"`
	Running                                                                                                     *jobRun `json:"running"`
	Runs                                                                                                        []jobRun
	Queued                                                                                                      bool
	NeedsYou                                                                                                    bool
}

func cmdAgentJobs(args []string) error {
	if len(args) == 0 {
		return errors.New(jobsUsage)
	}
	one := func(f func(id string) error) error {
		if len(args) != 2 || isFlag(args[1]) {
			return errors.New(jobsUsage)
		}
		return f(args[1])
	}
	switch args[0] {
	case "list", "ls":
		return jobsList(args[1:])
	case "add":
		return jobsAdd(args[1:])
	case "show":
		return one(jobsShow)
	case "on", "off", "run":
		return one(func(id string) error { return jobsAct(id, args[0]) })
	case "notify":
		if len(args) != 3 || isFlag(args[1]) || isFlag(args[2]) {
			return errors.New(jobsUsage)
		}
		return jobsNotify(args[1], args[2])
	case "remove", "rm":
		return one(func(id string) error {
			if err := apiJSON("DELETE", "/api/xbin/agent/jobs/"+url.PathEscape(id), nil, nil); err != nil {
				return err
			}
			fmt.Printf("removed %s\n", id)
			return nil
		})
	}
	return fmt.Errorf("bx agent jobs: unknown subcommand %q (%s)", args[0], jobsUsage)
}

func jobsList(args []string) error {
	tile := ""
	for i := 0; i < len(args); i++ {
		if args[i] != "--tile" {
			return unknownFlag("agent jobs list", args[i], false)
		}
		v, err := nextArg(args, &i)
		if err != nil {
			return err
		}
		tile = strings.Trim(v, "/")
	}
	var out struct {
		Jobs []jobView
		On   bool
	}
	path := "/api/xbin/agent/jobs"
	if tile != "" {
		path += "?tile=" + queryPath(tile)
	}
	if err := apiJSON("GET", path, nil, &out); err != nil {
		return err
	}
	if !out.On {
		fmt.Fprintln(os.Stderr, "scheduled jobs are switched off for this workspace (bx settings agent-jobs): nothing runs")
	}
	if len(out.Jobs) == 0 {
		fmt.Println("no scheduled jobs (bx agent jobs add makes one)")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tSTATE\tTILE\tNAME\tCADENCE\tNEXT\tLAST")
	for _, j := range out.Jobs {
		state := j.State
		if j.NeedsYou && j.State == "on" {
			state = "needs you"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", j.ID, state, j.Tile, j.Name, j.Every, orDash(shortTime(j.Next)), lastOf(j))
	}
	return w.Flush()
}

// lastOf is a job's last outcome and when: "running", "finished 12-15 09:00".
func lastOf(j jobView) string {
	if j.Running != nil {
		return j.Running.Outcome
	}
	if j.Queued {
		return "waiting its turn"
	}
	if len(j.Runs) == 0 {
		return "-"
	}
	return j.Runs[0].Outcome + " " + shortTime(j.Runs[0].Start)
}

// shortTime is an RFC 3339 time as local "2006-01-02 15:04".
func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}

func jobsAdd(args []string) error {
	body := map[string]any{}
	var prompt []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !isFlag(a) {
			prompt = append(prompt, a)
			continue
		}
		field := map[string]string{"--name": "name", "--cadence": "cadence", "--tile": "tile", "--deployment": "deployment", "--model": "model", "--timezone": "timezone",
			"--notify": "notify"}[a]
		switch {
		case a == "--off":
			body["state"] = "off"
		case a == "--limit":
			v, err := nextArg(args, &i)
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("--limit takes minutes: %q", v)
			}
			body["limitMinutes"] = n
		case field != "":
			v, err := nextArg(args, &i)
			if err != nil {
				return err
			}
			body[field] = v
		default:
			return unknownFlag("agent jobs add", a, false)
		}
	}
	body["prompt"] = strings.Join(prompt, " ")
	if _, ok := body["timezone"]; !ok {
		if tz := localZone(); tz != "" {
			body["timezone"] = tz // the cadence reads in this machine's zone ($TZ), as the web page sends the browser's
		}
	}
	if _, ok := body["tile"]; !ok {
		if t := os.Getenv("XBIN_COMPONENT"); t != "" {
			body["tile"] = t
		}
	}
	if body["name"] == nil || body["cadence"] == nil || body["prompt"] == "" || body["tile"] == nil {
		return errors.New(jobsUsage + " (--tile defaults to this terminal's tile)")
	}
	var j jobView
	if err := apiJSON("POST", "/api/xbin/agent/jobs", body, &j); err != nil {
		return err
	}
	fmt.Printf("%s: %q on %s, %s — %s\n", j.ID, j.Name, j.Tile, j.Every, j.State)
	if j.State == "proposed" {
		fmt.Println("a proposal: it runs nothing until you enable it, in your own session (the tile's Scheduled list, or bx agent jobs on " + j.ID + " signed in as you)")
	}
	return nil
}

func jobsShow(id string) error {
	var j jobView
	if err := apiJSON("GET", "/api/xbin/agent/jobs/"+url.PathEscape(id), nil, &j); err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(w, "%s\t%s\n", k, v)
		}
	}
	row("id", j.ID)
	row("name", j.Name)
	row("tile", j.Tile)
	row("state", j.State)
	row("switched off", j.OffWhy)
	row("cadence", j.Every+"  ("+j.Cadence+")")
	row("time zone", j.Timezone)
	row("next run", shortTime(j.Next))
	row("deployment", j.Deployment)
	row("model", j.Model)
	row("time limit", fmt.Sprintf("%d minutes", j.Limit))
	row("notify", notifyWords(j.Notify))
	row("made by", j.By)
	_ = w.Flush()
	fmt.Printf("\n%s\n", j.Prompt)
	runs := j.Runs
	if j.Running != nil {
		runs = append([]jobRun{*j.Running}, runs...)
	}
	if len(runs) == 0 {
		return nil
	}
	fmt.Println()
	w = tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "STARTED\tOUTCOME\tSESSION\tWHY / SUMMARY")
	for _, r := range runs {
		said := r.Reason
		if said == "" {
			said = firstLineOf(r.Summary)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", shortTime(r.Start), r.Outcome, orDash(r.Session), said)
	}
	return w.Flush()
}

func firstLineOf(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 100 {
		s = s[:100] + "…"
	}
	return s
}

func jobsAct(id, act string) error {
	var body any
	if act == "on" {
		if tz := localZone(); tz != "" {
			body = map[string]string{"timezone": tz} // taken only by a job that names none
		}
	}
	var j jobView
	if err := apiJSON("POST", "/api/xbin/agent/jobs/"+url.PathEscape(id)+"/"+act, body, &j); err != nil {
		return err
	}
	switch act {
	case "run":
		fmt.Printf("%s: %q runs now (bx agent jobs show %s says how it ends)\n", j.ID, j.Name, j.ID)
	default:
		fmt.Printf("%s: %q is %s — next run %s\n", j.ID, j.Name, j.State, orDash(shortTime(j.Next)))
	}
	return nil
}

// notifyWords is a job's notify setting as a person reads it (D347).
func notifyWords(n string) string {
	switch n {
	case "always":
		return "always: every run's end"
	case "failures":
		return "failures, and when its agent tells you"
	}
	return n
}

// jobsNotify changes when a job's person is told of a run (a person's own
// act: bx signed in as them).
func jobsNotify(id, mode string) error {
	var j jobView
	if err := apiJSON("PATCH", "/api/xbin/agent/jobs/"+url.PathEscape(id), map[string]string{"notify": mode}, &j); err != nil {
		return err
	}
	fmt.Printf("%s: %q notifies %s\n", j.ID, j.Name, notifyWords(j.Notify))
	return nil
}

// localZone is this machine's IANA zone from $TZ, when it names one.
func localZone() string {
	tz := strings.TrimPrefix(os.Getenv("TZ"), ":")
	if tz == "" || strings.HasPrefix(tz, "/") {
		return ""
	}
	if _, err := time.LoadLocation(tz); err != nil || tz == "Local" {
		return ""
	}
	return tz
}
