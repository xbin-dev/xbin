// sheet_formula_file.go — a formula as a file has to hold it (sheet_write).
// The functions that came after Excel 2007 are marked in a file
// (_xlfn.XLOOKUP), and so are the variables of LET and LAMBDA (_xlpm.x): an
// Excel that doesn't know one can say so. Nobody is shown the marks, neither
// a person nor the model (doc_read), so nobody writes them; and without them
// every Excel says #NAME?.
//
// The signs that Excel shows for some functions are none in a file either:
// E2#, all that a formula in E2 fills, is ANCHORARRAY(E2) there, and Sales[@Qty]
// is Sales[[#This Row],[Qty]]. And a sheet that is called like a cell, or a
// number, stands in quotes: 'Q1'!A1, '2026'!A1.
package main

import (
	"regexp"
	"slices"
	"strings"
)

// newerFuncs: function → its mark.
var newerFuncs = func() map[string]string {
	m := map[string]string{"FILTER": "_xlfn._xlws.", "SORT": "_xlfn._xlws."}
	for _, f := range strings.Fields(`
		ACOT ACOTH AGGREGATE ANCHORARRAY ARABIC ARRAYTOTEXT BASE BETA.DIST BETA.INV BINOM.DIST BINOM.DIST.RANGE BINOM.INV BITAND BITLSHIFT BITOR BITRSHIFT BITXOR BYCOL BYROW
		CEILING.MATH CEILING.PRECISE CHISQ.DIST CHISQ.DIST.RT CHISQ.INV CHISQ.INV.RT CHISQ.TEST CHOOSECOLS CHOOSEROWS COMBINA CONCAT CONFIDENCE.NORM CONFIDENCE.T COT COTH
		COVARIANCE.P COVARIANCE.S CSC CSCH DAYS DECIMAL DETECTLANGUAGE DROP ENCODEURL ERF.PRECISE ERFC.PRECISE EXPAND EXPON.DIST F.DIST F.DIST.RT F.INV F.INV.RT F.TEST FILTERXML FLOOR.MATH FLOOR.PRECISE
		FORECAST.ETS FORECAST.ETS.CONFINT FORECAST.ETS.SEASONALITY FORECAST.ETS.STAT FORECAST.LINEAR FORMULATEXT GAMMA GAMMA.DIST GAMMA.INV GAMMALN.PRECISE GAUSS GROUPBY HSTACK HYPGEOM.DIST
		IFNA IFS IMAGE IMCOSH IMCOT IMCSC IMCSCH IMSEC IMSECH IMSINH IMTAN ISFORMULA ISOMITTED ISOWEEKNUM LAMBDA LET LOGNORM.DIST LOGNORM.INV MAKEARRAY MAP MAXIFS MINIFS MODE.MULT
		MODE.SNGL MUNIT NEGBINOM.DIST NORM.DIST NORM.INV NORM.S.DIST NORM.S.INV NUMBERVALUE PDURATION PERCENTILE.EXC PERCENTILE.INC PERCENTOF PERCENTRANK.EXC PERCENTRANK.INC PERMUTATIONA PHI
		PIVOTBY POISSON.DIST QUARTILE.EXC QUARTILE.INC RANDARRAY RANK.AVG RANK.EQ REDUCE REGEXEXTRACT REGEXREPLACE REGEXTEST RRI SCAN SEC SECH SEQUENCE SHEET SHEETS SINGLE SKEW.P SORTBY STDEV.P STDEV.S STOCKHISTORY SWITCH T.DIST T.DIST.2T
		T.DIST.RT T.INV T.INV.2T T.TEST TAKE TEXTAFTER TEXTBEFORE TEXTJOIN TEXTSPLIT TOCOL TOROW TRANSLATE TRIMRANGE UNICHAR UNICODE UNIQUE VALUETOTEXT VAR.P VAR.S VSTACK WEBSERVICE WEIBULL.DIST WRAPCOLS WRAPROWS
		XLOOKUP XMATCH XOR Z.TEST`) {
		m[f] = "_xlfn."
	}
	return m
}()

// filedFormula puts the marks in f (without its =). What has one keeps it, but
// for a function that has none in any file: _xlfn.SUM is #NAME? too.
func filedFormula(f string) string {
	pieces := splitFormula(f)
	own := ownNames(pieces)
	given := givenFunctions(pieces)
	signs := oneSigns(pieces)
	closes := map[int]int{} // how many brackets of SINGLE close after a piece
	var out strings.Builder
	for i := 0; i < len(pieces); i++ {
		p, from := pieces[i], i
		single, sign := signs[i]
		name := strings.ToUpper(p.s)
		if plain := strings.ToUpper(plainName(p.s)); p.kind == ftCall && inExcel(plain) && !strings.HasPrefix(p.s, "_xlpm.") {
			name, p.s = plain, plainName(p.s)
		}
		mark, newer := newerFuncs[name]
		cell := i // (the sheet before it belongs to it)
		if p.kind == ftSheet {
			cell++
		}
		switch {
		case cell+1 < len(pieces) && pieces[cell].kind == ftCell && pieces[cell+1].s == "#":
			out.WriteString("_xlfn.ANCHORARRAY(")
			if i < cell {
				out.WriteString(filedSheet(p.s))
			}
			out.WriteString(pieces[cell].s + ")")
			i = cell + 1
		case p.kind == ftSheet:
			out.WriteString(filedSheet(p.s))
		case p.kind == ftNumber && i+2 < len(pieces) && pieces[i+1].s == "!" && pieces[i+2].kind >= ftCell:
			out.WriteString("'" + p.s + "'")
		case sign && single:
			out.WriteString("_xlfn.SINGLE(")
			closes[operandEnd(pieces, i+1)]++
		case sign:
		case p.kind == ftTable:
			out.WriteString(thisRow(p.s))
		case p.kind == ftCall && newer:
			out.WriteString(mark + name)
		case (p.kind == ftName || p.kind == ftCall) && own[name] && !strings.HasPrefix(p.s, "_xlpm."):
			out.WriteString("_xlpm." + p.s)
		case given[i]:
			out.WriteString("_xleta." + name)
		default:
			out.WriteString(p.s)
		}
		for ; from <= i && len(closes) > 0; from++ {
			out.WriteString(strings.Repeat(")", closes[from]))
		}
	}
	if len(signs) > 0 { // (what stood before one and after it are beside each other now)
		return filedFormula(out.String())
	}
	return out.String()
}

// oneSigns are the pieces that are an @, which Excel shows where a formula
// takes one value of several, the one in its own row. In a file a formula does
// that by itself wherever one value is wanted: false. Where a range would be
// taken as it is, SUM(@A1:A9), it says SINGLE(A1:A9) there: true.
func oneSigns(p []formulaPiece) map[int]bool {
	if !slices.ContainsFunc(p, func(x formulaPiece) bool { return x.kind == ftOther && x.s == "@" }) {
		return nil
	}
	type call struct {
		name string
		arg  int
	}
	out, open, name := map[int]bool{}, []call{}, ""
	for i, x := range p {
		switch {
		case x.kind == ftCall:
			name = strings.ToUpper(plainName(x.s))
			continue
		case x.s == "(":
			open = append(open, call{name: name})
		case x.s == ")":
			open = open[:max(0, len(open)-1)]
		case x.s == "," && len(open) > 0:
			open[len(open)-1].arg++
		case x.kind == ftOther && x.s == "@" && i+1 < len(p) && p[i+1].kind >= ftCell && (i == 0 || p[i-1].kind == ftSpace || strings.Contains("(,+-*/^&=<>:", p[i-1].s)):
			out[i] = slices.ContainsFunc(open, func(c call) bool { return c.name != "" && !wantsOne(c.name, c.arg) })
		}
		name = ""
	}
	return out
}

// operandEnd is the last piece of what begins with piece i: a cell, a range, a
// name, a function with all that it is given.
func operandEnd(p []formulaPiece, i int) int {
	if p[i].kind == ftSheet && i+1 < len(p) {
		i++
	}
	switch {
	case i+2 < len(p) && p[i].kind == ftCell && p[i+1].s == ":" && p[i+2].kind == ftCell:
		return i + 2
	case i+1 < len(p) && p[i].kind == ftCell && p[i+1].s == "#":
		return i + 1
	case p[i].kind == ftCall:
		for k, deep := i+1, 0; k < len(p); k++ {
			if p[k].s == "(" {
				deep++
			} else if p[k].s == ")" {
				if deep--; deep == 0 {
					return k
				}
			}
		}
	}
	return i
}

var (
	plainSheet = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	placeLike  = regexp.MustCompile(`^(?i:r[0-9]*(?:c[0-9]*)?|c[0-9]*|true|false)$`) // (R1C1 is a cell too)
)

func needsQuotes(sheet string) bool {
	_, cell := readCellAt(sheet) // (Q1, FY26)
	return cell || !plainSheet.MatchString(sheet) || placeLike.MatchString(sheet)
}

// sheetPrefix is a sheet as a formula names it before a cell, or the sheets
// from one to another (last ""), with the !.
func sheetPrefix(first, last string) string {
	quotes := needsQuotes(first)
	if last != "" {
		quotes = quotes || needsQuotes(last)
		first += ":" + last
	}
	if quotes {
		return "'" + strings.ReplaceAll(first, "'", "''") + "'!"
	}
	return first + "!"
}

// sheetsOf reads what sheetPrefix writes. Not ok: it is no sheet of this
// workbook, or one that is gone (#REF!).
func sheetsOf(s string) (first, last string, ok bool) {
	on := strings.TrimSuffix(s, "!")
	if len(on) > 1 && on[0] == '\'' {
		on = strings.ReplaceAll(on[1:len(on)-1], "''", "'")
	} else if on == "#REF" {
		return "", "", false
	}
	if strings.ContainsAny(on, "[]") {
		return "", "", false
	}
	first, last, _ = strings.Cut(on, ":")
	return first, last, true
}

// filedSheet is what stands before a cell, in quotes where it needs them.
func filedSheet(s string) string {
	first, last, ok := sheetsOf(s)
	if !ok || s[0] == '\'' || !needsQuotes(first) && (last == "" || !needsQuotes(last)) {
		return s
	}
	return sheetPrefix(first, last)
}

// givenFunctions are the pieces that are a function which another one is
// given by its name: BYROW(A1:C9,SUM).
func givenFunctions(pieces []formulaPiece) map[int]bool {
	out := map[int]bool{}
	var open []string // the calls a piece stands in
	call, last, before := "", "", -1
	for i, p := range pieces {
		if p.kind == ftSpace {
			continue
		}
		if (p.s == "," || p.s == ")") && (last == "," || last == "(") && before >= 0 && len(open) > 0 {
			switch open[len(open)-1] {
			case "BYROW", "BYCOL", "MAP", "REDUCE", "SCAN", "MAKEARRAY", "GROUPBY", "PIVOTBY":
				out[before] = true
			}
		}
		switch before = -1; {
		case p.kind == ftCall:
			call = strings.TrimPrefix(strings.ToUpper(p.s), "_XLFN.")
		case p.s == "(":
			open, call, last = append(open, call), "", p.s
		case p.s == ")":
			open, last = open[:max(0, len(open)-1)], ""
		case p.kind == ftName && inExcel(strings.ToUpper(p.s)) && !strings.EqualFold(p.s, "TRUE") && !strings.EqualFold(p.s, "FALSE"):
			before = i // (an argument of its own, if a comma or a bracket follows)
		case p.s == ",":
			last = p.s
		default:
			last = ""
		}
	}
	return out
}

// thisRow writes Sales[@Qty], Sales[@[Unit price]] and Sales[@] out.
func thisRow(s string) string {
	name, field, ok := strings.Cut(s, "[@")
	if !ok || strings.Contains(name, "[") {
		return s
	}
	switch field = strings.TrimSuffix(field, "]"); {
	case field == "":
		return name + "[#This Row]"
	case field[0] != '[':
		field = "[" + field + "]"
	}
	return name + "[[#This Row]," + field + "]"
}

// ownNames are the names the formula gives itself: each other argument of a
// LET, all of a LAMBDA's, but for the last.
func ownNames(pieces []formulaPiece) map[string]bool {
	own := map[string]bool{}
	type call struct {
		by   int // each by-th argument is a name (0: none is)
		arg  int
		name string // what the argument is so far, where that is one name
		n    int    // how many pieces it has
	}
	var open []call
	next := call{}
	for _, p := range pieces {
		top := len(open) - 1
		switch {
		case p.kind == ftSpace:
			continue
		case p.kind == ftCall:
			next.by = map[string]int{"LET": 2, "LAMBDA": 1}[strings.TrimPrefix(strings.ToUpper(p.s), "_XLFN.")]
		case p.s == "(":
			open, next = append(open, next), call{}
			continue
		case p.s == ")" && top >= 0:
			open = open[:top]
		case p.s == "," && top >= 0:
			if c := &open[top]; c.by > 0 && c.arg%c.by == 0 && c.n == 1 && c.name != "" {
				own[strings.ToUpper(c.name)] = true
			}
			open[top] = call{by: open[top].by, arg: open[top].arg + 1}
			continue
		}
		if top = len(open) - 1; top >= 0 {
			if open[top].n++; p.kind == ftName {
				open[top].name = p.s
			}
		}
	}
	return own
}
