package term

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/vm"
)

// The VM of a session on several tiles is in the VM budget as no tile's; one
// on a single tile's as its directory's, as ever.
func TestSeveralVMOwner(t *testing.T) {
	if got := (openOpts{}).vmOwner("apps/x/src"); got != "apps/x/src" {
		t.Errorf("on one tile: %q", got)
	}
	if got := (openOpts{others: []otherTile{{tile: "apps/y"}}}).vmOwner("apps/x"); got != vm.Several {
		t.Errorf("on several: %q", got)
	}
}
