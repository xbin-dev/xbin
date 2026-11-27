package users

import (
	"os"
	"testing"
)

// TestMain runs this package's tests on a cheaper argon2id cost than
// xbind's: 64 MiB and three passes per password, under -race and twenty
// counts on two cores, made `go test -race -count=20 ./internal/users/`
// outlast its 600 s timeout (the encrypted-homes soak, 2026-11-27). What is
// tested here is the store's logic, not the KDF's strength; a hash records
// no cost, so the tests' hashes are verified with the same cheap one.
// xbind itself never runs this: TestTheKDFCostIsXbinds holds the real one.
func TestMain(m *testing.M) {
	argonCost.time, argonCost.memory, argonCost.threads = 1, 64, 1
	os.Exit(m.Run())
}

// The cost xbind hashes passwords with is the released one: a change to it
// is a change to every password check (a stored hash has no cost of its
// own) and is made on purpose, here and in the constants.
func TestTheKDFCostIsXbinds(t *testing.T) {
	if argonTime != 3 || argonMemory != 64*1024 || argonThreads != 4 || argonKeyLen != 32 {
		t.Fatalf("argon2id cost changed: time %d, memory %d KiB, threads %d, key %d", argonTime, argonMemory, argonThreads, argonKeyLen)
	}
	if argonCost.time == argonTime && argonCost.memory == argonMemory {
		t.Fatal("the tests run on xbind's own cost: TestMain did not lower it")
	}
}
