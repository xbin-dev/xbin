package hometree

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Main runs one of the tools as bx runs it inside a confined run —
// "__treesum <dir>", "__homecheck <dir>", "__homecopy" (its CopySpec on
// stdin) — printing one JSON object on stdout, and answers the exit code
// (ExitOK, ExitRefused with the refusal, ExitError).
func Main(cmd string, args []string, stdin io.Reader, stdout io.Writer) int {
	raiseFileLimit() // (a walk holds a descriptor or two per level, MaxDepth deep)
	enc := json.NewEncoder(stdout)
	fail := func(err error) int {
		if p, why, ok := IsRefused(err); ok {
			_ = enc.Encode(Failure{Refused: why, Path: p})
			return ExitRefused
		}
		_ = enc.Encode(Failure{Error: err.Error()})
		return ExitError
	}
	switch cmd {
	case "__treesum":
		statOnly := len(args) == 2 && args[0] == "--stat"
		if statOnly {
			args = args[1:]
		}
		if len(args) != 1 {
			return fail(fmt.Errorf("usage: bx __treesum [--stat] <dir>"))
		}
		sum := TreeSum
		if statOnly {
			sum = TreeManifest
		}
		s, err := sum(args[0])
		if err != nil {
			return fail(err)
		}
		_ = enc.Encode(s)
		return ExitOK
	case "__treediff":
		if len(args) != 2 {
			return fail(fmt.Errorf("usage: bx __treediff <a> <b>"))
		}
		d, err := FirstDifference(args[0], args[1])
		if err != nil {
			return fail(err)
		}
		_ = enc.Encode(d)
		return ExitOK
	case "__homecheck":
		if len(args) != 1 {
			return fail(fmt.Errorf("usage: bx __homecheck <dir>"))
		}
		c, err := CheckTree(args[0])
		if err != nil {
			return fail(err)
		}
		_ = enc.Encode(c)
		if c.RefusedCount > 0 {
			return ExitRefused
		}
		return ExitOK
	case "__homecopy":
		var spec CopySpec
		if err := json.NewDecoder(io.LimitReader(stdin, 16<<20)).Decode(&spec); err != nil {
			return fail(fmt.Errorf("bx __homecopy: its spec on stdin: %w", err))
		}
		r, err := CopyTree(spec)
		if err != nil {
			return fail(err)
		}
		_ = enc.Encode(r)
		return ExitOK
	}
	return fail(fmt.Errorf("no such tool %q", cmd))
}

// DifferenceWords is a Difference as a sentence.
func DifferenceWords(d Difference) string {
	if d.Field == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: ", d.Path)
	switch d.Field {
	case "missing":
		b.WriteString("it is in the home and not in the copy")
	case "extra":
		b.WriteString("it is in the copy and not in the home")
	default:
		fmt.Fprintf(&b, "its %s differs — the home has %s, the copy %s", d.Field, d.A, d.B)
	}
	return b.String()
}
