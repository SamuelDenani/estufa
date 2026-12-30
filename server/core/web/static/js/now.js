// The first screen: how the plant is, and what it asks for.
import { answer, Offline, Refused, setProfile } from './api.js';
import { h } from './dom.js';
import { amount, from, LIGHT_SCALE, limits, METRICS, off, since, when } from './format.js';
import { changed, choosePot, lastSeen, profile, readings, refresh, STALE, state, takeRequest, watch } from './state.js';
import { scene } from './scene.js';

const asks = {
  soil_dry: 'A planta está com sede',
  soil_wet: 'A terra está encharcada',
  air_dry: 'O ar está seco demais',
  air_humid: 'O ar está úmido demais',
  air_hot: 'Está quente demais',
  air_cold: 'Está frio demais',
  node_silent: 'A placa parou de mandar leituras',
};

const complaints = {
  soil_pct: { low: 'A terra está mais seca do que ela gosta', high: 'A terra está mais molhada do que ela gosta' },
  air_rh_pct: { low: 'O ar está mais seco do que ela gosta', high: 'O ar está mais úmido do que ela gosta' },
  air_temp_c: { low: 'Está mais frio do que ela gosta', high: 'Está mais quente do que ela gosta' },
};

export function now(box, wanted) {
  const title = h('h1', {}, 'Abrindo a estufa');
  const pots = h('div', { class: 'pots', role: 'group', 'aria-label': 'Vaso', hidden: true });
  const view = scene();
  const tags = Object.fromEntries(Object.keys(METRICS).map((metric) => [metric, tag(metric)]));
  view.holder.append(...Object.values(tags).map((t) => t.root));
  const notes = h('div', { class: 'notes' });
  const aside = h('div', { class: 'aside' });
  const last = h('section', { class: 'last', hidden: true });
  const taste = h('section', { class: 'taste', hidden: true });
  const waiting = h('p', { class: 'waiting', hidden: true }, 'Quando a placa dos sensores ligar, as leituras aparecem aqui sozinhas.');
  aside.append(waiting, last, taste);
  box.append(h('div', { class: 'headline' }, title, pots), view.root, notes, aside);

  const open = new Map(); // request id -> note on the glass
  let showWanted = wanted;
  let arrived = false;

  function draw() {
    if (!state.ready) {
      if (state.link === 'offline') title.textContent = 'Sem conexão, e nada guardado neste aparelho ainda';
      return;
    }
    if (wanted && !arrived) {
      arrived = true;
      const node = state.requests.find((r) => r.id === wanted)?.node_id;
      const pot = state.pots.find((p) => p.node_id === node);
      if (pot && pot.id !== state.pot?.id) return choosePot(pot.id);
    }
    const values = readings();
    const plant = profile();
    const seen = lastSeen();
    const stale = !seen || Date.now() - seen > STALE;

    drawPots();
    for (const [metric, t] of Object.entries(tags)) t.update(values[metric], plant);
    const value = (metric) => values[metric]?.value;
    // With no board yet it is an empty pot, waiting.
    for (const t of Object.values(tags)) t.root.hidden = !seen;
    waiting.hidden = Boolean(seen);
    view.update({
      planted: Boolean(seen),
      soil: value('soil_pct'), rh: value('air_rh_pct'), temp: value('air_temp_c'),
      light: value('light_raw') === undefined ? undefined : value('light_raw') / LIGHT_SCALE,
      range: limits('soil_pct', plant),
    });
    if (value('soil_pct') !== undefined) tags.soil_pct.root.style.top = `${view.soilAt(value('soil_pct')) * 100}%`;
    view.root.classList.toggle('stale', Boolean(seen) && stale);

    drawNotes();
    const mine = pending();
    title.textContent = headline(mine, values, plant, seen, stale);
    drawPhoto();
    drawTaste(plant);
  }

  const pending = () => state.requests.filter((r) => r.state === 'open' && (!state.pot || r.node_id === state.pot.node_id || r.id === wanted));

  function headline(mine, values, plant, seen, stale) {
    if (mine.length > 1) return `A planta pede ${mine.length} coisas`;
    if (mine.length === 1) return asks[mine[0].rule] ?? 'A planta pede uma coisa';
    if (!seen) return 'Nenhuma placa mandou leitura ainda';
    if (stale) return `Sem leitura ${since(seen)}`;
    for (const [metric, texts] of Object.entries(complaints)) {
      const side = off(metric, values[metric]?.value, plant);
      if (side) return texts[side];
    }
    return 'Está tudo bem com a planta';
  }

  function drawPots() {
    pots.hidden = state.pots.length < 2;
    if (pots.hidden) return;
    pots.replaceChildren(...state.pots.map((pot) => h('button', {
      type: 'button', 'aria-pressed': String(pot.id === state.pot?.id), onclick: () => choosePot(pot.id),
    }, `Vaso ${pot.id}`, state.requests.some((r) => r.state === 'open' && r.node_id === pot.node_id) && h('small', {}, 'pediu'))));
  }

  function drawNotes() {
    const wantedOne = state.requests.find((r) => r.id === showWanted);
    const list = pending();
    // A link from an old notification still shows what became of it.
    if (wantedOne && wantedOne.state !== 'open' && !open.has(wantedOne.id)) list.unshift(wantedOne);
    for (const request of list) {
      if (open.has(request.id)) continue;
      const n = note(request, () => { open.delete(request.id); if (showWanted === request.id) showWanted = 0; });
      open.set(request.id, n);
      notes.append(n.root);
      if (request.id === wanted) queueMicrotask(() => n.root.scrollIntoView({ block: 'nearest' }));
    }
    for (const [id, n] of open) {
      const request = state.requests.find((r) => r.id === id);
      const elsewhere = state.pot && request?.node_id !== state.pot.node_id && id !== wanted;
      if (!request || elsewhere) { n.root.remove(); open.delete(id); } else n.update(request);
    }
  }

  function drawPhoto() {
    last.hidden = !state.photo;
    if (!state.photo || last.dataset.id === String(state.photo.id)) return;
    last.dataset.id = state.photo.id;
    const at = new Date(state.photo.ts);
    last.replaceChildren(
      h('h2', {}, 'Última foto'),
      h('a', { href: `/photos/${state.photo.id}`, class: 'shot' },
        h('img', { src: `/api/photos/${state.photo.id}`, alt: `Foto da planta ${from(at)}`, width: 480, height: 360 }),
        h('span', {}, when(at))));
  }

  function drawTaste(plant) {
    taste.hidden = !state.pot;
    const key = JSON.stringify([state.pot, plant, state.profiles.size]);
    if (taste.hidden || taste.dataset.key === key) return;
    taste.dataset.key = key;
    const said = h('p', { class: 'said', role: 'status' });
    const select = h('select', { id: 'profile', onchange: async () => {
      select.disabled = true;
      said.textContent = 'Trocando';
      try {
        await setProfile(state.pot.id, select.value);
        said.textContent = '';
        await refresh();
      } catch (error) {
        select.value = state.pot.profile_id;
        said.textContent = error instanceof Offline ? 'Sem conexão. O perfil não mudou.' : 'O core recusou. O perfil não mudou.';
      }
      select.disabled = false;
    } }, ...[...state.profiles.values()].map((p) => h('option', { value: p.id, selected: p.id === state.pot.profile_id }, p.name)));
    taste.replaceChildren(
      h('h2', {}, 'O que ela gosta'),
      ...(state.profiles.size > 1 ? [h('label', { for: 'profile' }, 'Perfil da planta'), select] : [h('p', {}, `Perfil ${plant?.name ?? ''}`)]),
      h('dl', {}, ...['soil_pct', 'air_rh_pct', 'air_temp_c'].flatMap((metric) => {
        const range = limits(metric, plant);
        return range ? [h('dt', {}, METRICS[metric].long), h('dd', {}, `${range.min} a ${range.max}${METRICS[metric].unit}`)] : [];
      })),
      said);
  }

  const stop = watch(draw);
  draw();
  return () => { stop(); view.stop(); };
}

// tag is the paper label at the place where a value is measured.
function tag(metric) {
  const { name } = METRICS[metric];
  const value = h('b');
  const word = h('small');
  const root = h('a', { class: `tag tag-${metric}`, href: `/history?show=${metric}` }, h('span', {}, name), value, word);
  return {
    root,
    update(reading, plant) {
      const text = amount(metric, reading?.value);
      value.textContent = text;
      const at = reading && new Date(reading.ts);
      const old = Boolean(at) && Date.now() - at > STALE;
      const side = off(metric, reading?.value, plant);
      const range = limits(metric, plant);
      word.textContent = old ? from(at) : side === 'low' ? `mínimo ${range.min}` : side === 'high' ? `máximo ${range.max}` : '';
      word.hidden = !word.textContent;
      root.classList.toggle('old', old);
      root.classList.toggle('off', Boolean(side) && !old);
      root.setAttribute('aria-label', `${METRICS[metric].long}: ${text}${word.textContent ? `, ${word.textContent}` : ''}. Ver o histórico`);
    },
  };
}

// note is a request, stuck on the glass until it is answered.
function note(first, gone) {
  let request = first;
  let sending = false;
  const at = new Date(request.opened_at);
  const said = h('p', { class: 'said', role: 'status' });
  const done = h('button', { class: 'button main', type: 'button', onclick: () => send('done') }, 'Feito');
  const dismiss = h('button', { class: 'button', type: 'button', onclick: () => send('dismiss') }, 'Ignorar');
  const buttons = h('div', { class: 'answers' }, done, dismiss);
  const root = h('article', { class: 'note' }, h('p', { class: 'asked' }, `Pedido ${from(at)}`), h('p', { class: 'text' }, request.text), buttons, said);

  async function send(verb) {
    if (sending) return;
    sending = true;
    said.textContent = 'Enviando';
    update(request);
    try {
      const closed = await answer(request.id, verb);
      sending = false;
      takeRequest(closed?.id ? closed : { ...request, state: verb === 'done' ? 'done' : 'dismissed', closed_at: new Date().toISOString() });
    } catch (error) {
      sending = false;
      if (error instanceof Refused && error.status === 409) {
        said.textContent = '';
        await refresh();
      } else {
        said.textContent = error instanceof Offline
          ? 'Sem resposta do core. Nada mudou aqui, tente de novo quando a conexão voltar.'
          : 'O core recusou a resposta. O pedido continua aberto.';
        changed();
      }
    }
  }

  function update(next) {
    request = next;
    const isOpen = request.state === 'open';
    const away = state.link === 'offline';
    done.disabled = dismiss.disabled = sending || away;
    buttons.hidden = !isOpen;
    root.classList.toggle('closed', !isOpen);
    if (isOpen) {
      if (away && !sending && !said.textContent) said.textContent = 'Sem conexão. Dá para responder quando ela voltar.';
      if (!away && said.textContent.startsWith('Sem conexão')) said.textContent = '';
      return;
    }
    const closed = request.closed_at ? when(new Date(request.closed_at)) : '';
    said.textContent = `${{ done: 'Feito', dismissed: 'Ignorado' }[request.state] ?? 'Resolvido sozinho'}${closed && `, ${closed}`}`;
    if (root.dataset.leaving) return;
    root.dataset.leaving = 'yes';
    // Long enough to read, and not at all when the note was opened closed.
    if (first.state === 'open') setTimeout(() => { root.remove(); gone(); }, 6000);
  }

  update(request);
  return { root, update };
}
