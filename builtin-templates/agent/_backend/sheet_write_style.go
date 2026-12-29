// sheet_write_style.go — how cells look (sheet_write): style, width, height,
// freeze and filter.
package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const xlsxMaxStyled = 1_000_000 // cells one op may give a look, or merge

var errTooManyStyled = fmt.Errorf("at most %d cells at a time", xlsxMaxStyled)

func hexOf(s string) string {
	if m := hexColorRE.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

func (w *sheetWriter) style(f *excelize.File, sheet string, op *sheetOp) error {
	r, err := parseRange(orStr(op.Range, op.Cell))
	if err != nil {
		return err
	}
	if r.cells() > xlsxMaxStyled {
		return errTooManyStyled
	}
	st := &excelize.Style{}
	if op.Bold != nil || op.Italic != nil || op.Color != "" || op.Size > 0 {
		st.Font = &excelize.Font{Color: hexOf(op.Color)}
		if op.Bold != nil {
			st.Font.Bold = *op.Bold
		}
		if op.Italic != nil {
			st.Font.Italic = *op.Italic
		}
		if op.Size > 0 && op.Size <= 96 {
			st.Font.Size = op.Size
		}
	}
	if h := hexOf(op.Fill); h != "" {
		st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{h}}
	}
	if op.NumFmt != "" {
		nf := soundFormat(op.NumFmt)
		st.CustomNumFmt = &nf
	}
	if op.Align != "" || (op.Wrap != nil && *op.Wrap) {
		st.Alignment = &excelize.Alignment{Horizontal: strings.ToLower(op.Align), WrapText: op.Wrap != nil && *op.Wrap}
	}
	if op.Border != nil && *op.Border {
		for _, side := range []string{"left", "right", "top", "bottom"} {
			st.Border = append(st.Border, excelize.Border{Type: side, Color: "CDD0D8", Style: 1})
		}
	}
	id, err := f.NewStyle(st)
	if err != nil {
		return err
	}
	if err := f.SetCellStyle(sheet, cellName(r.c1, r.r1), cellName(r.c2, r.r2), id); err != nil {
		return err
	}
	w.say("styled %s!%s:%s", sheet, cellName(r.c1, r.r1), cellName(r.c2, r.r2))
	return nil
}

func (w *sheetWriter) width(f *excelize.File, sheet string, op *sheetOp) error {
	a, b, _ := strings.Cut(strings.ToUpper(orStr(op.Cols, op.Range)), ":")
	b = orStr(b, a)
	if err := f.SetColWidth(sheet, a, b, math.Max(1, math.Min(op.Width, 255))); err != nil {
		return err
	}
	w.say("width %s:%s = %g", a, b, op.Width)
	return nil
}

func (w *sheetWriter) height(f *excelize.File, sheet string, op *sheetOp) error {
	a, b, _ := strings.Cut(orStr(op.Rows, op.Range), ":")
	r1, err1 := strconv.Atoi(strings.TrimSpace(a))
	r2, err2 := strconv.Atoi(strings.TrimSpace(orStr(b, a)))
	if err1 != nil || err2 != nil {
		return fmt.Errorf("rows like \"1:3\"")
	}
	for r := min(r1, r2); r <= max(r1, r2) && r-min(r1, r2) < 10000; r++ {
		if err := f.SetRowHeight(sheet, r, math.Max(1, math.Min(op.Height, 409))); err != nil {
			return err
		}
	}
	w.say("height rows %s = %g", orStr(op.Rows, op.Range), op.Height)
	return nil
}

func (w *sheetWriter) freeze(f *excelize.File, sheet string, op *sheetOp) error {
	c, r, err := excelize.CellNameToCoordinates(strings.ToUpper(orStr(op.Cell, "A2")))
	if err != nil {
		return err
	}
	pane := "bottomLeft"
	if c > 1 && r > 1 {
		pane = "bottomRight"
	} else if c > 1 {
		pane = "topRight"
	}
	if err := f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: c - 1, YSplit: r - 1, TopLeftCell: cellName(c, r), ActivePane: pane}); err != nil {
		return err
	}
	w.say("froze above/left of %s", cellName(c, r))
	return nil
}

func (w *sheetWriter) filter(f *excelize.File, sheet string, op *sheetOp) error {
	at, err := parseRange(op.Range)
	if err != nil {
		return err
	}
	if err := f.AutoFilter(sheet, cellName(at.c1, at.r1)+":"+cellName(at.c2, at.r2), nil); err != nil {
		return err
	}
	w.say("filter on %s", op.Range)
	return nil
}
