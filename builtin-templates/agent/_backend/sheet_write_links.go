// sheet_write_links.go — a sheet gets another name, or goes (sheet_write's
// rename_sheet and delete_sheet). Its name stands all over a workbook: in the
// formulas of other sheets, in the workbook's names, a print area and the
// source of a pivot table among them, in charts, in rules that colour or
// check cells, in links. Excel changes it in all of them, and turns what
// refers to a sheet that goes into #REF!; excelize changes the title alone.
//
// It is done in the text of the parts (sheet_tags.go), between two ops: what
// an op before it wrote is changed too, and one after it may give another
// sheet the name that is free now.
package main

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

var percentCode = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

// sheetMove is what becomes of a sheet, and so of what names it.
type sheetMove struct {
	from, to string                       // to "": it goes
	order    []string                     // the workbook's sheets with cells, it among them
	tables   map[string]bool              // where it goes: those on it, in small letters
	columns  map[string]map[string]string // or no sheet, but columns of tables that are called something else (sheet_write_tables.go)

	// of the last formula:
	inText  bool // it has the name in a text, as INDIRECT and HYPERLINK take it: Excel leaves those
	shorter bool // it goes through several sheets, and without this one now

	told bool // one of them finds its cells by a text, which may have the name, or says what a sheet or a formula is called
}

// nameTellers are the functions whose result a sheet's name can change.
var nameTellers = []string{"INDIRECT(", "CELL(", "FORMULATEXT(", "SHEET("}

// formula is f as it is afterwards; did: it named the sheet.
func (m *sheetMove) formula(f string) (is string, did bool) {
	m.inText, m.shorter = false, false
	if !m.told {
		up := strings.ToUpper(f)
		m.told = slices.ContainsFunc(nameTellers, func(n string) bool { return strings.Contains(up, n) })
	}
	if !strings.Contains(f, "!") && len(m.tables) == 0 && !(m.columns != nil && strings.Contains(f, "[")) {
		return f, false
	}
	var out strings.Builder
	p := splitFormula(f)
	reads := false // it calls one of those that read a place from a text
	for i, x := range p {
		s := x.s
		switch x.kind {
		case ftSheet:
			if now, ok := m.prefix(s); ok {
				if s, did = now, true; now == "#REF!" && i+1 < len(p) && p[i+1].kind == ftError {
					s = "" // (Data!#REF!)
				}
			}
		case ftTable, ftName:
			if name, _, _ := strings.Cut(s, "["); m.tables[strings.ToLower(name)] && (i == 0 || p[i-1].kind != ftSheet) {
				s, did = "#REF!", true
			} else if now, ok := m.field(s); ok {
				s, did = now, true
			}
		case ftCall:
			reads = reads || strings.EqualFold(s, "INDIRECT") || strings.EqualFold(s, "HYPERLINK")
		case ftText:
			low := strings.ToLower(s)
			m.inText = m.inText || reads && (strings.Contains(low, strings.ToLower(m.from)+"!") || strings.Contains(low, strings.ToLower(strings.ReplaceAll(m.from, "'", "''"))+"'!"))
		}
		out.WriteString(s)
	}
	return out.String(), did
}

func (m *sheetMove) prefix(s string) (string, bool) {
	first, last, ok := sheetsOf(s)
	a, b := strings.EqualFold(first, m.from), strings.EqualFold(last, m.from)
	if ok && last != "" && m.to == "" {
		i, j := m.place3D(first), m.place3D(last)
		m.shorter = m.shorter || i >= 0 && j >= 0 && min(i, j) <= m.place3D(m.from) && max(i, j) >= m.place3D(m.from)
	}
	switch {
	case !ok || !a && !b || m.columns != nil:
		return s, false
	case m.to != "":
		if a {
			first = m.to
		}
		if b {
			last = m.to
		}
	case last == "":
		return "#REF!", true
	default:
		if first, last = m.without(first, last, a); first == "" {
			return "#REF!", true
		}
	}
	if strings.EqualFold(first, last) {
		last = ""
	}
	return sheetPrefix(first, last), true
}

// place3D is where a sheet stands among those a formula can go through.
func (m *sheetMove) place3D(name string) int {
	return slices.IndexFunc(m.order, func(x string) bool { return strings.EqualFold(x, name) })
}

// without is Jan:Mar without the one of its ends that goes: it begins, or
// ends, with the sheet beside it then.
func (m *sheetMove) without(first, last string, begins bool) (string, string) {
	i, j := m.place3D(first), m.place3D(last)
	step := 1
	if i > j {
		step = -1
	}
	switch {
	case i < 0 || j < 0 || i == j:
		return "", ""
	case begins:
		return m.order[i+step], last
	}
	return first, m.order[j-step]
}

// series is formula for what a chart is made of, which is nothing at all
// without the sheet.
func (m *sheetMove) series(f string) (string, bool) {
	is, did := m.formula(f)
	if did && m.to == "" {
		is = "#REF!"
	}
	return is, did
}

// place is where a link leads within the workbook: Data!A1, in quotes or not,
// whatever is in the name. (One to a sheet that goes stays, as in Excel.)
func (m *sheetMove) place(s string) (string, bool) {
	i := strings.LastIndexByte(s, '!')
	if i < 0 || m.to == "" {
		return s, false
	}
	if name, last, ok := sheetsOf(s[:i+1]); !ok || last != "" || !strings.EqualFold(name, m.from) {
		return s, false
	}
	return sheetPrefix(m.to, "") + s[i+1:], true
}

// linkTarget is that for a relationship: #Data!A1, where a space may be %20.
func (m *sheetMove) linkTarget(s string) (string, bool) {
	if !strings.HasPrefix(s, "#") {
		return s, false
	}
	coded := percentCode.MatchString(s)
	is, did := m.place(strings.ReplaceAll(s[1:], "%20", " "))
	if coded {
		is = strings.ReplaceAll(is, " ", "%20")
	}
	return "#" + is, did
}

// pivotName is what a chart of a pivot table is of: [Book.xlsx]Data!PivotTable1.
func (m *sheetMove) pivotName(s string) (string, bool) {
	i := strings.LastIndexByte(s, '!')
	if i < 0 || m.to == "" {
		return s, false
	}
	on, quoted := s[:i], strings.HasPrefix(s, "'")
	if quoted && len(on) > 1 {
		on = strings.ReplaceAll(on[1:len(on)-1], "''", "'")
	}
	k := strings.LastIndexByte(on, ']') + 1
	if !strings.EqualFold(on[k:], m.from) {
		return s, false
	}
	if on = on[:k] + m.to; quoted || needsQuotes(m.to) {
		on = "'" + strings.ReplaceAll(on, "'", "''") + "'"
	}
	return on + s[i:], true
}

func (m *sheetMove) name(s string) (string, bool) {
	if m.to == "" || !strings.EqualFold(s, m.from) {
		return s, false
	}
	return m.to, true
}

// title is an entry of the list of sheets and names that docProps/app.xml has.
func (m *sheetMove) title(s string) (string, bool) {
	if is, did := m.name(s); did {
		return is, true
	}
	return m.place(s)
}

// relinked is where a sheet was named, for the answer.
type relinked struct {
	formulas map[string]int // in cells, by the sheet they are on
	names    int            // of the workbook, print areas among them
	charts   int
	rules    int  // that colour or check cells
	others   int  // links, drawings, the sources of pivot tables
	texts    int  // formulas that have the name in a text, which stay as they are
	told     bool // some have another result by the name
	shorter  int  // formulas that go through several sheets, and no longer through the one that goes
	short    shortened
}

// shortened are the formulas in cells, and those of the workbook's names, that
// go through fewer sheets than they did: what they came to is another now.
type shortened struct {
	cells []sheetArea
	names map[string]bool // in small letters
}

// relink does m in all parts.
func (b *bookParts) relink(ctx context.Context, m *sheetMove) (*relinked, error) {
	r := &relinked{formulas: map[string]int{}}
	of := map[string]string{}
	for _, s := range b.sheets {
		if s.cells {
			of[b.key(s.part)] = s.name
		}
	}
	for _, name := range docKeys(b.p.files) {
		if ext := strings.ToLower(path.Ext(name)); ext != ".xml" && ext != ".rels" && ext != ".vml" || b.key(name) == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		src, err := b.read(name)
		if err != nil {
			return nil, err
		}
		if p := m.part(src, r, of[name]); p.kept > 0 {
			b.put(name, p.bytes())
		}
	}
	r.told = m.told
	return r, nil
}

// part is a part with m done; on: the sheet whose part it is ("" none's).
func (m *sheetMove) part(src []byte, r *relinked, on string) *partPatch {
	s, p := &cellTags{tagScan: tagScan{b: src}}, &partPatch{b: src}
	text := func(change func(string) (string, bool)) bool {
		m.inText, m.shorter = false, false
		from, to, words := s.text()
		if !words { // (x14:formula1 has its formula in an xm:f)
			return false
		}
		is, did := change(xmlPlain(src[from:to]))
		if did {
			p.putText(from, to, is)
		}
		return did
	}
	attr := func(n *int, change func(string) (string, bool), names ...string) {
		for i := s.at + 1 + len(s.prefix) + len(s.name); ; {
			name, from, to := nextAttr(src[:s.end], i)
			if to == 0 {
				return
			}
			if slices.Contains(names, string(name)) {
				if is, did := change(xmlPlain(src[from:to])); did {
					p.putAttr(from, to, is)
					*n++
				}
			}
			i = to + 1
		}
	}
	count := func(n *int, did bool) {
		if did {
			*n++
		}
	}
	cells, chart, pivot := false, false, false
	shared := map[string]bool{} // the formulas of this sheet that were changed and are other cells' too
	for s.next() {
		if s.closes {
			cells = cells && string(s.name) != "sheetData"
			pivot = pivot && string(s.name) != "pivotSource"
			continue
		}
		switch string(s.name) {
		case "sheetData":
			cells = !s.alone
		case "f":
			if !cells && on != "" {
				count(&r.rules, text(m.formula))
				continue
			} else if !cells {
				chart = text(m.series) || chart
				continue
			}
			si, at := "", xlsxRange{s.c, s.r, s.c, s.r}
			if s.end-s.at > len("<f>") && s.value("t") == "shared" {
				si = s.value("si")
				if ref, ok := rangeRef(s.value("ref")); ok {
					at = xlsxRange{ref[0], ref[1], ref[2], ref[3]}
				}
			}
			did := text(m.formula)
			switch {
			case m.shorter: // (what it has now is no #REF!)
				r.shorter++
				r.short.cells = append(r.short.cells, sheetArea{on, at})
			case did || shared[si]:
				r.formulas[on]++
				shared[si] = si != ""
			}
			count(&r.texts, m.inText)
		case "definedName":
			name := strings.ToLower(s.value("name"))
			if count(&r.names, text(m.formula)); m.shorter {
				if r.short.names == nil {
					r.short.names = map[string]bool{}
				}
				r.short.names[name] = true
			}
		case "formula", "formula1", "formula2":
			count(&r.rules, text(m.formula))
		case "calculatedColumnFormula", "totalsRowFormula", "FmlaLink", "FmlaRange", "FmlaTxbx", "FmlaPict", "FmlaGroup":
			count(&r.others, text(m.formula))
		case "sqref":
			chart = text(m.formula) || chart
		case "cfvo":
			attr(&r.rules, m.formula, "val")
		case "hyperlink":
			attr(&r.others, m.place, "location")
		case "Relationship":
			attr(&r.others, m.linkTarget, "Target")
		case "worksheetSource", "rangeSet", "dataRef":
			attr(&r.others, m.name, "sheet")
		case "sp", "pic", "cxnSp", "graphicFrame":
			attr(&r.others, m.formula, "textlink")
		case "cameraTool":
			attr(&r.others, m.formula, "cellRange")
		case "formControlPr", "controlPr":
			attr(&r.others, m.formula, "fmlaGroup", "fmlaLink", "fmlaRange", "fmlaTxbx", "linkedCell", "listFillRange")
		case "pivotSource":
			pivot = !s.alone
		case "name":
			if pivot {
				chart = text(m.pivotName) || chart
			}
		case "lpstr":
			text(m.title)
		}
	}
	count(&r.charts, chart)
	return p
}

// places says in what a sheet was named: "31 formulas (Summary 31), 2 names,
// 1 chart" ("": in nothing).
func (r *relinked) places(sheets []string) string {
	var on, out []string
	n := 0
	for _, s := range sheets {
		if k := r.formulas[s]; k > 0 {
			on = append(on, fmt.Sprintf("%s %d", s, k))
			n += k
		}
	}
	if n > 0 {
		out = append(out, sheetCount(n, "formula", "formulas")+" ("+strings.Join(on, ", ")+")")
	}
	for _, x := range []struct {
		n         int
		one, many string
	}{{r.names, "defined name", "defined names"}, {r.charts, "chart", "charts"}, {r.rules, "rule that colours or checks cells", "rules that colour or check cells"}, {r.others, "other place", "other places"}} {
		if x.n > 0 {
			out = append(out, sheetCount(x.n, x.one, x.many))
		}
	}
	return strings.Join(out, ", ")
}

func sheetCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
