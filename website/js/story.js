// The chart uses the exact same values as the offline SVG generator.
const quarter = document.getElementById('quarter');
const plot = quarter.parentElement;
const counts = quarter.dataset.counts.split(',').map(Number);
const maximum = Number(quarter.dataset.ceiling);
const label = plot.querySelector('label');
function readQuarter() {
  const i = quarter.valueAsNumber;
  const x = i / (counts.length - 1);
  const title = Math.floor(2020 + i / 4) + ' Q' + (i % 4 + 1);
  plot.style.setProperty('--at', x * 100 + '%');
  plot.style.setProperty('--top', (1 - counts[i] / maximum) * 100 + '%');
  label.classList.toggle('flip', x < .52);
  const growth = i < 4 ? null : Math.round(100 * (counts[i] / counts[i - 4] - 1));
  document.querySelector('.plot-title span').textContent = growth === null ? 'First year of data' :
    (growth > 0 ? '+' : '') + growth + '% year over year';
  label.querySelector('span').textContent = title;
  label.querySelector('strong').textContent = (counts[i] / 1e6).toFixed(1) + 'M';
  quarter.setAttribute('aria-valuetext', title + ', ' + counts[i].toLocaleString('en') + ' public pushes');
}
if ('IntersectionObserver' in window && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
  const reveal = new IntersectionObserver(([entry]) => {
    if (!entry.isIntersecting) return;
    entry.target.classList.add('draw');
    reveal.disconnect();
  }, { threshold: .35 });
  reveal.observe(document.querySelector('.chart'));
}
quarter.hidden = false;
readQuarter();
quarter.addEventListener('input', readQuarter);
quarter.addEventListener('pointermove', event => {
  if (event.pointerType !== 'mouse' || event.buttons) return;
  const index = Math.round(event.offsetX / quarter.clientWidth * (counts.length - 1));
  if (index !== quarter.valueAsNumber) {
    quarter.value = index;
    readQuarter();
  }
});
// A mouse reads the curve in passing. The plot returns to the quarter it opens on.
quarter.addEventListener('pointerleave', event => {
  if (event.pointerType !== 'mouse' || quarter.value === quarter.defaultValue) return;
  quarter.value = quarter.defaultValue;
  readQuarter();
});

// The example reads its numbers from the bars' own markup. No CRM or model is called.
const columns = [...document.querySelectorAll('.bars li')];
const owners = [...document.querySelectorAll('.legend li')].map(owner => owner.textContent);
const weeks = columns.map(column => ({
  name: column.textContent.trim(),
  counts: [...column.querySelectorAll('i')].map(part => Number(part.style.getPropertyValue('--n')))
}));
const sum = counts => counts.reduce((a, b) => a + b);
const week = document.getElementById('week');
const send = document.getElementById('send');
const post = document.querySelector('.post');
let sent = false;
function review() {
  const i = week.valueAsNumber;
  const { name, counts } = weeks[i];
  const total = sum(counts);
  const change = i ? Math.round(100 * (total / sum(weeks[i - 1].counts) - 1)) : null;
  const ranked = counts.map((count, owner) => [count, owners[owner]]).sort((a, b) => b[0] - a[0]);
  columns.forEach((column, n) => column.classList.toggle('on', n === i));
  columns[i].dataset.t = total;
  document.getElementById('weekno').textContent = name;
  document.getElementById('total').textContent = total;
  document.getElementById('change').textContent = change === null ? 'n/a' : (change > 0 ? '+' : '') + change + '%';
  document.getElementById('leader').textContent = ranked[0][1] + ' ' + ranked[0][0];
  const trend = change === null ? '' : change ? (change > 0 ? ', up ' : ', down ') + Math.abs(change) + '% on week ' + weeks[i - 1].name :
    ', level with week ' + weeks[i - 1].name;
  document.getElementById('post').textContent = 'Week ' + name + ': ' + total + ' new users' + trend + '. ' +
    ranked.map(([count, owner]) => owner + ' ' + count).join(', ') + '.';
  week.setAttribute('aria-valuetext', 'Week ' + name + ', ' + total + ' new users');
  post.classList.toggle('sent', sent);
  post.querySelector('em').textContent = sent ? 'Sent' : 'Monday 09:00';
  document.getElementById('outcome').textContent = sent ? 'Sent week ' + name + ' to #weekly-review.' :
    'Goes to #weekly-review on Monday at 09:00.';
  send.textContent = sent ? 'Reset example' : 'Send now';
}
week.disabled = false;
send.hidden = false;
week.addEventListener('input', () => {
  sent = false;
  review();
});
columns.forEach((column, i) => column.addEventListener('click', () => {
  week.value = i;
  sent = false;
  review();
}));
send.addEventListener('click', () => {
  sent = !sent;
  if (!sent) week.value = week.defaultValue;
  review();
});
review();

// Load just the selected product capture. Native disclosure controls also work offline.
const inspect = document.querySelector('.inspect');
const shot = inspect.querySelector('img');
const caption = document.querySelector('.capture figcaption span');
const titles = { 2: 'Workspace', 5: 'Permission change', 12: 'App folder', 9: 'Admin view' };
const modal = document.querySelector('dialog');
for (const item of document.querySelectorAll('.steps details')) {
  item.addEventListener('toggle', () => {
    if (!item.open) return;
    const prefix = '/img/shots/S-' + item.dataset.shot + '-light-';
    shot.alt = item.dataset.alt;
    shot.srcset = prefix + '800.webp 800w, ' + prefix + '1600.webp 1600w';
    shot.src = prefix + '800.webp';
    caption.textContent = titles[item.dataset.shot];
  });
}
inspect.disabled = false;
inspect.addEventListener('click', () => {
  const large = shot.cloneNode();
  large.loading = 'eager';
  large.sizes = '1600px';
  modal.querySelector('div').replaceChildren(large);
  modal.showModal();
});
modal.addEventListener('click', event => {
  if (event.target === modal) modal.close();
});

// Give visitors an editable starting point. The trial receives no data from this page.
const ideas = [
  'Build a tile with twelve weeks of sample sign-ups from a mock CRM. Chart new users per week by account owner. Add a Send now button that posts the week’s summary to a mock chat channel.',
  'Build a shift handover app with ten sample orders. Show which orders are at risk, who owns each one and what the next shift needs to do. Keep a history of changes.',
  'Build an access review for five sample apps. Group permissions by owner, flag grants that expire this week and give each reviewer a list of decisions to make.',
  'Build a dashboard for my home lab using mock service checks. Show uptime, group outages by machine and keep a log of fixes. Include a way to simulate a failure.'
];
const briefs = document.querySelector('.briefs');
const picks = [...briefs.querySelectorAll('.picks button')];
const copy = briefs.querySelector('.copy');
function pick(index) {
  picks.forEach((button, i) => button.setAttribute('aria-pressed', i === index));
  document.getElementById('prompt').textContent = ideas[index];
  copy.dataset.copy = ideas[index];
  copy.textContent = 'Copy prompt';
}
picks.forEach((button, i) => button.addEventListener('click', () => pick(i)));
pick(0);
briefs.hidden = false;
