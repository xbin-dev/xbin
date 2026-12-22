package ingress

import (
	"net"
	"os"
)

func (s *Streams) listenerFile(sp StreamSpec) (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ls[sp.key()].ln.(*net.TCPListener).File()
}
