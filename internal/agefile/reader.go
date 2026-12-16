package agefile

import (
	"bufio"
	"bytes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"io"
	"strconv"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/scrypt"
)

// MaxLogN bounds the work factor a reader accepts (as the age tool does).
const MaxLogN = 22

// ErrOpen is a file that doesn't open with the passphrase given, or isn't
// an age file encrypted to one.
var ErrOpen = errors.New("age: not an age file encrypted to this passphrase")

// NewReader opens an age file encrypted to passphrase (one scrypt
// recipient) and answers its plaintext, a chunk at a time: what this
// package writes, and what the age tool writes with -p. A chunk that
// doesn't authenticate, or a stream cut short, is an error, never data.
func NewReader(src io.Reader, passphrase []byte) (io.Reader, error) {
	br := bufio.NewReader(src)
	var hdr bytes.Buffer
	line := func() (string, error) {
		s, err := br.ReadString('\n')
		if err != nil {
			return "", ErrOpen
		}
		hdr.WriteString(s)
		return strings.TrimSuffix(s, "\n"), nil
	}
	if l, err := line(); err != nil || l+"\n" != intro {
		return nil, ErrOpen
	}
	l, err := line()
	st := strings.Fields(l)
	if err != nil || len(st) != 4 || st[0] != "->" || st[1] != "scrypt" {
		return nil, ErrOpen
	}
	salt, err := b64.DecodeString(st[2])
	logN, nerr := strconv.Atoi(st[3])
	if err != nil || nerr != nil || len(salt) != 16 || logN < 1 || logN > MaxLogN {
		return nil, ErrOpen
	}
	var body string
	for {
		l, err := line()
		if err != nil {
			return nil, err
		}
		body += l
		if len(l) < 64 {
			break
		}
	}
	sealed, err := b64.DecodeString(body)
	if err != nil {
		return nil, ErrOpen
	}
	macLine, err := br.ReadString('\n')
	if err != nil || !strings.HasPrefix(macLine, "--- ") {
		return nil, ErrOpen
	}
	hdr.WriteString("---")
	k, err := scrypt.Key(passphrase, append([]byte(scryptLabel), salt...), 1<<logN, 8, 1, chacha20poly1305.KeySize)
	if err != nil {
		return nil, ErrOpen
	}
	a, _ := chacha20poly1305.New(k)
	clear(k)
	fileKey, err := a.Open(nil, make([]byte, chacha20poly1305.NonceSize), sealed, nil)
	if err != nil {
		return nil, ErrOpen
	}
	mac := hmac.New(sha256.New, hkdfKey(fileKey, nil, "header"))
	mac.Write(hdr.Bytes())
	want, err := b64.DecodeString(strings.TrimSuffix(strings.TrimPrefix(macLine, "--- "), "\n"))
	if err != nil || !hmac.Equal(mac.Sum(nil), want) {
		return nil, ErrOpen
	}
	nonce := make([]byte, 16)
	if _, err := io.ReadFull(br, nonce); err != nil {
		return nil, ErrOpen
	}
	p, _ := chacha20poly1305.New(hkdfKey(fileKey, nonce, "payload"))
	clear(fileKey)
	return &reader{src: br, aead: p, in: make([]byte, ChunkSize+chacha20poly1305.Overhead+1)}, nil
}

// reader is the payload's STREAM, read a chunk ahead so the last one is
// known by what follows it.
type reader struct {
	src     io.Reader
	aead    cipher.AEAD
	in      []byte // a chunk and one byte past it
	have    int
	out     []byte
	counter uint64
	done    bool
	err     error
}

func (r *reader) Read(p []byte) (int, error) {
	for len(r.out) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		if r.done {
			return 0, io.EOF
		}
		r.err = r.next()
	}
	n := copy(p, r.out)
	r.out = r.out[n:]
	return n, nil
}

func (r *reader) next() error {
	n, err := io.ReadFull(r.src, r.in[r.have:])
	r.have += n
	last := false
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		last = true
	case err != nil:
		return err
	}
	size := min(r.have, ChunkSize+chacha20poly1305.Overhead)
	if last {
		size = r.have
	}
	var nonce [chacha20poly1305.NonceSize]byte
	c := r.counter
	for i := 10; i >= 0; i-- {
		nonce[i] = byte(c)
		c >>= 8
	}
	if last {
		nonce[11] = 1
	}
	pt, oerr := r.aead.Open(nil, nonce[:], r.in[:size], nil)
	if oerr != nil {
		return errors.New("age: a chunk doesn't authenticate (cut short, or changed)")
	}
	r.counter++
	r.out = pt
	r.have = copy(r.in, r.in[size:r.have])
	r.done = last
	return nil
}
