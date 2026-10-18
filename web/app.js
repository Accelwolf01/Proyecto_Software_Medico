// Comprueba el estado del servidor y lo refleja en la página.
// Sin dependencias ni paso de compilación: es JavaScript de navegador.
(function () {
  "use strict";

  var estado = document.getElementById("estado");

  function pintar(clase, texto) {
    estado.className = "estado " + clase;
    estado.textContent = texto;
  }

  fetch("/healthz", { headers: { Accept: "application/json" } })
    .then(function (respuesta) {
      return respuesta.json().then(function (datos) {
        return { ok: respuesta.ok, datos: datos };
      });
    })
    .then(function (resultado) {
      if (resultado.ok && resultado.datos.status === "ok") {
        pintar("estado--ok", "Servidor disponible · versión " + (resultado.datos.version || "dev"));
      } else {
        pintar("estado--falla", "El servidor reporta un problema: " + (resultado.datos.error || "sin detalle"));
      }
    })
    .catch(function () {
      pintar("estado--falla", "No se pudo contactar con el servidor.");
    });
})();
