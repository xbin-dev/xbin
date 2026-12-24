// Command llmgate stands between the real-model rigs and the provider:
// however many run side by side, at most so many requests are upstream at
// once, and all of them together spend no more than the owner allowed.
//
//	go build -o /tmp/llmgate ./hack/llmgate
//	/tmp/llmgate -up https://provider.example/v1 -key ~/.cache/xbin-llm/key &
//	XBIN_LLM_GATE=http://127.0.0.1:28080 hack/wsagent-real-run.sh <model> …
//	curl -s 127.0.0.1:28080/gate
//
// The limits, which hold over every client together:
//
//   - -requests 8: requests upstream at once. One counts from the moment it
//     is sent until its answer has ended or was given up. The others wait,
//     the clients in turns; a stream that waits is told so every 15 s.
//   - -kv 1500000: prompt tokens upstream at once, estimated from the
//     requests' bytes and corrected by what the answers say. One request
//     alone always goes.
//   - -budget 20000000: tokens in all, the cached ones counted, kept in
//     -spend (~/.cache/xbin-llm/spend.jsonl), one line a request, so that it
//     holds over the gate's runs. A request that would pass it, with 8000
//     tokens for its answer, is answered 402. A new allowance is a new file.
//
// A 429 or 5xx shuts the gate for as long as the provider says, or for
// 1, 2, 4 … 30 s; then one request goes, and the rest once it is answered.
// A request is sent six times at most. A pause of more than -pause is not
// waited for: whoever asks meanwhile gets the provider's words.
//
// A client's base URL is http://<gate>/c/<its name>/v1, on the wire the
// provider speaks. It needs no key: the gate adds the one in -key, reads
// it from the file alone and writes it nowhere. So the gate listens on
// loopback only.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func logf(f string, a ...any) { fmt.Fprintf(os.Stderr, "llmgate: "+f+"\n", a...) }

func main() {
	home, _ := os.UserHomeDir()
	addr := flag.String("addr", "127.0.0.1:28080", "where it listens: a loopback address")
	up := flag.String("up", "", "the provider's OpenAI-compatible base URL (https://…/v1)")
	key := flag.String("key", "", "the file that holds the provider's key, one line")
	spend := flag.String("spend", filepath.Join(home, ".cache/xbin-llm/spend.jsonl"), "the file that keeps what was spent")
	requests := flag.Int("requests", 8, "requests upstream at once")
	kv := flag.Int64("kv", 1_500_000, "prompt tokens upstream at once, estimated")
	budget := flag.Int64("budget", 20_000_000, "tokens in all, the cached ones counted")
	pause := flag.Duration("pause", 2*time.Minute, "the longest wait a provider may ask for and be waited for")
	flag.Parse()
	if err := run(*addr, *up, *key, *spend, limits{*requests, *kv, *budget, 8000, *pause}); err != nil {
		logf("%v", err)
		os.Exit(1)
	}
}

func run(addr, up, keyFile, spend string, lim limits) error {
	if !strings.HasPrefix(up, "http://") && !strings.HasPrefix(up, "https://") {
		return errors.New("-up must be the provider's base URL")
	}
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		return fmt.Errorf("-key: %w", err)
	}
	key := strings.TrimSpace(string(kb))
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return fmt.Errorf("-key: %s doesn't hold one line", keyFile)
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
		return fmt.Errorf("-addr %s isn't loopback: whoever reaches the gate spends the owner's tokens", addr)
	}
	b, err := openBook(spend)
	if err != nil {
		return err
	}
	defer b.close()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableCompression = true // a compressed stream comes in blocks
	tr.MaxIdleConnsPerHost = lim.Requests
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Requests end with the gate: each writes down what it had used.
	srv := &http.Server{Handler: &proxy{up: up, key: key, gate: newGate(lim, b, rand.Float64), send: tr},
		BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 10 * time.Second}
	logf("http://%s/c/<client>/v1 to %s: %d requests and %d prompt tokens at once, %d of %d tokens spent (%s)",
		l.Addr(), up, lim.Requests, lim.Tokens, b.spent(), lim.Budget, spend)
	end := make(chan error, 1)
	go func() { end <- srv.Serve(l) }()
	select {
	case err := <-end:
		return err
	case <-ctx.Done():
	}
	late, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(late)
}
