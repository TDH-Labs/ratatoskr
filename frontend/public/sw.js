/*
 * Ratatoskr service worker.
 *
 * Goals: make the app installable and resilient offline WITHOUT ever serving
 * stale network state. Strategy by request type:
 *   - /api/*            : network-only, never cached (live mesh state).
 *   - /_next/static/*,
 *     icons, fonts      : cache-first (content-hashed / immutable assets).
 *   - navigations (HTML): network-first, fall back to cache, then the app shell.
 *
 * Bump CACHE_VERSION to invalidate old caches on the next activation.
 */
const CACHE_VERSION = 'ratatoskr-v1';
const SHELL_URL = '/';

self.addEventListener('install', (event) => {
  // Warm the shell so the first offline navigation has something to render.
  event.waitUntil(
    caches.open(CACHE_VERSION).then((cache) => cache.add(SHELL_URL)).catch(() => {})
  );
  self.skipWaiting();
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(keys.filter((k) => k !== CACHE_VERSION).map((k) => caches.delete(k)))
      )
      .then(() => self.clients.claim())
  );
});

function isStaticAsset(url) {
  return (
    url.pathname.startsWith('/_next/static/') ||
    url.pathname.startsWith('/icons/') ||
    /\.(?:js|css|woff2?|ttf|png|jpg|jpeg|gif|svg|webp|ico)$/.test(url.pathname)
  );
}

self.addEventListener('fetch', (event) => {
  const { request } = event;

  // Only handle GET; let the network deal with everything else.
  if (request.method !== 'GET') return;

  const url = new URL(request.url);

  // Never touch cross-origin or API traffic — pass straight through.
  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith('/api/')) return;

  // Cache-first for immutable static assets.
  if (isStaticAsset(url)) {
    event.respondWith(
      caches.match(request).then(
        (cached) =>
          cached ||
          fetch(request).then((response) => {
            const copy = response.clone();
            caches.open(CACHE_VERSION).then((cache) => cache.put(request, copy));
            return response;
          })
      )
    );
    return;
  }

  // Network-first for navigations / HTML, with cache + shell fallback offline.
  if (request.mode === 'navigate' || request.headers.get('accept')?.includes('text/html')) {
    event.respondWith(
      fetch(request)
        .then((response) => {
          const copy = response.clone();
          caches.open(CACHE_VERSION).then((cache) => cache.put(request, copy));
          return response;
        })
        .catch(() =>
          caches.match(request).then((cached) => cached || caches.match(SHELL_URL))
        )
    );
  }
});
