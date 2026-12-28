package xbin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// UserNotification is a notification to one person: their inbox row and a
// push to their xbin app devices (NotifyUserWith, NotifyUserResult).
type UserNotification struct {
	// User is the id of the person to notify — CallerInfo.User of a request
	// they made. They must be able to read this tile.
	User  string
	Title string // plain text, required
	Body  string // plain text
	// Link opens the tile at a place when the notification is tapped:
	// "#fragment", "?query" or a path inside the tile ("" = the tile).
	Link string
	// Kind labels the notification (a–z 0–9 -): the push kind becomes
	// tile.<kind>, which a device may filter on. Optional.
	Kind string
	// CollapseID makes a later notification replace an earlier one with the
	// same id (A–Z a–z 0–9 . _ : -, at most 64) — on the phone, and in the
	// person's inbox, where it is the row's ref: ResolveNotification names
	// it. Optional.
	CollapseID string

	// The rest is the person's inbox row (an xbind that keeps one: the
	// "inbox/1" feature; an older one ignores them and sends today's push).

	// Level is what it asks of the person: NotificationQuiet (nothing:
	// something finished), NotificationNormal (the default: they must act on
	// it, or must know it; it stands until it is done or they put it away) or
	// NotificationImportant (the same, first and through a Focus). The
	// person's cap for this tile and the tile's budget may store it lower:
	// NotifyUserResult says so.
	Level string
	// Group is the place inside the tile it belongs to — a conversation, a
	// project ("c=42", "proj=3"; 1–64 of A–Z a–z 0–9 . _ : = / -) — which
	// the web groups by and a phone threads by; GroupTitle names it.
	Group      string
	GroupTitle string
	// Expires, when set, is when it stops mattering: the row goes to
	// history by itself (a reminder, "the meeting starts in 10 minutes").
	// Within the coming year.
	Expires time.Time
	// Needs marks it as waiting for the person (a question, an approval):
	// say when it is done (NotifyDone, with its CollapseID).
	Needs bool
	// Actions are its buttons, at most 4 — on the phone's lock screen, in
	// the app's inbox and in the web's. An older xbind or app shows the
	// notification without them.
	Actions []NotificationAction

	// Picture is a picture of the tile's own beside its icon — a sender's
	// face, a camera's frame — the bytes of a PNG or a JPEG of at most 256 KB
	// and 2048 pixels a side; PicturePath, instead, a path of this tile's own
	// API that answers one ("avatars/42"). xbind keeps its own small copy.
	// One it can't use is left out and never costs the notification:
	// NotifyResult.Hint says why. An xbind before "inbox/2" ignores both.
	Picture     []byte
	PicturePath string
	// Person names whom it shows. A phone then draws the notification as one
	// from them: only where it is.
	Person string
}

// NotificationAction is a button on a notification. With a Path it calls
// this tile's own API when the person presses it, exactly as this tile's
// page open in front of them would: the same Caller(r), their partition.
// xbind makes the call, once, and takes the notification back when it
// answers 2xx; any other answer keeps it and shows the person the status.
// Without a Path it opens the tile at Open.
type NotificationAction struct {
	ID    string // 1–32 of A–Z a–z 0–9 . _ -, one of its own in the notification
	Label string // at most 40 characters
	Icon  string // an icon's name (docs/native.md §Icons); optional
	// Destructive is drawn as such, and a phone asks to be unlocked first.
	Destructive bool
	// Unlock asks a phone to be unlocked first, for a button that isn't a
	// passer-by's to press: an approval, an answer in the person's name.
	// Destructive and Input do by themselves.
	Unlock bool
	// Input, when set, asks for the person's words first (a reply): they
	// arrive as the body's "text". One action of a notification may.
	Input *NotificationInput

	Method string // POST ("" too), PUT, PATCH or DELETE
	Path   string // of this tile's API: "archive", "/items/7?now=1"
	Body   any    // JSON, at most 4 KiB; an object when Input is set

	Open string // "#fragment", "?query" or a path inside the tile
}

// NotificationInput is what the field of an action that takes words says.
type NotificationInput struct {
	Placeholder string `json:"placeholder,omitempty"` // at most 60 characters
	Button      string `json:"button,omitempty"`      // the button that sends them ("" Send)
}

// wire is a as POST /notify reads it.
func (a NotificationAction) wire() map[string]any {
	out := map[string]any{"id": a.ID, "label": a.Label}
	if a.Icon != "" {
		out["icon"] = a.Icon
	}
	if a.Destructive {
		out["destructive"] = true
	}
	if a.Unlock {
		out["unlock"] = true
	}
	if a.Input != nil {
		out["input"] = a.Input
	}
	if a.Path == "" {
		out["open"] = a.Open
		return out
	}
	call := map[string]any{"path": a.Path}
	if a.Method != "" {
		call["method"] = a.Method
	}
	if a.Body != nil {
		call["body"] = a.Body
	}
	out["call"] = call
	return out
}

// Notification levels (UserNotification.Level).
const (
	NotificationQuiet     = "quiet"     // something finished: no sound, not counted, gone once opened
	NotificationNormal    = "normal"    // they must act or must know: it stands
	NotificationImportant = "important" // the same, first and through a Focus
)

// NotifyResult is what xbind made of a notification (NotifyUserResult).
type NotifyResult struct {
	// ID is the person's inbox row; "" on an xbind without the inbox, from
	// a non-primary deployment, and when the person turned this tile's
	// notifications off.
	ID string
	// Level is the level it was stored at, as far as this tile may know:
	// the person's cap for it and this tile's own budget; Limited says the
	// budget lowered it (back off).
	Level   string
	Limited bool
	// Why says, in xbind's words with the numbers, why it was stored
	// lower than asked, when xbind's flood bound for this tile did it
	// (stored quiet, never pushed); "" otherwise and on an older xbind.
	Why string
	// Suppressed: sent from a deployment that isn't the tile's primary,
	// which never notifies (it is listed as would-notify).
	Suppressed bool
	// Hint is how the notification could be better, for whoever writes the
	// tile: it names no place to act, nothing can say it is done, its picture
	// was left out ("": nothing to say).
	Hint string
}

// ErrNotifyRateLimited is returned (wrapped, with xbind's words) when
// xbind refused a notification: past this tile's flood bound and the quiet
// room after it — or, on an older xbind or one without the inbox, past the
// bound alone; try again later. (Over a person's limit a notification is
// dropped quietly, never refused.)
var ErrNotifyRateLimited = errors.New("xbin: too many notifications")

// NotifyFinished tells a person that something of theirs finished in the
// background, to pick up when they like. Quiet: in their notifications, on
// their phone without a sound; opening it ends it, and so does a week.
//
//	err := xbin.NotifyFinished(ctx, u, "Your export is ready", "orders-2026.csv, 4 MB", "#exports/9")
func NotifyFinished(ctx context.Context, user, title, body, link string) error {
	return NotifyUserWith(ctx, UserNotification{User: user, Title: title, Body: body, Link: link, Level: NotificationQuiet})
}

// NotifyNeeds tells a person that something is stuck on them, and what they
// can do about it. It stays in front of them, on the web and on their
// phones, until NotifyDone(ctx, key) or they put it away; key names it
// (A–Z a–z 0–9 . _ : -, at most 64), and a later one with the same key
// replaces it. It is for a single thing whose end is in one place: pair it
// with a NotifyDone there. Where more waits, or ends in more places than one,
// Waits keeps track itself. actions are its buttons.
//
//	err := xbin.NotifyNeeds(ctx, u, "approval-17", "Approve deploy v2.3 to prod?", "3 services", "#approvals/17")
func NotifyNeeds(ctx context.Context, user, key, title, body, link string, actions ...NotificationAction) error {
	if key == "" {
		return errors.New("xbin: NotifyNeeds needs a key: NotifyDone names it once the thing is done")
	}
	return NotifyUserWith(ctx, UserNotification{User: user, Title: title, Body: body, Link: link, CollapseID: key,
		Level: NotificationImportant, Needs: true, Actions: actions})
}

// NotifyKnow tells a person something that happened and that they must know.
// It stays in front of them until they put it away.
//
//	err := xbin.NotifyKnow(ctx, u, "Your card was declined", "Orders are paused until it is replaced.", "#billing")
func NotifyKnow(ctx context.Context, user, title, body, link string) error {
	return NotifyUserWith(ctx, UserNotification{User: user, Title: title, Body: body, Link: link, Level: NotificationNormal})
}

// NotifyDone says that what this tile notified people of under key is done —
// answered here, by someone else, or by itself: it goes from every screen of
// everyone who was told. It is ResolveNotification for everyone, on an older
// xbind too (there the error may wrap ErrNotificationsUnsupported), and it
// goes on when ctx is cancelled (a handler's is, when its page closes): an
// end that isn't said leaves the thing in front of them.
//
//	_ = xbin.NotifyDone(ctx, "approval-17")
func NotifyDone(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return ResolveNotification(ctx, "", key, NotificationResolved)
}

// NotifyUser notifies a person (POST /api/xbin/notify) at the default level:
// it stays in front of them until it is done or they put it away. Prefer the
// word that says what it asks of them: NotifyFinished, NotifyNeeds or
// NotifyKnow. It becomes a row in their notification inbox (an xbind with
// "inbox/1") and a push notification to their registered xbin app
// devices. The person must be able to read this tile. Call it from the
// backend. Delivery is best-effort and asynchronous: a nil error means
// xbind accepted it, not that a phone showed it (push may be off, the
// person may have no device, may have muted this tile, or be over their
// hourly limit). Distinct from Notify, the in-shell toast.
//
//	err := xbin.NotifyUser(ctx, xbin.Caller(r).User, "Approval needed", "Deploy v2.3 to prod?", "#approvals/17")
func NotifyUser(ctx context.Context, user, title, body, link string) error {
	return NotifyUserWith(ctx, UserNotification{User: user, Title: title, Body: body, Link: link})
}

// NotifyUserWith is NotifyUser with every field.
func NotifyUserWith(ctx context.Context, n UserNotification) error {
	_, err := NotifyUserResult(ctx, n)
	return err
}

// NotifyUserResult is NotifyUserWith that also answers what xbind made of
// the notification: the person's inbox row, the level it was stored at. As
// all of these it goes on when ctx is cancelled: a handler's is once it has
// answered, and what it left to a goroutine tells people after that.
func NotifyUserResult(ctx context.Context, n UserNotification) (NotifyResult, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	// today's six fields always (an older xbind reads these bytes as they
	// were); the inbox's only when set
	body := map[string]any{"user": n.User, "title": n.Title, "body": n.Body, "link": n.Link, "kind": n.Kind, "collapseId": n.CollapseID}
	if n.Level != "" {
		body["level"] = n.Level
	}
	if n.Group != "" || n.GroupTitle != "" {
		body["group"] = map[string]string{"key": n.Group, "title": n.GroupTitle}
	}
	if !n.Expires.IsZero() {
		body["expires"] = n.Expires.Unix()
	}
	if n.Needs {
		body["needs"] = true
	}
	if len(n.Actions) > 0 {
		body["actions"] = actionsWire(n.Actions)
	}
	switch {
	case len(n.Picture) > 0: // (what it is xbind reads from the bytes, not from here)
		body["picture"] = "data:;base64," + base64.StdEncoding.EncodeToString(n.Picture)
	case n.PicturePath != "":
		body["picture"] = n.PicturePath
	}
	if n.Person != "" {
		body["person"] = map[string]string{"name": n.Person}
	}
	resp, msg, err := notifyPost(ctx, body)
	left := false
	if err == nil && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusRequestEntityTooLarge) && body["picture"] != nil {
		// longer than it reads (an xbind before "inbox/2": any picture): the
		// notification goes without it (what else is wrong is answered again)
		delete(body, "picture")
		left = true
		resp, msg, err = notifyPost(ctx, body)
	}
	if err != nil {
		return NotifyResult{}, err
	}
	if resp.StatusCode/100 == 2 {
		var out struct {
			ID         string `json:"id"`
			Level      string `json:"level"`
			Limited    bool   `json:"limited"`
			Why        string `json:"why"`
			Suppressed bool   `json:"suppressed"`
			Hint       string `json:"hint"`
		}
		_ = json.Unmarshal(msg, &out)
		if left && out.Hint == "" {
			out.Hint = "The picture was left out: this xbind takes none, or none this large."
		}
		return NotifyResult(out), nil
	}
	text := errorText(msg)
	if resp.StatusCode == http.StatusTooManyRequests {
		return NotifyResult{}, fmt.Errorf("%w: %s", ErrNotifyRateLimited, text)
	}
	return NotifyResult{}, fmt.Errorf("notify: %s: %s", resp.Status, text)
}

func actionsWire(actions []NotificationAction) []map[string]any {
	out := make([]map[string]any, len(actions))
	for i, a := range actions {
		out[i] = a.wire()
	}
	return out
}

// notifyPost is POST /notify with body, and what it answered.
func notifyPost(ctx context.Context, body map[string]any) (*http.Response, []byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	resp, err := notifyCall(ctx, "http://xbin/api/xbin/notify", b)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp, msg, nil
}

func notifyCall(ctx context.Context, url string, b []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return Client().Do(req)
}

// errorText is an error answer's words.
func errorText(msg []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(msg, &e) == nil && e.Error != "" {
		return e.Error
	}
	return strings.TrimSpace(string(msg))
}

// What ResolveNotification says of a notification.
const (
	NotificationResolved = "resolved" // it is done: it goes from the person's web and phones
	NotificationRead     = "read"     // it was seen here, at the source: that ends a quiet one, and marks any other opened
)

// ErrNotificationsUnsupported is returned (wrapped) by ResolveNotification
// on an xbind without the notification inbox (before "inbox/1"): there is
// nothing to resolve there.
var ErrNotificationsUnsupported = errors.New("xbin: this xbind keeps no notification inbox")

// ResolveNotification tells xbind that this tile's notification with
// CollapseID ref is done (state NotificationResolved — a question answered,
// a run that stopped waiting: it goes from in front of the person) or was
// seen in the tile (NotificationRead — the person opened the conversation:
// a quiet one is read on every device, any other is marked opened and
// stands; an xbind before "inbox/2" reads either). user names the person; ""
// from the backend resolves it for everyone it was sent to. A frontend
// resolves its own person's only. On an older xbind the error wraps
// ErrNotificationsUnsupported.
//
//	_ = xbin.ResolveNotification(ctx, "", "needs:"+runID, xbin.NotificationResolved)
func ResolveNotification(ctx context.Context, user, ref, state string) error {
	body := map[string]string{"ref": ref}
	if user != "" {
		body["user"] = user
	}
	if state != "" {
		body["state"] = state
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := notifyCall(ctx, "http://xbin/api/xbin/notify/resolve", b)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch {
	case resp.StatusCode/100 == 2:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return fmt.Errorf("%w (%s)", ErrNotificationsUnsupported, resp.Status)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %s", ErrNotifyRateLimited, errorText(msg))
	}
	return fmt.Errorf("resolve notification: %s: %s", resp.Status, errorText(msg))
}
