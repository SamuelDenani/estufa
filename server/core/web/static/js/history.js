// The past of each reading, one under the other so the hours line up.
import { Offline, read } from './api.js';
import { chart, moment } from './chart.js';
import { h, s } from './dom.js';
import { amount, from as fromText, limits, METRICS, when } from './format.js';
import { profile, state, watch } from './state.js';

const DAY = 86_400;
const ranges = [['24h', '24 horas', DAY], ['7d', '7 dias', 7 * DAY], ['30d', '30 dias', 30 * DAY], ['all', 'Tudo', 0]];
const states = { open: 'Aberto', done: 'Feito', dismissed: 'Ignorado' };

const metricOf = (rule) => (rule.startsWith('soil') ? 'soil_pct' : /^air_(dry|humid)$/.test(rule) ? 'air_rh_pct' : rule.startsWith('air') ? 'air_temp_c' : '');

export function history(box) {
  const query = new URLSearchParams(location.search);
  let chosen = ranges.find(([id]) => id === query.get('range')) ?? ranges[0];
  let show = query.get('show');
  let turn = 0;
  let loaded = '';
  let charts = [];

  const old = h('p', { class: 'notice', role: 'status', hidden: true });
  const choices = h('div', { class: 'ranges', role: 'group', 'aria-label': 'Período' }, ...ranges.map(([id, text]) =>
    h('button', { type: 'button', 'data-range': id, onclick: () => pick(id) }, text)));
  const figures = h('div', { class: 'figures' });
  const asked = h('section', { class: 'requests' });
  const legend = h('p', { class: 'legend' },
    h('span', {}, s('svg', { viewBox: '0 0 18 14', 'aria-hidden': 'true' }, s('rect', { class: 'band', width: 18, height: 14 })), 'o que a planta gosta'),
    h('span', {}, s('svg', { viewBox: '0 0 18 14', 'aria-hidden': 'true' }, s('g', { class: 'mark' }, s('path', { class: 'pole', d: 'M4 14V1' }), s('path', { d: 'M4 1h9v6H4z' }))), 'ela pediu alguma coisa'));
  box.append(h('div', { class: 'headline' }, h('h1', {}, 'Histórico'), choices), old, legend, figures, asked);

  function pick(id) {
    chosen = ranges.find(([r]) => r === id);
    const url = new URL(location.href);
    url.searchParams.set('range', id);
    url.searchParams.delete('show');
    window.history.replaceState(null, '', url);
    load();
  }

  async function load() {
    if (!state.ready || !state.pot) return;
    const mine = ++turn;
    const [id, , seconds] = chosen;
    loaded = `${state.pot.id} ${state.pot.profile_id} ${id}`;
    for (const b of choices.children) b.setAttribute('aria-pressed', String(b.dataset.range === id));
    figures.setAttribute('aria-busy', 'true');
    const start = seconds ? Math.floor(Date.now() / 1000) - seconds : 0;
    const node = state.pot.node_id;
    try {
      const answers = await Promise.all(Object.keys(METRICS).map((metric) =>
        read(`readings-${node}-${metric}-${id}`, `/api/readings?node_id=${encodeURIComponent(node)}&metric=${metric}&from=${start}`)));
      if (mine !== turn) return;
      const oldest = answers.find((a) => !a.live);
      old.hidden = !oldest;
      if (oldest) old.textContent = `Sem conexão. Gráficos guardados ${fromText(new Date(oldest.at))}.`;
      draw(answers.map((a) => a.data));
    } catch (error) {
      if (mine !== turn) return;
      old.hidden = false;
      old.textContent = error instanceof Offline ? 'Sem conexão, e esse período não está guardado neste aparelho.' : 'O core não conseguiu montar o histórico.';
      figures.replaceChildren();
    }
    figures.removeAttribute('aria-busy');
  }

  function draw(all) {
    const plant = profile();
    const requests = state.requests.filter((r) => r.node_id === state.pot.node_id);
    charts = all.map((series) => figure(series, plant, requests));
    figures.replaceChildren(...charts.map((c) => c.root));
    size();
    if (show) {
      charts.find((c) => c.metric === show)?.root.scrollIntoView({ block: 'start' });
      show = null;
    }
    drawRequests(requests);
  }

  function figure(series, plant, requests) {
    const { metric } = series;
    const range = limits(metric, plant);
    const readout = h('p', { class: 'readout' });
    const root = h('section', { class: `figure figure-${metric}` }, h('div', { class: 'figure-head' }, h('h2', {}, METRICS[metric].long), readout));
    if (!series.points.length) {
      root.append(h('p', { class: 'nothing' }, 'Nenhuma leitura nesse período.'));
      return { metric, root, draw() {}, point() {} };
    }
    const c = chart({
      metric, series, range,
      requests: requests.filter((r) => metricOf(r.rule) === metric).map((r) => ({ at: new Date(r.opened_at).getTime() })),
      onpick: (t) => charts.forEach((other) => other.point(t)),
    });
    const lows = Math.min(...series.points.map((p) => p.min));
    const highs = Math.max(...series.points.map((p) => p.max));
    const summary = `de ${amount(metric, lows)} a ${amount(metric, highs)}`;
    let at = null;
    const slider = h('div', {
      class: 'slider', role: 'slider', tabindex: 0, 'aria-label': `${METRICS[metric].long} no tempo`,
      'aria-valuemin': 0, 'aria-valuemax': series.points.length - 1, 'aria-valuenow': series.points.length - 1, 'aria-valuetext': summary,
      onkeydown: (event) => {
        const last = series.points.length - 1;
        const now = at ?? last;
        const jump = Math.max(1, Math.round(last / 12));
        const next = { ArrowLeft: now - 1, ArrowRight: now + 1, PageUp: now - jump, PageDown: now + jump, Home: 0, End: last }[event.key];
        if (next === undefined) {
          if (event.key === 'Escape') charts.forEach((other) => other.point(null));
          return;
        }
        event.preventDefault();
        const to = Math.min(last, Math.max(0, next));
        charts.forEach((other) => other.point(c.points[to].t));
      },
      onblur: () => charts.forEach((other) => other.point(null)),
    }, c.svg);
    root.append(slider);

    function point(t) {
      const p = c.point(t);
      at = p ? c.points.indexOf(p) : null;
      if (!p) {
        readout.replaceChildren(summary);
        slider.setAttribute('aria-valuetext', summary);
        return;
      }
      const raw = series.points[at];
      const text = amount(metric, raw.avg);
      readout.replaceChildren(h('b', {}, text), ` ${moment(p.t, series.step_s)}`);
      slider.setAttribute('aria-valuenow', at);
      slider.setAttribute('aria-valuetext', `${text}, ${moment(p.t, series.step_s)}`);
    }
    point(null);
    return { metric, root, slider, draw: (width) => { c.draw(width); point(null); }, point };
  }

  function drawRequests(requests) {
    asked.replaceChildren(h('h2', {}, 'O que a planta já pediu'), requests.length
      ? h('ol', {}, ...requests.slice(0, 30).map((r) => h('li', {},
        h('p', {}, r.text),
        h('p', { class: 'fate' }, `${when(new Date(r.opened_at))}. ${states[r.state] ?? r.state}${r.closed_at ? ` ${when(new Date(r.closed_at))}` : ''}`))))
      : h('p', { class: 'nothing' }, 'Nada até agora.'));
  }

  const size = () => charts.forEach((c) => c.slider && c.draw(c.slider.clientWidth));
  let width = 0;
  const resize = new ResizeObserver(() => {
    if (figures.clientWidth !== width) { width = figures.clientWidth; size(); }
  });
  resize.observe(figures);
  const stop = watch(() => {
    legend.hidden = choices.hidden = state.ready && !state.pot;
    if (state.ready && !state.pot) figures.replaceChildren(h('p', { class: 'nothing' }, 'Nenhuma placa mandou leitura ainda.'));
    if (state.pot && loaded !== `${state.pot.id} ${state.pot.profile_id} ${chosen[0]}`) load();
  });
  load();
  // New readings redraw the chart at a calm pace.
  const again = setInterval(() => { if (!document.hidden && state.link === 'live' && !figures.contains(document.activeElement) && !figures.matches(':hover')) load(); }, 60_000);
  return () => { turn++; stop(); resize.disconnect(); clearInterval(again); };
}
