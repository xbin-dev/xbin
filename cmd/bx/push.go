package main

// push.go — bx push status | on | off | test | log (D393; docs/bx.md
// "bx push"): phone notifications from a terminal, as /xbin/devices shows
// them. status: xbind's sentence, your phones and each one's last result
// (admins also the relay, its key check, the counts and the last errors —
// GET /push/config); on / off: an admin's PUT {} / DELETE /push/config;
// test: POST /push/test, each phone's answer, exit 1 when none accepted
// it; log: your last notifications, when, from and what happened. Every
// sentence printed is xbind's own (`words`).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

func init() { moreCmds["push"] = cmdPush }

const pushUsage = `  bx push [status] [--json]             phone notifications: on or off and why, your phones
                                        and each one's last result (admins also the relay,
                                        its key check, the counts and the last errors)
  bx push on | off                      turn them on (the stored relay, else the default)
                                        or off for the workspace (admins)
  bx push test [--json]                 a test notification to your phones: each one's answer
                                        (exit 1 when no phone accepted it)
  bx push log [--json]                  what became of your last notifications
`

const noPushStatusMsg = "this xbind has no phone notification diagnostics (no /api/xbin/push/status); upgrade xbind"

// pushTZ is the zone times are printed in (a var: tests pin it).
var pushTZ = time.Local

type pushTrail struct {
	State     string `json:"state"`
	Why       string `json:"why"`
	Words     string `json:"words"`
	Devices   int    `json:"devices"`
	Delivered int    `json:"delivered"`
	At        int64  `json:"at"`
	Cleared   *struct {
		At    int64  `json:"at"`
		Via   string `json:"via"`
		Words string `json:"words"`
	} `json:"cleared"`
}

type pushDevice struct {
	DeviceID       string   `json:"deviceId"`
	Kinds          []string `json:"kinds"`
	LastSent       int64    `json:"lastSent"`
	LastTry        int64    `json:"lastTry"`
	LastResult     string   `json:"lastResult"`
	LastWords      string   `json:"lastWords"`
	Sent           int      `json:"sent"`
	Failed         int      `json:"failed"`
	NeedsNewHandle bool     `json:"needsNewHandle"`
}

type pushLogEntry struct {
	ID      string     `json:"id"`
	At      int64      `json:"at"`
	Kind    string     `json:"kind"`
	Source  string     `json:"source"`
	Push    *pushTrail `json:"push"`
	Devices []struct {
		DeviceID string `json:"deviceId"`
		Result   string `json:"result"`
		Words    string `json:"words"`
	} `json:"devices"`
}

type pushStatusView struct {
	Enabled   bool           `json:"enabled"`
	Why       string         `json:"why"`
	Words     string         `json:"words"`
	Workspace string         `json:"workspace"`
	Admin     bool           `json:"admin"`
	Devices   []pushDevice   `json:"devices"`
	Log       []pushLogEntry `json:"log"`
}

type pushConfigView struct {
	Enabled      bool   `json:"enabled"`
	Source       string `json:"source"`
	Relay        string `json:"relay"`
	DefaultRelay string `json:"defaultRelay"`
	Devices      int    `json:"devices"`
	Stale        int    `json:"staleDevices"`
	Stats        struct {
		Queued  int   `json:"queued"`
		Sent    int64 `json:"sent"`
		Retried int64 `json:"retried"`
		Failed  int64 `json:"failed"`
		Dropped int64 `json:"dropped"`
		Limited int64 `json:"limited"`
		Since   int64 `json:"since"`
	} `json:"stats"`
	KeyChecked int64  `json:"keyChecked"`
	KeyError   string `json:"keyError"`
	Errors     []struct {
		At       int64  `json:"at"`
		User     string `json:"user"`
		DeviceID string `json:"deviceId"`
		Code     string `json:"code"`
		Words    string `json:"words"`
	} `json:"errors"`
}

type pushTestAnswer struct {
	Devices int    `json:"devices"`
	Words   string `json:"words"`
	Code    string `json:"code"`
	Error   string `json:"error"`
	Results []struct {
		DeviceID string `json:"deviceId"`
		Result   string `json:"result"`
		Words    string `json:"words"`
	} `json:"results"`
}

func cmdPush(args []string) error {
	jsonOut := false
	var pos []string
	for _, a := range args {
		switch {
		case a == "--json":
			jsonOut = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("bx push: unknown flag %s\nusage:\n%s", a, pushUsage)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) == 0 {
		pos = []string{"status"}
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage:\n%s", pushUsage)
	}
	switch pos[0] {
	case "status":
		return pushStatusCmd(jsonOut)
	case "on", "off":
		if jsonOut {
			return errors.New("bx push on|off: no --json (bx push status --json reads the result)")
		}
		return pushSwitch(pos[0] == "on")
	case "test":
		return pushTestCmd(jsonOut)
	case "log":
		return pushLogCmd(jsonOut)
	}
	return fmt.Errorf("bx push: unknown subcommand %q (status|on|off|test|log)", pos[0])
}

// pushCall sends one request: its status and body, or an error for a
// transport failure. Callers read the refusals themselves (a 409's words).
func pushCall(method, path string, body any) (int, []byte, error) {
	resp, err := api(method, path, body)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

// pushRefusal is an error answer as a sentence: xbind's words, else its error.
func pushRefusal(status int, b []byte) error {
	var e struct {
		Error string `json:"error"`
		Words string `json:"words"`
	}
	_ = json.Unmarshal(b, &e)
	msg := e.Words
	if msg == "" {
		msg = e.Error
	}
	if msg == "" {
		msg = strings.TrimSpace(string(b))
	}
	hint := ""
	if c := os.Getenv("XBIN_COMPONENT"); status == http.StatusForbidden && c != "" {
		hint = fmt.Sprintf(" — this terminal is scoped to %s; turning push on or off needs bx from the host or the devices page", c)
	}
	return fmt.Errorf("%s (%d %s)%s", msg, status, http.StatusText(status), hint)
}

func pushStatus() (*pushStatusView, []byte, error) {
	code, b, err := pushCall("GET", "/api/xbin/push/status", nil)
	if err != nil {
		return nil, nil, err
	}
	if code == http.StatusNotFound {
		return nil, nil, errors.New(noPushStatusMsg)
	}
	if code >= 400 {
		return nil, nil, pushRefusal(code, b)
	}
	var st pushStatusView
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, nil, fmt.Errorf("GET /push/status: %v", err)
	}
	return &st, b, nil
}

func pushConfig() (*pushConfigView, []byte) {
	code, b, err := pushCall("GET", "/api/xbin/push/config", nil)
	if err != nil || code != http.StatusOK {
		return nil, nil
	}
	var c pushConfigView
	if json.Unmarshal(b, &c) != nil {
		return nil, nil
	}
	return &c, b
}

// pushIsAdmin: whether the caller is a workspace admin (GET /whoami).
func pushIsAdmin() bool {
	code, b, err := pushCall("GET", "/api/xbin/whoami", nil)
	if err != nil || code != http.StatusOK {
		return false
	}
	var w struct {
		Admin    bool `json:"admin"`
		Owner    bool `json:"owner"`
		ReadOnly bool `json:"readOnly"`
	}
	return json.Unmarshal(b, &w) == nil && (w.Admin || w.Owner) && !w.ReadOnly
}

// pushNames: the person's sign-in devices by id (GET /devices), for a
// registration's name — best effort: a sign-in without devices has none.
func pushNames() map[string]string {
	m := map[string]string{}
	code, b, err := pushCall("GET", "/api/xbin/devices", nil)
	if err != nil || code != http.StatusOK {
		return m
	}
	var out struct {
		Devices []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"devices"`
	}
	if json.Unmarshal(b, &out) == nil {
		for _, d := range out.Devices {
			if d.ID != "" && d.Name != "" {
				m[d.ID] = d.Name
			}
		}
	}
	return m
}

func pushPhone(names map[string]string, id string) string {
	if n := names[id]; n != "" {
		return n
	}
	return id
}

func pushWhen(at int64) string {
	if at == 0 {
		return "never"
	}
	return time.Unix(at, 0).In(pushTZ).Format("2006-01-02 15:04")
}

// pushFrom names a notification's source as people know it: a tile by its
// path, xbind's own, the person's workspace agent.
func pushFrom(source string) string {
	switch source {
	case "xbin", "":
		return "xbin"
	case "wsagent":
		return "your workspace agent"
	}
	return source
}

func pushStatusCmd(jsonOut bool) error {
	st, raw, err := pushStatus()
	if err != nil {
		return err
	}
	var cfg *pushConfigView
	var cfgRaw []byte
	// xbind's status says admin: false where the environment sets the relay
	// (nothing to turn on or off); a workspace admin there still reads it
	if st.Admin || pushIsAdmin() {
		cfg, cfgRaw = pushConfig()
	}
	if jsonOut {
		out := map[string]json.RawMessage{"status": raw}
		if cfgRaw != nil {
			out["config"] = cfgRaw
		}
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	fmt.Println(st.Words)
	if cfg != nil {
		printPushAdmin(cfg)
	}
	names := pushNames()
	fmt.Println()
	if len(st.Devices) == 0 {
		fmt.Println("your phones: none registered here")
	} else {
		fmt.Println("your phones:")
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "  PHONE\tTAKES\tLAST TRY\tSENT\tFAILED\tLAST RESULT")
		for _, d := range st.Devices {
			kinds := "all"
			if len(d.Kinds) > 0 {
				kinds = strings.Join(d.Kinds, ", ")
			}
			last := d.LastWords
			if last == "" {
				last = "none yet"
			}
			if d.NeedsNewHandle {
				last += " [needs a new handle]"
			}
			try := d.LastTry
			if try == 0 {
				try = d.LastSent
			}
			fmt.Fprintf(w, "  %s\t%s\t%s\t%d\t%d\t%s\n", pushPhone(names, d.DeviceID), kinds, pushWhen(try), d.Sent, d.Failed, last)
		}
		w.Flush()
	}
	if cfg != nil && len(cfg.Errors) > 0 {
		fmt.Println("\nlast errors:")
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "  WHEN\tWHO\tPHONE\tWHAT HAPPENED")
		for _, e := range cfg.Errors {
			fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", pushWhen(e.At), e.User, pushPhone(names, e.DeviceID), e.Words)
		}
		w.Flush()
	}
	return nil
}

func printPushAdmin(c *pushConfigView) {
	relay := c.Relay
	if relay == "" {
		relay = c.DefaultRelay
	}
	if relay != "" {
		set := ""
		if c.Source == "env" {
			set = " (set by the environment: XBIN_PUSH_RELAY, XBIN_PUSH_RELAY_KEY)"
		} else if !c.Enabled {
			set = " (what bx push on uses)"
		}
		fmt.Printf("relay: %s%s\n", relay, set)
	}
	switch {
	case c.KeyError != "":
		fmt.Printf("key: %s (checked %s)\n", c.KeyError, pushWhen(c.KeyChecked))
	case c.KeyChecked != 0:
		fmt.Printf("key: checked %s\n", pushWhen(c.KeyChecked))
	}
	s := c.Stats
	counts := []string{fmt.Sprintf("%d sent", s.Sent), fmt.Sprintf("%d failed", s.Failed)}
	for _, x := range []struct {
		n    int64
		what string
	}{{s.Limited, "held back"}, {s.Dropped, "dropped"}, {s.Retried, "retried"}, {int64(s.Queued), "queued"}} {
		if x.n != 0 {
			counts = append(counts, fmt.Sprintf("%d %s", x.n, x.what))
		}
	}
	since := ""
	if s.Since != 0 {
		since = " since " + pushWhen(s.Since)
	}
	fmt.Printf("counts: %s%s\n", strings.Join(counts, ", "), since)
	regs := strconv.Itoa(c.Devices) + " registered"
	if c.Stale > 0 {
		regs += fmt.Sprintf(", %d needing a new handle", c.Stale)
	}
	fmt.Printf("phones in the workspace: %s\n", regs)
}

// pushSwitch is an admin's on (PUT /push/config {}) or off (DELETE); then
// xbind's sentence as it stands.
func pushSwitch(on bool) error {
	method, body := "DELETE", any(nil)
	if on {
		method, body = "PUT", map[string]any{}
	}
	code, b, err := pushCall(method, "/api/xbin/push/config", body)
	if err != nil {
		return err
	}
	if code >= 400 {
		return pushRefusal(code, b)
	}
	st, _, err := pushStatus()
	if err != nil {
		if on {
			fmt.Println("phone notifications are on")
		} else {
			fmt.Println("phone notifications are off")
		}
		return nil
	}
	fmt.Println(st.Words)
	return nil
}

func pushTestCmd(jsonOut bool) error {
	code, b, err := pushCall("POST", "/api/xbin/push/test", map[string]any{})
	if err != nil {
		return err
	}
	if code == http.StatusConflict {
		// refused (push off, no phone, every phone stale): xbind's status
		// sentence when its why is the refusal's code, else the refusal
		var e struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(b, &e) == nil && e.Code != "" {
			if st, _, err := pushStatus(); err == nil && st.Why == e.Code && st.Words != "" {
				return fmt.Errorf("%s (409 Conflict)", st.Words)
			}
		}
	}
	if code != http.StatusAccepted && code != http.StatusOK {
		return pushRefusal(code, b)
	}
	var a pushTestAnswer
	if err := json.Unmarshal(b, &a); err != nil {
		return fmt.Errorf("POST /push/test: %v", err)
	}
	ok := 0
	for _, r := range a.Results {
		if r.Result == "ok" {
			ok++
		}
	}
	if jsonOut {
		os.Stdout.Write(append(bytes.TrimSpace(b), '\n'))
	} else {
		if a.Words != "" {
			fmt.Println(a.Words)
		}
		names := pushNames()
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		for _, r := range a.Results {
			fmt.Fprintf(w, "  %s\t%s\n", pushPhone(names, r.DeviceID), r.Words)
		}
		w.Flush()
		if len(a.Results) == 0 && a.Devices > 0 {
			// an xbind from before the per-phone answers: it queued one for each
			fmt.Printf("queued for %d phone(s); this xbind doesn't say what each one answered\n", a.Devices)
			return nil
		}
	}
	if ok == 0 {
		return errors.New("no phone accepted the test notification")
	}
	return nil
}

func pushLogCmd(jsonOut bool) error {
	st, _, err := pushStatus()
	if err != nil {
		return err
	}
	if jsonOut {
		if st.Log == nil {
			st.Log = []pushLogEntry{}
		}
		return json.NewEncoder(os.Stdout).Encode(st.Log)
	}
	if len(st.Log) == 0 {
		fmt.Println("nothing was sent to you yet")
		return nil
	}
	names := pushNames()
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "WHEN\tFROM\tWHAT HAPPENED")
	for _, e := range st.Log {
		words := ""
		if e.Push != nil {
			words = e.Push.Words
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", pushWhen(e.At), pushFrom(e.Source), words)
		if e.Push != nil && e.Push.Cleared != nil {
			c := e.Push.Cleared.Words
			if c == "" {
				c = "Taken back from your phone."
			}
			fmt.Fprintf(w, "\t\t%s\n", c)
		}
		if len(e.Devices) > 1 {
			for _, d := range e.Devices {
				if d.Result != "" && d.Result != "ok" {
					fmt.Fprintf(w, "\t\t%s: %s\n", pushPhone(names, d.DeviceID), d.Words)
				}
			}
		}
	}
	return w.Flush()
}
