// sheet_write_tables.go — the tables on a sheet (sheet_write). A table's
// columns are called what stands in its header row, and its part has the names
// too: where the two differ Excel calls the workbook damaged. So a header that
// is written is a text, the table has it as its column's name, and what names
// the column by the old one (Sales[Qty]) has the new one, as in Excel.
package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// bookTable is a table, by its part.
type bookTable struct {
	part, name string
	on         xlsxRange
	head       int // rows of its header
	total      int // and of its totals
	cols       []string
}

// tables are those on a sheet.
func (b *bookParts) tables(sheetPart string) (out []*bookTable) {
	for _, r := range b.rels(sheetPart) {
		if r.External || !strings.HasSuffix(r.Type, "/table") {
			continue
		}
		src, err := b.read(r.Target)
		if err != nil {
			continue
		}
		t := &bookTable{part: b.key(r.Target), head: 1}
		for s := (&tagScan{b: src}); s.next(); {
			switch {
			case s.is("table") && t.name == "":
				t.name = orStr(s.value("displayName"), s.value("name"))
				if m, ok := rangeRef(s.value("ref")); ok {
					t.on = xlsxRange{m[0], m[1], m[2], m[3]}
				}
				if s.value("headerRowCount") == "0" {
					t.head = 0
				}
				t.total, _ = strconv.Atoi(s.value("totalsRowCount"))
			case s.is("tableColumn"):
				t.cols = append(t.cols, cellString(s.value("name")))
			}
		}
		if t.name != "" && t.on.c1 > 0 && len(t.cols) == t.on.c2-t.on.c1+1 {
			out = append(out, t)
		}
	}
	return out
}

// headOf is the table whose header a cell is in (nil: none's).
func (st *sheetState) headOf(c, r int) *bookTable {
	for _, t := range st.tables {
		if t.head > 0 && r == t.on.r1 && t.on.has(c, r) {
			return t
		}
	}
	return nil
}

// tableWith is a table that has some of these cells (nil: none).
func (st *sheetState) tableWith(at xlsxRange) *bookTable {
	for _, t := range st.tables {
		if t.on.meets(at) {
			return t
		}
	}
	return nil
}

// below is the table that ends right above some of these cells (nil: none).
// Excel makes a table longer when somebody types there.
func (st *sheetState) below(at xlsxRange) *bookTable {
	for _, t := range st.tables {
		if at.r1 == t.on.r2+1 && t.total == 0 && at.c1 <= t.on.c2 && at.c2 >= t.on.c1 {
			return t
		}
	}
	return nil
}

// ownTable gives a formula in a table's cell the table's name where Excel lets
// it do without: [@Qty] is Sales[@Qty], which has to be in a file.
func (st *sheetState) ownTable(c, r int, fx string) string {
	t := st.tableWith(xlsxRange{c, r, c, r})
	if t == nil || !strings.Contains(fx, "[") {
		return fx
	}
	var out strings.Builder
	for _, p := range splitFormula(fx) {
		if columnAlone(p) {
			out.WriteString(t.name)
		}
		out.WriteString(p.s)
	}
	return out.String()
}

// columnAlone: a piece is [@Qty], or [Qty], without a table's name.
func columnAlone(p formulaPiece) bool { return p.kind == ftOther && len(p.s) > 2 && p.s[0] == '[' }

// headGiven is what a header is to be called, given a value for its cell.
func (t *bookTable) headGiven(cell string, v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		s = fmt.Sprint(v)
	}
	if formulaGiven(s) != "" {
		return "", fmt.Errorf("%s is the head of a column of the table %s: it has to be a text, not a formula", cell, t.name)
	}
	return s, nil
}

// renameColumns gives the tables of the sheets that were written the names
// their headers have now.
func (w *sheetWriter) renameColumns(ctx context.Context, b *viewBook, p *bookParts, data []byte) (bool, error) {
	changed := map[string]map[string]string{} // by table: a column's old name in small letters, and its new one
	for _, sh := range b.sheets {
		wrote := false
		for _, a := range w.wrote {
			wrote = wrote || strings.EqualFold(a.sheet, sh.Name)
		}
		if !wrote || sh.Chart {
			continue
		}
		tables := p.tables(sh.part)
		if len(tables) == 0 || b.readSheet(ctx, data, sh) != nil {
			continue
		}
		for _, t := range tables {
			now, seen := append([]string(nil), t.cols...), map[string]bool{}
			for i := range now {
				if c := sh.data.at(t.on.c1+i, t.on.r1); t.head > 0 && c != nil && c.kind == cellText && c.v != "" {
					now[i] = c.v
				}
				if low := strings.ToLower(now[i]); seen[low] {
					return false, fmt.Errorf("the table %s would have two columns called %q", t.name, now[i])
				} else if seen[low] = true; now[i] != t.cols[i] {
					if changed[strings.ToLower(t.name)] == nil {
						changed[strings.ToLower(t.name)] = map[string]string{}
					}
					changed[strings.ToLower(t.name)][strings.ToLower(t.cols[i])] = now[i]
				}
			}
			src, err := p.read(t.part)
			if err != nil {
				return false, err
			}
			p.put(t.part, t.withColumns(src, now, func(i int) (total string, is bool) {
				at := xlsxRange{t.on.c1 + i, t.on.r2, t.on.c1 + i, t.on.r2}
				if t.total == 0 || !slices.ContainsFunc(w.wrote, func(a sheetArea) bool { return strings.EqualFold(a.sheet, sh.Name) && a.meets(at) }) {
					return "", false
				}
				c := sh.data.at(at.c1, at.r1)
				if c == nil {
					return "", true
				} else if c.f > 0 {
					return "=" + sh.data.formulas[c.f-1].text, true
				}
				return c.v, true
			}))
		}
	}
	if len(changed) == 0 {
		return false, nil
	}
	_, err := p.relink(ctx, &sheetMove{columns: changed})
	return true, err
}

// withColumns is a table's part with the names its columns have now, and what
// its totals row has: a table says that too, and Excel goes by it. total is
// what was written there under a column, a formula with its =.
func (t *bookTable) withColumns(src []byte, now []string, total func(i int) (string, bool)) []byte {
	p := &partPatch{b: src}
	i, anew, formula := -1, false, "" // the column, its total is another, and what of that isn't there yet
	for s := (&tagScan{b: src}); s.next(); {
		switch {
		case s.is("tableColumn"):
			i++
			var to []string
			if now[i] != t.cols[i] {
				to = append(to, "name", headText(now[i]))
			}
			is, ok := total(i)
			if anew, formula = ok, ""; ok {
				adds, label := noAttr, noAttr
				if f, a := strings.CutPrefix(is, "="); a {
					adds, formula = "custom", "<"+string(s.prefix)+"totalsRowFormula>"+xmlTextMarks.Replace(f)+"</"+string(s.prefix)+"totalsRowFormula>"
				} else if is != "" {
					label = headText(is)
				}
				to = append(to, "totalsRowFunction", adds, "totalsRowLabel", label)
			}
			if s.set(p, to...); s.alone && formula != "" {
				p.put(s.end-2, s.end, ">"+formula+"</"+string(s.prefix)+"tableColumn>")
				formula = ""
			}
		case anew && s.is("totalsRowFormula"):
			at := s.at
			s.content()
			p.put(at, s.end, "")
		case formula != "" && (s.is("xmlColumnPr") || s.is("extLst") || s.ends("tableColumn")):
			p.put(s.at, s.at, formula)
			formula = ""
		}
	}
	return p.bytes()
}

// headText is a header's text as a table has it.
func headText(s string) string { return strings.ReplaceAll(filedText(s), "\n", "_x000a_") }

// field is Sales[Qty], or Sales[[#This Row],[Qty]:[Price]], with the names its
// columns have now.
func (m *sheetMove) field(s string) (string, bool) {
	name, inner, ok := strings.Cut(s, "[")
	now := m.columns[strings.ToLower(name)]
	if !ok || now == nil {
		return s, false
	}
	did := false
	is := func(col string) string {
		if to, ok := now[strings.ToLower(unquoteField(col))]; ok {
			did = true
			return quoteField(to)
		}
		return col
	}
	inner = strings.TrimSuffix(inner, "]")
	if !strings.HasPrefix(strings.TrimSpace(inner), "[") {
		if strings.HasPrefix(inner, "#") {
			return s, false
		}
		if inner = is(inner); did && strings.ContainsAny(inner, "\t\n\r,:.[]#'\"{}$^&*+=-><(/@") {
			inner = "[" + inner + "]" // (what means something else in there)
		}
		return name + "[" + inner + "]", did
	}
	var out strings.Builder
	for inner != "" {
		i := strings.IndexByte(inner, '[')
		if i < 0 {
			break
		}
		n := bracketLen(inner[i:])
		out.WriteString(inner[:i])
		if col := strings.TrimSuffix(inner[i+1:i+n], "]"); strings.HasPrefix(col, "#") {
			out.WriteString("[" + col + "]")
		} else {
			out.WriteString("[" + is(col) + "]")
		}
		inner = inner[i+n:]
	}
	return name + "[" + out.String() + inner + "]", did
}

var fieldMarks = strings.NewReplacer("'", "''", "[", "'[", "]", "']", "#", "'#", "@", "'@")

func quoteField(s string) string { return fieldMarks.Replace(s) }
