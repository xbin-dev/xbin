package push

// AgentRun is JobNotice without the job's tile and name (kept for callers
// that have neither): the row has no group.
func (s *Service) AgentRun(user, title, body, link, collapse string) {
	s.JobNotice(JobNote{User: user, Title: title, Body: body, Link: link, Collapse: collapse})
}
