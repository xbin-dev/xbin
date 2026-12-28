package broker

// severaltiles.go — what the picker of a session on several tiles
// (internal/term several.go) asks the broker.

// Calls reports whether tile from may call tile to: a grant of its, a slot
// of its bound to it, or a `uses` within their scope — what is decided now,
// not whether it ever does.
func (b *Broker) Calls(from, to string) bool {
	return b.resolveTarget(from, b.primaryOf(from), to).Deny == nil
}
