// sheet_formula_file.go — a formula as a file has to hold it (sheet_write).
// The functions that came after Excel 2007 are marked in a file
// (_xlfn.XLOOKUP), and so are the variables of LET and LAMBDA (_xlpm.x): an
// Excel that doesn't know one can say so. Nobody is shown the marks, neither
// a person nor the model (doc_read), so nobody writes them; and without them
// every Excel says #NAME?.
package main

import "strings"

// newerFuncs: function → its mark.
var newerFuncs = func() map[string]string {
	m := map[string]string{"FILTER": "_xlfn._xlws.", "SORT": "_xlfn._xlws."}
	for _, f := range strings.Fields(`
		ACOT ACOTH AGGREGATE ANCHORARRAY ARABIC ARRAYTOTEXT BASE BETA.DIST BETA.INV BINOM.DIST BINOM.DIST.RANGE BINOM.INV BITAND BITLSHIFT BITOR BITRSHIFT BITXOR BYCOL BYROW
		CEILING.MATH CEILING.PRECISE CHISQ.DIST CHISQ.DIST.RT CHISQ.INV CHISQ.INV.RT CHISQ.TEST CHOOSECOLS CHOOSEROWS COMBINA CONCAT CONFIDENCE.NORM CONFIDENCE.T COT COTH
		COVARIANCE.P COVARIANCE.S CSC CSCH DAYS DECIMAL DROP ERF.PRECISE ERFC.PRECISE EXPAND EXPON.DIST F.DIST F.DIST.RT F.INV F.INV.RT F.TEST FILTERXML FLOOR.MATH FLOOR.PRECISE
		FORECAST.ETS FORECAST.ETS.CONFINT FORECAST.ETS.SEASONALITY FORECAST.ETS.STAT FORECAST.LINEAR FORMULATEXT GAMMA GAMMA.DIST GAMMA.INV GAMMALN.PRECISE GAUSS HSTACK HYPGEOM.DIST
		IFNA IFS IMAGE IMCOSH IMCOT IMCSC IMCSCH IMSEC IMSECH IMSINH IMTAN ISFORMULA ISOMITTED ISOWEEKNUM LAMBDA LET LOGNORM.DIST LOGNORM.INV MAKEARRAY MAP MAXIFS MINIFS MODE.MULT
		MODE.SNGL MUNIT NEGBINOM.DIST NORM.DIST NORM.INV NORM.S.DIST NORM.S.INV NUMBERVALUE PDURATION PERCENTILE.EXC PERCENTILE.INC PERCENTRANK.EXC PERCENTRANK.INC PERMUTATIONA PHI
		POISSON.DIST QUARTILE.EXC QUARTILE.INC RANDARRAY RANK.AVG RANK.EQ REDUCE RRI SCAN SEC SECH SEQUENCE SHEET SHEETS SINGLE SKEW.P SORTBY STDEV.P STDEV.S SWITCH T.DIST T.DIST.2T
		T.DIST.RT T.INV T.INV.2T T.TEST TAKE TEXTAFTER TEXTBEFORE TEXTJOIN TEXTSPLIT TOCOL TOROW UNICHAR UNICODE UNIQUE VAR.P VAR.S VSTACK WEBSERVICE WEIBULL.DIST WRAPCOLS WRAPROWS
		XLOOKUP XMATCH XOR Z.TEST`) {
		m[f] = "_xlfn."
	}
	return m
}()

// filedFormula puts the marks in f (without its =). What has them keeps them.
func filedFormula(f string) string {
	pieces := splitFormula(f)
	own := ownNames(pieces)
	var out strings.Builder
	for _, p := range pieces {
		name := strings.ToUpper(p.s)
		mark, newer := newerFuncs[name]
		switch {
		case p.kind == ftCall && newer:
			out.WriteString(mark + name)
		case (p.kind == ftName || p.kind == ftCall) && own[name]:
			out.WriteString("_xlpm." + p.s)
		default:
			out.WriteString(p.s)
		}
	}
	return out.String()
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
