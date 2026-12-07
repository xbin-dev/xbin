package deployments

import (
	"cmp"
	"errors"
	"net/http"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// lockWant is what the lock of an imported tile does to one act: refused
// when it names main, the primary; refused when it names another deployment.
type lockWant struct{ onMain, onOther bool }

// lockTable names every act of the authority table. An act added to acts
// without a line here fails TestImportLockEveryAct: whoever adds an
// operation decides, here, whether it could put other code on an imported
// tile's main or move its primary.
var lockTable = map[Op]lockWant{
	// reads
	OpState: {}, OpLog: {}, OpDiff: {}, OpDiffWorkTree: {}, OpFetch: {}, OpBackups: {},
	// code and live reload onto the deployment named: main is locked
	OpPause: {onMain: true}, OpResume: {onMain: true}, OpReloadNow: {onMain: true}, OpAttach: {onMain: true},
	OpDeploy: {onMain: true}, OpPromote: {onMain: true}, OpRollback: {onMain: true},
	// which deployment is the primary, and its protection: the tile is locked
	OpPrimary: {onMain: true, onOther: true}, OpProtect: {onMain: true, onOther: true}, OpUnprotect: {onMain: true, onOther: true},
	// everything else stays: a restart moves no code, the other deployments
	// are the tile's own to run, data and settings aren't code
	OpRestart: {}, OpAdd: {}, OpRemove: {},
	OpEdge: {}, OpDeliveries: {}, OpAlwaysOn: {}, OpLimits: {},
	OpSeed: {}, OpReset: {}, OpVaultCopy: {}, OpBackup: {}, OpRestore: {}, OpBackupSchedule: {},
	OpRunNow: {}, OpPurge: {}, OpBranch: {}, OpBranchClear: {},
	// the import's own acts
	OpImportManage: {}, OpImportCheck: {},
	// following a repository: a tile that follows one already is refused
	OpImportAttach: {onMain: true, onOther: true},
}

// covers D288 — the lock, walked over every act of the package. On a tile
// whose record has an import, no act puts other code on main or moves the
// primary, whoever asks — the owner token and a tile manager here, who pass
// every authority row — and the refusal is the 409 with the word "imported"
// and the sentence that says what to do. Restart, the non-primary
// deployments, data and settings stay allowed. The same acts on a tile that
// isn't imported are never refused by it. An act this table doesn't know
// fails the test.
func TestImportLockEveryAct(t *testing.T) {
	pl := azPlane()
	const tile, spec = "apps/crm", "github.com/acme/tiles/calendar"
	for op, a := range acts {
		if a.imp == impUnset {
			t.Errorf("%s has no import rule: say in acts what it is to an imported tile's lock (authz_import.go)", op)
		}
		if _, ok := lockTable[op]; !ok {
			t.Errorf("%s isn't in lockTable: decide whether it could put other code on an imported tile's main or move its primary, and add it", op)
		}
	}
	for op := range lockTable {
		if _, ok := acts[op]; !ok {
			t.Errorf("lockTable names %s, which isn't an act", op)
		}
	}
	for op, want := range lockTable {
		for _, pr := range []auth.Principal{ownerP, azMia} { // both pass every row of authority that a lock could follow
			who := cmp.Or(pr.UserID, "the owner token")
			for _, target := range []struct {
				dep     string
				refused bool
			}{{util.MainDeployment, want.onMain}, {"dev", want.onOther}, {"", want.onMain}} {
				imported := Subject{Tile: tile, Deployment: target.dep, Primary: util.MainDeployment, Record: true, Seq: 4, Imported: spec}
				_, err := pl.Authorize(pr, op, imported)
				var e *Error
				locked := errors.As(err, &e) && e.Refusal == RefusalImported
				switch {
				case target.refused && !locked:
					t.Errorf("%s on %q of an imported tile by %s: %v, want the lock's refusal", op, target.dep, who, err)
				case target.refused && (e.Status != http.StatusConflict || e.Kind != KindPolicy || e.Msg != ImportedMsg(tile, spec)):
					t.Errorf("%s on %q: the lock answered %d %s %q", op, target.dep, e.Status, e.Kind, e.Msg)
				case !target.refused && locked:
					t.Errorf("%s on %q of an imported tile by %s is refused by the lock: %v", op, target.dep, who, err)
				}
				if c := pl.Can(pr, op, imported); target.refused && (c.OK || c.Refusal != RefusalImported) {
					t.Errorf("Can(%s on %q) = %+v, want the lock's refusal", op, target.dep, c)
				}
				plain := imported
				plain.Imported = ""
				if _, err := pl.Authorize(pr, op, plain); errors.As(err, &e) && e.Refusal == RefusalImported {
					t.Errorf("%s on a tile that isn't imported is refused as imported: %v", op, err)
				}
			}
		}
	}
	// Someone who may not act is told so, never the source: the lock is
	// judged after authority.
	if _, err := pl.Authorize(azReader, OpDeploy, Subject{Tile: tile, Deployment: "main", Record: true, Imported: spec}); err == nil ||
		errStatusOf(err) != http.StatusForbidden {
		t.Errorf("a person without access deploying onto an imported main: %v, want the 403", err)
	}
}

func errStatusOf(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}
