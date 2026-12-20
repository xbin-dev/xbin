package boot

// tiledelete.go — deleting a tile (D351; broker tiledelete.go): the planes
// outside the broker a delete reaches — the agent jobs service, the
// deployments plane — and, before the watcher starts, the records a crash
// left open, settled (a delete undone, a restore put back into the
// holding area), each said.

import (
	"github.com/xbin-dev/xbin/internal/agentjobs"
	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/deployments"
)

func (st *State) stepTileDeletes() error {
	brk := st.Broker
	if brk == nil {
		return nil
	}
	h := broker.TileDeleteHooks{DeploymentPaths: deployments.Paths,
		ForgetHistory: func(tile string) { st.tileHistory().Forget(tile) }} // its history file and edges (D384)
	if dp := st.Deployments; dp != nil {
		h.ForgetDeployments, h.ReadmitDeployments = dp.ForgetForDelete, dp.ReadmitAfterDelete
	}
	if jobs := st.jobs.Load(); jobs != nil {
		h.JobsOf, h.ForgetJobs, h.AdoptJobs, h.JobFile = jobs.JobsOf, jobs.Forget, jobs.Adopt, agentjobs.FileOf
	}
	brk.SetTileDeleteHooks(h)
	brk.RecoverTileDeletes()
	if st.Server != nil {
		st.Server.DeletedTile = brk.DeletedTileAt // a deleted tile's path: xbind's own 410 page (D352)
	}
	return nil
}
