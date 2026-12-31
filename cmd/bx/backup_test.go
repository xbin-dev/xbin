package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// What a backup couldn't read, and what a restore couldn't bring back, is a
// warning beside the line that says it worked. bx restore said "restored" of a
// backup whose data was gone.
func TestBxSaysWhatABackupLacks(t *testing.T) {
	answer := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, answer) }))
	defer srv.Close()
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	backup, restore := func() error { return cmdBackup([]string{"apps/x"}) }, func() error { return cmdRestore([]string{"apps/x"}) }
	partition := func() error { return cmdRestore([]string{"apps/x", "--partition", "--yes"}) }
	for _, c := range []struct {
		do           func() error
		answer, says string
	}{
		{backup, `{"ok":"true","version":"v1"}`, ""},
		{backup, `{"ok":"true","version":"v1","unreadable":["apps/x: db/db.sqlite, block 3","apps/x's deployment dev: files/a"]}`,
			"bx: warning: this can't be read, so the backup lacks it: apps/x: db/db.sqlite, block 3\nbx: warning: this can't be read, so the backup lacks it: apps/x's deployment dev: files/a\n"},
		{restore, `{"ok":true}`, ""},
		{restore, `{"ok":true,"unreadable":"db/db.sqlite, block 3"}`, "bx: warning: the backup lacks what couldn't be read when it was made: db/db.sqlite, block 3\n"},
		{restore, `{"ok":true,"dataMissing":"its data archive is gone"}`, "bx: warning: its data archive is gone\n"},
		{partition, `{"ok":true,"partition":"user:a","version":"v1","unreadable":"db/x, block 1"}`, "bx: warning: the backup lacks what couldn't be read when it was made: db/x, block 1\n"},
	} {
		answer = c.answer
		var err error
		if said := captureStderrW2(t, func() { err = c.do() }); err != nil || said != c.says {
			t.Errorf("%s: %v, and on stderr %q, want %q", c.answer, err, said, c.says)
		}
	}
}
