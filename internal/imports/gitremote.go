package imports

// gitremote.go — Remote over internal/gitsrc's: the stages are its, named
// by the tile's key (<workspace>/.xbin/imports/<TileKey>.git, as
// deployments.ImportStage names them).

import (
	"context"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// GitRemote is Remote over r.
func GitRemote(r *gitsrc.Remote) Remote { return gitRemote{r} }

type gitRemote struct{ *gitsrc.Remote }

// stageRemoveWait bounds RemoveStage's wait for an operation that holds the
// stage: the plane removes the directory itself after telling the service.
const stageRemoveWait = time.Minute

func (g gitRemote) RemoveStage(tileKey string) error {
	st, err := g.Remote.NewStage(tileKey)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), stageRemoveWait)
	defer cancel()
	return g.Remote.RemoveStage(ctx, st)
}
