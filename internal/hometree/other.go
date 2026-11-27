//go:build !linux

package hometree

import "errors"

var errLinux = errors.New("the home tree tools run on Linux only")

// TreeSum is Linux's alone.
func TreeSum(string) (Sum, error) { return Sum{}, errLinux }

// CheckTree is Linux's alone.
func CheckTree(string) (Check, error) { return Check{}, errLinux }

// CopyTree is Linux's alone.
func CopyTree(CopySpec) (CopyResult, error) { return CopyResult{}, errLinux }

// IsRefused reports a refusal (none here).
func IsRefused(error) (path, why string, ok bool) { return "", "", false }

// TreeManifest is Linux's alone.
func TreeManifest(string) (Sum, error) { return Sum{}, errLinux }

// FirstDifference is Linux's alone.
func FirstDifference(string, string) (Difference, error) { return Difference{}, errLinux }

func raiseFileLimit() {}
