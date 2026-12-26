package main

import "time"

// A newsletter as they are written: a table 600 px wide, colours of its own,
// a picture from the web.
const newsletter = `<table width="600" cellpadding="0" cellspacing="0" style="background:#fff;color:#1c1c1c;font:16px/24px Georgia,serif">
<tr><td style="padding:28px 32px;background:#123a5a;color:#fff;font-size:26px">Harbour Works, winter letter</td></tr>
<tr><td style="padding:24px 32px"><p>Dear friends,</p>
<p>The new slipway opened on the third of December, two weeks early. Forty boats have been lifted since.</p>
<img src="https://pictures.example/slipway.jpg" width="536" height="280" alt="The slipway at dawn">
<table width="536" cellpadding="8" style="border-collapse:collapse"><tr style="background:#eef3f7"><th align="left">Berth</th><th align="left">Boat</th><th align="right">Lift</th></tr>
<tr><td>4</td><td>Marigold</td><td align="right">9.2 t</td></tr><tr><td>7</td><td>Second Wind</td><td align="right">11.8 t</td></tr></table>
<p><a href="https://harbourworks.example/winter">Read the whole letter</a></p></td></tr></table>`

// demoLetters is the made-up mailbox, its times counted back from now.
func demoLetters() []*letter {
	ago := func(d time.Duration) int64 { return time.Now().Add(-d).UnixMilli() }
	day := 24 * time.Hour
	ada, elena := person{"Ada Okafor", "ada@harbourworks.example"}, person{"Elena Marsh", "elena.marsh@accounts.example"}
	chiara, dmitri := person{"Chiara Conti", "chiara@conti-studio.example"}, person{"Dmitri Volkov", "dmitri@northlight.example"}
	to := []person{me}
	return []*letter{
		{ID: "m1", Box: "inbox", From: ada, To: append(to, chiara), At: ago(12 * time.Minute), Unread: true, Subject: "Slipway drawings, last changes",
			Text: "Hi Nora,\n\nThe surveyor was here this morning. Two things changed: the north rail moves 40 cm inland, and the winch house gets a second door.\n\nCould you send the final drawings by Friday? If it is easier to talk, I am on +44 20 7946 0958 all day.\n\nAda"},
		{ID: "m2", Box: "inbox", From: elena, To: to, At: ago(47 * time.Minute), Unread: true, Subject: "Invoice 2041 is due on Monday",
			Text: "Hello Nora,\n\nA friendly reminder: invoice 2041 over EUR 3,480.00 is due on Monday.\n\nElena Marsh"},
		{ID: "m3", Box: "inbox", From: person{"Harbour Works", "news@harbourworks.example"}, To: to, At: ago(3 * time.Hour), Subject: "Harbour Works, winter letter", HTML: newsletter,
			Text: "Dear friends, the new slipway opened on the third of December, two weeks early. Forty boats have been lifted since."},
		{ID: "m4", Box: "inbox", From: chiara, To: to, At: ago(26 * time.Hour), Subject: "Trieste in January?",
			Text: "We could take the night train on the 14th.\nI found rooms near the old port, and Dmitri would join for the weekend."},
		{ID: "m5", Box: "inbox", From: dmitri, To: to, At: ago(3 * day), Subject: "Re: Lamp samples", Text: "They are on the way, tracking to follow."},
		{ID: "m6", Box: "archive", From: ada, To: to, At: ago(9 * day), Subject: "Re: Parking on the quay", Text: "Agreed. Let us use the east gate until spring."},
	}
}
