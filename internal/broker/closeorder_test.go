package broker

import (
	"reflect"
	"testing"
)

// Close's order: what still delivers (holder notices, partition mail —
// through the proxy, which mounts a tile's volumes) is closed and waited
// for BEFORE the resources' decrypted views are taken down; the other way
// round a delivery in flight at shutdown mounted them again after, and
// that gocryptfs outlived xbind.
func TestCloseOrder(t *testing.T) {
	var steps []string
	prev := closeStep
	closeStep = func(s string) { steps = append(steps, s) }
	defer func() { closeStep = prev }()
	b := &Broker{}
	b.Close()
	if want := []string{"deliveries", "resources"}; !reflect.DeepEqual(steps, want) {
		t.Fatalf("Close's order: %v, want %v", steps, want)
	}
}
