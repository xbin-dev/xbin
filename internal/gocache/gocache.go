// Package gocache is what the go command of a tile's build asks in place of
// its own build cache: the program that GOCACHEPROG names (Go 1.24 and
// later), run as `bx __go-cache` beside the go command in the build's
// sandbox. It answers from the server's shared caches, which hold Go's own
// library and SQLite's packages compiled once and which nothing in a build
// can write (internal/runner, sharedcache.go), then from the tile's own. What
// the build compiles goes into the tile's own cache alone.
//
// Both kinds have the layout the go command gives its cache
// (cmd/go/internal/cache), so a cache a tile has from before is used on, and
// a go command that runs without this program finds the tile's as it left it:
//
//	aa/<action>-a   the output that an action made, its size and when
//	aa/<output>-d   that output
//
// An action is the hash of everything that went into a step of the build, an
// output the hash of what came out of it. A file that isn't what its name
// says counts as missing, and the go command makes it anew.
package gocache

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What wasn't used for five days is dropped from the tile's own cache, looked
// at once a day, and a use is noted on a file at most once an hour: the go
// command's own rule, which it leaves to this program when it runs one.
const (
	usedEvery = time.Hour
	trimEvery = 24 * time.Hour
	trimAfter = 5*24*time.Hour + usedEvery // the note can be an hour old
)

// atOnce is how many requests are answered side by side: each is a few file
// operations, which take a moment each on a network file system.
const atOnce = 32

// request and response are the go command's cache protocol
// (cmd/go/internal/cacheprog): one JSON object a line. The body of a put
// follows its request, a JSON string in base64 on a line of its own.
type request struct {
	ID       int64
	Command  string
	ActionID []byte
	OutputID []byte
	BodySize int64
}

type response struct {
	ID            int64
	Err           string     `json:",omitempty"`
	KnownCommands []string   `json:",omitempty"`
	Miss          bool       `json:",omitempty"`
	OutputID      []byte     `json:",omitempty"`
	Size          int64      `json:",omitempty"`
	Time          *time.Time `json:",omitempty"`
	DiskPath      string     `json:",omitempty"`
}

// Counts is how the requests of one go command were answered.
type Counts struct {
	Shared int // from a shared cache
	Own    int // from the tile's own
	Miss   int // not there: the go command does the work
	Put    int // what it then handed over
}

// Caches are what a build has.
type Caches struct {
	Own    string   // the tile's, which is written
	Shared []string // the server's, which are only read: asked first
	// Keep has what the tile's own cache holds count as used when a shared one
	// answers in its place: a tile that was built before there were any finds
	// it all there when it goes back to an xbind without them.
	Keep bool
}

// Serve answers one go command, whose requests come on in and whose answers
// go to out, until it closes the cache or ends.
func Serve(in io.Reader, out io.Writer, c Caches) (Counts, error) {
	s := &server{own: dir(c.Own), keep: c.Keep, out: json.NewEncoder(out), now: time.Now}
	for _, d := range c.Shared {
		s.shared = append(s.shared, dir(d))
	}
	err := s.serve(bufio.NewReaderSize(in, 1<<16))
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n, err
}

type server struct {
	shared []dir
	own    dir
	keep   bool
	now    func() time.Time

	mu  sync.Mutex // one answer at a time, and the counts
	out *json.Encoder
	n   Counts
}

func (s *server) say(r response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.out.Encode(r) // (a go command that is gone reads nothing: its end is the next read's)
}

func (s *server) count(n *int) {
	s.mu.Lock()
	*n++
	s.mu.Unlock()
}

func (s *server) serve(in *bufio.Reader) error {
	s.say(response{KnownCommands: []string{"get", "put", "close"}})
	turns := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		line, err := in.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) == 0 {
			if errors.Is(err, io.EOF) {
				return nil // the go command ended without a word
			}
			if err != nil {
				return err
			}
			continue
		}
		var q request
		if err := json.Unmarshal(line, &q); err != nil {
			return fmt.Errorf("a request that is none: %w", err)
		}
		var body []byte
		if q.Command == "put" {
			if body, err = readBody(in, q.BodySize); err != nil {
				return fmt.Errorf("the body of request %d: %w", q.ID, err)
			}
		}
		if q.Command == "close" {
			wg.Wait()
			s.own.trim(s.now())
			s.say(response{ID: q.ID})
			return nil
		}
		turns <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-turns; wg.Done() }()
			r := s.answer(q, body)
			r.ID = q.ID
			s.say(r)
		}()
	}
}

// readBody reads the body of a put: n bytes, as a JSON string in base64.
func readBody(in *bufio.Reader, n int64) ([]byte, error) {
	if n <= 0 {
		return nil, nil // none was sent
	}
	for {
		c, err := in.ReadByte()
		if err != nil {
			return nil, err
		}
		if c == '"' {
			break
		}
		if c != '\n' && c != '\r' && c != ' ' && c != '\t' {
			return nil, fmt.Errorf("%q where its string begins", c)
		}
	}
	text := io.LimitReader(in, (n+2)/3*4)
	body := make([]byte, n)
	if _, err := io.ReadFull(base64.NewDecoder(base64.StdEncoding, text), body); err != nil {
		return nil, err
	}
	if _, err := io.Copy(io.Discard, text); err != nil {
		return nil, err
	}
	if c, err := in.ReadByte(); err != nil || c != '"' {
		return nil, fmt.Errorf("%q where its string ends (%v)", c, err)
	}
	return body, nil
}

func (s *server) answer(q request, body []byte) response {
	if len(q.ActionID) != sha256.Size {
		return response{Err: fmt.Sprintf("an action of %d bytes", len(q.ActionID))}
	}
	switch q.Command {
	case "get":
		for _, d := range s.shared {
			if e, ok := d.get(q.ActionID); ok {
				s.count(&s.n.Shared)
				if s.keep {
					s.own.used([]string{s.own.name(q.ActionID, "a"), s.own.name(e.output, "d")}, s.now())
				}
				return e.response()
			}
		}
		if e, ok := s.own.get(q.ActionID); ok {
			s.count(&s.n.Own)
			s.own.used(e.files[:], s.now())
			return e.response()
		}
		s.count(&s.n.Miss)
		return response{Miss: true}
	case "put":
		s.count(&s.n.Put)
		p, err := s.own.put(q.ActionID, q.OutputID, body, s.now())
		if err != nil {
			return response{Err: err.Error()}
		}
		return response{DiskPath: p}
	}
	return response{Err: "no such command: " + q.Command}
}

// dir is one cache.
type dir string

// name is the file of kind "a" or "d" that id has in the cache.
func (d dir) name(id []byte, kind string) string {
	h := hex.EncodeToString(id)
	return filepath.Join(string(d), h[:2], h+"-"+kind)
}

// entry is what a cache holds for an action.
type entry struct {
	output []byte
	size   int64
	at     time.Time
	files  [2]string // the action's file and the output's
}

func (e entry) response() response {
	return response{OutputID: e.output, Size: e.size, Time: &e.at, DiskPath: e.files[1]}
}

// entryLine is an action's file, as the go command writes it, and entrySize
// how long that is.
func entryLine(action, output []byte, size int64, at time.Time) []byte {
	return fmt.Appendf(nil, "v1 %x %x %20d %20d\n", action, output, size, at.UnixNano())
}

const entrySize = len("v1 ") + 2*(2*sha256.Size+1) + 2*(20+1)

// get is what the cache holds for action; ok says that it is all there. The
// output's content is not hashed again, nor does the go command do so with its
// own cache: a file that was cut short has another size.
func (d dir) get(action []byte) (e entry, ok bool) {
	e.files[0] = d.name(action, "a")
	f, err := os.Open(e.files[0])
	if err != nil {
		return e, false
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(entrySize)+1))
	f.Close()
	w := strings.Fields(string(b))
	if err != nil || len(b) != entrySize || len(w) != 5 || w[0] != "v1" || w[1] != hex.EncodeToString(action) {
		return e, false
	}
	output, err1 := hex.DecodeString(w[2])
	size, err2 := strconv.ParseInt(w[3], 10, 64)
	at, err3 := strconv.ParseInt(w[4], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || len(output) != sha256.Size {
		return e, false
	}
	e.output, e.size, e.at, e.files[1] = output, size, time.Unix(0, at), d.name(output, "d")
	fi, err := os.Stat(e.files[1])
	return e, err == nil && fi.Mode().IsRegular() && fi.Size() == size
}

// used notes on files that they were used now.
func (d dir) used(files []string, now time.Time) {
	for _, p := range files {
		if fi, err := os.Stat(p); err == nil && now.Sub(fi.ModTime()) >= usedEvery {
			_ = os.Chtimes(p, now, now)
		}
	}
}

// put stores body, whose hash output is, as what action made, and answers the
// file that holds it.
func (d dir) put(action, output, body []byte, now time.Time) (string, error) {
	if sum := sha256.Sum256(body); !bytes.Equal(sum[:], output) {
		return "", errors.New("the output is not what its hash says")
	}
	p := d.name(output, "d")
	if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, body) {
		if err := replace(p, body); err != nil {
			return "", err
		}
	} else {
		d.used([]string{p}, now)
	}
	return p, replace(d.name(action, "a"), entryLine(action, output, int64(len(body)), now))
}

// replace makes p hold b, for whoever opens it from now on.
func replace(p string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), newPrefix)
	if errors.Is(err, os.ErrNotExist) { // the go command makes them all as it starts
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		f, err = os.CreateTemp(filepath.Dir(p), newPrefix)
	}
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// newPrefix begins the name of a file that is being written.
const newPrefix = "new-"

// trim drops what wasn't used for trimAfter, when the cache wasn't looked
// through for trimEvery. trim.txt says when it was, to the go command too.
func (d dir) trim(now time.Time) {
	stamp := filepath.Join(string(d), "trim.txt")
	if b, err := os.ReadFile(stamp); err == nil {
		if t, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
			if since := now.Sub(time.Unix(t, 0)); since < trimEvery && since > -usedEvery {
				return
			}
		}
	}
	// first, so that others that end now leave it to this one
	if err := replace(stamp, strconv.AppendInt(nil, now.Unix(), 10)); err != nil {
		return
	}
	for i := range 256 {
		sub := filepath.Join(string(d), fmt.Sprintf("%02x", i))
		ents, _ := os.ReadDir(sub)
		for _, e := range ents {
			name := e.Name()
			if !strings.HasSuffix(name, "-a") && !strings.HasSuffix(name, "-d") && !strings.HasPrefix(name, newPrefix) {
				continue
			}
			if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > trimAfter {
				_ = os.RemoveAll(filepath.Join(sub, name)) // (an output that is a program is a directory)
			}
		}
	}
}
