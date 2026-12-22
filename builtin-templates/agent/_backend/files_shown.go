// files_shown.go — which pictures a tool call showed the model, kept on its
// row (D398): the session file and the version it was at then, so the page
// shows what the run saw however often the file is written after. The
// bytes are the file store's (GET /runs/{id}/raw and /thumb take ?v=); only
// the name, the version and what the picture is are written here. A row from
// before this names its files in its text alone: the page then says it
// shows the file as it is now.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"strconv"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// shownImage is one picture of msgMeta.images, and of a message's `images`.
type shownImage struct {
	Path    string `json:"path"`
	Version int    `json:"version"`
	Mime    string `json:"mime"`
	Bytes   int    `json:"bytes"`
	W       int    `json:"w,omitempty"` // as it is shown (a turned photo's sides swapped); absent: not known (WebP)
	H       int    `json:"h,omitempty"`
}

// shownNow are the pictures a call that has just answered shows the model
// (shownImages), as they are: none with vision off, or past what an image
// may weigh; of one answer the last maxInlineImages, as withImages sends.
func (ag *Agent) shownNow(ctx context.Context, run *Run, tc toolCall, content string) []shownImage {
	paths := shownImages(tc, content)
	if len(paths) == 0 {
		return nil
	}
	if cfg, err := ag.db.runConfig(run.ID); err != nil || !cfg.feature("vision") {
		return nil
	}
	var out []shownImage
	for _, p := range paths {
		f, err := ag.db.replFile(run.ID, p)
		if err != nil || !f.Binary || !visionMimes[f.Mime] || f.Bytes > maxInlineImageBytes {
			continue
		}
		if len(tc.Function.Name) > 4 && tc.Function.Name[:4] == "mcp:" && !ag.savedByCall(run.ID, p, tc.ID) {
			continue // a server's text naming a file is not this call saving it
		}
		im := shownImage{Path: p, Version: f.Version, Mime: f.Mime, Bytes: f.Bytes}
		if data, err := ag.readBlob(ctx, f.Blob); err == nil {
			if c, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
				im.W, im.H = c.Width, c.Height
				if format == "jpeg" && jpegOrientation(data) >= 5 {
					im.W, im.H = im.H, im.W
				}
			}
		}
		out = append(out, im)
	}
	if len(out) > maxInlineImages {
		out = out[len(out)-maxInlineImages:]
	}
	return out
}

// setShown writes them on the call's row, beside whatever its meta holds.
func (d *DB) setShown(msgID int64, imgs []shownImage) error {
	if len(imgs) == 0 {
		return nil
	}
	m, err := d.messageByID(msgID)
	if err != nil {
		return err
	}
	meta := map[string]json.RawMessage{}
	if len(m.Meta) > 0 {
		_ = json.Unmarshal(m.Meta, &meta)
	}
	meta["images"], _ = json.Marshal(imgs)
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	_, err = d.q.Exec(`UPDATE messages SET meta=? WHERE id=?`, string(b), msgID)
	return err
}

// askedFile is the session file a request names — ?path=, and with ?v= the
// version of it that is asked for, never another in its place: 410 once
// that one is not kept. nil: it was answered.
func askedFile(w http.ResponseWriter, r *http.Request) *ReplFile {
	q := r.URL.Query()
	p, err := normReplPath(q.Get("path"))
	if err != nil {
		xbin.WriteError(w, 400, err.Error())
		return nil
	}
	v := 0
	if s := q.Get("v"); s != "" {
		if v, err = strconv.Atoi(s); err != nil || v <= 0 {
			xbin.WriteError(w, 400, "v must be a version, 1 or more")
			return nil
		}
	}
	f, err := agent.db.replFile(pathID(r), p)
	if err != nil {
		xbin.WriteError(w, 404, err.Error())
		return nil
	}
	if v == 0 || v == f.Version {
		return f
	}
	old, err := agent.db.fileVersion(pathID(r), p, v)
	if err != nil {
		xbin.WriteError(w, http.StatusGone, fmt.Sprintf("%s v%d is not kept (it is at v%d)", p, v, f.Version))
		return nil
	}
	return old
}
