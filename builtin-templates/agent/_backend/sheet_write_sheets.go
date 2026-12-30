// sheet_write_sheets.go — the sheets of a workbook (sheet_write): one comes
// (add_sheet, or an op that names one there isn't), gets another name
// (rename_sheet) or goes (delete_sheet). What names a sheet elsewhere in the
// workbook is sheet_write_links.go's.
package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

// newSheet adds a sheet. A new workbook has one already, which nobody asked
// for: that one gets the name (named).
func (w *sheetWriter) newSheet(name string) (named bool, err error) {
	if err := sheetNameWrong(name); err != nil {
		return false, err
	}
	if named = w.unasked; named {
		w.first = w.cur
		err = w.f.SetSheetName(w.cur, name)
	} else if w.f != nil && addsSheets(w.f) {
		_, err = w.f.NewSheet(name)
		w.did.book = append(w.did.book, "sheets")
	} else if p, e := w.asParts(); e != nil {
		err = e
	} else {
		err = p.addSheet(name)
	}
	if err != nil {
		return false, err
	}
	w.regrouped = w.regrouped || !named
	w.cur, w.unasked = name, false
	return named, nil
}

// addsSheets: excelize can add one. It gives its part a number by those of
// the sheets, and another sheet's may have that; and it takes the workbook to
// be where most have it.
func addsSheets(f *excelize.File) bool {
	n := 0
	for _, s := range f.WorkBook.Sheets.Sheet {
		n = max(n, s.SheetID)
	}
	part, taken := fmt.Sprintf("xl/worksheets/sheet%d.xml", n+1), false
	is := func(name, _ any) bool {
		taken = taken || strings.EqualFold(name.(string), part)
		return !taken
	}
	f.Pkg.Range(is)
	f.Sheet.Range(is)
	_, usual := f.Pkg.Load("xl/workbook.xml")
	return usual && !taken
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
	if have == "" && w.first != "" && strings.EqualFold(from, w.first) { // (one that was thought to be there beside those that were added)
		return w.addSheet(&sheetOp{Name: to})
	}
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
	w.told = w.told || r.told
	for _, l := range [][]sheetArea{w.wrote, w.short.cells} {
		for i := range l {
			if l[i].sheet == have {
				l[i].sheet = to
			}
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
	case have == "" && w.first != "" && strings.EqualFold(name, w.first):
		w.say("there is no sheet %s to delete: the first sheet that was named is the first there is", w.first)
		return nil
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
	w.short.cells = append(w.short.cells, r.short.cells...)
	for name := range r.short.names {
		if w.short.names == nil {
			w.short.names = map[string]bool{}
		}
		w.short.names[name] = true
	}
	here := func(a sheetArea) bool { return a.sheet == have }
	w.wrote, w.short.cells = slices.DeleteFunc(w.wrote, here), slices.DeleteFunc(w.short.cells, here)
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
			x := bookSheet{name: s.value("name"), num: s.value("sheetId"), id: s.relID(), hidden: strings.Contains(strings.ToLower(s.value("state")), "hidden")}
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

// addSheet adds an empty sheet after the others.
func (b *bookParts) addSheet(name string) error {
	part := ""
	for n := len(b.sheets) + 1; part == "" || b.key(part) != ""; n++ {
		part = fmt.Sprintf("xl/worksheets/sheet%d.xml", n)
	}
	id, err := b.add(part, "/worksheet", "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml", []byte(`<worksheet xmlns="`+ooxMain+`"><sheetData/></worksheet>`))
	if err != nil {
		return err
	}
	src, err := b.read(b.main)
	if err != nil {
		return err
	}
	p, n := &partPatch{b: src}, 0
	for s, in := (&tagScan{b: src}), false; s.next(); {
		switch {
		case s.ends("sheets"):
			p.put(s.at, s.at, `<`+string(s.prefix)+`sheet name="`+xmlAttrMarks.Replace(name)+`" sheetId="`+strconv.Itoa(n+1)+`" r:id="`+id+`" xmlns:r="`+ooxRels+`"/>`)
			in = false
		case s.is("sheets"):
			in = true
		case in && s.is("sheet"):
			k, _ := strconv.Atoi(s.value("sheetId"))
			n = max(n, k)
		}
	}
	b.put(b.main, p.bytes())
	b.sheets = append(b.sheets, bookSheet{name: name, num: strconv.Itoa(n + 1), part: part, id: id, cells: true})
	return nil
}
