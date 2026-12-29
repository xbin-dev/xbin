package main

import (
	"context"
	"fmt"
	"testing"
)

// bookSaid is what doc_read says of a workbook.
func bookSaid(t *testing.T, data []byte, sheet, rng string) string {
	t.Helper()
	out, err := readXlsx(context.Background(), data, sheet, rng)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// An order's number is said as the file has it, however long: the 15 digits
// Excel shows of it are another order's. What has a format is what Excel shows.
func TestDocsLongWholeNumbers(t *testing.T) {
	cells := ""
	for i, v := range []string{"4111111111111111", "-1234567890123456", "4.111111111111111E15", "9007199254740991", "9007199254740993", "123456789012345", "1234567890123456.5", "1E+15"} {
		cells += fmt.Sprintf(`<c r="%s"><v>%s</v></c>`, cellName(i+1, 1), v)
	}
	cells += `<c r="I1" s="1"><v>4111111111111111</v></c><c r="J1"><f>A1+1</f></c><c r="K1"><f>NOSUCH(1)</f><v>4111111111111111</v></c>`
	data := bookOf(t, []string{`<sheetData><row r="1">` + cells + `</row></sheetData>`}, numberStyles("#,##0"))
	mustContain(t, "long numbers", bookSaid(t, data, "", ""), "| 1 | 4111111111111111 | -1234567890123456 | 4111111111111111 | 9007199254740991 | 9.00719925474099e+15 | 123456789012345 | 1.23456789012346e+15 | 1000000000000000 "+
		"| 4,111,111,111,111,110 | 4.11111111111111e+15 | 4111111111111111 |")
}
