package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// formPDF is a PDF of one page with this text and a form of these fields: one
// with /Kids has them further on in the list, each with its /Parent. Object 6
// is a picture for a box, the fields are 7 and on. form: what else it says.
func formPDF(form, text string, fields ...string) []byte {
	objs := []string{"", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "", pdfStream("", "BT /F1 18 Tf 30 100 Td ("+text+") Tj ET"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", pdfStream("/Type /XObject /Subtype /Form /BBox [0 0 9 9]", "0 0 9 9 re f")}
	var refs, annots []string
	for i, f := range fields {
		ref := fmt.Sprintf("%d 0 R", len(objs)+1)
		if !strings.Contains(f, "/Parent") {
			refs = append(refs, ref)
		}
		if !strings.Contains(f, "/Kids") {
			f = "/Type /Annot /Subtype /Widget /P 3 0 R /Rect " + fmt.Sprintf("[10 %d 90 %d] ", 10*i, 10*i+9) + f
			annots = append(annots, ref)
		}
		objs = append(objs, "<< "+f+" >>")
	}
	objs[0] = "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [" + strings.Join(refs, " ") + "] /DA (/F1 9 Tf) /DR << /Font << /F1 5 0 R >> >> " + form + " >> >>"
	objs[2] = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> /Annots [" + strings.Join(annots, " ") + "] >>"
	return rawPDF("", objs...)
}

// What is filled in a form is said under the text of its page, by the names a
// person sees, and which fields are empty.
func TestDocsPDFForm(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the PDFium module (seconds)")
	}
	box := func(on, is string) string {
		return fmt.Sprintf("/F 4 /AS /%s /AP << /N << /%s 6 0 R /Off 6 0 R >> >>", is, on)
	}
	data := formPDF("", "Application form",
		"/FT /Tx /T (form1.f_01) /TU (Full name) /F 4 /V (Jane \\(Jo\\) Doe)",
		"/FT /Tx /T (address) /Ff 4096 /F 4 /V (12 Main St\rSpringfield)",
		"/FT /Tx /T (born) /F 4",
		"/FT /Tx /T (pin) /Ff 8192 /F 4 /V (1234)",
		"/FT /Btn /T (agree) /V /Yes "+box("Yes", "Yes"),
		"/FT /Btn /T (post) /V /Off "+box("Yes", "Off"),
		"/FT /Btn /T (size) /Ff 49152 /V /large /Kids [14 0 R 15 0 R]",
		"/Parent 13 0 R "+box("small", "Off"),
		"/Parent 13 0 R "+box("large", "large"),
		"/FT /Ch /T (country) /Ff 131072 /F 4 /Opt [[(PL) (Poland)] [(DE) (Germany)]] /V (PL)",
		"/FT /Ch /T (city) /Ff 393216 /F 4 /Opt [(Berlin) (Warsaw)] /V (Kielce)",
		"/FT /Tx /T (token) /F 2 /V (nobody is shown this)",
		"/FT /Btn /T (send) /Ff 65536 /F 4",
		"/FT /Btn /T (box1) /TU (Check box) /V /Yes "+box("Yes", "Yes"),
		"/FT /Btn /T (box2) /TU (Check box) "+box("Yes", "Off"),
	)
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	upload(t, ag, id, "form.pdf", mimePDF, data)
	upload(t, ag, id, "blank.pdf", mimePDF, formPDF("", "Blank", "/FT /Tx /T (name) /F 4", "/FT /Btn /T (agree) "+box("Yes", "Off")))
	upload(t, ag, id, "plain.pdf", mimePDF, tinyPDF("Hello"))
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		out, err := ag.runDocTool(context.Background(), run, Config{}, "doc_read", map[string]any{"path": name})
		if err != nil {
			t.Fatal(err)
		}
		_, out, _ = strings.Cut(out, "\n\n")
		return out
	}
	want := `## Page 1

Application form

Filled in here (a form; doc_view shows it in place):
- Full name: Jane (Jo) Doe
- address: 12 Main St Springfield
- pin: ****
- agree: checked
- size: large
- country: Poland
- city: Kielce
- Check box (box1): checked
Without a value: born, post, Check box (box2)

`
	if got := read("form.pdf"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got, want := read("blank.pdf"), "## Page 1\n\nBlank\n\nA form without any value: name, agree\n\n"; got != want {
		t.Errorf("a form nobody filled in: %q", got)
	}
	if got, want := read("plain.pdf"), "## Page 1\n\nHello\n\n"; got != want {
		t.Errorf("a PDF without a form: %q", got)
	}
}

// A form that can't be read, or not in time, costs nobody the text, and it is
// said that there is one.
func TestDocsPDFFormUnread(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the PDFium module (seconds)")
	}
	read := func(data []byte) string {
		t.Helper()
		out, _, err := readPDF(context.Background(), &docFile{data: data}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	mustContain(t, "Adobe's own kind", read(formPDF("/XFA (x)", "Please wait")), "(it has an XFA form: what is filled in can't be read here", "## Page 1\n\nPlease wait\n\n")

	was := pdfFormTime
	defer func() { pdfFormTime = was }()
	pdfFormTime = 300 * time.Millisecond
	fields := make([]string, 40_000) // (PDFium takes minutes over them)
	for i := range fields {
		fields[i] = fmt.Sprintf("/FT /Tx /T (f%d) /F 4 /V (x)", i)
	}
	begun := time.Now()
	mustContain(t, "too many fields", read(formPDF("", "Many", fields...)), "(it has a form, whose fields can't be listed here: doc_view shows what is filled in)\n\n## Page 1\n\nMany\n\n")
	if took := time.Since(begun); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
}

// Into a form that has no fields people type on top of the page. That is an
// annotation, which a page's text doesn't have.
func TestDocsPDFTyped(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the PDFium module (seconds)")
	}
	const on = "/Type /Annot /P 3 0 R /Rect [10 10 90 40] "
	data := rawPDF("", "<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> /Annots [6 0 R 7 0 R 8 0 R 9 0 R] >>",
		pdfStream("", "BT /F1 18 Tf 30 100 Td (Name:) Tj ET"), "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< "+on+"/Subtype /FreeText /F 4 /Contents <FEFF014100750063006100730020000D004E006F00770061006B> >>",
		"<< "+on+"/Subtype /FreeText /F 2 /Contents (nobody is shown this) >>",
		"<< "+on+"/Subtype /Link /Contents (a link) >>",
		"<< "+on+"/Subtype /FreeText /F 4 /Contents (12.50) >>")
	want := "## Page 1\n\nName:\n\nTyped onto the page (doc_view shows it in place):\n- Łucas Nowak\n- 12.50\n\n"
	if _, got, _ := strings.Cut(throughTool(t, "flat.pdf", mimePDF, data)(nil), "\n\n"); got != want {
		t.Errorf("got %q", got)
	}

	// a page that names an annotation five million times costs nobody its text
	data = rawPDF("", "<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> /Annots ["+strings.Repeat("6 0 R ", 5_000_000)+"] >>",
		pdfStream("", "BT /F1 18 Tf 30 100 Td (Name:) Tj ET"), "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", "<< "+on+"/Subtype /Link >>")
	begun := time.Now()
	out, _, err := readPDF(context.Background(), &docFile{data: data}, nil)
	if took := time.Since(begun); err != nil || out != "## Page 1\n\nName:\n\n" || took > 30*time.Second {
		t.Errorf("%v, after %v: %q", err, took, clip(out, 200))
	}
}
