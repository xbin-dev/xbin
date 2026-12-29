// sheet_write_sheets.go — the sheets of a workbook (sheet_write): one comes
// (add_sheet, or an op that names one there isn't), gets another name
// (rename_sheet) or goes (delete_sheet). What names a sheet elsewhere in the
// workbook is sheet_write_links.go's.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// newSheet adds a sheet. A new workbook has one already, which nobody asked
// for: that one gets the name (named).
func (w *sheetWriter) newSheet(name string) (named bool, err error) {
	if err := sheetNameWrong(name); err != nil {
		return false, err
	}
	f, err := w.excel()
	if err != nil {
		return false, err
	}
	if named = w.unasked; named {
		err = f.SetSheetName(w.cur, name)
	} else if _, err = f.NewSheet(name); err == nil {
		w.regrouped = true
	}
	if err != nil {
		return false, err
	}
	w.cur, w.unasked = name, false
	return named, nil
}

func (w *sheetWriter) addSheet(op *sheetOp) error {
	name := orStr(op.Name, op.Sheet)
	if name == "" {
		return fmt.Errorf("add_sheet needs name")
	}
	if have := w.named(name); have != "" {
		if !w.unasked {
			w.say("sheet %s is there already: it stays as it is", have)
		} else {
			w.say("added sheet %s", have)
		}
		w.cur, w.unasked = have, false
		return nil
	}
	if _, err := w.newSheet(name); err != nil {
		return err
	}
	w.say("added sheet %s", name)
	return nil
}

// noSheet says that a sheet isn't there, and which are.
func (w *sheetWriter) noSheet(name string) error {
	return fmt.Errorf("there is no sheet %q (sheets: %s)", name, strings.Join(w.sheets(), ", "))
}

func (w *sheetWriter) renameSheet(op *sheetOp) error {
	from, to := orStr(op.From, orStr(op.Sheet, w.cur)), orStr(op.To, op.Name)
	have := w.named(from)
	if have == "" {
		return w.noSheet(from)
	}
	if err := sheetNameWrong(to); err != nil {
		return err
	}
	if other := w.named(to); other != "" && other != have {
		return fmt.Errorf("there is a sheet %q already", other)
	}
	if to == have {
		w.say("sheet %s has that name already", have)
		return nil
	}
	if strings.EqualFold(w.cur, have) {
		w.cur = to
	}
	if w.unasked { // (nothing is on it, so nothing names it)
		w.unasked = false
		w.say("renamed sheet %s → %s", have, to)
		return w.f.SetSheetName(have, to)
	}
	p, err := w.asParts()
	if err != nil {
		return err
	}
	r, err := p.rename(w.ctx, have, to)
	if err != nil {
		return err
	}
	w.indirect = w.indirect || r.indirect // (which has another result now, or none)
	for i := range w.wrote {
		if w.wrote[i].sheet == have {
			w.wrote[i].sheet = to
		}
	}
	for i := range w.formulas {
		if w.formulas[i].sheet == have {
			w.formulas[i].sheet = to
		}
	}
	said := ""
	if s := r.places(p.names()); s != "" {
		said = ", also in " + s
	}
	if r.texts > 0 {
		said += fmt.Sprintf("; %s the old name in a text (INDIRECT, HYPERLINK), which stays as it is, as in Excel", sheetCount(r.texts, "formula has", "formulas have"))
	}
	w.say("renamed sheet %s → %s%s", have, to, said)
	return nil
}

func (w *sheetWriter) deleteSheet(op *sheetOp) error {
	name := orStr(op.Name, op.Sheet)
	have := w.named(name)
	switch {
	case name == "":
		return fmt.Errorf("delete_sheet needs name")
	case have == "":
		return w.noSheet(name)
	case len(w.sheets()) <= 1:
		return fmt.Errorf("a workbook keeps at least one sheet")
	}
	p, err := w.asParts()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(p.sheets, func(s bookSheet) bool { return !s.hidden && s.name != have }) {
		return fmt.Errorf("the sheets that would be left are all hidden: a workbook keeps one that can be seen")
	}
	r, err := p.remove(w.ctx, have)
	if err != nil {
		return err
	}
	w.wrote = slices.DeleteFunc(w.wrote, func(a sheetArea) bool { return a.sheet == have })
	w.formulas = slices.DeleteFunc(w.formulas, func(c sheetCell) bool { return c.sheet == have })
	w.unasked, w.regrouped = false, true
	if w.cur == have {
		w.cur = p.sheets[p.opens].name
	}
	said := ""
	if s := r.places(p.names()); s != "" {
		said = ": what referred to it is #REF! now, " + s
	}
	if r.shorter > 0 {
		said += fmt.Sprintf("; %s through several sheets without it now", sheetCount(r.shorter, "formula goes", "formulas go"))
	}
	if r.texts > 0 {
		said += fmt.Sprintf("; %s its name in a text (INDIRECT, HYPERLINK)", sheetCount(r.texts, "formula has", "formulas have"))
	}
	w.say("deleted sheet %s%s", have, said)
	return nil
}

// --- in the parts -----------------------------------------------------------------------

var errSheetStrict = errors.New("the workbook is saved as Strict Open XML, a kind that can't be changed here: it has to be saved as an ordinary Excel workbook (.xlsx) first")

// openParts opens a workbook's package to change its parts.
func openParts(ctx context.Context, data []byte) (*bookParts, error) {
	p, err := openOOX(ctx, data)
	if err != nil {
		return nil, err
	}
	b := &bookParts{p: p, data: data, main: "xl/workbook.xml", set: map[string][]byte{}}
	for _, r := range b.rels("") {
		if strings.HasSuffix(r.Type, "/officeDocument") && !r.External {
			b.main = r.Target
		}
	}
	src, err := b.read(b.main)
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(src), "http://purl.oclc.org/ooxml/spreadsheetml/main") {
		return nil, errSheetStrict
	}
	rels, opens := b.rels(b.main), 0
	for s, in := (&tagScan{b: src}), false; s.next(); {
		switch {
		case s.is("workbookView"):
			opens, _ = strconv.Atoi(s.value("activeTab"))
		case string(s.name) == "sheets":
			in = !s.closes && !s.alone
		case in && s.is("sheet"):
			x := bookSheet{name: s.value("name"), id: s.relID(), hidden: strings.Contains(strings.ToLower(s.value("state")), "hidden")}
			if r, ok := rels[x.id]; ok && !r.External {
				x.part, x.cells = r.Target, strings.HasSuffix(r.Type, "/worksheet")
			}
			b.sheets = append(b.sheets, x)
		}
	}
	b.opensAt(opens)
	return b, nil
}

// sheetNameWrong is why Excel wouldn't take a name for a sheet.
func sheetNameWrong(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("a sheet needs a name")
	case len(utf16.Encode([]rune(name))) > 31:
		return fmt.Errorf("%q is too long for a sheet's name: at most 31 characters", name)
	case strings.ContainsAny(name, `:\/?*[]`):
		return fmt.Errorf(`%q can't be a sheet's name: it has one of : \ / ? * [ ]`, name)
	case strings.HasPrefix(name, "'") || strings.HasSuffix(name, "'"):
		return fmt.Errorf("%q can't be a sheet's name: it begins or ends with an apostrophe", name)
	case strings.EqualFold(name, "History"):
		return fmt.Errorf("Excel keeps the name History for itself")
	}
	return nil
}

// rename gives a sheet another name.
func (b *bookParts) rename(ctx context.Context, from, to string) (*relinked, error) {
	i := b.sheet(from)
	r, err := b.relink(ctx, &sheetMove{from: b.sheets[i].name, to: to})
	if err != nil {
		return nil, err
	}
	src, err := b.read(b.main)
	if err != nil {
		return nil, err
	}
	p := &partPatch{b: src}
	for s, n, in := (&tagScan{b: src}), -1, false; s.next(); {
		if string(s.name) == "sheets" {
			in = !s.closes
		} else if in && s.is("sheet") {
			if n++; n == i {
				if from, end := s.attr("name"); end > 0 {
					p.putAttr(from, end, to)
				}
			}
		}
	}
	b.put(b.main, p.bytes())
	r.formulas[to], r.formulas[b.sheets[i].name] = r.formulas[b.sheets[i].name], 0
	b.sheets[i].name = to
	return r, nil
}

// remove takes a sheet out, with whatever belongs to it alone: its charts,
// its tables, its comments.
func (b *bookParts) remove(ctx context.Context, name string) (*relinked, error) {
	i := b.sheet(name)
	gone := b.sheets[i]
	m := &sheetMove{from: gone.name, tables: map[string]bool{}}
	for _, s := range b.sheets {
		if s.cells {
			m.order = append(m.order, s.name)
		}
	}
	for _, r := range b.rels(gone.part) {
		if src, _ := b.read(r.Target); !r.External && strings.HasSuffix(r.Type, "/table") {
			if s := (&tagScan{b: src}); s.next() && s.is("table") {
				m.tables[strings.ToLower(s.value("displayName"))] = true
			}
		}
	}
	if err := b.unlist(i); err != nil {
		return nil, err
	}
	// (the order Excel calculates in names the cells of the sheet: it makes that anew)
	if err := b.unlink(func(id, kind string) bool { return id == gone.id || strings.HasSuffix(kind, calcChain) }); err != nil {
		return nil, err
	}
	return b.relink(ctx, m)
}

const calcChain = "/calcChain"

// unlink takes relationships of the workbook's own part away, and whatever
// nothing leads to then.
func (b *bookParts) unlink(which func(id, kind string) bool) error {
	rels := relsOf(b.main)
	src, err := b.read(rels)
	if err != nil {
		return err
	}
	p := &partPatch{b: src}
	for s := (&tagScan{b: src}); s.next(); {
		if at := s.at; s.is("Relationship") && which(s.value("Id"), s.value("Type")) {
			s.content()
			p.put(at, s.end, "")
		}
	}
	if p.kept == 0 {
		return nil
	}
	had := b.reached()
	b.put(rels, p.bytes())
	has := b.reached()
	left := map[string]bool{}
	for part := range had {
		if !has[part] {
			left["/"+strings.ToLower(part)] = true
			if k := b.key(relsOf(part)); k != "" {
				b.set[k] = nil
			}
			b.set[part] = nil
		}
	}
	const types = "[Content_Types].xml"
	if src, err = b.read(types); err != nil {
		return err
	}
	p = &partPatch{b: src}
	for s := (&tagScan{b: src}); s.next(); {
		if at := s.at; s.is("Override") && left[strings.ToLower(s.value("PartName"))] {
			s.content()
			p.put(at, s.end, "")
		}
	}
	b.put(types, p.bytes())
	return nil
}

// reached are the parts that the relationships lead to, from the package's own
// on.
func (b *bookParts) reached() map[string]bool {
	out := map[string]bool{}
	for next := []string{""}; len(next) > 0; {
		part := next[0]
		next = next[1:]
		for _, r := range b.rels(part) {
			if k := b.key(r.Target); !r.External && k != "" && !out[k] {
				out[k] = true
				next = append(next, k)
			}
		}
	}
	return out
}

// unlist takes sheet i out of the workbook's own part: its entry, the names
// only it knows, and its number out of what counts the sheets.
func (b *bookParts) unlist(i int) error {
	src, err := b.read(b.main)
	if err != nil {
		return err
	}
	p := &partPatch{b: src}
	opens, kept, list := 0, 0, 0 // which sheet it opens at; how many names stay; where their list begins
	for s, n, in := (&tagScan{b: src}), -1, false; s.next(); {
		at := s.at
		switch {
		case s.is("workbookView"):
			if opens, _ = strconv.Atoi(s.value("activeTab")); opens >= i {
				opens = b.opensNext(opens, i)
			}
			s.set(p, "activeTab", strconv.Itoa(opens), "firstSheet", "0")
		case string(s.name) == "sheets":
			in = !s.closes
		case in && s.is("sheet"):
			if n++; n == i {
				s.content()
				p.put(at, s.end, "")
			}
		case s.is("definedNames"):
			list = at
		case s.is("definedName"):
			from, to := s.attr("localSheetId")
			switch k, err := strconv.Atoi(string(src[from:to])); {
			case to == 0 || err != nil || k < i:
				kept++
			case k == i:
				s.content()
				p.put(at, s.end, "")
			default:
				p.putAttr(from, to, strconv.Itoa(k-1))
				kept++
			}
		case s.ends("definedNames") && kept == 0 && p.kept > list: // (a list of none isn't one)
			if k := bytes.LastIndex(p.out, []byte("<"+string(s.prefix)+"definedNames")); k >= 0 {
				p.out, p.kept = p.out[:k], s.end
			}
		}
	}
	b.put(b.main, p.bytes())
	b.sheets = slices.Delete(b.sheets, i, i+1)
	err = b.showSheet(opens)
	b.opensAt(opens)
	return err
}

// opensAt notes the sheet that ops are meant for that name none: the one the
// workbook opens at, or another where that has no cells.
func (b *bookParts) opensAt(i int) {
	if i < 0 || i >= len(b.sheets) || !b.sheets[i].cells {
		i = max(0, slices.IndexFunc(b.sheets, func(s bookSheet) bool { return s.cells && !s.hidden }))
	}
	b.opens = i
}

// opensNext is which sheet a workbook opens at once sheet gone is out of it,
// counted without it.
func (b *bookParts) opensNext(opens, gone int) int {
	if opens != gone {
		return opens - 1
	}
	for _, i := range []int{1, -1} {
		for k := gone + i; k >= 0 && k < len(b.sheets); k += i {
			if !b.sheets[k].hidden {
				if k > gone {
					k--
				}
				return k
			}
		}
	}
	return 0
}

// showSheet marks sheet i as the one that is selected: there may be no other.
func (b *bookParts) showSheet(i int) error {
	if i >= len(b.sheets) || !b.sheets[i].cells {
		return nil
	}
	src, err := b.read(b.sheets[i].part)
	if err != nil {
		return err
	}
	for s := (&tagScan{b: src}); s.next() && string(s.name) != "sheetData"; {
		if s.is("sheetView") {
			p := &partPatch{b: src}
			s.set(p, "tabSelected", "1")
			b.put(b.key(b.sheets[i].part), p.bytes())
			break
		}
	}
	return nil
}
