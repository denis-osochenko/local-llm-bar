import { appendSamples, trim, nextSinceUrl, yMax, fmtRate } from './chartdata.js';

const DASH = '—';
const popover = new URLSearchParams(location.search).get('popover') === '1';
const POLL_MS = 2000;
const INFO_MS = 30000;

let info = { hostname: '', gpu_name: '', model: null, fan_count: 2, warn_temp: 75, hot_temp: 83, history_seconds: 3600 };
let state = { t: [], gen: [], pp: [], temp: [], power: [], fans: [] };
let rangeSec = 900;
let charts = []; // {u, hdNow, kind, el}

const $ = id => document.getElementById(id);
const css = n => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const int = v => (v == null ? DASH : String(Math.round(v)));

function renderHost() {
  $('host').textContent = [info.hostname || DASH, info.gpu_name || DASH, info.model || DASH].join(' · ');
}

// visible window: index of first point inside [last - rangeSec, last]
function win() {
  const n = state.t.length;
  const max = n ? state.t[n - 1] : Date.now() / 1000;
  const min = max - rangeSec;
  let i = 0;
  while (i < n && state.t[i] < min) i++;
  return { min, max, i };
}

function seriesFor(kind) {
  const fan = [css('--fan1'), css('--fan2'), css('--temp'), css('--power')];
  switch (kind) {
    case 'tok': return [
      { label: 'gen', stroke: css('--gen'), width: 1.4, scale: 'y' },
      { label: 'pp', stroke: css('--pp'), width: 1.4, dash: [4, 3], scale: 'pp' },
    ];
    case 'temp': return [{ label: '°C', stroke: css('--temp'), width: 1.4 }];
    case 'power': return [{ label: 'W', stroke: css('--power'), width: 1.4 }];
    default: return Array.from({ length: info.fan_count }, (_, i) =>
      ({ label: 'ch ' + (i + 1), stroke: fan[i % fan.length], width: 1.4 }));
  }
}

function dataFor(kind) {
  const { i } = win();
  const s = a => a.slice(i);
  const t = s(state.t);
  switch (kind) {
    case 'tok': return [t, s(state.gen), s(state.pp)];
    case 'temp': return [t, s(state.temp)];
    case 'power': return [t, s(state.power)];
    default: return [t, ...Array.from({ length: info.fan_count }, (_, k) => s(state.fans[k] || []))];
  }
}

function fmtFmt(v) { return v >= 1000 ? (v / 1000).toFixed(v % 1000 ? 1 : 0) + 'k' : String(Math.round(v)); }

function timeSplits(u, axisIdx, min, max) {
  const step = rangeSec <= 300 ? 60 : rangeSec <= 900 ? 300 : 900;
  const out = [];
  for (let k = Math.round(rangeSec / step); k >= 0; k--) out.push(max - k * step);
  return out;
}
function timeLabels(u, vals) {
  const max = vals[vals.length - 1];
  return vals.map(v => {
    const d = Math.round(max - v);
    return d === 0 ? 'now' : d % 60 === 0 ? '-' + d / 60 + 'm' : '-' + d + 's';
  });
}

function buildChart(def, isLast) {
  const el = document.createElement('div');
  el.className = 'ch' + (isLast ? ' last' : '');
  el.innerHTML = '<div class="hd"><span></span><b></b></div><div class="plot"></div>';
  const title = el.querySelector('.hd span');
  title.textContent = def.title;
  if (def.kind === 'fans') {
    const lg = document.createElement('span');
    lg.className = 'legend';
    seriesFor('fans').forEach(s => { lg.insertAdjacentHTML('beforeend', `<span><i style="background:${s.stroke}"></i>${s.label}</span>`); });
    title.appendChild(lg);
  }
  $('stack').appendChild(el);

  const grid = { stroke: css('--grid'), width: 1 };
  const axisBase = { stroke: css('--axis'), grid, ticks: { show: false }, font: '9px -apple-system, sans-serif' };
  const yRange = (...getters) => () => [0, yMax(getters.flatMap(g => g()))];
  const col = k => () => dataFor(def.kind)[k] || [];
  const nSeries = seriesFor(def.kind).length;
  const all = () => Array.from({ length: nSeries }, (_, k) => k + 1).filter(k => def.kind !== 'tok' || k === 1).flatMap(k => col(k)());

  const scales = {
    x: { time: true, range: () => { const w = win(); return [w.min, w.max]; } },
    y: { range: def.kind === 'tok' ? yRange(col(1)) : yRange(all) },
  };
  const axes = [
    { ...axisBase, show: isLast, size: 16, splits: timeSplits, values: timeLabels, grid: { show: true, stroke: css('--grid'), width: 1 } },
    { ...axisBase, scale: 'y', size: 38, values: (u, v) => v.map(fmtFmt), splits: u => { const m = u.scales.y.max; return [0, m / 2, m]; } },
  ];
  if (def.kind === 'tok') {
    scales.pp = { range: yRange(col(2)) };
    axes.push({ ...axisBase, scale: 'pp', side: 1, size: 38, grid: { show: false }, values: (u, v) => v.map(fmtFmt), splits: u => { const m = u.scales.pp.max; return [0, m / 2, m]; } });
  }
  const opts = {
    width: 400, height: 100,
    padding: [4, def.kind === 'tok' ? 0 : 38, 0, 0],
    legend: { show: false },
    cursor: { sync: { key: 'llm' }, drag: { x: false, y: false }, points: { show: false } },
    select: { show: false },
    scales, axes,
    series: [{}, ...seriesFor(def.kind)],
  };
  const host = el.querySelector('.plot');
  const u = new uPlot(opts, dataFor(def.kind), host);
  return { u, kind: def.kind, el, host, hdNow: el.querySelector('.hd b') };
}

function build() {
  charts.forEach(c => { c.u.destroy(); c.el.remove(); });
  charts = [];
  const defs = [{ kind: 'tok', title: 'Tokens/s' }, { kind: 'temp', title: 'GPU temperature' }, { kind: 'power', title: 'Power' }];
  defs.push({ kind: 'fans', title: 'Fans' }); // spec: empty (not hidden) with 0 fans; fan_count change rebuilds
  defs.forEach((d, i) => charts.push(buildChart(d, i === defs.length - 1)));
  resize();
  update();
}

function resize() {
  for (const c of charts) {
    const w = c.host.clientWidth, h = c.host.clientHeight;
    if (w > 0 && h > 0) c.u.setSize({ width: w, height: h });
  }
}

const last = a => (a.length ? a[a.length - 1] : null);

function headers() {
  for (const c of charts) {
    const b = c.hdNow;
    b.className = '';
    if (c.kind === 'tok') {
      b.innerHTML = `${fmtRate(last(state.gen))} <em style="color:${css('--gen')}">gen</em> · ${fmtRate(last(state.pp))} <em style="color:${css('--pp')}">pp</em>`;
    } else if (c.kind === 'temp') {
      const t = last(state.temp);
      b.textContent = t == null ? DASH : Math.round(t) + ' °C';
      if (t != null && t >= info.hot_temp) b.className = 'hot';
      else if (t != null && t >= info.warn_temp) b.className = 'warn';
    } else if (c.kind === 'power') {
      const p = last(state.power);
      b.textContent = p == null ? DASH : Math.round(p) + ' W';
    } else {
      b.textContent = state.fans.map(f => { const v = last(f); return v == null ? DASH : Math.round(v) + '%'; }).join(' · ') || DASH;
    }
  }
}

function update() {
  for (const c of charts) c.u.setData(dataFor(c.kind), true);
  headers();
}

async function pollHistory() {
  try {
    const r = await fetch(nextSinceUrl(state, popover), { cache: 'no-store' });
    if (r.ok) {
      const rows = await r.json();
      if (Array.isArray(rows) && rows.length) {
        appendSamples(state, rows, info.fan_count);
        trim(state, info.history_seconds || 3600);
      }
      update();
    }
  } catch (e) { /* keep last data, retry next tick */ }
}

async function fetchInfo() {
  try {
    const r = await fetch('/api/info', { cache: 'no-store' });
    if (!r.ok) return false;
    const next = await r.json();
    const fansChanged = next.fan_count !== info.fan_count;
    info = { ...info, ...next };
    renderHost();
    if (fansChanged) { state.fans = Array.from({ length: info.fan_count }, () => []); state.t.length = 0; ['gen', 'pp', 'temp', 'power'].forEach(k => state[k].length = 0); build(); }
    return true;
  } catch (e) { return false; }
}

$('range').addEventListener('click', e => {
  const b = e.target.closest('button');
  if (!b) return;
  rangeSec = Number(b.dataset.s);
  document.querySelectorAll('#range button').forEach(x => x.classList.toggle('on', x === b));
  update();
});

new ResizeObserver(resize).observe(document.body);
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', build);

(async function main() {
  state.fans = Array.from({ length: info.fan_count }, () => []);
  renderHost();
  await fetchInfo();
  if (state.fans.length !== info.fan_count) state.fans = Array.from({ length: info.fan_count }, () => []);
  build();
  await pollHistory();
  setInterval(pollHistory, POLL_MS);
  setInterval(fetchInfo, INFO_MS);
})();
