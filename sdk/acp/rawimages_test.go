package acp

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// The second copy of a picture leaves rawOutput; the rest of rawOutput is
// the agent's, byte for byte.
func TestDropRawImages(t *testing.T) {
	pic := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n" + strings.Repeat("pixels/+", 40)))
	other := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n" + strings.Repeat("another.", 40)))
	content := `[{"type":"content","content":{"type":"image","data":"` + pic + `","mimeType":"image/png"}}]`
	for _, tc := range []struct{ name, content, raw, want string }{
		{"claude's shape", content,
			`[ {"type":"image", "source":{"type":"base64","media_type":"image/png","data":"` + pic + `"}} , {"n":1e2,"z":null,"a":"<b>"}]`,
			`[ {"type":"image", "source":{"type":"base64","media_type":"image/png","data":"` + SameAsContent + `"}} , {"n":1e2,"z":null,"a":"<b>"}]`},
		{"a bare image item", `[{"type":"image","data":"` + pic + `"}]`, `{"data":"` + pic + `","k":1}`, `{"data":"` + SameAsContent + `","k":1}`},
		{"opencode's shape", content, `{"output":"Image read successfully","attachments":[{"mime":"image/png","url":"data:image/png;base64,` + pic + `","id":"p"}]}`,
			`{"output":"Image read successfully","attachments":[{"mime":"image/png","url":"data:image/png;base64,` + SameAsContent + `","id":"p"}]}`},
		{"another picture stays", content, `{"data":"` + other + `"}`, `{"data":"` + other + `"}`},
		{"a text that quotes it stays", content, `{"text":"{\"data\":\"` + pic + `\"}"}`, `{"text":"{\"data\":\"` + pic + `\"}"}`},
		{"no picture in content", `[{"type":"content","content":{"type":"text","text":"an \"image\""}}]`, `{"data":"` + pic + `"}`, `{"data":"` + pic + `"}`},
		{"content that is no list", `{"image":1}`, `{"data":"` + pic + `"}`, `{"data":"` + pic + `"}`},
		{"no rawOutput", content, ``, ``},
	} {
		raw := json.RawMessage(tc.raw)
		if got := dropRawImages(json.RawMessage(tc.content), raw); string(got) != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
		if string(raw) != tc.raw {
			t.Errorf("%s: the agent's message was written over", tc.name)
		}
	}
}
