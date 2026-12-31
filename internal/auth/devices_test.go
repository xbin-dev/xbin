package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The device-login test vector — the app-side contract's self-check
// (native/spec/device-login.md repeats these values verbatim; change both or
// neither). The key is derived deterministically (scalar = vecPriv) so a
// client can also re-derive the public key; the signature is one fixed
// ECDSA signature (randomized — clients verify it, they can't reproduce it).
const (
	vecPriv   = "56972329cd96fbb1c5ed326c9930baa3921e2c7660e0485e439293ce4432cd5f"
	vecPubKey = "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEpVrcD7rXkoAfUgG-zMQbXbm6_8DAlKHGjvB5plisVHw_cypnpN6IdyZpAD3skiCZvuksA6pE7T7Iai4J8zi6Xw"
	vecOrigin = "https://xbin.example.com"
	vecDevice = "dev-00112233445566778899aabb"
	vecNonce  = "q2Yf0GJwq0t5J7m8sK0b3Qn9eW1xZ4vC6uR2pL8yT5A"
	vecMsgSHA = "34a9d6a88b9e1a0e7f4bde58507c25b0ea9a5f2101ceb5c6e7abd2d414f55d2e"
	vecSig    = "MEUCIBivy2f2ukCTylHbrik4FnmCw9rGMMivDcsqDMYb5YjHAiEA1o7xq4pOOITOwO4bUHKXsLICRr2_E2ey7sm8tvcGi54"
)

func TestDeviceLoginVector(t *testing.T) {
	msg := DeviceLoginMessage(vecOrigin, vecDevice, vecNonce)
	if string(msg) != "xbin-device-login-v1\nhttps://xbin.example.com\ndev-00112233445566778899aabb\n"+vecNonce {
		t.Fatalf("message bytes: %q", msg)
	}
	sum := sha256.Sum256(msg)
	if hex.EncodeToString(sum[:]) != vecMsgSHA {
		t.Fatalf("message sha256 = %x", sum)
	}
	// The published public key is the one the scalar derives.
	d, _ := new(big.Int).SetString(vecPriv, 16)
	x, y := elliptic.P256().ScalarBaseMult(d.Bytes())
	der, err := x509.MarshalPKIXPublicKey(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y})
	if err != nil || base64.RawURLEncoding.EncodeToString(der) != vecPubKey {
		t.Fatalf("public key does not match the scalar: %v", err)
	}
	if !VerifyDeviceSignature(vecPubKey, vecOrigin, vecDevice, vecNonce, vecSig) {
		t.Fatal("the vector signature must verify")
	}
	// Padding is tolerated on input; everything else is exact.
	if !VerifyDeviceSignature(vecPubKey+"=", vecOrigin, vecDevice, vecNonce, vecSig+"=") {
		t.Fatal("padded base64url must still decode")
	}
	for name, c := range map[string][4]string{
		"wrong origin":      {"https://evil.example.com", vecDevice, vecNonce, vecSig},
		"origin with slash": {vecOrigin + "/", vecDevice, vecNonce, vecSig},
		"wrong device":      {vecOrigin, "dev-ffffffffffffffffffffffff", vecNonce, vecSig},
		"wrong nonce":       {vecOrigin, vecDevice, vecNonce[:len(vecNonce)-1] + "B", vecSig},
		"garbage signature": {vecOrigin, vecDevice, vecNonce, "AAAA"},
		"empty signature":   {vecOrigin, vecDevice, vecNonce, ""},
	} {
		if VerifyDeviceSignature(vecPubKey, c[0], c[1], c[2], c[3]) {
			t.Errorf("%s: verified", name)
		}
	}
	// A raw r||s (IEEE P1363, WebCrypto's form) signature is refused: DER only.
	priv := &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, D: d}
	r, s, _ := ecdsa.Sign(rand.Reader, priv, sum[:])
	raw := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	if VerifyDeviceSignature(vecPubKey, vecOrigin, vecDevice, vecNonce, base64.RawURLEncoding.EncodeToString(raw)) {
		t.Fatal("a raw r||s signature must not verify")
	}
}

// The second key's part of the same vector, in the app's copy of it alone
// (its signature is 4,412 characters): a deterministic signature, which any
// implementation verifies and Go makes again from the seed.
func TestDeviceLoginSecondKeyVector(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "native", "ios", "Packages", "XbinCore", "Tests", "XbinCoreTests", "Resources", "device-login-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Origin, DeviceID, Nonce, Message string
		MLDSA65                          struct{ SeedHex, PublicKey, Signature, Digest, ProofMessage, Proof string }
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	seed, _ := hex.DecodeString(v.MLDSA65.SeedHex)
	k, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seed)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := k.SignDeterministic(DeviceLoginMessage(v.Origin, v.DeviceID, v.Nonce), nil)
	if err != nil {
		t.Fatal(err)
	}
	second := SecondKey{PublicKey: base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), Signature: base64.RawURLEncoding.EncodeToString(sig), Proof: v.MLDSA65.Proof}
	digest, err := second.Verify(vecPubKey, vecOrigin, vecDevice, vecNonce)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(SecondKeyMessage(vecOrigin, vecDevice, vecNonce, digest)); got != v.MLDSA65.ProofMessage || got != v.Message+"\nxbin-device-second-key-v1\n"+v.MLDSA65.Digest {
		t.Fatalf("the message the P-256 key signs for the second key: %q", got)
	}
	if v.MLDSA65.PublicKey != second.PublicKey || v.MLDSA65.Signature != second.Signature || v.MLDSA65.Digest != digest {
		b, _ := json.MarshalIndent(map[string]string{"seedHex": v.MLDSA65.SeedHex, "publicKey": second.PublicKey, "signature": second.Signature, "digest": digest}, "  ", "  ")
		t.Fatalf("the vector's mldsa65 should be %s", b)
	}
	for name, c := range map[string][3]string{
		"origin": {vecOrigin + "/", vecDevice, vecNonce},
		"device": {vecOrigin, "dev-ffffffffffffffffffffffff", vecNonce},
		"nonce":  {vecOrigin, vecDevice, vecNonce[:len(vecNonce)-1] + "B"},
	} {
		if _, err := second.Verify(vecPubKey, c[0], c[1], c[2]); err == nil {
			t.Errorf("another %s: verified", name)
		}
	}
	for name, k := range map[string]SecondKey{
		"no key": {Signature: second.Signature, Proof: second.Proof}, "no signature": {PublicKey: second.PublicKey, Proof: second.Proof},
		"a P-256 key":       {PublicKey: vecPubKey, Signature: vecSig, Proof: second.Proof},
		"a P-256 signature": {PublicKey: second.PublicKey, Signature: vecSig, Proof: second.Proof},
	} {
		if _, err := k.Verify(vecPubKey, vecOrigin, vecDevice, vecNonce); err == nil {
			t.Errorf("%s: verified", name)
		}
	}
	// The first key's word: without it, or with the login's own signature in
	// its place, or under another P-256 key, the second key isn't the device's.
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&other.PublicKey)
	for name, c := range map[string]struct{ first, proof string }{
		"no proof":                  {vecPubKey, ""},
		"the login's signature":     {vecPubKey, vecSig},
		"another device's P-256":    {base64.RawURLEncoding.EncodeToString(der), second.Proof},
		"a proof that isn't base64": {vecPubKey, "!"},
	} {
		k := second
		k.Proof = c.proof
		if _, err := k.Verify(c.first, vecOrigin, vecDevice, vecNonce); !errors.Is(err, ErrSecondKeyUnvouched) {
			t.Errorf("%s: %v, want ErrSecondKeyUnvouched", name, err)
		}
	}
	// …and the proof is no login: the P-256 key's word for a second key
	// never lets anybody in.
	if VerifyDeviceSignature(vecPubKey, vecOrigin, vecDevice, vecNonce, second.Proof) {
		t.Error("the proof verified as a login's signature")
	}
}

func TestParseDeviceKey(t *testing.T) {
	if _, canon, err := ParseDeviceKey(vecPubKey); err != nil || canon != vecPubKey {
		t.Fatalf("P-256: %v %q", err, canon)
	}
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&p384.PublicKey)
	if _, _, err := ParseDeviceKey(base64.RawURLEncoding.EncodeToString(der)); err == nil {
		t.Fatal("P-384 accepted")
	}
	rk, _ := rsa.GenerateKey(rand.Reader, 1024)
	der, _ = x509.MarshalPKIXPublicKey(&rk.PublicKey)
	if _, _, err := ParseDeviceKey(base64.RawURLEncoding.EncodeToString(der)); err == nil {
		t.Fatal("RSA accepted")
	}
	for _, bad := range []string{"", "!!", "AAAA"} {
		if _, _, err := ParseDeviceKey(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestNormalizeOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"https://xbin.example.com":        "https://xbin.example.com",
		"HTTPS://XBin.Example.com/":       "https://xbin.example.com",
		"https://xbin.example.com:443/x":  "https://xbin.example.com",
		"http://box.lan:80":               "http://box.lan",
		"http://127.0.0.1:8697":           "http://127.0.0.1:8697",
		"https://[2001:DB8::1]:8443/path": "https://[2001:db8::1]:8443",
	} {
		if got, err := NormalizeOrigin(in); err != nil || got != want {
			t.Errorf("%q → %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://x", "xbin.example.com", "https://u:p@x.example"} {
		if got, err := NormalizeOrigin(bad); err == nil {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestEnrollCodeSingleUse(t *testing.T) {
	a, _ := Load(t.TempDir(), false)
	code, exp, err := a.MintEnrollCode("alice", "https://x.example")
	if err != nil || len(code) != 26 || time.Until(exp) > EnrollCodeTTL || time.Until(exp) < EnrollCodeTTL-time.Minute {
		t.Fatalf("mint: %q %v %v", code, exp, err)
	}
	// Typed forms normalise: any case, dashes and spaces.
	typed := code[:4] + "-" + code[4:10] + " " + code[10:]
	uid, origin, ok := a.RedeemEnrollCode(typed)
	if !ok || uid != "alice" || origin != "https://x.example" {
		t.Fatalf("redeem: %q %q %v", uid, origin, ok)
	}
	if _, _, ok := a.RedeemEnrollCode(code); ok {
		t.Fatal("code redeemed twice")
	}
	if _, _, ok := a.RedeemEnrollCode("NOPE"); ok {
		t.Fatal("bogus code")
	}
	// Expired codes refuse.
	code, _, _ = a.MintEnrollCode("alice", "https://x.example")
	a.mu.Lock()
	for _, c := range a.dev.codes {
		c.expires = time.Now().Add(-time.Second)
	}
	a.mu.Unlock()
	if _, _, ok := a.RedeemEnrollCode(code); ok {
		t.Fatal("expired code redeemed")
	}
}

func TestDeviceChallenges(t *testing.T) {
	a, _ := Load(t.TempDir(), false)
	n1, exp, err := a.NewDeviceChallenge("dev-a")
	if err != nil || len(n1) != 43 || time.Until(exp) > ChallengeTTL {
		t.Fatalf("challenge: %q %v %v", n1, exp, err)
	}
	if a.ConsumeDeviceChallenge("dev-b", n1) {
		t.Fatal("nonce accepted for another device")
	}
	if a.ConsumeDeviceChallenge("dev-a", n1) {
		t.Fatal("a nonce tried for the wrong device must be spent")
	}
	n2, _, _ := a.NewDeviceChallenge("dev-a")
	if !a.ConsumeDeviceChallenge("dev-a", n2) {
		t.Fatal("fresh nonce refused")
	}
	if a.ConsumeDeviceChallenge("dev-a", n2) {
		t.Fatal("nonce replayed")
	}
	n3, _, _ := a.NewDeviceChallenge("dev-a")
	a.mu.Lock()
	a.dev.challenges[n3].expires = time.Now().Add(-time.Second)
	a.mu.Unlock()
	if a.ConsumeDeviceChallenge("dev-a", n3) {
		t.Fatal("expired nonce accepted")
	}
	// A device holds at most maxChallengesPerDevice: the oldest goes first.
	var first string
	for i := 0; i < maxChallengesPerDevice+3; i++ {
		n, _, _ := a.NewDeviceChallenge("dev-c")
		if i == 0 {
			first = n
		}
		time.Sleep(time.Millisecond)
	}
	a.mu.Lock()
	cnt := 0
	for _, c := range a.dev.challenges {
		if c.deviceID == "dev-c" {
			cnt++
		}
	}
	a.mu.Unlock()
	if cnt != maxChallengesPerDevice || a.ConsumeDeviceChallenge("dev-c", first) {
		t.Fatalf("per-device cap: %d outstanding", cnt)
	}
}

func TestAppTicketPKCE(t *testing.T) {
	a, _ := Load(t.TempDir(), false)
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk" // RFC 7636 appendix B
	challenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if !ValidPKCEChallenge(challenge) || ValidPKCEChallenge("short") || ValidPKCEChallenge(verifier+"x") {
		t.Fatal("challenge validation")
	}
	if _, err := a.MintAppTicket("alice", "nope"); err == nil {
		t.Fatal("bad challenge minted a ticket")
	}
	tk, err := a.MintAppTicket("alice", challenge)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.RedeemAppTicket(tk, "wrong-verifier"); ok {
		t.Fatal("wrong verifier redeemed")
	}
	if _, ok := a.RedeemAppTicket(tk, verifier); ok {
		t.Fatal("a ticket survives a failed redemption")
	}
	tk, _ = a.MintAppTicket("alice", challenge)
	if uid, ok := a.RedeemAppTicket(tk, verifier); !ok || uid != "alice" {
		t.Fatalf("redeem: %q %v", uid, ok)
	}
	if _, ok := a.RedeemAppTicket(tk, verifier); ok {
		t.Fatal("ticket redeemed twice")
	}
}
