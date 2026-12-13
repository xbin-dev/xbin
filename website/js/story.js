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

// The demonstration is a staged replay in five steps: CSS draws each state (the window's
// classes s1…s5), this only moves between them. No workspace, CRM or model is called.
const demo = document.querySelector('.window');
const rail = document.querySelector('.rail');
const steps = [...rail.querySelectorAll('ol button')];
const replay = document.getElementById('replay');
const [typed, rest] = demo.querySelectorAll('.ask span');
const ask = typed.textContent;
let timers = [];
let reached = 5;
// A still: everything up to step n. Step 2 is the plan, then the click on Apply.
function still(n, clicked = n > 1) {
  reached = n;
  for (let i = 1; i <= 5; i++) demo.classList.toggle('s' + i, i <= n);
  demo.classList.toggle('s2b', clicked);
  typed.textContent = n ? ask : '';
  rest.textContent = n ? '' : ask;
  steps.forEach((step, i) => {
    step.classList.toggle('on', i < n);
    if (i + 1 === n) step.setAttribute('aria-current', 'step');
    else step.removeAttribute('aria-current');
  });
}
function stop() {
  timers.forEach(clearTimeout);
  timers = [];
  replay.textContent = reached ? 'Replay' : 'Play';
}
// The person's part is short and typed at a person's speed. The pauses between
// steps are long enough to see what each one made.
function play() {
  stop();
  replay.textContent = 'Stop';
  still(0);
  const at = (ms, run) => timers.push(setTimeout(run, ms));
  at(600, () => still(1));
  for (let i = 0; i <= ask.length; i++) {
    at(600 + i * 24, () => {
      typed.textContent = ask.slice(0, i);
      rest.textContent = ask.slice(i);
    });
  }
  const asked = 600 + ask.length * 24;
  at(asked + 900, () => still(2, false));
  at(asked + 2600, () => still(2));
  at(asked + 3700, () => still(3));
  at(asked + 6100, () => still(4));
  at(asked + 8500, () => still(5));
  at(asked + 12800, stop);
}
steps.forEach((step, i) => {
  step.disabled = false;
  step.addEventListener('click', () => {
    stop();
    still(i + 1);
  });
});
replay.hidden = false;
replay.addEventListener('click', () => {
  if (!timers.length) return play();
  stop();
  still(reached);
});
rail.classList.add('active');
still(5);
// It plays once, and not before the whole of it is on screen: the window and its rail
// where both fit the viewport, the window where only it fits, and where not even it
// fits (a phone), once the window fills the screen from its top. Until then it waits
// empty, with Play. Under reduced motion it stands at its end until the visitor asks.
function whole() {
  const box = demo.getBoundingClientRect();
  const high = document.documentElement.clientHeight;
  const both = rail.getBoundingClientRect().bottom - box.top;
  const span = both <= high ? both : box.height;
  return span <= high ? box.top >= -1 && box.top + span <= high + 1 : box.top <= 1 && box.bottom >= high - 1;
}
if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
  still(0);
  stop();
  const watch = () => {
    if (timers.length || reached) return unwatch();
    if (whole()) play();
  };
  const unwatch = () => {
    removeEventListener('scroll', watch);
    removeEventListener('resize', watch);
  };
  addEventListener('scroll', watch, { passive: true });
  addEventListener('resize', watch);
  watch();
}

// Load just the selected product capture. Native disclosure controls also work offline.
const inspect = document.querySelector('.inspect');
const shot = inspect.querySelector('img');
const caption = document.querySelector('.capture figcaption span');
const titles = { 13: 'One person’s screen', 14: 'The agent', 15: 'An app an agent built', 16: 'A nightly report' };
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

// Give visitors a starting point they would really use: their own CRM, orders, accounts
// and machines, with the agent told to ask for what it cannot know. The demo workspace
// receives no data from this page.
const ideas = [
  'Chart new users per week from our CRM, by account owner. Send the review to our team chat every Monday morning. Ask me which CRM and chat we use before you build.',
  'Build a shift handover app for our warehouse. Show which orders are at risk, who owns each one and what the next shift needs to do, and keep a history of changes. Ask me where our orders are kept before you build.',
  'Build an access review for our internal apps. Group permissions by owner, flag access that expires this week and give each reviewer a list of decisions to make. Ask me where our accounts are managed before you build.',
  'Build a dashboard for my home lab. Check my services every minute, show uptime, group outages by machine and keep a log of fixes. Ask me which machines and services to watch before you build.'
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
