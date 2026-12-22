// csviz service worker: the app shell comes from the cache, so the installed app opens at once;
// /api/ answers always come from the server. Bump CACHE when the shell assets change.
const CACHE = 'csviz-v4';
const SHELL = ['/', '/index.html', '/style.css', '/app.js', '/font.woff2', '/manifest.webmanifest',
  '/sigma.min.js', '/graphology.umd.min.js', '/graphology-library.min.js',
  '/icon-192.png', '/icon-512.png'];

self.addEventListener('install', e => {
  e.waitUntil(caches.open(CACHE).then(c => c.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', e => {
  e.waitUntil(caches.keys()
    .then(keys => Promise.all(keys.filter(k => k !== CACHE).map(k => caches.delete(k))))
    .then(() => self.clients.claim()));
});

self.addEventListener('fetch', e => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET' || url.origin !== location.origin || url.pathname.startsWith('/api/')) return;
  // shell: cache first, refresh the copy in the background; open views stay usable offline
  e.respondWith(caches.match(e.request).then(hit => {
    const fresh = fetch(e.request).then(r => {
      if (r.ok) caches.open(CACHE).then(c => c.put(e.request, r.clone()));
      return r;
    }).catch(() => hit);
    return hit || fresh;
  }));
});
