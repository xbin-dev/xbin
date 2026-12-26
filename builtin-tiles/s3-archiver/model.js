// model.js — what the S3 archiver's native view and card say, as pure
// functions of GET /overview, /config and /archive/{key}/versions (API.md):
// no DOM, no calls. hack/tile-views.test.mjs pins them.
const MIN = 60000, HOUR = 3600, DAY = 86400;

export function size(n) {
  const v = Number(n) || 0;
  if (v < 1024) return `${v} B`;
  let x = v, i = -1;
  while (x >= 1024 && i < 4) { x /= 1024; i++; }
  return `${x < 10 ? x.toFixed(1).replace(/\.0$/, '') : Math.round(x)} ${['KB', 'MB', 'GB', 'TB', 'PB'][i]}`;
}
const n = (x, one, many) => `${x} ${x === 1 ? one : many}`;

// often(seconds): how far apart the versions are, in words ('' when it can't
// be said yet). It is what was seen, not a schedule: hence "about".
export function often(s) {
  if (!s) return '';
  const near = (x) => s > x * 0.8 && s < x * 1.25;
  if (near(HOUR)) return 'About every hour';
  if (near(DAY)) return 'About every day';
  if (near(7 * DAY)) return 'About every week';
  if (near(30.4 * DAY)) return 'About every month';
  if (s < HOUR) return `About every ${n(Math.max(1, Math.round(s / 60)), 'minute', 'minutes')}`;
  if (s < DAY) return `About every ${n(Math.round(s / HOUR), 'hour', 'hours')}`;
  return `About every ${n(Math.round(s / DAY), 'day', 'days')}`;
}

// late(tile, now): its next backup is well past when it would have come, by
// how they came so far.
export const late = (k, now = Date.now()) => !!k.every && now - k.last > Math.max(k.every * 2500, 90 * MIN);

export const name = (k) => (k.tile ? (k.cut ? `${k.tile}…` : k.tile) : 'Unknown tile');
export const id = (k) => k.key || `rest:${k.last}:${k.bytes}`;
export function about(k) {
  return [k.versions ? n(k.versions, 'version', 'versions') : n(k.data || 0, 'part', 'parts'), size(k.bytes)].join(', ');
}

// why(error): what stopped a backup, in a few words; the error itself stands
// where there is room for it.
export function why(e) {
  const s = String(e || '');
  if (/not configured/.test(s)) return 'Not set up yet';
  if (/marker/.test(s)) return 'Its key couldn\'t be noted, so it wasn\'t kept';
  if (/SignatureDoesNotMatch|InvalidAccessKeyId/.test(s)) return 'The bucket refuses the key';
  if (/\b403\b|AccessDenied/.test(s)) return 'The key may not write here';
  if (/NoSuchBucket|\b404\b/.test(s)) return 'No such bucket';
  if (/QuotaExceeded|InsufficientStorage|\b507\b/i.test(s)) return 'The bucket is full';
  if (/no such host|lookup /.test(s)) return 'No such address';
  if (/dial |refused|unreachable|timeout|no route/i.test(s)) return 'Can\'t be reached';
  if (/\b5\d\d\b/.test(s)) return 'The storage had an error';
  return 'It failed';
}
// offline(error): its own network isn't connected: the one thing to put right
// outside this tile.
export const offline = (e) => /dial |unreachable|no route|no such host/i.test(String(e || ''));

export const matches = (k, q) => !q.trim() || name(k).toLowerCase().includes(q.trim().toLowerCase());

// versions(list): a tile's versions: [{id, at, size, delta}]; delta says how one grew or shrank where that is a
// tenth or more.
export function versions(list) {
  return (list || []).map((v, i) => {
    const before = list[i + 1], d = before ? v.size - before.size : 0;
    return { id: v.version, at: Date.parse(v.time), size: size(v.size), delta: before && Math.abs(d) >= Math.max(1024, before.size / 10) ? `${d > 0 ? '+' : '−'}${size(Math.abs(d))}` : '' };
  });
}

// newest(o): when anything was stored last (unix ms), 0 for never.
export const newest = (o) => Math.max(0, ...(o?.tiles || []).map((k) => k.last));

export const FIELDS = ['endpoint', 'region', 'bucket', 'prefix'];
export const PROVIDERS = [
  { value: 'https://s3.us-east-1.amazonaws.com', label: 'Amazon S3' }, { value: 'https://<account>.r2.cloudflarestorage.com', label: 'Cloudflare R2' },
  { value: 'https://s3.us-west-004.backblazeb2.com', label: 'Backblaze B2' }, { value: 'https://minio:9000', label: 'MinIO' }];
export function problem(c) {
  if (c.endpoint.trim() && !/^https?:\/\/[^/\s<>]+/.test(c.endpoint.trim())) return { endpoint: /[<>]/.test(c.endpoint) ? 'Put your account in it' : 'An address starts with https://' };
  if (c.bucket.trim() && !/^[a-z0-9][a-z0-9._-]{1,62}$/.test(c.bucket.trim())) return { bucket: 'Small letters, digits, . and -' };
  return {};
}
