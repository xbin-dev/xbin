// actor_order.go — which calls of a step wait for which, and what one that
// waits holds up.
//
// The calls of a step run side by side (runToolBatch). Those that are about
// the same session file don't where one of them changes it: they run one
// after another, as the model wrote them. It writes the figures and then the
// totals over them, or a page and then shows it, and is told of each what
// came of it at that point.
package main

import "context"

// fileChanges are the tools that change the session file they name, and
// fileLooks those that only look at it.
var (
	fileChanges = map[string]bool{"file_write": true, "file_edit": true, "sheet_write": true, "doc_write": true, "slides_write": true}
	fileLooks   = map[string]bool{"file_read": true, "file_view": true, "file_info": true, "file_diff": true, "doc_read": true, "doc_view": true, "render_html": true}
)

// fileOrder is for each of a step's calls the earlier ones that have to be
// over before it begins.
func fileOrder(cfg Config, calls []toolCall) [][]int {
	after := make([][]int, len(calls))
	files := make([]string, len(calls))
	for i, tc := range calls {
		change := fileChanges[tc.Function.Name]
		if !change && !fileLooks[tc.Function.Name] {
			continue
		}
		r, err := fileArg(cfg, decodeArgs(tc.Function.Arguments), "path")
		if err != nil || r.sandbox {
			continue // (one that names none is refused by itself)
		}
		files[i] = r.key
		for j, f := range files[:i] {
			if f == r.key && (change || fileChanges[calls[j].Function.Name]) {
				after[i] = append(after[i], j)
			}
		}
	}
	return after
}

// The tool calls of all conversations run in maxToolsGlobal slots. One that
// only waits for its turn (at a file that another call changes, at the memory
// for documents, which has a line of its own) needs none: where a few large
// documents were read, a dozen calls that waited for them kept every other
// conversation from reading a line of text.
type toolSlotKey struct{}

// withToolSlot is a call's context: leave gives its slot back, once.
func withToolSlot(ctx context.Context, leave func()) context.Context {
	return context.WithValue(ctx, toolSlotKey{}, leave)
}

// leaveToolSlot gives back the slot of the call that ctx is of, if it is one.
func leaveToolSlot(ctx context.Context) {
	if leave, ok := ctx.Value(toolSlotKey{}).(func()); ok {
		leave()
	}
}
