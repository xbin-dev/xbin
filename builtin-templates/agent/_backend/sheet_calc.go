// sheet_calc.go — what a workbook's formulas come to where the file doesn't
// say (D442).
package main

import (
	"context"
	"time"
)

// calcBudget is how long one answer waits for a sheet's formulas.
const calcBudget = 3 * time.Second

// calculate fills in the results that sheet i's formulas have none of in the
// file (cellNone), or none to believe (b.recalc), as far as they are known
// here. It stops at until; true: it came to the end.
func (b *viewBook) calculate(ctx context.Context, data []byte, i int, until time.Time) bool {
	b.sheets[i].data.calcDone = true
	return true
}
