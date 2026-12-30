// Keeps the panel opening with no network. The server writes the version and
// the list of files here, so a new build is a new worker.
const VERSION = '__VERSION__';
const SHELL_FILES = '__SHELL__';

const SHELL = `shell-${VERSION}`;
const PHOTOS = 'photos-v1';
const DATA = 'data-v1'; // written by the page, see js/api.js
const PHOTOS_KEPT = 80;
const PATIENCE = 2500; // a tailnet that is down hangs instead of failing

self.addEventListener('install', (event) => {
  event.waitUntil((async () => {
    const cache = await caches.open(SHELL);
    await cache.addAll(SHELL_FILES.map((url) => new Request(url, { cache: 'reload' })));
    await self.skipWaiting();
  })());
});

self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    const keep = [SHELL, PHOTOS, DATA];
    for (const name of await caches.keys()) {
      if (!keep.includes(name)) await caches.delete(name);
    }
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', (event) => {
  const { request } = event;
  const url = new URL(request.url);
  // Writes never pass here: an answer to the plant is sent now or refused.
  if (request.method !== 'GET' || url.origin !== location.origin) return;
  if (/^\/api\/photos\/\d+$/.test(url.pathname)) {
    event.respondWith(photo(request));
  } else if (!url.pathname.startsWith('/api/')) {
    event.respondWith(shell(request, url));
  }
});

let slowUntil = 0;

async function shell(request, url) {
  const cache = await caches.open(SHELL);
  const saved = await cache.match(request.mode === 'navigate' ? '/' : url.pathname);
  // Once the network let one file down, the rest of the page doesn't wait too.
  if (saved && Date.now() < slowUntil) return saved;
  const fresh = fetch(request);
  if (!saved) return fresh;
  let timer;
  const late = new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('slow')), PATIENCE); });
  try {
    return await Promise.race([fresh, late]);
  } catch {
    fresh.catch(() => {});
    slowUntil = Date.now() + 10_000;
    return saved;
  } finally {
    clearTimeout(timer);
  }
}

// A photo never changes, so the saved one is as good as the server's.
async function photo(request) {
  const cache = await caches.open(PHOTOS);
  const saved = await cache.match(request.url);
  if (saved) return saved;
  const response = await fetch(request);
  if (response.ok) {
    await cache.put(request.url, response.clone());
    const keys = await cache.keys();
    for (const old of keys.slice(0, Math.max(0, keys.length - PHOTOS_KEPT))) await cache.delete(old);
  }
  return response;
}
