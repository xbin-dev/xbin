package main

// taskChecksPending: task k's head has CI running — the watch's summary, or
// the open PR's checks as last read. A task whose turn ended in this state
// waits for CI (the platform wakes it when the checks settle: scm_ci.go).
func taskChecksPending(k *ProjectTask, ci *CISummary) bool {
	if ci != nil && ci.State != ciNone {
		return ci.State == "pending"
	}
	for _, pr := range k.taskPRs() {
		if pr.State == "open" && pr.Checks == "pending" {
			return true
		}
	}
	return false
}
