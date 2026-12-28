package main

// asks.go — telling the people who want to know that a new destination
// waits: a notification with the answer on it (docs/protocol/notifications.md
// §Buttons). What lets traffic out asks for the phone to be unlocked first:
// a phone on a table isn't a person's word; Block doesn't. Each person who may
// answer turns it on for themselves (PUT /tell), and is told while they may. What
// Allow would let through is said in full, or the notification only opens
// the tile: an address, with every port of it. A page that loads asks for a
// dozen addresses at once, so what comes within a few seconds is said
// together. Something of theirs is stuck on the answer, so it isn't quiet and
// stays in front of them until it is given, by whoever gives it (answered).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	gather  = 4 * time.Second // what comes within it is told together
	oneEach = 3               // more than this at once are one notification
)

// asked notes that ip waits for an answer, and tells who wants to know, a
// moment later (its name may still be on its way).
func (a *approver) asked(ip string) {
	a.changed()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.tell) == 0 {
		return
	}
	a.fresh = append(a.fresh, ip)
	if len(a.fresh) == 1 {
		time.AfterFunc(gather, a.tellAll)
	}
}

// tellAll sends what gathered.
func (a *approver) tellAll() {
	a.mu.Lock()
	var ips []string
	for _, ip := range a.fresh {
		if !a.approved[ip] && !a.denied[ip] {
			ips = append(ips, ip)
		}
	}
	a.fresh = nil
	var users []string
	for u, on := range a.tell {
		if on {
			users = append(users, u)
		}
	}
	var notes []xbin.UserNotification
	if len(ips) > oneEach {
		notes = append(notes, xbin.UserNotification{Title: fmt.Sprintf("%d destinations wait for an answer", len(ips)),
			Body: strings.Join(a.namesLocked(ips, 4), ", "), CollapseID: "asks"})
	} else {
		for _, ip := range ips {
			notes = append(notes, a.askLocked(ip))
		}
	}
	a.mu.Unlock()
	if len(notes) == 0 {
		return
	}
	users = slices.DeleteFunc(users, func(u string) bool { return !a.answers(u) })
	for _, n := range notes {
		n.Kind, n.Group, n.GroupTitle, n.Needs = "ask", "asks", "Destinations", true
		for _, u := range users {
			n.User = u
			if err := a.notify(n); err != nil {
				logf("notify %s: %v", u, err)
			}
		}
	}
	// answered, or no longer wanted, as it went out: over all the same, or it would stand for good
	waits := a.waiting()
	for _, ip := range ips {
		if !slices.Contains(waits, ip) {
			a.answered(ip)
		}
	}
	for _, u := range users {
		if !a.told(u) {
			a.untell(u)
		}
	}
}

// told: u wants to be told.
func (a *approver) told(u string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tell[u]
}

func (a *approver) namesLocked(ips []string, n int) (out []string) {
	for i, ip := range ips {
		if i == n {
			return append(out, fmt.Sprintf("%d more", len(ips)-n))
		}
		if name := a.names[ip]; name != "" {
			ip = name
		}
		out = append(out, ip)
	}
	return out
}

// askLocked is the notification for one address. Its title is the name a
// tile looked up; an address nobody looked up is asked about as itself, and
// what it calls itself stands in the text, as that.
func (a *approver) askLocked(ip string) xbin.UserNotification {
	name, body := a.names[ip], ""
	if name != "" {
		body = "All traffic to " + ip
	} else {
		name = ip
		body = "All traffic to it"
	}
	if s := a.seen[ip]; s != nil && len(s.Ports) > 0 {
		body += ", asked for " + portWords(s.Ports)
	}
	if r := a.rdns[ip]; a.names[ip] == "" && r != "" {
		body += ". It calls itself " + r
	}
	act := func(id, label, icon, path string, extra map[string]any) xbin.NotificationAction {
		b := map[string]any{"ip": ip, "asking": true}
		for k, v := range extra {
			b[k] = v
		}
		return xbin.NotificationAction{ID: id, Label: label, Icon: icon, Path: path, Body: b, Unlock: path == "/approve"}
	}
	return xbin.UserNotification{Title: "Allow " + name + "?", Body: body, Link: "#ip=" + ip, CollapseID: "ask-" + ip, Actions: []xbin.NotificationAction{
		act("allow", "Allow", "check", "/approve", nil),
		act("hour", "Allow for an hour", "clock", "/approve", map[string]any{"seconds": 3600}),
		act("block", "Block", "xmark", "/deny", nil),
	}}
}

var portNames = map[string]string{"tcp/443": "HTTPS", "udp/443": "HTTPS", "tcp/80": "HTTP", "udp/53": "DNS", "tcp/53": "DNS", "tcp/22": "SSH",
	"tcp/25": "Mail", "tcp/465": "Mail", "tcp/587": "Mail"}

// portWords is what was asked for as a person reads it: "HTTPS, port 8443"
// (model.js ports).
func portWords(ports []string) string {
	var out, rest []string
	for _, p := range ports {
		_, n, _ := strings.Cut(p, "/")
		if w := portNames[p]; w == "" {
			rest = append(rest, n)
		} else if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	switch len(rest) {
	case 0:
	case 1:
		out = append(out, "port "+rest[0])
	default:
		out = append(out, "ports "+strings.Join(rest, ", "))
	}
	return strings.Join(out, ", ")
}

// answered says ip's notification is done, for everyone it reached (it stands
// in front of them until then, whether they still want to be told or not), and
// the one that stood for several once none of them waits.
func (a *approver) answered(ip string) {
	waits := len(a.waiting()) > 0
	a.resolve("", "ask-"+ip)
	if !waits {
		a.resolve("", "asks")
	}
}

// waiting is every address nobody has answered.
func (a *approver) waiting() (ips []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for x := range a.seen {
		if !a.approved[x] && !a.denied[x] {
			ips = append(ips, x)
		}
	}
	return ips
}

// untell: user no longer wants to be told; what waits is off their screens.
func (a *approver) untell(user string) {
	a.resolve(user, "asks")
	for _, ip := range a.waiting() {
		a.resolve(user, "ask-"+ip)
	}
}

// handleTell: PUT /tell {on} — the caller's own choice to be told.
func (a *approver) handleTell(w http.ResponseWriter, r *http.Request) {
	c := xbin.Caller(r)
	var body struct{ On bool }
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		xbin.WriteError(w, http.StatusBadRequest, "need {on}")
		return
	}
	if c.User == "" || c.ViewedBy != "" || c.Preview {
		xbin.WriteError(w, http.StatusForbidden, "only a signed-in person can be told")
		return
	}
	if body.On && !mayDecide(r) {
		xbin.WriteError(w, http.StatusForbidden, "only people with write access to this tile are asked")
		return
	}
	a.mu.Lock()
	if body.On {
		a.tell[c.User] = true
	} else {
		delete(a.tell, c.User)
	}
	tell := make(map[string]bool, len(a.tell))
	for u, on := range a.tell {
		tell[u] = on
	}
	a.mu.Unlock()
	if err := a.kv.PutJSON("tell", tell); err != nil {
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !body.On {
		go a.untell(c.User)
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "tell": body.On})
}

// bye is the context of a message that nobody waits for.
func bye() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}
