package users

import (
	"sync"
	"sync/atomic"
	"testing"
)

// However many people sign in at once, no more passwords are hashed at a time
// than the machine has processors for: each hash holds 64 MiB. All of them get
// their answer, and it is the right one.
func TestPasswordsAreHashedInTurns(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(User{ID: "ada", Name: "Ada", Role: RoleUser}, "a long password"); err != nil {
		t.Fatal(err)
	}
	var now, most atomic.Int32
	full, was := make(chan struct{}), argonKey
	defer func() { argonKey = was }()
	argonKey = func(password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte {
		n := now.Add(1)
		defer now.Add(-1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		if int(n) == cap(keyTurns) {
			select {
			case <-full:
			default:
				close(full)
			}
		}
		<-full // each is at it until as many are as may be
		return was(password, salt, time, memory, threads, keyLen)
	}
	var all sync.WaitGroup
	for i := range 4*cap(keyTurns) + 1 {
		all.Go(func() {
			right := i%2 == 0
			if _, ok := s.Verify("ada", map[bool]string{true: "a long password", false: "another one"}[right]); ok != right {
				t.Errorf("person %d: in %v, want %v", i, ok, right)
			}
		})
	}
	all.Wait()
	if n := int(most.Load()); n != cap(keyTurns) {
		t.Errorf("%d passwords were hashed at once, want %d", n, cap(keyTurns))
	}
}
