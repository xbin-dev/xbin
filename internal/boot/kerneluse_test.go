package boot

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Without sandboxes there is no filter that could ask: the list of tiles that
// use what the next release refuses is empty and says why, and a boot writes
// no file for it.
func TestKernelUseWithoutSandboxes(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	ws := zsWorkspace(t)
	d := zsBootWith(t, ws, nil)
	rq, _ := http.NewRequest("GET", d.url+"/api/xbin/kernel-use", nil)
	rq.Header.Set("Authorization", "Bearer "+d.owner)
	resp, err := http.DefaultClient.Do(rq)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"watched":false`) || !strings.Contains(string(b), "--isolate is off") || !strings.Contains(string(b), `"uses":[]`) {
		t.Errorf("GET /kernel-use: %d %s", resp.StatusCode, b)
	}
	if _, err := os.Stat(filepath.Join(ws, "data", "kernel-use.json")); !os.IsNotExist(err) {
		t.Errorf("a boot wrote data/kernel-use.json: %v", err)
	}
}
