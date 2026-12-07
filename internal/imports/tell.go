package imports

// tell.go — what a tile's managers read (spec §4.6): while an update waits
// for them (mode notify, or a review), an update failed, or the last three
// checks failed, an alert (GET /alerts) and, once per such state and
// version, a push notice. Both are functions of the import's state alone,
// so they are the same after a restart.

import (
	"fmt"

	"github.com/xbin-dev/xbin/internal/deployments"
)

// AlertFor is the alert of what t says waits for tile's managers; nil for
// nothing.
func AlertFor(tile string, rec deployments.ImportRecord, st State, t Told) *Alert {
	runs := Version(rec.Current.Commit, rec.Current.Tag)
	switch t.What {
	case TellFailed:
		f := st.Failed
		return &Alert{Level: "warn", Kind: AlertFailed, Message: fmt.Sprintf(
			"The update of %s to %s didn't go through: %s. main keeps running %s. Try again, or look at the deploy log, in the tile's Deploy panel.",
			tile, Version(f.Commit, f.Tag), trimStop(f.Error), runs)}
	case TellReview:
		r := st.Review
		return &Alert{Level: "warn", Kind: AlertReview, Message: fmt.Sprintf(
			"An update of %s needs a tile manager: %s %s. It installs only when a manager reviews it in the tile's Deploy panel.",
			tile, Version(r.Commit, r.Tag), trimStop(r.Why))}
	case TellUpdate:
		e := seenOf(st, t.Commit)
		return &Alert{Level: "warn", Kind: AlertUpdate, Message: fmt.Sprintf(
			"An update of %s is waiting for a tile manager: %s%s. Install it from the tile's Deploy panel.",
			tile, Version(e.Commit, e.Tag), subjectWords(e.Subject))}
	case TellUnreachable:
		return &Alert{Level: "warn", Kind: AlertUnreachable, Message: fmt.Sprintf(
			"%s hasn't been able to check %s for updates %d times in a row: %s. It keeps running %s and tries again later.",
			tile, rec.Spec, st.Check.Failures, trimStop(st.Check.Error), runs)}
	case TellMoved, TellMovedBack:
		if st.Moved == nil {
			return nil
		}
		return &Alert{Level: "warn", Kind: AlertMoved, Message: MovedSentence(rec.Spec, *st.Moved) + " " + tile + " keeps running " + runs + "; follow it there, or stay, in the tile's Deploy panel."}
	}
	return nil
}

// MovedSentence is what a moved import's managers read (the Source
// section's box, the alert, bx import status): the repository moved and
// updates wait until they follow it there — or, when the old address
// answers by itself again, that someone else may hold that name now.
func MovedSentence(spec string, m Moved) string {
	if m.Again {
		return fmt.Sprintf("%s redirected to %s since %s and now answers by itself again: someone else may hold that name now. Look at the repository before updates resume.",
			spec, m.To, m.Since.UTC().Format("2 January 2006"))
	}
	return fmt.Sprintf("The repository moved: %s answers at %s now. Updates wait until you follow it there.", spec, m.To)
}

// PushFor is the push notice of t: its kind, title and body.
func PushFor(tile string, rec deployments.ImportRecord, st State, t Told) (kind, title, body string) {
	a := AlertFor(tile, rec, st, t)
	if a == nil {
		return "", "", ""
	}
	switch t.What {
	case TellFailed:
		title = "An update of " + tile + " didn't go through"
	case TellReview:
		title = "An update of " + tile + " needs a tile manager"
	case TellUpdate:
		title = "An update of " + tile + " is waiting for you"
	case TellUnreachable:
		title = tile + " can't check for updates"
	case TellMoved:
		title = "The repository of " + tile + " moved"
	case TellMovedBack:
		title = "The old address of " + tile + "'s repository answers again"
	}
	return "tile." + a.Kind, title, a.Message
}

// seenOf is seen's entry of commit, or one naming only the commit.
func seenOf(st State, commit string) Seen {
	if i := indexOf(st.Seen, commit); i >= 0 {
		return st.Seen[i]
	}
	return Seen{Commit: commit}
}

func subjectWords(s string) string {
	if s == "" {
		return ""
	}
	return " (" + trimStop(s) + ")"
}

// trimStop drops a sentence's final full stop, for one inside another.
func trimStop(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '.' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}
