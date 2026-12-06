package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A manager's 5xx is said to a person by its class; the manager's own words
// stay in Detail.
func TestSbxErrorPlainAndDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.WriteHeader(http.StatusInternalServerError)
	body, _ := json.Marshal(map[string]any{"error": "Aurora POST /compute/v1/tenants/x/instances: 500 Internal Server Error", "retryAfterMs": 10000})
	rec.Body.Write(body)
	err := decodeSbxError("apps/coding-sandbox-aurora", rec.Result())
	var e *sbxError
	if !errors.As(err, &e) {
		t.Fatal("not an sbxError")
	}
	for _, bad := range []string{"POST /compute", "500 Internal Server Error", "retry in 10.0s", "Aurora", "apps/"} {
		if strings.Contains(e.Plain(), bad) {
			t.Errorf("Plain has %q: %s", bad, e.Plain())
		}
		if !strings.Contains(e.Detail(), bad) && bad != "apps/" && bad != "Aurora" {
			t.Errorf("Detail lacks %q: %s", bad, e.Detail())
		}
	}
	if !strings.Contains(e.Plain(), "still starting up") || !strings.Contains(e.Plain(), "a few seconds") {
		t.Errorf("Plain = %q", e.Plain())
	}
	if plainErr(fmt.Errorf("x: %w", err)) != e.Plain() || plainErr(errors.New("boom")) != "" {
		t.Error("plainErr")
	}
}

// A failed sandbox job's note is the plain sentence; the provider's words ride
// in the event's detail and the job's row.
func TestSandboxJobFailedNoteIsPlain(t *testing.T) {
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, nil)
	fx.waitRepoReady(t, p.ID)
	waitJobsDone(t, fx, p.ID)
	d := fx.ag.db
	_ = d.putSetting("halt", "1")
	j, err := d.queueJob(p.ID, 0, "", pjSandbox, "alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	fx.ag.eng.mu.Lock()
	epoch := fx.ag.eng.epoch
	fx.ag.eng.mu.Unlock()
	_, _ = d.q.Exec(`UPDATE project_jobs SET state='running', epoch=? WHERE id=?`, epoch, j.ID)
	j.Epoch, j.Attempts = epoch, projJobMaxAttempts
	pp, _ := d.getProject(p.ID)
	raw := &sbxError{Provider: "aurora", Status: 500, Refusal: "unavailable", Msg: "POST /compute/v1/tenants/x/instances: 500 Internal Server Error", RetryAfterMs: 10000}
	projWorkers.Lock()
	wk := projWorkers.m[fx.ag.eng]
	projWorkers.Unlock()
	wk.finish(pp, nil, j, jobOutcome{}, raw)
	var body string
	if err := d.q.QueryRow(`SELECT body FROM project_events WHERE project_id=? AND kind=? ORDER BY id DESC LIMIT 1`, p.ID, pevWorkspace).Scan(&body); err != nil {
		t.Fatal(err)
	}
	var b struct{ Text, Detail string }
	_ = json.Unmarshal([]byte(body), &b)
	if b.Text != "couldn't create the project's workspace — the sandbox service is still starting up — try again in a few seconds. Retry to try again" {
		t.Errorf("note = %q", b.Text)
	}
	if !strings.Contains(b.Detail, "500 Internal Server Error") || !strings.Contains(b.Detail, "retry in 10.0s") {
		t.Errorf("detail = %q", b.Detail)
	}
	if js := d.jobsWhere(`WHERE id=?`, j.ID); len(js) != 1 || !strings.Contains(js[0].Error, "POST /compute") {
		t.Errorf("job row lost the detail: %+v", js)
	}
}
