// A small line chart: average line, min to max behind it, the band the plant
// likes and marks for its requests.
import { s } from './dom.js';
import { day, METRICS, shortDay, shown, time } from './format.js';

const HEIGHT = 168;
const PAD = { top: 14, right: 12, bottom: 24, left: 40 };

function niceStep(span) {
  const raw = span / 4;
  const ten = 10 ** Math.floor(Math.log10(raw));
  return [1, 2, 5, 10].map((n) => n * ten).find((n) => n >= raw);
}

// timeTicks puts the marks on round local hours or midnights.
function timeTicks(from, to, width) {
  const HOUR = 3_600_000;
  const room = Math.max(3, Math.floor(width / 62));
  const hours = [1, 2, 3, 6, 12, 24, 48, 96, 168, 336, 720, 1440, 2880, 8760].find((n) => (to - from) / (n * HOUR) <= room) ?? 17520;
  const ticks = [];
  const at = new Date(from);
  at.setMinutes(0, 0, 0);
  if (hours >= 24) at.setHours(0);
  else at.setHours(Math.ceil(at.getHours() / hours) * hours);
  while (at <= to) {
    if (at >= from) ticks.push(new Date(at));
    if (hours >= 24) at.setDate(at.getDate() + hours / 24);
    else at.setHours(at.getHours() + hours);
  }
  return ticks.map((t) => [t, hours >= 24 || t.getHours() === 0 ? shortDay(t) : time(t)]);
}

export function chart({ metric, series, range, requests, onpick }) {
  const points = series.points.map((p) => ({ t: new Date(p.ts).getTime(), avg: shown(metric, p.avg), min: shown(metric, p.min), max: shown(metric, p.max) }));
  const from = new Date(series.from).getTime();
  const to = new Date(series.to).getTime();
  const svg = s('svg', { class: 'plot', height: HEIGHT, 'aria-hidden': 'true' });
  let x = () => 0;
  let y = () => 0;
  let cursor;

  let [low, high] = METRICS[metric].domain ?? [];
  if (low === undefined) {
    low = Math.min(...points.map((p) => p.min));
    high = Math.max(...points.map((p) => p.max));
    const step = niceStep(Math.max(high - low, 4));
    low = Math.floor(low / step) * step;
    high = Math.ceil(high / step) * step;
  }

  function draw(width) {
    const right = width - PAD.right;
    const bottom = HEIGHT - PAD.bottom;
    x = (t) => PAD.left + ((t - from) / (to - from)) * (right - PAD.left);
    y = (v) => bottom - ((v - low) / (high - low)) * (bottom - PAD.top);
    const step = niceStep(high - low);
    const levels = [];
    for (let v = low; v <= high + 1e-9; v += step) levels.push(v);

    // A hole in the readings is a hole in the line.
    const gap = Math.max(series.step_s * 2500, 11 * 60_000);
    const runs = [];
    for (const p of points) {
      const run = runs.at(-1);
      if (run && p.t - run.at(-1).t <= gap) run.push(p);
      else runs.push([p]);
    }
    const line = (run, key) => run.map((p) => `${x(p.t).toFixed(1)} ${y(p[key]).toFixed(1)}`).join('L');
    const area = runs.map((run) => `M${line(run, 'max')}L${line([...run].reverse(), 'min')}Z`).join('');
    const path = runs.map((run) => (run.length > 1 ? `M${line(run, 'avg')}` : `M${line(run, 'avg')}h.1`)).join('');
    const clampY = (v) => Math.min(bottom, Math.max(PAD.top, y(v)));

    svg.setAttribute('viewBox', `0 0 ${width} ${HEIGHT}`);
    svg.setAttribute('width', width);
    svg.replaceChildren(
      ...(range ? [s('rect', { class: 'band', x: PAD.left, width: right - PAD.left, y: clampY(range.max), height: clampY(range.min) - clampY(range.max) })] : []),
      ...levels.flatMap((v) => [
        s('path', { class: 'level', d: `M${PAD.left} ${y(v)}H${right}` }),
        s('text', { x: PAD.left - 8, y: y(v) + 4, 'text-anchor': 'end' }, String(Math.round(v * 10) / 10).replace('.', ','))]),
      ...timeTicks(from, to, right - PAD.left).map(([t, text]) => {
        const at = x(t.getTime());
        const anchor = at < PAD.left + 16 ? 'start' : at > right - 20 ? 'end' : 'middle';
        return s('text', { x: at, y: HEIGHT - 6, 'text-anchor': anchor }, text);
      }),
      s('path', { class: 'spread', d: area }),
      s('path', { class: 'line', d: path }),
      ...requests.filter((r) => r.at >= from && r.at <= to).map((r) => s('g', { class: 'mark' },
        s('path', { class: 'pole', d: `M${x(r.at).toFixed(1)} ${bottom}V${PAD.top}` }),
        s('path', { d: `M${x(r.at).toFixed(1)} ${PAD.top}h9v7h-9z` }))),
      cursor = s('g', { class: 'cursor', visibility: 'hidden' }, s('path', { d: `M0 ${PAD.top}V${bottom}` }), s('circle', { r: 4.5 })));
  }

  const nearest = (t) => points.reduce((best, p) => (Math.abs(p.t - t) < Math.abs(best.t - t) ? p : best), points[0]);

  function point(t) {
    if (t === null || !points.length) {
      cursor?.setAttribute('visibility', 'hidden');
      return null;
    }
    const p = nearest(t);
    cursor.setAttribute('visibility', 'visible');
    cursor.setAttribute('transform', `translate(${x(p.t)} 0)`);
    cursor.lastElementChild.setAttribute('cy', y(p.avg));
    return p;
  }

  const timeAt = (clientX) => {
    const box = svg.getBoundingClientRect();
    const share = (clientX - box.left - PAD.left) / (box.width - PAD.left - PAD.right);
    return from + Math.min(1, Math.max(0, share)) * (to - from);
  };
  svg.addEventListener('pointerdown', (e) => onpick(timeAt(e.clientX)));
  svg.addEventListener('pointermove', (e) => onpick(timeAt(e.clientX)));
  svg.addEventListener('pointerleave', (e) => { if (e.pointerType === 'mouse') onpick(null); });

  return { svg, draw, point, points, from, to };
}

export const moment = (t, step) => {
  const at = new Date(t);
  return step >= 86_400 ? day(at) : `${day(at).split(',')[0] === 'Hoje' ? 'hoje' : day(at) === 'Ontem' ? 'ontem' : shortDay(at)}, ${time(at)}`;
};
