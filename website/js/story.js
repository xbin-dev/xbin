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

// All times in this example are minutes past 23:00. No live dispatch or AI call.
const station = document.querySelector('.station');
const delay = document.getElementById('delay');
const hold = document.getElementById('hold');
const time = minute => '23:' + String(minute).padStart(2, '0');
let approved = false;
function timetable() {
  const minutes = delay.valueAsNumber;
  const arrival = 9 + minutes;
  const ready = arrival + 2;
  const scheduled = 12;
  const wait = ready - scheduled;
  const possible = wait > 0 && wait <= 5;
  const leaves = approved && possible ? ready : scheduled;
  const made = leaves >= ready;
  station.classList.toggle('made', made);
  document.getElementById('mins').textContent = minutes + ' min';
  document.getElementById('arrival').textContent = time(arrival);
  document.getElementById('ready').textContent = time(ready);
  document.getElementById('departure').textContent = time(leaves);
  station.querySelector('.rail b').textContent = time(arrival);
  station.querySelector('.bus b').textContent = time(leaves);
  const status = document.getElementById('outcome');
  if (approved) {
    status.textContent = 'Connection made. The bus leaves at ' + time(leaves) + '.';
  } else if (made) {
    status.textContent = 'Passengers make the bus on schedule.';
  } else if (!possible) {
    status.textContent = 'Riders need ' + wait + ' minutes. The limit is 5.';
  } else {
    status.textContent = 'Passengers miss the bus by ' + wait + (wait === 1 ? ' minute.' : ' minutes.');
  }
  hold.textContent = possible && !approved ? 'Hold bus ' + wait + ' min' : 'Reset example';
  hold.dataset.action = possible && !approved ? 'hold' : 'reset';
}
delay.disabled = false;
hold.hidden = false;
delay.addEventListener('input', () => {
  approved = false;
  timetable();
});
hold.addEventListener('click', () => {
  approved = hold.dataset.action === 'hold';
  if (!approved) delay.value = delay.defaultValue;
  timetable();
});
timetable();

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
  'Build a dispatch board with sample train and bus times. Allow two minutes to transfer. Flag missed connections and let a dispatcher approve a hold of up to five minutes.',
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
