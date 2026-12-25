// The mailbox: made-up letters, in memory. `ago` is minutes before now.
const H = 60, D = 24 * H;

export const ME = { name: 'Nora Lind', email: 'nora@fieldnotes.example' };

export const PEOPLE = [
  { name: 'Ada Okafor', email: 'ada@harbourworks.example' },
  { name: 'Bram de Wit', email: 'bram@harbourworks.example' },
  { name: 'Chiara Conti', email: 'chiara@conti-studio.example' },
  { name: 'Dmitri Volkov', email: 'dmitri@northlight.example' },
  { name: 'Elena Marsh', email: 'elena.marsh@accounts.example' },
];
export const person = (email) => PEOPLE.find((p) => p.email === email) ?? { name: email, email };

export const LABELS = { client: { text: 'Client', tone: 'accent' }, money: { text: 'Invoices', tone: 'ok' }, travel: { text: 'Travel', tone: 'warn' } };

// A newsletter as they are written: a table 640 px wide, inline styles, a picture from the web.
const NEWSLETTER = `<table width="640" cellpadding="0" cellspacing="0" style="background:#ffffff;color:#1c1c1c;font:15px/22px Georgia,serif">
<tr><td style="padding:24px 32px;background:#123a5a;color:#fff;font-size:26px">Harbour Works, winter letter</td></tr>
<tr><td style="padding:24px 32px"><p>Dear friends,</p><p>The new slipway opened on the third of December, two weeks early. Forty boats have been lifted since.</p>
<img src="https://pictures.example/slipway.jpg" width="576" height="300" alt="The slipway at dawn">
<table width="576" cellpadding="8" style="border-collapse:collapse"><tr style="background:#eef3f7"><th align="left">Berth</th><th align="left">Boat</th><th align="right">Lift</th></tr>
<tr><td>4</td><td>Marigold</td><td align="right">9.2 t</td></tr><tr><td>7</td><td>Second Wind</td><td align="right">11.8 t</td></tr></table>
<p><a href="https://harbourworks.example/winter">Read the whole letter</a> or <a href="mailto:ada@harbourworks.example?subject=Winter%20letter">write to us</a>.</p></td></tr></table>`;

export const LETTERS = [
  { id: 'm1', box: 'inbox', from: 'ada@harbourworks.example', to: [ME.email], cc: ['bram@harbourworks.example'], ago: 12, unread: true, labels: ['client'], thread: 3,
    subject: 'Slipway drawings, last changes',
    text: 'Hi Nora,\n\nThe surveyor was here this morning. Two things changed: the north rail moves 40 cm inland, and the winch house gets a second door.\n\nCould you send the final drawings by Friday? If it is easier to talk, I am on +44 20 7946 0958 all day, or look at https://harbourworks.example/slipway.\n\nAda',
    files: [{ id: 'f1', name: 'Slipway-plan-v7.pdf', mime: 'application/pdf', src: 'files/plan.pdf', size: 833 },
      { id: 'f2', name: 'North rail.png', mime: 'image/png', src: 'files/rail.png', size: 904, w: 320, h: 200 },
      { id: 'f3', name: 'Voice note.wav', mime: 'audio/wav', src: 'files/note.wav', size: 16044 }] },
  { id: 'm2', box: 'inbox', from: 'elena.marsh@accounts.example', to: [ME.email], ago: 47, unread: true, labels: ['money'],
    subject: 'Invoice 2041 is due on Monday',
    text: 'Hello Nora,\n\nA friendly reminder: invoice 2041 over EUR 3,480.00 is due on Monday. The details are attached.\n\nElena Marsh',
    files: [{ id: 'f4', name: 'invoice-2041.pdf', mime: 'application/pdf', src: 'files/plan.pdf', size: 833 }] },
  { id: 'm3', box: 'inbox', from: 'news@harbourworks.example', name: 'Harbour Works', to: [ME.email], ago: 3 * H, subject: 'Harbour Works, winter letter', html: NEWSLETTER,
    text: 'The new slipway opened on the third of December, two weeks early. Forty boats have been lifted since.' },
  { id: 'm4', box: 'inbox', from: 'chiara@conti-studio.example', to: [ME.email], ago: 26 * H, starred: true, thread: 5, labels: ['travel', 'client'],
    subject: 'Trieste in January?', text: 'We could take the night train on the 14th.\nI found rooms near the old port, and Dmitri would join for the weekend.',
    event: { title: 'Trieste', location: 'Trieste, Italy', days: 20, lat: 45.6495, lon: 13.7768 } },
  { id: 'm5', box: 'inbox', from: 'dmitri@northlight.example', to: [ME.email], ago: 3 * D, waiting: true, subject: 'Re: Lamp samples', text: 'They are on the way, tracking to follow.' },
  { id: 'm6', box: 'inbox', from: 'bram@harbourworks.example', to: [ME.email], ago: 9 * D, muted: true, thread: 14, subject: 'Re: Re: Parking on the quay', text: 'Agreed. Let us use the east gate until spring.' },
];
export const minutesAgo = (m, now = Date.now()) => now - m * 60000;

// What the agent would rather say (the `edits` primitive).
export const DRAFT = {
  before: 'Hi Ada,\n\nthanks for the drawings info. I will send you the final drawings until friday. I need to know if the second door is on the west side or the east side, because it changes the drainage.\n\nNora',
  after: 'Hi Ada,\n\nThanks for the update. I will send the final drawings by Friday. Is the second door on the west side or the east side? It changes the drainage.\n\nNora',
};
export const CHAT = [
  { id: 'c1', role: 'user', text: 'What does Ada need, and by when?', ago: 27 * H },
  { id: 'c2', role: 'assistant', text: 'The final slipway drawings, by Friday. Two things changed since version 7: the north rail and the winch house.', ago: 27 * H - 1 },
  { id: 'c3', role: 'user', text: 'Draft a reply, short.', ago: 9, status: 'read' },
  { id: 'c4', role: 'assistant', text: 'I shortened yours. Look at the changes below.', ago: 8, files: [{ name: 'Slipway-plan-v7.pdf', mime: 'application/pdf', src: 'files/plan.pdf' }] },
];
