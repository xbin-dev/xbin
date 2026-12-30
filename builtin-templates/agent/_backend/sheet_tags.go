// sheet_tags.go — a workbook's parts changed as text (sheet_write): the
// results of its formulas (sheet_store.go), the names of its sheets
// (sheet_write_links.go), and what else excelize has no way to change or
// would lose on the way. Only the pieces that are meant are replaced;
// everything else, of whatever program, stays byte for byte.
//
// The parts are a stranger's. What is no sound XML is passed over, and
// nothing is looked for past a part's end.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

// tagScan goes through the tags of an XML part, one after the other.
type tagScan struct {
	b       []byte
	at, end int    // the tag is b[at:end], with its < and >
	name    []byte // without its prefix
	prefix  []byte // with its colon
	closes  bool   // </c>
	alone   bool   // <c/>
}

func (s *tagScan) next() bool {
	for {
		i := bytes.IndexByte(s.b[s.end:], '<')
		if i < 0 {
			return s.over()
		}
		s.at = s.end + i
		rest := s.b[s.at:]
		if len(rest) > 1 && (rest[1] == '!' || rest[1] == '?') { // no tag: a comment, characters as they are, a declaration
			last := ">"
			switch {
			case bytes.HasPrefix(rest, []byte("<!--")):
				last = "-->"
			case bytes.HasPrefix(rest, []byte("<![CDATA[")):
				last = "]]>"
			case rest[1] == '?':
				last = "?>"
			}
			n := bytes.Index(rest, []byte(last))
			if n < 0 {
				return s.over()
			}
			s.end = s.at + n + len(last)
			continue
		}
		n := tagLen(rest)
		if n == 0 {
			return s.over()
		}
		s.end = s.at + n
		s.closes = rest[1] == '/'
		s.alone = !s.closes && rest[n-2] == '/'
		from := 1
		if s.closes {
			from = 2
		}
		to := from
		for to < n-1 && !isFormulaSpace(rest[to]) && rest[to] != '/' {
			to++
		}
		s.prefix, s.name = nil, rest[from:to]
		if k := bytes.IndexByte(s.name, ':'); k >= 0 {
			s.prefix, s.name = s.name[:k+1], s.name[k+1:]
		}
		return true
	}
}

func (s *tagScan) over() bool {
	s.at, s.end, s.name, s.prefix, s.closes, s.alone = len(s.b), len(s.b), nil, nil, false, false
	return false
}

// cellTags is a tagScan through a sheet that knows which cell it is at.
type cellTags struct {
	tagScan
	c, r int
}

func (s *cellTags) next() bool {
	if !s.tagScan.next() {
		return false
	}
	switch {
	case s.is("row"):
		s.c, s.r = 0, s.r+1
		if n, _ := strconv.Atoi(s.value("r")); n > 0 {
			s.r = n
		}
	case s.is("c"):
		s.c++
		from, to := s.attr("r")
		if c, r := cellRef(string(s.b[from:to])); c > 0 {
			s.c, s.r = c, r
		}
	}
	return true
}

// tagLen is how long the tag is that b begins with (0: it has no end). A >
// within quotes doesn't end it.
func tagLen(b []byte) int {
	quote := byte(0)
	for i := 1; i < len(b); i++ {
		switch c := b[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i + 1
		}
	}
	return 0
}

// is: it is the beginning of an element of this name.
func (s *tagScan) is(name string) bool { return !s.closes && string(s.name) == name }

// ends: it is the end of one.
func (s *tagScan) ends(name string) bool { return s.closes && string(s.name) == name }

// attr is where the value of an attribute stands, without its quotes (0, 0:
// there is none). name has its prefix, where it has one.
func (s *tagScan) attr(name string) (from, to int) {
	for i := s.at + 1 + len(s.prefix) + len(s.name); ; {
		is, from, to := nextAttr(s.b[:s.end], i)
		if to == 0 || string(is) == name {
			return from, to
		}
		i = to + 1
	}
}

// relID is the id of the relationship a tag names: r:id, whatever stands for r.
func (s *tagScan) relID() string {
	for i := s.at + 1 + len(s.prefix) + len(s.name); ; {
		is, from, to := nextAttr(s.b[:s.end], i)
		if to == 0 || bytes.HasSuffix(is, []byte(":id")) {
			return xmlPlain(s.b[from:to])
		}
		i = to + 1
	}
}

// nextAttr is the attribute that comes next in a tag from i on, and where its
// value stands (0, 0: there is no other).
func nextAttr(b []byte, i int) (name []byte, from, to int) {
	space := func() {
		for i < len(b) && isFormulaSpace(b[i]) {
			i++
		}
	}
	for i < len(b) {
		if space(); i < len(b) && b[i] == '/' {
			i++
			continue
		}
		at := i
		for i < len(b) && b[i] != '=' && b[i] != '>' && !isFormulaSpace(b[i]) {
			i++
		}
		name = b[at:i]
		if space(); i >= len(b) || b[i] == '>' {
			break
		}
		if b[i] != '=' { // (one without a value)
			continue
		}
		i++
		if space(); i >= len(b) || b[i] != '"' && b[i] != '\'' {
			break
		}
		n := bytes.IndexByte(b[i+1:], b[i])
		if n < 0 {
			break
		}
		return name, i + 1, i + 1 + n
	}
	return nil, 0, 0
}

// noAttr is for an attribute that a tag is not to have (set).
const noAttr = "\x00"

// set gives the tag these attributes, each a name and what it says: in the
// place of those it has of these names.
func (s *tagScan) set(p *partPatch, to ...string) {
	for i := s.at + 1 + len(s.prefix) + len(s.name); ; {
		is, from, end := nextAttr(s.b[:s.end], i)
		if end == 0 {
			break
		}
		if k := slices.Index(to, string(is)); k >= 0 && k%2 == 0 {
			if to[k+1] == noAttr {
				p.put(i, end+1, "")
			} else {
				p.putAttr(from, end, to[k+1])
			}
			to = slices.Delete(slices.Clone(to), k, k+2)
		}
		i = end + 1
	}
	at := s.end - 1
	if s.alone {
		at--
	}
	for ; len(to) > 1; to = to[2:] {
		if to[1] != noAttr {
			p.put(at, at, " "+to[0]+`="`+xmlAttrMarks.Replace(to[1])+`"`)
		}
	}
}

// value is what an attribute says ("" where there is none).
func (s *tagScan) value(name string) string {
	from, to := s.attr(name)
	return xmlPlain(s.b[from:to])
}

// content reads on to the end of the element that has just begun: what stands
// in it is b[from:to].
func (s *tagScan) content() (from, to int) {
	from = s.end
	if s.alone {
		return from, from
	}
	for name, deep := s.name, 0; s.next(); {
		switch {
		case !bytes.Equal(s.name, name) || s.alone:
		case !s.closes: // (one of its own name in it: extLst, AlternateContent)
			deep++
		case deep == 0:
			return from, s.at
		default:
			deep--
		}
	}
	return from, len(s.b)
}

// text is content for an element that has only words. words false: there are
// elements in it, and those come next.
func (s *tagScan) text() (from, to int, words bool) {
	was := *s
	from, to = s.content()
	if in := (&tagScan{b: s.b[:to], end: from}); in.next() {
		*s = was
		return from, to, false
	}
	return from, to, true
}

// xmlPlain is what a piece of XML without tags says.
func xmlPlain(b []byte) string {
	if bytes.IndexByte(b, '&') < 0 && bytes.IndexByte(b, '<') < 0 {
		return string(b)
	}
	var out strings.Builder
	for d := looseXML(bytes.NewReader(b)); ; {
		t, err := d.RawToken()
		if err != nil {
			return out.String()
		}
		if c, ok := t.(xml.CharData); ok {
			out.Write(c)
		}
	}
}

// looseXML is a decoder that takes XML as it comes.
func looseXML(r io.Reader) *xml.Decoder {
	d := xml.NewDecoder(r)
	d.Strict, d.Entity = false, xml.HTMLEntity
	return d
}

// What a text and an attribute's value have in a part for the characters that
// mean something else there.
var (
	xmlTextMarks = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#13;")
	xmlAttrMarks = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;", "\n", "&#10;", "\r", "&#13;", "\t", "&#9;")
)

// partPatch is a part while pieces of it are replaced, from its beginning on.
type partPatch struct {
	b, out []byte
	kept   int // b is in out up to here
}

func (p *partPatch) put(from, to int, s string) {
	p.out = append(append(p.out, p.b[p.kept:from]...), s...)
	p.kept = to
}

func (p *partPatch) putText(from, to int, s string) { p.put(from, to, xmlTextMarks.Replace(s)) }
func (p *partPatch) putAttr(from, to int, s string) { p.put(from, to, xmlAttrMarks.Replace(s)) }

func (p *partPatch) bytes() []byte {
	if p.kept == 0 && len(p.out) == 0 {
		return p.b
	}
	return append(p.out, p.b[p.kept:]...)
}

// --- the package -----------------------------------------------------------------

// bookParts is a workbook's package while its parts are changed.
type bookParts struct {
	p      *ooxPkg
	data   []byte
	main   string // the part that names the sheets
	sheets []bookSheet
	opens  int               // the one it opens at
	set    map[string][]byte // parts that are others now (nil: gone)
	plain  int               // what plainStyle found (-1: none)
}

// bookSheet is a sheet as the workbook names it.
type bookSheet struct {
	name, part, id string // id: of the relationship
	num            string // what others in the package call it by
	hidden, cells  bool   // cells: it is no chart, dialog or macro sheet
}

func (b *bookParts) names() (out []string) {
	for _, s := range b.sheets {
		out = append(out, s.name)
	}
	return out
}

// sheet is the number of a sheet by its name (-1: there is none).
func (b *bookParts) sheet(name string) int {
	return slices.IndexFunc(b.sheets, func(s bookSheet) bool { return strings.EqualFold(s.name, name) })
}

// partName is what a file of the package is called in it.
func partName(f *zip.File) string {
	return strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "/")
}

// key is the name a part has, whatever case it is asked for in ("": there is
// none, or none any more).
func (b *bookParts) key(name string) string {
	name = strings.TrimPrefix(name, "/")
	if _, ok := b.set[name]; !ok {
		f := b.p.find(name)
		if f == nil {
			return ""
		}
		name = partName(f)
	}
	if v, ok := b.set[name]; ok && v == nil {
		return ""
	}
	return name
}

// read is a part as it is now, in UTF-8 (nil: there is none).
func (b *bookParts) read(name string) ([]byte, error) {
	v, _, err := b.load(name)
	return v, err
}

// load is read; other: the file has it in another writing, or with characters
// that have no place in XML.
func (b *bookParts) load(name string) (v []byte, other bool, err error) {
	k := b.key(name)
	if k == "" {
		return nil, false, nil
	}
	if v := b.set[k]; v != nil {
		return v, false, nil
	}
	f := b.p.find(k)
	rc, err := f.Open()
	if err != nil {
		return nil, false, err
	}
	defer rc.Close()
	// (what all of them are together was looked at when the workbook was opened; here it is a sheet of ours that has grown)
	var out bytes.Buffer
	out.Grow(int(min(f.UncompressedSize64, viewMaxPart)) + bytes.MinRead)
	if n, err := out.ReadFrom(io.LimitReader(rc, viewMaxPart+1)); err != nil {
		return nil, false, err
	} else if n > viewMaxPart {
		return nil, false, errDocTooBig
	}
	if v = out.Bytes(); allXML(v) && strings.EqualFold(partCharset(v), "utf-8") {
		return v, false, nil
	}
	return xmlText(v), true, nil
}

// partCharset is what a part says it is written in.
func partCharset(b []byte) string {
	if m := xmlEncRE.FindSubmatch(xmlDeclRE.Find(b[:min(len(b), 512)])); m != nil {
		return string(m[1])
	}
	return "utf-8"
}

func (b *bookParts) put(name string, v []byte) { b.set[strings.TrimPrefix(name, "/")] = v }

// rels are a part's relationships, as (*ooxPkg).rels has them.
func (b *bookParts) rels(part string) map[string]ooxRel {
	out := map[string]ooxRel{}
	src, err := b.read(relsOf(part))
	if err != nil {
		return out
	}
	dir := path.Dir(part)
	for s := (&tagScan{b: src}); s.next() && len(out) < docMaxRels; {
		if !s.is("Relationship") {
			continue
		}
		r := ooxRel{Type: s.value("Type"), Target: s.value("Target"), External: s.value("TargetMode") == "External"}
		if !r.External {
			if strings.HasPrefix(r.Target, "/") {
				r.Target = r.Target[1:]
			} else {
				r.Target = path.Join(dir, r.Target)
			}
		}
		out[s.value("Id")] = r
	}
	return out
}

// add gives the workbook a part it doesn't have: kind is what it is to the
// workbook, typ what it is made of. id is that of its relationship.
func (b *bookParts) add(name, kind, typ string, v []byte) (id string, err error) {
	rels := relsOf(b.main)
	ids := b.rels(b.main)
	for n := len(ids) + 1; id == ""; n++ {
		if try := fmt.Sprintf("rId%d", n); ids[try] == (ooxRel{}) {
			id = try
		}
	}
	for _, x := range [][3]string{
		{rels, "Relationships", `Relationship Id="` + id + `" Type="` + ooxRels + kind + `" Target="/` + name + `"/>`},
		{"[Content_Types].xml", "Types", `Override PartName="/` + name + `" ContentType="` + typ + `"/>`},
	} {
		src, err := b.read(x[0])
		if err != nil {
			return "", err
		}
		p := &partPatch{b: src}
		for s := (&tagScan{b: src}); s.next(); {
			if s.ends(x[1]) {
				p.put(s.at, s.at, "<"+string(s.prefix)+x[2])
			}
		}
		b.put(b.key(x[0]), p.bytes())
	}
	b.put(name, v)
	return id, nil
}

// relsOf is where a part's relationships are.
func relsOf(part string) string {
	dir, base := path.Split(part)
	return dir + "_rels/" + base + ".rels"
}

// bytes is the package again.
func (b *bookParts) bytes() ([]byte, error) {
	if len(b.set) == 0 {
		return b.data, nil
	}
	return withParts(b.data, b.set)
}

// withParts is a zip package with some of its parts replaced, others left out
// (nil), and those it doesn't have added at its end.
func withParts(data []byte, parts map[string][]byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Grow(len(data) + len(data)/16)
	zw := zip.NewWriter(&out)
	put := func(h *zip.FileHeader, b []byte) error {
		h.Method = zip.Deflate
		w, err := zw.CreateHeader(h)
		if err == nil {
			_, err = w.Write(b)
		}
		return err
	}
	had := map[string]bool{}
	for _, f := range zr.File {
		name := partName(f)
		b, ok := parts[name]
		had[name] = true
		switch {
		case !ok:
			err = zw.Copy(f)
		case b != nil:
			err = put(&zip.FileHeader{Name: f.Name, Modified: f.Modified}, b)
		}
		if err != nil {
			return nil, err
		}
	}
	for _, name := range docKeys(parts) {
		if b := parts[name]; b != nil && !had[name] {
			if err := put(&zip.FileHeader{Name: name}, b); err != nil {
				return nil, err
			}
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
