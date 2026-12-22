package boot

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/users"
)

// covers D396 — push off while a phone is registered reaches the
// workspace's admins through GET /alerts (the broker's AdminAlerts chain,
// chained after the earlier sources and before the LLM connector's, which
// both stay) and nobody else: a person who isn't an admin never gets it,
// their own phone registered or not.
func TestPushOffAlertReachesAdminsOnly(t *testing.T) {
	d := zsBoot(t, zsWorkspace(t))
	owner := "Bearer " + d.owner
	if _, err := d.st.Users.Upsert(users.User{ID: "ana", Role: users.RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	ana := "Cookie: xbin_session=" + d.st.Auth.NewSession("ana", "127.0.0.1")
	kinds := func(cred string) map[string]map[string]any {
		t.Helper()
		code, b := d.do(t, "GET", "/api/xbin/alerts", cred)
		var out struct{ Alerts []map[string]any }
		if code != 200 || json.Unmarshal(b, &out) != nil {
			t.Fatalf("alerts: %d %s", code, b)
		}
		got := map[string]map[string]any{}
		for _, a := range out.Alerts {
			got[a["kind"].(string)] = a
		}
		return got
	}
	if a := kinds(owner)["push-off"]; a != nil {
		t.Fatalf("push off, nothing registered: %+v", a)
	}
	// ana registers her phone, in her own session
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"deviceId": "ana-phone", "handle": "handle-ana", "publicKey": base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())})
	req, _ := http.NewRequest("POST", d.url+"/api/xbin/devices/push", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", strings.TrimPrefix(ana, "Cookie: "))
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rb, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("ana's registration: %d %s", resp.StatusCode, rb)
	}
	got := kinds(owner)
	a := got["push-off"]
	if a == nil || a["level"] != "warn" || a["dismiss"] != nil || !strings.Contains(a["message"].(string), "/xbin/devices") {
		t.Fatalf("the owner's push-off alert: %+v", a)
	}
	if got["llm-setup"] == nil {
		t.Errorf("the LLM connector's setup alert, chained after it, is gone: %v", got)
	}
	if a := kinds(ana)["push-off"]; a != nil {
		t.Errorf("a person who is not an admin got it (her own phone registered): %+v", a)
	}
}
