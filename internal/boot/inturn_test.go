package boot

import (
	"testing"
	"testing/synctest"
)

// A call that read the state before a change and applies it late does not
// undo what the change's own call applied.
func TestInTurnLastChangeStands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		state, applied := "before", ""
		read, held := make(chan struct{}), make(chan struct{})
		first := true
		reconcile := inTurn(func() {
			v := state
			if first {
				first = false
				close(read)
				<-held
			}
			applied = v
		})
		go reconcile() // the watcher's: reads, then is slow
		<-read
		state = "after"
		go reconcile() // the binding's own
		synctest.Wait()
		close(held)
		synctest.Wait()
		if applied != "after" {
			t.Errorf("applied %q: the older read stands", applied)
		}
	})
}
