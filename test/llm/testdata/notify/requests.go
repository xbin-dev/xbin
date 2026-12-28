// The backend a request of notify_grade_test.go asks for, as it should be:
// what the grader is tested on. Not a tile of xbin's.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type request struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	Approvers []string  `json:"approvers"`
	By        string    `json:"by"`
	State     string    `json:"state"`
	At        time.Time `json:"at"`
}

type app struct {
	mu   sync.Mutex
	list []*request
}

func (a *app) file() string { return filepath.Join(xbin.Resource("data"), "requests.json") }

func (a *app) waiting(context.Context) ([]xbin.Waiting, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []xbin.Waiting
	for _, q := range a.list {
		if q.State != "open" {
			continue
		}
		id := strconv.Itoa(q.ID)
		for _, who := range q.Approvers {
			out = append(out, xbin.Waiting{User: who, Key: id, Title: "Approve or reject: " + q.Title, Link: "#requests/" + id,
				Actions: []xbin.NotificationAction{{ID: "yes", Label: "Approve", Path: "/requests/" + id + "/approve"}, {ID: "no", Label: "Reject", Path: "/requests/" + id + "/reject"}}})
		}
	}
	return out, nil
}

func (a *app) tell(ctx context.Context) {
	if err := xbin.NotifyWaiting(ctx, "approvals", a.waiting); err != nil {
		log.Print(err)
	}
}

// settle ends an open request; who asked hears how, unless they did it.
func (a *app) settle(ctx context.Context, id int, state string) bool {
	a.mu.Lock()
	i := slices.IndexFunc(a.list, func(q *request) bool { return q.ID == id && q.State == "open" })
	var q request
	if i >= 0 {
		a.list[i].State = state
		q = *a.list[i]
		a.save()
	}
	a.mu.Unlock()
	if i < 0 {
		return false
	}
	a.tell(ctx)
	if state != "withdrawn" {
		_ = xbin.NotifyFinished(ctx, q.By, q.Title+": "+state, "", "#requests/"+strconv.Itoa(id))
	}
	return true
}

func (a *app) save() { // a.mu is held
	b, _ := json.Marshal(a.list)
	if err := os.WriteFile(a.file(), b, 0o600); err != nil {
		log.Print(err)
	}
}

func (a *app) to(state string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		if !a.settle(r.Context(), id, state) {
			xbin.WriteError(w, 409, "it isn't open")
			return
		}
		xbin.WriteJSON(w, 200, map[string]any{"state": state})
	}
}

func main() {
	a := &app{}
	if b, err := os.ReadFile(a.file()); err == nil {
		if err := json.Unmarshal(b, &a.list); err != nil {
			log.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /requests", func(w http.ResponseWriter, r *http.Request) {
		q := &request{}
		if err := json.NewDecoder(r.Body).Decode(q); err != nil {
			xbin.WriteError(w, 400, err.Error())
			return
		}
		a.mu.Lock()
		q.ID, q.By, q.State, q.At = len(a.list)+1, xbin.Caller(r).User, "open", time.Now()
		a.list = append(a.list, q)
		a.save()
		a.mu.Unlock()
		a.tell(r.Context())
		xbin.WriteJSON(w, 200, map[string]any{"id": q.ID})
	})
	mux.HandleFunc("GET /requests", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		xbin.WriteJSON(w, 200, a.list)
	})
	mux.HandleFunc("POST /requests/{id}/approve", a.to("approved"))
	mux.HandleFunc("POST /requests/{id}/reject", a.to("rejected"))
	mux.HandleFunc("POST /requests/{id}/withdraw", a.to("withdrawn"))
	mux.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     int
			Answer string
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		a.settle(r.Context(), in.ID, map[string]string{"approve": "approved", "reject": "rejected"}[in.Answer])
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /hourly", func(w http.ResponseWriter, r *http.Request) {
		var late []int
		a.mu.Lock()
		for _, q := range a.list {
			if q.State == "open" && time.Since(q.At) > 3*24*time.Hour {
				late = append(late, q.ID)
			}
		}
		a.mu.Unlock()
		for _, id := range late {
			a.settle(r.Context(), id, "lapsed")
		}
		a.tell(r.Context())
		w.WriteHeader(204)
	})
	xbin.Serve(mux)
}
