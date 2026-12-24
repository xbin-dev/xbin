package main

// book.go — what was spent: a file of one line a request, so that the
// total holds across the gate's runs and says whose it was. No line holds
// anything of a request but its sizes.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// row is one request that reached the provider.
type row struct {
	At        string `json:"at"`
	Client    string `json:"client"`
	Model     string `json:"model"`
	Status    int    `json:"status"`
	Prompt    int64  `json:"prompt"` // the cached ones among them
	Cached    int64  `json:"cached"`
	Output    int64  `json:"output"`
	Estimated bool   `json:"estimated,omitempty"` // it said no usage: cut, cancelled
	Tries     int    `json:"tries"`
	Bytes     int    `json:"bytes"` // the request's
	InFlight  int    `json:"inFlight"`
	WaitMS    int64  `json:"waitMs"`
	FirstMS   int64  `json:"firstMs"`
	MS        int64  `json:"ms"`
}

// tally is what a client's requests come to.
type tally struct {
	Done      int   `json:"done"`
	Prompt    int64 `json:"prompt"`
	Cached    int64 `json:"cached"`
	Output    int64 `json:"output"`
	Spent     int64 `json:"spent"`
	Estimated int   `json:"estimated,omitempty"`
}

func (t *tally) add(r row) {
	t.Done++
	t.Prompt += r.Prompt
	t.Cached += r.Cached
	t.Output += r.Output
	t.Spent += r.Prompt + r.Output
	if r.Estimated {
		t.Estimated++
	}
}

type book struct {
	path string
	f    *os.File

	mu      sync.Mutex
	total   int64
	clients map[string]tally
}

// openBook reads the file's total and keeps the file locked: two gates on
// one file would each let the whole limit through.
func openBook(path string) (*book, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%s is another gate's, which runs: use that one", path)
		}
		return nil, err
	}
	b := &book{path: path, f: f, clients: map[string]tally{}}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			f.Close()
			return nil, fmt.Errorf("%s:%d: %w (what was spent is not known: repair the line or name another -spend file)", path, n, err)
		}
		b.count(r)
	}
	return b, sc.Err()
}

func (b *book) count(r row) {
	t := b.clients[r.Client]
	t.add(r)
	b.clients[r.Client] = t
	b.total += r.Prompt + r.Output
}

// add writes r down. One that can't be written still counts.
func (b *book) add(r row) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.count(r)
	line, _ := json.Marshal(r)
	_, err := b.f.Write(append(line, '\n'))
	return err
}

func (b *book) spent() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.total
}

func (b *book) byClient() map[string]tally {
	b.mu.Lock()
	defer b.mu.Unlock()
	return maps.Clone(b.clients)
}

func (b *book) close() error { return b.f.Close() }
