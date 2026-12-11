// Pure chart-data helpers (no DOM). State: {t:[], gen:[], pp:[], temp:[], power:[], fans:[[]...]}; t in seconds.

const nn = v => (v === undefined ? null : v);

// Samples come every second; a longer silence (monitor restart, box suspend)
// gets one all-null row so the lines break instead of bridging the gap.
export const GAP_SECONDS = 2.5;

function pushRow(state, t, row, fanCount) {
  state.t.push(t);
  state.gen.push(row.gen);
  state.pp.push(row.pp);
  state.temp.push(row.temp);
  state.power.push(row.power);
  for (let i = 0; i < fanCount; i++) {
    if (!state.fans[i]) state.fans[i] = [];
    state.fans[i].push(nn(row.fan[i]));
  }
}

export function appendSamples(state, samples, fanCount) {
  for (const s of samples) {
    const t = s.t / 1000;
    const n = state.t.length;
    if (n > 0 && t <= state.t[n - 1]) continue;
    if (n > 0 && t - state.t[n - 1] > GAP_SECONDS) {
      const none = { gen: null, pp: null, temp: null, power: null, fan: [] };
      pushRow(state, state.t[n - 1] + 1, none, fanCount);
    }
    pushRow(state, t, {
      gen: nn(s.gen_tps), pp: nn(s.pp_tps), temp: nn(s.temp_c), power: nn(s.power_w),
      fan: Array.isArray(s.fan_pct) ? s.fan_pct : [],
    }, fanCount);
  }
  return state;
}

export function trim(state, keepSeconds) {
  const n = state.t.length;
  if (n === 0) return state;
  const cutoff = state.t[n - 1] - keepSeconds;
  let k = 0;
  while (k < n && state.t[k] < cutoff) k++;
  if (k === 0) return state;
  for (const key of ['t', 'gen', 'pp', 'temp', 'power']) state[key].splice(0, k);
  for (const f of state.fans) f.splice(0, k);
  return state;
}

export function nextSinceUrl(state, popover) {
  const n = state.t.length;
  const since = n ? Math.round(state.t[n - 1] * 1000) : 0;
  return '/api/history?since=' + since + (popover ? '&popover=1' : '');
}

export function yMax(values) {
  let m = 0;
  for (const v of values) if (v != null && v > m) m = v;
  return m > 0 ? Math.max(1, m * 1.1) : 1;
}

export function fmtRate(v) {
  if (v == null || Number.isNaN(v)) return '—';
  const r = Math.sign(v) * Math.round(Math.abs(v)); // half away from zero
  if (Math.abs(r) >= 1000) {
    const k = Math.sign(r) * Math.round(Math.abs(r) / 100) / 10;
    return k.toFixed(1) + 'k';
  }
  return String(r);
}
