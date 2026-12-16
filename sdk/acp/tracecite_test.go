package acp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

// citeVectors is testdata/trace/cites.json: the citation check's cases
// every implementation passes (the kit's are hack/trace-cite.test.mjs).
type citeVectors struct {
	Why   map[string]string `json:"why"`
	Parts map[string]struct {
		Text string `json:"text"`
		Gen  *struct {
			Repeat string `json:"repeat"`
			Count  int    `json:"count"`
			Tail   string `json:"tail"`
		} `json:"gen"`
	} `json:"parts"`
	Cases []struct {
		Name    string    `json:"name"`
		Cite    TraceCite `json:"cite"`
		Request []string  `json:"request"`
		Want    struct {
			OK    bool    `json:"ok"`
			Fixed bool    `json:"fixed"`
			Part  *string `json:"part"`
			Start *int    `json:"start"`
			End   *int    `json:"end"`
			Why   string  `json:"why"`
		} `json:"want"`
	} `json:"cases"`
}

// memParts is a ranged reader over texts held in memory, ranging as the
// protocol's parts read does (never splitting a character); reads counts
// the reads and longest the longest range asked for.
type memParts struct {
	texts   map[string][]uint16
	reads   int
	longest int
}

func (m *memParts) read(_ context.Context, h string, offset, limit int) (*TracePartRange, error) {
	u, ok := m.texts[h]
	if !ok {
		return nil, nil
	}
	m.reads++
	m.longest = max(m.longest, limit)
	if offset > len(u) {
		offset = len(u)
	}
	if offset > 0 && offset < len(u) && u[offset] >= 0xdc00 && u[offset] < 0xe000 {
		offset--
	}
	end := min(len(u), offset+limit)
	if end > offset && end < len(u) && u[end-1] >= 0xd800 && u[end-1] < 0xdc00 {
		end--
	}
	return &TracePartRange{Text: string(utf16.Decode(u[offset:end])), Offset: offset, End: end, Units: len(u)}, nil
}

func loadCiteVectors(t *testing.T) (*citeVectors, *memParts) {
	t.Helper()
	b, err := os.ReadFile("testdata/trace/cites.json")
	if err != nil {
		t.Fatal(err)
	}
	var v citeVectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	m := &memParts{texts: map[string][]uint16{}}
	for h, p := range v.Parts {
		text := p.Text
		if p.Gen != nil {
			text = strings.Repeat(p.Gen.Repeat, p.Gen.Count) + p.Gen.Tail
		}
		sum := sha256.Sum256([]byte(text))
		if hex.EncodeToString(sum[:]) != h {
			t.Fatalf("part %s: its text hashes to %x", h, sum)
		}
		m.texts[h] = utf16.Encode([]rune(text))
	}
	return &v, m
}

// TestTraceCiteVectors runs every case of cites.json through the Go check:
// verified as it stands, moved (and where to), or rejected with the
// normative words.
func TestTraceCiteVectors(t *testing.T) {
	v, m := loadCiteVectors(t)
	for k, w := range map[string]string{"empty": TraceWhyEmpty, "twicePart": TraceWhyTwicePart, "twiceRequest": TraceWhyTwiceRequest,
		"nowhere": TraceWhyNowhere, "nowherePart": TraceWhyNowherePart} {
		if v.Why[k] != w {
			t.Errorf("why %s: the vectors say %q, Go %q", k, v.Why[k], w)
		}
	}
	if len(v.Cases) < 20 {
		t.Fatalf("only %d cases", len(v.Cases))
	}
	for _, c := range v.Cases {
		t.Run(c.Name, func(t *testing.T) {
			m.longest = 0
			got, err := CheckTraceCite(context.Background(), c.Cite, m.read, c.Request, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got.OK != c.Want.OK || got.Fixed != c.Want.Fixed || got.Why != c.Want.Why {
				t.Fatalf("got ok %v fixed %v why %q; want ok %v fixed %v why %q", got.OK, got.Fixed, got.Why, c.Want.OK, c.Want.Fixed, c.Want.Why)
			}
			part, start, end := c.Cite.Part, c.Cite.Start, c.Cite.End
			if c.Want.Part != nil {
				part = *c.Want.Part
			}
			if c.Want.Start != nil {
				start, end = *c.Want.Start, *c.Want.End
			}
			if got.Part != part || got.Start != start || got.End != end || got.Quote != c.Cite.Quote {
				t.Fatalf("got %s [%d, %d) %q; want %s [%d, %d)", got.Part, got.Start, got.End, got.Quote, part, start, end)
			}
			if m.longest > TraceCiteWindow {
				t.Fatalf("a read of %d units: a check reads in ranges", m.longest)
			}
		})
	}
}

// TestTraceCiteRanged: a huge part is read a window at a time — the quote
// at its end found across window edges, the range moved there — and a
// failing read is the check's error, never a verdict.
func TestTraceCiteRanged(t *testing.T) {
	text := strings.Repeat("lorem ipsum dolor ", 20000) + "the needle\n  is here."
	sum := sha256.Sum256([]byte(text))
	h := hex.EncodeToString(sum[:])
	m := &memParts{texts: map[string][]uint16{h: utf16.Encode([]rune(text))}}
	for _, window := range []int{7, 64, 1000, TraceCiteWindow} {
		m.reads, m.longest = 0, 0
		got, err := CheckTraceCite(context.Background(), TraceCite{Part: h, Start: 0, End: 5, Quote: "the needle is here."}, m.read, nil, window)
		if err != nil {
			t.Fatal(err)
		}
		at := len(utf16.Encode([]rune(text))) - len("the needle\n  is here.")
		if !got.OK || !got.Fixed || got.Start != at || got.End != at+len("the needle\n  is here.") {
			t.Fatalf("window %d: %+v, want moved to [%d, …)", window, got, at)
		}
		if m.longest > window {
			t.Fatalf("window %d: a read of %d units", window, m.longest)
		}
	}
	boom := errors.New("the source failed")
	_, err := CheckTraceCite(context.Background(), TraceCite{Part: h, Start: 0, End: 5, Quote: "lorem"},
		func(context.Context, string, int, int) (*TracePartRange, error) { return nil, boom }, nil, 0)
	if !errors.Is(err, boom) {
		t.Fatalf("a failing read: %v", err)
	}
}

// TestTraceRepairText: the repair round's words are the kit's
// (cite.js repairText), quotes as JSON.stringify writes them.
func TestTraceRepairText(t *testing.T) {
	if TraceRepairText(nil) != "" {
		t.Fatal("nothing rejected: no repair text")
	}
	got := TraceRepairText([]TraceRepairItem{{Where: "claims[0].cites[1]", Cite: TraceCite{Part: "ab", Start: 3, End: 9, Quote: "say \"<b>\"\n", Why: TraceWhyNowhere}}})
	want := "One citation could not be verified against the request. For each, quote the request's words exactly, with the part's hash and the range of its text in UTF-16 units — or drop it. " +
		"A claim left with no verified citation is shown as \"not supported by the request\"; this is your one round to repair them.\n" +
		"- claims[0].cites[1]: part ab, range [3, 9), quote \"say \\\"<b>\\\"\\n\": the quote occurs nowhere in the part or in the request."
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if two := TraceRepairText(make([]TraceRepairItem, 2)); !strings.HasPrefix(two, "2 citations could not") {
		t.Fatalf("two: %s", two)
	}
}
