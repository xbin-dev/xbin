package push

// adminalert.go — what the push plane tells the workspace's admins through
// the alert chain (GET /api/xbin/alerts; boot chains AdminAlerts into the
// broker's AdminAlerts, and into AdminShellAlerts for the shell an admin
// drives, after the earlier sources; D396). While phone notifications are
// off for the workspace — never turned on, or turned off; never while the
// environment sets the relay — and at least one phone is registered, one
// alert says so and where to turn them on. It goes with its cause (push
// turned on, or the last registration gone): nothing is stored, and there is
// no route that dismisses it for the workspace. A person's own dismissal
// holds while its words stay the same, so they carry no number and no name.
// The message names /xbin/devices in words: a shell or an admin console from
// before it shows an alert's text and nothing else.
//
// It tells an admin only that some registration exists, which GET
// /push/config already tells them (`devices`).

// AlertOff is the push-off alert's kind.
const AlertOff = "push-off"

// offAlertWords is its message: no number and no name in it.
const offAlertWords = "Phone notifications are off for this workspace, so the phones registered here get none. " +
	"Turn them on at /xbin/devices, under Phone notifications."

// AdminAlert is one notice for the workspace's admins.
type AdminAlert struct {
	Level   string // warn
	Kind    string
	Message string
}

// AdminAlerts are the push plane's notices for admins, as they stand now:
// push off while a phone is registered.
func (s *Service) AdminAlerts() []AdminAlert {
	if _, src := s.storedRelay(); src == "env" || s.Enabled() || s.st.count() == 0 {
		return nil
	}
	return []AdminAlert{{Level: "warn", Kind: AlertOff, Message: offAlertWords}}
}
