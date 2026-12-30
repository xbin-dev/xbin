package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// What bx says of how many people's instances run at once: a number that was
// set, the memory there is for them, and an older xbind's answer, which has a
// number alone.
func TestLimitsLines(t *testing.T) {
	for _, tc := range []struct{ name, answer, want string }{
		{"memory decides", `{"maxRunning":43,"byMemory":true,"running":3,"fits":43,"takesBytes":78643200,"budgetBytes":1073741824,"eachBytes":26214400,"partitionBytes":0}`,
			`apps/x: as many people's instances at once as there is memory for, 43 as things are now
  running now: 3
  their memory: 75.0MB of 1.0GB
  one more takes about 25.0MB
  data of each person: no per-partition ceiling`},
		{"a manager's number that is more than fits now", `{"maxRunning":43,"byMemory":true,"atMost":60,"partitionBytes":0}`,
			`apps/x: as many people's instances at once as there is memory for, 43 as things are now, and never more than 60
  data of each person: no per-partition ceiling`},
		{"a number", `{"maxRunning":20,"byMemory":false,"atMost":20,"running":3,"fits":43,"takesBytes":78643200,"budgetBytes":1073741824,"eachBytes":26214400,"partitionBytes":1048576}`,
			`apps/x: at most 20 people's instances at once
  running now: 3 (there is memory for 43)
  their memory: 75.0MB
  one more takes about 25.0MB
  data of each person: 1.0MB`},
		{"who may not see how many run", `{"maxRunning":43,"byMemory":true,"partitionBytes":0}`,
			`apps/x: as many people's instances at once as there is memory for, 43 as things are now
  data of each person: no per-partition ceiling`},
		{"an older xbind", `{"maxRunning":6,"partitionBytes":0}`, `apps/x: at most 6 people's instances at once
  data of each person: no per-partition ceiling`},
		{"the workspace's, to a manager", `{"maxRunning":70,"byMemory":true}`, `apps/x: as many people's instances at once as there is memory for, 70 as things are now`},
		{"nothing known", `{"maxRunning":0,"byMemory":false}`, `apps/x: no cap on people's instances at once`},
	} {
		var l map[string]any
		if err := json.Unmarshal([]byte(tc.answer), &l); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(limitsLines("apps/x", l), "\n"); got != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.name, got, tc.want)
		}
	}
	for kind, want := range map[string]string{"memory": "the server was short of memory", "refused": "somebody was turned away", "later": "Z: later)"} {
		if got := capsHitWords("apps/x", "2026-12-30T12:00:00Z", kind, 3); !strings.Contains(got, want) || !strings.Contains(got, "bx partition limits apps/x") {
			t.Errorf("%s: %s", kind, got)
		}
	}
}
