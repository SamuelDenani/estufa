// The photo album, by day, and one photo with what the sensors read then.
import { Offline, read } from './api.js';
import { h } from './dom.js';
import { amount, day, dayKey, METRICS, time } from './format.js';
import { state, watch } from './state.js';

const PAGE = 42;

export function photos(box) {
  const list = h('div', { class: 'album' });
  const said = h('p', { class: 'notice', role: 'status', hidden: true });
  const more = h('button', { class: 'button', type: 'button', hidden: true, onclick: () => load() }, 'Mostrar fotos mais antigas');
  box.append(h('div', { class: 'headline' }, h('h1', {}, 'Fotos')), said, list, more);
  let before = 0;
  let gone = false;

  async function load() {
    more.disabled = true;
    try {
      const { data, live } = await read(`photos-${before}`, `/api/photos?limit=${PAGE}${before ? `&before=${before}` : ''}`);
      if (gone) return;
      add(data.photos);
      said.hidden = live;
      said.textContent = live ? '' : 'Sem conexão. Só abrem as fotos que este aparelho já viu.';
      before = data.photos.at(-1)?.id ?? 0;
      more.hidden = data.photos.length < PAGE;
      if (!list.children.length) list.append(h('p', { class: 'nothing' }, 'Nenhuma foto ainda. A câmera manda a primeira sozinha quando for ligada.'));
    } catch (error) {
      if (gone) return;
      said.hidden = false;
      said.textContent = error instanceof Offline ? 'Sem conexão, e nenhuma foto guardada neste aparelho.' : 'O core não conseguiu listar as fotos.';
    }
    more.disabled = false;
  }

  function add(some) {
    for (const p of some) {
      const at = new Date(p.ts);
      let section = list.querySelector(`[data-day="${dayKey(at)}"]`);
      if (!section) {
        section = h('section', { 'data-day': dayKey(at) }, h('h2', {}, day(at)), h('div', { class: 'strip' }));
        list.append(section);
      }
      section.lastElementChild.append(h('a', { class: 'shot', href: `/photos/${p.id}` },
        h('img', { src: `/api/photos/${p.id}`, alt: '', loading: 'lazy', width: 480, height: 360, onerror: (e) => e.target.parentElement.classList.add('missing') }),
        h('span', {}, time(at))));
    }
  }

  load();
  return () => { gone = true; };
}

export function photo(box, id) {
  const title = h('h1', {}, 'Foto');
  const said = h('p', { class: 'notice', role: 'status', hidden: true });
  const image = h('img', { src: `/api/photos/${id}`, alt: 'Foto da planta', width: 480, height: 360,
    onerror: () => { said.hidden = false; said.textContent = 'Essa foto não abriu. Sem conexão, só abrem as que este aparelho já viu.'; } });
  const older = h('a', { class: 'button', 'data-replace': '', 'aria-disabled': 'true' }, 'Anterior');
  const newer = h('a', { class: 'button', 'data-replace': '', 'aria-disabled': 'true' }, 'Próxima');
  const facts = h('dl', { class: 'facts' });
  box.append(
    h('div', { class: 'headline' }, title, h('a', { class: 'back', href: '/photos' }, 'Todas as fotos')),
    h('div', { class: 'opened' }, h('div', { class: 'big' }, image), h('div', { class: 'beside' }, h('div', { class: 'steps' }, older, newer), h('h2', {}, 'Naquela hora'), facts)),
    said);
  let gone = false;
  let at = null;
  let asked = '';

  const turn = (a, p) => {
    if (!p) return;
    a.href = `/photos/${p.id}`;
    a.removeAttribute('aria-disabled');
  };

  // The list comes newest first, so a page that starts just after this photo
  // has it on top and the older one next.
  async function load() {
    try {
      const [here, recent] = await Promise.all([
        read(`photos-${id + 1}-2`, `/api/photos?limit=2&before=${id + 1}`),
        read(`photos-${id + 15}-up`, `/api/photos?limit=15&before=${id + 15}`),
      ]);
      if (gone) return;
      const [p, previous] = here.data.photos;
      if (p?.id !== id) {
        title.textContent = 'Essa foto não existe';
        return;
      }
      at = new Date(p.ts);
      title.textContent = `${day(at)}, ${time(at)}`;
      image.alt = `Foto da planta, ${title.textContent}`;
      turn(older, previous);
      turn(newer, recent.data.photos.filter((r) => r.id > id).at(-1));
      readThen();
    } catch (error) {
      if (gone || !(error instanceof Offline)) return;
      said.hidden = false;
      said.textContent = 'Sem conexão. Os detalhes desta foto não estão guardados neste aparelho.';
    }
  }

  async function readThen() {
    const node = state.pot?.node_id;
    if (!node || !at || asked === node) return;
    asked = node;
    const start = Math.floor(at / 1000);
    const values = await Promise.all(Object.keys(METRICS).map((metric) =>
      read(`photo-${id}-${node}-${metric}`, `/api/readings?node_id=${encodeURIComponent(node)}&metric=${metric}&from=${start - 1800}&to=${start + 1800}`)
        .then(({ data }) => {
          const near = data.points.reduce((best, p) => (!best || Math.abs(new Date(p.ts) - at) < Math.abs(new Date(best.ts) - at) ? p : best), null);
          return near?.avg;
        }, () => undefined)));
    if (gone) return;
    facts.replaceChildren(...Object.keys(METRICS).flatMap((metric, i) => [h('dt', {}, METRICS[metric].long), h('dd', {}, amount(metric, values[i]))]));
  }

  const keys = (event) => {
    if (event.altKey || event.metaKey || event.ctrlKey) return;
    const a = { ArrowLeft: older, ArrowRight: newer }[event.key];
    if (a?.href) a.click();
  };
  addEventListener('keydown', keys);
  const stop = watch(readThen);
  load();
  return () => { gone = true; stop(); removeEventListener('keydown', keys); };
}
