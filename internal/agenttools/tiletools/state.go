package tiletools

// state.go — the tile's deployments as GET /api/xbin/deployments answers
// them in the session's view (what `bx live-reload` and `bx deployment ls`
// read), and the sentences every tool says from them: where saves go, what
// a deployment runs.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
)

// depState is the answer of GET /deployments (docs/protocol/deployments.md).
type depState struct {
	Tile             string `json:"tile"`
	Record           bool   `json:"record"`
	Seq              int64  `json:"seq"`
	View             string `json:"view"`
	Primary          string `json:"primary"`
	LiveReload       string `json:"liveReload"`
	LastLiveReload   string `json:"lastLiveReload"`
	ProtectedPrimary bool   `json:"protectedPrimary"`
	LiveReloadSince  *struct {
		At string `json:"at"`
		By string `json:"by"`
	} `json:"liveReloadSince"`
	WorkTree *struct {
		Changed int    `json:"changed"`
		Since   string `json:"since"`
		Branch  string `json:"branch"`
	} `json:"workTree"`
	Features []string `json:"features"`
	Import   *struct {
		Spec    string `json:"spec"`
		Current any    `json:"current"`
	} `json:"import"`
	Allowed map[string]canAnswer `json:"allowed"`
	Caller  *struct {
		Level string               `json:"level"`
		Can   map[string]canAnswer `json:"can"`
	} `json:"caller"`
	Deployments []depRow `json:"deployments"`
}

// depRow is one Deployment of the state.
type depRow struct {
	Name       string `json:"name"`
	Primary    bool   `json:"primary"`
	LiveReload bool   `json:"liveReload"` // follows the work tree
	Checkpoint *struct {
		ID string `json:"id"`
	} `json:"checkpoint"`
	Status struct {
		State     string     `json:"state"`
		Gen       int        `json:"gen"`
		Error     string     `json:"error"`
		Serving   string     `json:"serving"`
		Deploying *depEntry  `json:"deploying"`
		Queued    []depEntry `json:"queued"`
	} `json:"status"`
	URL            string                        `json:"url"`
	API            string                        `json:"api"`
	Branch         string                        `json:"branch"`
	BranchOverride string                        `json:"branchOverride"`
	LastDeploy     *depEntry                     `json:"lastDeploy"`
	Data           *struct{ State, Busy string } `json:"data"`
	Can            map[string]canAnswer          `json:"can"`
}

// canAnswer is one permission of the state (the plane's Can).
type canAnswer struct {
	OK      bool   `json:"ok"`
	Why     string `json:"why"`
	Kind    string `json:"kind"`
	Refusal string `json:"refusal"`
}

// depEntry is one deploy attempt (DeployEntry).
type depEntry struct {
	ID          int64  `json:"id"`
	Deployment  string `json:"deployment"`
	How         string `json:"how"`
	From        string `json:"from"`
	Checkpoint  string `json:"checkpoint"`
	Previous    string `json:"previous"`
	Result      string `json:"result"`
	Phase       string `json:"phase"`
	Error       string `json:"error"`
	By          string `json:"by"`
	Agent       bool   `json:"agent"`
	Branch      string `json:"branch"`
	RequestedAt string `json:"requestedAt"`
	FinishedAt  string `json:"finishedAt"`
}

func (e *depEntry) running() bool { return e != nil && (e.Result == "queued" || e.Result == "running") }

func (st *depState) primary() string {
	if st.Primary == "" {
		return "main"
	}
	return st.Primary
}

func (st *depState) row(name string) *depRow {
	for i := range st.Deployments {
		if st.Deployments[i].Name == name {
			return &st.Deployments[i]
		}
	}
	return nil
}

// names lists the deployments, main first.
func (st *depState) names() []string {
	var out []string
	for _, d := range st.Deployments {
		out = append(out, d.Name)
	}
	return out
}

// state reads the tile's deployments as p sees them; an error is the
// API's refusal (apiError) or a bad answer.
func (t *tools) state(ctx context.Context, p auth.Principal, tile string) (*depState, error) {
	r := t.get(ctx, p, "/api/xbin/deployments", url.Values{"tile": {tile}}, maxBody)
	if !r.ok() {
		return nil, r.err()
	}
	var st depState
	if err := json.Unmarshal(r.body, &st); err != nil {
		return nil, &apiError{Status: http.StatusInternalServerError, Msg: "xbind's deployments answer did not parse: " + err.Error()}
	}
	if st.Tile == "" {
		st.Tile = tile
	}
	return &st, nil
}

// runs says what deployment d runs: "the work tree (live reload)" or
// "c:3f2a1c9".
func (d *depRow) runs() string {
	if d == nil {
		return "its current code"
	}
	if d.Checkpoint != nil && d.Checkpoint.ID != "" {
		return d.Checkpoint.ID
	}
	if d.LiveReload {
		return "the work tree"
	}
	return "its current code"
}

// savesLine says where saves go now, in one sentence.
func (t *tools) savesLine(st *depState) string {
	p := st.primary()
	switch {
	case !st.Record:
		return fmt.Sprintf("Saves reach everyone: %s has no deployments, so every save rebuilds and reloads what people use (live reload on %s).", st.Tile, p)
	case st.LiveReload == p:
		return fmt.Sprintf("Saves reach %s, the primary: every save reaches everyone using %s.", p, st.Tile)
	case st.LiveReload != "":
		return fmt.Sprintf("Saves reach %s only (live reload follows it); %s, the primary, runs %s.", st.LiveReload, p, st.row(p).runs())
	}
	s := "Saves reach nothing: live reload is paused"
	if since := st.LiveReloadSince; since != nil {
		s += " by " + short(since.By)
		if a := t.ago(since.At); a != "" {
			s += " " + a
		}
	}
	if wt := st.WorkTree; wt != nil && wt.Since != "" {
		s += fmt.Sprintf(" (%d file(s) changed since %s)", wt.Changed, wt.Since)
	}
	s += fmt.Sprintf("; %s runs %s.", p, st.row(p).runs())
	return s
}

// savesMoved says how a change moved where saves go ("" when it didn't).
func savesMoved(before, after *depState) string {
	if before == nil || after == nil || before.LiveReload == after.LiveReload {
		return ""
	}
	switch {
	case after.LiveReload == "" && before.LiveReload != "":
		return fmt.Sprintf("Live reload is paused now (it was on %s): later saves reach nothing until someone resumes it.", before.LiveReload)
	case before.LiveReload == "":
		return fmt.Sprintf("Live reload follows %s now: later saves reach it.", after.LiveReload)
	}
	return fmt.Sprintf("Live reload moved from %s to %s: later saves reach %s only.", before.LiveReload, after.LiveReload, after.LiveReload)
}

// refusalText words an API refusal for a model: the plane's own sentence,
// then what to do about it.
func refusalText(e *apiError) string {
	msg := e.Msg
	switch {
	case e.Refusal == "imported":
		return msg + "\nThis tile runs a git repository's code on main: work on its editable deployment instead, and ship through the repository (bx import upstream). Not yours to work around."
	case strings.Contains(msg, " is protected"):
		return msg + "\nOnly a tile manager can do this, in their own session (the Deployments panel, or bx on the host). Tell the person; it is not yours to work around."
	case e.Status == http.StatusForbidden:
		return msg + "\nThis session isn't allowed to do this. Tell the person who can; don't look for another way in."
	}
	return msg
}

// noDeployment is the answer for a deployment the tile doesn't have.
func noDeployment(st *depState, name string) string {
	have := strings.Join(st.names(), ", ")
	if have == "" {
		have = "main"
	}
	return fmt.Sprintf("%s has no deployment named %s (it has: %s). Create it with tile_deployment action=add name=%s.", st.Tile, name, have, name)
}
