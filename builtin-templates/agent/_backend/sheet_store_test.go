package main

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

// What formulas come to is written where it belongs, whatever program wrote
// the sheet, and nothing else of it changes.
func TestStoredResults(t *testing.T) {
	calc := func(c int32, kind byte, v string) viewCell {
		return viewCell{c: c, f: 1, kind: kind, how: fromCalc, v: v}
	}
	d := &sheetData{
		cells: []viewCell{
			calc(1, cellNumber, "250"), calc(2, cellText, "a & <b>\a_x0041_"), calc(3, cellBool, "TRUE"), calc(4, cellError, "#DIV/0!"),
			{c: 1, f: 1, kind: cellNone}, {c: 2, f: 1, kind: cellNumber, how: fromBefore, v: "7"}, calc(3, cellNumber, "8"), {c: 4, kind: cellNumber, v: "9"},
		},
		rows: []viewRow{{r: 2, at: 0, n: 4}, {r: 5, at: 4, n: 4}},
	}
	fates := []byte{fatePut, fatePut, fatePut, fatePut, fateGoes, fateStays, fatePut, fateStays}
	for name, c := range map[string][2]string{
		"excelize's": {
			`<?xml version="1.0" encoding="UTF-8"?><worksheet><cols><col min="1" max="1"/></cols><sheetData>` +
				`<row r="2"><c r="A2" s="2" t="str"><f>B2+C2</f></c><c r="B2" t="str"><f>x</f><v></v></c><c r="C2"><f>TRUE()</f><v>0</v></c><c r="D2" s="1"><f>1/0</f><v/></c></row>` +
				`<row r="5"><c r="A5" t="str"><f>WHAT()</f><v>old</v></c><c r="B5"><f>WHAT()</f><v>7</v></c><c r="C5"><f ref="C5" t="array">4*2</f><v>1</v></c><c r="D5"><v>9</v></c></row>` +
				`</sheetData><extLst><ext><f>Sheet1!A1</f></ext></extLst></worksheet>`,
			`<?xml version="1.0" encoding="UTF-8"?><worksheet><cols><col min="1" max="1"/></cols><sheetData>` +
				`<row r="2"><c r="A2" s="2"><f>B2+C2</f><v>250</v></c><c r="B2" t="str"><f>x</f><v>a &amp; &lt;b&gt;_x0007__x005F_x0041_</v></c><c r="C2" t="b"><f>TRUE()</f><v>1</v></c><c r="D2" s="1" t="e"><f>1/0</f><v>#DIV/0!</v></c></row>` +
				`<row r="5"><c r="A5"><f>WHAT()</f></c><c r="B5"><f>WHAT()</f><v>7</v></c><c r="C5"><f ref="C5" t="array">4*2</f><v>8</v></c><c r="D5"><v>9</v></c></row>` +
				`</sheetData><extLst><ext><f>Sheet1!A1</f></ext></extLst></worksheet>`,
		},
		// a prefix, no addresses, other quotes, spaces and what comes after a value
		"another's": {
			"<x:worksheet xmlns:x='u'><x:sheetData>\n<x:row/><x:row>\n <x:c t='str' s='3' >\n<x:f>1</x:f> <x:v>old</x:v><x:extLst><x:v>5</x:v></x:extLst></x:c>\n<x:c/><x:c/><x:c/><x:c><x:is><x:t>words</x:t></x:is></x:c></x:row></x:sheetData></x:worksheet>",
			"<x:worksheet xmlns:x='u'><x:sheetData>\n<x:row/><x:row>\n <x:c s='3' >\n<x:f>1</x:f> <x:v>250</x:v><x:extLst><x:v>5</x:v></x:extLst></x:c>\n<x:c t=\"str\"><x:v>a &amp; &lt;b&gt;_x0007__x005F_x0041_</x:v></x:c><x:c t=\"b\"><x:v>1</x:v></x:c><x:c t=\"e\"><x:v>#DIV/0!</x:v></x:c><x:c><x:is><x:t>words</x:t></x:is></x:c></x:row></x:sheetData></x:worksheet>",
		},
		"none": {`<worksheet><sheetData><row r="3"><c r="A3"><v>1</v></c></row></sheetData></worksheet>`, `<worksheet><sheetData><row r="3"><c r="A3"><v>1</v></c></row></sheetData></worksheet>`},
	} {
		got, err := putResults([]byte(c[0]), d, fates, nil, true)
		if err != nil || string(got) != c[1] {
			t.Errorf("%s: %v\n got %s\nwant %s", name, err, got, c[1])
		}
	}
	if _, err := putResults([]byte(`<worksheet><sheetData><row r="2"><c r="A2"><f>1</f>`), d, nil, nil, false); err == nil {
		t.Error("a sheet that breaks off is left alone")
	}

	pkg := zipOf(t, [2]string{"a.xml", "one"}, [2]string{"xl/b.xml", "two"}, [2]string{"c.xml", "three"})
	pkg, err := withParts(pkg, map[string][]byte{"xl/b.xml": []byte("changed")})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		t.Fatal(err)
	}
	said := ""
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		said += f.Name + "=" + string(b) + " "
	}
	if said != "a.xml=one xl/b.xml=changed c.xml=three " {
		t.Fatal(said)
	}
}
