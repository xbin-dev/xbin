// Package nativepack computes a native tile's pack (D349): the tile's own
// files that its native runtime document loads — the native entry, the
// mobile card entry, everything they import inside the tile, the files the
// manifest's "mobile.files" names — plus the /vendor/ modules they import,
// each named by the SHA-256 of its bytes. Nothing is bundled, transpiled or
// rewritten (no JS build step): the pack is a list, computed lazily in Go by
// following imports from the entries, so an app can keep every file by its
// hash and fetch only what changed. Nothing here walks a tile or the
// workspace: only the files reached from the entries and the explicit list
// are opened.
package nativepack

// Import is one module request found in a JavaScript source: a static
// import, an `export … from`, or an import() call.
type Import struct {
	Spec    string // the specifier; "" for an import() of a computed value
	Dynamic bool   // an import() call
	Line    int    // 1-based line of the specifier (or of the call)
}

// Scan finds the module requests in src, a JavaScript module: `import … from
// "x"`, `import "x"`, `export … from "x"`, and import() — whose argument is
// followed only when it is a string literal (or a template literal without
// substitutions); any other argument is reported with an empty Spec. It is
// a light lexer, not a parser: comments, strings, template literals and
// regular expression literals are skipped so their text is never read as
// code. A false positive only adds a file that exists; one it misses loads
// the way it always has.
func Scan(src []byte) []Import {
	s := &lexer{src: src, line: 1}
	if len(src) > 1 && src[0] == '#' && src[1] == '!' { // a hashbang line
		for s.i < len(src) && src[s.i] != '\n' {
			s.i++
		}
	}
	s.code(false)
	return s.out
}

type lexer struct {
	src  []byte
	i    int
	line int
	out  []Import
	// regexOK: a '/' here starts a regular expression literal, not a
	// division (the last token was an operator, a keyword that takes an
	// expression, or nothing).
	regexOK bool
	// dot: the last token was '.' (or '?.'), so a following word is a
	// property name, never the import/export keyword.
	dot bool
}

// regexAfter are the words after which a '/' starts a regular expression.
var regexAfter = map[string]bool{
	"return": true, "typeof": true, "instanceof": true, "in": true, "of": true, "new": true,
	"delete": true, "void": true, "throw": true, "case": true, "do": true, "else": true,
	"yield": true, "await": true,
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || c == '\\' || c >= 0x80 || (c|0x20) >= 'a' && (c|0x20) <= 'z'
}

func isIdentPart(c byte) bool { return isIdentStart(c) || c >= '0' && c <= '9' }

// code lexes code until the end of the source or, with stopAtBrace, the
// '}' that closes a template literal's ${ … } (consumed).
func (s *lexer) code(stopAtBrace bool) {
	depth := 0
	s.regexOK = true
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == '\n':
			s.line++
			s.i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v':
			s.i++
		case c == '/' && s.peek(1) == '/':
			s.lineComment()
		case c == '/' && s.peek(1) == '*':
			s.blockComment()
		case c == '\'' || c == '"':
			s.str()
			s.regexOK, s.dot = false, false
		case c == '`':
			s.template()
			s.regexOK, s.dot = false, false
		case c == '/':
			if s.regexOK {
				s.regex()
				s.regexOK = false
			} else {
				s.i++
				s.regexOK = true
			}
			s.dot = false
		case isIdentStart(c):
			w := s.word()
			if !s.dot {
				switch w {
				case "import":
					s.importClause()
					continue
				case "export":
					s.exportClause()
					continue
				}
			}
			s.regexOK, s.dot = regexAfter[w], false
		case c >= '0' && c <= '9':
			for s.i < len(s.src) && (isIdentPart(s.src[s.i]) || s.src[s.i] == '.') {
				s.i++
			}
			s.regexOK, s.dot = false, false
		case c == '.':
			s.i++
			s.dot, s.regexOK = true, true
		case c == '?' && s.peek(1) == '.' && !(s.peek(2) >= '0' && s.peek(2) <= '9'):
			s.i += 2
			s.dot, s.regexOK = true, true
		case c == ')' || c == ']':
			s.i++
			s.regexOK, s.dot = false, false
		case c == '{':
			depth++
			s.i++
			s.regexOK, s.dot = true, false
		case c == '}':
			s.i++
			if depth == 0 && stopAtBrace {
				return
			}
			if depth > 0 {
				depth--
			}
			// a block's end is followed by a statement far more often
			// than an object literal by a division
			s.regexOK, s.dot = true, false
		default:
			s.i++
			s.regexOK, s.dot = true, false
		}
	}
}

func (s *lexer) peek(n int) byte {
	if s.i+n < len(s.src) {
		return s.src[s.i+n]
	}
	return 0
}

func (s *lexer) lineComment() {
	for s.i < len(s.src) && s.src[s.i] != '\n' {
		s.i++
	}
}

func (s *lexer) blockComment() {
	s.i += 2
	for s.i < len(s.src) {
		if s.src[s.i] == '*' && s.peek(1) == '/' {
			s.i += 2
			return
		}
		if s.src[s.i] == '\n' {
			s.line++
		}
		s.i++
	}
}

// trivia skips whitespace and comments.
func (s *lexer) trivia() {
	for s.i < len(s.src) {
		switch c := s.src[s.i]; {
		case c == '\n':
			s.line++
			s.i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v':
			s.i++
		case c == '/' && s.peek(1) == '/':
			s.lineComment()
		case c == '/' && s.peek(1) == '*':
			s.blockComment()
		default:
			return
		}
	}
}

func (s *lexer) word() string {
	start := s.i
	for s.i < len(s.src) && isIdentPart(s.src[s.i]) {
		s.i++
	}
	return string(s.src[start:s.i])
}

// str reads a quoted string at s.i and returns its value (escapes beyond
// \<quote> and \\ are kept as written: a specifier with other escapes is
// rare and simply won't resolve to a file).
func (s *lexer) str() string {
	q := s.src[s.i]
	s.i++
	var b []byte
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == q:
			s.i++
			return string(b)
		case c == '\\' && s.i+1 < len(s.src):
			n := s.src[s.i+1]
			if n == '\n' {
				s.line++
			} else {
				b = append(b, n)
			}
			s.i += 2
		case c == '\n': // an unterminated string ends at the line
			return string(b)
		default:
			b = append(b, c)
			s.i++
		}
	}
	return string(b)
}

// template reads a template literal at s.i, lexing each ${ … } as code.
// It returns the literal's text and whether it had a substitution.
func (s *lexer) template() (text string, subst bool) {
	s.i++
	var b []byte
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == '`':
			s.i++
			return string(b), subst
		case c == '\\' && s.i+1 < len(s.src):
			if s.src[s.i+1] == '\n' {
				s.line++
			}
			b = append(b, s.src[s.i+1])
			s.i += 2
		case c == '$' && s.peek(1) == '{':
			subst = true
			s.i += 2
			s.code(true)
		default:
			if c == '\n' {
				s.line++
			}
			b = append(b, c)
			s.i++
		}
	}
	return string(b), subst
}

// regex skips a regular expression literal at s.i, with its flags.
func (s *lexer) regex() {
	s.i++
	class := false
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == '\\':
			s.i += 2
			continue
		case c == '\n': // not a regex after all: stop at the line
			return
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			s.i++
			for s.i < len(s.src) && isIdentPart(s.src[s.i]) {
				s.i++
			}
			return
		}
		s.i++
	}
}

func (s *lexer) emit(spec string, dynamic bool, line int) {
	s.out = append(s.out, Import{Spec: spec, Dynamic: dynamic, Line: line})
}

// importClause follows the word `import`: an import() call, import.meta, a
// bare `import "x"`, or a clause ending in `from "x"`.
func (s *lexer) importClause() {
	s.trivia()
	if s.i >= len(s.src) {
		return
	}
	switch c := s.src[s.i]; {
	case c == '(':
		s.i++
		line := s.line
		specs, known := s.dynamicArg()
		for _, sp := range specs {
			s.emit(sp, true, line)
		}
		if !known {
			s.emit("", true, line)
		}
		s.regexOK, s.dot = false, false
		return
	case c == '.': // import.meta
		s.regexOK, s.dot = false, false
		return
	case c == '\'' || c == '"':
		line := s.line
		s.emit(s.str(), false, line)
		s.regexOK, s.dot = true, false
		return
	}
	s.fromClause()
}

// exportClause follows the word `export`: only `export * [as x] from "y"`
// and `export {…} from "y"` load a module.
func (s *lexer) exportClause() {
	s.trivia()
	if s.i >= len(s.src) || s.src[s.i] != '*' && s.src[s.i] != '{' {
		s.regexOK, s.dot = true, false
		return
	}
	s.fromClause()
}

// fromClause reads an import or export clause — names, braces, `*`, `as`,
// commas — up to `from "x"`, and emits x. Anything else ends it quietly:
// the main lexer goes on from there.
func (s *lexer) fromClause() {
	s.regexOK, s.dot = true, false
	for guard := 0; guard < 4096; guard++ {
		s.trivia()
		if s.i >= len(s.src) {
			return
		}
		switch c := s.src[s.i]; {
		case c == '{':
			if !s.braces() {
				return
			}
		case c == '*' || c == ',':
			s.i++
		case c == '\'' || c == '"': // `export * as "a-b" from …`
			s.str()
		case isIdentStart(c):
			at := s.i
			if s.word() != "from" {
				continue
			}
			s.trivia()
			if s.i < len(s.src) && (s.src[s.i] == '\'' || s.src[s.i] == '"') {
				line := s.line
				s.emit(s.str(), false, line)
				s.regexOK = true
				return
			}
			if s.i < len(s.src) && (s.src[s.i] == ',' || isIdentStart(s.src[s.i])) {
				continue // `import from from "x"`: a binding named from
			}
			s.i = at + len("from")
			return
		default:
			return
		}
	}
}

// braces skips a `{ … }` of an import or export clause (names, `as`, string
// names, commas); false when it holds anything else.
func (s *lexer) braces() bool {
	s.i++
	for s.i < len(s.src) {
		s.trivia()
		if s.i >= len(s.src) {
			return false
		}
		switch c := s.src[s.i]; {
		case c == '}':
			s.i++
			return true
		case c == ',':
			s.i++
		case c == '\'' || c == '"':
			s.str()
		case isIdentStart(c):
			s.word()
		default:
			return false
		}
	}
	return false
}

// dynamicArg reads an import() call's first argument, from just after its
// '(' to the closing ')' (consumed). It answers the specifiers the argument
// can be and whether those are all it can be: one string literal (or a
// template literal without substitutions), or a conditional whose every
// branch is one — `mode === 'ws' ? './ws.js' : './main.js'`. Anything else
// (a variable, a concatenation) is computed: known is false, and the
// literals that would be one of its specifiers are not guessed at.
func (s *lexer) dynamicArg() (specs []string, known bool) {
	type tok struct {
		kind byte // 'L' literal, 'Q' ?, 'C' :, 'O' anything else
		val  string
	}
	var toks []tok
	depth := 0
	for s.i < len(s.src) {
		s.trivia()
		if s.i >= len(s.src) {
			break
		}
		c := s.src[s.i]
		if depth == 0 && (c == ')' || c == ',') {
			if c == ',' { // import attributes: skip to the call's end
				s.skipTo(')')
			} else {
				s.i++
			}
			break
		}
		switch {
		case c == '\'' || c == '"':
			v := s.str()
			if depth == 0 {
				toks = append(toks, tok{'L', v})
			}
			continue
		case c == '`':
			v, subst := s.template()
			if depth == 0 {
				if subst {
					toks = append(toks, tok{'O', ""})
				} else {
					toks = append(toks, tok{'L', v})
				}
			}
			continue
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			depth--
		case depth == 0 && c == '?' && s.peek(1) != '.' && s.peek(1) != '?':
			toks = append(toks, tok{'Q', ""})
			s.i++
			continue
		case depth == 0 && c == '?': // ?. or ??
			toks = append(toks, tok{'O', ""})
			s.i += 2
			continue
		case depth == 0 && c == ':':
			toks = append(toks, tok{'C', ""})
			s.i++
			continue
		case isIdentStart(c):
			s.word()
			if depth == 0 {
				toks = append(toks, tok{'O', ""})
			}
			continue
		}
		if depth == 0 {
			toks = append(toks, tok{'O', ""})
		}
		s.i++
	}
	if len(toks) == 1 && toks[0].kind == 'L' {
		return []string{toks[0].val}, true
	}
	// a conditional: split at the top-level ? and :; a segment followed by
	// ? is a condition (anything), every other one after the first must be
	// exactly one literal
	var segs [][]tok
	var seps []byte
	cur := []tok{}
	for _, t := range toks {
		if t.kind == 'Q' || t.kind == 'C' {
			segs, seps, cur = append(segs, cur), append(seps, t.kind), []tok{}
			continue
		}
		cur = append(cur, t)
	}
	segs = append(segs, cur)
	if len(seps) == 0 || seps[0] != 'Q' {
		return nil, false
	}
	for i := 1; i < len(segs); i++ {
		if i < len(seps) && seps[i] == 'Q' {
			continue // a nested condition
		}
		if len(segs[i]) != 1 || segs[i][0].kind != 'L' {
			return nil, false
		}
		specs = append(specs, segs[i][0].val)
	}
	return specs, true
}

// skipTo skips code up to and past the next c at depth 0 (strings,
// templates and comments skipped whole).
func (s *lexer) skipTo(c byte) {
	depth := 0
	for s.i < len(s.src) {
		s.trivia()
		if s.i >= len(s.src) {
			return
		}
		switch ch := s.src[s.i]; {
		case ch == '\'' || ch == '"':
			s.str()
			continue
		case ch == '`':
			s.template()
			continue
		case ch == c && depth == 0:
			s.i++
			return
		case ch == '(' || ch == '[' || ch == '{':
			depth++
		case ch == ')' || ch == ']' || ch == '}':
			depth--
		}
		s.i++
	}
}
