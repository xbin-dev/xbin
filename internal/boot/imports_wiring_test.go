package boot

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/sealed"
)

// covers D291 — boot wires the workspace agent's import lines to the
// records (broker.ImportFactsOf over the plane and the update service, in
// the broker step): a line is described from xbind's records — an update
// of a tile that isn't imported is the import's own refusal, an import of
// a source is xbind's line — never the "this xbin doesn't import tiles"
// refusal of an xbind whose facts aren't wired, and nothing is dialed.
func TestBootWiresTheImportLines(t *testing.T) {
	if testing.Short() {
		t.Skip("boots the first steps of a workspace")
	}
	quiet(t)
	ws := zsWorkspace(t)
	cfg := &Config{Workspace: ws, Listen: "127.0.0.1:0", InsecureVault: true, Privileges: NoPrivileges{}, Version: "test", LimitMem: "2G", Sealed: []sealed.Spec{}}
	d, err := cfg.Validate()
	if err != nil {
		t.Fatal(err)
	}
	st := &State{Cfg: cfg, WS: d.ws, Started: time.Now(), priv: cfg.Privileges}
	for _, s := range Steps {
		if err := s.Run(st); err != nil {
			t.Fatalf("boot step %s: %v", s.Name, err)
		}
		if s.Name == "broker" {
			break
		}
	}
	if st.Broker == nil {
		t.Fatal("no broker after the broker step")
	}
	owner := auth.Principal{Owner: true}
	pv, err := st.Broker.PreviewPlanned(owner, delegation.ChangeOp{Kind: delegation.KindImportUpdate, Args: json.RawMessage(`{"tile":"apps/zs"}`)}, nil)
	if err != nil || pv.Blocked != delegation.ImportNotImported {
		t.Fatalf("an update of a tile that isn't imported: %+v %v", pv, err)
	}
	pv, err = st.Broker.PreviewPlanned(owner, delegation.ChangeOp{Kind: delegation.KindTileImport, Args: json.RawMessage(`{"source":"github.com/acme/tiles/calendar@v1.2.0"}`)}, nil)
	if err != nil || !strings.HasPrefix(pv.Line, "Import the tile apps/calendar from github.com/acme/tiles/calendar — it is pinned to v1.2.0") || len(pv.Notes) != 1 || len(pv.Warnings) != 0 { // its CODE: a note, which leaves it ticked (D294)
		t.Fatalf("an import line: %+v %v", pv, err)
	}
}
