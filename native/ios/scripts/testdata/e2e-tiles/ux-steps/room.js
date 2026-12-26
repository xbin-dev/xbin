// room.js — one conversation: turns answered long ago (c1: forty of them),
// one that streams from the backend as an agent works, its work folded to a
// line. The buttons of the composer's row start turns of different kinds.
import { html, repeat, nothing } from '/vendor/xb-native.js';

const mine = `/api/${xbin.self}`;
const rooms = new Map();
let paint = () => {};

const OLD = 'It is the log volume: nine days at this rate.\n\nTwo ways out:\n\n- keep a week of logs, not a month\n- move them to the big disk, which has room for a year';
const older = (i) => ({ id: `o${i}`, ask: `Question ${i} about the disk`, answer: `Answer ${i}. ${OLD}`, done: true, took: `${i + 3} s`,
  steps: Array.from({ length: 6 }, (_, j) => ({ id: `o${i}-${j}`, icon: j % 2 ? 'terminal' : 'file', title: j % 2 ? `df -h /var/log/${j}` : `Read /etc/logrotate.d/service-${j}.conf`, took: `${j + 2} lines`, state: 'ok', out: `output ${j}` })) });

export function openRoom(id, repaint) {
  paint = repaint;
  if (rooms.has(id)) return;
  const n = id === 'c1' ? 40 : id === 'c3' ? 1 : 2;
  rooms.set(id, { id, turns: Array.from({ length: n }, (_, i) => older(i + 1)), open: new Set(), draft: '', since: 0, away: false, heard: 'nothing yet', n: 0 });
}

const say = (r, w) => { r.heard = `${++r.n}: ${w}`; paint(); };

async function start(r, ask, query) {
  const turn = { id: `n${r.turns.length}`, ask, steps: [], answer: '', live: true, at: Date.now() };
  r.turns.push(turn);
  paint();
  const res = await xbin.fetch(`${mine}/run?${query}`);
  let event = '', rest = '';
  for (const reader = res.body.getReader(), dec = new TextDecoder(); ;) {
    const { value, done } = await reader.read();
    if (done) break;
    const lines = (rest + dec.decode(value, { stream: true })).split('\n');
    rest = lines.pop();
    for (const l of lines) {
      if (l.startsWith('event: ')) event = l.slice(7);
      else if (l.startsWith('data: ')) take(r, turn, event, JSON.parse(l.slice(6)));
    }
    paint();
  }
}

function take(r, turn, event, d) {
  if (event === 'start') turn.at = d.at;
  if (event === 'words') { turn.answer += d.text; turn.answering = true; }
  if (event === 'done') { turn.live = false; turn.done = true; turn.took = `${Math.round((d.at - turn.at) / 100) / 10} s`; r.heard = `${++r.n}: done`; }
  if (event === 'step') {
    const into = d.in ? (turn.steps.find((s) => s.id === d.in).steps ??= []) : turn.steps;
    const i = into.findIndex((s) => s.id === d.id);
    if (i < 0) { into.push(d); if (r.away) r.since += 1; } else into[i] = { ...into[i], ...d };
  }
}

const running = (list) => [...list].reverse().find((s) => s.state === 'running');
const nowOf = (t) => running(t.steps)?.title.replace(/^Read /, 'Reading ').replace(/^go test/, 'Running go test') ?? (t.answering ? 'Writing' : 'Starting');
const isOpen = (r, k) => r.open.has(k);
const fold = (r, k) => (e) => { if (e.open) r.open.add(k); else r.open.delete(k); paint(); };

const work = (r, t, steps, k, live) => html`
  <steps key=${k} title=${live ? nowOf({ ...t, steps }) : `Worked for ${t.took ?? 'a moment'}`} detail=${`${steps.length} step${steps.length === 1 ? '' : 's'}`} at=${live ? t.at : nothing}
    live=${live ? 'work' : nothing} tone=${!live && steps.some((s) => s.state === 'error') ? 'danger' : nothing} peek=${2} open=${isOpen(r, k)} @toggle=${fold(r, k)}>
    ${repeat(steps, (s) => s.id, (s) => html`
      <toolcard key=${s.id} style="line" icon=${s.icon} title=${s.title} detail=${s.took ?? nothing} state=${s.state} live=${s.steps && s.state === 'running' ? 'agent' : nothing}
        open=${isOpen(r, s.id)} @toggle=${fold(r, s.id)} @open=${s.steps ? () => say(r, `open ${s.id}`) : nothing}>
        ${s.out ? html`<code wrap>${s.out}</code>` : nothing}
        ${s.steps ? work(r, { ...t, took: '2 s' }, s.steps, `${s.id}/w`, s.state === 'running') : nothing}
      </toolcard>`)}
  </steps>`;

const answer = (r, t) => html`
  <message key=${`${t.id}/a`} role="assistant" markdown text=${t.answer} streaming=${!!t.live} meta=${t.done ? t.took : nothing}>
    ${t.done ? html`<actions menu="foot">
      <button label="Copy" icon="copy" copy=${t.answer}/>
      <button label="Share" icon="share" @tap=${() => say(r, `share ${t.id}`)}/>
      <button label="Quote" icon="quote" @tap=${() => say(r, `quote ${t.id}`)}/>
      <button label="Why this answer" icon="question" place="menu" @tap=${() => say(r, `why ${t.id}`)}/>
    </actions>` : nothing}
  </message>`;

export function conversation(id, { onDeeper }) {
  const r = rooms.get(id);
  if (!r) return html`<screen key=${`chats/${id}`} title=${id}/>`;
  const busy = r.turns.some((t) => t.live);
  return html`
    <screen key=${`chats/${id}`} title=${`Conversation ${id.slice(1)}`} subtitle=${r.heard}>
      <toolbar><button label="Details" icon="info" @tap=${onDeeper}/></toolbar>
      <transcript key=${`${id}/t`} follow @scrolled=${(e) => { r.away = !e.atBottom; if (e.atBottom) r.since = 0; paint(); }}
        latest=${r.away ? { count: r.since } : nothing} scrollTo=${r.jump ?? nothing} @latest=${() => { r.jump = `end#${++r.n}`; r.since = 0; say(r, 'latest'); }}>
        ${repeat(r.turns, (t) => t.id, (t) => html`
          <message key=${`${t.id}/q`} role="user" text=${t.ask}/>
          ${work(r, t, t.steps, `${t.id}/w`, t.live)}
          ${t.answer ? answer(r, t) : nothing}`)}
      </transcript>
      <composer placeholder="Message" value=${r.draft} busy=${busy} @input=${(e) => { r.draft = e.value; paint(); }} @send=${() => {}}>
        <button label="Twelve steps" @tap=${() => start(r, 'Take twelve steps', 'steps=12&ms=400&fail=3&sub=5')}/>
        <button label="Sixty steps" @tap=${() => start(r, 'Take sixty steps', 'steps=60&ms=60')}/>
        <button label="Slow steps" @tap=${() => start(r, 'Take your time', 'steps=24&ms=700')}/>
      </composer>
    </screen>`;
}
