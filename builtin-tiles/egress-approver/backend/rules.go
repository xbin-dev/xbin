package main

// rules.go — what is kept of a decision beside the address: for how long it
// holds, the name it was decided by, who decided and when.
//
// "approved" and "denied" in the kv are what they always were: the lists the
// gate is built from. An approval for a while is in neither: it is in
// "temporary" with its end, so that a version of this tile that doesn't know
// of it asks again rather than let it through for good.

import (
	"fmt"
	"net"
	"time"
)

// rule is the note beside a decided address.
type rule struct {
	Name string `json:"name,omitempty"` // what it was known by then
	At   int64  `json:"at,omitempty"`   // unix ms
	By   string `json:"by,omitempty"`   // the person's id
}

const maxFor = 30 * 24 * time.Hour // a decision for longer is one for good

// load reads the decisions kept (newApprover).
func (a *approver) load() {
	var app, den []string
	_ = a.kv.GetJSON("approved", &app)
	_ = a.kv.GetJSON("denied", &den)
	_ = a.kv.GetJSON("temporary", &a.until)
	_ = a.kv.GetJSON("rules", &a.rules)
	_ = a.kv.GetJSON("tell", &a.tell)
	if a.until == nil {
		a.until = map[string]int64{}
	}
	if a.rules == nil {
		a.rules = map[string]rule{}
	}
	if a.tell == nil {
		a.tell = map[string]bool{}
	}
	for _, ip := range app {
		a.approved[ip] = true
	}
	for _, ip := range den {
		a.denied[ip] = true
	}
	now := a.now().UnixMilli()
	for ip, end := range a.until {
		if end > now {
			a.approved[ip] = true
		} else {
			delete(a.until, ip)
		}
	}
}

// store writes the decisions and builds the gate from them. It runs off the
// request's path (a click is instant), one at a time, always from the newest
// state, so a slow one never writes over a later one's.
func (a *approver) store() {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	a.mu.Lock()
	allowed, denied := keysSorted(a.approved), keysSorted(a.denied)
	until := map[string]int64{}
	forGood := []string{}
	for _, ip := range allowed {
		if end, ok := a.until[ip]; ok {
			until[ip] = end
		} else {
			forGood = append(forGood, ip)
		}
	}
	rules := make(map[string]rule, len(a.rules))
	for ip, r := range a.rules {
		rules[ip] = r
	}
	a.mu.Unlock()
	_ = a.kv.PutJSON("approved", forGood)
	_ = a.kv.PutJSON("denied", denied)
	_ = a.kv.PutJSON("temporary", until)
	_ = a.kv.PutJSON("rules", rules)
	if err := applyGate(a.egress, allowed); err != nil {
		logf("apply gate: %v", err)
	}
	a.changed()
}

// decide moves an address into approved / denied / undecided and reconciles
// the kernel gate to the new approved set. cmd is "approve", "deny" or
// "forget"; lasts is how long an approval holds (0: for good); by is who
// decided. The maps are updated at once (so the very next /state says it);
// writing it down and the routes come after, in store.
func (a *approver) decide(ip, cmd string, lasts time.Duration, by string) error {
	p := net.ParseIP(ip).To4()
	if p == nil {
		return fmt.Errorf("not an IPv4 address: %q", ip)
	}
	ip = p.String()
	if cmd != "approve" && cmd != "deny" && cmd != "forget" {
		return fmt.Errorf("unknown action %q", cmd)
	}
	if lasts < 0 || lasts > maxFor {
		return fmt.Errorf("seconds: at most %d", int(maxFor/time.Second))
	}
	a.mu.Lock()
	delete(a.approved, ip)
	delete(a.denied, ip)
	delete(a.until, ip)
	delete(a.rules, ip)
	if cmd != "forget" {
		a.rules[ip] = rule{Name: a.nameLocked(ip), At: a.now().UnixMilli(), By: by}
	}
	switch cmd {
	case "approve":
		a.approved[ip] = true
		if lasts > 0 {
			a.until[ip] = a.now().Add(lasts).UnixMilli()
		}
	case "deny":
		a.denied[ip] = true
	}
	a.mu.Unlock()
	go func() {
		a.store()
		if cmd != "forget" {
			a.answered(ip)
		}
	}()
	return nil
}

// expire ends the approvals whose time is up: the destination asks again
// when it is wanted again. It reports whether any did.
func (a *approver) expire() bool {
	now, ended := a.now().UnixMilli(), false
	a.mu.Lock()
	for ip, end := range a.until {
		if end <= now {
			delete(a.until, ip)
			delete(a.approved, ip)
			delete(a.rules, ip)
			delete(a.seen, ip) // what it did while it was allowed isn't a question
			ended = true
		}
	}
	a.mu.Unlock()
	if ended {
		a.store()
	}
	return ended
}

// nameLocked is what a person knows ip by: the name that was looked up, else
// its reverse name (which its owner chose), else "". a.mu held.
func (a *approver) nameLocked(ip string) string {
	if n := a.names[ip]; n != "" {
		return n
	}
	if n := a.rdns[ip]; n != "" {
		return n
	}
	return a.rules[ip].Name
}
