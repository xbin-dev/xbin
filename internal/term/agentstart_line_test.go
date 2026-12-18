package term

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestStderrEndlessLineIsLoggedInPieces: a session's process that writes
// to stderr without ever ending a line does not grow xbind's memory with
// it — the reader logs it in pieces of at most stderrLineMax, losing none.
func TestStderrEndlessLineIsLoggedInPieces(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	x := newAgentExit(r)
	var got []string
	done := make(chan struct{})
	go func() {
		x.readStderr(func(s string) { got = append(got, s) })
		close(done)
	}()
	big := bytes.Repeat([]byte("a"), 3*stderrLineMax+7)
	if _, err := w.Write(append(big, []byte("\nlast")...)); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	<-done
	<-x.drained
	if len(got) != 5 || got[4] != "last" {
		t.Fatalf("%d pieces, want four of the long line and the last line", len(got))
	}
	for i, s := range got[:3] {
		if len(s) != stderrLineMax {
			t.Errorf("piece %d is %d bytes, want %d", i, len(s), stderrLineMax)
		}
	}
	if joined := strings.Join(got[:4], ""); joined != string(big) {
		t.Errorf("the pieces are %d bytes together, want the %d written", len(joined), len(big))
	}
}
