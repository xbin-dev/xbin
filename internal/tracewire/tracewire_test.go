package tracewire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The seam's lists are the contract's: the reads and the refusal codes of
// sdk/acp/testdata/trace/shapes.json, and its bound on an answer.
func TestMatchesTheContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "sdk", "acp", "testdata", "trace", "shapes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Reads  []struct{ Name string }    `json:"reads"`
		Enums  map[string]json.RawMessage `json:"enums"`
		Limits map[string]json.RawMessage `json:"limits"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Reads) != len(Reads) {
		t.Fatalf("reads: the contract has %d, the seam %d", len(c.Reads), len(Reads))
	}
	for i, r := range c.Reads {
		if Reads[i] != r.Name || !Known(r.Name) {
			t.Errorf("read %d: contract %q, seam %q", i, r.Name, Reads[i])
		}
	}
	var codes []string
	if err := json.Unmarshal(c.Enums["ErrCode"], &codes); err != nil {
		t.Fatalf("ErrCode: %v: %s", err, c.Enums["ErrCode"])
	}
	want := map[string]int{BadRequest: 400, Forbidden: 403, NotFound: 404, Gone: 410, TooLarge: 413, Unsupported: 501, Unavailable: 503}
	if len(codes) != len(want) {
		t.Fatalf("codes: the contract has %v", codes)
	}
	for _, code := range codes {
		if st, ok := want[code]; !ok || Errorf(code, "x").HTTPStatus() != st {
			t.Errorf("code %q: status %d, want %d (known %v)", code, Errorf(code, "x").HTTPStatus(), st, ok)
		}
	}
	if Errorf("something else", "x").HTTPStatus() != 500 {
		t.Error("an unknown code is not a client's error")
	}
	if Known("events") || Known("") {
		t.Error("Known admits a read the protocol has not")
	}
	var answer int
	if err := json.Unmarshal(c.Limits["answer"], &answer); err != nil || answer != MaxAnswer {
		t.Errorf("the bound on an answer: the contract says %s, the seam %d (%v)", c.Limits["answer"], MaxAnswer, err)
	}
}
