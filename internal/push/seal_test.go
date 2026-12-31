package push

import (
	"bytes"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The vectors in native/spec/push-vectors.json are generated here from
// fixed keys and nonces; the app's extension tests against the same file.
// UPDATE_VECTORS=1 rewrites it (review the diff: a changed ciphertext means
// the format changed, which old apps cannot read).

type vector struct {
	Name             string   `json:"name"`
	RecipientPrivate string   `json:"recipientPrivate"`
	RecipientPublic  string   `json:"recipientPublic"`
	EphemeralPrivate string   `json:"ephemeralPrivate"`
	EphemeralPublic  string   `json:"ephemeralPublic"`
	Nonce            string   `json:"nonce"`
	SharedSecret     string   `json:"sharedSecret"`
	Secret           string   `json:"secret,omitempty"` // the registration's: an envelope of the second way
	Key              string   `json:"key"`
	Plaintext        string   `json:"plaintext"`
	Envelope         Envelope `json:"envelope"`
}

type invalidVector struct {
	Name             string   `json:"name"`
	RecipientPrivate string   `json:"recipientPrivate"`
	Envelope         Envelope `json:"envelope"`
}

// exchangeVector is one exchange (exchange.go) as the phone sees it. What
// the workspace answers is random: opened, never made again.
type exchangeVector struct {
	PhonePrivate string `json:"phonePrivate"` // the X-Wing key's 32-byte seed
	PhonePublic  string `json:"phonePublic"`
	Encapsulated string `json:"encapsulated"`
	Secret       string `json:"secret"`
	ID           string `json:"id"`
}

type vectorFile struct {
	Format      string          `json:"format"`
	Description string          `json:"description"`
	Vectors     []vector        `json:"vectors"`
	Invalid     []invalidVector `json:"invalid"`
	Exchange    exchangeVector  `json:"exchange"`
}

// phoneSide is the phone's half of an exchange (the app's, in CryptoKit).
func phoneSide(t *testing.T, k hpke.PrivateKey, enc string) Secret {
	t.Helper()
	e, err := b64.DecodeString(enc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := hpke.NewRecipient(e, k, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte("xbin-push-v2"))
	if err != nil {
		t.Fatal(err)
	}
	key, err1 := ctx.Export("secret", 32)
	id, err2 := ctx.Export("id", 12)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	return Secret{ID: b64.EncodeToString(id), Key: b64.EncodeToString(key)}
}

// exchangeFrom is the file's exchange, its values worked out anew from the
// phone's key and the encapsulated key it has (a new one when it has none).
func exchangeFrom(t *testing.T, have exchangeVector) exchangeVector {
	t.Helper()
	k, err := hpke.MLKEM768X25519().NewPrivateKey(fixed("exchange", 32))
	if err != nil {
		t.Fatal(err)
	}
	pub := b64.EncodeToString(k.PublicKey().Bytes())
	if have.Encapsulated == "" {
		if have.Encapsulated, _, err = exchange(pub); err != nil {
			t.Fatal(err)
		}
	}
	s := phoneSide(t, k, have.Encapsulated)
	return exchangeVector{PhonePrivate: b64.EncodeToString(fixed("exchange", 32)), PhonePublic: pub,
		Encapsulated: have.Encapsulated, Secret: s.Key, ID: s.ID}
}

func readVectors(t *testing.T) (vf vectorFile, raw []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "native", "spec", "push-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &vf); err != nil {
		t.Fatal(err)
	}
	return vf, raw
}

func intp(n int) *int { return &n }

// withSecret begins the names of the vectors sealed with the exchange's secret.
const withSecret = "with the secret: "

// vectorIcon is a tile's icon as a payload carries it (tileicon's Small of
// examples/calendar/icon.svg): 64 px, a palette, 117 bytes.
const vectorIcon = "iVBORw0KGgoAAAANSUhEUgAAAEAAAABAAQMAAACQp+OdAAAABlBMVEWKH+D///8uPekIAAAAKklEQVR42szPoREAMBDDMO+/tDrCk4AaieXSLmUA4CNU3TDCvTX6tekNAHC7xzkb5y/QAAAAAElFTkSuQmCC"

func fixed(label string, n int) []byte {
	h := sha256.Sum256([]byte("xbin-push-vector/" + label))
	return h[:n]
}

func buildVectors(t *testing.T, x exchangeVector) vectorFile {
	t.Helper()
	cases := []struct {
		name string
		p    Payload
	}{
		{"agent permission", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: KindAgentPermission, Title: "Permission needed — calendar",
			Body: "Bash: go test ./...", Link: "agent/s-1a2b", CollapseID: "agent:s-1a2b:perm:p3"}},
		{"tile notification, unicode", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: "tile.alert", Title: "Zürich 🚆 delay",
			Body: "Your train is 5 min late — 次の電車 <b>&</b>\nplatform 7", Link: "c/apps/trains/#t=42"}},
		{"test, empty link", Payload{V: 1, WS: "d3M", Kind: KindTest, Title: "xbin", Body: "Test notification"}},
		// The inbox row's fields (D347; native/spec/push.md §2): after the
		// fields an older app reads, which keep their bytes.
		{"tile notification, inbox row", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: "tile.question", Title: "A question about the offsite",
			Body: "Which day works for everyone?", Link: "c/apps/agent/#c=42", CollapseID: "needs:42",
			ID: "n_0p6v3m8k4s2g000cq1x7", Level: "important", Group: &PayloadGroup{Key: "c=42", Title: "Plan the offsite"}, Badge: intp(4)}},
		{"agent turn, inbox row with xbind's group", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: KindAgentTurn, Title: "Turn finished — calendar",
			Body: "go test ./... passed", Link: "agent/s-1a2b", CollapseID: "agent:s-1a2b:turn",
			ID: "n_0p6v3m8k4s2g000cq1x8", Level: "normal", Group: &PayloadGroup{Key: "agent/s-1a2b", Title: "calendar"}, Badge: intp(0)}},
		{"quiet tile notification, no group", Payload{V: 1, WS: "d3M", Kind: "tile", Title: "Digest ready", Link: "c/apps/digest/",
			ID: "n_0p6v3m8k4s2g000cq1x9", Level: "quiet", Badge: intp(2)}},
		// A tile's buttons (D423, §2.3): what they are called, never what they do.
		{"tile notification with buttons", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: "tile.mail", Title: "Ann: lunch on Friday?",
			Body: "The place by the canal, 12:30?", Link: "c/apps/mail/#m=42", CollapseID: "tile:apps/mail:m-42",
			ID: "n_0p6v3m8k4s2g000cq1xa", Level: "normal", Badge: intp(3), Count: 2,
			Actions: `[{"id":"archive","label":"Archive","icon":"archive"},{"id":"reply","label":"Reply…","icon":"reply","input":{"placeholder":"Your reply","button":"Send"}},` +
				`{"id":"delete","label":"Delete","destructive":true},{"id":"open","label":"See the thread","open":"c/apps/mail/#m=42&thread"}]`}},
		// Pictures (D438, §2.4): the tile's icon with everything else of a
		// row; a person's picture, and whose; a quiet one (drawn passively).
		{"tile notification with the tile's icon", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: "tile.question", Title: "Which day for the offsite?",
			Body: "Tuesday or Thursday. Everyone else answered.", Link: "c/apps/calendar/#poll=7", CollapseID: "tile:apps/calendar:poll-7",
			ID: "n_0p6v3m8k4s2g000cq1xb", Level: "important", Group: &PayloadGroup{Key: "poll=7", Title: "Offsite"}, Badge: intp(2), Count: 1, Icon: vectorIcon}},
		{"tile notification from a person, with a picture", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: "tile.mail", Title: "Ann Smith: lunch on Friday?",
			Body: "The place by the canal, 12:30?", Link: "c/apps/mail/#m=42", CollapseID: "tile:apps/mail:m-42",
			ID: "n_0p6v3m8k4s2g000cq1xc", Level: "normal", Badge: intp(3), Count: 2, Actions: `[{"id":"archive","label":"Archive","icon":"archive"}]`,
			Person: &PayloadPerson{Name: "Ann Smith"}, Picture: "3q2-7wABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhs", Icon: vectorIcon}},
		{"quiet agent turn", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: KindAgentTurn, Title: "Agent finished — calendar", Body: "The turn is done.",
			Link: "agent/s-1a2b", CollapseID: "agent:s-1a2b:turn", ID: "n_0p6v3m8k4s2g000cq1xd", Level: "quiet",
			Group: &PayloadGroup{Key: "agent/s-1a2b", Title: "calendar"}, Badge: intp(2), Count: 1, Icon: vectorIcon}},
		// The clearing push (D347, §4.1): a background push naming rows
		// handled elsewhere — the two above, read on the web.
		{"inbox clear, background", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: KindInboxClear, Badge: intp(1),
			Inbox: &PayloadInbox{V: 1, IDs: []string{"n_0p6v3m8k4s2g000cq1x7", "n_0p6v3m8k4s2g000cq1x9"}, Seq: 120}}},
		// Sealed with the exchange's secret (§3): an alert and a clearing push.
		{withSecret + "tile notification", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: "tile.alert", Title: "Zürich 🚆 delay",
			Body: "Your train is 5 min late — 次の電車 <b>&</b>\nplatform 7", Link: "c/apps/trains/#t=42"}},
		{withSecret + "inbox clear, background", Payload{V: 1, WS: "Zm9vYmFyYmF6cXV4", Kind: KindInboxClear, Badge: intp(1),
			Inbox: &PayloadInbox{V: 1, IDs: []string{"n_0p6v3m8k4s2g000cq1x7"}, Seq: 121}}},
	}
	secret, err := b64.DecodeString(x.Secret)
	if err != nil {
		t.Fatal(err)
	}
	out := vectorFile{Format: "xbin-push-v1", Exchange: x,
		Description: "X25519 + HKDF-SHA256(salt = epk || recipientPublic, info = \"xbin-push-v1\") + AES-256-GCM, no AAD; a vector with a secret: the HKDF input is secret || sharedSecret, the info \"xbin-push-v2\". exchange: HPKE base mode, X-Wing + HKDF-SHA256 + AES-256-GCM, info \"xbin-push-v2\", exports \"secret\" (32) and \"id\" (12). All binary values base64url without padding; plaintext is the exact UTF-8 JSON that was sealed. See native/spec/push.md."}
	for i, c := range cases {
		rpriv, err := ecdh.X25519().NewPrivateKey(fixed("recipient/"+c.name, 32))
		if err != nil {
			t.Fatal(err)
		}
		eph, err := ecdh.X25519().NewPrivateKey(fixed("ephemeral/"+c.name, 32))
		if err != nil {
			t.Fatal(err)
		}
		nonce := fixed("nonce/"+c.name, 12)
		pt, err := marshalPayload(c.p)
		if err != nil {
			t.Fatal(err)
		}
		var with []byte
		vecSecret := ""
		if strings.HasPrefix(c.name, withSecret) {
			with, vecSecret = secret, x.Secret
		}
		env, err := seal(eph, nonce, rpriv.PublicKey().Bytes(), with, pt)
		if err != nil {
			t.Fatal(err)
		}
		shared, _ := eph.ECDH(rpriv.PublicKey())
		key, _ := deriveKey(eph, rpriv.PublicKey().Bytes(), with)
		out.Vectors = append(out.Vectors, vector{Name: c.name,
			RecipientPrivate: b64.EncodeToString(rpriv.Bytes()), RecipientPublic: b64.EncodeToString(rpriv.PublicKey().Bytes()),
			EphemeralPrivate: b64.EncodeToString(eph.Bytes()), EphemeralPublic: b64.EncodeToString(eph.PublicKey().Bytes()),
			Nonce: b64.EncodeToString(nonce), SharedSecret: b64.EncodeToString(shared), Secret: vecSecret, Key: b64.EncodeToString(key),
			Plaintext: string(pt), Envelope: env})
		if i == 0 {
			ct, _ := b64.DecodeString(env.CT)
			ct[0] ^= 1
			out.Invalid = append(out.Invalid, invalidVector{Name: "tampered ciphertext",
				RecipientPrivate: b64.EncodeToString(rpriv.Bytes()), Envelope: Envelope{V: 1, EPK: env.EPK, N: env.N, CT: b64.EncodeToString(ct)}})
			other, _ := ecdh.X25519().NewPrivateKey(fixed("someone else", 32))
			out.Invalid = append(out.Invalid, invalidVector{Name: "sealed to another key",
				RecipientPrivate: b64.EncodeToString(other.Bytes()), Envelope: env})
		}
	}
	return out
}

func TestVectorsFile(t *testing.T) {
	have, got := readVectors(t)
	b, err := json.MarshalIndent(buildVectors(t, exchangeFrom(t, have.Exchange)), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if os.Getenv("UPDATE_VECTORS") != "" {
		if err := os.WriteFile(filepath.Join("..", "..", "native", "spec", "push-vectors.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !bytes.Equal(got, b) {
		t.Fatal("native/spec/push-vectors.json is stale — UPDATE_VECTORS=1 go test ./internal/push -run TestVectorsFile, and review the diff")
	}
}

// TestVectorsOpen checks the file as a device would: every vector opens to
// its plaintext with only the recipient's private key, every invalid one
// fails.
func TestVectorsOpen(t *testing.T) {
	vf, _ := readVectors(t)
	if len(vf.Vectors) < 3 || len(vf.Invalid) < 2 {
		t.Fatalf("vectors file too small: %d / %d", len(vf.Vectors), len(vf.Invalid))
	}
	priv := func(s string) *ecdh.PrivateKey {
		b, err := b64.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		k, err := ecdh.X25519().NewPrivateKey(b)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	for _, v := range vf.Vectors {
		k := priv(v.RecipientPrivate)
		if b64.EncodeToString(k.PublicKey().Bytes()) != v.RecipientPublic {
			t.Fatalf("%s: recipientPublic does not match its private key", v.Name)
		}
		var secrets [][]byte
		if v.Secret != "" {
			if _, err := Open(k, v.Envelope); err == nil {
				t.Fatalf("%s: opened without the secret", v.Name)
			}
			s, _ := b64.DecodeString(v.Secret)
			secrets = [][]byte{fixed("a former secret", 32), s}
		}
		pt, err := Open(k, v.Envelope, secrets...)
		if err != nil || string(pt) != v.Plaintext {
			t.Fatalf("%s: open = %q, %v", v.Name, pt, err)
		}
		var p Payload
		if err := json.Unmarshal(pt, &p); err != nil || p.V != 1 {
			t.Fatalf("%s: plaintext is not a v1 payload: %v", v.Name, err)
		}
	}
	for _, v := range vf.Invalid {
		if _, err := Open(priv(v.RecipientPrivate), v.Envelope); err == nil {
			t.Fatalf("invalid vector %q opened", v.Name)
		}
	}
}

func TestSealRoundTripRandom(t *testing.T) {
	dev, _ := ecdh.X25519().GenerateKey(nil)
	msg := []byte(`{"v":1,"title":"hi"}`)
	secret := fixed("round trip", 32)
	a, err := Seal(dev.PublicKey().Bytes(), nil, msg)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Seal(dev.PublicKey().Bytes(), secret, msg)
	if a.EPK == b.EPK || a.N == b.N || a.CT == b.CT {
		t.Fatal("two seals share randomness")
	}
	for _, e := range []Envelope{a, b} {
		pt, err := Open(dev, e, secret)
		if err != nil || !bytes.Equal(pt, msg) {
			t.Fatalf("round trip: %q %v", pt, err)
		}
	}
	a.V = 2
	if _, err := Open(dev, a); err == nil {
		t.Fatal("opened an unknown version")
	}
}

func TestParsePublicKey(t *testing.T) {
	dev, _ := ecdh.X25519().GenerateKey(nil)
	pub := dev.PublicKey().Bytes()
	for _, s := range []string{b64.EncodeToString(pub), strings.TrimRight(b64.EncodeToString(pub), "=") + "", mustStd(pub)} {
		got, err := ParsePublicKey(s)
		if err != nil || !bytes.Equal(got, pub) {
			t.Fatalf("parse %q: %v", s, err)
		}
	}
	for _, s := range []string{"", "abc", b64.EncodeToString(make([]byte, 32)), b64.EncodeToString(make([]byte, 31))} {
		if _, err := ParsePublicKey(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}

func mustStd(b []byte) string {
	s := b64.EncodeToString(b)
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	for len(s)%4 != 0 {
		s += "="
	}
	return s
}
