// files_shown.go — which pictures the model was shown, kept on the row of
// the call that showed them (D398): the session file and the version it was
// at then, so the page shows what the run saw however often the file is
// written after. The bytes are the file store's (GET /runs/{id}/raw and
// /thumb take ?v=); only the name, the version and what the picture is are
// written here.
//
// A call only asks: withImages (attach.go) decides, over the whole request,
// which pictures it carries (the newest maxInlineImages). So the rows are
// written from that — a picture a call named and the request left out is
// kept as `unseen`, never as shown. A coding agent's pictures came with its
// call's own result (harness_images.go). A row from before this names its
// files in its text alone: the page then says it shows the file as it is
// now.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// shownImage is one picture of msgMeta.images, and of a message's `images`.
type shownImage struct {
	Path    string `json:"path"`
	Version int    `json:"version"`
	Mime    string `json:"mime"`
	Bytes   int    `json:"bytes"`
	W       int    `json:"w,omitempty"` // as it is shown (a turned photo's sides swapped); absent: not known
	H       int    `json:"h,omitempty"`
	// SHA is the start of its content's sha256: a file deleted and written
	// again counts its versions from 1, and v1 is then another picture.
	SHA string `json:"sha,omitempty"`
	// Unseen: the call named it, and the request after it did not carry it.
	Unseen bool `json:"unseen,omitempty"`
}

// shownOf describes version f of a session file, whose bytes are data (nil:
// not at hand).
func shownOf(f *ReplFile, data []byte) shownImage {
	im := shownImage{Path: f.Path, Version: f.Version, Mime: f.Mime, Bytes: f.Bytes, SHA: shortSHA(f.SHA256)}
	if im.SHA == "" && data != nil {
		im.SHA = shortSHA(shaHex(data))
	}
	if _, im.W, im.H = sniffPicture(data); im.W == 0 {
		im.W, im.H = f.W, f.H
	}
	return im
}

// shownNotes are the rows a request's assembly found to be written: a tool
// row's id → its images. It rides the context, as withImages has no
// transaction to write in (modelStep writes them: markShown).
type shownNotes map[int64][]shownImage

type shownKey struct{}

func withShownNotes(ctx context.Context) (context.Context, shownNotes) {
	n := shownNotes{}
	return context.WithValue(ctx, shownKey{}, n), n
}

// note merges what a request does with row m's pictures into what the row
// says: one it carries is shown, at the version it carries, and stays so;
// one it leaves out is unseen, unless it was shown before.
func (n shownNotes) note(m *Message, im shownImage) {
	if n == nil {
		return
	}
	have, ok := n[m.ID]
	if !ok {
		var meta msgMeta
		_ = json.Unmarshal(m.Meta, &meta)
		have = append([]shownImage(nil), meta.Images...)
	}
	for i, h := range have {
		if h.Path == im.Path {
			if h.Unseen && !im.Unseen {
				have[i] = im
				n[m.ID] = have
			}
			return
		}
	}
	n[m.ID] = append(have, im)
}

func shownNotesOf(ctx context.Context) shownNotes {
	n, _ := ctx.Value(shownKey{}).(shownNotes)
	return n
}

// markShown writes an assembled request's notes on their rows.
func (e *Engine) markShown(ts *turnState, notes shownNotes) {
	if len(notes) == 0 {
		return
	}
	_ = e.fenced(func(t *DB) error {
		for id, imgs := range notes {
			if err := t.setShown(id, imgs); err != nil {
				return err
			}
			e.emitMessageID(t, ts.root, ts.run.ID, id)
		}
		return nil
	})
}

// setShown writes them on a row, beside whatever its meta holds.
func (d *DB) setShown(msgID int64, imgs []shownImage) error {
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
// that one is not kept — or, with ?sha= (the start of its content's
// sha256), when that version is another content now. nil: it was answered.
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
	at := f.Version
	if v != 0 && v != at {
		if f, err = agent.db.fileVersion(pathID(r), p, v); err != nil {
			xbin.WriteError(w, http.StatusGone, fmt.Sprintf("%s v%d is not kept (it is at v%d)", p, v, at))
			return nil
		}
	}
	if sum := q.Get("sha"); v != 0 && sum != "" {
		switch is := agent.fileSHA(r.Context(), f); {
		case is == "": // (one kept before its sum was, and the store doesn't give it)
			docRefuse(w, errNotLoaded)
			return nil
		case !strings.HasPrefix(is, sum):
			xbin.WriteError(w, http.StatusGone, fmt.Sprintf("%s v%d is not that content: the file was deleted and written again", p, v))
			return nil
		}
	}
	return f
}
