// answer_schema.go — an answer that must fit a JSON schema (D411): the
// schemas a caller may ask for, the check, and how a text is read as one.
//
// The subset is what an answer needs and every model writes: type,
// properties, required, enum, const, items, additionalProperties,
// minItems/maxItems, minimum/maximum (and the exclusive ones),
// minLength/maxLength, pattern, anyOf. A keyword outside it is refused where
// the schema is given, never passed over: a caller must not believe
// something is checked that isn't. Descriptions and the like are for the
// model and allowed.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxAnswerSchema = 64 << 10
	maxSchemaDepth  = 24
	maxAnswerFaults = 8 // said back at once
)

type answerSchema struct {
	types      []string
	props      map[string]*answerSchema
	required   []string
	closed     bool          // additionalProperties: false
	more       *answerSchema // … or what they must be
	items      *answerSchema
	enum       []any
	constant   *any
	anyOf      []*answerSchema
	minItems   *int
	maxItems   *int
	minLen     *int
	maxLen     *int
	min, max   *float64
	above, und *float64 // exclusiveMinimum, exclusiveMaximum
	pattern    *regexp.Regexp
}

var schemaTypes = []string{"object", "array", "string", "number", "integer", "boolean", "null"}

// schemaNotes are keywords that say something to a reader and check nothing.
var schemaNotes = map[string]bool{"description": true, "title": true, "default": true, "examples": true, "$schema": true, "$comment": true, "$id": true}

const schemaKnown = "type, properties, required, enum, const, items, additionalProperties, minItems, maxItems, minimum, maximum, exclusiveMinimum, exclusiveMaximum, minLength, maxLength, pattern, anyOf"

func compileAnswerSchema(raw json.RawMessage) (*answerSchema, error) {
	if len(raw) > maxAnswerSchema {
		return nil, fmt.Errorf("it is %d KiB, at most %d", len(raw)>>10, maxAnswerSchema>>10)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, errors.New("it is not JSON")
	}
	return compileSchema(v, "", 0)
}

// schemaAt names a place in a schema for its author.
func schemaAt(at string) string { return orStr(strings.TrimPrefix(at, "."), "the schema") }

func compileSchema(v any, at string, depth int) (*answerSchema, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an object: a JSON Schema", schemaAt(at))
	}
	if depth > maxSchemaDepth {
		return nil, fmt.Errorf("%s is nested deeper than %d", schemaAt(at), maxSchemaDepth)
	}
	s := &answerSchema{}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys) // one order, so one error
	for _, k := range keys {
		x := m[k]
		bad := func(want string) error { return fmt.Errorf("%s: %s must be %s", schemaAt(at), k, want) }
		var err error
		switch k {
		case "type":
			if s.types, ok = schemaTypeList(x); !ok {
				return nil, bad("one of " + strings.Join(schemaTypes, ", ") + ", or a list of them")
			}
		case "properties":
			ps, ok := x.(map[string]any)
			if !ok {
				return nil, bad("an object")
			}
			s.props = map[string]*answerSchema{}
			names := make([]string, 0, len(ps))
			for n := range ps {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				if s.props[n], err = compileSchema(ps[n], at+"."+n, depth+1); err != nil {
					return nil, err
				}
			}
		case "required":
			if s.required, ok = stringList(x); !ok {
				return nil, bad("a list of names")
			}
		case "additionalProperties":
			if b, isBool := x.(bool); isBool {
				s.closed = !b
			} else if s.more, err = compileSchema(x, at+".*", depth+1); err != nil {
				return nil, err
			}
		case "items":
			if s.items, err = compileSchema(x, at+"[]", depth+1); err != nil {
				return nil, err
			}
		case "enum":
			if s.enum, ok = x.([]any); !ok || len(s.enum) == 0 {
				return nil, bad("a list of values")
			}
		case "const":
			s.constant = &x
		case "anyOf":
			list, ok := x.([]any)
			if !ok || len(list) == 0 {
				return nil, bad("a list of schemas")
			}
			for i, y := range list {
				one, err := compileSchema(y, fmt.Sprintf("%s.anyOf[%d]", at, i), depth+1)
				if err != nil {
					return nil, err
				}
				s.anyOf = append(s.anyOf, one)
			}
		case "minItems", "maxItems", "minLength", "maxLength":
			f, ok := x.(float64)
			if !ok || f < 0 || f != math.Trunc(f) || f > 1<<30 {
				return nil, bad("a count")
			}
			n := int(f)
			*map[string]**int{"minItems": &s.minItems, "maxItems": &s.maxItems, "minLength": &s.minLen, "maxLength": &s.maxLen}[k] = &n
		case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum":
			f, ok := x.(float64)
			if !ok {
				return nil, bad("a number")
			}
			*map[string]**float64{"minimum": &s.min, "maximum": &s.max, "exclusiveMinimum": &s.above, "exclusiveMaximum": &s.und}[k] = &f
		case "pattern":
			p, ok := x.(string)
			if !ok {
				return nil, bad("a regular expression")
			}
			if s.pattern, err = regexp.Compile(p); err != nil {
				return nil, bad("a regular expression without lookaround or back references")
			}
		default:
			if !schemaNotes[k] {
				return nil, fmt.Errorf("%s: %q is not checked here, so it can't be asked for (%s)", schemaAt(at), k, schemaKnown)
			}
		}
	}
	return s, nil
}

func schemaTypeList(x any) ([]string, bool) {
	if t, ok := x.(string); ok {
		return []string{t}, slices.Contains(schemaTypes, t)
	}
	list, ok := stringList(x)
	for _, t := range list {
		ok = ok && slices.Contains(schemaTypes, t)
	}
	return list, ok && len(list) > 0
}

func stringList(x any) ([]string, bool) {
	list, ok := x.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// check is what of v doesn't fit, each with its place, at most
// maxAnswerFaults (nil: it fits).
func (s *answerSchema) check(v any) []string {
	var faults []string
	s.walk(v, "", &faults)
	return faults
}

func (s *answerSchema) walk(v any, at string, faults *[]string) {
	fault := func(format string, a ...any) {
		if len(*faults) < maxAnswerFaults {
			*faults = append(*faults, orStr(strings.TrimPrefix(at, "."), "the answer")+" "+fmt.Sprintf(format, a...))
		}
	}
	if len(s.types) > 0 && !slices.ContainsFunc(s.types, func(t string) bool { return isSchemaType(v, t) }) {
		fault("must be %s, not %s", strings.Join(s.types, " or "), jsonKindOf(v))
		return // what follows would only repeat it
	}
	if s.enum != nil && !slices.ContainsFunc(s.enum, func(x any) bool { return reflect.DeepEqual(x, v) }) {
		fault("must be one of %s", clip(jsonText(s.enum), 300))
	}
	if s.constant != nil && !reflect.DeepEqual(*s.constant, v) {
		fault("must be %s", clip(jsonText(*s.constant), 300))
	}
	switch v := v.(type) {
	case map[string]any:
		for _, n := range s.required {
			if _, has := v[n]; !has {
				fault("needs %q", n)
			}
		}
		names := make([]string, 0, len(v))
		for n := range v {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			switch p := s.props[n]; {
			case p != nil:
				p.walk(v[n], at+"."+n, faults)
			case s.closed:
				fault("may not have %q", clip(n, 80))
			case s.more != nil:
				s.more.walk(v[n], at+"."+clip(n, 80), faults)
			}
		}
	case []any:
		if s.minItems != nil && len(v) < *s.minItems {
			fault("must have at least %d entries, has %d", *s.minItems, len(v))
		}
		if s.maxItems != nil && len(v) > *s.maxItems {
			fault("may have at most %d entries, has %d", *s.maxItems, len(v))
		}
		if s.items != nil {
			for i, x := range v {
				s.items.walk(x, fmt.Sprintf("%s[%d]", at, i), faults)
			}
		}
	case string:
		n := utf8.RuneCountInString(v)
		if s.minLen != nil && n < *s.minLen {
			fault("must have at least %d characters, has %d", *s.minLen, n)
		}
		if s.maxLen != nil && n > *s.maxLen {
			fault("may have at most %d characters, has %d", *s.maxLen, n)
		}
		if s.pattern != nil && !s.pattern.MatchString(v) {
			fault("must match %s", s.pattern)
		}
	case float64:
		if s.min != nil && v < *s.min || s.above != nil && v <= *s.above {
			fault("is too small: %v", v)
		}
		if s.max != nil && v > *s.max || s.und != nil && v >= *s.und {
			fault("is too large: %v", v)
		}
	}
	if len(s.anyOf) > 0 {
		var first string
		for _, one := range s.anyOf {
			sub := one.check(v)
			if len(sub) == 0 {
				return
			}
			if first == "" {
				first = sub[0]
			}
		}
		fault("fits none of the %d forms it may have (the first: %s)", len(s.anyOf), first)
	}
}

func isSchemaType(v any, t string) bool {
	if t == "integer" {
		f, ok := v.(float64)
		return ok && f == math.Trunc(f)
	}
	return jsonKindOf(v) == t
}

func jsonKindOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	}
	return "object"
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

// --- an answer's text -------------------------------------------------------------

var fencedJSON = regexp.MustCompile("(?s)```[a-zA-Z0-9]*[ \t]*\r?\n(.*?)\r?\n?[ \t]*```")

// structuredAnswer reads text as an answer that fits schema: its JSON,
// compact, or why it isn't one. A model puts JSON in a code fence, and
// sometimes a sentence around it: the fence comes off, and one fenced block
// in a text is what it meant.
func structuredAnswer(schema json.RawMessage, text string) (answer string, faults []string) {
	s, err := compileAnswerSchema(schema)
	if err != nil {
		return "", []string{"the schema: " + err.Error()} // checked where it was given
	}
	body := strings.TrimSpace(text)
	if !json.Valid([]byte(body)) {
		if m := fencedJSON.FindAllStringSubmatch(body, 2); len(m) == 1 {
			body = strings.TrimSpace(m[0][1])
		}
	}
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		if body == "" {
			return "", []string{"the answer is empty"}
		}
		return "", []string{"the answer is not JSON (" + err.Error() + ")"}
	}
	if faults := s.check(v); len(faults) > 0 {
		return "", faults
	}
	var b bytes.Buffer
	if json.Compact(&b, []byte(body)) != nil {
		return "", []string{"the answer is not JSON"}
	}
	return b.String(), nil
}
