package users

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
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

// Whoever waits for his turn keeps nobody from the store: a crowd that signs in
// would hold up every request of the workspace behind one new password.
func TestNoPasswordIsHashedWithTheStoreLocked(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	was, hashed := argonKey, 0
	defer func() { argonKey = was }()
	what := ""
	argonKey = func(password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte {
		hashed++
		if s.mu.TryLock() {
			s.mu.Unlock()
		} else {
			t.Errorf("%s hashes with the store locked", what)
		}
		return was(password, salt, time, memory, threads, keyLen)
	}
	what = "a new person"
	if _, err := s.Upsert(User{ID: "ada", Role: RoleUser}, "a long password"); err != nil {
		t.Fatal(err)
	}
	what = "a changed password"
	if err := s.ChangePassword("ada", "a long password", "a longer password"); err != nil {
		t.Fatal(err)
	}
	what = "an invite"
	if _, err := s.UpsertInvited(User{ID: "bob", Role: RoleUser}); err != nil {
		t.Fatal(err)
	}
	link, err := s.CreateInvite("bob", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemInvite(link, "bob's long password"); err != nil {
		t.Fatal(err)
	}
	if hashed != 4 {
		t.Errorf("%d hashes, want one for each password that is new or asked for", hashed)
	}
	if _, err := s.RedeemInvite("a link of nobody's", "some long password"); err == nil || hashed != 4 {
		t.Errorf("a link of nobody's: %v, %d hashes", err, hashed)
	}
	for id, password := range map[string]string{"ada": "a longer password", "bob": "bob's long password"} {
		if _, ok := s.Verify(id, password); !ok {
			t.Errorf("%s can't sign in with the new password", id)
		}
	}
}
