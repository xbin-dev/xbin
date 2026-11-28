package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// C6 (the confirm review of 40efdace): the admins' alert of state no claim
// explains says what it is and that xbind gives it to no other path — never
// "remove it" — and doesn't list a directory's own terminal layer.
func TestUnexplainedStateAlert(t *testing.T) {
	b, _ := keysFixture(t)
	root := b.Reg.Root
	orphan := util.CompKey("apps/removed-long-ago-tile")
	for _, rel := range []string{"data/vault/" + orphan + ".json", ".xbin/term/" + util.DirKey(keyAttack, keyAttack+"/notes") + "/upper/x"} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b.Reg.RefreshUnexplained()
	var msg string
	for _, a := range b.nameAlerts(auth.Principal{Owner: true}, true) {
		if strings.Contains(a.Message, "named after no tile") {
			msg = a.Message
		}
	}
	switch {
	case !strings.Contains(msg, "data/vault/"+orphan+".json"):
		t.Fatalf("the orphan vault isn't listed: %q", msg)
	case strings.Contains(msg, "remove it"):
		t.Errorf("the alert tells admins to remove it: %q", msg)
	case !strings.Contains(msg, "gives none of it to another path"):
		t.Errorf("the alert doesn't say xbind keeps it from other paths: %q", msg)
	case strings.Contains(msg, util.DirKey(keyAttack, keyAttack+"/notes")):
		t.Errorf("a directory's own layer is listed: %q", msg)
	}
}
