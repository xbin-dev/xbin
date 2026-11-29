package homestore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A person who has a plaintext home gets a NEW, empty encrypted one in its
// place at their first session where a home can be born encrypted and
// none of their sessions is open on the plaintext one (D262). The plaintext
// home stays exactly as it is, recorded by its identity as the volume's
// previous home. While a session holds it, a new one joins it; a sealed
// vault refuses; the operator's switch off, or a host that cannot, leaves
// it in use; the root token's is never touched.
func TestPolicyReplacesAPlaintextHome(t *testing.T) {
	x := newPolicy(t, nil)
	carol := acct("carol")
	x.uids["carol"] = carol.Instance
	x.uids["dave"] = "" // no uid yet: given one where his home is replaced
	for _, id := range []string{"carol", "dave", "owner"} {
		mustWrite(t, filepath.Join(x.homes, id, ".bashrc"), id+"'s own")
		mustWrite(t, filepath.Join(x.homes, id, ".ssh", "id_ed25519"), id+"'s key")
	}
	before := map[string]string{}
	for _, id := range []string{"carol", "dave", "owner"} {
		before[id] = tree(t, filepath.Join(x.homes, id))
	}
	untouched := func(when string) {
		t.Helper()
		for id, b := range before {
			if got := tree(t, filepath.Join(x.homes, id)); got != b {
				t.Fatalf("%s: homes/%s changed:\n%s\nwas:\n%s", when, id, got, b)
			}
		}
	}

	// the operator's switch off: the plaintext home, nothing made
	x.off = true
	if h, err := x.p.Open("carol"); err != nil || h.Encrypted || h.Why != WhyOff {
		t.Fatalf("switched off: %+v %v", h, err)
	}
	x.off = false
	// a sealed vault: refused, saying what to do
	x.sealed = true
	if _, err := x.p.Open("carol"); !IsSealed(err) || !strings.Contains(err.Error(), "ask an admin to unseal it") {
		t.Fatalf("sealed: %v", err)
	}
	x.sealed = false
	// a session open on it: the next one joins it
	rel, err := x.p.UsePlain("carol", Pin{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []func(string) (Home, error){x.p.Look, x.p.Open} {
		if h, err := f("carol"); err != nil || h.Encrypted || h.Why != WhyInUse || !strings.Contains(h.Says, "a session of yours is open on it") {
			t.Fatalf("with a session on the plaintext home: %+v %v", h, err)
		}
	}
	// …and one that looked before that session took it is not given a
	// volume beside it (Replace refuses under the id lock)
	if err := x.s.Replace(carol); !errors.Is(err, errPlainInUse) {
		t.Fatalf("Replace under a plain use: %v", err)
	}
	rel()
	if len(x.f.inits) != 0 || len(x.minted) != 0 {
		t.Fatalf("something was made: %v %v", x.f.inits, x.minted)
	}
	untouched("before the switch")

	// none open: Look says it will be replaced, and makes nothing
	h, err := x.p.Look("carol")
	if err != nil || !h.Encrypted || !h.New || !h.Replaces || h.Lease != nil || len(x.f.inits) != 0 {
		t.Fatalf("Look of a plaintext home to be replaced: %+v %v", h, err)
	}
	// Open replaces it: a new, empty volume whose state names the old home
	// by its identity
	h, err = x.p.Open("carol")
	if err != nil || !h.Encrypted || !h.Created || !h.Previous || h.Lease == nil || h.Seeded {
		t.Fatalf("Open, the switch: %+v %v", h, err)
	}
	h.Lease.Release()
	st, err := x.s.stateOf(carol)
	if err != nil || st.State != StateEncrypted || st.Previous == nil || st.Previous.Path != "homes/carol" || st.Previous.ID == nil || !x.s.isPrevious(carol, st) {
		t.Fatalf("carol's state after the switch: %+v %v", st, err)
	}
	// from now on her volume is her home; a plaintext use is refused
	if h, err := x.p.Open("carol"); err != nil || !h.Encrypted || h.Created || !h.Previous {
		t.Fatalf("the next Open: %+v %v", h, err)
	} else {
		h.Lease.Release()
	}
	if _, err := x.p.UsePlain("carol", Pin{}); !errors.Is(err, ErrNowEncrypted) {
		t.Fatalf("a plaintext use once replaced: %v", err)
	}
	if !x.p.TellReplaced("carol") || x.p.TellReplaced("carol") {
		t.Fatal("told of the new home: once, and only once")
	}
	// an account with no uid yet is given one first
	if h, err := x.p.Open("dave"); err != nil || !h.Encrypted || !h.Previous || x.uids["dave"] == "" {
		t.Fatalf("Open of dave (no uid yet): %+v %v", h, err)
	} else {
		h.Lease.Release()
	}
	// the root token's: never
	if h, err := x.p.Open("owner"); err != nil || h.Encrypted || h.Why != WhyNoAccount {
		t.Fatalf("the owner key's home: %+v %v", h, err)
	}
	untouched("after the switch")
}

// With the operator's switch off a person whose volume replaced a
// plaintext home that is still there, by its identity, gets that home again
// — the volume is not opened — and gets the volume back when it is on.
// One whose previous home was removed, or is not the recorded directory
// (made again, restored from a backup), keeps the volume; one whose home
// was born encrypted keeps it too.
func TestPolicyRollback(t *testing.T) {
	x := newPolicy(t, nil)
	for _, id := range []string{"carol", "erin", "fred"} {
		x.uids[id] = acct(id).Instance
		mustWrite(t, filepath.Join(x.homes, id, ".bashrc"), id+"'s own")
		h, err := x.p.Open(id)
		if err != nil || !h.Previous {
			t.Fatalf("replacing %s: %+v %v", id, h, err)
		}
		h.Lease.Release()
	}
	x.uids["gina"] = acct("gina").Instance // born encrypted
	if h, err := x.p.Open("gina"); err != nil || !h.Encrypted || h.Previous {
		t.Fatalf("gina's birth: %+v %v", h, err)
	} else {
		h.Lease.Release()
	}
	// erin's previous home was removed by hand; fred's is another
	// directory now (made again: a new identity)
	if err := os.Rename(filepath.Join(x.homes, "erin"), filepath.Join(x.s.o.Root, "erin-moved-away")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(x.homes, "fred"), filepath.Join(x.s.o.Root, "fred-old")); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(x.homes, "fred", ".bashrc"), "made again")
	carolHolds := func() (n int) {
		for _, h := range x.f.all() {
			if h.spec.Volume != nil && strings.Contains(h.spec.Volume.Cipher, acct("carol").volume()) {
				n++
			}
		}
		return n
	}
	holdsBefore := carolHolds()

	for round := 0; round < 2; round++ { // off → on → off
		x.off = true
		for _, f := range []func(string) (Home, error){x.p.Look, x.p.Open} {
			h, err := f("carol")
			if err != nil || h.Encrypted || !h.Reverted || h.Why != WhyOff || h.Lease != nil || !strings.Contains(h.Says, "earlier unencrypted home is in use again") {
				t.Fatalf("round %d: carol, switched off: %+v %v", round, h, err)
			}
		}
		rel, err := x.p.UsePlain("carol", Pin{})
		if err != nil {
			t.Fatalf("round %d: a plaintext use of the previous home, switched off: %v", round, err)
		}
		rel()
		if _, _, ok, err := x.p.TileHomes("carol"); ok || err != nil {
			t.Fatal("switched off, carol's tile homes in the volume are taken for hers")
		}
		if n := carolHolds(); n != holdsBefore+round {
			t.Fatalf("round %d: switched off, a hold was started for carol's volume (%d holds)", round, n)
		}
		for _, id := range []string{"erin", "fred", "gina"} {
			h, err := x.p.Open(id)
			if err != nil || !h.Encrypted || h.Reverted || h.Lease == nil {
				t.Fatalf("round %d: %s, switched off: %+v %v — the volume", round, id, h, err)
			}
			h.Lease.Release()
		}
		x.off = false
		h, err := x.p.Open("carol")
		if err != nil || !h.Encrypted || h.Created || h.Lease == nil {
			t.Fatalf("round %d: carol, on again: %+v %v — her volume", round, h, err)
		}
		h.Lease.Release()
	}
	if _, err := x.p.UsePlain("carol", Pin{}); !errors.Is(err, ErrNowEncrypted) {
		t.Fatalf("on: a plaintext use of carol's previous home: %v", err)
	}
}

// An id given again after its account was deleted: the earlier account's
// previous home is nobody's. The new account gets a new encrypted home
// beside it — never that directory — and with the switch off it is
// refused, not handed the earlier one's home.
func TestPolicyAnIDGivenAgain(t *testing.T) {
	retired := map[string]bool{}
	x := newPolicy(t, func(o *Options) {
		o.Retired = func(id, inst string) bool { return retired[id+"."+inst] }
	})
	old := acct("alice")
	x.uids["alice"] = old.Instance
	mustWrite(t, filepath.Join(x.homes, "alice", ".bashrc"), "the earlier alice's")
	if h, err := x.p.Open("alice"); err != nil || !h.Previous {
		t.Fatalf("the earlier alice's switch: %+v %v", h, err)
	} else {
		h.Lease.Release()
	}
	before := tree(t, filepath.Join(x.homes, "alice"))
	retired[old.volume()] = true // deleted…
	x.uids["alice"] = ""         // …and made again
	x.off = true
	if _, err := x.p.Open("alice"); !errors.Is(err, ErrKeptOriginal) {
		t.Fatalf("switched off, the new alice: %v — refused", err)
	}
	if _, err := x.p.UsePlain("alice", Pin{}); !errors.Is(err, ErrKeptOriginal) {
		t.Fatalf("switched off, a plaintext use for the new alice: %v", err)
	}
	x.off = false
	h, err := x.p.Open("alice")
	if err != nil || !h.Encrypted || !h.Created || h.Previous || h.Account.Instance == old.Instance {
		t.Fatalf("the new alice: %+v %v — a new home of her own, beside", h, err)
	}
	h.Lease.Release()
	if got := tree(t, filepath.Join(x.homes, "alice")); got != before {
		t.Fatalf("the earlier alice's home changed:\n%s", got)
	}
	k := x.p.KeptHomes()
	if len(k) != 1 || k[0].User != "alice" || k[0].What != KeptEarlierAccount {
		t.Fatalf("kept: %+v", k)
	}
}

// The kept homes an admin is shown are read from the disk: a previous
// home, an unrecognised one beside an encrypted home; never a home in use
// (plaintext, or a previous one in use again while switched off); gone
// with its directory.
func TestKeptHomesFromDisk(t *testing.T) {
	x := newPolicy(t, nil)
	x.s.runTool = nil
	for _, id := range []string{"carol", "fred", "hana"} {
		x.uids[id] = acct(id).Instance
		mustWrite(t, filepath.Join(x.homes, id, ".bashrc"), id+"'s own")
	}
	for _, id := range []string{"carol", "fred"} {
		h, err := x.p.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		h.Lease.Release()
	}
	if err := os.Rename(filepath.Join(x.homes, "fred"), filepath.Join(x.s.o.Root, "fred-old")); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(x.homes, "fred", ".bashrc"), "made again")
	want := func(when string, w map[string]string) {
		t.Helper()
		got := map[string]string{}
		for _, k := range x.p.KeptHomes() {
			got[k.User] = k.What
			if k.Path != filepath.Join(x.homes, k.User) {
				t.Fatalf("%s: path %q", when, k.Path)
			}
		}
		if len(got) != len(w) {
			t.Fatalf("%s: kept %v, want %v", when, got, w)
		}
		for u, what := range w {
			if got[u] != what {
				t.Fatalf("%s: kept %v, want %v", when, got, w)
			}
		}
	}
	want("on", map[string]string{"carol": KeptPrevious, "fred": KeptUnrecognised})
	x.off = true
	want("switched off", map[string]string{"fred": KeptUnrecognised}) // (carol's is in use again)
	x.off = false
	if err := os.Rename(filepath.Join(x.homes, "carol"), filepath.Join(x.s.o.Root, "carol-removed")); err != nil {
		t.Fatal(err)
	}
	want("carol's removed", map[string]string{"fred": KeptUnrecognised})
}
