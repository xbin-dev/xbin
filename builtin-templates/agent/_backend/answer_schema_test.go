package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const bugsSchema = `{"type":"object","description":"the bugs","required":["bugs"],"additionalProperties":false,"properties":{
  "bugs":{"type":"array","maxItems":3,"items":{"type":"object","required":["file","line"],"properties":{
    "file":{"type":"string","minLength":1,"pattern":"^[a-z./]+$"},"line":{"type":"integer","minimum":1},"severity":{"enum":["high","low",null]}}}},
  "note":{"anyOf":[{"type":"null"},{"type":"string","maxLength":5}]},
  "score":{"type":["number","null"],"exclusiveMaximum":1},
  "kind":{"const":"x"}}}`

func TestAnswerSchema(t *testing.T) {
	for _, c := range []struct{ answer, want string }{
		{`{"bugs":[]}`, ""},
		{`{"bugs":[{"file":"a.go","line":3,"severity":null}],"note":"ok","score":0.5,"kind":"x"}`, ""},
		{`{"bugs":[{"file":"a.go","line":3.0}],"note":null,"score":null}`, ""},
		{`[]`, "the answer must be object, not array"},
		{`{}`, `the answer needs "bugs"`},
		{`{"bugs":[{"file":"a.go"}]}`, `bugs[0] needs "line"`},
		{`{"bugs":[{"file":"a.go","line":0}]}`, "bugs[0].line is too small: 0"},
		{`{"bugs":[{"file":"a.go","line":1.5}]}`, "bugs[0].line must be integer, not number"},
		{`{"bugs":[{"file":"","line":1}]}`, "bugs[0].file must have at least 1 characters, has 0"},
		{`{"bugs":[{"file":"A b","line":1}]}`, "bugs[0].file must match ^[a-z./]+$"},
		{`{"bugs":[{"file":"a","line":1,"severity":"mid"}]}`, `bugs[0].severity must be one of ["high","low",null]`},
		{`{"bugs":[1,2,3,4]}`, "bugs may have at most 3 entries, has 4; bugs[0] must be object, not number"},
		{`{"bugs":[],"more":1}`, `the answer may not have "more"`},
		{`{"bugs":[],"note":"too long"}`, "note fits none of the 2 forms it may have (the first: the answer must be null, not string)"},
		{`{"bugs":[],"score":1}`, "score is too large: 1"},
		{`{"bugs":[],"kind":"y"}`, `kind must be "x"`},
		{`{"bugs":[`, "the answer is not JSON"},
		{``, "the answer is empty"},
		{"```json\n{\"bugs\": []}\n```", ""},
		{"Here it is:\n\n```\n{\"bugs\": []}\n```\nThat is all.", ""},
		{"Here:\n```json\n{\"bugs\": []}\n```\nor\n```json\n{}\n```", "the answer is not JSON"},
	} {
		got, faults := structuredAnswer(json.RawMessage(bugsSchema), c.answer)
		if c.want == "" {
			if len(faults) > 0 || !json.Valid([]byte(got)) || strings.ContainsAny(got, "\n`") {
				t.Errorf("%s: %v (%s)", c.answer, faults, got)
			}
			continue
		}
		if !strings.Contains(strings.Join(faults, "; "), c.want) {
			t.Errorf("%s: %v, want %q", c.answer, faults, c.want)
		}
	}
	many := `{"bugs":[` + strings.Repeat(`{"file":1},`, 2) + `{"file":1}],"a":1,"b":1,"c":1,"d":1,"e":1}`
	if _, faults := structuredAnswer(json.RawMessage(bugsSchema), many); len(faults) != maxAnswerFaults {
		t.Errorf("%d faults said: %v", len(faults), faults)
	}
}

func TestAnswerSchemaRefused(t *testing.T) {
	for _, c := range []struct{ schema, want string }{
		{`"object"`, "the schema must be an object"},
		{`{"type":"map"}`, "the schema: type must be one of"},
		{`{"type":"object","properties":{"a":{"oneOf":[]}}}`, `a: "oneOf" is not checked here`},
		{`{"type":"array","items":{"type":"string","format":"date"}}`, `[]: "format" is not checked here`},
		{`{"$ref":"#/x"}`, `"$ref" is not checked here`},
		{`{"enum":[]}`, "enum must be a list of values"},
		{`{"required":"a"}`, "required must be a list of names"},
		{`{"minItems":-1}`, "minItems must be a count"},
		{`{"minimum":"1"}`, "minimum must be a number"},
		{`{"pattern":"(?=a)"}`, "without lookaround"},
		{`{"anyOf":[{"type":"x"}]}`, "anyOf[0]: type must be"},
		{strings.Repeat(`{"items":`, 30) + `{}` + strings.Repeat(`}`, 30), "nested deeper than 24"},
		{`{"title":"` + strings.Repeat("x", maxAnswerSchema) + `"}`, "KiB, at most 64"},
	} {
		if _, err := compileAnswerSchema(json.RawMessage(c.schema)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", clip(c.schema, 80), err, c.want)
		}
	}
	for _, ok := range []string{`{}`, `{"title":"t","description":"d","default":1,"examples":[1],"$schema":"x","$comment":"y"}`, `{"additionalProperties":{"type":"number"}}`} {
		if _, err := compileAnswerSchema(json.RawMessage(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}
