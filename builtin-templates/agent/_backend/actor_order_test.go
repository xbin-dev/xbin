package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestFileOrder(t *testing.T) {
	call := func(name, path string) toolCall { return tc(name, name, fmt.Sprintf(`{"path":%q}`, path)) }
	for _, c := range []struct {
		what  string
		calls []toolCall
		want  [][]int
	}{
		{"figures, then totals", []toolCall{call("sheet_write", "a.xlsx"), call("sheet_write", "a.xlsx")}, [][]int{nil, {0}}},
		{"a page, then shown", []toolCall{call("file_write", "r.html"), call("render_html", "r.html")}, [][]int{nil, {0}}},
		{"looked at, changed, looked at", []toolCall{call("doc_read", "a.xlsx"), call("doc_read", "a.xlsx"), call("sheet_write", "./a.xlsx"), call("doc_read", "a.xlsx@1")}, [][]int{nil, nil, {0, 1}, {2}}},
		{"other files, other tools", []toolCall{call("sheet_write", "a.xlsx"), call("sheet_write", "b.xlsx"), call("web_fetch", "a.xlsx"), call("file_read", "c.txt")}, make([][]int, 4)},
		{"no path", []toolCall{tc("1", "file_write", `{}`), tc("2", "file_write", `{"path":7}`), tc("3", "file_write", `{`)}, make([][]int, 3)},
	} {
		if got := fileOrder(defaultConfig(), c.calls); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

// Changes of one file in a step are made as the model wrote them, and each is
// told what was so then.
func TestStepKeepsItsOrder(t *testing.T) {
	ag, _ := accessFixture(t)
	f := fakeOf(ag)
	r, err := ag.startRunOpts(runOpts{Title: "t", Cfg: defaultConfig(), Hold: true, Stamp: runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}})
	if err != nil {
		t.Fatal(err)
	}
	for k := range 8 { // (a goroutine that is started last mostly runs first: one turn would tell)
		book, text := fmt.Sprintf("s%d.xlsx", k), fmt.Sprintf("n%d.txt", k)
		ask := fmt.Sprintf("table %d.", k)
		f.on(lastUser(ask), callTools(
			tc("a", "sheet_write", fmt.Sprintf(`{"path":%q,"ops":[{"op":"set","sheet":"Sales","cell":"A1","values":[["North",120],["South",130]]}]}`, book)),
			tc("b", "sheet_write", fmt.Sprintf(`{"path":%q,"ops":[{"op":"set","sheet":"Sales","cell":"B3","value":"=SUM(B1:B2)"}]}`, book)),
			tc("c", "file_write", fmt.Sprintf(`{"path":%q,"content":"one two three"}`, text)),
			tc("d", "file_edit", fmt.Sprintf(`{"path":%q,"old_string":"one","new_string":"1"}`, text)),
			tc("e", "file_edit", fmt.Sprintf(`{"path":%q,"old_string":"three","new_string":"3"}`, text)),
			tc("f", "file_read", fmt.Sprintf(`{"path":%q}`, text)))).once()
		f.on(lastIs("tool", ""), say(fmt.Sprintf("done %d", k))).once()
		if _, _, err := ag.db.enqueue(r.ID, inboxUser, inboxBody{Text: ask, Source: "human", Sender: "alice"}, ""); err != nil {
			t.Fatal(err)
		}
		ag.eng.Poke(r.ID)
		waitFor(t, "its end", func() bool { return strings.Contains(transcript(ag.db, r.ID), fmt.Sprintf("A:done %d", k)) })
		msgs, err := ag.db.messages(r.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		var told []string
		for _, m := range msgs[len(msgs)-7:] {
			if m.Role == "tool" {
				told = append(told, m.Content)
			}
		}
		if len(told) != 6 || !strings.Contains(told[1], "250") || !strings.Contains(told[5], "1 two 3") {
			t.Fatalf("turn %d was told:\n%s", k, strings.Join(told, "\n---\n"))
		}
	}
}
