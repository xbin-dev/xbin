// workflow_script.go — a workflow's script as text (D411): what it may be,
// its meta, and its errors by the script's own lines.
//
// The model writes the body of an async function, with `export const meta =
// {…}` first, as it writes modules. Nothing of it runs here: it is parsed
// (goja's parser), meta is read from the tree — literals only, so a name and
// the phases are known before a line runs — and the body is put in its
// function on the line it was on, so every position stays the script's.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

const (
	maxWorkflowScript = 64 << 10  // bytes of script
	maxWorkflowArgs   = 256 << 10 // … of args
	maxWorkflowResult = 256 << 10 // … of what it returns
	maxWorkflowPrompt = 512 << 10 // … of one agent()'s prompt
	maxWorkflowItems  = 1000      // entries of one parallel() or pipeline()
	maxWorkflowPhases = 100
	workflowSource    = "workflow.js" // the script's name in a stack
	workflowOpen      = "(async function () {"
	workflowClose     = "\n})"
)

// workflowMeta is a script's meta.
type workflowMeta struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Phases      []workflowMetaPhase `json:"phases"`
}

type workflowMetaPhase struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

// workflowScript is a script that parsed: what the VM is given, and its meta.
type workflowScript struct {
	Code string // the wrapped source
	Meta workflowMeta
}

// exportMeta is the one piece of module syntax a script may have, after
// blanks, comments and a 'use strict'.
var exportMeta = regexp.MustCompile(`^(?:\s+|//[^\n]*\n|/\*(?s:.*?)\*/|(?:'use strict'|"use strict");?)*(export)\s+(?:const|let|var)\s+meta\b`)

const metaExample = `export const meta = { name: 'review', description: 'Review the change', phases: [{ title: 'Find' }] }`

// parseWorkflow reads a script. Its errors are for the model that wrote it:
// what is wrong, and on which line.
func parseWorkflow(src string) (*workflowScript, error) {
	if strings.TrimSpace(src) == "" {
		return nil, errors.New("the script is empty")
	}
	if len(src) > maxWorkflowScript {
		return nil, fmt.Errorf("the script is %d KiB, at most %d: pass data in args, not in the script", len(src)>>10, maxWorkflowScript>>10)
	}
	if !utf8.ValidString(src) {
		return nil, errors.New("the script is not UTF-8 text")
	}
	if m := exportMeta.FindStringSubmatchIndex(src); m != nil { // blanked, so that nothing moves
		src = src[:m[2]] + "      " + src[m[3]:]
	}
	code := workflowOpen + src + workflowClose
	prg, err := parser.ParseFile(nil, workflowSource, code, 0, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, scriptSyntax(src, err)
	}
	fn := onlyFunction(prg)
	if fn == nil {
		return nil, errors.New("the script closes a brace it didn't open: it must be the body of one function")
	}
	meta, err := readMeta(prg.File, fn.Body.List)
	if err != nil {
		return nil, err
	}
	return &workflowScript{Code: code, Meta: meta}, nil
}

// onlyFunction is the wrapper, when the source is that and nothing else.
func onlyFunction(prg *ast.Program) *ast.FunctionLiteral {
	if len(prg.Body) != 1 {
		return nil
	}
	st, ok := prg.Body[0].(*ast.ExpressionStatement)
	if !ok {
		return nil
	}
	fn, _ := st.Expression.(*ast.FunctionLiteral)
	return fn
}

// scriptSyntax words the parser's first error, with the line it is on.
func scriptSyntax(src string, err error) error {
	msg, line := err.Error(), 0
	var list parser.ErrorList
	if errors.As(err, &list) && len(list) > 0 {
		msg, line = list[0].Message, list[0].Position.Line
	}
	if n := strings.Count(src, "\n") + 1; line > n { // what it met there is the wrapper's end
		return fmt.Errorf("syntax error: the script ends on line %d inside something it never closes: a brace, a bracket, a call or a text", n)
	}
	hint := ""
	if text := sourceLine(src, line); text != "" {
		hint = "\n  " + clip(strings.TrimSpace(text), 160)
		if w, _, _ := strings.Cut(strings.TrimSpace(text), " "); w == "import" || w == "export" {
			hint += "\nA script is the body of a function, not a module: no import, and no export but `export const meta = …` first."
		}
	}
	return fmt.Errorf("syntax error on line %d: %s%s", line, msg, hint)
}

func sourceLine(src string, line int) string {
	lines := strings.Split(src, "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}

// readMeta finds the script's own `meta` among its top statements.
func readMeta(f *file.File, body []ast.Statement) (workflowMeta, error) {
	var meta workflowMeta
	val := metaValue(body)
	if val == nil {
		return meta, errors.New("the script needs its meta first: " + metaExample)
	}
	v, err := literal(f, val)
	if err != nil {
		return meta, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return meta, errors.New("meta must be an object: " + metaExample)
	}
	if meta.Name, ok = m["name"].(string); !ok || strings.TrimSpace(meta.Name) == "" {
		return meta, errors.New("meta.name must be a short text: " + metaExample)
	}
	meta.Name = flatClip(meta.Name, 80)
	if d, has := m["description"]; has {
		if meta.Description, ok = d.(string); !ok {
			return meta, errors.New("meta.description must be a text")
		}
		meta.Description = flatClip(meta.Description, 300)
	}
	raw, has := m["phases"]
	if !has || raw == nil {
		return meta, nil
	}
	list, ok := raw.([]any)
	if !ok || len(list) > maxWorkflowPhases {
		return meta, fmt.Errorf("meta.phases must be a list of {title, detail}, at most %d", maxWorkflowPhases)
	}
	for _, x := range list {
		var p workflowMetaPhase
		switch x := x.(type) {
		case string:
			p.Title = x
		case map[string]any:
			p.Title, _ = x["title"].(string)
			p.Detail, _ = x["detail"].(string)
		}
		if p.Title = flatClip(p.Title, 80); p.Title == "" {
			return meta, errors.New("each of meta.phases needs a title: phases: [{ title: 'Find' }]")
		}
		p.Detail = flatClip(p.Detail, 200)
		meta.Phases = append(meta.Phases, p)
	}
	return meta, nil
}

func metaValue(body []ast.Statement) ast.Expression {
	for _, st := range body {
		var list []*ast.Binding
		switch st := st.(type) {
		case *ast.LexicalDeclaration:
			list = st.List
		case *ast.VariableStatement:
			list = st.List
		}
		for _, b := range list {
			if id, ok := b.Target.(*ast.Identifier); ok && id.Name == "meta" && b.Initializer != nil {
				return b.Initializer
			}
		}
	}
	return nil
}

// literal is the value of an expression that is one, and of nothing else:
// no name is looked up and no code runs.
func literal(f *file.File, x ast.Expression) (any, error) {
	switch x := x.(type) {
	case *ast.StringLiteral:
		return x.Value.String(), nil
	case *ast.NumberLiteral:
		return x.Value, nil
	case *ast.BooleanLiteral:
		return x.Value, nil
	case *ast.NullLiteral:
		return nil, nil
	case *ast.UnaryExpression:
		if n, ok := x.Operand.(*ast.NumberLiteral); ok && x.Operator == token.MINUS && !x.Postfix {
			return "-" + n.Literal, nil
		}
	case *ast.TemplateLiteral:
		if x.Tag == nil && len(x.Expressions) == 0 && len(x.Elements) == 1 {
			return x.Elements[0].Parsed.String(), nil
		}
	case *ast.ArrayLiteral:
		out := []any{}
		for _, e := range x.Value {
			if e == nil {
				return nil, notLiteral(f, x)
			}
			v, err := literal(f, e)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case *ast.ObjectLiteral:
		out := map[string]any{}
		for _, p := range x.Value {
			k, ok := p.(*ast.PropertyKeyed)
			if !ok || k.Computed || k.Kind != ast.PropertyKindValue {
				return nil, notLiteral(f, x)
			}
			key, ok := k.Key.(*ast.StringLiteral) // a bare name's key is one too
			if !ok {
				return nil, notLiteral(f, x)
			}
			v, err := literal(f, k.Value)
			if err != nil {
				return nil, err
			}
			out[key.Value.String()] = v
		}
		return out, nil
	}
	return nil, notLiteral(f, x)
}

func notLiteral(f *file.File, x ast.Expression) error {
	line := 0
	if f != nil {
		line = f.Position(int(x.Idx0()) - 1).Line
	}
	return fmt.Errorf("line %d: meta must be a plain literal, read before the script runs: no names, calls, spreads or ${…} in it", line)
}

// workflowArgs is the script's args as JSON ("" = none given). A model
// that wrote its JSON into a string meant the JSON.
func workflowArgs(raw json.RawMessage) (string, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return "", nil
	}
	var text string
	if json.Unmarshal([]byte(s), &text) == nil {
		if t := strings.TrimSpace(text); (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
			s = t
		}
	}
	if !json.Valid([]byte(s)) {
		return "", errors.New("args is not JSON")
	}
	if len(s) > maxWorkflowArgs {
		return "", fmt.Errorf("args is %d KiB, at most %d", len(s)>>10, maxWorkflowArgs>>10)
	}
	return s, nil
}

// A model that writes args.files in its script now and then leaves args out
// of the call: seen in the script's text (a prompt that names args.x looks the same, and
// the error says the way on), it is told at once, and no workflow is made
// to fail. A script that looks whether there are any is left alone.
var (
	readsArgs   = regexp.MustCompile(`(?m)(?:^|[^.\w$'"/])args\s*(?:\.[A-Za-z_$]|\[)|=\s*args\s*(?:;|$)`)
	weighsArgs  = regexp.MustCompile(`\b(?:const|let|var)\s+args\b|\btypeof\s+args\b|\bargs\s*(?:&&|\|\||\?|=[^=>])|!\s*args\b|\bif\s*\(\s*args\b|[(,]\s*args\s*[,)]\s*(?:=>|\{)`)
	errArgsLeft = errors.New(`the script reads args, and this call gives none: pass them beside the script, e.g. "args": {"files": ["a.js", "b.js"]}; if it only names args in a text, give "args": {}`)
)

func argsLeftOut(script, args string) bool {
	return args == "" && readsArgs.MatchString(script) && !weighsArgs.MatchString(script)
}
