package gitsrc

import (
	"errors"
	"strings"
	"testing"
)

// D293 — a fetch whose host answered and whose pack then failed is not a
// host that can't be reached: the sentence says what happened, and leads
// with "couldn't", as the update service's own sentences do, so the item's
// state.fetch.error doesn't name the host twice.
func TestUnreachableSaysATransferThatBrokeOff(t *testing.T) {
	const url = "https://example.com/acme/tiles"
	for _, gitSaid := range []string{
		"fatal: early EOF\nfatal: index-pack failed",
		"remote: fatal: unable to read 3f2a1c9\nremote: aborting due to possible repository corruption on the remote side.\nfatal: early EOF",
		"error: remote did not send all necessary objects",
		"fatal: fetch-pack: invalid index-pack output",
	} {
		err := unreachable(url, errors.New(gitSaid))
		if !errors.Is(err, ErrUnreachable) || !strings.HasPrefix(err.Error(), "couldn't read what "+url+" sent for this version: the transfer broke off, or the repository there is damaged.") {
			t.Errorf("%q: %v", gitSaid, err)
		}
		if strings.Contains(err.Error(), "can't be reached") || strings.Contains(err.Error(), "unable to read 3f2a1c9") {
			t.Errorf("%q: says the host can't be reached, or shows the far end's words: %v", gitSaid, err)
		}
	}
	// a host that never answered stays what it was
	if err := unreachable(url, errors.New("fatal: unable to access 'https://example.com/acme/tiles/': Could not resolve host: example.com")); !strings.Contains(err.Error(), url+" can't be reached.") {
		t.Errorf("a host that doesn't resolve: %v", err)
	}
}
