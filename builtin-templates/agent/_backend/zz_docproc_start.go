// zz_docproc_start.go — the last file of this package by its name, and so the
// last to be begun: the go tool hands them to the compiler in that order. A
// process that was started to read a document (docproc.go) goes no further
// than here. Everything the readers need is there by now, whichever file it
// is made in (the calculator's functions weren't, when this was earlier), and
// neither main nor a test has begun.
package main

func init() { docProcStart() }
