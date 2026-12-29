//go:build !linux

package fsutil

import "os"

// Off Linux (a development build) no file is leased.

func leaseAlone(*os.File) bool { return false }

func openForWriting(string) bool { return false }
