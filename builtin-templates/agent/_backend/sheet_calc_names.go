// sheet_calc_names.go — what formulas call by a name (D442): the workbook's
// own names, and the columns of its tables (Sales[Amount]). Both are looked
// up when a formula first needs one.
package main

import (
	"encoding/xml"
	"strconv"
	"strings"
)

// sheetNames are a workbook's names, in lower case.
type sheetNames struct {
	defs   map[string][]*definedName
	trees  map[*definedName]*formulaNode // (nil: one that isn't certain)
	tables map[string]*sheetTable
}

// sheetTable is a table: which cells it has, and what its columns are called.
type sheetTable struct {
	sheet       int
	at          rect
	head, total int // rows at its top and at its end that aren't data
	cols        []string
}

// tableField is the part of a table that a formula names.
type tableField struct {
	what     byte
	from, to int // columns, from 0
}

const (
	fieldData byte = 1 << iota
	fieldHead
	fieldTotal
	fieldRow // the row the formula stands in
)

func (k *sheetCalc) named() *sheetNames {
	if k.names != nil {
		return k.names
	}
	n := &sheetNames{defs: map[string][]*definedName{}, trees: map[*definedName]*formulaNode{}, tables: map[string]*sheetTable{}}
	k.names = n
	for i := range k.b.names {
		if d := &k.b.names[i]; d.name != "" {
			low := strings.ToLower(d.name)
			n.defs[low] = append(n.defs[low], d)
		}
	}
	p, err := openOOX(k.ctx, k.data)
	if err != nil {
		return n
	}
	for i, sh := range k.b.sheets {
		if sh.Chart {
			continue
		}
		for _, r := range p.rels(sh.part) {
			if r.External || !strings.HasSuffix(r.Type, "/table") {
				continue
			}
			src, err := p.read(r.Target)
			if err != nil {
				continue
			}
			t, name := &sheetTable{sheet: i, head: 1}, ""
			err = walkXML(k.ctx, xmlText(src), func(w *xmlWalk, se xml.StartElement) error {
				switch {
				case se.Name.Local == "table" && len(w.stack) == 1:
					var ok bool
					if t.at, ok = rangeRef(attr(se, "ref")); ok {
						name = attr(se, "displayName")
					}
					if h := attr(se, "headerRowCount"); h != "" {
						t.head, _ = strconv.Atoi(h)
					}
					t.total, _ = strconv.Atoi(attr(se, "totalsRowCount"))
				case se.Name.Local == "tableColumn":
					t.cols = append(t.cols, cellString(attr(se, "name")))
				}
				return nil
			}, nil, nil)
			if err == nil && name != "" && len(t.cols) == t.at[2]-t.at[0]+1 {
				n.tables[strings.ToLower(name)] = t
			}
		}
	}
	k.spend(1 << 15)
	return n
}

// name is what a name stands for. One whose cells move with the cell it is
// used in has no result: it counts from a cell the file doesn't tell.
func (e *calcEval) name(n *formulaNode) calcVal {
	e.look(64) // (names of names of names, each a thousand times)
	at := e.sheetIndex(e.s)
	if n.on != "" {
		i, ok := e.byName[strings.ToLower(n.on)]
		if !ok {
			return e.lose()
		}
		at = i
	}
	all := e.named()
	var def *definedName
	for _, d := range all.defs[strings.ToLower(n.s)] {
		if d.sheet == at || d.sheet < 0 && def == nil {
			def = d
		}
	}
	if def == nil {
		if t := all.tables[strings.ToLower(n.s)]; t != nil && n.on == "" {
			return e.tablePart(t, tableField{fieldData, 0, len(t.cols) - 1})
		}
		return e.lose()
	}
	t, ok := all.trees[def]
	if !ok {
		if t = parseFormula(def.text); t != nil && !fixedTree(t) {
			t = nil
		}
		all.trees[def] = t
	}
	if t == nil || e.deep > 8 {
		return e.lose()
	}
	was := *e
	e.array, e.dc, e.dr = true, 0, 0
	e.deep++
	v := e.value(t)
	e.array, e.dc, e.dr, e.deep = was.array, was.dc, was.dr, was.deep
	return v
}

func (k *sheetCalc) sheetIndex(s *calcSheet) int {
	for i, x := range k.sheets {
		if x == s {
			return i
		}
	}
	return -1
}

func fixedTree(n *formulaNode) bool {
	if (n.op == foArea || n.op == foSheets) && (n.on == "" || n.fix != fixC1|fixR1|fixC2|fixR2) {
		return false
	}
	for _, x := range n.in {
		if !fixedTree(x) {
			return false
		}
	}
	return true
}

func (e *calcEval) tableArea(n *formulaNode) calcVal {
	if n.table == nil {
		name, inner, _ := strings.Cut(n.s, "[")
		t := e.named().tables[strings.ToLower(name)]
		if t == nil {
			return e.lose()
		}
		f, ok := t.field(strings.TrimSuffix(inner, "]"))
		if !ok {
			return e.lose()
		}
		n.table, n.field = t, f
	}
	return e.tablePart(n.table, n.field)
}

func (e *calcEval) tablePart(t *sheetTable, f tableField) calcVal {
	s := e.sheet(t.sheet)
	if s == nil {
		return e.lose()
	}
	a := calcArea{s, int32(t.at[0] + f.from), 0, int32(t.at[0] + f.to), 0}
	first, last := t.at[1]+t.head, t.at[3]-t.total
	switch {
	case f.what == fieldRow:
		if s != e.s || int(e.r) < first || int(e.r) > last {
			return errV(errValue)
		}
		a.r1, a.r2 = e.r, e.r
		return areaV(a)
	case f.what&fieldHead != 0 && f.what&fieldTotal != 0 && f.what&fieldData == 0:
		return e.lose()
	case f.what&fieldHead != 0:
		if t.head == 0 && f.what&fieldData == 0 {
			return e.lose()
		}
		a.r1, a.r2 = int32(t.at[1]), int32(t.at[1]+t.head-1)
	case f.what&fieldTotal != 0 && f.what&fieldData == 0:
		if t.total == 0 {
			return e.lose()
		}
		a.r1 = int32(last + 1)
	default:
		a.r1 = int32(first)
	}
	if f.what&fieldTotal != 0 {
		a.r2 = int32(t.at[3])
	} else if f.what&fieldData != 0 {
		a.r2 = int32(last)
	}
	if a.r2 < a.r1 {
		return e.lose()
	}
	return areaV(a)
}

// field reads what stands in a table's brackets: Amount, [#All],[Amount], or
// [Qty]:[Price]. In a column's name a ' stands before what else has a meaning.
func (t *sheetTable) field(s string) (f tableField, ok bool) {
	f = tableField{0, 0, len(t.cols) - 1}
	s = strings.TrimSpace(s)
	if s == "" {
		f.what = fieldData
		return f, true
	}
	parts, sep := []string{s}, ""
	if s[0] == '[' {
		parts = nil
		for s != "" {
			n := bracketLen(s)
			if s[0] != '[' || n < 2 || s[n-1] != ']' {
				return f, false
			}
			parts = append(parts, s[1:n-1])
			if s = strings.TrimSpace(s[n:]); s != "" {
				if s[0] != ',' && s[0] != ':' {
					return f, false
				}
				sep += s[:1]
				s = strings.TrimSpace(s[1:])
			}
		}
	}
	cols := 0
	for i, p := range parts {
		if strings.HasPrefix(p, "#") {
			switch strings.ToLower(p) {
			case "#all":
				f.what |= fieldData | fieldHead | fieldTotal
			case "#data":
				f.what |= fieldData
			case "#headers":
				f.what |= fieldHead
			case "#totals":
				f.what |= fieldTotal
			case "#this row":
				f.what |= fieldRow
			default:
				return f, false
			}
			continue
		}
		c := -1
		name := unquoteField(p)
		for k, x := range t.cols {
			if strings.EqualFold(x, name) {
				c = k
			}
		}
		if c < 0 || cols > 1 || cols == 1 && (i > len(sep) || sep[i-1] != ':') {
			return f, false
		}
		if cols == 0 {
			f.from = c
		}
		f.to = c
		cols++
	}
	f.from, f.to = min(f.from, f.to), max(f.from, f.to)
	if f.what == 0 {
		f.what = fieldData
	}
	return f, f.what&fieldRow == 0 || f.what == fieldRow
}

func unquoteField(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
