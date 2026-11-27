//go:build !unix

package boot

func lockWorkspace(string) error { return nil }
