import { vertex, fragment } from './glass.js';

const gallery = document.querySelector('.gallery');
const stage = gallery.querySelector('.stage');
const poster = stage.querySelector('img');
const choices = [...gallery.querySelectorAll('[data-scene]')];
const play = gallery.querySelector('.play');
const expand = gallery.querySelector('.expand');
const reduced = matchMedia('(prefers-reduced-motion: reduce)');
const captions = [
  poster.alt,
  'Suspended glass discs turn in the sunlight, overlapping in amber, green, pink and blue.',
  'Square glass plates twist above one another, splitting sunlight into overlapping rectangles.'
];
const cycle = 14;
const tau = 2 * Math.PI;
let index = 0;
const saveData = navigator.connection?.saveData || matchMedia('(prefers-reduced-data: reduce)').matches;
let running = !reduced.matches && !saveData;
let visible = false;
let enlarged = false;
let phase = 0;
let drag = null;
let frame = 0;
let last = 0;
let targetX = 0, targetY = 0, x = 0, y = 0;
let render;
let video;
let movieRequest;
let slowFrames = 0;

function renderer() {
  // A touch-only display has no hover input. Use the same scrub-capable
  // loop as the software renderer and avoid compiling a costly fragment shader.
  if (matchMedia('(hover: none) and (pointer: coarse)').matches) return null;
  const canvas = document.createElement('canvas');
  // The scene is inside one triangle. Its edges are sampled in glass.js.
  const gl = canvas.getContext('webgl2', {
    antialias: false, depth: false, alpha: false, powerPreference: 'low-power',
    failIfMajorPerformanceCaveat: true
  });
  if (!gl) return null;
  const program = gl.createProgram();
  function attach(type, code) {
    const shader = gl.createShader(type);
    gl.shaderSource(shader, code);
    gl.compileShader(shader);
    gl.attachShader(program, shader);
    gl.deleteShader(shader);
  }
  attach(gl.VERTEX_SHADER, vertex);
  attach(gl.FRAGMENT_SHADER, fragment);
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    console.warn('Gallery shader unavailable', gl.getProgramInfoLog(program));
    return null;
  }
  gl.useProgram(program);
  const uniform = key => gl.getUniformLocation(program, key);
  const size = uniform('size'), pointer = uniform('pointer');
  const time = uniform('time'), scene = uniform('scene');

  // A fixed noise field keeps the grain still when the animation stops.
  const pixels = new Uint8Array(512 * 512);
  let seed = 7;
  for (let i = 0; i < pixels.length; i++) {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
    pixels[i] = seed >>> 24;
  }
  gl.bindTexture(gl.TEXTURE_2D, gl.createTexture());
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.R8, 512, 512, 0, gl.RED, gl.UNSIGNED_BYTE, pixels);
  gl.generateMipmap(gl.TEXTURE_2D);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  stage.append(canvas);
  canvas.addEventListener('webglcontextlost', () => {
    canvas.remove();
    render = null;
    sync();
  });
  return () => {
    const w = stage.clientWidth, h = stage.clientHeight;
    if (!w || !h) return;
    // At 1x display density use a full 2x grid when the pixel budget allows.
    const budget = running ? 2073600 : 4096000;
    const scale = Math.min(Math.max(2, window.devicePixelRatio), Math.sqrt(budget / (w*h)));
    const width = Math.round(w * scale), height = Math.round(h * scale);
    if (canvas.width !== width || canvas.height !== height) {
      canvas.width = width;
      canvas.height = height;
      gl.viewport(0, 0, width, height);
      gl.uniform2f(size, width, height);
    }
    gl.uniform1i(scene, index);
    gl.uniform1f(time, phase);
    gl.uniform2f(pointer, x, y);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  };
}

function animate(now) {
  frame = 0;
  if (!render || !visible || document.hidden) return;
  if (last && now - last < 1000 / 32) {
    frame = requestAnimationFrame(animate);
    return;
  }
  const dt = last ? Math.min((now - last) * .001, .1) : 0;
  // Measure delivered frames, not a device fingerprint. A persistent
  // slowdown falls back to the matching clip at the active loop position.
  slowFrames = dt > .075 && !drag ? slowFrames + 1 : 0;
  if (slowFrames >= 10) {
    render = null;
    stage.querySelector('canvas')?.remove();
    sync();
    return;
  }
  if (!drag) phase = (phase + dt * tau / cycle) % tau;
  x += (targetX - x) * .115;
  y += (targetY - y) * .115;
  render();
  last = now;
  if (running) frame = requestAnimationFrame(animate);
}

function label(button, text, d) {
  button.title = text;
  button.setAttribute('aria-label', text);
  button.querySelector('path').setAttribute('d', d);
}

function displayState() {
  if (running) label(play, 'Pause motion', 'M8 4v16m8-16v16');
  else label(play, 'Play motion', 'M7 5l11 7-11 7z');
  const scrubbable = !!render || canSeek();
  stage.classList.toggle('live', scrubbable);
  stage.title = scrubbable ? 'Drag horizontally to scrub' : '';
}

function canSeek() {
  return !!video && video.seekable.length > 0 && video.seekable.end(0) > 0;
}

function releaseMovie() {
  if (!video) return;
  movieRequest.abort();
  video.pause();
  video.remove();
  if (video.src.startsWith('blob:')) URL.revokeObjectURL(video.src);
  video.removeAttribute('src');
  video.load();
  video = null;
}

// On software-only browsers, play just the selected scene's pre-rendered
// loop. Keep the matching still until a frame is available.
function movie() {
  const clip = document.createElement('video');
  clip.muted = clip.loop = clip.playsInline = true;
  clip.setAttribute('aria-hidden', 'true');
  clip.hidden = true;
  const path = '/img/' + choices[index].dataset.scene + '.mp4';
  // Static hosts may serve a complete file without byte ranges. Loading
  // the small clip as a Blob gives the decoder a seekable local source.
  movieRequest = new AbortController();
  fetch(path, { signal: movieRequest.signal })
    .then(response => {
      if (!response.ok) throw new Error('Loop unavailable');
      return response.blob();
    })
    .then(blob => {
      if (clip !== video) return;
      clip.src = URL.createObjectURL(blob);
      sync();
    })
    .catch(() => {
      if (clip !== video) return;
      clip.src = path;
      sync();
    });
  clip.addEventListener('loadeddata', () => {
    clip.hidden = false;
    if (phase && canSeek()) clip.currentTime = phase / tau * cycle;
    displayState();
  }, { once: true });
  clip.addEventListener('error', () => {
    if (clip !== video) return;
    if (clip.src.startsWith('blob:')) {
      URL.revokeObjectURL(clip.src);
      clip.src = path;
      sync();
      return;
    }
    releaseMovie();
    running = false;
    play.hidden = true;
    displayState();
  });
  stage.append(clip);
  return clip;
}

function sync() {
  cancelAnimationFrame(frame);
  last = 0;
  const active = visible && !document.hidden;
  if (active && running && render === undefined) {
    try {
      render = renderer();
    } catch (error) {
      // The decoder still works if the browser runs out of GPU resources.
      console.warn('Using the pre-rendered glass loop', error);
      render = null;
    }
  }
  if (render && active) {
    render();
    if (running) frame = requestAnimationFrame(animate);
  } else if (active && running) {
    if (!video) video = movie();
    if (!drag && video.hasAttribute('src')) {
      const current = video;
      current.play().catch(error => {
        if (error.name === 'AbortError' || current !== video) return;
        running = false;
        displayState();
      });
    }
  } else if (video) video.pause();
  displayState();
}

function select(i) {
  index = i;
  choices.forEach((choice, n) => choice.setAttribute('aria-pressed', n === i));
  poster.src = '/img/' + choices[i].dataset.scene + '.webp';
  poster.alt = captions[i];
  releaseMovie();
  play.hidden = false;
  phase = x = y = targetX = targetY = 0;
  sync();
}

function fromURL() {
  const key = new URL(location.href).searchParams.get('scene');
  select(Math.max(0, choices.findIndex(choice => choice.dataset.scene === key)));
}
choices.forEach((button, i) => button.addEventListener('click', () => {
  if (index === i) return;
  const url = new URL(location.href);
  url.searchParams.set('scene', button.dataset.scene);
  url.hash = '';
  history.replaceState(null, '', url);
  select(i);
}));
play.addEventListener('click', () => {
  running = !running;
  sync();
});
reduced.addEventListener('change', () => {
  running = !reduced.matches && !saveData;
  targetX = targetY = 0;
  sync();
});

function enlarge(on) {
  enlarged = on;
  gallery.classList.toggle('expanded', on);
  for (const element of document.querySelectorAll('body > :not(main,script), main > :not(.hero), .hero-copy')) {
    element.inert = on;
  }
  if (on) label(expand, 'Close scene', 'M5 5l14 14M5 19 19 5');
  else label(expand, 'Expand scene', 'M3 9V3h6m6 0h6v6M3 15v6h6m6 0h6v-6');
  expand.focus({ preventScroll: true });
  sync();
}
expand.title = expand.getAttribute('aria-label');
expand.addEventListener('click', () => enlarge(!enlarged));
document.addEventListener('keydown', event => {
  if (enlarged && event.key === 'Escape') enlarge(false);
});

stage.addEventListener('pointerdown', event => {
  if (event.button !== 0 || !event.isPrimary || (!render && !canSeek())) return;
  stage.setPointerCapture(event.pointerId);
  if (video) {
    video.pause();
    phase = video.currentTime * tau / cycle;
  }
  drag = { start: event.clientX, phase };
});
stage.addEventListener('pointermove', event => {
  if (drag && event.isPrimary) {
    phase = ((drag.phase + (event.clientX - drag.start) * tau / stage.clientWidth) % tau + tau) % tau;
    if (video) video.currentTime = phase * cycle / tau;
    if (render && !running) render();
  } else if (running && event.pointerType !== 'touch' && !reduced.matches) {
    const box = stage.getBoundingClientRect();
    targetX = (event.clientX - box.left) * 2 / box.width - 1;
    targetY = 1 - (event.clientY - box.top) * 2 / box.height;
  }
});
stage.addEventListener('lostpointercapture', () => {
  drag = null;
  sync();
});
stage.addEventListener('pointerleave', () => { targetX = targetY = 0; });
document.addEventListener('visibilitychange', sync);
new ResizeObserver(sync).observe(stage);
new IntersectionObserver(([entry]) => {
  visible = entry.isIntersecting;
  sync();
}).observe(gallery);
window.addEventListener('popstate', () => {
  const key = new URL(location.href).searchParams.get('scene') || 'cascade';
  if (key !== choices[index].dataset.scene) fromURL();
});
fromURL();
