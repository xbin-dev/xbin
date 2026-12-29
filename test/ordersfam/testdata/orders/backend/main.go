// Orders: every order of the shop, in one sqlite table. The other tiles read
// and place them through this API (API.md).
package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type order struct {
	ID       int64  `json:"id"`
	Customer string `json:"customer"`
	SKU      string `json:"sku"`
	Qty      int    `json:"qty"`
	Cents    int64  `json:"cents"`
	Status   string `json:"status"`
	Created  int64  `json:"created"`
}

const columns = `id, customer, sku, qty, cents, status, created`

type api struct{ db *sql.DB }

func scan(row interface{ Scan(...any) error }) (order, error) {
	var o order
	err := row.Scan(&o.ID, &o.Customer, &o.SKU, &o.Qty, &o.Cents, &o.Status, &o.Created)
	return o, err
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, f string, a ...any) {
	answer(w, status, map[string]string{"error": fmt.Sprintf(f, a...)})
}

// one finds the order a request names in its path, or answers why not.
func (a *api) one(w http.ResponseWriter, r *http.Request) (order, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 400, "%q is not an order's number", r.PathValue("id"))
		return order{}, false
	}
	o, err := scan(a.db.QueryRow(`SELECT `+columns+` FROM orders WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "there is no order %d", id)
		return order{}, false
	}
	if err != nil {
		fail(w, 500, "%v", err)
		return order{}, false
	}
	return o, true
}

func (a *api) list(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 20
	}
	customer := r.URL.Query().Get("customer")
	rows, err := a.db.Query(`SELECT `+columns+` FROM orders WHERE ? = '' OR customer = ? ORDER BY id DESC LIMIT ?`, customer, customer, min(limit, 1000))
	if err != nil {
		fail(w, 500, "%v", err)
		return
	}
	defer rows.Close()
	all := []order{}
	for rows.Next() {
		o, err := scan(rows)
		if err != nil {
			fail(w, 500, "%v", err)
			return
		}
		all = append(all, o)
	}
	answer(w, 200, map[string]any{"orders": all})
}

func (a *api) get(w http.ResponseWriter, r *http.Request) {
	if o, ok := a.one(w, r); ok {
		answer(w, 200, o)
	}
}

func (a *api) place(w http.ResponseWriter, r *http.Request) {
	var o order
	if err := json.NewDecoder(r.Body).Decode(&o); err != nil || o.Customer == "" || o.SKU == "" || o.Qty < 1 {
		fail(w, 400, "want {customer, sku, qty, cents}")
		return
	}
	o.Status, o.Created = "placed", time.Now().UnixMilli()
	res, err := a.db.Exec(`INSERT INTO orders (customer, sku, qty, cents, status, created) VALUES (?, ?, ?, ?, ?, ?)`,
		o.Customer, o.SKU, o.Qty, o.Cents, o.Status, o.Created)
	if err != nil {
		fail(w, 500, "%v", err)
		return
	}
	o.ID, _ = res.LastInsertId()
	if err := tellShipping(o, "placed"); err != nil {
		log.Printf("order %d: shipping wasn't told: %v", o.ID, err)
	}
	answer(w, 200, o)
}

func (a *api) setStatus(w http.ResponseWriter, r *http.Request) {
	var in struct{ Status string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || (in.Status != "placed" && in.Status != "shipped" && in.Status != "cancelled") {
		fail(w, 400, "want {status}: placed, shipped or cancelled")
		return
	}
	o, ok := a.one(w, r)
	if !ok {
		return
	}
	if _, err := a.db.Exec(`UPDATE orders SET status = ? WHERE id = ?`, in.Status, o.ID); err != nil {
		fail(w, 500, "%v", err)
		return
	}
	o.Status = in.Status
	if o.Status == "cancelled" {
		if err := tellShipping(o, "cancelled"); err != nil {
			log.Printf("order %d: shipping wasn't told: %v", o.ID, err)
		}
	}
	answer(w, 200, o)
}

// tellShipping calls shipping's hook: it packs what was placed.
func tellShipping(o order, event string) error {
	b, _ := json.Marshal(map[string]any{"order_id": o.ID, "event": event, "sku": o.SKU, "qty": o.Qty})
	res, err := xbin.Client().Post("http://xbin/api/apps/shipping/hooks/order", "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("shipping answered %s", res.Status)
	}
	return nil
}

func main() {
	db, err := open(xbin.Resource("db"))
	if err != nil {
		log.Fatal(err)
	}
	a := &api{db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders", a.list)
	mux.HandleFunc("GET /orders/{id}", a.get)
	mux.Handle("POST /orders", xbin.RoleFunc("writer", a.place))
	mux.Handle("POST /orders/{id}/status", xbin.RoleFunc("writer", a.setStatus))
	xbin.Serve(mux)
}
