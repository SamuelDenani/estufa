import { h } from './dom.js';
import { from } from './format.js';
import { refresh, start, state, watch } from './state.js';
import { now } from './now.js';
import { history as historyScreen } from './history.js';
import { photo, photos } from './photos.js';

const screen = document.getElementById('screen');
const link = document.getElementById('link');

const routes = [
  [/^\/$/, now, 'Agora'],
  [/^\/requests\/(\d+)$/, now, 'Agora'],
  [/^\/history$/, historyScreen, 'Histórico'],
  [/^\/photos$/, photos, 'Fotos'],
  [/^\/photos\/(\d+)$/, photo, 'Foto'],
];

let leave = () => {};
let shown = '';

function show(first) {
  const path = location.pathname;
  const route = routes.find(([pattern]) => pattern.test(path));
  const [pattern, draw, title] = route ?? [/^/, lost, 'Página não encontrada'];
  leave();
  const box = h('div', { class: `view view-${draw.name}` });
  screen.replaceChildren(box);
  leave = draw(box, path.match(pattern)[1] && Number(path.match(pattern)[1])) ?? (() => {});
  document.title = title === 'Agora' ? 'Estufa' : `${title}, Estufa`;
  for (const a of document.querySelectorAll('.tabs a')) {
    const home = a.pathname === '/' && draw === now;
    const here = home || (a.pathname !== '/' && path.startsWith(a.pathname));
    if (here) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  }
  if (!first && path !== shown) {
    scrollTo(0, 0);
    screen.focus({ preventScroll: true });
  }
  shown = path;
}

function lost(box) {
  box.append(h('h1', {}, 'Essa tela não existe'), h('p', {}, h('a', { href: '/' }, 'Ver a estufa agora')));
}

export function go(url, replace) {
  if (replace) history.replaceState(null, '', url);
  else history.pushState(null, '', url);
  show();
}

document.addEventListener('click', (event) => {
  const a = event.target.closest?.('a[href]');
  if (!a || event.defaultPrevented || event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  if (a.origin !== location.origin || a.target || a.hash) return;
  event.preventDefault();
  go(a.href, a.href === location.href || a.dataset.replace !== undefined);
});
addEventListener('popstate', () => show());

watch(() => {
  const text = {
    connecting: 'Conectando',
    live: 'Conectado',
    offline: state.at ? `Sem conexão. Dados ${from(new Date(state.at))}` : 'Sem conexão',
    refused: 'Sem acesso',
  }[state.link];
  if (link.textContent !== text) link.textContent = text;
  link.dataset.link = state.link;
  if (state.link === 'refused') {
    leave();
    leave = () => {};
    screen.replaceChildren(h('div', { class: 'view' },
      h('h1', {}, 'Este login não abre o painel'),
      h('p', {}, 'Entre no Tailscale deste aparelho com a conta da estufa e tente de novo.'),
      h('button', { class: 'button', onclick: async () => { await refresh(); if (state.link !== 'refused') show(); } }, 'Tentar de novo')));
  }
});

show(true);
start();
if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => {});
