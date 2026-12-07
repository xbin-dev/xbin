package gitsrc

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// canonicalVector is one row of testdata/canonical.json: what a source
// field shows for what a person types (D297). The JS rule reads the same
// table (hack/import-model-canonical.test.mjs).
type canonicalVector struct {
	In    string `json:"in"`
	Out   string `json:"out"`
	Why   string `json:"why"`
	HTTPS bool   `json:"https"`
}

func canonicalVectors(t testing.TB) []canonicalVector {
	t.Helper()
	b, err := os.ReadFile("testdata/canonical.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Vectors []canonicalVector `json:"vectors"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Vectors) < 40 {
		t.Fatalf("only %d vectors", len(f.Vectors))
	}
	return f.Vectors
}

// sameCandidate: a and b name the same repositories, folders, specs, ref
// and browser path — the field's text may change only where Parse reads
// both the same.
func sameCandidate(a, b Candidate) bool {
	if a.Ref != b.Ref || a.TreePath != b.TreePath || len(a.Splits) != len(b.Splits) || a.discover != b.discover {
		return false
	}
	for i := range a.Splits {
		x, y := a.Splits[i], b.Splits[i]
		if !sameRepo(x.URL, y.URL) || x.Folder != y.Folder || x.Spec != y.Spec {
			return false
		}
	}
	return true
}

// The field's short form is Parse's own: for every vector, the text the
// field shows reads as what was typed; where the address says where its
// repository ends, the text is the canonical spec (and its @ref), which
// reads back as itself; what it leaves alone it leaves for a reason Parse
// agrees with.
func TestCanonicalVectors(t *testing.T) {
	t.Parallel()
	for _, v := range canonicalVectors(t) {
		in := strings.TrimSpace(v.In)
		if v.Why != "" {
			if v.Out != v.In {
				t.Errorf("%q: left alone (%s), but out is %q", v.In, v.Why, v.Out)
			}
			c, err := Parse(in)
			switch v.Why {
			case "refused":
				if err == nil {
					t.Errorf("%q: Parse took it: %+v", v.In, c)
				}
			case "ssh":
				if err != nil || len(c.Splits) != 1 || !(strings.HasPrefix(c.Splits[0].URL, "ssh://") || scpLike(c.Splits[0].URL)) {
					t.Errorf("%q: not an ssh address: %+v %v", v.In, c, err)
				}
			case "http":
				if err != nil || !strings.HasPrefix(c.Splits[0].URL, "http://") {
					t.Errorf("%q: not an http address: %+v %v", v.In, c, err)
				}
			case "browser":
				if err != nil || c.TreePath == "" {
					t.Errorf("%q: not a browser address: %+v %v", v.In, c, err)
				}
			case "query":
				if err != nil || !strings.ContainsAny(in, "?#") {
					t.Errorf("%q: %+v %v", v.In, c, err)
				}
			case "port":
				if err != nil || !strings.HasPrefix(c.Splits[0].URL, "git://") || !strings.Contains(strings.TrimPrefix(c.Splits[0].URL, "git://"), ":") {
					t.Errorf("%q: not a git:// address with a port: %+v %v", v.In, c, err)
				}
			case "v6":
				if err != nil || !strings.Contains(c.Splits[0].URL, "://[") {
					t.Errorf("%q: %+v %v", v.In, c, err)
				}
			default:
				t.Errorf("%q: no such reason %q", v.In, v.Why)
			}
			continue
		}
		read := in
		if v.HTTPS {
			rest, ok := strings.CutPrefix(read, "git://")
			if !ok {
				t.Errorf("%q: marked https, but isn't a git:// address", v.In)
				continue
			}
			read = "https://" + rest
		}
		want, err := Parse(read)
		if err != nil {
			t.Errorf("%q: Parse refuses it (%v): the field must leave it alone", v.In, err)
			continue
		}
		got, err := Parse(v.Out)
		if err != nil {
			t.Errorf("%q → %q: Parse refuses the short form: %v", v.In, v.Out, err)
			continue
		}
		if !sameCandidate(want, got) {
			t.Errorf("%q → %q: read differently:\n  typed %+v\n  shown %+v", v.In, v.Out, want, got)
			continue
		}
		if strings.Contains(v.Out, "://") {
			t.Errorf("%q → %q: the short form has no scheme", v.In, v.Out)
		}
		// (the ref is compared above, as Parse reads it)
		if spec, _ := cutRef(v.Out); len(got.Splits) == 1 && got.TreePath == "" && spec != got.Splits[0].Spec {
			t.Errorf("%q → %q: the spec is %q", v.In, v.Out, got.Splits[0].Spec)
		}
	}
}

// Every spec Parse makes reads back as the repository and folder it was
// made of: a folder that would read as a page of a known host, or as the
// end of the repository, keeps the "//" that marks where the repository
// ends.
func TestSpecReadsBack(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"https://github.com/acme/tiles//tree/x",
		"https://github.com/acme/tiles//blob",
		"https://github.com/acme/tiles//commit/abc",
		"https://github.com/acme/tiles//x/-/tree/y",
		"https://github.com/acme/tiles//lib/x.git/y",
		"https://github.com/acme/tiles/x.git",
		"https://github.com/acme/tiles/x.git//y",
		"https://github.com/acme/tiles.git.git//y",
		"https://codeberg.org/acme/tiles//src/branch/x",
		"https://codeberg.org/acme/tiles//src/x",
		"https://bitbucket.org/acme/tiles//src",
		"https://bitbucket.org/acme/tiles//srcx/y",
		"https://example.org/x/repo.git//-/a",
		"https://example.org/x/repo.git//a/-",
		"https://example.org/x.git/repo//a",
		"https://example.org/x/repo//tree/a",
		"https://www.github.com/acme/tiles//tree/x",
		"git://example.org/x/repo.git//-/a",
	} {
		c, err := Parse(in)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		sp := c.Splits[0]
		back, err := Parse(sp.Spec)
		if err != nil || len(back.Splits) != 1 || back.TreePath != "" || !sameRepo(back.Splits[0].URL, sp.URL) ||
			back.Splits[0].Folder != sp.Folder || back.Splits[0].Spec != sp.Spec {
			t.Errorf("%s: its spec %q reads back as %+v (%v)", in, sp.Spec, back, err)
		}
	}
}
