// hack/agent-template-cadence.test.mjs — a cron line in words, as a form's
// picks and back, and when it runs next (builtin-templates/agent/model/
// cadence.js): tables, with other clocks and the two days a year when a clock
// jumps. The readings are robfig/cron's, which xbind's scheduler is
// (internal/broker/cron.go). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parse, check, words, zoneWords, sameClock, nextRun, pickOf, lineOf, switchUnit, UNITS } from '../builtin-templates/agent/model/cadence.js';

const WAW = 'Europe/Warsaw', NYC = 'America/New_York';
const at = (s) => Date.parse(s);
const NOW = at('2026-12-26T12:00:00Z');

const SAID = {
  // each minute, each few, each hour
  '* * * * *': 'Every minute', '@every 1m': 'Every minute', '*/15 * * * *': 'Every 15 min', '@every 15m': 'Every 15 min',
  '0,30 * * * *': 'Every 30 min', '@every 30s': 'Every 30 seconds', '@every 1h30m': 'Every 1 h 30 min', '@every 90m': 'Every 1 h 30 min',
  '0 * * * *': 'Every hour', '@hourly': 'Every hour', '@every 1h': 'Every hour', '15 * * * *': 'Every hour at :15',
  '5,35 * * * *': 'Every hour at :05 and :35', '0 */6 * * *': 'Every 6 hours', '30 */2 * * *': 'Every 2 hours at :30', '@every 24h': 'Every 24 hours',
  '0 */8 * * *': 'Every day at 00:00, 08:00 and 16:00',
  // a day
  '0 3 * * *': 'Every day at 03:00', '5 14 * * *': 'Every day at 14:05', '@daily': 'Every day at 00:00', '@midnight': 'Every day at 00:00',
  '0 9,18 * * *': 'Every day at 09:00 and 18:00', '0,30 9 * * *': 'Every day at 09:00 and 09:30', '*/15 9 * * *': 'Every 15 min from 09:00 to 09:45', '0 9-17 * * *': 'Every hour from 09:00 to 17:00',
  '30 9-17 * * *': 'Every hour from 09:30 to 17:30', '*/15 9-17 * * *': 'Every 15 min from 09:00 to 17:45', '0 3 ? * *': 'Every day at 03:00', '0 3 * * 0-6': 'Every day at 03:00',
  // days of the week
  '0 9 * * 1-5': 'Weekdays at 09:00', '0 9 * * MON-FRI': 'Weekdays at 09:00', '0 9 * * 1,2,3,4,5': 'Weekdays at 09:00', '0 10 * * 0,6': 'Weekends at 10:00',
  '0 9 * * 1': 'Every Monday at 09:00', '@weekly': 'Every Sunday at 00:00', '0 9 * * 1,3': 'Mondays and Wednesdays at 09:00', '0 9 * * 0,3': 'Wednesdays and Sundays at 09:00',
  '0 9 * * 1,3,5': 'Mon, Wed and Fri at 09:00', '0 9-17 * * 1-5': 'Weekdays, every hour from 09:00 to 17:00', '*/15 9-17 * * 1-5': 'Weekdays, every 15 min from 09:00 to 17:45',
  '*/10 * * * 6': 'Every Saturday, every 10 min',
  // a day of the month, a year
  '0 9 1 * *': 'On the 1st of each month at 09:00', '@monthly': 'On the 1st of each month at 00:00', '0 9 1,15 * *': 'On the 1st and 15th of each month at 09:00',
  '0 9 11,22,23 * *': 'On the 11th, 22nd and 23rd of each month at 09:00', '0 9 31 * *': 'On the 31st of each month that has it at 09:00',
  '0 9 1 1 *': 'Every year on 1 January at 09:00', '@yearly': 'Every year on 1 January at 00:00', '0 9 1 1,7 *': 'On the 1st of January and July at 09:00',
  '0 9 * 12 *': 'Every day in December at 09:00', '0 9 * jun-aug 1-5': 'Weekdays in Jun, Jul and Aug at 09:00', '0 8 1 1,4,7,10 *': 'On the 1st of Jan, Apr, Jul and Oct at 08:00',
  // both days given: either one
  '0 9 1 * 1': 'On the 1st of each month, and every Monday at 09:00', '0 9 1 * 1-5': 'On the 1st of each month, and on weekdays at 09:00',
  '0 9 1 * 0-6': 'Every day at 09:00', '0 9 1-31 * 1': 'Every day at 09:00',
};
const NOT_SAID = ['3-59/7 * * * *', '*/7 * * * *', '7/15 * * * *', '0 1-23/5 * * *', '0 9 */2 * *', '0 9 1-10 * *', '1,2,3,4 9 * * *', '*/20 9,14 * * *', '0 9 * 1-6 *'];
const WRONG = { '': 'Say when', 'every day': 'Five parts: minute, hour, day, month, weekday', '0 9 * *': 'Five parts: minute, hour, day, month, weekday',
  '0 9 * * * *': 'Five parts: minute, hour, day, month, weekday', '60 9 * * *': 'One of the five is out of range', '0 24 * * *': 'One of the five is out of range',
  '0 9 * * 7': 'One of the five is out of range', '0 9 0 * *': 'One of the five is out of range', '0 9 * * 5-1': 'One of the five is out of range', '*/0 * * * *': 'One of the five is out of range',
  '@every soon': 'Such as @every 30m or @every 6h', '@every 0s': 'Such as @every 30m or @every 6h', '@often': 'One of @hourly, @daily, @weekly, @monthly, @yearly',
  'CRON_TZ=Mars/Base 0 9 * * *': 'One of the five is out of range', '0 9 30 2 *': 'That day never comes' };

test('a line in words; one no words fit is said as itself', () => {
  for (const [line, said] of Object.entries(SAID)) assert.equal(words(line), said, line);
  for (const line of NOT_SAID) { assert.ok(parse(line), line); assert.equal(words(line), `Custom: ${line}`); }
  assert.equal(words('  0   3 * * *  '), 'Every day at 03:00', 'spaces are nothing');
  for (const line of ['', undefined, 'nonsense']) assert.equal(words(line), `Custom: ${line ?? ''}`);
});

test('what is no schedule says why', () => {
  for (const [line, why] of Object.entries(WRONG)) assert.equal(check(line), why, line);
  for (const line of [...Object.keys(SAID), ...NOT_SAID, 'CRON_TZ=UTC 0 9 * * *', '0 0 29 2 *']) assert.equal(check(line), '', line);
});

test('another clock than the person\'s is named, the same one is not', () => {
  const say = (line, zone, mine = WAW) => words(line, { zone, mine, now: NOW });
  assert.equal(say('0 3 * * *', 'UTC'), 'Every day at 03:00 UTC');
  assert.equal(say('0 3 * * *', 'Etc/UTC'), 'Every day at 03:00 UTC');
  assert.equal(say('0 3 * * *', NYC), 'Every day at 03:00, New York time');
  assert.equal(say('0 3 * * *', WAW), 'Every day at 03:00');
  assert.equal(say('0 3 * * *', 'Europe/Berlin'), 'Every day at 03:00', 'the same clock by another name');
  assert.equal(say('0 3 * * *', ''), 'Every day at 03:00', 'not known: nothing is claimed');
  assert.equal(say('CRON_TZ=America/New_York 0 9 * * 1-5', 'UTC'), 'Weekdays at 09:00, New York time', 'the line\'s own');
  assert.equal(say('CRON_TZ=Europe/Warsaw 0 9 * * *', 'UTC'), 'Every day at 09:00', 'the line names the person\'s: nothing to say');
  assert.equal(say('TZ=UTC 0 9 * * *', WAW), 'Every day at 09:00 UTC');
  for (const line of ['*/15 * * * *', '0 * * * *', '0 */6 * * *', '@every 2h']) assert.ok(!/UTC/.test(say(line, 'UTC')), `${line}: the same on any clock`);
  assert.equal(say('*/15 9-17 * * *', 'UTC'), 'Every 15 min from 09:00 to 17:45 UTC');
  assert.equal(zoneWords('Asia/Ho_Chi_Minh'), ', Ho Chi Minh time');
});

test('two zones are one clock only when they agree all year', () => {
  for (const [a, b, same] of [[WAW, 'Europe/Berlin', true], ['Europe/London', 'UTC', false], ['Africa/Lagos', WAW, false], ['Africa/Lagos', 'Africa/Luanda', true],
    ['America/Phoenix', 'America/Denver', false], ['UTC', 'Etc/UTC', true], ['Mars/Base', WAW, false]]) {
    for (const now of [NOW, at('2026-07-01T00:00:00Z')]) assert.equal(sameClock(a, b, now), same, `${a} ${b}`);
  }
});

test('when it runs next, on its own clock', () => {
  const next = (line, from, zone = WAW) => { const t = nextRun(line, { from: at(from), zone }); return t ? new Date(t).toISOString().slice(0, 16) : 'never'; };
  assert.equal(next('0 3 * * *', '2026-12-26T12:00:00Z'), '2026-12-27T02:00', 'winter: UTC+1');
  assert.equal(next('0 3 * * *', '2026-07-01T12:00:00Z'), '2026-07-02T01:00', 'summer: UTC+2');
  assert.equal(next('0 3 * * *', '2026-12-27T01:59:59Z'), '2026-12-27T02:00');
  assert.equal(next('0 3 * * *', '2026-12-27T02:00:00Z'), '2026-12-28T02:00', 'the moment itself is past');
  assert.equal(next('CRON_TZ=America/New_York 0 9 * * *', '2026-12-26T12:00:00Z'), '2026-12-26T14:00', 'the line\'s zone goes first');
  assert.equal(next('0 9 * * 1', '2026-12-26T12:00:00Z'), '2026-12-28T08:00', 'Monday');
  assert.equal(next('0 9 1 * 1', '2026-12-29T12:00:00Z'), '2027-01-01T08:00', 'the 1st or a Monday, whichever is first');
  assert.equal(next('0 9 31 * *', '2027-01-31T12:00:00Z'), '2027-03-31T07:00', 'no February 31st: March, on summer time by then');
  assert.equal(next('0 0 29 2 *', '2026-12-26T12:00:00Z'), '2028-02-28T23:00');
  assert.equal(next('0 0 30 2 *', '2026-12-26T12:00:00Z'), 'never');
  assert.equal(next('*/15 * * * *', '2026-12-26T12:07:31Z', 'Asia/Kolkata'), '2026-12-26T12:15', 'half an hour off');
  assert.equal(next('0 * * * *', '2026-12-26T12:07:31Z', 'Asia/Kolkata'), '2026-12-26T12:30');
  assert.equal(next('@every 30m', '2026-12-26T12:07:00Z'), '2026-12-26T12:37');
  assert.equal(next('soon', '2026-12-26T12:07:00Z'), 'never');
});

test('the days the clock jumps: a skipped time is no run, a repeated one is two', () => {
  const runs = (line, from, n, zone = WAW) => { const out = []; let t = at(from); for (let i = 0; i < n; i++) out.push(new Date(t = nextRun(line, { from: t, zone })).toISOString().slice(0, 16)); return out; };
  // Warsaw, 2027-03-28: 02:00 → 03:00
  assert.deepEqual(runs('30 2 * * *', '2027-03-26T12:00:00Z', 3), ['2027-03-27T01:30', '2027-03-29T00:30', '2027-03-30T00:30']);
  assert.deepEqual(runs('0 9 * * *', '2027-03-26T12:00:00Z', 3), ['2027-03-27T08:00', '2027-03-28T07:00', '2027-03-29T07:00'], '09:00 stays 09:00');
  assert.deepEqual(runs('0 * * * *', '2027-03-28T00:30:00Z', 2), ['2027-03-28T01:00', '2027-03-28T02:00'], 'an hourly one misses none');
  // Warsaw, 2026-10-25: 03:00 → 02:00
  assert.deepEqual(runs('30 2 * * *', '2026-10-24T12:00:00Z', 3), ['2026-10-25T00:30', '2026-10-25T01:30', '2026-10-26T01:30']);
  assert.deepEqual(runs('0 9 * * *', '2026-10-24T12:00:00Z', 2), ['2026-10-25T08:00', '2026-10-26T08:00']);
  // New York, 2026-11-01, seen from anywhere
  assert.deepEqual(runs('CRON_TZ=America/New_York 0 9 * * *', '2026-10-31T00:00:00Z', 2), ['2026-10-31T13:00', '2026-11-01T14:00']);
});

test('a form\'s picks say the same as the line, or the line stays as it is', () => {
  const PICKS = {
    '*/15 * * * *': { unit: 'minutes', every: 15 }, '@every 15m': { unit: 'minutes', every: 15 }, '0,30 * * * *': { unit: 'minutes', every: 30 },
    '0 * * * *': { unit: 'hours', every: 1, minute: 0 }, '@every 1h': { unit: 'hours', every: 1, minute: 0 }, '30 */6 * * *': { unit: 'hours', every: 6, minute: 30 },
    '0 3 * * *': { unit: 'day', time: '03:00' }, '@daily': { unit: 'day', time: '00:00' }, '30 9 * * 1-5': { unit: 'weekdays', time: '09:30' },
    '0 9 * * 1,3': { unit: 'week', days: [1, 3], time: '09:00' }, '0 10 * * 0': { unit: 'week', days: [0], time: '10:00' }, '0 9 31 * *': { unit: 'month', date: 31, time: '09:00' },
  };
  for (const [line, want] of Object.entries(PICKS)) {
    assert.deepEqual(pickOf(line), { zone: '', ...want }, line);
    const again = lineOf(pickOf(line));
    assert.equal(words(again), words(line), `${line} → ${again}`);
  }
  for (const line of [...NOT_SAID, '@every 7m', '@every 5h', '0 9,18 * * *', '0 9 1 1 *', '0 9 1 * 1', '0 9 1,15 * *', '0 9-17 * * *', 'nonsense', '']) assert.equal(pickOf(line).unit, 'custom', line);
  assert.equal(lineOf({ unit: 'custom' }), '');
  assert.equal(lineOf({ unit: 'week', days: [], time: '09:00' }), '0 9 * * 1', 'no day picked: Monday, not every day');
});

test('the time in a form is the person\'s own, wherever xbin runs', () => {
  const day = { unit: 'day', time: '09:00' };
  assert.equal(lineOf(day, { zone: WAW, mine: WAW, now: NOW }), '0 9 * * *');
  assert.equal(lineOf(day, { zone: 'Europe/Berlin', mine: WAW, now: NOW }), '0 9 * * *');
  assert.equal(lineOf(day, { zone: 'UTC', mine: WAW, now: NOW }), 'CRON_TZ=Europe/Warsaw 0 9 * * *');
  assert.equal(lineOf(day, { zone: '', mine: WAW, now: NOW }), 'CRON_TZ=Europe/Warsaw 0 9 * * *', 'not known: said, to be sure');
  assert.equal(lineOf({ unit: 'minutes', every: 5 }, { zone: 'UTC', mine: WAW }), '*/5 * * * *');
  const ny = pickOf('CRON_TZ=America/New_York 0 9 * * 1-5');
  assert.deepEqual(ny, { unit: 'weekdays', time: '09:00', zone: NYC });
  assert.equal(lineOf({ ...ny, time: '10:00' }, { zone: 'UTC', mine: WAW }), 'CRON_TZ=America/New_York 0 10 * * 1-5', 'an edit keeps the zone the line had');
});

test('another unit keeps the time of day', () => {
  assert.deepEqual(switchUnit(pickOf('30 7 * * *'), 'week'), { unit: 'week', days: [1], time: '07:30', zone: '' });
  assert.deepEqual(switchUnit(pickOf('0 9 * * 1,3'), 'week').days, [1, 3], 'the same unit again changes nothing');
  assert.deepEqual(switchUnit(pickOf('*/5 * * * *'), 'day'), { unit: 'day', time: '09:00', zone: '' });
  for (const [u] of UNITS.filter(([x]) => x !== 'custom')) assert.equal(check(lineOf(switchUnit({ unit: 'custom' }, u))), '', u);
});
