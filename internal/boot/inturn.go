package boot

// inTurn is f with its calls one after another, for a function that reads a
// state and then applies it: run side by side, a call that read the state
// before a change could apply it after the call the change made, and the old
// state would stand. A port taken away while the watcher rescanned
// could stay open that way, and one just bound could close, until the next
// scan. Every caller returns with a state applied that is
// no older than its call. f must not call it again, and callers hold no lock
// that f takes.
func inTurn(f func()) func() {
	turn := make(chan struct{}, 1) // (a channel, not a mutex: synctest sees a call that waits)
	return func() {
		turn <- struct{}{}
		defer func() { <-turn }()
		f()
	}
}
