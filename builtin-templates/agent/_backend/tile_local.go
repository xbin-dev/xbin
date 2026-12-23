// tile_local.go — a tile agent's sessions over the local tool environment
// (D342; toolenv.go, local_*.go): the file and command tools work in the
// sandbox the agent runs in, and follow the ACP session a call belongs to —
// its working directory, its state folder (job output, cut results), its
// live output — and an image the agent reads reaches a model that sees
// images.
package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif" // image.DecodeConfig: the sizes read names
	_ "image/jpeg"
	_ "image/png"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// tileLocalStart readies the local tools for this process: one
// environment (a fresh one when an earlier agent in the process — a test's
// — shut its own), pointed at each call's session.
func tileLocalStart(env tileEnv) {
	localTools.mu.Lock()
	if e := localTools.env; e != nil {
		e.mu.Lock()
		closed := e.closed
		e.mu.Unlock()
		if closed {
			localTools.env = nil
		}
	}
	localTools.mu.Unlock()
	if err := localToolsSetup("", env.StateDir); err != nil {
		log.Printf("xbin agent: the local tools: %v", err)
	}
	localSessionDirs = tileSessionDirs // paths, commands, job output and spill files follow the session
	localOutputHook = tileToolOutput   // a command's output, live
	localWrote = tileWrote             // what a write or an edit replaced (tile_kids_files.go)
}

// tileLocalStop ends the commands the process's sessions left running.
func tileLocalStop() {
	if n := localToolsShutdown(time.Second); n > 0 {
		log.Printf("xbin agent: stopped %d command(s) still running", n)
	}
}

// tileSessionDirs is the working directory and the state folder of the
// session a tool call belongs to ("" outside a session: the process's).
func tileSessionDirs(ctx context.Context) (wd, stateDir string) {
	ss := tileSessOf(ctx)
	if ss == nil {
		return "", ""
	}
	return ss.cwd, tileSessionDir(ss.srv.env.StateDir, ss.id)
}

// --- images on read -------------------------------------------------------------------

// tileReadImage is read's answer for an image file in tile mode (false:
// not an image, or not tile mode — read goes on as it does). When the
// session's model takes images, the image is kept with the conversation
// and shown to the model after the call's result (attach.go withImages,
// the call's result naming it as file_view's does); else one sentence
// says what the file is.
func tileReadImage(ctx context.Context, use *sbxUse, shown, at string, size int64, head []byte) (string, bool) {
	if !tileMode() {
		return "", false
	}
	mime := http.DetectContentType(head)
	if !visionMimes[mime] {
		return "", false
	}
	what := fmt.Sprintf("%s is a %s image", shown, strings.ToUpper(strings.TrimPrefix(mime, "image/")))
	if c, _, err := image.DecodeConfig(bytes.NewReader(head)); err == nil {
		what += fmt.Sprintf(", %d×%d px", c.Width, c.Height)
	}
	what += ", " + humanBytes(int(size))
	ss := tileSessOf(ctx)
	if ss == nil {
		return what + ".", true
	}
	run := ss.callRun(ctx) // the run that reads it: its model looks at it, in its own conversation
	cfg, err := ss.db.runConfig(run)
	if err != nil {
		return what + ".", true
	}
	if model := modelFor(ctx, cfg, "general"); !modelHasVision(model) {
		return fmt.Sprintf("%s. This session's model (%s) doesn't take images, so it isn't shown; bash can inspect it (file, identify).", what, bareModel(model)), true
	}
	if size > maxInlineImageBytes {
		return fmt.Sprintf("%s — over the %s an image may be to be shown; make a smaller copy with bash (e.g. convert) and read that.", what, humanBytes(maxInlineImageBytes)), true
	}
	data, _, err := use.env().ReadFile(ctx, use.ID, at, 0, 0, maxInlineImageBytes)
	if err != nil {
		return "", false
	}
	f, err := ss.ag.acceptUploadSrc(ctx, run, "read-"+filepath.Base(at), mime, bytes.NewReader(data),
		&fileSource{Kind: "tool", Tool: "read", Call: toolCallOf(ctx), Path: at})
	if err != nil {
		return what + ". It couldn't be kept to be shown: " + err.Error(), true
	}
	return fmt.Sprintf("%s%s (%s, %s) — %s; the image follows.", fileViewOK, f.Path, mime, humanBytes(int(size)), what), true
}
