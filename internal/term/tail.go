package term

// tail.go — how a session's end reads in xbind's log: its exit status
// (pump, agentPump, diedAtStart). Never what it printed: that is its
// person's (diedAtStart, term.go).

// exitString renders a Wait error compactly ("ok", "exit status 127", …).
func exitString(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}
