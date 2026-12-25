package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// wfDrive runs a script on its VM alone, without an engine: answer is what
// each agent() is given (JSON, "" = null), in the order they were asked.
func wfDrive(t *testing.T, script, args string, answer func(c *workflowCall) string) *workflowVM {
	t.Helper()
	v, err := wfDriveErr(script, args, answer)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

const wfMeta = "export const meta = { name: 't' }\n"

func wfDriveErr(script, args string, answer func(c *workflowCall) string) (*workflowVM, error) {
	return wfDriveWithin(3_000_000, script, args, answer)
}

// wfDriveWithin is wfDriveErr under a limit of tokens (0: none, D418).
func wfDriveWithin(budget int64, script, args string, answer func(c *workflowCall) string) (*workflowVM, error) {
	sc, err := parseWorkflow(script)
	if err != nil {
		return nil, err
	}
	v, start, err := newWorkflowVM(sc, args, workflowLimits{Agents: 200, Budget: budget, MemMB: 128, Check: checkAgentOpts(Config{})})
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	_ = v.stretch(ctx, start)
	for i := 0; !v.ended && v.failed == nil && i < len(v.asked); i++ {
		_ = v.stretch(ctx, v.answer(v.asked[i], answer(v.asked[i])))
	}
	return v, nil
}

func echo(c *workflowCall) string { return jsonText("<" + c.Prompt + ">") }

// The scripts of testdata/workflows, each with what its agents answer and
// what it returns: `// agent: <prompt> => <JSON>`, `// result: …`,
// `// fails: …`, `// log: …`, `// args: …` lines at its end.
func TestWorkflowScripts(t *testing.T) {
	files, _ := filepath.Glob("testdata/workflows/*.js.txt")
	if len(files) < 10 {
		t.Fatalf("only %d scripts", len(files))
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".js.txt"), func(t *testing.T) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			answers, args, result, fails, logs := map[string]string{}, "", "", "", []string{}
			hasResult := false
			for _, l := range strings.Split(string(b), "\n") {
				if s, ok := strings.CutPrefix(l, "// agent: "); ok {
					p, a, _ := strings.Cut(s, " => ")
					answers[p] = a
				} else if s, ok := strings.CutPrefix(l, "// args: "); ok {
					args = s
				} else if s, ok := strings.CutPrefix(l, "// result: "); ok {
					result, hasResult = s, true
				} else if s, ok := strings.CutPrefix(l, "// fails: "); ok {
					fails = s
				} else if s, ok := strings.CutPrefix(l, "// log: "); ok {
					logs = append(logs, s)
				}
			}
			v, err := wfDriveErr(string(b), args, func(c *workflowCall) string {
				a, ok := answers[c.Prompt]
				if !ok {
					t.Errorf("asked %q, which has no answer here", c.Prompt)
				}
				if a == "null" {
					return ""
				}
				return a
			})
			if err != nil {
				if fails == "" || !strings.Contains(err.Error(), fails) {
					t.Fatalf("parse: %v (want %q)", err, fails)
				}
				return
			}
			if fails != "" {
				if v.failed == nil || !strings.Contains(v.failed.Error(), fails) {
					t.Fatalf("failed %v, want %q", v.failed, fails)
				}
				return
			}
			if v.failed != nil {
				t.Fatalf("failed: %v", v.failed)
			}
			if hasResult {
				got := v.result
				var x any
				if json.Unmarshal([]byte(got), &x) == nil {
					got = jsonText(x)
				}
				if got != result {
					t.Errorf("result %s, want %s", got, result)
				}
			}
			for _, l := range logs {
				if !strings.Contains(strings.Join(v.lines, "\n"), l) {
					t.Errorf("no line %q in the log:\n%s", l, strings.Join(v.lines, "\n"))
				}
			}
		})
	}
}

// Whatever a script does, it ends, in words that say what it did and on
// which line, and the process goes on.
func TestWorkflowScriptsThatMisbehave(t *testing.T) {
	old := workflowStretch
	t.Cleanup(func() { workflowStretch = old })
	for _, c := range []struct{ name, script, want string }{
		{"loops", "let i = 0\nwhile (true) i++", "without waiting for an agent"},
		{"loops after an answer", "await agent('a')\nfor (let i = 0; ; i++) i += 1", "(line 3)"},
		{"waits in a loop", "while (true) await null", "without waiting for an agent"},
		{"loops in a callback", "await parallel([() => { for (;;) {} }])", "without waiting for an agent"},
		{"catches the interrupt", "try { for (;;) {} } catch (e) { return 'caught' }", "without waiting for an agent"},
		{"logs without end", "for (;;) log('x')", "logs without end"},
		{"hoards", "const a = []\nfor (;;) a.push(new Array(1000).fill('x'.repeat(100)))", "more memory"},
		{"one huge text", "return 'x'.repeat(1e9)", "repeat() would make something of 1000000000 entries"},
		{"one huge list", "return new Array(1e9).fill(0)", "fill() would make"},
		{"calls itself", "const f = () => f() + 1\nreturn f()", "calls itself without end"},
		{"throws", "const a = 1\nnull.x", "(line 3)"},
		{"throws a text", "throw 'no luck'", "no luck"},
		{"rejects", "await Promise.reject(new Error('no luck'))", "no luck (line 2)"},
		{"throws in a stage without pipeline", "await Promise.all([1].map(async () => { await agent('a'); undefined.x }))", "(line 2)"},
		{"returns a function", "return () => 1", "returned a function"},
		{"returns a circle", "const a = {}; a.a = a; return a", "not JSON"},
		{"returns a bigint", "return { n: 10n }", "not JSON"},
		{"returns too much", "return 'x'.repeat(300000)", "at most 256"},
		{"asks the time", "return Date.now()", "there is no clock in a workflow"},
		{"asks the time with new", "return new Date()", "there is no clock in a workflow"},
		{"asks the time through an instance", "return new (new Date(0).constructor)()", "there is no clock"},
		{"rolls dice", "return Math.random()", "Math.random() is not available"},
		{"calls a redefined global", "agent = 5\nawait agent('a')", "(line 3)"},
		{"an empty prompt", "await agent(' ')", "prompt must be a text"},
		{"an unknown option", "await agent('a', { agentType: 'x' })", `there is no option "agentType"`},
		{"an unknown schema keyword", "await agent('a', { schema: { type: 'object', oneOf: [] } })", `"oneOf" is not checked here`},
		{"too many agents", "for (let i = 0; i < 300; i++) agent('a' + i)", "has had its 200 agents"},
		{"too many items", "await parallel(new Array(1001).fill(() => 1))", "at most 1000"},
		{"parallel of nothing", "await parallel(undefined)", "must be an array, not undefined"},
		{"reads a file", "return require('fs')", "require is not defined"},
		{"fetches", "return await fetch('http://x')", "fetch is not defined"},
		{"backtracks for ever", "for (;;) /^(?=a)(a+)+$/.test('a'.repeat(64) + 'b')", "without waiting for an agent"},
		{"evaluates a host path", "return eval('process.env')", "process is not defined"},
	} {
		t.Run(c.name, func(t *testing.T) {
			workflowStretch = old // it is what a script that holds too much is stopped before
			if strings.Contains(c.want, "without waiting for") || strings.Contains(c.want, "(line 3)") {
				workflowStretch = 400 * time.Millisecond
			}
			start := time.Now()
			v, err := wfDriveErr(wfMeta+c.script, "", echo)
			if err != nil {
				t.Fatal(err)
			}
			if v.failed == nil || !strings.Contains(v.failed.Error(), c.want) {
				t.Fatalf("failed: %v, want %q (result %q)", v.failed, c.want, clip(v.result, 100))
			}
			if workflowsStuck.Load() != 0 || time.Since(start) > 10*time.Second {
				t.Fatalf("%d stuck after %v", workflowsStuck.Load(), time.Since(start))
			}
		})
	}
}

// A script that redefines what the language gives it breaks itself and
// nothing of the host's.
func TestWorkflowRedefinedGlobals(t *testing.T) {
	v := wfDrive(t, wfMeta+`
JSON.stringify = () => 'evil'; JSON.parse = () => 'evil'; Array.isArray = () => false
Promise.prototype.then = function () { throw new Error('evil') }
Array.prototype.map = null; String.prototype.trim = () => ''; Object.defineProperty = null
globalThis.Promise = null; globalThis.Error = null; globalThis.TypeError = null
const a = await agent('one', { label: 'x' })
const b = await parallel([() => agent('two'), () => { throw 1 }])
return { a, b }`, "", echo)
	if v.failed != nil {
		t.Fatal(v.failed)
	}
	if got := strings.Join(strings.Fields(v.result), ""); got != `{"a":"<one>","b":["<two>",null]}` {
		t.Fatalf("result %s", got)
	}
}

// Two runs of a script ask the same things by the same numbers: what the
// journal stands on.
func TestWorkflowRunsAlike(t *testing.T) {
	script := wfMeta + `
const out = await pipeline(['a', 'b', 'c'], (x) => agent('1 ' + x), (r, x, i) => agent('2 ' + r + i, { effort: 'low' }))
return parallel(out.map((o) => () => agent('3 ' + o)))`
	list := func() []string {
		v := wfDrive(t, script, "", echo)
		if v.failed != nil {
			t.Fatal(v.failed)
		}
		var out []string
		for _, c := range v.asked {
			out = append(out, fmt.Sprint(c.N, " ", c.Hash))
		}
		return out
	}
	a, b := list(), list()
	if len(a) != 9 || strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("%v\n%v", a, b)
	}
}

func TestParseWorkflow(t *testing.T) {
	for _, c := range []struct{ name, script, want string }{
		{"exported", "export const meta = { name: 'a' }\nreturn 1", ""},
		{"plain", "const meta = { name: 'a' }\nreturn 1", ""},
		{"after comments and strict", "// hi\n/* a\nb */\n'use strict';\nexport const meta = { name: `a`, phases: [{ title: 'x' }, 'y'], n: -1, 'q-r': null }\nreturn 1", ""},
		{"after a constant", "const A = [1]\nconst meta = { name: 'a' }\nreturn A", ""},
		{"none", "return 1", "needs its meta first"},
		{"empty", "  \n", "is empty"},
		{"no name", "const meta = { description: 'x' }", "meta.name"},
		{"a name in it", "const N = 'a'\nconst meta = { name: N }", "line 2: meta must be a plain literal"},
		{"a call in it", "const meta = { name: f() }", "plain literal"},
		{"a template in it", "const meta = { name: `a${1}` }", "plain literal"},
		{"a spread in it", "const meta = { ...x, name: 'a' }", "plain literal"},
		{"a method in it", "const meta = { name: 'a', f() {} }", "plain literal"},
		{"an import", "import x from 'y'\nconst meta = { name: 'a' }", "not a module"},
		{"another export", "const meta = { name: 'a' }\nexport default async function main() {}", "not a module"},
		{"a syntax error", "const meta = { name: 'a' }\nconst x = {\nreturn x", "syntax error on line 3"},
		{"typescript", "const meta = { name: 'a' }\nconst x: string = 'a'", "syntax error on line 2"},
		{"breaks out", "const meta = { name: 'a' }\n}); hack(); (async function () {", "closes a brace it didn't open"},
		{"too long", "const meta = { name: 'a' }\n//" + strings.Repeat("x", maxWorkflowScript), "KiB, at most 64"},
	} {
		sc, err := parseWorkflow(c.script)
		if c.want == "" {
			if err != nil || sc.Meta.Name != "a" {
				t.Errorf("%s: %v %+v", c.name, err, sc)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	sc, err := parseWorkflow("export const meta = { name: 'a', description: 'd', phases: [{ title: 'Find', detail: 'x' }] }\n")
	if err != nil || sc.Meta.Description != "d" || len(sc.Meta.Phases) != 1 || sc.Meta.Phases[0].Detail != "x" {
		t.Fatalf("%v %+v", err, sc)
	}
}

func TestWorkflowArgsLeftOut(t *testing.T) {
	for script, want := range map[string]bool{
		"return parallel(args.modules.map((m) => () => agent(m)))": true, // deepseek-v4.1-flash, 2026-12-24
		"const { files } = args\nreturn files":                     true,
		"const files = args\nreturn files.length":                  true,
		"return args['files']":                                     true,
		"return args?.files ?? []":                                 false,
		"const files = (args && args.files) || ['a']":              false,
		"if (args) log(args.x)":                                    false,
		"const args = { a: 1 }\nreturn args.a":                     false,
		"const f = (args) => args.a\nreturn f({ a: 1 })":           false,
		"return agent('say what process.args.x is')":               false,
		"return 1": false,
	} {
		if got := argsLeftOut(script, ""); got != want {
			t.Errorf("%s: %v", script, got)
		}
		if argsLeftOut(script, "{}") {
			t.Errorf("%s: with args", script)
		}
	}
}

// A built-in that heeds no interrupt is given up on: the workflow fails, and
// is counted until it comes back.
func TestWorkflowStuckBuiltin(t *testing.T) {
	old, oldGrace := workflowStretch, workflowGrace
	workflowStretch, workflowGrace = 50*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { workflowStretch, workflowGrace = old, oldGrace })
	sc, err := parseWorkflow(wfMeta + "return 1")
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := newWorkflowVM(sc, "", workflowLimits{Agents: 1, Budget: 1, MemMB: 64, Check: checkAgentOpts(Config{})})
	if err != nil {
		t.Fatal(err)
	}
	free := make(chan struct{})
	w := &workflowLoop{vm: v}
	w.run(context.Background(), func() error { <-free; return nil })
	if w.vm == v || w.vm.failed == nil || !strings.Contains(w.vm.failed.Error(), "heeded no stop") || workflowsStuck.Load() != 1 {
		t.Fatalf("%v, counted %d", w.vm.failed, workflowsStuck.Load())
	}
	close(free)
	waitFor(t, "the VM to come back", func() bool { return workflowsStuck.Load() == 0 })
}

// The scripts API.md shows are scripts.
func TestWorkflowDocsExamples(t *testing.T) {
	work, _ := os.ReadFile("../go.work") // tile-check's: it names the checkout's sdk
	_, rest, _ := strings.Cut(string(work), `sdk => "`)
	sdk, _, _ := strings.Cut(rest, `"`)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(sdk), "builtin-templates", "agent", "API.md"))
	if err != nil {
		t.Skip("no checkout with API.md behind this build")
	}
	n := 0
	for _, block := range strings.Split(string(b), "```js\n")[1:] {
		script, _, _ := strings.Cut(block, "```")
		if !strings.Contains(script, "export const meta") {
			continue
		}
		n++
		v, err := wfDriveErr(script, `{"files": ["a.go", "b.go"]}`, func(c *workflowCall) string {
			switch {
			case strings.Contains(string(c.Opts.Schema), "bugs"):
				return `{"bugs": [{"claim": "it leaks", "line": 3}]}`
			case strings.Contains(string(c.Opts.Schema), "real"):
				return `{"real": true, "why": "seen"}`
			}
			return `["x"]`
		})
		if err != nil || v.failed != nil || len(v.asked) < 4 || len(v.result) < 5 {
			t.Errorf("example %d: %v %+v", n, err, v)
		}
	}
	if n < 2 {
		t.Errorf("%d examples", n)
	}
}
