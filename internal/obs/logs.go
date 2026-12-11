package obs

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Backend log serving — the HTTP twin of `bx logs [-f]`, and what the
// terminal window's read-only "logs" tab streams. The runner appends every
// backend generation's stdout/stderr to .xbin/log/<compkey>.log with
// generation markers (internal/runner); this serves a tail of that file and,
// with ?follow=1, keeps streaming appended bytes as they land.
//
// Gate (canReadLogs): workspace admins; the tile itself (self-logs, mirroring
// /tile-status); or a human with TERMINAL-level access on the tile — logs are
// the stdout/stderr of code that user could root-shell into anyway, while
// read/write-level users don't get them (output can carry secrets).
//
// Each deployment of a tile has its own log (deploylogs.go): ?deployment=
// names one, the default is the caller's bound deployment or the primary,
// and a tile's frames and backend read only their own.

const (
	logTailDefault = int64(64 << 10)
	logTailMax     = int64(1 << 20)
)

// logPoll is how often a follow checks for appended bytes (var: tests
// shrink it). 300ms matches `bx logs -f`.
var logPoll = 300 * time.Millisecond

func (o *Plane) registerLogs(srv *server.Server) {
	srv.RegisterAPI("GET /logs", o.apiLogs)
}

func (o *Plane) canReadLogs(p auth.Principal, comp string) bool {
	// CanTerminalTile: admins everywhere; session humans by their resolved
	// (org/team-aware) level; element principals always false there — only
	// the explicit self case admits them.
	if util.SealedPath(comp) {
		// a sealed component has no terminal level (auth.CanTerminalTile):
		// its logs are its own and the admins'
		return p.Component == comp || p.IsAdmin()
	}
	return p.Component == comp || p.CanTerminalTile(comp)
}

// apiLogs serves GET /logs?component=<path>[&deployment=<name>][&tail=<bytes>][&follow=1].
// Plain text; follow streams chunked until the client goes away.
func (o *Plane) apiLogs(w http.ResponseWriter, r *http.Request) {
	comp := strings.Trim(r.URL.Query().Get("component"), "/")
	if util.QueryTileQualified(comp, o.HasComponent) { // component=apps/x+dev: the deployment rides deployment= (D127j)
		server.WriteError(w, http.StatusBadRequest, util.QueryRefMsg, "/docs/protocol.md")
		return
	}
	if !o.HasComponent(comp) {
		server.WriteError(w, http.StatusNotFound, "no such component: "+comp)
		return
	}
	p := auth.PrincipalOf(r)
	if o.partitionLogs(w, r, p, comp) { // a partitioned tile's people's logs (partitionlogs.go)
		return
	}
	if !o.canReadLogs(p, comp) {
		server.WriteJSON(w, http.StatusForbidden, map[string]string{
			"error": "backend logs need admin, the tile itself, or terminal-level access on it", "docs": "/docs/auth.md",
		})
		return
	}
	named := r.URL.Query().Get("deployment")
	dep, code, err := o.logsDeployment(p, comp, named)
	if err != nil {
		server.WriteError(w, code, err.Error(), docsFor(code))
		return
	}
	follow := r.URL.Query().Get("follow") == "1"
	tail := logTailDefault
	if t, err := strconv.ParseInt(r.URL.Query().Get("tail"), 10, 64); err == nil && t >= 0 {
		tail = min(t, logTailMax)
	}

	echo := map[string]string{}
	if named != "" || dep != o.primary(comp) { // the echo; absent means the primary's
		echo[deploymentHeader] = dep
	}
	o.streamLog(w, r, o.logOpener(comp, dep), follow, tail, echo, nil)
}

// logRecheck is how often a follow asks still whether its reader may still
// read the log (var: tests shrink it).
var logRecheck = 2 * time.Second

// streamLog serves the log open opens: its last tail bytes and, with
// follow, what is appended, until the client goes away — or, when still is
// set, until still says the reader may no longer read it (asked every
// logRecheck: a share that ended or was revoked ends the stream). echo's
// headers go on an answer that serves it (not on a 404).
func (o *Plane) streamLog(w http.ResponseWriter, r *http.Request, open func() (*os.File, error), follow bool, tail int64, echo map[string]string, still func() bool) {
	f, err := open()
	if err != nil && !follow {
		server.WriteError(w, http.StatusNotFound, "no logs yet — the backend hasn't started")
		return
	}
	for k, v := range echo {
		w.Header().Set(k, v)
	}
	defer func() {
		if f != nil {
			f.Close()
		}
	}()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if follow {
		// a followed log is read as it grows: neither xbind (httpgz, D303)
		// nor a proxy in front may compress it, whatever its tail's length
		w.Header().Set("Cache-Control", "no-store, no-transform")
	}
	// no sniffing: URLSession otherwise holds back a text/plain stream's
	// first 512 bytes, so a short log never shows while it is followed
	w.Header().Set("X-Content-Type-Options", "nosniff")
	fl, _ := w.(http.Flusher)
	flush := func() {
		if fl != nil {
			fl.Flush()
		}
	}

	// The tail: the last `tail` bytes (partial first line and all — same as
	// `bx logs`), tracking our read position for the follow loop.
	var pos int64
	if f != nil {
		if fi, err := f.Stat(); err == nil {
			start := int64(0)
			if fi.Size() > tail {
				start = fi.Size() - tail
			}
			if _, err := f.Seek(start, io.SeekStart); err == nil {
				n, _ := io.Copy(w, f)
				pos = start + n
			}
		}
	}
	if !follow {
		return
	}
	if f == nil {
		fmt.Fprintf(w, "\x1b[90m[no logs yet — waiting for the backend to start]\x1b[0m\n")
	}
	flush()

	// Follow: poll for growth (the writer holds the file O_APPEND; today it
	// only ever grows — a shrink means someone truncated it, so restart from
	// the top rather than silently stalling).
	tick := time.NewTicker(logPoll)
	defer tick.Stop()
	ctx := r.Context()
	checked := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if still != nil && time.Since(checked) >= logRecheck {
			if !still() {
				fmt.Fprintf(w, "\x1b[90m[you may no longer read this log (a share ended, or access changed) — stream closed]\x1b[0m\n")
				flush()
				return
			}
			checked = time.Now()
		}
		if f == nil {
			nf, err := open()
			if err != nil {
				continue // still no backend
			}
			f = nf
		}
		fi, err := f.Stat()
		if err != nil {
			return
		}
		if fi.Size() < pos {
			pos = 0
			fmt.Fprintf(w, "\x1b[90m[log truncated — restarting from the top]\x1b[0m\n")
		}
		if fi.Size() == pos {
			continue
		}
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return
		}
		n, err := io.Copy(w, io.LimitReader(f, fi.Size()-pos))
		pos += n
		flush()
		if err != nil {
			return // client went away
		}
	}
}
