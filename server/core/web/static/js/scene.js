// The greenhouse: a tabletop glass case by the window, with the pot cut in
// half. Every part of the drawing is a reading.
import { calm, h, s } from './dom.js';

const W = 400;
const H = 480;
const SOIL_TOP = 316;
const SOIL_BOTTOM = 424;
const GLASS = 'M54 430V150L200 52L346 150V430Z';

const mix = (a, b, t) => a.map((v, i) => Math.round(v + (b[i] - v) * t));
const rgb = (c) => `rgb(${c.join(' ')})`;
const clamp = (v, low = 0, high = 1) => Math.min(high, Math.max(low, v));

const NIGHT = { wall: [112, 125, 133], pane: [78, 93, 104], table: [101, 104, 103] };
const DAY = { wall: [219, 225, 221], pane: [244, 248, 249], table: [196, 199, 193] };
const LEAF = { light: [84, 142, 86], dark: [44, 96, 60], dryLight: [158, 154, 92], dryDark: [112, 112, 68] };

const soilY = (pct) => SOIL_BOTTOM - (clamp(pct / 100) * (SOIL_BOTTOM - SOIL_TOP));
// Half the inner width of the pot at a height.
const inner = (y) => 58 + (74 - 58) * ((SOIL_BOTTOM + 6 - y) / (SOIL_BOTTOM + 6 - 306));

// frond draws one arching fern leaf from the crown. droop 0 is a happy plant.
function frond(lean, length, droop) {
  const side = lean < 0 ? -1 : 1;
  const steps = 24;
  const step = length / steps;
  let angle = lean * 0.85;
  let x = 200 + lean * 7;
  let y = SOIL_TOP - 2;
  let stem = `M${x.toFixed(1)} ${y.toFixed(1)}`;
  let leaves = '';
  for (let i = 1; i <= steps; i++) {
    const t = i / steps;
    angle += side * (0.02 + Math.abs(lean) * 0.055 + droop * 0.075) * (0.35 + t * 1.25);
    x += Math.sin(angle) * step;
    y -= Math.cos(angle) * step;
    stem += `L${x.toFixed(1)} ${y.toFixed(1)}`;
    if (t < 0.14) continue;
    const long = 25 * Math.sin(Math.PI * (0.16 + 0.84 * t) ** 0.85) * (length / 190) + 2;
    for (const hand of [-1, 1]) {
      const out = angle + hand * (1.12 - t * 0.35);
      const tipX = x + Math.sin(out) * long;
      const tipY = y - Math.cos(out) * long;
      const fat = 3.1;
      const nx = Math.cos(out) * fat;
      const ny = Math.sin(out) * fat;
      const mx = x + Math.sin(out) * long * 0.45;
      const my = y - Math.cos(out) * long * 0.45;
      leaves += `M${x.toFixed(1)} ${y.toFixed(1)}Q${(mx + nx).toFixed(1)} ${(my + ny).toFixed(1)} ${tipX.toFixed(1)} ${tipY.toFixed(1)}`
        + `Q${(mx - nx).toFixed(1)} ${(my - ny).toFixed(1)} ${x.toFixed(1)} ${y.toFixed(1)}Z`;
    }
  }
  return { stem, leaves };
}

// The fronds at the back first, so the drawing has depth without a shadow.
const FRONDS = [
  [-0.95, 168, 1], [0.98, 164, 1], [-0.3, 196, 1], [0.36, 192, 1], [0.02, 200, 1],
  [-0.72, 182, 0], [0.7, 186, 0], [-0.13, 172, 0], [0.2, 166, 0], [-1.25, 128, 0], [1.22, 132, 0], [-0.5, 150, 0], [0.52, 146, 0],
];

// Same drops on every visit; how many show depends on the humidity.
const DROPS = Array.from({ length: 130 }, (_, i) => {
  const a = Math.abs(Math.sin(i * 127.1) * 43758.5) % 1;
  const b = Math.abs(Math.sin(i * 311.7) * 12543.3) % 1;
  const x = 60 + a * 280;
  const roof = 62 + Math.abs(x - 200) * 0.67;
  return [x, roof + b ** 1.6 * (420 - roof), 1.1 + ((a * 7 + b * 5) % 1) * 2.3];
});

function fogEdge(y, wave) {
  let d = `M40 40H360V${y}`;
  for (let i = 0; i < 8; i++) {
    const x = 360 - i * 40;
    d += `Q${x - 20} ${(y + (i % 2 ? -wave : wave)).toFixed(1)} ${x - 40} ${y}`;
  }
  return `${d}Z`;
}

function wetSoil(y) {
  const w = inner(y);
  const b = inner(SOIL_BOTTOM);
  const wave = 3;
  return `M${200 - w} ${y}Q${200 - w / 2} ${y - wave} 200 ${y + 1}T${200 + w} ${y}L${200 + b} ${SOIL_BOTTOM}H${200 - b}Z`;
}

export function scene() {
  const part = {};
  const keep = (name, el) => (part[name] = el);
  const fronds = FRONDS.map(([lean, length, back]) => ({
    lean, length, back,
    leaves: s('path'),
    stem: s('path', { fill: 'none', 'stroke-width': 1.6, 'stroke-linecap': 'round' }),
  }));
  const top = inner(SOIL_TOP);
  const low = inner(SOIL_BOTTOM);
  const drawing = s('svg', { class: 'case', viewBox: `0 0 ${W} ${H}`, 'aria-hidden': 'true' },
    s('defs', {},
      s('clipPath', { id: 'glass' }, s('path', { d: GLASS })),
      s('pattern', { id: 'cut', width: 5, height: 5, patternUnits: 'userSpaceOnUse', patternTransform: 'rotate(45)' },
        s('rect', { width: 5, height: 5, fill: '#eef1ee' }), s('path', { d: 'M0 0V5', stroke: '#17211b', 'stroke-width': 1.6 }))),
    s('path', { d: GLASS, fill: '#ffffff', 'fill-opacity': 0.34 }),
    // the soil, cut open
    s('path', { d: `M${200 - top} ${SOIL_TOP}Q200 ${SOIL_TOP - 7} ${200 + top} ${SOIL_TOP}L${200 + low} ${SOIL_BOTTOM}H${200 - low}Z`, fill: '#c3b09a' }),
    keep('wet', s('path', { fill: '#59422f' })),
    keep('roots', s('g', { fill: 'none', stroke: '#efe7da', 'stroke-width': 1.3, 'stroke-linecap': 'round', opacity: 0.75 },
      ...['M200 316C198 338 204 352 199 388', 'M199 330C188 344 178 352 166 380', 'M201 334C214 348 222 356 236 382',
        'M199 352C192 366 188 376 187 398', 'M200 356C208 370 212 384 214 402', 'M186 344C176 348 164 350 152 356', 'M216 349C228 352 238 354 247 362']
        .map((d) => s('path', { d })))),
    s('g', { fill: '#a9afaa', stroke: '#17211b', 'stroke-width': 1 },
      ...[[152, 421, 8, 6], [168, 422, 9, 5], [186, 421, 8, 6], [204, 422, 10, 5], [222, 421, 8, 6], [239, 422, 8, 5]]
        .map(([cx, cy, rx, ry]) => s('ellipse', { cx, cy, rx, ry }))),
    // the wall of the pot, in section
    s('path', { d: 'M115 304H127L141 430H259L273 304H285L269 440H131Z', fill: 'url(#cut)', stroke: '#17211b', 'stroke-width': 1.8, 'stroke-linejoin': 'round' }),
    keep('plant', s('g', {}, ...fronds.map((f) => s('g', {}, f.leaves, f.stem)))),
    // thermometer, hung on the left bar
    s('g', { class: 'thermometer' },
      s('rect', { x: 77, y: 212, width: 20, height: 100, rx: 10, fill: '#ffffff', stroke: '#17211b', 'stroke-width': 1.6 }),
      ...[0, 10, 20, 30, 40].map((t) => s('path', { d: `M91 ${290 - t * 1.75}h6`, stroke: '#17211b', 'stroke-width': 1.2 })),
      s('circle', { cx: 87, cy: 299, r: 6, fill: '#a83a32' }),
      keep('mercury', s('rect', { x: 85, width: 4, fill: '#a83a32' }))),
    // glass: fog, drops, bars
    s('g', { 'clip-path': 'url(#glass)' },
      keep('fog', s('path', { fill: '#ffffff', 'fill-opacity': 0.3 })),
      keep('drops', s('g', { fill: '#ffffff', 'fill-opacity': 0.75, stroke: '#5d7078', 'stroke-width': 0.6 },
        ...DROPS.map(([cx, cy, r]) => s('circle', { cx: cx.toFixed(1), cy: cy.toFixed(1), r: r.toFixed(1) }))))),
    s('g', { fill: 'none', stroke: '#17211b', 'stroke-linejoin': 'round' },
      s('path', { d: 'M151 85V430M249 85V430M54 150H346', 'stroke-width': 1.6 }),
      s('path', { d: GLASS, 'stroke-width': 5 })),
    // what the plant likes, beside the pot
    keep('range', s('path', { fill: 'none', stroke: '#17211b', 'stroke-width': 3 })),
    keep('level', s('path', { fill: '#17211b' })),
    s('path', { d: 'M192 50h16v-8h-16zM197 42h6V30h-6z', fill: '#17211b' }),
    s('path', { d: 'M38 430H362V452H38Z', fill: '#2c3a32' }),
    s('path', { d: 'M52 452h22v10H52zM326 452h22v10h-22z', fill: '#17211b' }));

  const panes = h('div', { class: 'window', 'aria-hidden': 'true' }, ...Array.from({ length: 8 }, () => h('i')));
  const root = h('div', { class: 'stage' }, panes, h('div', { class: 'table', 'aria-hidden': 'true' }), h('div', { class: 'holder' }, drawing));

  let current = null;
  let frame = 0;

  function draw(v) {
    const day = clamp(v.light ** 0.55);
    root.style.setProperty('--wall', rgb(mix(NIGHT.wall, DAY.wall, day)));
    root.style.setProperty('--pane', rgb(mix(NIGHT.pane, DAY.pane, day)));
    root.style.setProperty('--table', rgb(mix(NIGHT.table, DAY.table, day)));
    const shade = 0.72 + 0.28 * day;
    const light = mix(LEAF.light, LEAF.dryLight, v.thirst * 0.8).map((c) => Math.round(c * shade));
    const dark = mix(LEAF.dark, LEAF.dryDark, v.thirst * 0.8).map((c) => Math.round(c * shade));
    for (const f of fronds) {
      const d = frond(f.lean, f.length, v.thirst);
      f.leaves.setAttribute('d', d.leaves);
      f.stem.setAttribute('d', d.stem);
      f.leaves.setAttribute('fill', rgb(f.back ? dark : light));
      f.stem.setAttribute('stroke', rgb(f.back ? light : dark));
    }
    const y = soilY(v.soil);
    part.wet.setAttribute('d', wetSoil(y));
    const edge = 200 + inner(y) + 27;
    part.level.setAttribute('d', `M${edge} ${y}l10 -5.5v11z`);
    part.mercury.setAttribute('y', 290 - clamp(v.temp, 0, 42) * 1.75);
    part.mercury.setAttribute('height', clamp(v.temp, 0, 42) * 1.75 + 8);
    const fog = clamp((v.rh - 25) / 75);
    part.fog.setAttribute('d', fogEdge(70 + fog * 330, 7));
    const wet = Math.round(clamp((v.rh - 35) / 60) * DROPS.length);
    [...part.drops.children].forEach((drop, i) => drop.setAttribute('visibility', i < wet ? 'visible' : 'hidden'));
  }

  // update moves the drawing to the values; a missing one keeps a neutral look.
  function update({ planted, soil, rh, temp, light, range }) {
    for (const el of [part.plant, part.roots]) el.setAttribute('visibility', planted ? 'visible' : 'hidden');
    const min = range?.min ?? 30;
    const target = {
      soil: soil ?? 0, rh: rh ?? 0, temp: temp ?? 0, light: light ?? 0.6,
      thirst: soil === undefined ? 0 : clamp((min + 6 - soil) / 22),
    };
    part.level.setAttribute('visibility', soil === undefined ? 'hidden' : 'visible');
    part.range.setAttribute('visibility', range ? 'visible' : 'hidden');
    if (range) {
      const a = soilY(range.min);
      const b = soilY(range.max);
      const xa = 200 + inner(a) + 23;
      const xb = 200 + inner(b) + 23;
      part.range.setAttribute('d', `M${xa - 6} ${a}H${xa}L${xb} ${b}H${xb - 6}`);
    }
    cancelAnimationFrame(frame);
    const start = current;
    const same = start && Object.keys(target).every((k) => Math.abs(start[k] - target[k]) < 1e-3);
    if (same) return;
    if (!start || calm.matches || document.hidden) {
      current = target;
      draw(current);
      return;
    }
    const began = performance.now();
    const tick = (at) => {
      const t = clamp((at - began) / 1800);
      const eased = 1 - (1 - t) ** 3;
      current = Object.fromEntries(Object.keys(target).map((k) => [k, start[k] + (target[k] - start[k]) * eased]));
      draw(current);
      if (t < 1) frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
  }

  return { root, holder: root.lastElementChild, update, stop: () => cancelAnimationFrame(frame), soilAt: (pct) => soilY(pct) / H };
}
