// Talks to the core. The last good answer of every read stays on the device,
// so the panel opens with no network and says how old it is.
const DATA = 'data-v1';
const PATIENCE = 8000;

export class Offline extends Error {}
export class Refused extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

async function call(path, init = {}) {
  let response;
  try {
    response = await fetch(path, { ...init, signal: AbortSignal.timeout(PATIENCE), cache: 'no-store' });
  } catch (cause) {
    throw new Offline('no answer from the core', { cause });
  }
  if (!response.ok) {
    // What sits in front of the core answers for it when it is down.
    if (response.status >= 502 && response.status <= 504) throw new Offline(`HTTP ${response.status}`);
    const body = await response.json().catch(() => ({}));
    throw new Refused(response.status, body.error ?? `HTTP ${response.status}`);
  }
  return response.status === 204 ? null : response.json();
}

const store = () => ('caches' in window ? caches.open(DATA) : Promise.reject(new Error('no cache here')));

async function keep(key, data) {
  try {
    await (await store()).put(`/saved/${key}`, new Response(JSON.stringify({ at: Date.now(), data })));
  } catch { /* the panel works without it, only not offline */ }
}

async function saved(key) {
  try {
    const hit = await (await store()).match(`/saved/${key}`);
    return hit ? await hit.json() : null;
  } catch {
    return null;
  }
}

// read answers { data, at, live }. Offline it falls back to the saved answer
// and throws only when there is none.
export async function read(key, path) {
  try {
    const data = await call(path);
    keep(key, data);
    return { data, at: Date.now(), live: true };
  } catch (error) {
    if (!(error instanceof Offline)) throw error;
    const old = await saved(key);
    if (!old) throw error;
    return { ...old, live: false };
  }
}

const json = { 'Content-Type': 'application/json' };

// Writes go out once, now. There is no queue: a command for something real is
// refused while the core is out of reach.
export const answer = (id, verb) => call(`/api/requests/${id}/${verb}`, { method: 'POST' });

export const setProfile = (pot, profile) =>
  call(`/api/pots/${pot}/profile`, { method: 'PUT', headers: json, body: JSON.stringify({ profile_id: profile }) });
