package acp

import (
	"bytes"
	"encoding/json"
)

// A picture is said once. claude-agent-acp answers a Read of an image with
// the picture as an image block in `content` and with the tool's own answer,
// the same base64 again, in `rawOutput`: a 2 MB screenshot took 5.4 MB of a
// log. opencode's rawOutput has it as an attachment's data: URL. The second
// copy goes before the event is made; everything else of rawOutput is
// passed on byte for byte.

// SameAsContent stands in rawOutput where an image's bytes were: they are
// the ones in the event's content.
const SameAsContent = "(the bytes in content)"

// rawImageMin: a string shorter than this is left alone (it costs nothing,
// and no picture is that small).
const rawImageMin = 64

// dropRawImages is rawOutput with the data of an image block of content
// replaced by SameAsContent where it is a whole string, or the end of one
// that is a base64 data: URL. Any other string —
// a different picture, a text that holds one — stays, as do the order and
// spelling of everything around it. raw itself comes back when nothing goes.
func dropRawImages(content, raw json.RawMessage) json.RawMessage {
	if len(raw) < rawImageMin || !bytes.Contains(content, []byte(`"image"`)) {
		return raw
	}
	var items []struct {
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(content, &items) != nil {
		return raw
	}
	mark, _ := json.Marshal(SameAsContent)
	for _, it := range items {
		typ, data := it.Type, it.Data
		if typ == "content" {
			var in struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if json.Unmarshal(it.Content, &in) != nil {
				continue
			}
			typ, data = in.Type, in.Data
		}
		if typ != "image" || len(data) < rawImageMin || data[0] != '"' {
			continue
		}
		// a JSON string, quotes and all: inside another string the closing
		// quote would be escaped, so only a whole value matches. raw is not
		// written in place: a mark only ever replaces in a copy.
		raw = bytes.ReplaceAll(raw, data, mark)
		raw = bytes.ReplaceAll(raw, append([]byte(";base64,"), data[1:]...), append([]byte(";base64,"), mark[1:]...))
	}
	return raw
}
