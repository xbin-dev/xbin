package proxy

import (
	"net"
	"path/filepath"
	"testing"
)

// endedGen is a generation whose process has ended by itself (a crash): not
// retired, its socket's name still on disk.
type endedGen struct {
	fakeGen
	ended bool
}

func (g endedGen) Ended() bool { return g.ended }

// covers F5 (review of the sweep fixes) — the janitor drops the transport of
// a generation whose process has ended, retired or not, even with its
// socket's name still there (a crashed backend's): a transport per
// generation holds that generation, and nothing else would ever free it.
// A live one's transport stays.
func TestSweepDropsEndedGenerations(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "g1.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close() // the crash: the name stays, nobody listens
	px := &Proxy{}
	crashed, live := endedGen{fakeGen{sock: sock}, true}, endedGen{fakeGen{sock: sock + "x"}, false}
	px.transportFor(crashed)
	px.transportFor(live)
	// the live one's socket exists too
	ln2, err := net.Listen("unix", sock+"x")
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	px.sweepTransports()
	px.trMu.Lock()
	_, kept := px.transports[crashed]
	_, liveKept := px.transports[live]
	px.trMu.Unlock()
	if kept {
		t.Error("the transport of a generation whose process ended stays")
	}
	if !liveKept {
		t.Error("a live generation's transport was dropped")
	}
}
