// Service Worker para el cascarón de la interfaz (T7.4).
//
// Reglas que no se negocian:
//  - Solo se interceptan lecturas (GET). Un POST nunca se sirve desde la
//    caché: la respuesta de la API tiene que venir del servidor o fallar.
//  - El documento de la aplicación se pide primero a la red. La copia en
//    caché sirve para arrancar sin conexión, no para quedarse con una versión
//    vieja de la interfaz después de una actualización.
//  - La caché lleva versión en el nombre. Al activarse una nueva se borran las
//    anteriores, que es lo que impide que un despliegue nuevo quede tapado por
//    un cascarón viejo.

const CACHE_NAME = 'consultorios-v10';
const CACHE_SHELL = ['/', '/app.js', '/style.css'];

self.addEventListener('install', function (event) {
  event.waitUntil(
    caches.open(CACHE_NAME)
      .then(function (cache) { return cache.addAll(CACHE_SHELL); })
      .then(function () { return self.skipWaiting(); })
  );
});

self.addEventListener('activate', function (event) {
  event.waitUntil(
    caches.keys()
      .then(function (claves) {
        return Promise.all(
          claves
            .filter(function (clave) { return clave !== CACHE_NAME; })
            .map(function (clave) { return caches.delete(clave); })
        );
      })
      .then(function () { return self.clients.claim(); })
  );
});

self.addEventListener('fetch', function (event) {
  const pedido = event.request;

  // Las escrituras van directo a la red, sin pasar por la caché.
  if (pedido.method !== 'GET') { return; }

  const url = new URL(pedido.url);
  if (url.origin !== location.origin) { return; }

  // La API nunca se cachea. Si no hay red, se responde un error en JSON para
  // que la interfaz pueda decir qué pasó, en lugar de recibir HTML.
  if (url.pathname.startsWith('/api/')) {
    event.respondWith(
      fetch(pedido).catch(function () {
        return new Response(
          JSON.stringify({ error: 'Sin conexión con el servidor' }),
          { status: 503, headers: { 'Content-Type': 'application/json; charset=utf-8' } }
        );
      })
    );
    return;
  }

  // Documento: red primero, caché solo como respaldo sin conexión.
  if (pedido.mode === 'navigate') {
    event.respondWith(
      fetch(pedido)
        .then(function (respuesta) {
          if (respuesta.ok) { guardar(pedido, respuesta.clone()); }
          return respuesta;
        })
        .catch(function () { return caches.match('/'); })
    );
    return;
  }

  // Estáticos: caché primero, con la red como respaldo.
  event.respondWith(
    caches.match(pedido).then(function (enCache) {
      if (enCache) { return enCache; }
      return fetch(pedido).then(function (respuesta) {
        if (respuesta.ok) { guardar(pedido, respuesta.clone()); }
        return respuesta;
      });
    })
  );
});

function guardar(pedido, respuesta) {
  caches.open(CACHE_NAME).then(function (cache) { cache.put(pedido, respuesta); });
}

self.addEventListener('message', function (event) {
  if (event.data === 'skipWaiting') { self.skipWaiting(); }
});
