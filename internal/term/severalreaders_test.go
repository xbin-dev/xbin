package term

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// tileReaders are the functions of this package that read a session's one
// tile or directory (Session.tile, Session.Cwd, tileOf, onTileOrCwd — and,
// since the names are what is looked at, other types' fields called so),
// each with what it does for a session on several tiles. The five answers
// are several.go's.
var tileReaders = map[string]string{
	// the sets themselves
	"several.go set": "set", "several.go setOf": "set", "several.go otherNames": "set", "several.go other": "set", "several.go tokenOn": "one a tile",
	"sessiondir.go tileOf": "the first tile's resolver", "sessiondir.go onTileOrCwd": "the first tile's resolver", "sessiondir.go onTile": "the first tile's resolver",
	"sessiondir.go historyTile": "one tile's entries (HistoryMay asks each of several)",

	// each has to pass
	"agent.go OpenAgentWith": "each: the first here, the others in openSet; a resume's directory is the first's", "agentrestart.go judgeRestart": "each: restartSet", "agentrestart.go replaceAgent": "each: the set judgeRestart settled",
	"agentmay.go MayDrive": "each: severalBar comes before", "sessions.go mayReattach": "each: severalBar comes before", "sessions.go ListSeen": "each: severalBar comes before",
	"agentkept.go keptReader": "each: severalBar comes before", "llmtrace.go ConnectorTraceAdmit": "each: severalBar comes before", "trace.go ownsTrace": "each: severalBar comes before",
	"partition.go viewAsBarred": "each: severalBar comes before", "delegate.go DelegateEffective": "each: effectiveSet",
	"signin.go signinJudgeOne": "each: sourcesNow", "severalopen.go sourcesNow": "each", "severalopen.go severalRule": "each",
	"resumehome.go homeHeldJudge": "each: homePlanOn", "resumehome.go ResumeJudge": "its words", "tracehold.go TraceHeld": "its words",
	"signinswitch.go SigninSwitchOf": "each: the others go with it", "signinswitch.go switchGateWith": "each: the others go with it", "signinbind.go signinShellFor": "the first: the shell is an ordinary one, on its home",
	"llmhook.go llmRestart": "each: the others go with it", "subsignin.go subSigninFacts": "each: the others go with it", "subspawn.go SubSpawn": "each: the parent's tiles",
	"sessiontoken.go agentOpts": "each: the others go with it", "analysis.go analysisTarget": "each: the others go with it", "analysis.go analysisModels": "each: llmOffer", "analysissess.go startAnalysisSession": "each: llmGate, llmArm",
	"tracehist.go launchTraceReader": "each: openSet",

	// any matches
	"partition.go onTile": "any", "partition.go StopTileSessions": "any", "partition.go StopPartitionSessions": "any: each partition", "partitionhold.go opening": "any: each partition", "holdenv.go HoldEnv": "any",
	"sessions.go listFor": "the first's directory, and with several any",

	// one a tile
	"agenthold.go heldTiles": "one a tile", "severalopen.go mintAll": "one a tile", "severalopen.go pickOtherTargets": "one a tile", "severalopen.go targetOn": "one a tile",
	"partition.go partitionOn": "one a tile", "partition.go pickPartition": "one a tile", "prepare.go prepare": "one a tile: each directory", "severalenv.go tilesEnv": "one a tile", "severalenv.go severalGit": "one a tile",
	"agentdiff_several.go newSnaps": "one a tile", "agentdiff_several.go doEach": "one a tile", "agentdiff_several.go reportEach": "one a tile", "agentdiff_several.go under": "one a tile", "agentdiff_several.go fullDiffOn": "one a tile",
	"agentdoor.go toolSession": "the first, and Tiles with a principal of each", "target.go echoOf": "the first's target is the session's; the others' are theirs",

	// once, and once for each org
	"sesslimit.go openSessionsBut": "once: Others go with it",

	// the first stands for it
	"history.go ListHistoryOf": "the first's directory, and with several any", "history.go sessionHistoryDir": "one tile's: severalHistoryDir comes before", "history.go saveHistoryEntry": "the first, and Tiles",
	"sessions.go info": "the first, and Tiles", "sessions.go List": "the first, and Tiles", "sessions.go changed": "the first: the event's component (SeveralOf says the rest)",
	"sessionevent.go publish": "the first: the event's component, and Tiles", "agentstatus.go publishStatus": "the first: the event's component, and Tiles",
	"sbx.go register": "the first, and Tiles", "sbx.go sbxExited": "the first: the failure's row", "sbx.go noteOOM": "the log", "diedatstart.go diedAtStart": "the log", "home.go endForHome": "the log",
	"signin.go endForSignin": "the log", "llmhook.go llmEnd": "the log", "llmtrace.go traceOpen": "the first: the capture's tile", "agentaccount.go homeAccount": "the first: where its home's sign-out runs",
	"signinhome.go OwnLoginOf": "the first: where its home's sign-out runs", "signindevice.go deviceOpened": "the first: where its home's sign-out runs", "base.go movedLayer": "the first: the layer", "partition.go sessionLayer": "the first: the layer",
	"analysistools.go doorSession": "the first: the analysis's tile", "tileend.go afterEnd": "the first: without it there is no resume",
	"severalhist.go pastTiles": "each",
}

// A session on several tiles breaks quietly where one tile is asked for all
// of them: a level that isn't looked at gives somebody access, an ending
// that isn't noticed leaves a session writing in a tile that is gone. So a
// function that reads a session's one tile is listed with what it does for
// several (several.go says the five answers); a new one fails here until
// it is.
func TestReadersOfASessionsTile(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, p := range pkgs {
		for name, f := range p.Files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					if x, ok := n.(*ast.SelectorExpr); ok {
						switch x.Sel.Name {
						case "tile", "Cwd", "tileOf", "onTileOrCwd":
							found[filepath.Base(name)+" "+fd.Name.Name] = true
						}
					}
					return true
				})
			}
		}
	}
	if len(found) < 40 {
		t.Fatalf("only %d readers found: is it still looking at the right names?", len(found))
	}
	var said []string
	for k := range found {
		if tileReaders[k] == "" {
			said = append(said, k+" reads a session's one tile and isn't listed in tileReaders: what does it do for a session on several (several.go)?")
		}
	}
	for k := range tileReaders {
		if !found[k] {
			said = append(said, k+" is listed in tileReaders and reads no session's tile any more: drop it")
		}
	}
	sort.Strings(said)
	for _, s := range said {
		t.Error(s)
	}
}
