// trace_prompts.go — where the prompt text of this build is declared, for
// the trace's provenance (D354): a part that is a constant of the build, or
// a builder's output, names its Go declaration (Prov kind "go": file, line,
// name). The table is kept true by TestPromptSourcesTrue, which reads each
// file and finds the declaration on its line.
package main

// promptDecl is a declaration's place in this backend's sources.
type promptDecl struct {
	file string
	line int
}

// promptSources: every prompt constant and builder a request's parts name.
var promptSources = map[string]promptDecl{
	"reminderRule":      {"asks.go", 290},
	"compactedNote":     {"asks.go", 291},
	"reminderText":      {"asks.go", 329},
	"liveRule":          {"live_prompt.go", 34},
	"taskBlock":         {"asks.go", 216},
	"maskStub":          {"compact.go", 574},
	"summarizerSystem":  {"compact.go", 721},
	"judgePrompt":       {"judge.go", 40},
	"titlePrompt":       {"title.go", 14},
	"tileBasePrompt":    {"tile_prompt.go", 166},
	"tileSeveralPrompt": {"tile_several.go", 105},
	"tileEnvBlock":      {"tile_prompt.go", 211},
	"tileInstructions":  {"tile_prompt.go", 297},
	"tileMCPBlock":      {"tile_tools.go", 639},
	"sandboxPrompt":     {"sandbox_tools.go", 255},
	"notesBlock":        {"recall.go", 243},
	"unwatchedLine":     {"notify.go", 111},
	"projectPromptFor":  {"project_gate.go", 445},
	"coordPromptFor":    {"coord_prompt.go", 75},
	"coordSystemFor":    {"coord_prompt.go", 89},
	"wsSystem":          {"ws_prompt.go", 36},
	"traceSharedLine":   {"trace_sections.go", 23},
	"traceSkillsHead":   {"trace_sections.go", 24},
	"traceSummaryHead":  {"trace_sections.go", 25},
	"traceDateLine":     {"trace_sections.go", 30},
	"assembleContext":   {"context.go", 26},
	"withImages":        {"attach.go", 359},
	"tileSystemPrompt":  {"tile_prompt.go", 370},
	"forkHere":          {"fork.go", 75},
	"forkElsewhere":     {"fork.go", 76},
}

func promptFile(name string) string { return promptSources[name].file }
func promptLine(name string) int    { return promptSources[name].line }

// goProv is the source of text a declaration of the build wrote.
func goProv(name string) *traceProv {
	d := promptSources[name]
	return &traceProv{Kind: "go", Name: name, File: d.file, Line: d.line}
}
