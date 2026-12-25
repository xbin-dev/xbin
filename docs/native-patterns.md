# Native patterns: lists, letters, files, undo

How to build the things a phone app is made of with [native.md](/docs/native.md)'s
vocabulary: an inbox's rows, a screen to write on, files, undo, a chat between
people. Every prop and event is in native.md's tables; here is how they go
together. Most of it is **soft** (an app before it draws the rest); where a
branch is needed, the section says which `supports()`.

## Rows and lists

<!-- L -->

## Fields and writing

<!-- F -->

## Screens, menus and pickers

<!-- S -->

## What the app does when you ask

<!-- C -->

## Files, sound and places

<!-- M -->

## Text, letters and suggested edits

<!-- T -->

## A chat between people

<!-- H -->

## Notifications with buttons

A notification can be answered where it stands: from the lock screen, in the
app's inbox and in the web's. The buttons go with the notification, from your
backend; the view has no part in it, and needn't be open.

```go
xbin.NotifyUserWith(ctx, xbin.UserNotification{User: owner, Title: m.From + ": " + m.Subject, Body: m.Preview,
	Link: "#m=" + m.ID, CollapseID: "m-" + m.ID, Group: "inbox", Actions: []xbin.NotificationAction{
		{ID: "archive", Label: "Archive", Icon: "archive", Path: "/messages/" + m.ID + "/archive"},
		{ID: "reply", Label: "Reply…", Icon: "reply", Path: "/messages/" + m.ID + "/reply",
			Input: &xbin.NotificationInput{Placeholder: "Your reply", Button: "Send"}},
		{ID: "snooze", Label: "Tomorrow", Icon: "clock", Path: "/messages/" + m.ID + "/snooze", Body: map[string]string{"until": "tomorrow"}},
	}})
```

The same three as a row's own actions, over the same routes: write the handler
once.

- A press is a request to your own API as the person who pressed it, as a tap
  in your view is; a reply's words are the body's `text`. Answer when the work
  is done: the phone waits up to 20 s, and says so when you answered an error.
- A 2xx takes the notification back on every device. Don't notify about what
  the person just did there.
- Put the likeliest first: a banner shows few until it is held.
  `Destructive` and a reply ask for the phone to be unlocked.
- An act that needs a choice or a look (a date to pick, a person to forward to)
  is an action with `Open`: "#m=42&forward".
- Resolve the notification yourself (`xbin.ResolveNotification`) when the same
  thing is done in your view.

An older app shows the notification without the buttons, and so does a push
whose text left no room for them: every button must be in your view too. The
wire and the limits: [protocol/notifications.md](/docs/protocol/notifications.md)
§Buttons; the fields: [sdk.md](/docs/sdk.md) §Notifying a person.
