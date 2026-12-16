// Package agefile writes the age file format (https://age-encryption.org/v1)
// encrypted to a passphrase — its scrypt recipient — as a stream: what a
// deleted tile's recovery archive is when its download asked for a
// password (D352). A person opens it without xbin, with the age tool
// (`age -d -o tile.tar tile.tar.age`, which asks for the passphrase) or any
// other implementation of the format (rage, the Go and Rust libraries).
//
// Built on golang.org/x/crypto (scrypt, chacha20poly1305, hkdf), which the
// root module already depends on: no new dependency. The format, in short:
//
//	age-encryption.org/v1
//	-> scrypt <salt, base64> <log2 of scrypt's N>
//	<the file key, sealed under scrypt(passphrase), base64>
//	--- <HMAC-SHA-256 of the header up to "---", base64>
//	<16-byte nonce><payload: 64 KiB chunks, ChaCha20-Poly1305, STREAM>
//
// The file key is 16 random bytes; the header's MAC key and the payload key
// are HKDF-SHA-256 of it (info "header"; salt the nonce, info "payload").
// Nothing is buffered past one chunk: memory stays bounded whatever the
// stream's length. The passphrase is never written anywhere.
package agefile

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strconv"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/scrypt"
)

const (
	intro = "age-encryption.org/v1\n"
	// scryptLabel salts the scrypt recipient's key derivation.
	scryptLabel = "age-encryption.org/v1/scrypt"
	// ChunkSize is the payload's plaintext chunk.
	ChunkSize = 64 << 10
	// LogN is the scrypt work factor written (the age tool's own default,
	// which every implementation opens: 2^18, 256 MiB for one derivation).
	LogN = 18
	// Ext is the file extension of an age file.
	Ext = ".age"
)

var b64 = base64.RawStdEncoding

// ErrPassphrase is an empty passphrase.
var ErrPassphrase = errors.New("age: an empty passphrase")

// NewWriter starts an age file on dst encrypted to passphrase (scrypt, work
// factor logN; 0 is LogN) and answers the writer of its plaintext: what is
// written to it is encrypted, a chunk at a time; Close writes the last
// chunk (it must be called, or the file is cut short and no reader opens
// it). It doesn't close dst.
func NewWriter(dst io.Writer, passphrase []byte, logN int) (io.WriteCloser, error) {
	if len(passphrase) == 0 {
		return nil, ErrPassphrase
	}
	if logN == 0 {
		logN = LogN
	}
	fileKey := make([]byte, 16)
	salt := make([]byte, 16)
	nonce := make([]byte, 16)
	for _, b := range [][]byte{fileKey, salt, nonce} {
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
	}
	// the scrypt stanza: the file key sealed under the passphrase's key
	wrapKey, err := scrypt.Key(passphrase, append([]byte(scryptLabel), salt...), 1<<logN, 8, 1, chacha20poly1305.KeySize)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.New(wrapKey)
	clear(wrapKey)
	if err != nil {
		return nil, err
	}
	body := aead.Seal(nil, make([]byte, chacha20poly1305.NonceSize), fileKey, nil)
	var h bytes.Buffer
	h.WriteString(intro)
	h.WriteString("-> scrypt " + b64.EncodeToString(salt) + " " + strconv.Itoa(logN) + "\n")
	writeWrapped(&h, b64.EncodeToString(body))
	h.WriteString("---")
	mac := hmac.New(sha256.New, hkdfKey(fileKey, nil, "header"))
	mac.Write(h.Bytes())
	h.WriteString(" " + b64.EncodeToString(mac.Sum(nil)) + "\n")
	h.Write(nonce)
	if _, err := dst.Write(h.Bytes()); err != nil {
		return nil, err
	}
	payload, err := chacha20poly1305.New(hkdfKey(fileKey, nonce, "payload"))
	clear(fileKey)
	if err != nil {
		return nil, err
	}
	return &writer{dst: dst, aead: payload, buf: make([]byte, 0, ChunkSize)}, nil
}

// writeWrapped writes a stanza body's base64 in lines of 64 columns, the
// last one shorter (an empty one when the body fills its lines exactly).
func writeWrapped(w *bytes.Buffer, s string) {
	for len(s) >= 64 {
		w.WriteString(s[:64] + "\n")
		s = s[64:]
	}
	w.WriteString(s + "\n")
}

func hkdfKey(ikm, salt []byte, info string) []byte {
	k := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte(info)), k); err != nil {
		panic(err) // 32 bytes of HKDF-SHA-256 never fail
	}
	return k
}

// writer is the payload's STREAM: chunks of ChunkSize sealed with a nonce
// of an 11-byte counter and a last-chunk flag. A full chunk is held until
// a byte after it comes, so the last one is flagged even when the stream
// ends on a chunk's edge.
type writer struct {
	dst  io.Writer
	aead interface {
		Seal(dst, nonce, plaintext, ad []byte) []byte
	}
	buf     []byte
	counter uint64
	err     error
	closed  bool
}

func (w *writer) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.closed {
		return 0, errors.New("age: write after close")
	}
	n := 0
	for len(p) > 0 {
		if len(w.buf) == ChunkSize {
			if err := w.flush(false); err != nil {
				return n, err
			}
		}
		k := copy(w.buf[len(w.buf):ChunkSize], p)
		w.buf = w.buf[:len(w.buf)+k]
		p, n = p[k:], n+k
	}
	return n, nil
}

func (w *writer) flush(last bool) error {
	var nonce [chacha20poly1305.NonceSize]byte
	c := w.counter
	for i := 10; i >= 0; i-- {
		nonce[i] = byte(c)
		c >>= 8
	}
	if last {
		nonce[11] = 1
	}
	if _, err := w.dst.Write(w.aead.Seal(nil, nonce[:], w.buf, nil)); err != nil {
		w.err = err
		return err
	}
	w.counter++
	w.buf = w.buf[:0]
	return nil
}

// Close writes the last chunk.
func (w *writer) Close() error {
	if w.err != nil {
		return w.err
	}
	if w.closed {
		return nil
	}
	w.closed = true
	return w.flush(true)
}
