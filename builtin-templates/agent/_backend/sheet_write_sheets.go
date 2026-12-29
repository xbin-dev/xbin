// sheet_write_sheets.go — the sheets of a workbook (sheet_write): one comes
// (add_sheet, or an op that names one there isn't), gets another name
// (rename_sheet) or goes (delete_sheet).
package main

import (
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
	f, err := w.excel()
	if err != nil {
		return err
	}
	if err := f.SetSheetName(have, to); err != nil {
		return err
	}
	w.unasked, w.regrouped = false, w.regrouped || !w.unasked
	st := w.state(have)
	w.states[strings.ToLower(to)] = st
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
	w.say("renamed sheet %s → %s", have, to)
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
	f, err := w.excel()
	if err != nil {
		return err
	}
	if err := f.DeleteSheet(have); err != nil {
		return err
	}
	w.wrote = slices.DeleteFunc(w.wrote, func(a sheetArea) bool { return a.sheet == have })
	w.formulas = slices.DeleteFunc(w.formulas, func(c sheetCell) bool { return c.sheet == have })
	w.unasked, w.regrouped = false, true
	if w.cur == have {
		w.cur = f.GetSheetName(f.GetActiveSheetIndex())
	}
	w.say("deleted sheet %s", have)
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

// opensAt notes the sheet that ops are meant for that name none: the one the
// workbook opens at, or another where that has no cells.
func (b *bookParts) opensAt(i int) {
	if i < 0 || i >= len(b.sheets) || !b.sheets[i].cells {
		i = max(0, slices.IndexFunc(b.sheets, func(s bookSheet) bool { return s.cells && !s.hidden }))
	}
	b.opens = i
}
