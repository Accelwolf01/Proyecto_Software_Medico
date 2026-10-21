// Service Worker para cachear el app shell (T7.4)
// Permite que la interfaz funcione offline para navegación y assets estáticos.

const CACHE_NAME = 'consultorios-v1';
const ASSETS = [
  '/',
  '/app.js',
  '/style.css'
];

// Instalar: cachear assets estáticos
self.addEventListener('install', function (event) {
  event.waitUntil(
    caches.open(CACHE_NAME).then(function (cache) {
      return cache.addAll(ASSETS);
    })
  );
  self.skipWaiting();
});

// Activar: limpiar cachés antiguos
self.addEventListener('activate', function (event) {
  event.waitUntil(
    caches.keys().then(function (keys) {
      return Promise.all(
        keys.filter(function (key) { return key !== CACHE_NAME; })
          .map(function (key) { return caches.delete(key); })
      )
    })
  );
  self.clients.claim();
});

// Fetch: estrategia cache-first para assets, network-first para API
self.addEventListener('fetch', function (event) {
  var url = new URL(event.request.url);

  // Solo mismo origen
  if (url.origin !== location.origin) { return; }

  // API: network-first (no cachear respuestas de API)
  if (url.pathname.startsWith('/api/')) {
    event.respondWith(
      fetch(event.request).catch(function () {
        return caches.match(event.request);
      })
    );
    return;
  }

  // Assets estáticos: cache-first
  event.respondWith(
    caches.match(event.request).then(function (cached) {
      if (cached) { return cached; }
      return fetch(event.request).then(function (response) {
        if (response.ok) {
          var copy = response.clone();
          caches.open(CACHE_NAME).then(function (cache) {
            cache.put(event.request, copy);
          });
        }
        return response;
      });
    })
  );
});

// Mensaje para forzar actualización
self.addEventListener('message', function (event) {
  if (event.data === 'skipWaiting') {
    self.skipWaiting();
  }
});