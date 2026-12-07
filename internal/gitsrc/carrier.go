package gitsrc

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The carrier commit's identity (§2.2).
const (
	carrierName  = "xbin import"
	carrierEmail = "import@xbin.invalid"
)

// maxSubject bounds a version's subject, in bytes.
const maxSubject = 200

// carry writes the carrier commit for the fetched version and points
// RefNext at it. The same version of the same source makes the same commit
// (its tree, identity, date and message are the version's), so fetching
// it again changes nothing.
func (f *fetcher) carry(ctx context.Context) (Fetched, error) {
	tree, missing, err := f.missing(ctx)
	if err != nil {
		return Fetched{}, err
	}
	if len(missing) > 0 {
		return Fetched{}, f.fail(errIncomplete)
	}
	raw, err := f.r.git(ctx, run{stage: f.st.Dir, readOnly: true, max: 1 << 20, truncate: true}, "cat-file", "commit", f.commit)
	if err != nil {
		return Fetched{}, fmt.Errorf("gitsrc: reading the commit: %w", err)
	}
	when, zone, subject := commitFacts(raw)
	v := Version{Commit: f.commit, Subject: subject}
	if when >= 0 && when <= maxDate {
		v.Committed = time.Unix(when, 0).UTC().Format(time.RFC3339)
	}
	if f.src.Follow.Kind == FollowPin && !fullID(f.src.Follow.Name) {
		v.Tag = f.src.Follow.Name
	}
	date := strconv.FormatInt(max(when, 0), 10) + " " + zone
	if when < 0 || when > maxDate {
		date = "0 +0000" // a date git won't write back is no date
	}
	env := []string{
		"GIT_AUTHOR_NAME=" + carrierName, "GIT_AUTHOR_EMAIL=" + carrierEmail, "GIT_AUTHOR_DATE=@" + date,
		"GIT_COMMITTER_NAME=" + carrierName, "GIT_COMMITTER_EMAIL=" + carrierEmail, "GIT_COMMITTER_DATE=@" + date,
	}
	msg := carrierMessage(f.src, f.commit, subject)
	out, err := f.r.git(ctx, run{stage: f.st.Dir, stdin: []byte(msg), env: env}, "commit-tree", "--no-gpg-sign", tree)
	if err != nil {
		return Fetched{}, fmt.Errorf("gitsrc: writing the carrier commit: %w", err)
	}
	carrier := strings.TrimSpace(string(out))
	if !fullID(carrier) {
		return Fetched{}, fmt.Errorf("gitsrc: writing the carrier commit: git said %q", carrier)
	}
	if _, err := f.r.git(ctx, run{stage: f.st.Dir}, "update-ref", RefNext, carrier); err != nil {
		return Fetched{}, fmt.Errorf("gitsrc: %w", err)
	}
	return Fetched{Version: v, Tree: tree, Ref: RefNext, Carrier: carrier, Notes: f.r.notes(ctx, f.st, tree)}, nil
}

// maxDate is the last second git writes a date for (9999-12-31).
const maxDate = 253402300799

// carrierMessage is the carrier commit's message: what was imported from
// where, the upstream subject, and the trailers track F's chain of import
// commits and `bx import upstream` read.
func carrierMessage(src Source, commit, subject string) string {
	var b strings.Builder
	b.WriteString("Import " + src.Spec + "@" + commit[:7] + "\n\n")
	if subject != "" {
		b.WriteString(subject + "\n\n")
	}
	folder := src.Folder
	if folder == "" {
		folder = "."
	}
	b.WriteString("Xbin-Import-Source: " + src.Spec + "\n")
	b.WriteString("Xbin-Import-Commit: " + commit + "\n")
	b.WriteString("Xbin-Import-Folder: " + folder + "\n")
	return b.String()
}

// commitFacts reads a raw commit object: its committer date (seconds and
// zone, as written) and its subject — the message's first line, as text a
// person can be shown: valid UTF-8, no control characters, at most
// maxSubject bytes. A commit is its author's word: nothing here is trusted
// beyond its shape.
func commitFacts(raw []byte) (when int64, zone, subject string) {
	when, zone = -1, "+0000"
	head, body, _ := bytes.Cut(raw, []byte("\n\n"))
	for _, l := range strings.Split(string(head), "\n") {
		rest, ok := strings.CutPrefix(l, "committer ")
		if !ok {
			continue
		}
		f := strings.Fields(rest[strings.LastIndexByte(rest, '>')+1:])
		if len(f) == 2 {
			if n, err := strconv.ParseInt(f[0], 10, 64); err == nil {
				when = n
			}
			if z := f[1]; len(z) == 5 && (z[0] == '+' || z[0] == '-') && digits(z[1:]) {
				zone = z
			}
		}
		break
	}
	line, _, _ := bytes.Cut(body, []byte("\n"))
	return when, zone, cleanSubject(string(line))
}

// cleanSubject makes a line from a commit fit to show and to write into a
// commit: valid UTF-8, control characters as spaces, trimmed, at most
// maxSubject bytes cut at a character's end.
func cleanSubject(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	for len(s) > maxSubject {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return strings.TrimSpace(s)
}

// notes name what the fetched folder leaves out, in sentences: submodules
// (an import never fetches one: the tile has an empty folder there) and
// Git LFS pointer files (the content is stored elsewhere, never fetched).
func (r *Remote) notes(ctx context.Context, st Stage, tree string) []string {
	out, err := r.git(ctx, run{stage: st.Dir, readOnly: true}, "ls-tree", "-r", "-l", "-z", tree)
	if err != nil {
		return []string{"xbind couldn't list the folder to look for submodules and Git LFS files: " + gitLine(err)}
	}
	var subs, small []string
	sizes := map[string]string{} // id → a path holding it
	for _, rec := range strings.Split(string(out), "\x00") {
		meta, path, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta) // mode type id size
		if len(f) != 4 {
			continue
		}
		switch {
		case f[0] == "160000":
			subs = append(subs, path)
		case f[1] == "blob" && f[0] != "120000":
			if n, err := strconv.Atoi(f[3]); err == nil && n >= 80 && n <= 512 && fullID(f[2]) && len(small) < 5000 {
				if _, seen := sizes[f[2]]; !seen {
					small = append(small, f[2])
				}
				sizes[f[2]] += "\x00" + path
			}
		}
	}
	var notes []string
	if len(subs) > 0 {
		notes = append(notes, "The folder holds "+plural(len(subs), "a submodule", "submodules")+" ("+names(subs)+
			"): an import never fetches submodules, so the tile has an empty folder there.")
	}
	if len(small) > 0 {
		var lfs []string
		b, err := r.git(ctx, run{stage: st.Dir, readOnly: true, stdin: []byte(strings.Join(small, "\n") + "\n"), max: 4 << 20, truncate: true},
			"cat-file", "--batch")
		if err == nil {
			for len(b) > 0 {
				hdr, rest, ok := bytes.Cut(b, []byte("\n"))
				f := strings.Fields(string(hdr))
				if !ok || len(f) != 3 {
					break
				}
				n, err := strconv.Atoi(f[2])
				if err != nil || n > len(rest) {
					break
				}
				if bytes.HasPrefix(rest[:n], []byte("version https://git-lfs.github.com/spec/")) {
					for _, p := range strings.Split(strings.TrimPrefix(sizes[f[0]], "\x00"), "\x00") {
						lfs = append(lfs, p)
					}
				}
				b = rest[min(n+1, len(rest)):]
			}
		}
		if len(lfs) > 0 {
			notes = append(notes, plural(len(lfs), "One file is a Git LFS pointer", strconv.Itoa(len(lfs))+" files are Git LFS pointers")+" ("+names(lfs)+
				"): their content is stored with Git LFS, which an import doesn't fetch, so the tile has the small pointer files instead.")
		}
	}
	return notes
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// names lists up to five paths, then how many more.
func names(paths []string) string {
	if len(paths) <= 5 {
		return strings.Join(paths, ", ")
	}
	return strings.Join(paths[:5], ", ") + " and " + strconv.Itoa(len(paths)-5) + " more"
}
