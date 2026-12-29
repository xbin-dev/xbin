// sheet_room.go — how much of a workbook is held at once (D442). A sheet of a
// million cells takes 80 MB while its formulas are calculated, and a formula
// may refer to twenty of them; the process that reads the workbook has what
// its size asks for (docMem), and ends when it takes more. A result that isn't
// calculated is a small loss, a workbook nobody can read isn't.
package main

import "runtime/debug"

// What a cell takes, in bytes, and what more while formulas read its sheet.
const cellHeld, cellCalc = 56, 24

// fits: there is room for sheet sh beside what is held. As measured, a process
// takes 60 MB, 1.7 times what its sheets count for (a part is garbage, or lies
// empty between what is in use), and 1.6 times its file; a tenth of what it is
// given is left alone.
func (k *sheetCalc) fits(sh *viewSheet) bool {
	most := int64(calcMostLoaded)
	if l := debug.SetMemoryLimit(-1); l < 1<<40 { // (seven tenths of what it is given: docProcMain)
		most = min(most, l*10/7*54/100-36<<20-int64(len(k.data)))
	}
	need := int64(min(sh.xml/16, uint64(viewMaxCells))) * (cellHeld + cellCalc) // (<c><v>1</v></c>)
	if sh.data != nil {
		need = int64(len(sh.data.cells)) * cellCalc
	}
	return int64(k.loaded)+need <= most
}

// hold counts the sheets that are held already, by this calculation or not.
func (k *sheetCalc) hold() {
	for _, sh := range k.b.sheets {
		if sh.data != nil {
			k.loaded += sh.data.size()
		}
	}
}

// makeRoom lets go of the sheets that this calculation hasn't asked for.
func (k *sheetCalc) makeRoom(but *viewSheet) {
	for n, sh := range k.b.sheets {
		if sh.data != nil && sh != but && k.sheets[n] == nil {
			k.loaded -= sh.data.size()
			sh.data = nil
		}
	}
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
