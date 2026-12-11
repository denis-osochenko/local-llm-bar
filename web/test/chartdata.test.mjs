import test from 'node:test';
import assert from 'node:assert/strict';
import { appendSamples, trim, nextSinceUrl, yMax, fmtRate } from '../static/chartdata.js';

const empty = (n = 2) => ({ t: [], gen: [], pp: [], temp: [], power: [], fans: Array.from({ length: n }, () => []) });
const s = (t, o = {}) => ({ t, gen_tps: 48.2, pp_tps: 0, phase: 'writing', temp_c: 61, power_w: 362, fan_pct: [62, 64], ...o });

test('append converts ms to s and keeps nulls', () => {
  const st = empty();
  appendSamples(st, [s(1000), s(2000, { gen_tps: null, pp_tps: null, temp_c: null, power_w: null })], 2);
  assert.deepEqual(st.t, [1, 2]);
  assert.deepEqual(st.gen, [48.2, null]);
  assert.deepEqual(st.pp, [0, null]);
  assert.deepEqual(st.temp, [61, null]);
  assert.deepEqual(st.power, [362, null]);
  assert.deepEqual(st.fans, [[62, 62], [64, 64]]);
});

test('duplicate and older t ignored', () => {
  const st = empty();
  appendSamples(st, [s(2000), s(2000), s(1000), s(3000)], 2);
  assert.deepEqual(st.t, [2, 3]);
  appendSamples(st, [s(3000), s(4000)], 2);
  assert.deepEqual(st.t, [2, 3, 4]);
  assert.equal(st.fans[0].length, 3);
});

test('fan_pct null gives null in every channel', () => {
  const st = empty();
  appendSamples(st, [s(1000, { fan_pct: null })], 2);
  assert.deepEqual(st.fans, [[null], [null]]);
});

test('short fan_pct leaves missing channels null', () => {
  const st = empty(3);
  appendSamples(st, [s(1000, { fan_pct: [50] })], 3);
  assert.deepEqual(st.fans, [[50], [null], [null]]);
});

test('trim keeps last N seconds', () => {
  const st = empty();
  appendSamples(st, [1, 2, 3, 4, 5, 6].map(i => s(i * 1000)), 2);
  trim(st, 2);
  assert.deepEqual(st.t, [4, 5, 6]);
  assert.equal(st.gen.length, 3);
  assert.equal(st.fans[1].length, 3);
});

test('nextSinceUrl', () => {
  const st = empty();
  assert.equal(nextSinceUrl(st, false), '/api/history?since=0');
  assert.equal(nextSinceUrl(st, true), '/api/history?since=0&popover=1');
  appendSamples(st, [s(1234567)], 2);
  assert.equal(nextSinceUrl(st, false), '/api/history?since=1234567');
  assert.equal(nextSinceUrl(st, true), '/api/history?since=1234567&popover=1');
});

test('yMax', () => {
  assert.equal(yMax([]), 1);
  assert.ok(Math.abs(yMax([null, 40]) - 44) < 1e-9);
  assert.equal(yMax([0, 0]), 1);
});

test('fmtRate', () => {
  assert.equal(fmtRate(47.5), '48');
  assert.equal(fmtRate(2926), '2.9k');
  assert.equal(fmtRate(2950), '3.0k');
  assert.equal(fmtRate(999.6), '1.0k');
  assert.equal(fmtRate(0), '0');
  assert.equal(fmtRate(null), '—');
});

test('a silence longer than 2.5 s inserts one all-null row; 1 s steps do not', () => {
  const st = empty();
  appendSamples(st, [s(1000), s(2000), s(3000), s(60000)], 2);
  assert.deepEqual(st.t, [1, 2, 3, 4, 60]);
  assert.deepEqual(st.gen, [48.2, 48.2, 48.2, null, 48.2]);
  assert.deepEqual(st.fans, [[62, 62, 62, null, 62], [64, 64, 64, null, 64]]);
  assert.equal(st.temp[3], null);
  assert.equal(st.power[3], null);
});
