// sheet_write_pivots.go — pivot tables beside a change (sheet_write). They
// are cells with what a program made of a range once, and of a copy of it that
// the workbook has beside them (a cache). Nothing here makes them anew, and
// Excel does only when it is asked: so the answer says which of them are from
// before the change.
package main

import (
	"path"
	"slices"
	"strings"
)

// pivotsBehind says which pivot tables show what was in the cells before.
func (w *sheetWriter) pivotsBehind(p *bookParts, reach *sheetReach) {
	of := map[string][]string{} // by their caches: the sheets they are on
	for _, s := range p.sheets {
		if !s.cells {
			continue
		}
		for _, r := range p.rels(s.part) {
			if r.External || !strings.HasSuffix(r.Type, "/pivotTable") {
				continue
			}
			for _, c := range p.rels(p.key(r.Target)) {
				if k := p.key(c.Target); strings.HasSuffix(c.Type, "/pivotCacheDefinition") && !slices.Contains(of[k], s.name) {
					of[k] = append(of[k], s.name)
				}
			}
		}
	}
	var asked, opened, lost []string
	for _, cache := range docKeys(of) {
		src, err := p.read(cache)
		if err != nil {
			continue
		}
		again := false // Excel makes them anew when it opens the workbook
		for s := (&tagScan{b: src}); s.next() && !s.is("cacheFields"); {
			if s.is("pivotCacheDefinition") {
				again = xmlTrue(s.value("refreshOnLoad"))
			}
			if !s.is("worksheetSource") || s.relID() != "" { // (another workbook's)
				continue
			}
			from := s.value("name")
			if on := s.value("sheet"); on != "" && p.sheet(on) < 0 {
				if w.regrouped {
					lost = append(lost, of[cache]...)
				}
				continue
			} else if from == "" {
				from = sheetPrefix(on, "") + s.value("ref")
			}
			if at, known := reach.reads(from, 0, 0, 0, 0, 0); known && !reach.reached(at) {
				continue
			}
			if again {
				opened = append(opened, of[cache]...)
			} else {
				asked = append(asked, of[cache]...)
			}
		}
	}
	if len(lost) > 0 {
		w.say("the pivot table on %s stays as it is, and can't be refreshed: the sheet it was made of isn't there", strings.Join(lost, " and on "))
	}
	if len(asked) > 0 {
		w.say("the pivot table on %s shows what it was made of before this change, in Excel too, until somebody refreshes it there", strings.Join(asked, " and on "))
	}
	if len(opened) > 0 {
		w.say("the pivot table on %s shows what it was made of before this change until Excel has opened the workbook", strings.Join(opened, " and on "))
	}
}

// slicedBy is what filters a table or a pivot table of a sheet by buttons that
// may stand anywhere ("": nothing does).
func (b *bookParts) slicedBy(s *bookSheet) string {
	tables := map[string]bool{}
	for _, r := range b.rels(s.part) {
		if src, err := b.read(r.Target); err == nil && !r.External && strings.HasSuffix(r.Type, "/table") {
			if t := (&tagScan{b: src}); t.next() {
				tables[t.value("id")] = true
			}
		}
	}
	for _, r := range b.rels(b.main) {
		what := ""
		switch kind := strings.ToLower(path.Base(r.Type)); {
		case r.External:
		case kind == "slicercache":
			what = "a slicer"
		case kind == "timelinecache":
			what = "a timeline"
		}
		if what == "" {
			continue
		}
		src, err := b.read(r.Target)
		if err != nil {
			continue
		}
		for t := (&tagScan{b: src}); t.next(); {
			if t.is("pivotTable") && t.value("tabId") == s.num || t.is("tableSlicerCache") && tables[t.value("tableId")] {
				return what
			}
		}
	}
	return ""
}

// cachesUsed are the caches that the workbook's pivot tables have.
func (b *bookParts) cachesUsed() map[string]bool {
	used := map[string]bool{}
	for part := range b.reached() {
		for _, r := range b.rels(part) {
			if part != b.main && !r.External && strings.HasSuffix(r.Type, "/pivotCacheDefinition") {
				used[b.key(r.Target)] = true
			}
		}
	}
	return used
}

// dropCaches takes caches of pivot tables out of the workbook.
func (b *bookParts) dropCaches(which func(part string) bool) error {
	ids := map[string]bool{}
	for id, r := range b.rels(b.main) {
		if !r.External && strings.HasSuffix(r.Type, "/pivotCacheDefinition") && which(b.key(r.Target)) {
			ids[id] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	src, err := b.read(b.main)
	if err != nil {
		return err
	}
	p, kept, list := &partPatch{b: src}, 0, -1
	for s := (&tagScan{b: src}); s.next(); {
		switch at := s.at; {
		case s.is("pivotCaches"):
			kept, list = 0, len(p.out)+at-p.kept // (where it begins in what is written)
		case s.is("pivotCache"):
			if !ids[s.relID()] {
				kept++
				continue
			}
			s.content()
			p.put(at, s.end, "")
		case s.ends("pivotCaches") && kept == 0 && list >= 0: // (a list of none isn't one)
			p.put(s.end, s.end, "")
			p.out = p.out[:list]
		}
	}
	b.put(b.main, p.bytes())
	return b.unlink(func(id, _ string) bool { return ids[id] })
}
