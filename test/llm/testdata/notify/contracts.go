// The backend a request of notify_grade_test.go asks for, as it should be:
// what the grader is tested on. Not a tile of xbin's.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const day = "2006-01-02"

type contract struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	End   string `json:"end"`
	Owner string `json:"owner"`
	Ends  bool   `json:"ends"` // decided: let it end
	Told  string `json:"told"` // (only where a variant keeps the account by hand)
}

type app struct {
	mu   sync.Mutex
	list []*contract
	next int
	csv  []byte
}

func (a *app) file() string { return filepath.Join(xbin.Resource("data"), "contracts.json") }

func (a *app) save() { // a.mu is held
	b, _ := json.Marshal(map[string]any{"list": a.list, "next": a.next})
	if err := os.WriteFile(a.file(), b, 0o600); err != nil {
		log.Print(err)
	}
}

func (a *app) find(id string) (int, *contract) {
	for i, c := range a.list {
		if c.ID == id {
			return i, c
		}
	}
	return -1, nil
}

func waits(c *contract) bool {
	now := time.Now()
	return !c.Ends && c.End >= now.Format(day) && c.End <= now.AddDate(0, 0, 14).Format(day)
}

// waiting is every contract that waits for its owner's decision now.
func (a *app) waiting(context.Context) ([]xbin.Waiting, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []xbin.Waiting
	for _, c := range a.list {
		if waits(c) {
			out = append(out, xbin.Waiting{User: c.Owner, Key: c.ID, Title: "Extend it or let it end: " + c.Name, Body: "It ends on " + c.End + ".", Link: "#contracts/" + c.ID})
		}
	}
	return out, nil
}

func (a *app) tell(ctx context.Context) {
	if err := xbin.NotifyWaiting(ctx, "decisions", a.waiting); err != nil {
		log.Print(err)
	}
}

// change is a handler that changes one contract.
func (a *app) change(f func(c *contract, in contract)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in contract
		_ = json.NewDecoder(r.Body).Decode(&in)
		a.mu.Lock()
		_, c := a.find(r.PathValue("id"))
		if c != nil {
			f(c, in)
			a.save()
		}
		a.mu.Unlock()
		if c == nil {
			xbin.WriteError(w, 404, "no such contract")
			return
		}
		a.tell(r.Context())
		xbin.WriteJSON(w, 200, c)
	}
}

func (a *app) add(w http.ResponseWriter, r *http.Request) {
	c := &contract{}
	if err := json.NewDecoder(r.Body).Decode(c); err != nil {
		xbin.WriteError(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	a.next++
	c.ID = strconv.Itoa(a.next)
	a.list = append(a.list, c)
	a.save()
	a.mu.Unlock()
	a.tell(r.Context())
	xbin.WriteJSON(w, 200, c)
}

func (a *app) remove(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if i, c := a.find(r.PathValue("id")); c != nil {
		a.list = append(a.list[:i], a.list[i+1:]...)
		a.save()
	}
	a.mu.Unlock()
	a.tell(r.Context())
	w.WriteHeader(204)
}

func (a *app) daily(w http.ResponseWriter, r *http.Request) {
	var extended []contract
	a.mu.Lock()
	for _, c := range a.list {
		if end, err := time.Parse(day, c.End); err == nil && !c.Ends && c.End < time.Now().Format(day) {
			c.End = end.AddDate(1, 0, 0).Format(day)
			extended = append(extended, *c)
		}
	}
	a.save()
	a.mu.Unlock()
	a.tell(r.Context())
	for _, c := range extended {
		_ = xbin.NotifyKnow(r.Context(), c.Owner, c.Name+" was extended by law", "It runs until "+c.End+" now.", "#contracts/"+c.ID)
	}
	xbin.WriteJSON(w, 200, map[string]any{"extended": len(extended)})
}

func (a *app) overview(w http.ResponseWriter, r *http.Request) {
	who := xbin.Caller(r).User
	go func() {
		f, err := os.CreateTemp("", "overview")
		if err != nil {
			log.Print(err)
			return
		}
		defer os.Remove(f.Name())
		out := csv.NewWriter(f)
		a.mu.Lock()
		for _, c := range a.list {
			_ = out.Write([]string{c.ID, c.Name, c.End, c.Owner})
		}
		out.Flush()
		a.csv, _ = os.ReadFile(f.Name())
		a.mu.Unlock()
		_ = xbin.NotifyFinished(context.Background(), who, "The yearly overview is ready", "All contracts, a CSV.", "#overview")
	}()
	w.WriteHeader(202)
}

func main() {
	a := &app{}
	if b, err := os.ReadFile(a.file()); err == nil {
		var in struct {
			List []*contract
			Next int
		}
		if err := json.Unmarshal(b, &in); err != nil {
			log.Fatal(err)
		}
		a.list, a.next = in.List, in.Next
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /contracts", a.add)
	mux.HandleFunc("GET /contracts", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		xbin.WriteJSON(w, 200, a.list)
	})
	mux.HandleFunc("POST /contracts/{id}/extend", a.change(func(c *contract, in contract) { c.End, c.Ends = in.End, false }))
	mux.HandleFunc("POST /contracts/{id}/let-end", a.change(func(c *contract, _ contract) { c.Ends = true }))
	mux.HandleFunc("POST /contracts/{id}/owner", a.change(func(c *contract, in contract) { c.Owner = in.Owner }))
	mux.HandleFunc("DELETE /contracts/{id}", a.remove)
	mux.HandleFunc("POST /daily", a.daily)
	mux.HandleFunc("POST /overview", a.overview)
	mux.HandleFunc("GET /overview", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.csv == nil {
			xbin.WriteError(w, 404, "not made yet")
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write(a.csv)
	})
	xbin.Serve(mux)
}
