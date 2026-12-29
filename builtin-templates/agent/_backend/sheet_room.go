// sheet_room.go — how much of a workbook is held at once (D442). A sheet of a
// million cells takes 80 MB while its formulas are calculated, and a formula
// may refer to twenty of them; the process that reads the workbook has what
// its size asks for (docMem), and ends when it takes more. A result that isn't
// calculated is a small loss, a workbook nobody can read isn't.
package main

import "runtime/debug"

const cellHeld = 80 // bytes a cell takes, with what its sheet's formulas are calculated with

// fits: there is room for sheet sh beside what a calculation has read. As
// measured, a process takes 60 MB, 1.7 times what its sheets count for (a part
// is garbage, or lies empty between what is in use), and 1.6 times its file; a
// tenth of what it is given is left alone.
func (k *sheetCalc) fits(sh *viewSheet) bool {
	most := int64(calcMostLoaded)
	if l := debug.SetMemoryLimit(-1); l < 1<<40 { // (seven tenths of what it is given: docProcMain)
		most = min(most, l*10/7*54/100-36<<20-int64(len(k.data)))
	}
	return int64(k.loaded)+int64(min(sh.xml/16, uint64(viewMaxCells)))*cellHeld <= most // (<c><v>1</v></c>)
}

// letGo lets go of the large sheets that were read, once one of them has been
// said. A formula further on that needs one has it read again.
func (b *viewBook) letGo() {
	for _, sh := range b.sheets {
		if sh.data != nil && sh.data.size() > 32<<20 {
			b.room, sh.data = sh.data.cells, nil
		}
	}
}

// roomFor is an empty list with room for n cells: that of a sheet that was let
// go of, where it is large enough. (New ones of 48 MB each find no place among
// what is in use, and take a process past its memory with a third of it empty.)
func (b *viewBook) roomFor(n int) []viewCell {
	l := b.room
	if b.room = nil; cap(l) < n {
		return make([]viewCell, 0, n)
	}
	clear(l[:cap(l)])
	return l[:0]
}
