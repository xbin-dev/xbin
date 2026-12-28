package acp

import (
	"context"
	"encoding/json"
	"testing"
)

// adapterCaps are the agentCapabilities the pinned agents answer initialize
// with (recorded offline: claude-agent-acp 0.117.1, codex-acp 2.15.0,
// OpenCode 2.5.1; xbin Agent's is its template's tile_rpc.go).
var adapterCaps = map[string]string{
	"claude": `{"_meta":{"claudeCode":{"promptQueueing":true},"authStatus":{}},"promptCapabilities":{"image":true,"embeddedContext":true},` +
		`"mcpCapabilities":{"http":true,"sse":true,"acp":true},"auth":{"logout":{},"status":{}},"quota":{},"providers":{},"loadSession":true,` +
		`"sessionCapabilities":{"additionalDirectories":{},"close":{},"delete":{},"fork":{},"list":{},"options":{},"resume":{},"status":{},"systemPrompt":{"mode":{"override":{}}},"title":{}}}`,
	"codex": `{"auth":{"logout":{},"status":{}},"providers":{},"quota":{},"loadSession":true,"promptCapabilities":{"embeddedContext":true,"image":true},` +
		`"sessionCapabilities":{"resume":{},"list":{},"close":{},"delete":{},"fork":{},"options":{},"title":{},"additionalDirectories":{},"systemPrompt":{}},` +
		`"mcpCapabilities":{"acp":true,"http":true,"sse":false},"_meta":{"authStatus":{}}}`,
	"opencode": `{"loadSession":true,"mcpCapabilities":{"http":true,"sse":false},"promptCapabilities":{"embeddedContext":true,"image":true},` +
		`"sessionCapabilities":{"additionalDirectories":{},"close":{},"delete":{},"fork":{},"list":{},"resume":{}},"_meta":{"opencode/child-session-updates":true}}`,
	"xbin": `{"loadSession":true,"sessionCapabilities":{"additionalDirectories":{}},"promptCapabilities":{"image":true,"audio":false,"embeddedContext":true},` +
		`"mcpCapabilities":{"http":true,"sse":false}}`,
}

// What each pinned agent is sent on session/new and session/load for a
// session on three tiles that starts in the first: the two others before
// the directories a session on one tile names, on both.
func TestSeveralTilesFrames(t *testing.T) {
	const ws = "/opt/xbin/workspace"
	d := SandboxDirs{Workspace: ws, Binds: []string{"/opt/xbin/sdk"}, Tmp: "/tmp", Home: ws + "/homes/alice", Confined: true}
	const claudeMeta = `,"_meta":{"claudeCode":{"options":{"allowedTools":["Read(//**)"],"settings":{"pluginConfigs":{"cc-plugin-agents-md@builtin":` +
		`{"options":{"instructionFiles":"claude-md-and-agents-md"}}}},"thinking":{"display":"summarized","type":"adaptive"}}}}`
	const rest = `"` + ws + `","/opt/xbin/sdk","/tmp","` + ws + `/homes/alice"`
	for id, want := range map[string]struct{ one, several, meta string }{
		"claude":   {rest, `"` + ws + `/apps/shop","` + ws + `/apps/stock",` + rest, claudeMeta},
		"opencode": {rest, `"` + ws + `/apps/shop","` + ws + `/apps/stock",` + rest, ""},
		"codex":    {`"` + ws + `/homes/alice"`, `"` + ws + `/apps/shop","` + ws + `/apps/stock","` + ws + `/homes/alice"`, ""},
		"xbin":     {"", `"` + ws + `/apps/shop","` + ws + `/apps/stock"`, ""},
	} {
		prov, _ := Lookup(id)
		for _, several := range []bool{false, true} {
			sd, dirs := d, want.one
			if several {
				sd.Tiles, dirs = []string{ws + "/apps/shop", ws + "/apps/stock"}, want.several
			}
			reach := prov.ReachSetup(sd)
			for _, resume := range []string{"", "s-old"} {
				p := newPeer(t)
				p.caps = json.RawMessage(adapterCaps[id])
				spawn, _ := p.spawner(0)
				pv := Provider{ID: id, SessionMeta: prov.SessionMeta}
				if reach.SessionMeta != nil {
					pv.SessionMeta = reach.SessionMeta
				}
				c := NewWith(ClientOptions{})
				if err := c.Start(context.Background(), Config{Provider: pv, Cwd: ws + "/apps/orders", Dirs: reach.Dirs, ResumeID: resume, Spawn: spawn,
					Perms: NewPermissions(), Version: "test", Log: func(string) {}}); err != nil {
					t.Fatal(id, err)
				}
				method, frame := MSessionNew, `{"cwd":"`+ws+`/apps/orders"`
				if resume != "" {
					method, frame = MSessionLoad, `{"sessionId":"s-old","cwd":"`+ws+`/apps/orders"`
				}
				if dirs != "" {
					frame += `,"additionalDirectories":[` + dirs + `]`
				}
				frame += `,"mcpServers":[]` + want.meta + `}`
				if got := string(p.lastFrame(method).Params); got != frame {
					t.Errorf("%s, several %v, %s:\n got %s\nwant %s", id, several, method, got, frame)
				}
				c.Close()
			}
		}
	}
}
