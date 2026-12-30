// What the panel knows right now, kept fresh by the event stream.
import { read, Refused } from './api.js';

export const STALE = 10 * 60_000; // the same silence that makes the core complain

export const state = {
  ready: false,
  link: 'connecting', // connecting, live, offline or refused
  at: 0, // when the core last answered
  nodes: new Map(),
  pots: [],
  profiles: new Map(),
  requests: [],
  photo: null,
  pot: null,
};

const listeners = new Set();
let queued = false;

export function watch(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function changed() {
  if (queued) return;
  queued = true;
  queueMicrotask(() => {
    queued = false;
    for (const fn of [...listeners]) fn(state);
  });
}

export function choosePot(id) {
  state.pot = state.pots.find((p) => p.id === id) ?? state.pots[0] ?? null;
  if (state.pot) {
    try { localStorage.setItem('pot', state.pot.id); } catch { /* private window */ }
  }
  changed();
}

export const profile = () => state.profiles.get(state.pot?.profile_id);

// readings of the chosen pot: metric -> { value, ts: Date }.
export function readings() {
  return state.nodes.get(state.pot?.node_id)?.metrics ?? {};
}

export function lastSeen() {
  const seen = state.nodes.get(state.pot?.node_id)?.last_seen;
  return seen ? new Date(seen) : null;
}

export function takeRequest(request) {
  const at = state.requests.findIndex((r) => r.id === request.id);
  if (at >= 0) state.requests[at] = request;
  else state.requests.unshift(request);
  changed();
}

export async function refresh() {
  try {
    const [status, pots, profiles, requests, photos] = await Promise.all([
      read('status', '/api/status'),
      read('pots', '/api/pots'),
      read('profiles', '/api/profiles'),
      read('requests', '/api/requests'),
      read('last-photo', '/api/photos?limit=1'),
    ]);
    const all = [status, pots, profiles, requests, photos];
    state.nodes = new Map(status.data.nodes.map((n) => [n.id, n]));
    state.pots = pots.data.pots;
    state.profiles = new Map(profiles.data.profiles.map((p) => [p.id, p]));
    state.requests = requests.data.requests;
    state.photo = photos.data.photos[0] ?? null;
    state.at = Math.min(...all.map((r) => r.at));
    setLink(all.every((r) => r.live) ? 'live' : 'offline');
    let wanted = state.pot?.id;
    try { wanted ??= Number(localStorage.getItem('pot')); } catch { /* private window */ }
    state.ready = true;
    choosePot(wanted);
  } catch (error) {
    setLink(error instanceof Refused ? 'refused' : 'offline');
  }
}

function setLink(link) {
  state.link = link;
  changed();
}

let stream;

export function follow() {
  stream?.close();
  stream = new EventSource('/api/events');
  const on = (type, fn) => stream.addEventListener(type, (e) => fn(JSON.parse(e.data)));
  // After every reconnection the page asks again for what it may have missed.
  on('ready', refresh);
  on('reading', ({ node_id: id, ts, values }) => {
    const node = state.nodes.get(id) ?? { id, status: 'online', metrics: {} };
    const metrics = { ...node.metrics };
    for (const [metric, value] of Object.entries(values)) metrics[metric] = { value, ts };
    state.nodes.set(id, { ...node, last_seen: ts, metrics });
    state.at = Date.now();
    if (!state.pots.some((p) => p.node_id === id)) refresh();
    changed();
  });
  on('node', ({ id, status }) => {
    const node = state.nodes.get(id);
    if (node) state.nodes.set(id, { ...node, status });
    changed();
  });
  on('request', takeRequest);
  on('photo', (photo) => {
    if (!state.photo || new Date(photo.ts) >= new Date(state.photo.ts)) state.photo = photo;
    changed();
  });
  stream.onerror = () => {
    if (state.link === 'refused') return;
    setLink('offline');
    // The browser gives up by itself when the answer isn't a stream.
    if (stream.readyState === EventSource.CLOSED) setTimeout(follow, 5000);
  };
}

export function start() {
  refresh();
  follow();
  addEventListener('offline', () => setLink('offline'));
  addEventListener('online', follow);
  // A phone freezes the page in the pocket.
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) follow();
  });
  // Readings get old by themselves.
  setInterval(changed, 30_000);
}
