// docs_pdf_form.go — what is filled in the form of a PDF, for the model
// (doc_read). The text of a page has a form's labels and none of the answers,
// so a filled form read like an empty one. The fields are listed under the
// text of their page: those a person sees on it, by the name they are shown.
// Into a form without fields people type on top of the page (Preview on a Mac,
// a phone): those texts are annotations, and are said as well.
package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
)

const (
	pdfFormMost  = 200    // fields that are listed of a page
	pdfFormEmpty = 40     // names of those without a value
	pdfFormPicks = 1000   // options of a list that are gone through
	pdfNotesMost = 80_000 // annotations of a document that are looked at for what was typed: two seconds
	pdfPassword  = 1 << 13
	pdfUnread    = "(not read: doc_view shows it)"
)

// pdfFormTime is how long a form is read: PDFium takes minutes over one of
// 40,000 fields. (A variable for the test.)
var pdfFormTime = 8 * time.Second

// typedOn says what was typed on top of a page, among its first n annotations.
func typedOn(inst pdfium.Pdfium, page requests.Page, n int) string {
	said := ""
	for i := range n {
		a, err := inst.FPDFPage_GetAnnot(&requests.FPDFPage_GetAnnot{Page: page, Index: i})
		if err != nil {
			continue
		}
		if is, err := inst.FPDFAnnot_GetSubtype(&requests.FPDFAnnot_GetSubtype{Annotation: a.Annotation}); err == nil && is.Subtype == enums.FPDF_ANNOT_SUBTYPE_FREETEXT && seen(inst, a.Annotation) {
			if v, err := inst.FPDFAnnot_GetStringValue(&requests.FPDFAnnot_GetStringValue{Annotation: a.Annotation, Key: "Contents"}); err == nil {
				if v := onOneLine(v.Value, 1000); v != "" {
					said += "- " + v + "\n"
				}
			}
		}
		_, _ = inst.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: a.Annotation})
	}
	if said == "" {
		return ""
	}
	return "Typed onto the page (doc_view shows it in place):\n" + said + "\n"
}

// seen: a person is shown this annotation.
func seen(inst pdfium.Pdfium, a references.FPDF_ANNOTATION) bool {
	is, err := inst.FPDFAnnot_GetFlags(&requests.FPDFAnnot_GetFlags{Annotation: a})
	return err == nil && is.Flags&(enums.FPDF_ANNOT_FLAG_HIDDEN|enums.FPDF_ANNOT_FLAG_NOVIEW) == 0
}

func onOneLine(s string, most int) string {
	return clip(strings.Join(strings.Fields(strings.ReplaceAll(s, "\x00", "")), " "), most)
}

// openForm is what a document's fields are drawn and read with, until done is
// called. The callbacks are those PDFium asks for before it does anything: a
// page that is only looked at has no cursor, no timer and nothing to run.
func openForm(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT) (form references.FPDF_FORMHANDLE, done func(), err error) {
	r, err := inst.FPDFDOC_InitFormFillEnvironment(&requests.FPDFDOC_InitFormFillEnvironment{Document: doc, FormFillInfo: structs.FPDF_FORMFILLINFO{
		FFI_Invalidate:         func(references.FPDF_PAGE, float64, float64, float64, float64) {},
		FFI_SetCursor:          func(enums.FXCT) {},
		FFI_SetTimer:           func(int, func(int)) int { return 0 },
		FFI_KillTimer:          func(int) {},
		FFI_GetLocalTime:       func() structs.FPDF_SYSTEMTIME { return structs.FPDF_SYSTEMTIME{} },
		FFI_GetPage:            func(references.FPDF_DOCUMENT, int) *references.FPDF_PAGE { return nil },
		FFI_GetRotation:        func(references.FPDF_PAGE) enums.FPDF_PAGE_ROTATION { return 0 },
		FFI_ExecuteNamedAction: func(string) {},
	}})
	if err != nil {
		return "", nil, err
	}
	return r.FormHandle, func() {
		_, _ = inst.FPDFDOC_ExitFormFillEnvironment(&requests.FPDFDOC_ExitFormFillEnvironment{FormHandle: r.FormHandle})
	}, nil
}

// readForm says for each of the pages at (from 0) what is filled in on it, and
// note what is to be known of the whole form. It is an opening of its own:
// where it takes too long only that is ended, and the text is there all the
// same.
func readForm(ctx context.Context, data []byte, at []int, kind enums.FPDF_FORMTYPE) (said map[int]string, note string) {
	ctx, cancel := context.WithTimeout(ctx, pdfFormTime)
	defer cancel()
	until := time.Now().Add(pdfFormTime * 3 / 4)
	// (what is written in there is nobody's to touch after an error: it may still be running)
	list, some, missed := map[int]string{}, false, 0
	err := onPDF(ctx, data, func(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, _ int) error {
		form, done, err := openForm(inst, doc)
		if err != nil {
			return err
		}
		defer done()
		r := &formReader{inst, form, until}
		for _, i := range at {
			fields, all := r.page(requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: i}})
			list[i] = formSaid(fields)
			some = some || len(fields) > 0
			if !all {
				missed = i + 1
				break
			}
		}
		return nil
	})
	switch {
	case err != nil:
		return nil, "(it has a form, whose fields can't be listed here: doc_view shows what is filled in)\n\n"
	case missed > 0:
		note = fmt.Sprintf("(it has a form, whose fields aren't all listed from page %d on: doc_view shows them)\n\n", missed)
	case !some && kind != enums.FPDF_FORMTYPE_ACRO_FORM: // (Adobe's own kind, which PDFium doesn't know)
		note = "(it has an XFA form: what is filled in can't be read here, and doc_view may not show it either)\n\n"
	}
	return list, note
}

// pdfField is a field with what is in it ("": nothing).
type pdfField struct{ name, label, value string }

type formReader struct {
	inst  pdfium.Pdfium
	form  references.FPDF_FORMHANDLE
	until time.Time
}

// page is the fields a person sees on a page. !all: there was no time for
// more, or they can't be read.
func (r *formReader) page(page requests.Page) (fields []pdfField, all bool) {
	n, err := r.inst.FPDFPage_GetAnnotCount(&requests.FPDFPage_GetAnnotCount{Page: page})
	if err != nil {
		return nil, false
	}
	// (without this a box that is ticked isn't)
	if _, err := r.inst.FORM_OnAfterLoadPage(&requests.FORM_OnAfterLoadPage{Page: page, FormHandle: r.form}); err != nil {
		return nil, false
	}
	defer r.inst.FORM_OnBeforeClosePage(&requests.FORM_OnBeforeClosePage{Page: page, FormHandle: r.form})
	known := map[string]int{} // (each button of a choice is one of the same name)
	for i := range n.Count {
		if time.Now().After(r.until) {
			return fields, false
		}
		a, err := r.inst.FPDFPage_GetAnnot(&requests.FPDFPage_GetAnnot{Page: page, Index: i})
		if err != nil {
			continue
		}
		f, ok := r.field(a.Annotation)
		_, _ = r.inst.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: a.Annotation})
		if k, again := known[f.name]; ok && again {
			fields[k].value = orStr(fields[k].value, f.value)
		} else if ok {
			known[f.name] = len(fields)
			fields = append(fields, f)
		}
	}
	return fields, true
}

// field reads one field. !ok: it is none to fill in, or nobody is shown it.
func (r *formReader) field(a references.FPDF_ANNOTATION) (f pdfField, ok bool) {
	if is, err := r.inst.FPDFAnnot_GetSubtype(&requests.FPDFAnnot_GetSubtype{Annotation: a}); err != nil || is.Subtype != enums.FPDF_ANNOT_SUBTYPE_WIDGET {
		return f, false
	}
	if !seen(r.inst, a) {
		return f, false
	}
	kind, err := r.inst.FPDFAnnot_GetFormFieldType(&requests.FPDFAnnot_GetFormFieldType{FormHandle: r.form, Annotation: a})
	if err != nil {
		return f, false
	}
	if n, err := r.inst.FPDFAnnot_GetFormFieldName(&requests.FPDFAnnot_GetFormFieldName{FormHandle: r.form, Annotation: a}); err == nil {
		f.name = n.FormFieldName
	}
	if n, err := r.inst.FPDFAnnot_GetFormFieldAlternateName(&requests.FPDFAnnot_GetFormFieldAlternateName{FormHandle: r.form, Annotation: a}); err == nil {
		f.label = n.FormFieldAlternateName
	}
	switch kind.FormFieldType {
	case enums.FPDF_FORMFIELD_TYPE_TEXTFIELD:
		f.value = r.value(a)
		if is, err := r.inst.FPDFAnnot_GetFormFieldFlags(&requests.FPDFAnnot_GetFormFieldFlags{FormHandle: r.form, Annotation: a}); err == nil && is.Flags&pdfPassword != 0 && f.value != "" {
			f.value = "****"
		}
	case enums.FPDF_FORMFIELD_TYPE_COMBOBOX, enums.FPDF_FORMFIELD_TYPE_LISTBOX:
		if f.value = r.picked(a); f.value == "" { // (something else may be typed there)
			f.value = r.value(a)
		}
	case enums.FPDF_FORMFIELD_TYPE_CHECKBOX, enums.FPDF_FORMFIELD_TYPE_RADIOBUTTON:
		f.value = r.ticked(a)
	default: // a button to press, a signature
		return f, false
	}
	return f, true
}

func (r *formReader) value(a references.FPDF_ANNOTATION) string {
	v, err := r.inst.FPDFAnnot_GetFormFieldValue(&requests.FPDFAnnot_GetFormFieldValue{FormHandle: r.form, Annotation: a})
	if err != nil {
		return pdfUnread
	}
	return v.FormFieldValue
}

// ticked is what a box or a button of a choice says, where it is ticked: of
// one among several which one it is.
func (r *formReader) ticked(a references.FPDF_ANNOTATION) string {
	is, err := r.inst.FPDFAnnot_IsChecked(&requests.FPDFAnnot_IsChecked{FormHandle: r.form, Annotation: a})
	switch {
	case err != nil:
		return pdfUnread
	case !is.IsChecked:
		return ""
	}
	if of, err := r.inst.FPDFAnnot_GetFormControlCount(&requests.FPDFAnnot_GetFormControlCount{FormHandle: r.form, Annotation: a}); err == nil && of.FormControlCount > 1 {
		if v, err := r.inst.FPDFAnnot_GetFormFieldExportValue(&requests.FPDFAnnot_GetFormFieldExportValue{FormHandle: r.form, Annotation: a}); err == nil && v.Value != "" {
			return v.Value
		}
	}
	return "checked"
}

// picked is what is chosen from a list, as a person reads it there.
func (r *formReader) picked(a references.FPDF_ANNOTATION) string {
	n, err := r.inst.FPDFAnnot_GetOptionCount(&requests.FPDFAnnot_GetOptionCount{FormHandle: r.form, Annotation: a})
	if err != nil {
		return ""
	}
	var all []string
	for i := range min(n.OptionCount, pdfFormPicks) {
		if is, err := r.inst.FPDFAnnot_IsOptionSelected(&requests.FPDFAnnot_IsOptionSelected{FormHandle: r.form, Annotation: a, Index: i}); err != nil || !is.IsOptionSelected {
			continue
		}
		if l, err := r.inst.FPDFAnnot_GetOptionLabel(&requests.FPDFAnnot_GetOptionLabel{FormHandle: r.form, Annotation: a, Index: i}); err == nil {
			all = append(all, l.OptionLabel)
		}
	}
	return strings.Join(all, ", ")
}

// formSaid is the fields of a page as text: those with a value one a line, the
// others by their names.
func formSaid(fields []pdfField) string {
	named := map[string]int{}
	for _, f := range fields {
		named[f.label]++
	}
	var filled, empty []string
	for _, f := range fields {
		label := onOneLine(f.label, 100)
		if name := onOneLine(f.name, 100); label == "" {
			label = orStr(name, "(no name)")
		} else if named[f.label] > 1 { // (every box of some forms is called "Check box")
			label += " (" + name + ")"
		}
		if v := onOneLine(f.value, 1000); v != "" {
			filled = append(filled, "- "+label+": "+v)
		} else {
			empty = append(empty, label)
		}
	}
	list := func(l []string, most int, between string) string {
		if n := len(l) - most; n > 0 {
			l = append(l[:most:most], fmt.Sprintf("… and %d more", n))
		}
		return strings.Join(l, between)
	}
	said, none := "", "A form without any value: "
	if len(filled) > 0 {
		said, none = "Filled in here (a form; doc_view shows it in place):\n"+list(filled, pdfFormMost, "\n")+"\n", "Without a value: "
	}
	if len(empty) > 0 {
		said += none + list(empty, pdfFormEmpty, ", ") + "\n"
	}
	if said != "" {
		said += "\n"
	}
	return said
}
