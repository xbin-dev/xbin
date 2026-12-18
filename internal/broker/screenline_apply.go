package broker

// screenline_apply.go — an approved line on a person's own screens,
// applied by xbind into their own layout pref (D363; obs/layoutwrite.go).

import (
	"encoding/json"
	"errors"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/obs"
)

// errOwnScreenStale: the person's screen moved between the line's last
// description and its write.
var errOwnScreenStale = errors.New("the screen changed since the plan was proposed: nothing was applied — ask your agent to propose it again")

// ApplyOwnScreen applies op — a line on p's own screens — to p's own
// layout pref and answers what it made ({screen: ref}). p is the approving
// person's own principal, and the server applies only a line of their own
// plan through it (changeset_screen.go there): nobody else's bucket is
// ever named here, only p's. Under the bucket's lock the line is described
// again from the layout as stored and written only while the screen is
// what the review showed (pin: the line's Pin as just described).
func (b *Broker) ApplyOwnScreen(p auth.Principal, op delegation.ChangeOp, sees func(string) bool, pin string) (json.RawMessage, error) {
	if p.Component != "" || p.Agent != "" || p.Impersonator != "" || p.UserID == "" && !p.Owner {
		return nil, errors.New("a person's screens are written as that person")
	}
	if !delegation.ScreenOwn(op) {
		return nil, errors.New("not a line on your own screens")
	}
	var ref string
	err := b.obs.UpdateOwnLayout(ownUser(p), func(cur json.RawMessage) (json.RawMessage, obs.LayoutChange, error) {
		d := screenDesc{b: b, p: p, sees: sees, own: cur, newID: newScreenID}
		l, err := d.describe(op)
		switch {
		case err != nil:
			return nil, obs.LayoutChange{}, err
		case l.pv.Blocked != "":
			return nil, obs.LayoutChange{}, errors.New(l.pv.Blocked)
		case l.pv.Pin != pin:
			return nil, obs.LayoutChange{}, errOwnScreenStale
		}
		ref = l.ref
		return l.next, l.ch, nil
	})
	if err != nil {
		return nil, err
	}
	return mustJSON(map[string]string{"screen": ref}), nil
}
