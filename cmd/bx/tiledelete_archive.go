package main

// tiledelete_archive.go — bx tile archive <id|tile>: a deleted tile's
// recovery archive (D352). POST /tiles/deleted/{id}/archive {password?,
// recipient?, part?} answers a one-time link (60 s, single use, bound to
// the credential that asked); bx GETs it with the same credential and
// streams the tar to a temporary file beside the target, renamed into place
// once whole — a failed stream leaves no file. A password never travels on
// bx's command line, nor in a URL: --password-file, or --generate-password,
// which prints the one it made once, on stderr.

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// The generated password: Crockford's base32 alphabet in lower case (no i,
// l, o or u to misread), 6 groups of 5 — 30 symbols of 5 bits, 150 bits.
const (
	tdPasswordAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	tdPasswordGroups   = 6
	tdPasswordGroup    = 5
)

const tdPasswordWords = "xbin does not keep it: store it now; without it the archive can't be opened"

func cmdTileArchive(args []string) error {
	const cmd = "tile archive"
	a, err := tdParse(cmd, args, []string{"-o", "--output", "--password-file", "--gpg-key-file"},
		[]string{"--generate-password", "--mine", "--force"})
	if err != nil {
		return err
	}
	if a.help {
		fmt.Fprint(dcOut, tdHelp[cmd])
		return nil
	}
	arg, err := tdOne(cmd, a, "the deleted tile: its record id, or its path")
	if err != nil {
		return err
	}
	pwFile, hasPwFile := a.vals["--password-file"]
	generate, force := a.flag("--generate-password", false), a.flag("--force", false)
	if hasPwFile && generate {
		return usageError(cmd, "--password-file or --generate-password: one of them")
	}
	out := firstOf(a.vals["-o"], a.vals["--output"])
	if out == "-" {
		return usageError(cmd, "-o names a file: bx writes the archive to one, never to stdout")
	}
	if out != "" && !force {
		if _, err := os.Lstat(out); err == nil {
			return &dcError{code: exitFailed, msg: out + " exists: bx doesn't replace it without --force (nothing was sent)"}
		}
	}
	body := map[string]any{}
	password := ""
	switch {
	case hasPwFile:
		if password, err = tdReadPassword(pwFile); err != nil {
			return err
		}
	case generate:
		if password, err = tdPassword(rand.Reader, tdPasswordAlphabet, tdPasswordGroups, tdPasswordGroup); err != nil {
			return err
		}
	}
	if password != "" {
		body["password"] = password
	}
	keyFile, hasKey := a.vals["--gpg-key-file"]
	if hasKey {
		key, err := os.ReadFile(keyFile)
		if err != nil {
			return &dcError{code: exitFailed, msg: "--gpg-key-file: " + err.Error()}
		}
		if !bytes.Contains(key, []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----")) {
			return usageError(cmd, "--gpg-key-file %s isn't an armored OpenPGP public key (gpg --armor --export <key> writes one)", keyFile)
		}
		body["recipient"] = string(key)
	}
	if a.flag("--mine", false) {
		body["part"] = "mine"
	}
	r, err := tdResolve(cmd, arg)
	if err != nil {
		return err
	}
	b, status, err := tdDo("recovery archives", "POST", "/api/xbin/tiles/deleted/"+url.PathEscape(r.ID)+"/archive", body)
	if err != nil {
		if d, ok := err.(*dcError); ok && status == http.StatusNotImplemented && hasKey {
			d.msg = "this xbind does not encrypt to a GPG key"
			if d.json != nil {
				var e struct {
					Error string `json:"error"`
				}
				if decodeAnswer(d.json, &e) == nil && e.Error != "" {
					d.msg += ": " + e.Error
				}
			}
		}
		return err
	}
	var ans struct {
		URL     string `json:"url"`
		Expires string `json:"expires"`
	}
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	if ans.URL == "" {
		return &dcError{code: exitFailed, msg: "unexpected answer from xbind: no archive link"}
	}
	fallback := strings.ReplaceAll(r.Tile, "/", "-") + "-" + r.ID + ".tar"
	dest, n, err := tdDownload(ans.URL, out, fallback, force)
	if err != nil {
		return err
	}
	if generate {
		fmt.Fprintf(dcErr, "the archive's password: %s\n  %s\n", password, tdPasswordWords)
	}
	fmt.Fprintf(dcOut, "wrote %s (%s)\n", dest, humanBytesBx(n))
	return nil
}

// tdReadPassword reads --password-file: a file, or stdin for "-", less one
// trailing newline.
func tdReadPassword(f string) (string, error) {
	var b []byte
	var err error
	if f == "-" {
		b, err = io.ReadAll(dcIn)
	} else {
		b, err = os.ReadFile(f)
	}
	if err != nil {
		return "", &dcError{code: exitFailed, msg: "--password-file: " + err.Error()}
	}
	s := string(b)
	if t, ok := strings.CutSuffix(s, "\r\n"); ok {
		s = t
	} else {
		s = strings.TrimSuffix(s, "\n")
	}
	if s == "" {
		return "", &dcError{code: exitUsage, msg: "--password-file " + f + " holds no password"}
	}
	return s, nil
}

// tdPassword draws groups×size symbols of alphabet from r, groups joined by
// "-": each byte at or past the largest multiple of the alphabet's size is
// drawn again (rejection sampling: no symbol likelier than another).
func tdPassword(r io.Reader, alphabet string, groups, size int) (string, error) {
	n := len(alphabet)
	limit := 256 - 256%n
	var sb strings.Builder
	var buf [1]byte
	for g := range groups {
		if g > 0 {
			sb.WriteByte('-')
		}
		for i := 0; i < size; {
			if _, err := io.ReadFull(r, buf[:]); err != nil {
				return "", err
			}
			if int(buf[0]) >= limit {
				continue
			}
			sb.WriteByte(alphabet[int(buf[0])%n])
			i++
		}
	}
	return sb.String(), nil
}

// tdDownload GETs the one-time link with bx's credential and writes what
// it streams to out — or, without -o, to the name Content-Disposition
// gives, else fallback, in the current directory. A link on another origin
// than bx's xbind is fetched by its path from bx's own xbind: the
// credential goes nowhere else.
func tdDownload(link, out, fallback string, force bool) (string, int64, error) {
	base, client := transport()
	u, err := url.Parse(link)
	if err != nil {
		return "", 0, &dcError{code: exitFailed, msg: "unexpected archive link from xbind: " + err.Error()}
	}
	target := base + "/" + strings.TrimPrefix(u.RequestURI(), "/")
	if bu, err := url.Parse(base); u.IsAbs() && err == nil && u.Scheme == bu.Scheme && u.Host == bu.Host {
		target = link
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return "", 0, &dcError{code: exitFailed, msg: err.Error()}
	}
	if tok := ownerToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	c := *client
	c.Timeout = 0                                 // an archive takes as long as it takes once it flows
	headers := time.AfterFunc(apiTimeout, cancel) // its first bytes don't
	resp, err := c.Do(req)
	headers.Stop()
	if err != nil {
		return "", 0, &dcError{code: exitFailed, msg: err.Error(), transport: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", 0, tdRefusal("recovery archives", resp.StatusCode, b)
	}
	dest := out
	if dest == "" {
		dest = firstOf(tdDispositionName(resp.Header.Get("Content-Disposition")), fallback)
		if _, err := os.Lstat(dest); err == nil && !force {
			return "", 0, &dcError{code: exitFailed, msg: dest + " exists: bx doesn't replace it without --force; -o names another file (the link is used: run bx tile archive again)"}
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".part-*")
	if err != nil {
		return "", 0, &dcError{code: exitFailed, msg: "the archive wasn't written: " + err.Error()}
	}
	n, err := io.Copy(tmp, resp.Body)
	if err == nil && resp.ContentLength >= 0 && n != resp.ContentLength {
		err = fmt.Errorf("it ended after %d of %d bytes", n, resp.ContentLength)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if _, serr := os.Lstat(dest); err == nil && serr == nil && !force {
		err = fmt.Errorf("%s appeared meanwhile, and bx doesn't replace it without --force", dest)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dest)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", 0, &dcError{code: exitFailed, msg: "the archive wasn't written, and nothing of it is left: " + err.Error() + " (the link is used: run bx tile archive again)"}
	}
	return dest, n, nil
}

// tdDispositionName is the file name a Content-Disposition gives, when it
// is a plain name — no directory, nothing hidden, no control character.
func tdDispositionName(cd string) string {
	_, params, err := mime.ParseMediaType(cd)
	if err != nil {
		return ""
	}
	name := params["filename"]
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return ""
	}
	return name
}
