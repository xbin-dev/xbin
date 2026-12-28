package boot

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D440 — a person is deleted while notifications of theirs wait: the
// deletion answers and clears what was theirs, a tile whose list of what waits
// named them goes on being answered, and a notification that is only now
// written for them (the workspace agent's wait a moment before they show, on a
// timer) finds no account. xbind asks for the account in all three, and the
// question itself panicked for one that is gone: the deletion stopped half way
// with no answer, the tile's calls had none from then on, and the timer took
// xbind down.
func TestAPersonDeletedWithNotificationsWaiting(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	d := zsBoot(t, zsWorkspace(t))
	for _, id := range []string{"alice", "bob"} {
		if _, err := d.st.Users.Upsert(users.User{ID: id, Role: users.RoleUser, Tiles: map[string]string{"apps/zsnode": users.LevelRead}}, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	d.st.Auth.RegisterInstance("i-node", "apps/zsnode")
	do := func(method, path, bearer, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, d.url+"/api/xbin"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	waiting := func(when string) {
		t.Helper()
		if code, raw := do("POST", "/notify/waiting", "i-node", `{"list":"drafts","waiting":[{"user":"alice","key":"d1","title":"Draft"},{"user":"bob","key":"d2","title":"Draft"}]}`); code != 200 {
			t.Errorf("%s: the tile's list of what waits: %d %s", when, code, raw)
		}
	}
	waiting("both there")
	theirs := func(ref string) inbox.Note {
		return inbox.Note{User: "bob", Sender: inbox.SenderWSAgent, Ref: ref, Kind: "agent.approval", Title: "Allow?", Level: inbox.Important, Needs: true}
	}
	// their agent asked them something: the request waits, and its row
	asked, err := d.st.Server.Delegation.NewRequest(delegation.Request{User: "bob", Agent: "xbin/agent", Kind: delegation.KindCall, Method: "POST",
		Target: "/api/apps/zsnode/send", Tile: "apps/zsnode", ContentType: "application/json"}, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	row := "agent-approval:" + asked.ID
	if _, err := d.st.Inbox.Add(theirs(row)); err != nil {
		t.Fatal(err)
	}

	if code, raw := do("DELETE", "/users/bob", d.owner, ""); code != 200 {
		t.Errorf("deleting bob: %d %s", code, raw)
	}
	if s := d.st.Inbox.StateOf("bob", inbox.SenderWSAgent, "", row); s != "" {
		t.Errorf("bob's row after the deletion: %q, want none", s)
	}
	if r, found := d.st.Server.Delegation.Request("bob", asked.ID); found {
		t.Errorf("their agent's request after the deletion: %s, want none", r.State)
	}
	waiting("bob gone")
	if _, err := d.st.Inbox.Add(theirs("agent-approval:later")); !errors.Is(err, inbox.ErrNoAccount) {
		t.Errorf("a notification for bob, gone: %v, want %v", err, inbox.ErrNoAccount)
	}
}
