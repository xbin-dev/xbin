package agefile

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/pty"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/scrypt"
)

// open is a reader of the format, written from the spec for the tests
// (the age tool is the other reader: TestAgeToolOpensIt).
func open(t *testing.T, file []byte, pass string) ([]byte, error) {
	t.Helper()
	br := bufio.NewReader(bytes.NewReader(file))
	var hdr bytes.Buffer
	line := func() string {
		s, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("header: %v", err)
		}
		hdr.WriteString(s)
		return strings.TrimSuffix(s, "\n")
	}
	if line() != "age-encryption.org/v1" {
		return nil, errors.New("not age")
	}
	st := strings.Fields(line())
	if len(st) != 4 || st[0] != "->" || st[1] != "scrypt" {
		return nil, errors.New("no scrypt stanza")
	}
	salt, err := b64.DecodeString(st[2])
	if err != nil {
		return nil, err
	}
	logN, _ := strconv.Atoi(st[3])
	var body string
	for {
		l := line()
		body += l
		if len(l) < 64 {
			break
		}
	}
	sealed, err := b64.DecodeString(body)
	if err != nil {
		return nil, err
	}
	macLine, err := br.ReadString('\n')
	if err != nil || !strings.HasPrefix(macLine, "--- ") {
		return nil, errors.New("no mac line")
	}
	hdr.WriteString("---")
	k, _ := scrypt.Key([]byte(pass), append([]byte(scryptLabel), salt...), 1<<logN, 8, 1, 32)
	a, _ := chacha20poly1305.New(k)
	fileKey, err := a.Open(nil, make([]byte, 12), sealed, nil)
	if err != nil {
		return nil, errors.New("wrong passphrase")
	}
	mac := hmac.New(sha256.New, hkdfKey(fileKey, nil, "header"))
	mac.Write(hdr.Bytes())
	want, _ := b64.DecodeString(strings.TrimSpace(strings.TrimPrefix(macLine, "--- ")))
	if !hmac.Equal(mac.Sum(nil), want) {
		return nil, errors.New("header mac")
	}
	nonce := make([]byte, 16)
	if _, err := io.ReadFull(br, nonce); err != nil {
		return nil, err
	}
	p, _ := chacha20poly1305.New(hkdfKey(fileKey, nonce, "payload"))
	rest, _ := io.ReadAll(br)
	var out []byte
	for i := uint64(0); ; i++ {
		n := min(len(rest), ChunkSize+16)
		last := n == len(rest)
		var cn [12]byte
		c := i
		for j := 10; j >= 0; j-- {
			cn[j] = byte(c)
			c >>= 8
		}
		if last {
			cn[11] = 1
		}
		pt, err := p.Open(nil, cn[:], rest[:n], nil)
		if err != nil {
			return nil, errors.New("payload chunk " + strconv.Itoa(int(i)))
		}
		out = append(out, pt...)
		rest = rest[n:]
		if last {
			return out, nil
		}
	}
}

// covers D352 — the recovery archive's password: what is written opens with
// the passphrase byte for byte, at every length around a chunk's edge (the
// last chunk is flagged even on the edge), and not with another.
func TestRoundTrip(t *testing.T) {
	for _, n := range []int{0, 1, ChunkSize - 1, ChunkSize, ChunkSize + 1, 3 * ChunkSize, 3*ChunkSize + 7} {
		plain := make([]byte, n)
		_, _ = rand.Read(plain)
		var buf bytes.Buffer
		w, err := NewWriter(&buf, []byte("correct horse"), 10)
		if err != nil {
			t.Fatal(err)
		}
		// odd write sizes, across chunk edges
		for p := plain; len(p) > 0; {
			k := min(len(p), 7777)
			if _, err := w.Write(p[:k]); err != nil {
				t.Fatal(err)
			}
			p = p[k:]
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		got, err := open(t, buf.Bytes(), "correct horse")
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d bytes: %v (%d back)", n, err, len(got))
		}
		r, err := NewReader(bytes.NewReader(buf.Bytes()), []byte("correct horse"))
		if err != nil {
			t.Fatalf("%d bytes: NewReader: %v", n, err)
		}
		if back, err := io.ReadAll(r); err != nil || !bytes.Equal(back, plain) {
			t.Fatalf("%d bytes: NewReader read %d (%v)", n, len(back), err)
		}
		if n > 0 { // cut short: an error, never a shorter plaintext
			r, _ := NewReader(bytes.NewReader(buf.Bytes()[:buf.Len()-1]), []byte("correct horse"))
			if _, err := io.ReadAll(r); err == nil {
				t.Fatalf("%d bytes: a file cut short read whole", n)
			}
		}
		if _, err := NewReader(bytes.NewReader(buf.Bytes()), []byte("wrong horse")); err == nil {
			t.Fatalf("%d bytes: NewReader opened with another passphrase", n)
		}
		if _, err := open(t, buf.Bytes(), "wrong horse"); err == nil {
			t.Fatalf("%d bytes: opened with another passphrase", n)
		}
		if bytes.Contains(buf.Bytes(), []byte("correct horse")) {
			t.Fatal("the passphrase is in the file")
		}
	}
	if _, err := NewWriter(io.Discard, nil, 10); err == nil {
		t.Fatal("an empty passphrase was taken")
	}
}

// covers D352 — the format is age's: the age tool (where it is installed)
// opens a file written here with the passphrase it asks for on its
// terminal, byte for byte — the command the archive's words give.
func TestAgeToolOpensIt(t *testing.T) {
	bin, err := exec.LookPath("age")
	if err != nil {
		t.Skip("no age tool on this machine")
	}
	dir := t.TempDir()
	plain := make([]byte, 2*ChunkSize+123)
	_, _ = rand.Read(plain)
	var buf bytes.Buffer
	w, err := NewWriter(&buf, []byte("Tr0ub4dor&3 generated"), 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(plain)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	in, out := filepath.Join(dir, "x.tar.age"), filepath.Join(dir, "x.tar")
	if err := os.WriteFile(in, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-d", "-o", out, in)
	f, err := pty.Start(cmd) // age reads a passphrase from its terminal only
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	defer f.Close()
	go func() { _, _ = io.Copy(io.Discard, f) }()
	deadline := time.Now().Add(30 * time.Second)
	sent := false
	for !sent && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond) // the prompt comes once age has read the header
		_, err = f.Write([]byte("Tr0ub4dor&3 generated\n"))
		sent = err == nil
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("age -d: %v", err)
		}
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("age -d didn't finish")
	}
	got, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("age opened %d bytes (%v), want %d", len(got), err, len(plain))
	}
}
