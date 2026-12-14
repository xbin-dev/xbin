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

// Each job runs once, as soon as its test passes while the page scrolls or resizes.
function once(test, run) {
  const check = () => {
    if (!test()) return;
    removeEventListener('scroll', check);
    removeEventListener('resize', check);
    run();
  };
  addEventListener('scroll', check, { passive: true });
  addEventListener('resize', check);
  check();
}
const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches;
const high = () => document.documentElement.clientHeight;

// The demonstration replays one request in three steps: CSS draws each state (the window's
// classes s1…s3), this only moves between them. No workspace, CRM or model is called.
const demo = document.querySelector('.window');
const rail = document.querySelector('.rail');
const steps = [...rail.querySelectorAll('ol button')];
const replay = document.getElementById('replay');
const [typed, rest] = demo.querySelectorAll('.ask span');
const ask = typed.textContent;
let timers = [];
let reached = 3;
// A still: everything up to step n. Step 2 is the plan, then the click on Apply.
function still(n, clicked = n > 1) {
  reached = n;
  for (let i = 1; i <= 3; i++) demo.classList.toggle('s' + i, i <= n);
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
// steps are long enough to see what each one made; the cursor takes its time.
function play() {
  stop();
  replay.textContent = 'Stop';
  still(0);
  const at = (ms, run) => timers.push(setTimeout(run, ms));
  at(1200, () => still(1));
  for (let i = 0; i <= ask.length; i++) {
    at(1200 + i * 48, () => {
      typed.textContent = ask.slice(0, i);
      rest.textContent = ask.slice(i);
    });
  }
  const asked = 1200 + ask.length * 48;
  at(asked + 1800, () => still(2, false));
  at(asked + 5200, () => still(2));
  at(asked + 7400, () => still(3));
  at(asked + 12200, stop);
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
still(3);
// It plays once, when the window's middle comes up to the middle of the screen (at once
// if the page opens past that point). Until then it waits empty, with Play. A visitor
// who plays it or picks a step first keeps control. Under reduced motion it stands at
// its end until the visitor asks.
if (!reduce) {
  still(0);
  stop();
  once(() => {
    const box = demo.getBoundingClientRect();
    return timers.length || reached || box.top + box.height / 2 <= high() / 2;
  }, () => timers.length || reached || play());
}

// The three figures run down to their values from round numbers (data-from), staggered,
// once, as most of their row comes on screen. A screen reader is given the final text
// throughout; the moving digits are hidden from it, and so is the unit until they land.
// Without a script, or under reduced motion, they stand at their values.
const figs = [...document.querySelectorAll('.facts strong[data-from]')];
if (!reduce) {
  const rolls = figs.map(fig => {
    const end = fig.firstChild;
    const said = document.createElement('span');
    const roll = document.createElement('span');
    said.className = 'sr';
    said.textContent = fig.textContent;
    roll.className = 'roll';
    roll.setAttribute('aria-hidden', 'true');
    roll.textContent = fig.dataset.from;
    end.replaceWith(said, roll);
    return { end, said, roll, from: +fig.dataset.from, to: parseInt(end.data.replace(/\D/g, ''), 10) };
  });
  const row = figs.map(fig => fig.parentNode);
  once(() => {
    const top = Math.min(...row.map(p => p.getBoundingClientRect().top));
    const bottom = Math.max(...row.map(p => p.getBoundingClientRect().bottom));
    return Math.min(bottom, high()) - Math.max(top, 0) >= .6 * Math.min(bottom - top, high());
  }, () => rolls.forEach((r, i) => {
    // the box keeps the start's width, so nothing beside it moves while digits drop
    r.roll.style.minWidth = r.roll.getBoundingClientRect().width / parseFloat(getComputedStyle(r.roll).fontSize) + 'em';
    const start = performance.now() + i * 150;
    const tick = now => {
      const t = Math.min(1, Math.max(0, (now - start) / 1500));
      r.roll.textContent = Math.round(r.from + (r.to - r.from) * (1 - (1 - t) ** 3));
      if (t < 1) return requestAnimationFrame(tick);
      r.said.replaceWith(r.end);
      r.roll.remove();
    };
    requestAnimationFrame(tick);
  }));
}

// Load just the selected product capture. Native disclosure controls also work offline.
const inspect = document.querySelector('.inspect');
const shot = inspect.querySelector('img');
const modal = document.querySelector('dialog');
for (const item of document.querySelectorAll('.steps details')) {
  item.addEventListener('toggle', () => {
    if (!item.open) return;
    const prefix = '/img/shots/S-' + item.dataset.shot + '-light-';
    shot.alt = item.dataset.alt;
    shot.srcset = prefix + '800.webp 800w, ' + prefix + '1600.webp 1600w';
    shot.src = prefix + '800.webp';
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
