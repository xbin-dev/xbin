//go:build linux && integration

package isolated

// partitions_newresource_test.go — a partitioned tile whose live reload is
// paused gains resources (D440): the shared instance and each person's start
// with what the new version declares, each with its own.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// pnrFiles is a Python tile that opens every database it declares before it
// listens and adds a row naming its version and its partition; GET /has
// answers the rows it found then, per database.
func pnrFiles(tile, marker, partition string, dbs map[string]bool) map[string]string {
	var res, uses, names []string
	for name, shared := range dbs {
		r := `{"type":"sqlite"}`
		if shared {
			r = `{"type":"sqlite","shared":true}`
		}
		res = append(res, `"`+name+`":`+r)
		uses = append(uses, `{"target":"res:`+tile+`/`+name+`","role":"writer"}`)
		names = append(names, name)
	}
	list, _ := json.Marshal(names)
	return map[string]string{
		"xbin.json":         `{"runtime":"python","partition":` + partition + `,"uses":[` + strings.Join(uses, ",") + `]}`,
		"scope.json":        `{"resources":{` + strings.Join(res, ",") + `}}`,
		"backend/server.py": strings.NewReplacer("__MARKER__", marker, "__DBS__", string(list)).Replace(pnrSource),
	}
}

const pnrSource = `import json, os, signal, sqlite3, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

HAS = {}
for name in __DBS__:
    db = sqlite3.connect(os.environ["XBIN_RES_" + name.upper()])
    db.execute("create table if not exists t (v text)")
    db.execute("insert into t values (?)", ("__MARKER__ " + os.environ["XBIN_PARTITION"],))
    db.commit()
    HAS[name] = [r[0] for r in db.execute("select v from t order by rowid")]
    db.close()

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = json.dumps({"marker": "__MARKER__", "has": HAS}).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass

class Server(UnixStreamServer):
    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)

srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
srv.serve_forever()
`

// covers D440 — reload now of a paused partitioned tile, the version it ships
// declaring one more database of each person's own and one shared: with a
// shared instance beside people's (it starts before the swap) and without.
func TestPartitionedTileGainsResources(t *testing.T) {
	t.Parallel()
	e := psSetup(t)
	d := e.d
	type answer struct {
		Marker string
		Has    map[string][]string
	}
	deploy := func(t *testing.T, tile, route string) {
		t.Helper()
		var ans struct{ Deploy struct{ ID int64 } }
		d.Must(t, "POST", "/api/xbin/deployments/live-reload/"+route, map[string]any{"tile": tile}, 200).Decode(t, &ans)
		var log struct {
			Entry struct{ Result, Phase, Error string }
		}
		for range 10 {
			d.Must(t, "GET", fmt.Sprintf("/api/xbin/deployments/log?tile=%s&id=%d&wait=25", tile, ans.Deploy.ID), nil, 200).Decode(t, &log)
			if r := log.Entry.Result; r != "queued" && r != "running" {
				break
			}
		}
		if log.Entry.Result != "ok" {
			t.Fatalf("%s of %s: %+v", route, tile, log.Entry)
		}
	}
	for tile, partition := range map[string]string{"apps/pgain-both": `["user", "global"]`, "apps/pgain-people": `["user"]`} {
		t.Run(tile[len("apps/pgain-"):], func(t *testing.T) {
			// who → what their instance answers, once it runs marker
			serves := func(who, marker string) answer {
				t.Helper()
				var a answer
				hdr := e.as("")
				if who != "" {
					hdr = append(hdr, e.fr(t, tile, who))
				}
				for deadline := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
					r := d.Call(t, "GET", "/api/"+tile+"/has", nil, hdr...)
					if r.Status == 200 {
						r.Decode(t, &a)
						if a.Marker == marker {
							return a
						}
					}
					if time.Now().After(deadline) {
						t.Fatalf("%s's instance of %s never answered %s: %d %s", who, tile, marker, r.Status, r)
					}
				}
			}
			people := []string{"alice", "bob"}
			if strings.Contains(partition, "global") {
				people = append(people, "")
			}
			d.WriteTile(t, tile, pnrFiles(tile, "v1", partition, map[string]bool{"db": false}))
			e.waitState(t, tile, "partitioned")
			for _, who := range people {
				serves(who, "v1")
			}
			deploy(t, tile, "pause")
			d.WriteTile(t, tile, pnrFiles(tile, "v2", partition, map[string]bool{"db": false, "own": false, "board": true}))
			deploy(t, tile, "now")
			for _, who := range people {
				part := "user:" + who
				if who == "" {
					part = "global"
				}
				has := serves(who, "v2").Has
				if !slices.Equal(has["own"], []string{"v2 " + part}) {
					t.Errorf("%s's own new database holds %v", part, has["own"])
				}
				if !slices.Contains(has["board"], "v2 "+part) {
					t.Errorf("the new shared database %s sees holds %v", part, has["board"])
				}
				if db := has["db"]; !slices.Contains(db, "v1 "+part) || slices.ContainsFunc(db, func(r string) bool { return !strings.HasSuffix(r, " "+part) }) {
					t.Errorf("%s's database holds %v, want its own rows, v1's among them", part, db)
				}
			}
		})
	}
}
