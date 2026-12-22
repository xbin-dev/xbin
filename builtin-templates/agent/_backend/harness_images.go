// harness_images.go — the pictures a coding agent's calls answered with
// (D398): claude's and opencode's Read of an image carries it in the call's
// content as base64. They are kept as session files of its run, under
// seen/, the way an MCP tool's are (mcp_content.go: the same caps for one
// block and one result, the bytes deciding the type), and the call's row
// names the file and the version — never the base64. The page then draws
// them from the run's own routes.
//
// A picture that can't be kept (too big, the store full or away, not an
// image by its bytes: an SVG) is left out: the row keeps the path the call
// named, as it did before.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

const (
	hSeenDir = "seen/"
	// hSeenFiles are the pictures kept of one run: a run holds maxReplFiles
	// files, and an agent that looks at its screenshots all day must leave
	// room for the person's own. The oldest go.
	hSeenFiles = 32
	hSeenWait  = 30 * time.Second // one call's pictures: the event consumer waits for the store
)

// keepImages keeps the pictures of a tool event's content; rec is the call
// before the event (its path may have come with the call's start).
func (s *hsess) keepImages(rec acp.ToolRecord, d acp.ToolEvent) []shownImage {
	if !strings.Contains(string(d.Content), `"image"`) {
		return nil
	}
	var items []struct {
		Type, Data string
		Content    struct{ Type, Data string }
	}
	if json.Unmarshal(d.Content, &items) != nil {
		return nil
	}
	rec.Merge(d, hToolPolicy) // (a copy: where the call says it looked)
	name := seenName(rec)
	ctx, cancel := context.WithTimeout(s.e.base, hSeenWait)
	defer cancel()
	var out []shownImage
	used := s.e.ag.othersSeen(s.run) // a person's own seen/x.png is never written over
	total := 0
	for _, it := range items {
		typ, b64 := it.Type, it.Data
		if typ == "content" {
			typ, b64 = it.Content.Type, it.Content.Data
		}
		n := mcpB64Len(b64)
		if typ != "image" || n == 0 || n > mcpBlockMax || total+n > mcpResultMax || len(out) >= mcpResultFiles {
			continue
		}
		data, err := mcpDecode(b64)
		if err != nil {
			continue
		}
		mime := http.DetectContentType(data)
		if !visionMimes[mime] {
			continue
		}
		p := seenPath(name, mime, shaHex(data), used)
		s.e.ag.roomForSeen(s.run, p)
		f, _, _, err := s.e.ag.putFileData(ctx, s.run, p, data, mime, &fileSource{Kind: "tool", Tool: orStr(rec.Name, "read"), Call: s.sid(d.ID)})
		if err != nil {
			logf("run #%d: a picture its agent looked at is not kept: %v", s.run, err)
			continue
		}
		total += len(data)
		out = append(out, shownOf(f, data))
	}
	return out
}

// seenName is the base name of the file a call read ("" when it names none).
func seenName(rec acp.ToolRecord) string {
	var in map[string]any
	_ = json.Unmarshal(rec.RawInput, &in)
	for _, k := range []string{"file_path", "path", "filePath", "abs_path"} {
		if p, _ := in[k].(string); p != "" {
			return path.Base(p)
		}
	}
	if len(rec.Locations) > 0 {
		return path.Base(rec.Locations[0].Path)
	}
	return ""
}

// seenPath is where a picture is kept: seen/<the file's own name>, with its
// type's extension; a second one of the same call gets -2, -3, …
func seenPath(name, mime, sum string, used map[string]bool) string {
	ext := "." + strings.TrimPrefix(mime, "image/")
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	base := ""
	if name != "" {
		name = sanitizeUploadName(name)
		if e := strings.ToLower(path.Ext(name)); e == ext || (ext == ".jpg" && e == ".jpeg") {
			ext = path.Ext(name)
		}
		base = strings.TrimSuffix(name, path.Ext(name))
	}
	if base == "" {
		base = "image-" + sum[:10]
	}
	p := hSeenDir + base + ext
	for i := 2; used[p]; i++ {
		p = fmt.Sprintf("%s%s-%d%s", hSeenDir, base, i, ext)
	}
	used[p] = true
	return p
}

// seenByCall: the file's last writer was a coding agent's call (hsess.sid),
// so it is one keepImages wrote. A file a person or another tool put under
// seen/ is theirs: it is neither written over nor let go.
const seenByCall = `(json_valid(source) AND COALESCE(json_extract(source, '$.kind'), '') = 'tool' AND COALESCE(json_extract(source, '$.call'), '') GLOB 'h[0-9]*:*')`

// othersSeen are the files under seen/ that are not keepImages's.
func (ag *Agent) othersSeen(run int64) map[string]bool {
	out := map[string]bool{}
	rows, err := ag.db.q.Query(`SELECT path FROM repl_files WHERE run_id=? AND path LIKE 'seen/%' AND NOT `+seenByCall, run)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			out[p] = true
		}
	}
	return out
}

// roomForSeen lets the oldest kept pictures of a run go before a new file
// is written at p.
func (ag *Agent) roomForSeen(run int64, p string) {
	rows, err := ag.db.q.Query(`SELECT path FROM repl_files WHERE run_id=? AND path LIKE 'seen/%' AND `+seenByCall+` ORDER BY updated, rowid`, run)
	if err != nil {
		return
	}
	var have []string
	for rows.Next() {
		var x string
		if rows.Scan(&x) == nil {
			have = append(have, x)
		}
	}
	rows.Close()
	for _, x := range have {
		if x == p {
			return // its next version
		}
	}
	for len(have) >= hSeenFiles {
		if blobs, err := ag.db.replDeleteFileBlobs(run, have[0]); err == nil {
			ag.dropBlobs(blobs)
		}
		have = have[1:]
	}
}
