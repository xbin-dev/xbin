// Invoices: one for each order that somebody asks an invoice for. The order
// comes from the Orders tile; what was issued is kept as it was.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type invoice struct {
	Number   string `json:"number"`
	Order    int64  `json:"order"`
	Customer string `json:"customer"`
	Cents    int64  `json:"cents"`
	Issued   int64  `json:"issued"`
}

// order is what this tile reads of an order.
type order struct {
	ID       int64  `json:"id"`
	Customer string `json:"customer"`
	Cents    int64  `json:"cents"`
	Status   string `json:"status"`
}

var issued = xbin.KV(xbin.Resource("issued"))

func key(order int64) string { return fmt.Sprintf("order/%d", order) }

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, f string, a ...any) {
	answer(w, status, map[string]string{"error": fmt.Sprintf(f, a...)})
}

func fetchOrder(id int64) (order, error) {
	var o order
	res, err := xbin.Client().Get(fmt.Sprintf("http://xbin/api/apps/orders/orders/%d", id))
	if err != nil {
		return o, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return o, fmt.Errorf("orders answered %s", res.Status)
	}
	return o, json.NewDecoder(res.Body).Decode(&o)
}

func list(w http.ResponseWriter, r *http.Request) {
	keys, err := issued.List("order/")
	if err != nil {
		fail(w, 500, "%v", err)
		return
	}
	all := []invoice{}
	for _, k := range keys {
		var inv invoice
		if err := issued.GetJSON(k, &inv); err != nil {
			fail(w, 500, "%s: %v", k, err)
			return
		}
		all = append(all, inv)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Number < all[j].Number })
	answer(w, 200, map[string]any{"invoices": all})
}

func of(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("order"), 10, 64)
	if err != nil {
		fail(w, 400, "%q is not an order's number", r.PathValue("order"))
		return
	}
	var inv invoice
	if err := issued.GetJSON(key(id), &inv); err != nil {
		fail(w, 404, "order %d has no invoice", id)
		return
	}
	answer(w, 200, inv)
}

func issue(w http.ResponseWriter, r *http.Request) {
	var in struct{ Order int64 }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Order < 1 {
		fail(w, 400, "want {order}")
		return
	}
	o, err := fetchOrder(in.Order)
	if err != nil {
		fail(w, 502, "%v", err)
		return
	}
	if o.Status == "cancelled" {
		fail(w, 409, "order %d was cancelled", o.ID)
		return
	}
	var had invoice
	if issued.GetJSON(key(o.ID), &had) == nil {
		fail(w, 409, "order %d has the invoice %s", o.ID, had.Number)
		return
	}
	now := time.Now()
	inv := invoice{Number: fmt.Sprintf("%d-%04d", now.Year(), o.ID), Order: o.ID, Customer: o.Customer, Cents: o.Cents, Issued: now.UnixMilli()}
	if err := issued.PutJSON(key(o.ID), inv); err != nil {
		fail(w, 500, "%v", err)
		return
	}
	answer(w, 200, inv)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /invoices", list)
	mux.HandleFunc("GET /invoices/of/{order}", of)
	mux.Handle("POST /invoices", xbin.RoleFunc("writer", issue))
	xbin.Serve(mux)
}
