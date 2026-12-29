// sheet_write_delete.go — a sheet is taken out of a workbook (delete_sheet),
// with whatever belongs to it alone: its charts, tables and comments, the
// names only it knows, the caches of its pivot tables. (What names it
// elsewhere is sheet_write_links.go's.)
package main

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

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
	for _, t := range b.tables(gone.part) {
		m.tables[strings.ToLower(t.name)] = true
	}
	if by := b.slicedBy(&gone); by != "" {
		return nil, fmt.Errorf("the sheet %s can't be deleted here: %s filters what is on it, and Excel would call the workbook damaged. It has to be deleted in Excel, or in another program that knows those", gone.name, by)
	}
	had := b.cachesUsed()
	if err := b.unlist(i); err != nil {
		return nil, err
	}
	// (the order Excel calculates in names the cells of the sheet: it makes that anew)
	if err := b.unlink(func(id, kind string) bool { return id == gone.id || strings.HasSuffix(kind, calcChain) }); err != nil {
		return nil, err
	}
	has := b.cachesUsed()
	if err := b.dropCaches(func(part string) bool { return had[part] && !has[part] }); err != nil {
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
