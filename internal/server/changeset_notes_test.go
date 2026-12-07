package server

import (
	"reflect"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// The review of 2026-12-07, finding 13: a chosen line that carries notes
// (an import line's CODE: sentence, D294) is applied only from a client
// that says it shows them (knows "notes") — one that knows the kinds and
// not the notes would show the line ticked with no sentence at all. A line
// without notes asks nothing more.
func TestKnowsRefusalHoldsNotesToClientsThatShowThem(t *testing.T) {
	cs := delegation.ChangeSet{Items: []delegation.ChangeItem{
		{ChangeOp: delegation.ChangeOp{Kind: delegation.KindTileImport}, Notes: []string{"CODE: it runs that repository's code"}},
		{ChangeOp: delegation.ChangeOp{Kind: delegation.KindImportUpdate}},
	}}
	kinds := []string{delegation.KindTileImport, delegation.KindImportUpdate}
	for _, c := range []struct {
		chosen []int
		knows  []string
		want   []string
	}{
		{[]int{1}, kinds, []string{knowsNotes}},
		{[]int{1}, append(kinds, knowsNotes), nil},
		{[]int{2}, kinds, nil},
		{[]int{1, 2}, []string{knowsNotes}, []string{delegation.KindTileImport, delegation.KindImportUpdate}},
		{[]int{2, 1}, nil, []string{delegation.KindImportUpdate, delegation.KindTileImport, knowsNotes}},
	} {
		if got := knowsRefusal(cs, c.chosen, c.knows); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v knowing %v: %v, want %v", c.chosen, c.knows, got, c.want)
		}
	}
}
