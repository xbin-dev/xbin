// trace_sections.go — the sections of a request's system message and the
// sources of its messages, recorded as the context is assembled
// (assembleContext; D354): each section's kind (the protocol's part kinds:
// sys.base, sys.task, …) and where it came from — a constant of the build
// (promptSources), the run's configuration, the class, an instruction file
// with its path, hash and cut, live state, the notes, the task ledger, a
// summary. Nothing here changes a byte of what is sent: the sections are
// offsets into the text the assembly writes as it always did.
package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Text the assembly writes, named so a part can say where it came from
// (promptSources).
const (
	traceSharedLine  = "\n\nThis conversation is shared: each person's message starts with [their id]."
	traceSkillsHead  = "\n\n# Skills (call skill_view to load one's full steps)\n"
	traceSummaryHead = "\n\n# Summary of earlier conversation\n"
)

// traceDateLine is the system message's date line: the day only, so the
// prefix stays the same within a day and the provider's cache keeps hitting.
func traceDateLine(t time.Time) string {
	return fmt.Sprintf("\n\nToday's date (UTC): %s.", t.UTC().Format("2006-01-02"))
}

// sysSecs writes the system message and remembers its sections.
type sysSecs struct {
	b    strings.Builder
	secs []traceSec
}

func (s *sysSecs) add(kind string, src *traceProv, text string) {
	if text == "" {
		return
	}
	start := s.b.Len()
	s.b.WriteString(text)
	s.secs = append(s.secs, traceSec{kind: kind, src: src, start: start, end: s.b.Len()})
}

// addSplit writes text cut into its own sections (offsets relative to it).
func (s *sysSecs) addSplit(text string, secs []traceSec) {
	start := s.b.Len()
	s.b.WriteString(text)
	for _, sc := range secs {
		sc.start += start
		sc.end += start
		s.secs = append(s.secs, sc)
	}
}

// --- the base prompt's own sections ------------------------------------------

// sysRegistry: system prompts this process rendered from parts it knows
// (the tile prompt: the coding prompt, the environment, each instruction
// file; its MCP servers' instructions), by their exact text — the base
// section of a request is cut into them when it is one of these.
var sysRegistry struct {
	mu sync.Mutex
	m  map[string][]traceSec
}

// registerSys remembers text's sections (relative offsets).
func registerSys(text string, secs []traceSec) {
	sysRegistry.mu.Lock()
	defer sysRegistry.mu.Unlock()
	if sysRegistry.m == nil || len(sysRegistry.m) > 256 {
		sysRegistry.m = map[string][]traceSec{}
	}
	sysRegistry.m[text] = secs
}

func registeredSys(text string) ([]traceSec, bool) {
	sysRegistry.mu.Lock()
	defer sysRegistry.mu.Unlock()
	secs, ok := sysRegistry.m[text]
	return secs, ok
}

// baseSecs cuts a request's base prompt into what it is made of: a
// rendering this process registered; else the agent's prompt and its
// class's addendum (Config.setClass); else one section.
func baseSecs(run *Run, cfg Config, base string) []traceSec {
	if secs, ok := registeredSys(base); ok {
		return secs
	}
	src := &traceProv{Kind: "config", Name: "system"}
	if base != cfg.System {
		src = goProv("coordSystemFor") // a coordinator profile's, as this build words it
	}
	whole := []traceSec{{kind: "sys.base", src: src, start: 0, end: len(base)}}
	if base != cfg.System {
		return whole
	}
	cls := classOf(cfg)
	add := strings.TrimSpace(cls.System)
	if add == "" || !strings.HasSuffix(base, "\n\n"+add) {
		return whole
	}
	cut := len(base) - len(add)
	return []traceSec{{kind: "sys.base", src: src, start: 0, end: cut},
		{kind: "sys.class", src: &traceProv{Kind: "class", ID: cls.ID, Name: cls.Name}, start: cut, end: len(base)}}
}

// --- the tile prompt ---------------------------------------------------------

// tileSystemSecs registers a tile prompt's sections: the coding prompt, the
// environment block, and each instruction file (its path, hash and cut) in
// the instructions block — found by the headings the block writes for them.
func tileSystemSecs(prompt, base, env, instr string, files []tileInstrFile) {
	secs := []traceSec{{kind: "sys.base", src: goProv("tileBasePrompt"), start: 0, end: len(base)}}
	at := len(base)
	if env != "" {
		secs = append(secs, traceSec{kind: "sys.session", src: &traceProv{Kind: "live", Name: "tile.env"}, start: at, end: at + len(env)})
		at += len(env)
	}
	if instr != "" {
		end := at + len(instr)
		// the block's head, then each file from its heading to the next
		pos := at
		for i, f := range files {
			next := end
			if i+1 < len(files) {
				next = at + files[i+1].at
			}
			start := at + f.at
			if start > pos {
				secs = append(secs, traceSec{kind: "sys.base", src: goProv("tileInstructions"), start: pos, end: start})
			}
			secs = append(secs, traceSec{kind: "instr.file", src: &traceProv{Kind: "file", File: f.path, Sha256: f.sha, Cut: f.cut}, start: start, end: next})
			pos = next
		}
		if pos < end {
			secs = append(secs, traceSec{kind: "sys.base", src: goProv("tileInstructions"), start: pos, end: end})
		}
	}
	registerSys(prompt, secs)
}

// tileMCPSecs registers base+block: base's sections, then the MCP servers'
// instructions.
func tileMCPSecs(base, block string) {
	secs, ok := registeredSys(base)
	if !ok {
		secs = []traceSec{{kind: "sys.base", src: goProv("tileBasePrompt"), start: 0, end: len(base)}}
	}
	if block != "" {
		secs = append(append([]traceSec{}, secs...), traceSec{kind: "mcp.instr", src: &traceProv{Kind: "mcp", Name: "session"}, start: len(base), end: len(base) + len(block)})
	}
	registerSys(base+block, secs)
}

// --- the messages --------------------------------------------------------------

// traceMsgID is what the trace names a message by: its row id — in tile
// mode an answer's key (msgMeta.Key) when it has one, the messageId its
// ACP chunks carried (tile_updates.go), so the Agent tab's msg:<messageId>
// is the trace's.
func traceMsgID(m *Message) string {
	if tileMode() && m.Role == "assistant" && len(m.Meta) > 0 {
		var meta struct {
			Key string `json:"key"`
		}
		if json.Unmarshal(m.Meta, &meta) == nil && meta.Key != "" {
			return meta.Key
		}
	}
	return strconv.FormatInt(m.ID, 10)
}

// msgTraceOf is a transcript message's trace: its kind and its source.
func msgTraceOf(m *Message, stub bool) *msgTrace {
	kind := "msg." + m.Role
	switch {
	case stub:
		kind = "msg.stub"
	case m.Role != "user" && m.Role != "assistant" && m.Role != "tool":
		kind = "unknown"
	}
	return &msgTrace{kind: kind, src: &traceProv{Kind: "msg", ID: traceMsgID(m), Name: m.Role}}
}

// askProv is the task block's source: the ledger's first request.
func askProv(asks []*Ask) *traceProv {
	if len(asks) == 0 {
		return goProv("taskBlock")
	}
	return &traceProv{Kind: "ask", ID: strconv.FormatInt(asks[0].MsgID, 10)}
}

// summaryProv is the running summary's source: its latest summaries row.
func (ag *Agent) summaryProv(run *Run) *traceProv {
	var id int64
	_ = ag.db.q.QueryRow(`SELECT id FROM summaries WHERE run_id=? ORDER BY id DESC LIMIT 1`, run.ID).Scan(&id)
	return &traceProv{Kind: "summary", ID: strconv.FormatInt(id, 10)}
}

// constMsg is a message whose text is a constant of the build.
func constMsg(role, kind, name, text string) wireMsg {
	return wireMsg{Role: role, Content: text, trace: &msgTrace{kind: kind, src: goProv(name)}}
}
