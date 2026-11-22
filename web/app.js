// Interfaz del sistema de consultorios. Sin dependencias ni paso de compilación:
  // es JavaScript de navegador que habla con la API del servidor.
  //
  // La interfaz oculta lo que el usuario no puede usar, pero la decisión real
  // siempre la toma el servidor: esconder un botón no es un control de seguridad.
  // La navegación también la decide el servidor: las pestañas salen del módulo de
  // identidad, no de una lista fija en el cliente.
  (function () {
    "use strict";

    var $ = function (id) { return document.getElementById(id); };

    // --- Cola offline persistente (IndexedDB) ---

    var DB_NAME = "consultorios_offline";
    var DB_VERSION = 1;
    var STORE_NAME = "mutations";

    var dbPromise = null;

    function abrirDB() {
      if (dbPromise) { return dbPromise; }
      dbPromise = new Promise(function (resolve, reject) {
        if (!window.indexedDB) {
          resolve(null); // IndexedDB no disponible
          return;
        }
        var req = indexedDB.open(DB_NAME, DB_VERSION);
        req.onupgradeneeded = function (e) {
          var db = e.target.result;
          if (!db.objectStoreNames.contains(STORE_NAME)) {
            var store = db.createObjectStore(STORE_NAME, { keyPath: "id", autoIncrement: true });
            store.createIndex("timestamp", "timestamp", { unique: false });
            store.createIndex("dedupKey", "dedupKey", { unique: false });
          }
        };
        req.onsuccess = function (e) { resolve(e.target.result); };
        req.onerror = function () { resolve(null); };
      });
      return dbPromise;
    }

    function guardarEnCola(metodo, ruta, cuerpo, dedupKey) {
      return abrirDB().then(function (db) {
        if (!db) { return Promise.resolve(); }
        return new Promise(function (resolve, reject) {
          var tx = db.transaction(STORE_NAME, "readwrite");
          var store = tx.objectStore(STORE_NAME);
          var item = {
            metodo: metodo,
            ruta: ruta,
            cuerpo: cuerpo,
            dedupKey: dedupKey || null,
            timestamp: Date.now(),
            reintentos: 0
          };
          var req = store.add(item);
          req.onsuccess = function () { resolve(); };
          req.onerror = function () { resolve(); }; // no bloquear si falla
        });
      });
    }

    function leerCola() {
      return abrirDB().then(function (db) {
        if (!db) { return Promise.resolve([]); }
        return new Promise(function (resolve, reject) {
          var tx = db.transaction(STORE_NAME, "readonly");
          var store = tx.objectStore(STORE_NAME);
          var req = store.getAll();
          req.onsuccess = function () { resolve(req.result || []); };
          req.onerror = function () { resolve([]); };
        });
      });
    }

    function eliminarDeCola(id) {
      return abrirDB().then(function (db) {
        if (!db) { return Promise.resolve(); }
        return new Promise(function (resolve, reject) {
          var tx = db.transaction(STORE_NAME, "readwrite");
          var store = tx.objectStore(STORE_NAME);
          var req = store.delete(id);
          req.onsuccess = function () { resolve(); };
          req.onerror = function () { resolve(); };
        });
      });
    }

    function incrementarReintentos(id) {
      return abrirDB().then(function (db) {
        if (!db) { return Promise.resolve(); }
        return new Promise(function (resolve, reject) {
          var tx = db.transaction(STORE_NAME, "readwrite");
          var store = tx.objectStore(STORE_NAME);
          var reqGet = store.get(id);
          reqGet.onsuccess = function () {
            var item = reqGet.result;
            if (item) {
              item.reintentos = (item.reintentos || 0) + 1;
              var reqPut = store.put(item);
              reqPut.onsuccess = function () { resolve(); };
              reqPut.onerror = function () { resolve(); };
            } else { resolve(); }
          };
          reqGet.onerror = function () { resolve(); };
        });
      });
    }

    // --- Estado de conectividad ---

    var conectado = true;
    var reintentando = false;
    var procesandoCola = false;

    function actualizarEstadoConexion(estado) {
      if (conectado === estado) { return; }
      conectado = estado;
      var indicador = $("indicador-conexion");
      if (!indicador) { return; }
      if (conectado) {
        indicador.textContent = "Conectado";
        indicador.className = "indicador-conexion conectado";
        document.body.classList.remove("offline");
        // Procesar cola pendiente
        if (!procesandoCola) { procesarColaOffline(); }
      } else {
        indicador.textContent = "Sin conexión — reintentando…";
        indicador.className = "indicador-conexion desconectado";
        document.body.classList.add("offline");
      }
      actualizarBadgeCola();
    }

    function actualizarBadgeCola() {
      var badge = $("badge-cola");
      if (!badge) { return; }
      leerCola().then(function (cola) {
        badge.textContent = cola.length > 0 ? cola.length : "";
        badge.style.display = cola.length > 0 ? "inline-flex" : "none";
      });
    }

    // Backoff exponencial: 1s, 2s, 4s, 8s, 16s, max 30s
    function backoffMs(reintentos) {
      var base = 1000;
      var max = 30000;
      var ms = Math.min(base * Math.pow(2, reintentos), max);
      // Jitter ±20%
      return ms * (0.8 + Math.random() * 0.4);
    }

    function procesarColaOffline() {
      if (procesandoCola || !conectado) { return; }
      procesandoCola = true;

      leerCola().then(function (cola) {
        if (cola.length === 0) {
          procesandoCola = false;
          actualizarBadgeCola();
          return;
        }

        // Procesar en orden FIFO
        function procesarSiguiente(indice) {
          if (indice >= cola.length || !conectado) {
            procesandoCola = false;
            actualizarBadgeCola();
            return;
          }
          var item = cola[indice];
          var maxReintentos = 10;

          fetch(item.ruta, {
            method: item.metodo,
            headers: { Accept: "application/json", "Content-Type": "application/json" },
            credentials: "same-origin",
            body: item.cuerpo ? JSON.stringify(item.cuerpo) : undefined
          }).then(function (resp) {
            if (resp.ok || resp.status === 409 || resp.status === 422) {
              // Éxito o error de validación (no reintentar)
              eliminarDeCola(item.id).then(function () { procesarSiguiente(indice + 1); });
            } else if (resp.status >= 500 || resp.status === 0) {
              // Error de servidor o red -> reintentar con backoff
              if ((item.reintentos || 0) < maxReintentos) {
                incrementarReintentos(item.id).then(function () {
                  setTimeout(function () { procesarSiguiente(indice); }, backoffMs(item.reintentos || 0));
                });
              } else {
                // Max reintentos -> dejar en cola, seguir con siguiente
                procesarSiguiente(indice + 1);
              }
            } else {
              // 4xx que no es 409/422 -> no reintentar
              eliminarDeCola(item.id).then(function () { procesarSiguiente(indice + 1); });
            }
          }).catch(function () {
            // Error de red
            if ((item.reintentos || 0) < maxReintentos) {
              incrementarReintentos(item.id).then(function () {
                setTimeout(function () { procesarSiguiente(indice); }, backoffMs(item.reintentos || 0));
              });
            } else {
              procesarSiguiente(indice + 1);
            }
          });
        }

        procesarSiguiente(0);
      });
    }

    // Wrapper para peticiones mutantes que encola si está offline
    function pedirMutante(metodo, ruta, cuerpo, dedupKey) {
      return new Promise(function (resolve, reject) {
        if (!conectado) {
          // Encolar y resolver con estado "encolado"
          guardarEnCola(metodo, ruta, cuerpo, dedupKey).then(function () {
            actualizarBadgeCola();
            resolve({ ok: false, estado: 0, datos: { error: "Sin conexión: acción encolada para reintentar", encolado: true } });
          });
          return;
        }

        var opciones = { method: metodo, headers: { Accept: "application/json", "Content-Type": "application/json" }, credentials: "same-origin" };
        if (cuerpo !== undefined) { opciones.body = JSON.stringify(cuerpo); }

        fetch(ruta, opciones).then(function (respuesta) {
          actualizarEstadoConexion(true);
          if (respuesta.status === 204) {
            resolve({ ok: respuesta.ok, estado: respuesta.status, datos: {} });
            return;
          }
          return respuesta.json().then(
            function (datos) { resolve({ ok: respuesta.ok, estado: respuesta.status, datos: datos }); },
            function () { resolve({ ok: respuesta.ok, estado: respuesta.status, datos: {} }); }
          );
        }).catch(function (err) {
          actualizarEstadoConexion(false);
          // Si falla por red, encolar y reintentar luego
          if (err instanceof TypeError && err.message.includes("fetch")) {
            guardarEnCola(metodo, ruta, cuerpo, dedupKey).then(function () {
              actualizarBadgeCola();
              resolve({ ok: false, estado: 0, datos: { error: "Sin conexión: acción encolada", encolado: true } });
            });
          } else {
            resolve({ ok: false, estado: 0, datos: { error: err.message } });
          }
        });
      });
    }

    function pedir(metodo, ruta, cuerpo) {
      // GET y otros no mutantes: no encolan, solo reportan error
      var opciones = { method: metodo, headers: { Accept: "application/json" }, credentials: "same-origin" };
      if (cuerpo !== undefined) {
        opciones.headers["Content-Type"] = "application/json";
        opciones.body = JSON.stringify(cuerpo);
      }
      return fetch(ruta, opciones).then(function (respuesta) {
        actualizarEstadoConexion(true);
        if (respuesta.status === 204) {
          return { ok: respuesta.ok, estado: respuesta.status, datos: {} };
        }
        return respuesta.json().then(
          function (datos) { return { ok: respuesta.ok, estado: respuesta.status, datos: datos }; },
          function () { return respuestaNoJSON(respuesta.status); }
        );
      }).catch(function (err) {
        actualizarEstadoConexion(false);
        return { ok: false, estado: 0, datos: { error: "Sin conexión: " + err.message } };
      });
    }

    // Una respuesta que no es JSON casi nunca viene del servidor de la API:
    // suele ser una página vieja servida por el service worker. Se informa el
    // código real en lugar de devolver un objeto vacío que el formulario no
    // puede explicar.
    function respuestaNoJSON(estado) {
      return {
        ok: false,
        estado: estado,
        datos: {
          error: "El servidor respondió algo distinto de JSON (HTTP " + estado + "). " +
            "Si el sistema se acaba de actualizar, recargue con Ctrl+Shift+R."
        }
      };
    }

    // Exponer para UI
    window.OfflineQueue = {
      leerCola: leerCola,
      procesarCola: procesarColaOffline,
      actualizarBadge: actualizarBadgeCola
    };

  // enviarArchivo sube un formulario multipart (por ejemplo, un adjunto). No fija
  // Content-Type: el navegador lo arma con el delimitador del formulario. Devuelve
  // la misma forma que pedir() para que el manejo del resultado sea idéntico.
  function enviarArchivo(ruta, datos) {
    return fetch(ruta, { method: "POST", body: datos, credentials: "same-origin", headers: { Accept: "application/json" } })
      .then(function (respuesta) {
        actualizarEstadoConexion(true);
        if (respuesta.status === 204) {
          return { ok: respuesta.ok, estado: respuesta.status, datos: {} };
        }
        return respuesta.json().then(
          function (cuerpo) { return { ok: respuesta.ok, estado: respuesta.status, datos: cuerpo }; },
          function () { return respuestaNoJSON(respuesta.status); }
        );
      }).catch(function (err) {
        actualizarEstadoConexion(false);
        return { ok: false, estado: 0, datos: { error: "Sin conexión: " + err.message } };
      });
  }

  // TAMANO_ADJUNTO espeja el tope del servidor (25 MiB). La comprobación en el
  // cliente es solo una ayuda: la decisión real la toma el servidor.
  var TAMANO_ADJUNTO = 25 * 1024 * 1024;

  // --- Utilidades de pantalla -------------------------------------------

  function mostrar(idVista) {
    ["vista-carga", "vista-setup", "vista-login", "vista-bloqueo", "vista-app"].forEach(function (id) {
      $(id).classList.toggle("oculto", id !== idVista);
    });
    // La aplicación usa más ancho que las pantallas de acceso; el cuerpo se
    // alinea arriba para no dejar la barra de secciones flotando en el centro.
    document.body.classList.toggle("app-abierta", idVista === "vista-app");
  }

  function aviso(formulario, mensaje) {
    var destino = document.querySelector('[data-error="' + formulario + '"]');
    if (destino) { destino.textContent = mensaje || ""; }
  }

  function limpiarNodo(nodo) {
    while (nodo.firstChild) { nodo.removeChild(nodo.firstChild); }
  }

  // Los paneles se abren sobre la sección activa. Antes de abrir uno nuevo se
  // retira el anterior de la misma clase para que una acción repetida no los
  // apile uno debajo del otro.
  function limpiarPaneles(clase) {
    var previos = document.querySelectorAll("#contenido ." + clase);
    Array.prototype.forEach.call(previos, function (nodo) { nodo.remove(); });
  }

  function texto(etiqueta, contenido, clase) {
    var el = document.createElement(etiqueta);
    if (contenido !== undefined) { el.textContent = contenido; }
    if (clase) { el.className = clase; }
    return el;
  }

  function boton(etiqueta, clase, accion) {
    var el = texto("button", etiqueta, clase);
    el.type = "button";
    el.addEventListener("click", accion);
    return el;
  }

  // Lee un formulario y devuelve un objeto con sus campos.
  function leer(formulario) {
    var salida = {};
    Array.prototype.forEach.call(formulario.elements, function (campo) {
      if (!campo.name) { return; }
      if (campo.type === "checkbox") { salida[campo.name] = campo.checked; }
      else { salida[campo.name] = campo.value; }
    });
    return salida;
  }

  function fecha(valor) {
    if (!valor) { return ""; }
    var d = new Date(valor);
    return isNaN(d.getTime()) ? String(valor) : d.toLocaleString("es");
  }

  function recortar(valor, largo) {
    if (!valor) { return ""; }
    return valor.length > largo ? valor.slice(0, largo) + "…" : valor;
  }

  function formatoBytes(valor) {
    var bytes = Number(valor) || 0;
    if (bytes < 1024) { return bytes + " B"; }
    if (bytes < 1024 * 1024) { return (bytes / 1024).toFixed(1) + " KB"; }
    return (bytes / (1024 * 1024)).toFixed(1) + " MB";
  }

  // OPCIONES_LEGAL_BASIS son las cuatro bases legales de los causahabientes. El
  // servidor valida que estén en un conjunto cerrado; la UI solo las expone.
  // La primera opción es un placeholder deshabilitado: obliga al usuario a elegir
  // una real antes de enviar (evita 409 por campo vacío).
  var OPCIONES_LEGAL_BASIS =
    '<option value="" disabled selected>—</option>' +
    '<option value="conyuge">Cónyuge</option>' +
    '<option value="companero_permanente">Compañero/a permanente</option>' +
    '<option value="heredero">Heredero(a)</option>' +
    '<option value="familiar">Familiar</option>';

  // SUPERFICIES_ODONTOGRAMA son las cinco superficies canónicas del catálogo
  // tooth_surface. El servidor valida contra esa tabla; la UI solo las expone.
  var SUPERFICIES_ODONTOGRAMA = [
    { key: "occlusal", label: "Oclusal" },
    { key: "mesial", label: "Mesial" },
    { key: "distal", label: "Distal" },
    { key: "facial", label: "Facial" },
    { key: "lingual", label: "Lingual" }
  ];

  // fechaDia muestra una fecha YYYY-MM-DD como DD/MM/YYYY sin reparsearla en UTC.
  function fechaDia(valor) {
    if (!valor) { return ""; }
    var partes = String(valor).slice(0, 10).split("-");
    return partes.length === 3 ? partes[2] + "/" + partes[1] + "/" + partes[0] : String(valor);
  }

  // edad devuelve los años cumplidos a partir de la fecha de nacimiento. Se usa
  // junto al nombre porque dos pacientes pueden llamarse igual.
  function edad(valor) {
    if (!valor) { return ""; }
    var nace = new Date(String(valor).slice(0, 10) + "T00:00:00");
    if (isNaN(nace.getTime())) { return ""; }
    var hoy = new Date();
    var años = hoy.getFullYear() - nace.getFullYear();
    var mes = hoy.getMonth() - nace.getMonth();
    if (mes < 0 || (mes === 0 && hoy.getDate() < nace.getDate())) { años--; }
    return años >= 0 ? años + (años === 1 ? " año" : " años") : "";
  }

  function etiquetaPaciente(paciente) {
    var partes = [paciente.full_name];
    var años = edad(paciente.birth_date);
    if (años) { partes.push(años); }
    if (paciente.document_number) { partes.push(paciente.document_number); }
    return partes.join(" · ");
  }

  // --- Estado en memoria -------------------------------------------------

  var sesion = { usuario: null, permisos: [], navegacion: [] };
  var odontologiaHabilitada = false; // se actualiza al cargar especialidades

  function puede(clave) {
    return sesion.permisos.indexOf(clave) !== -1;
  }

  // La inicial del avatar: la primera letra del nombre, sin importar cómo esté
  // escrito. Sin nombre no se inventa una letra.
  function inicialDe(nombre) {
    var limpio = (nombre || "").trim();
    return limpio ? limpio.charAt(0).toUpperCase() : "";
  }

  // --- Arranque ----------------------------------------------------------

  function iniciar() {
    // Registrar Service Worker para offline (T7.4)
    if ('serviceWorker' in navigator) {
      navigator.serviceWorker.register('/sw.js').then(function (reg) {
        reg.addEventListener('updatefound', function () {
          var newWorker = reg.installing;
          newWorker.addEventListener('statechange', function () {
            if (newWorker.state === 'installed' && navigator.serviceWorker.controller) {
              // Hay una nueva versión disponible
              var aviso = document.createElement('div');
              aviso.className = 'sw-actualizando';
              aviso.textContent = 'Nueva versión disponible. Recargando…';
              document.body.appendChild(aviso);
              setTimeout(function () { window.location.reload(); }, 2000);
            }
          });
        });
      }).catch(function (err) {
        console.warn('Service Worker no registrado:', err);
      });
    }

    pedir("GET", "/api/setup/status").then(function (r) {
      if (r.datos.setup_required) {
        reiniciarSetup();
        mostrar("vista-setup");
        return;
      }
      pedir("GET", "/api/me").then(function (me) {
        if (!me.ok) { mostrar("vista-login"); return; }
        entrar(me.datos);
        if (me.datos.locked) { mostrarBloqueo(); }
      });
    });
  }

  // --- Asistente de configuración inicial (T9.3, T7.1) -------------------
  //
  // El primer arranque pregunta qué hace este equipo: servidor o puesto de
  // trabajo. El modo servidor pide los datos del administrador; el modo puesto
  // busca el servidor en la red y se empareja con su clave.
  //
  // Antes de esto el asistente solo sabía crear un servidor, así que un equipo
  // cliente no tenía forma de configurarse.

  var setup = { modo: null, resultado: null };

  var PANELES_SETUP = ["modo", "servidor", "cliente", "fin"];

  function panelSetup(cual) {
    PANELES_SETUP.forEach(function (nombre) {
      var panel = document.querySelector('#form-setup .panel[data-panel="' + nombre + '"]');
      if (panel) { panel.classList.toggle("active", nombre === cual); }
    });
  }

  function elegirModo(cual) {
    setup.modo = cual;
    aviso("form-setup", "");
    aviso("setup-cliente", "");
    panelSetup(cual);
  }

  function reiniciarSetup() {
    setup.modo = null;
    setup.resultado = null;
    var formulario = $("form-setup");
    if (formulario) { formulario.reset(); }
    if ($("setup-cuentas")) { $("setup-cuentas").textContent = ""; }
    $("setup-cuentas-bloque").classList.add("oculto");
    $("setup-clave-bloque").classList.add("oculto");
    $("setup-servidores").textContent = "";
    $("setup-emparejar").disabled = false;
    $("setup-emparejar").textContent = "Emparejar este equipo";
    $("setup-finalizar").disabled = false;
    $("setup-finalizar").textContent = "Crear servidor";
    aviso("form-setup", "");
    aviso("setup-cliente", "");
    panelSetup("modo");
  }

  function valoresSetup() {
    var salida = {};
    Array.prototype.forEach.call($("form-setup").elements, function (campo) {
      if (!campo.name) { return; }
      salida[campo.name] = campo.value.trim();
    });
    return salida;
  }

  function validarServidor(valores) {
    aviso("form-setup", "");
    if (!valores.full_name) {
      aviso("form-setup", "El nombre completo es obligatorio.");
      return false;
    }
    if (!/^[A-Za-z0-9._-]+$/.test(valores.username)) {
      aviso("form-setup", "El usuario solo admite letras, números, punto, guion y guion bajo.");
      return false;
    }
    if (valores.password.length < 8) {
      aviso("form-setup", "La contraseña necesita al menos 8 caracteres.");
      return false;
    }
    if (valores.password !== valores.password_confirm) {
      aviso("form-setup", "Las dos contraseñas no coinciden.");
      return false;
    }
    return true;
  }

  function enviarSetup() {
    var valores = valoresSetup();
    if (!validarServidor(valores)) { return; }

    // Valores fijos: servidor, perfil médico general, demo ON (solo padrón)
    var cuerpo = {
      mode: "server",
      profile: "medical",
      full_name: valores.full_name,
      username: valores.username,
      password: valores.password,
      demo: true
    };

    var boton = $("setup-finalizar");
    boton.disabled = true;
    boton.textContent = "Configurando…";
    pedir("POST", "/api/setup", cuerpo).then(function (r) {
      boton.disabled = false;
      boton.textContent = "Crear servidor";
      if (!r.ok) {
        aviso("form-setup", r.datos.error || "No se pudo completar la configuración.");
        return;
      }
      mostrarFinSetup(r.datos, "server");
    });
  }

  // --- Emparejamiento del puesto de trabajo ------------------------------

  function buscarServidores() {
    var boton = $("setup-buscar-servidores");
    var lista = $("setup-servidores");
    boton.disabled = true;
    boton.textContent = "Buscando…";
    limpiarNodo(lista);
    lista.appendChild(texto("p", "Consultando la red local. Puede tardar unos segundos.", "subtitle"));

    pedir("GET", "/api/discovery/servers").then(function (r) {
      boton.disabled = false;
      boton.textContent = "Buscar en la red";
      limpiarNodo(lista);
      if (!r.ok) {
        lista.appendChild(texto("p", r.datos.error || "No se pudo buscar en la red.", "aviso aviso--error"));
        return;
      }
      var servidores = (r.datos && r.datos.servers) || [];
      if (!servidores.length) {
        lista.appendChild(texto("p", "No apareció ningún servidor. Escribí la dirección a mano.", "subtitle"));
        return;
      }
      servidores.forEach(function (servidor) {
        var opcion = document.createElement("button");
        opcion.type = "button";
        opcion.className = "servidor-encontrado";
        opcion.appendChild(texto("strong", servidor.address));
        if (servidor.version) {
          opcion.appendChild(texto("span", "versión " + servidor.version, "subtitle"));
        }
        opcion.addEventListener("click", function () {
          $("setup-direccion").value = servidor.address;
          $("setup-clave-servidor").focus();
        });
        lista.appendChild(opcion);
      });
    });
  }

  function emparejar() {
    var direccion = $("setup-direccion").value.trim();
    var clave = $("setup-clave-servidor").value.trim();
    aviso("setup-cliente", "");

    if (!direccion) {
      aviso("setup-cliente", "Escribí la dirección del servidor o elegí uno de la lista.");
      return;
    }
    if (!clave) {
      aviso("setup-cliente", "Falta la clave del servidor. La muestra el servidor al terminar su configuración.");
      return;
    }

    var boton = $("setup-emparejar");
    boton.disabled = true;
    boton.textContent = "Emparejando…";
    pedir("POST", "/api/setup", {
      mode: "client",
      server_address: direccion,
      server_key: clave
    }).then(function (r) {
      boton.disabled = false;
      boton.textContent = "Emparejar este equipo";
      if (!r.ok) {
        aviso("setup-cliente", r.datos.error || "No se pudo emparejar con el servidor.");
        return;
      }
      confiarEnCertificado(r.datos);
    });
  }

  // El servidor usa una CA propia. Sin instalarla, el navegador del puesto
  // muestra la pantalla de "sitio no seguro" y nadie en el consultorio sabe
  // atravesarla. Se instala en el almacén del usuario, que no pide elevación.
  function confiarEnCertificado(datos) {
    pedir("POST", "/api/setup/client/trust", {}).then(function (r) {
      var confiable = r.ok && r.datos && r.datos.trusted;
      mostrarFinSetup(datos, "client", confiable);
    });
  }

  function mostrarFinSetup(datos, modo, certificadoConfiable) {
    setup.resultado = datos;

    if (modo === "client") {
      $("setup-fin-titulo").textContent = "Equipo emparejado";
      var textoCliente = "Este puesto ya trabaja contra " + datos.server_address + ".";
      textoCliente += certificadoConfiable
        ? " El certificado del servidor quedó instalado en este usuario: el navegador no va a pedir excepciones."
        : " No se pudo instalar el certificado del servidor; la primera vez el navegador va a pedir aceptar la conexión.";
      textoCliente += " Cerrá esta ventana: el acceso directo abre el sistema en el navegador.";
      $("setup-fin-texto").textContent = textoCliente;
      $("setup-clave-bloque").classList.add("oculto");
      $("setup-cuentas-bloque").classList.add("oculto");
      $("setup-entrar").textContent = "Abrir el sistema ahora";
      panelSetup("fin");
      return;
    }

    $("setup-fin-titulo").textContent = "Configuración completada";
    var texto = "El servidor está listo y ya tiene su cuenta de administrador.";
    if (datos.demo_patients) {
      texto += " Se cargaron " + datos.demo_patients + " pacientes de demostración en el padrón (sin historia clínica).";
    }
    if (datos.warnings && datos.warnings.length) {
      texto += " " + datos.warnings.join(" ");
    }
    $("setup-fin-texto").textContent = texto;
    $("setup-clave-bloque").classList.toggle("oculto", !datos.machine_key);
    $("setup-clave-servidor-valor").textContent = datos.machine_key || "";
    pintarCuentasSetup(datos.accounts || []);
    $("setup-entrar").textContent = "Empezar a usar el sistema";
    panelSetup("fin");
  }

  // pintarCuentasSetup muestra una sola vez las contraseñas de las cuentas
  // genéricas. Se arma con nodos y textContent: los datos vienen del servidor y
  // no se interpretan como HTML.
  function pintarCuentasSetup(cuentas) {
    var bloque = $("setup-cuentas-bloque");
    var lista = $("setup-cuentas");
    lista.textContent = "";
    var visibles = cuentas.filter(function (cuenta) { return cuenta && cuenta.password; });
    if (!visibles.length) {
      bloque.classList.add("oculto");
      return;
    }
    visibles.forEach(function (cuenta) {
      var fila = document.createElement("div");
      fila.className = "cuenta-inicial";

      var usuario = document.createElement("strong");
      usuario.textContent = cuenta.username;
      fila.appendChild(usuario);

      var rol = document.createElement("span");
      rol.className = "rol";
      rol.textContent = cuenta.role || "";
      fila.appendChild(rol);

      var clave = document.createElement("code");
      clave.className = "clave";
      clave.textContent = cuenta.password;
      fila.appendChild(clave);

      lista.appendChild(fila);
    });
    bloque.classList.remove("oculto");
  }

  $("setup-modo-servidor").addEventListener("click", function () { elegirModo("servidor"); });
  $("setup-modo-cliente").addEventListener("click", function () { elegirModo("cliente"); });
  $("setup-volver-servidor").addEventListener("click", function () { elegirModo("modo"); });
  $("setup-volver-cliente").addEventListener("click", function () { elegirModo("modo"); });
  $("setup-buscar-servidores").addEventListener("click", buscarServidores);
  $("setup-emparejar").addEventListener("click", emparejar);

  // Formulario de setup: envío directo (sin pasos intermedios)
  $("form-setup").addEventListener("submit", function (evento) {
    evento.preventDefault();
    if (setup.resultado !== null) { return; }
    if (setup.modo !== "servidor") { return; }
    enviarSetup();
  });

  $("setup-entrar").addEventListener("click", function () {
    if (!setup.resultado) { return; }
    // En un puesto, "entrar" es abrir el sistema del servidor: la sesión vive
    // allá, no en este equipo.
    if (setup.modo === "cliente") {
      window.location.href = setup.resultado.server_address;
      return;
    }
    entrar(setup.resultado);
  });

  $("setup-copiar-clave").addEventListener("click", function () {
    var clave = $("setup-clave-servidor-valor").textContent;
    if (!navigator.clipboard) { return; }
    navigator.clipboard.writeText(clave).then(function () {
      $("setup-copiar-clave").textContent = "Copiada";
    });
  });

  // --- Apariencia ---------------------------------------------------------
  //
  // El tema es una preferencia del puesto, no de la cuenta: se guarda en el
  // navegador y no viaja al servidor. «Auto» sigue al sistema operativo y se
  // vuelve a resolver si el sistema cambia mientras la aplicación está abierta.

  var TEMAS = ["auto", "claro", "oscuro"];
  var ETIQUETAS_TEMA = { auto: "Auto", claro: "Claro", oscuro: "Oscuro" };

  function temaElegido() {
    try {
      var valor = localStorage.getItem("consultorios.tema");
      return TEMAS.indexOf(valor) >= 0 ? valor : "auto";
    } catch (e) {
      return "auto";
    }
  }

  function aplicarTema(elegido) {
    var prefiereOscuro = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
    var oscuro = elegido === "oscuro" || (elegido === "auto" && prefiereOscuro);
    document.documentElement.dataset.tema = oscuro ? "oscuro" : "claro";

    var detalle = elegido === "auto" ? "automática (sigue al sistema)" : elegido;
    Array.prototype.forEach.call(document.querySelectorAll(".js-tema"), function (boton) {
      boton.title = "Apariencia: " + detalle + " — clic para cambiar";
      boton.setAttribute("aria-label", "Apariencia: " + detalle + ". Cambiar");
    });
    Array.prototype.forEach.call(document.querySelectorAll(".js-tema-texto"), function (etiqueta) {
      etiqueta.textContent = ETIQUETAS_TEMA[elegido];
    });
  }

  function cambiarTema() {
    var siguiente = TEMAS[(TEMAS.indexOf(temaElegido()) + 1) % TEMAS.length];
    try { localStorage.setItem("consultorios.tema", siguiente); } catch (e) { /* modo privado */ }
    aplicarTema(siguiente);
  }

  aplicarTema(temaElegido());
  Array.prototype.forEach.call(document.querySelectorAll(".js-tema"), function (boton) {
    boton.addEventListener("click", cambiarTema);
  });
  if (window.matchMedia) {
    var consultaTema = window.matchMedia("(prefers-color-scheme: dark)");
    var alCambiarSistema = function () {
      if (temaElegido() === "auto") { aplicarTema("auto"); }
    };
    if (consultaTema.addEventListener) { consultaTema.addEventListener("change", alCambiarSistema); }
    else if (consultaTema.addListener) { consultaTema.addListener(alCambiarSistema); }
  }

  // --- Formularios de acceso --------------------------------------------

  $("form-login").addEventListener("submit", function (evento) {
    evento.preventDefault();
    aviso("form-login", "");
    pedir("POST", "/api/login", leer(this)).then(function (r) {
      if (r.ok) { entrar(r.datos); } else { aviso("form-login", r.datos.error || "No se pudo iniciar sesión."); }
    });
  });

  $("boton-salir").addEventListener("click", function () {
    pedir("POST", "/api/logout").then(function () {
      sesion = { usuario: null, permisos: [], navegacion: [] };
      mostrar("vista-login");
      limpiarNodo($("pestanas"));
      limpiarNodo($("contenido"));
    });
  });

  // --- Aplicación autenticada -------------------------------------------

  // --- Aviso de versión nueva (T9.8) ------------------------------------
  //
  // El chequeo lo hace el servidor contra la fuente de versiones publicadas y lo
  // guarda; acá solo se muestra. Un consultorio sin internet no ve nada y no se
  // entera de que falló: el aviso nunca puede estorbar el trabajo.

  function chequearVersion() {
    var contenedor = $("aviso-version");
    if (!contenedor) { return; }
    pedir("GET", "/api/system/update").then(function (r) {
      var estado = r.ok ? r.datos : null;
      if (!estado || !estado.available) {
        limpiarNodo(contenedor);
        contenedor.classList.add("oculto");
        return;
      }
      limpiarNodo(contenedor);
      contenedor.appendChild(texto("span", "Versión nueva disponible: " + estado.latest + ".", "aviso-version__texto"));
      contenedor.appendChild(texto("span", "Este equipo tiene la " + estado.current + ". Avisale a quien administra el sistema.", "aviso-version__detalle"));
      if (estado.url) {
        var enlace = texto("a", "Ver qué cambia", "aviso-version__enlace");
        enlace.href = estado.url;
        enlace.target = "_blank";
        enlace.rel = "noopener noreferrer";
        contenedor.appendChild(enlace);
      }
      contenedor.classList.remove("oculto");
    });
  }

  function entrar(datos) {
    sesion.usuario = datos.user || null;
    sesion.permisos = datos.permissions || [];
    sesion.navegacion = datos.navigation || [];
    $("usuario-nombre").textContent = sesion.usuario ? sesion.usuario.full_name : "";
    var inicial = $("usuario-inicial");
    if (inicial) { inicial.textContent = inicialDe(sesion.usuario ? sesion.usuario.full_name : ""); }
    // Resetear estado de agenda al cambiar de usuario
    agenda.profesional = 0;
    agenda.fecha = "";
    agenda.modo = "dia";
    agenda.carga = 0;
    profesionalesCache = [];
    nombresProfesionales = null;
    mostrar("vista-app");
    pintarPestanas();
    chequearVersion();
    if (sesion.navegacion.length > 0) {
      abrirSeccion(sesion.navegacion[0].key);
    } else {
      limpiarNodo($("contenido"));
    }
  }

  function pintarPestanas() {
    var nav = $("pestanas");
    limpiarNodo(nav);
    sesion.navegacion.forEach(function (modulo) {
      var pestana = boton(modulo.label, "pestana", function () { abrirSeccion(modulo.key); });
      pestana.dataset.seccion = modulo.key;
      nav.appendChild(pestana);
    });
  }

  function abrirSeccion(clave) {
    Array.prototype.forEach.call($("pestanas").children, function (pestana) {
      pestana.classList.toggle("activa", pestana.dataset.seccion === clave);
    });
    if (clave === "users") { pintarUsuarios(); return; }
    if (clave === "roles") { pintarRoles(); return; }
    if (clave === "patients") { pintarPacientes(); return; }
    if (clave === "catalog") { pintarParametrizacion(); return; }
    if (clave === "documents") { pintarDocumentos(); return; }
    if (clave === "audit") { pintarAuditoria(); return; }
    if (clave === "appointments") { pintarAgenda(); return; }
    if (clave === "clinical") { pintarHistoriaClinica(); return; }
    if (clave === "backup") { pintarRespaldo(); return; }
    if (clave === "reports") { pintarReportes(); return; }
    pintarPendiente(clave);
  }

  // Un módulo declarado en el catálogo pero todavía sin pantalla: se muestra el
  // contrato, no una pantalla vacía que parezca rota.
  function pintarPendiente(clave) {
    var etiqueta = clave;
    sesion.navegacion.forEach(function (modulo) {
      if (modulo.key === clave) { etiqueta = modulo.label; }
    });
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", etiqueta, "seccion-titulo"));
    var panel = texto("section", undefined, "panel");
    panel.appendChild(texto("p", "Este módulo todavía no está conectado. El permiso y la navegación ya existen para que la interfaz no cambie de forma cuando se conecte.", "subtitulo"));
    cont.appendChild(panel);
  }

  // --- Historia clínica ---------------------------------------------------
  //
  // La historia se abre siempre sobre un paciente: esta pantalla es el índice.
  // Al elegir uno se usa la misma vista que se abre desde la ficha, para que no
  // existan dos historias distintas según por dónde se entre.

  function pintarHistoriaClinica() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Historia clínica", "seccion-titulo"));
    cont.appendChild(texto("p",
      "Elija un paciente para abrir su historia. Los registros firmados no se editan: una corrección se agrega como nota aclaratoria y el original queda a la vista.",
      "subtitulo"));

    var barra = texto("div", undefined, "barra-busqueda");
    var entrada = texto("input");
    entrada.type = "search";
    entrada.placeholder = "Buscar por nombre, documento o campo";
    barra.appendChild(entrada);
    barra.appendChild(boton("Buscar", "boton boton--secundario", function () { buscar(entrada.value); }));
    entrada.addEventListener("keydown", function (evento) {
      if (evento.key === "Enter") { evento.preventDefault(); buscar(entrada.value); }
    });
    cont.appendChild(barra);

    var lista = texto("div");
    lista.id = "lista-historia";
    cont.appendChild(lista);

    buscar("");

    function buscar(termino) {
      limpiarNodo(lista);
      pedir("GET", "/api/patients?q=" + encodeURIComponent(termino || "")).then(function (r) {
        if (!r.ok) {
          lista.appendChild(texto("p", r.datos.error || "No se pudo buscar pacientes.", "aviso aviso--error"));
          return;
        }
        var pacientes = r.datos.patients || [];
        if (pacientes.length === 0) {
          lista.appendChild(texto("p", "No hay pacientes que coincidan.", "subtitulo"));
          return;
        }
        var tabla = texto("table", undefined, "tabla");
        var cabeza = texto("thead");
        var fila = texto("tr");
        ["Paciente", "Documento", "Nacimiento", "Acciones"].forEach(function (titulo) {
          fila.appendChild(texto("th", titulo));
        });
        cabeza.appendChild(fila);
        tabla.appendChild(cabeza);

        var cuerpo = texto("tbody");
        pacientes.forEach(function (paciente) {
          var filaCuerpo = texto("tr");
          filaCuerpo.appendChild(texto("td", paciente.full_name));
          filaCuerpo.appendChild(texto("td", paciente.document_number || "—"));
          filaCuerpo.appendChild(texto("td", paciente.birth_date ? fechaDia(paciente.birth_date) : "—"));
          var acciones = texto("td", undefined, "acciones");
          acciones.appendChild(boton("Abrir historia", "boton boton--secundario", function () {
            panelHistoria(paciente);
          }));
          filaCuerpo.appendChild(acciones);
          cuerpo.appendChild(filaCuerpo);
        });
        tabla.appendChild(cuerpo);
        lista.appendChild(tabla);
      });
    }
  }

  function pintarRespaldo() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Respaldo y datos", "seccion-titulo"));
    var barra = texto("div", undefined, "barra-busqueda");
    var crear = boton("Crear respaldo ahora", "boton", function () { crearRespaldo(crear); });
    barra.appendChild(crear);
    barra.appendChild(boton("Actualizar", "boton boton--secundario", function () {
      cargarEstimacion();
      cargarRespaldos();
    }));
    cont.appendChild(barra);

    var avisoPanel = texto("p", undefined, "aviso");
    avisoPanel.id = "respaldo-aviso";
    cont.appendChild(avisoPanel);

    // Un respaldo protege de un archivo dañado, no de un corte de luz a mitad de
    // una escritura: las dos protecciones son distintas y esta se avisa acá,
    // que es donde el dueño entra a ocuparse de los datos.
    var energia = texto("p", "Un corte de luz a mitad de una escritura puede dañar la base. El equipo que hace de servidor debería estar conectado a una UPS (respaldo de energía).", "aviso aviso--advertencia");
    cont.appendChild(energia);

    var estimacion = texto("section", undefined, "panel");
    estimacion.id = "respaldo-estimacion";
    cont.appendChild(estimacion);

    var lista = texto("section", undefined, "panel");
    lista.id = "respaldo-lista";
    cont.appendChild(lista);

    cargarEstimacion();
    cargarRespaldos();
  }

  function crearRespaldo(botonOrigen) {
    if (!puede("backup.run")) {
      mostrarAvisoRespaldo("No tiene permiso para generar respaldos.", true);
      return;
    }
    if (!window.confirm("Se va a generar un respaldo completo. ¿Continuar?")) { return; }
    botonOrigen.disabled = true;
    botonOrigen.textContent = "Generando respaldo…";
    pedir("POST", "/api/backup", {}).then(function (r) {
      botonOrigen.disabled = false;
      botonOrigen.textContent = "Crear respaldo ahora";
      if (!r.ok) {
        mostrarAvisoRespaldo(r.datos.error || "No se pudo crear el respaldo.", true);
        return;
      }
      var d = r.datos;
      var mensaje = "Respaldo creado: " + d.id + " (" + formatoBytes(d.total_size) + ").";
      if (d.external_copy && d.external_copy.copied) { mensaje += " Copiado al destino externo."; }
      if (d.external_copy && d.external_copy.error) { mensaje += " Falló la copia externa: " + d.external_copy.error; }
      mostrarAvisoRespaldo(mensaje, false);
      cargarRespaldos();
      cargarEstimacion();
    });
  }

  function mostrarAvisoRespaldo(mensaje, esError) {
    var destino = $("respaldo-aviso");
    if (!destino) { return; }
    destino.className = esError ? "aviso aviso--error" : "aviso";
    destino.textContent = mensaje || "";
  }

  function cargarRespaldos() {
    var contenedor = $("respaldo-lista");
    if (!contenedor) { return; }
    limpiarNodo(contenedor);
    contenedor.appendChild(texto("h3", "Respaldos disponibles"));
    pedir("GET", "/api/backups").then(function (r) {
      if (!r.ok) {
        contenedor.appendChild(texto("p", r.datos.error || "No se pudo listar los respaldos.", "aviso aviso--error"));
        return;
      }
      var respaldos = r.datos.backups || [];
      if (respaldos.length === 0) {
        contenedor.appendChild(texto("p", "Todavía no hay respaldos generados.", "subtitulo"));
        return;
      }
      var tabla = texto("table", undefined, "tabla");
      var cabeza = texto("thead");
      var fila = texto("tr");
      ["Respaldo", "Fecha", "Tamaño", "Integridad", "Acciones"].forEach(function (titulo) {
        fila.appendChild(texto("th", titulo));
      });
      cabeza.appendChild(fila);
      tabla.appendChild(cabeza);

      var cuerpo = texto("tbody");
      respaldos.forEach(function (respaldo) {
        var filaCuerpo = texto("tr");
        filaCuerpo.appendChild(texto("td", respaldo.id));
        filaCuerpo.appendChild(texto("td", fecha(respaldo.created_at)));
        filaCuerpo.appendChild(texto("td", formatoBytes(respaldo.size)));
        var estado = texto("td", respaldo.has_manifest ? "Con manifiesto" : "Sin manifiesto");
        filaCuerpo.appendChild(estado);
        var acciones = texto("td", undefined, "acciones");
        acciones.appendChild(boton("Verificar", "boton boton--secundario", function () {
          verificarRespaldo(respaldo.id, estado);
        }));
        acciones.appendChild(boton("Restaurar", "boton boton--secundario", function () {
          restaurarRespaldo(respaldo.id);
        }));
        filaCuerpo.appendChild(acciones);
        cuerpo.appendChild(filaCuerpo);
      });
      tabla.appendChild(cuerpo);
      contenedor.appendChild(tabla);
    });
  }

  function verificarRespaldo(id, celda) {
    celda.textContent = "Verificando…";
    pedir("GET", "/api/backups/" + encodeURIComponent(id) + "/verify").then(function (r) {
      if (!r.ok) {
        celda.textContent = "Falló: " + (r.datos.error || "error desconocido");
        return;
      }
      celda.textContent = "Verificado";
    });
  }

  // La v1 no puede restaurar con el servidor corriendo: la base está abierta. El
  // servidor devuelve las instrucciones y acá solo se muestran tal cual.
  function restaurarRespaldo(id) {
    if (!puede("backup.run")) { return; }
    if (!window.confirm("Restaurar reemplaza la base de datos actual. ¿Continuar?")) { return; }
    pedir("POST", "/api/restore", { backup_id: id, confirm: "RESTAURAR" }).then(function (r) {
      if (!r.ok) {
        mostrarAvisoRespaldo(r.datos.error || "No se pudo iniciar la restauración.", true);
        return;
      }
      mostrarInstruccionesRestauracion(r.datos);
    });
  }

  function mostrarInstruccionesRestauracion(datos) {
    limpiarPaneles("panel-restauracion");
    var panel = texto("section", undefined, "panel panel-restauracion");
    panel.appendChild(texto("h3", "Para restaurar el respaldo " + (datos.backup_id || "")));
    panel.appendChild(texto("p", datos.warning || "", "aviso aviso--advertencia"));
    var lista = texto("ol");
    (datos.instructions || []).forEach(function (linea) {
      lista.appendChild(texto("li", linea));
    });
    panel.appendChild(lista);
    if (datos.target_data_dir) {
      panel.appendChild(texto("p", "Carpeta de datos: " + datos.target_data_dir, "subtitulo"));
    }
    piePanel(panel);
    $("contenido").appendChild(panel);
  }

  function cargarEstimacion() {
    var contenedor = $("respaldo-estimacion");
    if (!contenedor) { return; }
    limpiarNodo(contenedor);
    contenedor.appendChild(texto("h3", "Espacio en disco"));
    pedir("GET", "/api/backup/storage-estimate").then(function (r) {
      if (!r.ok) {
        contenedor.appendChild(texto("p", r.datos.error || "No se pudo calcular el espacio usado.", "aviso aviso--error"));
        return;
      }
      var e = r.datos;
      var tabla = texto("table", undefined, "tabla");
      [
        ["Base de datos", e.database_size_bytes],
        ["Adjuntos", e.attachments_size_bytes],
        ["Documentos", e.documents_size_bytes],
        ["Respaldos", e.backups_size_bytes],
        ["Total de datos", e.total_data_size_bytes]
      ].forEach(function (par) {
        var fila = texto("tr");
        fila.appendChild(texto("th", par[0]));
        fila.appendChild(texto("td", formatoBytes(par[1])));
        tabla.appendChild(fila);
      });
      contenedor.appendChild(tabla);

      if (e.disk_total_bytes) {
        contenedor.appendChild(texto("p",
          "Disco: " + formatoBytes(e.disk_free_bytes) + " libres de " + formatoBytes(e.disk_total_bytes) +
          " (" + (Number(e.disk_used_percent) || 0).toFixed(0) + "% usado).", "subtitulo"));
      }
      if (e.project_30_days_bytes) {
        contenedor.appendChild(texto("p",
          "Proyección: " + formatoBytes(e.projected_30_days_bytes) + " en 30 días, " +
          formatoBytes(e.projected_365_days_bytes) + " en un año.", "subtitulo"));
      }
      if (e.warning) {
        contenedor.appendChild(texto("p", e.warning, "aviso aviso--advertencia"));
      }
    });
  }

  // --- Sección de usuarios ----------------------------------------------

  function pintarUsuarios() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Usuarios", "seccion-titulo"));

    Promise.all([
      pedir("GET", "/api/users"),
      pedir("GET", "/api/roles"),
      pedir("GET", "/api/permissions"),
      pedir("GET", "/api/catalog/specialties")
    ]).then(function (resultados) {
      var usuarios = resultados[0].datos.users || [];
      var roles = resultados[1].ok ? (resultados[1].datos.roles || []) : [];
      var permisos = resultados[2].datos.permissions || [];
      var catalogo = resultados[3].ok ? (resultados[3].datos.specialties || []) : [];

      if (puede("users.create")) { cont.appendChild(formAltaUsuario(roles)); }
      cont.appendChild(tablaUsuarios(usuarios, roles, permisos, catalogo));
    });
  }

  function formAltaUsuario(roles) {
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Nombre completo <input name="full_name" required></label>' +
      '<label>Usuario <input name="username" autocomplete="off" required></label>' +
      '<label>Contraseña <input name="password" type="password" minlength="8" autocomplete="new-password" required></label>' +
      '<label>Rol <select name="role_id"></select></label>' +
      '<label class="casilla"><input name="is_superadmin" type="checkbox"> Superadministrador</label>' +
      '<button type="submit">Agregar usuario</button>' +
      '<p class="aviso aviso--error" data-error="form-alta" role="alert"></p>';

    var select = form.querySelector('select[name="role_id"]');
    select.appendChild(new Option("Sin rol", "0"));
    roles.forEach(function (rol) {
      select.appendChild(new Option(rol.name, String(rol.id)));
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("form-alta", "");
      var datos = leer(form);
      datos.role_id = parseInt(datos.role_id, 10) || 0;
      pedir("POST", "/api/users", datos).then(function (r) {
        if (r.ok) { pintarUsuarios(); } else { aviso("form-alta", r.datos.error || "No se pudo crear el usuario."); }
      });
    });
    return form;
  }

  function tablaUsuarios(usuarios, roles, permisos, catalogo) {
    var tabla = texto("table", undefined, "tabla");
    var cabeza = texto("thead");
    var filaCabecera = texto("tr");
    ["Usuario", "Rol", "Estado", "Acciones"].forEach(function (titulo) {
      filaCabecera.appendChild(texto("th", titulo));
    });
    cabeza.appendChild(filaCabecera);
    tabla.appendChild(cabeza);

    var cuerpo = texto("tbody");
    usuarios.forEach(function (usuario) {
      cuerpo.appendChild(filaUsuario(usuario, roles, permisos, catalogo));
    });
    tabla.appendChild(cuerpo);
    return tabla;
  }

  function filaUsuario(usuario, roles, permisos, catalogo) {
    var fila = texto("tr");

    // Usuario y nombre completo comparten celda: son la misma identidad y así
    // la tabla deja espacio para las acciones sin apilar botones.
    var celdaUsuario = texto("td");
    celdaUsuario.appendChild(texto("strong", usuario.username));
    celdaUsuario.appendChild(texto("div", usuario.full_name, "dato-secundario"));
    fila.appendChild(celdaUsuario);

    var celdaRol = texto("td");
    celdaRol.appendChild(texto("span", nombreRol(usuario, roles)));
    var especialidades = etiquetasEspecialidades(usuario.specialties, catalogo);
    if (especialidades && especialidades !== "—") {
      celdaRol.appendChild(texto("div", especialidades, "dato-secundario"));
    }
    fila.appendChild(celdaRol);

    fila.appendChild(texto("td", usuario.disabled ? "Deshabilitado" : "Activo"));

    var acciones = texto("td", undefined, "acciones");
    if (puede("users.update")) {
      acciones.appendChild(boton("Editar", "boton", function () {
        panelEditarUsuario(usuario, roles);
      }));
    }
    if (puede("users.disable")) {
      acciones.appendChild(boton(usuario.disabled ? "Habilitar" : "Deshabilitar", "boton boton--secundario", function () {
        var ruta = "/api/users/" + usuario.id + (usuario.disabled ? "/enable" : "/disable");
        pedir("POST", ruta).then(function () { pintarUsuarios(); });
      }));
    }
    if (puede("permissions.manage") && !usuario.is_superadmin) {
      acciones.appendChild(boton("Permisos", "boton boton--secundario", function () {
        panelPermisos(usuario, permisos);
      }));
    }
    fila.appendChild(acciones);
    return fila;
  }

  function nombreRol(usuario, roles) {
    if (usuario.is_superadmin) { return "Superadministrador"; }
    for (var i = 0; i < roles.length; i++) {
      if (roles[i].id === usuario.role_id) { return roles[i].name; }
    }
    return usuario.role_id ? "Rol " + usuario.role_id : "Sin rol";
  }

  function etiquetaEspecialidad(code, catalogo) {
    for (var i = 0; i < catalogo.length; i++) {
      if (catalogo[i].code === code) { return catalogo[i].label; }
    }
    return code;
  }

  function etiquetasEspecialidades(codes, catalogo) {
    if (!codes || codes.length === 0) { return "—"; }
    return codes.map(function (code) { return etiquetaEspecialidad(code, catalogo); }).join(", ");
  }

  function casillaEspecialidad(code, label, marcada) {
    var etiqueta = texto("label", undefined, "casilla");
    var entrada = document.createElement("input");
    entrada.type = "checkbox";
    entrada.name = "specialties";
    entrada.value = code;
    entrada.checked = !!marcada;
    etiqueta.appendChild(entrada);
    etiqueta.appendChild(document.createTextNode(" " + label));
    return etiqueta;
  }

  // panelEditarUsuario cambia el nombre y el rol de una cuenta existente. El
  // nombre de usuario no se edita: es la identidad con la que se inicia sesión y
  // cambiarlo dejaría sin acceso a quien ya lo conoce.
  function panelEditarUsuario(usuario, roles) {
    var cont = $("contenido");
    limpiarPaneles("panel-editar-usuario");
    var panel = texto("section", undefined, "panel panel-editar-usuario");
    panel.appendChild(texto("h3", "Editar " + usuario.username));
    panel.appendChild(texto("p",
      "Cambiar el rol cambia los permisos de la cuenta. Los cambios rigen para las próximas peticiones.",
      "subtitulo"));

    var form = texto("form", undefined, "formulario");
    form.innerHTML =
      '<label>Nombre completo <input name="full_name" required></label>' +
      '<label>Usuario <input name="username" disabled></label>' +
      '<label>Rol <select name="role_id"></select></label>' +
      '<label class="casilla"><input name="is_superadmin" type="checkbox"> Superadministrador</label>' +
      '<label>Restablecer contraseña <input name="password" type="password" minlength="8" ' +
      'autocomplete="new-password" placeholder="Dejar vacío para conservarla"></label>' +
      '<p class="aviso aviso--error" role="alert"></p>';
    form.elements.full_name.value = usuario.full_name || "";
    form.elements.username.value = usuario.username || "";
    form.elements.is_superadmin.checked = !!usuario.is_superadmin;

    var selector = form.elements.role_id;
    selector.appendChild(new Option("Sin rol", "0"));
    roles.forEach(function (rol) {
      selector.appendChild(new Option(rol.name, String(rol.id)));
    });
    selector.value = String(usuario.role_id || 0);
    if (selector.selectedIndex < 0) { selector.value = "0"; }

    // Qué especialidades ejerce la cuenta. Una cuenta sin ninguna no es
    // profesional y no se ofrece en la agenda, así que esto decide si puede
    // recibir pacientes.
    var bloque = texto("fieldset", undefined, "especialidades");
    bloque.appendChild(texto("legend", "Especialidades que ejerce"));
    bloque.appendChild(texto("p",
      "Solo las cuentas con al menos una especialidad aparecen como profesionales en la agenda.",
      "subtitulo"));
    var lista = texto("div", undefined, "especialidades-lista");
    bloque.appendChild(lista);
    var avisoEspecialidades = texto("p", "Cargando especialidades…", "subtitulo");
    bloque.appendChild(avisoEspecialidades);
    form.appendChild(bloque);

    var cargadas = false;
    var guardar = botonEnviar("Guardar cambios", "boton");
    guardar.disabled = true;
    form.appendChild(guardar);

    pedir("GET", "/api/users/" + usuario.id + "/specialties").then(function (r) {
      limpiarNodo(lista);
      if (!r.ok) {
        avisoEspecialidades.textContent = r.datos.error || "No se pudieron leer las especialidades.";
        return;
      }
      avisoEspecialidades.textContent = "";
      var asignadas = {};
      (r.datos.assigned || []).forEach(function (code) { asignadas[code] = true; });
      var catalogo = r.datos.available || [];
      var mostradas = {};
      catalogo.forEach(function (esp) {
        // Una especialidad desactivada se muestra solo si la cuenta ya la
        // ejercía: apagarla no debe borrar la asignación al guardar.
        if (!esp.enabled && !asignadas[esp.code]) { return; }
        lista.appendChild(casillaEspecialidad(esp.code,
          esp.label + (esp.enabled ? "" : " (desactivada)"), !!asignadas[esp.code]));
        mostradas[esp.code] = true;
      });
      (r.datos.assigned || []).forEach(function (code) {
        if (!mostradas[code]) {
          lista.appendChild(casillaEspecialidad(code, code, true));
        }
      });
      if (!lista.children.length) {
        lista.appendChild(texto("p", "No hay especialidades en el catálogo.", "subtitulo"));
      }
      cargadas = true;
      guardar.disabled = false;
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      var error = form.querySelector(".aviso");
      error.textContent = "";
      if (!cargadas) {
        error.textContent = "Esperá a que carguen las especialidades.";
        return;
      }
      var datos = {
        full_name: form.elements.full_name.value.trim(),
        role_id: parseInt(form.elements.role_id.value, 10) || 0,
        is_superadmin: form.elements.is_superadmin.checked
      };
      if (!datos.full_name) {
        error.textContent = "El nombre completo no puede quedar vacío.";
        return;
      }
      var codes = Array.prototype.map.call(
        form.querySelectorAll('input[name="specialties"]:checked'),
        function (campo) { return campo.value; }
      );
      var password = form.elements.password.value;
      pedir("PATCH", "/api/users/" + usuario.id, datos).then(function (r) {
        if (!r.ok) {
          error.textContent = r.datos.error || "No se pudo guardar el usuario.";
          return;
        }
        return pedir("PUT", "/api/users/" + usuario.id + "/specialties", { codes: codes }).then(function (r2) {
          if (!r2.ok) {
            error.textContent = r2.datos.error || "No se pudieron guardar las especialidades.";
            return;
          }
          if (!password) {
            pintarUsuarios();
            return;
          }
          // Restablecer la contraseña es una acción aparte: cierra las sesiones
          // abiertas de esa cuenta. Si el administrador se la cambia a sí mismo,
          // la próxima petición le va a pedir ingresar de nuevo.
          return pedir("PUT", "/api/users/" + usuario.id + "/password", { password: password }).then(function (r3) {
            if (!r3.ok) {
              error.textContent = r3.datos.error || "No se pudo restablecer la contraseña.";
              return;
            }
            pintarUsuarios();
          });
        });
      });
    });

    panel.appendChild(form);
    piePanel(panel);
    cont.appendChild(panel);
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }

  // --- Excepciones y permisos efectivos ----------------------------------

  // Panel de dos niveles: el rol define el conjunto base y la excepción lo
  // ajusta para una persona. El origen se muestra para que se entienda de dónde
  // sale cada permiso, en lugar de adivinarlo.
  function panelPermisos(usuario, permisos) {
    var cont = $("contenido");
    limpiarPaneles("panel-permisos");
    var panel = texto("section", undefined, "panel panel-permisos");
    panel.appendChild(texto("h3", "Permisos de " + usuario.full_name));

    Promise.all([
      pedir("GET", "/api/users/" + usuario.id + "/overrides"),
      pedir("GET", "/api/users/" + usuario.id + "/effective")
    ]).then(function (resultados) {
      var actuales = resultados[0].datos.overrides || [];
      var efectivos = resultados[1].datos.effective || [];
      var problemas = resultados[1].datos.issues || [];

      if (actuales.length === 0) {
        panel.appendChild(texto("p", "Sin excepciones: rigen los permisos del rol.", "subtitulo"));
      } else {
        var lista = texto("ul", undefined, "lista-permisos");
        actuales.forEach(function (excepcion) {
          var item = texto("li");
          item.appendChild(texto("span", excepcion.permission + " · " + (excepcion.effect === "deny" ? "denegado" : "concedido")
            + (excepcion.reason ? " · " + excepcion.reason : "")));
          if (puede("permissions.manage")) {
            item.appendChild(boton("Quitar", "boton boton--secundario", function () {
              pedir("DELETE", "/api/users/" + usuario.id + "/overrides/" + encodeURIComponent(excepcion.permission))
                .then(function () { panelPermisos(usuario, permisos); });
            }));
          }
          lista.appendChild(item);
        });
        panel.appendChild(lista);
      }

      if (problemas.length > 0) {
        var avisos = texto("ul", undefined, "lista-permisos");
        problemas.forEach(function (problema) {
          avisos.appendChild(texto("li", problema.message, "aviso--error"));
        });
        panel.appendChild(texto("h4", "Avisos de configuración"));
        panel.appendChild(avisos);
      }

      var tabla = texto("table", undefined, "tabla");
      var cabeza = texto("thead");
      var fila = texto("tr");
      ["Permiso", "Efectivo", "Origen"].forEach(function (titulo) { fila.appendChild(texto("th", titulo)); });
      cabeza.appendChild(fila);
      tabla.appendChild(cabeza);
      var cuerpo = texto("tbody");
      efectivos.forEach(function (permiso) {
        var fila = texto("tr");
        fila.appendChild(texto("td", permiso.key));
        fila.appendChild(texto("td", permiso.granted ? "Sí" : "No"));
        fila.appendChild(texto("td", origen(permiso)));
        cuerpo.appendChild(fila);
      });
      tabla.appendChild(cuerpo);
      panel.appendChild(texto("h4", "Permisos efectivos"));
      panel.appendChild(tabla);

      if (puede("permissions.manage")) {
        var form = texto("form", undefined, "formulario formulario--en-linea");
        var opciones = permisos.map(function (p) { return '<option value="' + p.key + '">' + p.key + " · " + p.description + "</option>"; }).join("");
        form.innerHTML =
          '<label>Permiso <select name="permission" required>' + opciones + "</select></label>" +
          '<label>Efecto <select name="effect"><option value="allow">Conceder</option><option value="deny">Denegar</option></select></label>' +
          '<label>Motivo <input name="reason"></label>' +
          '<button type="submit">Aplicar excepción</button>';
        form.addEventListener("submit", function (evento) {
          evento.preventDefault();
          pedir("PUT", "/api/users/" + usuario.id + "/overrides", leer(form))
            .then(function () { panelPermisos(usuario, permisos); });
        });
        panel.appendChild(form);
      }

      piePanel(panel);
    });

    cont.appendChild(panel);
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }

  function origen(permiso) {
    if (permiso.from_role && permiso.override === "allow") { return "Rol y excepción"; }
    if (permiso.from_role) { return "Rol"; }
    if (permiso.override === "deny") { return "Excepción denegada"; }
    if (permiso.override === "allow") { return "Excepción"; }
    if (permiso.origin === "superadmin") { return "Superadministrador"; }
    return "—";
  }

  // --- Sección de roles --------------------------------------------------

  function pintarRoles() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Roles y permisos", "seccion-titulo"));

    Promise.all([pedir("GET", "/api/roles"), pedir("GET", "/api/role-presets"), pedir("GET", "/api/permissions")])
      .then(function (resultados) {
        var roles = resultados[0].datos.roles || [];
        var presets = resultados[1].ok ? (resultados[1].datos.presets || []) : [];
        var permisos = resultados[2].datos.permissions || [];

        if (puede("roles.manage")) { cont.appendChild(formAltaRol(presets)); }
        cont.appendChild(tablaRoles(roles, permisos));
      });
  }

  function formAltaRol(presets) {
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Nombre del rol <input name="name" required></label>' +
      '<label>Descripción <input name="description"></label>' +
      '<label>Plantilla <select name="preset_key"></select></label>' +
      '<button type="submit">Crear rol</button>' +
      '<p class="aviso aviso--error" data-error="form-rol" role="alert"></p>';

    var select = form.querySelector('select[name="preset_key"]');
    select.appendChild(new Option("Sin plantilla (vacío)", ""));
    presets.forEach(function (preset) {
      select.appendChild(new Option(preset.name + " · " + preset.permissions.length + " permisos", preset.key));
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("form-rol", "");
      var datos = leer(form);
      pedir("POST", "/api/roles", datos).then(function (r) {
        if (r.ok) { pintarRoles(); } else { aviso("form-rol", r.datos.error || "No se pudo crear el rol."); }
      });
    });
    return form;
  }

  function tablaRoles(roles, permisos) {
    var tabla = texto("table", undefined, "tabla");
    var cabeza = texto("thead");
    var fila = texto("tr");
    ["Rol", "Descripción", "Permisos", "Acciones"].forEach(function (titulo) { fila.appendChild(texto("th", titulo)); });
    cabeza.appendChild(fila);
    tabla.appendChild(cabeza);

    var cuerpo = texto("tbody");
    roles.forEach(function (rol) {
      var fila = texto("tr");
      fila.appendChild(texto("td", rol.name));
      fila.appendChild(texto("td", rol.description || ""));
      fila.appendChild(texto("td", rol.is_system ? "Sistema" : "Personalizado"));
      var acciones = texto("td", undefined, "acciones");
      acciones.appendChild(boton("Ver y editar", "boton boton--secundario", function () {
        abrirRol(rol.id, permisos);
      }));
      fila.appendChild(acciones);
      cuerpo.appendChild(fila);
    });
    tabla.appendChild(cuerpo);
    return tabla;
  }

  function abrirRol(id, permisos) {
    pedir("GET", "/api/roles/" + id).then(function (r) {
      if (!r.ok) { return; }
      var rol = r.datos.role;
      var cont = $("contenido");
      limpiarPaneles("panel-rol");
      var panel = texto("section", undefined, "panel panel-rol");
      panel.appendChild(texto("h3", "Rol: " + rol.name));

      var seleccionados = {};
      (rol.permissions || []).forEach(function (clave) { seleccionados[clave] = true; });

      var form = texto("form", undefined, "formulario");
      var modulos = {};
      permisos.forEach(function (permiso) {
        if (!modulos[permiso.module]) { modulos[permiso.module] = []; }
        modulos[permiso.module].push(permiso);
      });
      Object.keys(modulos).forEach(function (modulo) {
        var grupo = texto("fieldset", undefined, "grupo-permisos");
        grupo.appendChild(texto("legend", modulo));
        modulos[modulo].forEach(function (permiso) {
          var etiqueta = texto("label", undefined, "casilla");
          var casilla = document.createElement("input");
          casilla.type = "checkbox";
          casilla.name = "permiso";
          casilla.value = permiso.key;
          casilla.checked = !!seleccionados[permiso.key];
          etiqueta.appendChild(casilla);
          etiqueta.appendChild(document.createTextNode(" " + permiso.key + " · " + permiso.description));
          grupo.appendChild(etiqueta);
        });
        form.appendChild(grupo);
      });

      if (puede("roles.manage")) {
        form.appendChild(boton("Guardar permisos", "boton", function () {
          var elegidos = [];
          Array.prototype.forEach.call(form.querySelectorAll('input[name="permiso"]:checked'), function (casilla) {
            elegidos.push(casilla.value);
          });
          pedir("PUT", "/api/roles/" + rol.id, { permissions: elegidos }).then(function (guardado) {
            if (guardado.ok) { pintarRoles(); } else { alert(guardado.datos.error || "No se pudo guardar el rol."); }
          });
        }));
      } else {
        form.appendChild(texto("p", "Su cuenta puede ver los roles pero no editarlos.", "subtitulo"));
      }

      panel.appendChild(form);
      piePanel(panel);
      cont.appendChild(panel);
      panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
    });
  }

  // --- Sección de auditoría ----------------------------------------------

  function pintarAuditoria() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Auditoría", "seccion-titulo"));

    var filtros = texto("form", undefined, "formulario formulario--en-linea");
    filtros.innerHTML =
      '<label>Acción <input name="action" placeholder="user.create"></label>' +
      '<label>Entidad <input name="entity_type" placeholder="user"></label>' +
      '<label>Identificador <input name="entity_id"></label>' +
      '<label>Usuario (ID) <input name="actor_id" inputmode="numeric"></label>' +
      '<label>Desde <input name="since" type="date"></label>' +
      '<label>Hasta <input name="until" type="date"></label>' +
      '<button type="submit">Filtrar</button>';
    cont.appendChild(filtros);

    var barra = texto("div", undefined, "barra-filtros");
    var cuerpo = texto("div", undefined, "tabla-scroll");
    cont.appendChild(barra);
    cont.appendChild(cuerpo);

    function cargar() {
      var datos = leer(filtros);
      var consulta = [];
      Object.keys(datos).forEach(function (clave) {
        if (datos[clave]) { consulta.push(encodeURIComponent(clave) + "=" + encodeURIComponent(datos[clave])); }
      });
      var url = "/api/audit" + (consulta.length ? "?" + consulta.join("&") : "");

      limpiarNodo(barra);
      if (puede("data.export")) {
        var enlace = texto("a", "Exportar CSV", "boton");
        enlace.href = "/api/audit/export" + (consulta.length ? "?" + consulta.join("&") : "");
        enlace.setAttribute("download", "");
        barra.appendChild(enlace);
      }

      pedir("GET", url).then(function (r) {
        limpiarNodo(cuerpo);
        if (!r.ok) {
          cuerpo.appendChild(texto("p", r.datos.error || "No se pudo leer la auditoría.", "aviso--error"));
          return;
        }
        cuerpo.appendChild(tablaAuditoria(r.datos.events || []));
      });
    }

    filtros.addEventListener("submit", function (evento) { evento.preventDefault(); cargar(); });
    cargar();
  }

  function tablaAuditoria(eventos) {
    if (eventos.length === 0) {
      return texto("p", "No hay eventos que coincidan con el filtro.", "subtitulo");
    }
    var tabla = texto("table", undefined, "tabla");
    var cabeza = texto("thead");
    var fila = texto("tr");
    ["Fecha", "Actor", "Acción", "Entidad", "Detalle"].forEach(function (titulo) { fila.appendChild(texto("th", titulo)); });
    cabeza.appendChild(fila);
    tabla.appendChild(cabeza);

    var cuerpo = texto("tbody");
    eventos.forEach(function (evento) {
      var fila = texto("tr");
      fila.appendChild(texto("td", fecha(evento.occurred_at)));
      fila.appendChild(texto("td", evento.actor || "Sistema"));
      fila.appendChild(texto("td", evento.action));
      fila.appendChild(texto("td", evento.entity_type + (evento.entity_id ? " #" + evento.entity_id : "")));
      var detalle = texto("td", recortar(evento.details, 60));
      detalle.title = evento.details || "";
      fila.appendChild(detalle);
      cuerpo.appendChild(fila);
    });
    tabla.appendChild(cuerpo);
    return tabla;
  }

  // --- Puesto compartido: PIN, bloqueo y cambio de usuario ---------------

  $("boton-pin").addEventListener("click", function () {
    var cont = $("contenido");
    limpiarPaneles("panel-pin");
    var panel = texto("section", undefined, "panel panel-pin");
    panel.appendChild(texto("h3", "Mi PIN"));
    panel.appendChild(texto("p", "El PIN permite cambiar de usuario en un puesto compartido sin escribir la contraseña completa. No reemplaza la contraseña.", "subtitulo"));

    var form = texto("form", undefined, "formulario");
    form.innerHTML =
      '<label>PIN (4 a 8 dígitos) <input name="pin" type="password" inputmode="numeric" pattern="[0-9]{4,8}" autocomplete="off" required></label>' +
      '<button type="submit">Guardar PIN</button>' +
      '<p class="aviso" data-error="form-pin" role="status"></p>';
    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("form-pin", "");
      pedir("PUT", "/api/me/pin", leer(form)).then(function (r) {
        if (r.ok) {
          aviso("form-pin", "PIN guardado.");
          form.reset();
        } else {
          aviso("form-pin", r.datos.error || "No se pudo guardar el PIN.");
        }
      });
    });
    panel.appendChild(form);
    piePanel(panel);
    cont.appendChild(panel);
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
  });

  $("boton-password").addEventListener("click", function () {
    var cont = $("contenido");
    limpiarPaneles("panel-password");
    var panel = texto("section", undefined, "panel panel-password");
    panel.appendChild(texto("h3", "Cambiar mi contraseña"));
    panel.appendChild(texto("p", "Debes escribir tu contraseña actual y la nueva (mín. 8 caracteres). Se cerrarán todas tus sesiones y deberás volver a iniciar sesión.", "subtitulo"));

    var form = texto("form", undefined, "formulario");
    form.innerHTML =
      '<label>Contraseña actual <input name="old_password" type="password" autocomplete="current-password" required></label>' +
      '<label>Nueva contraseña <input name="new_password" type="password" minlength="8" autocomplete="new-password" required></label>' +
      '<label>Confirmar nueva <input name="new_password_confirm" type="password" minlength="8" autocomplete="new-password" required></label>' +
      '<button type="submit">Cambiar contraseña</button>' +
      '<p class="aviso" data-error="form-password" role="status"></p>';
    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("form-password", "");
      var datos = leer(form);
      if (datos.new_password !== datos.new_password_confirm) {
        aviso("form-password", "Las dos contraseñas nuevas no coinciden.");
        return;
      }
      delete datos.new_password_confirm;
      pedir("PUT", "/api/me/password", datos).then(function (r) {
        if (r.ok) {
          aviso("form-password", "Contraseña cambiada. Vuelve a iniciar sesión.");
          form.reset();
          setTimeout(function () { pedir("POST", "/api/logout").then(function () { window.location.reload(); }); }, 1500);
        } else {
          aviso("form-password", r.datos.error || "No se pudo cambiar la contraseña.");
        }
      });
    });
    panel.appendChild(form);
    piePanel(panel);
    cont.appendChild(panel);
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
  });

  // --- Ayuda y recuperación (T9.6, T9.12) -------------------------------
  //
  // La guía tiene que servir con el servidor caído, que es cuando no se puede
  // consultar nada dentro de la aplicación. Por eso los comandos se muestran
  // completos y con la carpeta de datos que usa el servicio.

  function bloqueAyuda(titulo, lineas) {
    var seccion = texto("section", undefined, "panel");
    seccion.appendChild(texto("h3", titulo));
    lineas.forEach(function (linea) {
      if (linea.comando) {
        seccion.appendChild(texto("code", linea.comando, "ayuda__comando"));
        return;
      }
      seccion.appendChild(texto("p", linea.texto, linea.clase || "subtitulo"));
    });
    return seccion;
  }

  function abrirAyuda() {
    Array.prototype.forEach.call($("pestanas").children, function (pestana) {
      pestana.classList.remove("activa");
    });
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Ayuda y recuperación", "seccion-titulo"));
    cont.appendChild(texto("p", "Los pasos que necesita quien mantiene el consultorio, para tenerlos a mano cuando algo no arranca.", "subtitulo"));

    cont.appendChild(bloqueAyuda("Antes de todo: respaldo de energía", [
      { texto: "El equipo que hace de servidor debería estar conectado a una UPS (respaldo de energía). Un corte de luz a mitad de una escritura puede dañar la base de datos, y eso no se arregla reinstalando: se arregla restaurando el último respaldo, perdiendo todo lo cargado desde entonces.", clase: "aviso aviso--advertencia" }
    ]));

    cont.appendChild(bloqueAyuda("Dónde viven los datos", [
      { texto: "El servicio guarda todo en una sola carpeta de la máquina. Esa carpeta es lo que hay que cuidar y lo que hay que respaldar." },
      { comando: "C:\\ProgramData\\Consultorios\\data" },
      { texto: "Ahí están la base (consultorios.db), los adjuntos, los documentos emitidos, los respaldos, los certificados del servidor y el registro del servicio (servicio.log)." }
    ]));

    cont.appendChild(bloqueAyuda("El servidor no arranca o la aplicación no abre", [
      { texto: "1. Abrir C:\\ProgramData\\Consultorios\\data\\servicio.log: ahí quedan el arranque y los avisos de integridad cuando corre como servicio. Si se arrancó como proceso normal, el mismo registro aparece en la ventana desde donde se lanzó." },
      { texto: "2. Comprobar el servicio desde una consola de administrador:" },
      { comando: "Get-Service ConsultoriosServer" },
      { texto: "3. Si está detenido, iniciarlo:" },
      { comando: "Start-Service ConsultoriosServer" },
      { texto: "4. También se puede abrir services.msc y buscar “Sistema de Consultorios - Servidor”." },
      { texto: "Si el servicio no está instalado, el acceso directo del menú Inicio arranca el servidor como proceso normal con los mismos datos." }
    ]));

    cont.appendChild(bloqueAyuda("Olvidé la contraseña del administrador", [
      { texto: "El rescate exige presencia física en la máquina y deja constancia en la bitácora. Detener el servidor antes de ejecutarlo." },
      { comando: "consultorios.exe rescate-admin -data \"C:\\ProgramData\\Consultorios\\data\" -usuario admin" },
      { texto: "Confirmar el nombre de usuario y escribir dos veces la contraseña nueva. Si hay más de una cuenta de superadministrador activa, hay que indicar cuál con -usuario." }
    ]));

    cont.appendChild(bloqueAyuda("Volver a un respaldo", [
      { texto: "Detener el servidor y restaurar el archivo .zip del respaldo. La operación reemplaza la base, los adjuntos y los documentos: todo lo cargado después del respaldo se pierde." },
      { comando: "consultorios.exe restore -backup \"C:\\ruta\\backup_20261118_120000.zip\" -data \"C:\\ProgramData\\Consultorios\\data\" -force" },
      { texto: "El respaldo se verifica antes de restaurar: si el archivo está dañado, el comando lo rechaza y no toca nada." }
    ]));

    cont.appendChild(bloqueAyuda("Reinstalar como recuperación", [
      { texto: "Ejecutar de nuevo el instalador, de la misma versión o de una nueva. Si detecta datos existentes, ofrece conservarlos." },
      { texto: "Reinstalar no borra los datos: reemplaza el programa y vuelve a registrar el servicio. La carpeta C:\\ProgramData\\Consultorios no se toca salvo que se pida borrarla." }
    ]));

    cont.appendChild(bloqueAyuda("Actualizar a una versión nueva", [
      { texto: "Cuando hay una versión publicada más nueva, la aplicación muestra el aviso arriba del contenido." },
      { texto: "Antes de migrar la base, el servidor crea un respaldo completo en la carpeta backups y lo verifica. Si el respaldo falla, no migra; si una migración falla, la base queda exactamente como estaba." },
      { texto: "Para volver atrás del todo hay que restaurar ese respaldo con la versión anterior del binario: la versión nueva vuelve a intentar la misma migración al arrancar." }
    ]));

    cont.appendChild(bloqueAyuda("Comprobar la integridad de la historia clínica", [
      { texto: "El sistema verifica al arrancar la cadena de la bitácora y la de los registros clínicos firmados, y deja el resultado en el registro de arranque." },
      { texto: "Si una edición hecha por fuera rompió la cadena, el aviso queda en ese registro; el servidor no se detiene para que el consultorio pueda seguir trabajando, pero la novedad tiene que revisarse." }
    ]));
  }

  $("boton-ayuda").addEventListener("click", abrirAyuda);

  $("boton-bloquear").addEventListener("click", function () {
    pedir("POST", "/api/session/lock").then(function (r) {
      if (r.ok) { mostrarBloqueo(); }
    });
  });

  function mostrarBloqueo() {
    $("bloqueo-nombre").textContent = sesion.usuario ? "Sesión de " + sesion.usuario.full_name : "";
    aviso("form-cambio", "");
    var select = $("cambio-usuario");
    limpiarNodo(select);
    mostrar("vista-bloqueo");

    pedir("GET", "/api/session/users").then(function (r) {
      var usuarios = r.datos.users || [];
      if (usuarios.length === 0) {
        select.appendChild(new Option("Ninguna cuenta tiene PIN configurado", ""));
        return;
      }
      usuarios.forEach(function (usuario) {
        select.appendChild(new Option(usuario.full_name + " (" + usuario.username + ")", String(usuario.id)));
      });
    });
  }

  $("boton-desbloquear").addEventListener("click", function () {
    pedir("POST", "/api/session/unlock").then(function (r) {
      if (!r.ok) { return; }
      pedir("GET", "/api/me").then(function (me) {
        if (me.ok) { entrar(me.datos); }
      });
    });
  });

  $("form-cambio").addEventListener("submit", function (evento) {
    evento.preventDefault();
    aviso("form-cambio", "");
    var datos = leer(this);
    if (!datos.user_id) { aviso("form-cambio", "Elija una cuenta."); return; }
    pedir("POST", "/api/session/switch", { user_id: parseInt(datos.user_id, 10), pin: datos.pin }).then(function (r) {
      if (r.ok) {
        $("form-cambio").reset();
        entrar(r.datos);
      } else {
        aviso("form-cambio", r.datos.error || "No se pudo cambiar de usuario.");
      }
    });
  });

  // --- Sección de pacientes ---------------------------------------------

  function camposActivos() {
    return pedir("GET", "/api/catalog/fields").then(function (r) {
      var campos = r.ok ? (r.datos.fields || []) : [];
      return campos.filter(function (campo) { return !campo.disabled; });
    });
  }

  function pintarPacientes() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Pacientes", "seccion-titulo"));

    var barra = texto("div", undefined, "barra-busqueda");
    var entrada = texto("input");
    entrada.type = "search";
    entrada.placeholder = "Buscar por nombre, documento o campo";
    barra.appendChild(entrada);
    barra.appendChild(boton("Buscar", "boton boton--secundario", function () { cargarLista(entrada.value); }));
    entrada.addEventListener("keydown", function (evento) {
      if (evento.key === "Enter") { evento.preventDefault(); cargarLista(entrada.value); }
    });
    if (puede("patients.create")) {
      barra.appendChild(boton("Nuevo paciente", "boton", function () { fichaPaciente(null); }));
    }
    if (puede("patients.import")) {
      barra.appendChild(boton("Importar planilla", "boton boton--secundario", function () { panelImportar(); }));
    }
    cont.appendChild(barra);

    var lista = texto("div", undefined, "lista-pacientes");
    lista.id = "lista-pacientes";
    cont.appendChild(lista);
    cargarLista("");
  }

  function cargarLista(texto) {
    var lista = $("lista-pacientes");
    if (!lista) { return; }
    limpiarNodo(lista);
    pedir("GET", "/api/patients?q=" + encodeURIComponent(texto || "")).then(function (r) {
      var pacientes = r.datos.patients || [];
      if (pacientes.length === 0) {
        lista.appendChild(textoDe("p", "No hay pacientes que coincidan.", "subtitulo"));
        return;
      }
      var tabla = textoDe("table", undefined, "tabla");
      var cabeza = textoDe("thead");
      var fila = textoDe("tr");
      ["Nombre", "Documento", "Teléfono", "Acciones"].forEach(function (titulo) {
        fila.appendChild(textoDe("th", titulo));
      });
      cabeza.appendChild(fila);
      tabla.appendChild(cabeza);
      var cuerpo = textoDe("tbody");
      pacientes.forEach(function (paciente) {
        var filaCuerpo = textoDe("tr");
        filaCuerpo.appendChild(textoDe("td", paciente.full_name));
        filaCuerpo.appendChild(textoDe("td", paciente.document_number || "—"));
        filaCuerpo.appendChild(textoDe("td", paciente.phone || "—"));
        var acciones = textoDe("td", undefined, "acciones");
        acciones.appendChild(boton("Abrir ficha", "boton boton--secundario", function () { fichaPaciente(paciente.id); }));
        if (puede("patients.update")) {
          acciones.appendChild(boton("Editar", "boton", function () { fichaPaciente(paciente.id, true); }));
        }
        filaCuerpo.appendChild(acciones);
        cuerpo.appendChild(filaCuerpo);
      });
      tabla.appendChild(cuerpo);
      lista.appendChild(tabla);
    });
  }

  // textoDe es un alias claro de texto() para las listas; evita confundir la
  // función con una variable local llamada igual.
  function textoDe(etiqueta, contenido, clase) { return texto(etiqueta, contenido, clase); }

  // botonEnviar crea un botón de tipo submit para los formularios.
  function botonEnviar(etiqueta, clase) {
    var el = texto("button", etiqueta, clase);
    el.type = "submit";
    return el;
  }

  // piePanel cierra un panel. El botón de salida va solo, en un pie con línea y
  // aire: pegado al último campo o al botón de guardar parece parte del
  // formulario y se termina cerrando lo que se quería guardar.
  function piePanel(panel) {
    var pie = texto("div", undefined, "pie-panel");
    pie.appendChild(boton("Cerrar", "boton boton--secundario", function () { panel.remove(); }));
    panel.appendChild(pie);
  }

  function fichaPaciente(id, editar) {
    var cont = $("contenido");
    limpiarPaneles("panel-ficha");
    var panel = texto("section", undefined, "panel panel-ficha");
    cont.appendChild(panel);

    Promise.all([camposActivos(), id ? pedir("GET", "/api/patients/" + id) : Promise.resolve({ ok: true, datos: {} })])
      .then(function (resultados) {
        var campos = resultados[0];
        var paciente = id ? (resultados[1].datos.patient || null) : null;
        if (id && !paciente) { panel.appendChild(texto("p", "No se pudo cargar la ficha.", "aviso aviso--error")); return; }

        // Un paciente existente se abre en modo lectura: la ficha se consulta
        // mucho más de lo que se edita, y así "Editar datos" es una acción
        // visible y no un formulario que parece editable sin serlo.
        var enEdicion = !paciente || editar === true;

        panel.appendChild(texto("h3", paciente ? paciente.full_name : "Nuevo paciente"));
        panel.appendChild(texto("p", enEdicion
          ? "Datos administrativos del paciente. Guardar no modifica la historia clínica."
          : "Datos administrativos del paciente.", "subtitulo"));

        var form = texto("form", undefined, "formulario" + (enEdicion ? "" : " formulario--lectura"));
        form.innerHTML =
          '<label>Nombre completo <input name="full_name" required></label>' +
          '<label>Tipo de documento <input name="document_type"></label>' +
          '<label>Número de documento <input name="document_number"></label>' +
          '<label>Fecha de nacimiento <input name="birth_date" placeholder="AAAA-MM-DD"></label>' +
          '<label>Teléfono <input name="phone"></label>' +
          '<label>Dirección <input name="address"></label>' +
          '<label>Correo <input name="email" type="email"></label>' +
          '<label>Contacto de emergencia <input name="emergency_contact_name"></label>' +
          '<label>Teléfono de emergencia <input name="emergency_contact_phone"></label>';
        panel.appendChild(form);

        if (paciente) {
          Object.keys(paciente).forEach(function (clave) {
            if (form.elements[clave]) { form.elements[clave].value = paciente[clave] || ""; }
          });
        }

        // Campos configurables vigentes del consultorio.
        campos.forEach(function (campo) {
          var valor = paciente && paciente.field_values ? (paciente.field_values[campo.key] || "") : "";
          var label = texto("label", campo.label + (campo.required ? " *" : ""));
          var control;
          if (campo.type === "select") {
            control = texto("select");
            (campo.options || []).forEach(function (opcion) {
              var opt = new Option(opcion, opcion);
              if (opcion === valor) { opt.selected = true; }
              control.appendChild(opt);
            });
          } else {
            control = texto("textarea");
            control.rows = campo.type === "textarea" ? 3 : 1;
            control.value = valor;
          }
          control.dataset.campo = campo.key;
          label.appendChild(control);
          form.appendChild(label);
        });

        if (!enEdicion) {
          Array.prototype.forEach.call(form.querySelectorAll("input, select, textarea"), function (control) {
            control.disabled = true;
          });
        }

        var error = texto("p", undefined, "aviso aviso--error");
        error.setAttribute("role", "alert");
        form.appendChild(error);

        if (enEdicion) {
          form.appendChild(botonEnviar(paciente ? "Guardar cambios" : "Registrar paciente", "boton"));
        }
        form.addEventListener("submit", function (evento) {
          evento.preventDefault();
          error.textContent = "";
          var datos = leer(form);
          datos.field_values = {};
          Array.prototype.forEach.call(form.querySelectorAll("[data-campo]"), function (control) {
            datos.field_values[control.dataset.campo] = control.value;
          });
          var peticion = id ? pedir("PUT", "/api/patients/" + id, datos) : pedir("POST", "/api/patients", datos);
          peticion.then(function (r) {
            if (r.ok) { fichaPaciente(r.datos.patient.id); cargarLista(""); }
            else { error.textContent = r.datos.error || "No se pudo guardar la ficha."; }
          });
        });

        if (paciente) {
          var acciones = texto("div", undefined, "acciones");
          if (puede("patients.update")) {
            if (enEdicion) {
              acciones.appendChild(boton("Cancelar edición", "boton boton--secundario", function () { fichaPaciente(paciente.id, false); }));
            } else {
              acciones.appendChild(boton("Editar datos", "boton", function () { fichaPaciente(paciente.id, true); }));
            }
          }
          if (puede("clinical.records.read")) {
            acciones.appendChild(boton("Historia clínica", "boton boton--secundario", function () { panelHistoria(paciente); }));
          }
          if (puede("patients.update")) {
            acciones.appendChild(boton(paciente.disabled ? "Habilitar" : "Deshabilitar", "boton boton--secundario", function () {
              pedir("POST", "/api/patients/" + paciente.id + (paciente.disabled ? "/enable" : "/disable")).then(function () {
                fichaPaciente(paciente.id);
                cargarLista("");
              });
            }));
          }
          if (puede("patients.data_authorization") || puede("patients.third_party")) {
            acciones.appendChild(boton("Autorizaciones", "boton boton--secundario", function () { panelAutorizaciones(paciente); }));
          }
          if (puede("clinical.records.read") && odontologiaHabilitada) {
            acciones.appendChild(boton("Odontograma", "boton boton--secundario", function () { panelOdontograma(paciente); }));
          }
          panel.appendChild(acciones);

          if (puede("patients.read")) {
            panel.appendChild(bloqueCorreccionAdministrativa(paciente, campos));
            // bloqueFallecimiento devuelve null cuando la cuenta no puede
            // registrar el fallecimiento y el titular está vivo: no hay bloque
            // que mostrar, así que no se agrega nada.
            var fallecimiento = bloqueFallecimiento(paciente);
            if (fallecimiento) { panel.appendChild(fallecimiento); }
          }
        }

        piePanel(panel);
        panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
      });
  }

  // bloqueFallecimiento muestra el estado de fallecimiento del titular y, si está
  // activo, un formulario para registrar la causa. Registrarlo habilita el acceso
  // a la historia clínica por familiares y causahabientes (Ley 1581, art. 24).
  function bloqueFallecimiento(paciente) {
    var seccion = texto("section", undefined, "fallecimiento");
    seccion.appendChild(texto("h3", "Fallecimiento"));

    if (!paciente.deceased && !puede("patients.deceased")) {
      return null;
    }

    if (paciente.deceased) {
      seccion.appendChild(texto("p", "Falleció el " + fechaDia(paciente.deceased_at) + ".", "subtitulo"));
      if (paciente.deceased_reason) {
        seccion.appendChild(texto("p", "Motivo: " + paciente.deceased_reason, "subtitulo"));
      }
      seccion.appendChild(texto("p",
        "La historia clínica puede entregarse a familiares y causahabientes cuando lo necesiten para defender sus derechos (Ley 1581, art. 24).",
        "subtitulo"));
      return seccion;
    }

    var form = texto("form", undefined, "formulario");
    form.innerHTML =
      '<label>Fecha de fallecimiento <input type="date" name="date"></label>' +
      '<label>Motivo <textarea name="reason" rows="3"></textarea></label>';

    if (paciente.deceased_recorded_at) {
      seccion.appendChild(texto("p", "Registrado por el consultorio el " + fecha(paciente.deceased_recorded_at), "subtitulo"));
    }

    form.appendChild(botonEnviar("Registrar fallecimiento", "boton boton--secundario"));
    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      var datos = leer(form); // el servidor valida que date y reason estén completos.
      pedir("POST", "/api/patients/" + paciente.id + "/deceased", datos).then(function (r) {
        if (!r.ok) { form.querySelector(".aviso").textContent = r.datos.error || "No se pudo registrar."; return; }
        fichaPaciente(paciente.id);
      });
    });
    form.appendChild(texto("p", undefined, "aviso"));

    seccion.appendChild(form);
    return seccion;
  }

  // --- Rectificación administrativa a solicitud del titular -------------

  // CAMPOS_ADMINISTRATIVOS son las nueve columnas administrativas de la ficha,
  // con su rótulo en español. Espeja el rótulo que el servidor guarda en cada
  // detalle de corrección. Un campo configurable se dirige con el prefijo
  // "field:" delante de la clave.
  var CAMPOS_ADMINISTRATIVOS = [
    { clave: "full_name", etiqueta: "Nombre completo" },
    { clave: "document_type", etiqueta: "Tipo de documento" },
    { clave: "document_number", etiqueta: "Número de documento" },
    { clave: "birth_date", etiqueta: "Fecha de nacimiento" },
    { clave: "phone", etiqueta: "Teléfono" },
    { clave: "address", etiqueta: "Dirección" },
    { clave: "email", etiqueta: "Correo electrónico" },
    { clave: "emergency_contact_name", etiqueta: "Nombre del contacto de emergencia" },
    { clave: "emergency_contact_phone", etiqueta: "Teléfono del contacto de emergencia" }
  ];

  // bloqueCorreccionAdministrativa muestra el historial de rectificaciones hechas
  // a solicitud del titular y, si la cuenta puede registrarlas, el formulario para
  // hacerlo. Corrige la ficha administrativa: nunca toca la historia clínica.
  function bloqueCorreccionAdministrativa(paciente, campos) {
    var seccion = texto("section", undefined, "rectificacion");
    seccion.appendChild(texto("h4", "Rectificación a solicitud del titular"));
    seccion.appendChild(texto("p", "Corrige los datos administrativos de la ficha cuando el titular lo pide. No modifica la historia clínica ni los actos ya documentados.", "subtitulo"));

    var historial = texto("div", undefined, "rectificacion-historial");
    seccion.appendChild(historial);
    cargarCorreccionesAdministrativas(paciente.id, historial);

    var form = formCorreccionAdministrativa(paciente, campos);
    if (form) { seccion.appendChild(form); }
    return seccion;
  }

  // cargarCorreccionesAdministrativas pinta el historial de la más reciente a la
  // más antigua, con quién la pidió, el motivo, la fecha y cada dato cambiado.
  function cargarCorreccionesAdministrativas(patientId, contenedor) {
    limpiarNodo(contenedor);
    pedir("GET", "/api/patients/" + patientId + "/administrative-corrections").then(function (r) {
      if (!r.ok) {
        contenedor.appendChild(texto("p", r.datos.error || "No se pudo leer el historial de rectificaciones.", "aviso aviso--error"));
        return;
      }
      var correcciones = r.datos.corrections || [];
      if (correcciones.length === 0) {
        contenedor.appendChild(texto("p", "Todavía no hay rectificaciones registradas.", "subtitulo"));
        return;
      }
      correcciones.forEach(function (correccion) {
        contenedor.appendChild(pintarCorreccionAdministrativa(correccion));
      });
    });
  }

  function pintarCorreccionAdministrativa(correccion) {
    var item = texto("div", undefined, "correccion");
    item.appendChild(texto("p", "Solicitó: " + (correccion.requested_by || "—") + " · " + fecha(correccion.created_at), "correccion__cabecera"));
    item.appendChild(texto("p", "Motivo: " + (correccion.reason || "—")));
    var cambios = texto("ul", undefined, "correccion__cambios");
    (correccion.changes || []).forEach(function (cambio) {
      cambios.appendChild(texto("li", (cambio.field_label || cambio.field_key) + ": " + valorDato(cambio.before) + " → " + valorDato(cambio.after)));
    });
    item.appendChild(cambios);
    return item;
  }

  // valorDato muestra un dato vacío como raya para que el antes/después se lea
  // aunque uno de los dos extremos no tuviera valor.
  function valorDato(valor) {
    return (valor === undefined || valor === null || valor === "") ? "—" : valor;
  }

  // formCorreccionAdministrativa arma el formulario para registrar una
  // rectificación. Solo se ofrece a quien tiene la capacidad de hacerlo; la
  // decisión real la toma el servidor.
  function formCorreccionAdministrativa(paciente, campos) {
    if (!puede("patients.administrative_correction")) { return null; }

    var form = texto("form", undefined, "formulario formulario--correccion");
    form.innerHTML =
      '<label>Quién lo solicita <input name="requested_by" placeholder="titular, representante…" required></label>' +
      '<label>Motivo <input name="reason" required></label>' +
      '<label>Dato a corregir <select name="field" required></select></label>' +
      '<label>Valor nuevo <input name="value" required></label>';

    var select = form.querySelector('select[name="field"]');
    select.appendChild(new Option("Elija un dato", ""));
    CAMPOS_ADMINISTRATIVOS.forEach(function (campo) {
      select.appendChild(new Option(campo.etiqueta, campo.clave));
    });
    (campos || []).forEach(function (campo) {
      select.appendChild(new Option(campo.label, "field:" + campo.key));
    });

    var error = texto("p", undefined, "aviso aviso--error");
    error.setAttribute("role", "alert");
    form.appendChild(error);
    form.appendChild(botonEnviar("Registrar rectificación", "boton"));

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      var datos = leer(form);
      if (!datos.field) { error.textContent = "Elija el dato a corregir."; return; }
      var cambios = {};
      cambios[datos.field] = datos.value;
      pedir("POST", "/api/patients/" + paciente.id + "/administrative-corrections", {
        requested_by: datos.requested_by,
        reason: datos.reason,
        changes: cambios
      }).then(function (r) {
        if (r.ok) {
          fichaPaciente(paciente.id);
          cargarLista("");
          return;
        }
        // Un dato que ya tiene ese valor no deja nada que registrar: se explica
        // en claro en lugar de mostrar el error crudo del servidor.
        if (r.estado === 409 && /ya tiene ese valor/i.test(r.datos.error || "")) {
          error.textContent = "El dato ya tiene ese valor: no hay nada que corregir.";
          return;
        }
        error.textContent = r.datos.error || "No se pudo registrar la rectificación.";
      });
    });
    return form;
  }

  // --- Historia clínica -------------------------------------------------

  // panelHistoria muestra la línea de tiempo de un paciente. Cada atención se
  // pinta junto a sus notas aclaratorias: el original nunca se reemplaza, se lee
  // con la corrección al lado para que el cambio quede a la vista.
  // panelHistoria abre la historia de un paciente. El segundo argumento permite
  // abrirla desde una cita de la agenda: en ese caso la atención que se registre
  // queda enlazada a la cita y la cierra, sin un paso manual aparte.
  function panelHistoria(paciente, opciones) {
    opciones = opciones || {};
    var cont = $("contenido");
    limpiarPaneles("panel-historia");
    var panel = texto("section", undefined, "panel panel-historia");
    panel.appendChild(texto("h3", "Historia clínica de " + paciente.full_name));
    panel.appendChild(texto("p", "Los registros firmados no se editan. Una corrección se agrega como nota aclaratoria y el original queda a la vista.", "subtitulo"));

    if (opciones.cita) {
      panel.appendChild(texto("p",
        "Atención de la cita del " + fecha(opciones.cita.starts_at) + " con " + opciones.cita.professional_name +
        ". Al registrarla, la cita se cierra y queda enlazada a esta historia.",
        "aviso aviso--advertencia aviso--cita"));
    }

    // Alergias y antecedentes van antes de la línea de tiempo: una alergia
    // vigente es un dato de seguridad que debe verse sin desplazarse.
    panel.appendChild(bloqueAntecedentes(paciente));

    var lista = texto("div", undefined, "historia-linea");
    panel.appendChild(lista);

    // Abrir la historia es leer lo que ya está registrado, no empezar a
    // escribir: el alta de una atención nueva queda plegada y solo se despliega
    // cuando el profesional lo pide. La excepción es la atención que nace de una
    // cita, donde el motivo de abrir la historia es justamente registrarla.
    var nueva = null;
    if (puede("clinical.records.write")) {
      nueva = texto("details", undefined, "plegable");
      nueva.open = Boolean(opciones.cita);
      nueva.appendChild(texto("summary", "Registrar nueva atención", "plegable__resumen"));
      var cuerpoNueva = texto("div", undefined, "plegable__cuerpo");
      cuerpoNueva.appendChild(formNuevaAtencion(paciente, panel, opciones));
      nueva.appendChild(cuerpoNueva);
      panel.appendChild(nueva);
    }

    piePanel(panel);
    cont.appendChild(panel);
    recargarHistoria(panel, paciente);

    // El panel se abre debajo del índice de pacientes: sin este desplazamiento
    // el clic parece no hacer nada y la historia queda fuera de la vista. Con
    // cita, el destino es el formulario, que es lo que se viene a escribir.
    var formulario = (opciones.cita && nueva) ? nueva.querySelector(".formulario--atencion") : null;
    if (formulario) {
      formulario.scrollIntoView({ behavior: "smooth", block: "center" });
    } else {
      panel.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  }

  function recargarHistoria(panel, paciente) {
    var lista = panel.querySelector(".historia-linea");
    if (!lista) { return; }
    limpiarNodo(lista);
    pedir("GET", "/api/patients/" + paciente.id + "/clinical/records").then(function (r) {
      if (!r.ok) {
        lista.appendChild(texto("p", r.datos.error || "No se pudo abrir la historia.", "aviso aviso--error"));
        return;
      }
      var registros = r.datos.records || [];
      if (registros.length === 0) {
        lista.appendChild(texto("p", "Todavía no hay atenciones registradas.", "subtitulo"));
        return;
      }
      nombresDeProfesionales().then(function (nombres) {
        pintarLineaTiempo(lista, paciente, registros, nombres);
      });
    });
  }

  // nombresDeProfesionales traduce los identificadores que traen los registros a
  // nombres legibles. Es contexto, no un requisito: si el usuario no puede leer
  // la agenda, la historia se muestra igual sin el nombre del profesional.
  var nombresProfesionales = null;

  function nombresDeProfesionales() {
    if (nombresProfesionales) { return Promise.resolve(nombresProfesionales); }
    if (!puede("appointments.read")) {
      nombresProfesionales = {};
      return Promise.resolve(nombresProfesionales);
    }
    return pedir("GET", "/api/appointments/professionals").then(function (r) {
      var mapa = {};
      (r.ok ? (r.datos.professionals || []) : []).forEach(function (prof) {
        mapa[prof.id] = prof.full_name;
      });
      nombresProfesionales = mapa;
      return mapa;
    });
  }

  // pintarLineaTiempo agrupa cada aclaración bajo el registro que corrige.
  // Una aclaración cuyo original no venga en la lista se muestra sola: nunca se
  // oculta un registro clínico por un problema de agrupación.
  function pintarLineaTiempo(lista, paciente, registros, nombres) {
    var grupos = [];
    var porId = {};
    registros.forEach(function (registro) {
      if (registro.kind === "encounter") {
        var grupo = { atencion: registro, aclaraciones: [] };
        grupos.push(grupo);
        porId[registro.id] = grupo;
        return;
      }
      var destino = porId[registro.corrects_record_id];
      if (destino) {
        destino.aclaraciones.push(registro);
        porId[registro.id] = destino;
      } else {
        var suelto = { atencion: registro, aclaraciones: [] };
        grupos.push(suelto);
        porId[registro.id] = suelto;
      }
    });
    grupos.forEach(function (grupo) { lista.appendChild(pintarEntrada(paciente, grupo, nombres || {})); });
  }

  function pintarEntrada(paciente, grupo, nombres) {
    var atencion = grupo.atencion;
    var entrada = texto("article", undefined, "historia-entrada");

    var cabecera = texto("div", undefined, "historia-entrada__cabecera");
    var cuando = texto("div", undefined, "historia-entrada__fecha");
    cuando.appendChild(texto("strong", fechaHoraHistoria(atencion.created_at)));
    var profesional = nombres[atencion.professional_id] || nombres[atencion.created_by];
    if (profesional) { cuando.appendChild(texto("span", profesional, "historia-entrada__profesional")); }
    cabecera.appendChild(cuando);
    cabecera.appendChild(insignia(atencion));
    entrada.appendChild(cabecera);

    if (atencion.kind === "correction") {
      // Una aclaración huérfana se muestra con su propio contenido estructurado.
      entrada.appendChild(pintarAclaracion(atencion, paciente, entrada));
    } else {
      entrada.appendChild(pintarContenidoAtencion(atencion));

      var acciones = texto("div", undefined, "acciones");
      if (!atencion.signed && puede("clinical.records.write")) {
        acciones.appendChild(boton("Editar borrador", "boton boton--secundario", function () {
          formEditarBorrador(entrada, acciones, paciente, atencion);
        }));
        acciones.appendChild(boton("Firmar y cerrar", "boton", function () {
          if (!window.confirm("Al firmar, la atención queda cerrada y no podrá editarse. ¿Continuar?")) { return; }
          pedir("POST", "/api/clinical/records/" + atencion.id + "/sign").then(function (r) {
            if (r.ok) { recargarHistoria(entrada.closest(".panel-historia"), paciente); }
            else { window.alert(r.datos.error || "No se pudo firmar la atención."); }
          });
        }));
      }
      if (atencion.signed && puede("clinical.records.correct")) {
        acciones.appendChild(boton("Agregar aclaración", "boton boton--secundario", function () {
          formAclaracion(entrada, paciente, atencion);
        }));
      }
      // Botón para generar documentos desde la atención (solo atenciones firmadas).
      if (atencion.signed && puede("documents.issue")) {
        acciones.appendChild(boton("Generar documentos", "boton boton--secundario", function () {
          formGenerarDocumento(entrada, acciones, paciente, atencion);
        }));
      }
      if (acciones.children.length > 0) { entrada.appendChild(acciones); }

      // Los adjuntos cuelgan de la atención concreta: van dentro de su fila.
      entrada.appendChild(bloqueAdjuntos(atencion));

      // Bloque de documentos emitidos asociados a esta atención.
      if (atencion.signed && puede("documents.read") && atencion.documents && atencion.documents.length > 0) {
        entrada.appendChild(bloqueDocumentosAtencion(atencion));
      }
    }

    grupo.aclaraciones.forEach(function (aclaracion) {
      entrada.appendChild(pintarAclaracion(aclaracion, paciente, entrada));
    });

    return entrada;
  }

  // formEditarBorrador abre el contenido del borrador en un formulario en línea,
  // bajo las acciones de la atención. No se usa window.prompt: el cliente
  // embebido de la aplicación no lo implementa, así que el clic se quedaría sin
  // hacer nada y el profesional perdería la edición.
  function formEditarBorrador(entrada, acciones, paciente, atencion) {
    var existente = entrada.querySelector(".formulario--borrador");
    if (existente) { existente.remove(); }

    var form = texto("form", undefined, "formulario formulario--borrador");
    form.innerHTML =
      '<label>Contenido de la atención <textarea name="content" rows="8" required></textarea></label>' +
      '<p class="aviso aviso--error" role="alert"></p>';
    var area = form.querySelector('textarea[name="content"]');
    area.value = atencion.content || "";
    var error = form.querySelector(".aviso--error");

    var botones = texto("div", undefined, "acciones");
    botones.appendChild(botonEnviar("Guardar borrador", "boton"));
    botones.appendChild(boton("Cancelar", "boton boton--secundario", function () { form.remove(); }));
    form.appendChild(botones);

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      var contenido = area.value.trim();
      if (contenido === "") { error.textContent = "El contenido de la atención no puede quedar vacío."; return; }
      pedir("PUT", "/api/clinical/records/" + atencion.id, { content: contenido }).then(function (r) {
        if (r.ok) { recargarHistoria(entrada.closest(".panel-historia"), paciente); return; }
        error.textContent = r.datos.error || "No se pudo editar el borrador.";
      });
    });

    acciones.parentNode.insertBefore(form, acciones.nextSibling);
    area.focus();
    return form;
  }

  // formGenerarDocumento abre un formulario en línea para emitir un documento
  // clínico (receta, incapacidad, recomendaciones) asociado a la atención.
  // Pre-carga los marcadores desde el contenido de la atención.
  function formGenerarDocumento(entrada, acciones, paciente, atencion) {
    var existente = entrada.querySelector(".formulario--documento-atencion");
    if (existente) { existente.remove(); }

    var secciones = seccionesDeAtencion(atencion.content);
    var valores = {};
    secciones.forEach(function (s) {
      var clave = s.etiqueta.trim().toLowerCase()
        .replace(/[áàäâ]/g, "a")
        .replace(/[éèëê]/g, "e")
        .replace(/[íìïî]/g, "i")
        .replace(/[óòöô]/g, "o")
        .replace(/[úùüû]/g, "u")
        .replace(/\s+/g, "_")
        .replace(/[^a-z0-9_]/g, "");
      if (clave) { valores[clave] = s.valor; }
    });
    // Mapear etiquetas comunes a los marcadores de las plantillas
    var mapa = {
      "motivo_de_consulta": "motivo",
      "enfermedad_actual": "motivo",
      "diagnostico": "diagnostico",
      "recomendaciones": "recomendaciones"
    };
    Object.keys(mapa).forEach(function (k) {
      if (valores[k] && !valores[mapa[k]]) { valores[mapa[k]] = valores[k]; }
    });
    // La receta pide «medicamentos»; si la atención solo tiene un plan, se usa
    // ese texto como propuesta inicial y el médico lo ajusta.
    if (valores.plan && !valores.medicamentos) { valores.medicamentos = valores.plan; }

    var form = texto("form", undefined, "formulario formulario--documento-atencion");
    form.innerHTML =
      '<h4>Generar documento para esta atención</h4>' +
      '<label>Tipo de documento <select name="type_code" required></select></label>' +
      '<div id="campos-documento-atencion" class="campos-emision"></div>' +
      '<p class="aviso aviso--error" role="alert"></p>' +
      '<div class="acciones"><button type="submit" class="boton">Emitir</button><button type="button" class="boton boton--secundario">Cancelar</button></div>';

    var select = form.querySelector('[name="type_code"]');
    var campos = form.querySelector('#campos-documento-atencion');
    var error = form.querySelector(".aviso--error");
    var tiposPorCodigo = {};

    // Cargar tipos de documento clínicos con plantilla publicada
    pedir("GET", "/api/document-templates").then(function (r) {
      if (!r.ok) {
        select.appendChild(new Option("No se pudieron leer los tipos", ""));
        return;
      }
      var listos = (r.datos.templates || []).filter(function (item) {
        return item.has_template && item.type && item.type.enabled &&
          (item.type.code === "prescription" || item.type.code === "incapacity" || item.type.code === "recommendations");
      });
      if (listos.length === 0) {
        select.appendChild(new Option("No hay tipos clínicos con plantilla publicada", ""));
        return;
      }
      select.appendChild(new Option("Elija un tipo de documento", ""));
      listos.forEach(function (item) {
        tiposPorCodigo[item.type.code] = item.type;
        select.appendChild(new Option(item.type.name + " (" + item.type.number_prefix + ")", item.type.code));
      });
    });

    select.addEventListener("change", function () {
      var tipo = tiposPorCodigo[select.value];
      limpiarNodo(campos);
      error.textContent = "";
      if (!tipo) { return; }

      pedir("GET", "/api/document-templates/" + encodeURIComponent(tipo.code)).then(function (r) {
        if (!r.ok) {
          campos.appendChild(texto("p", r.datos.error || "No se pudo leer la plantilla.", "aviso aviso--error"));
          return;
        }
        var vigente = (r.datos.versions || [])[0];
        if (!vigente) {
          campos.appendChild(texto("p", "Este tipo no tiene una plantilla publicada.", "aviso aviso--error"));
          return;
        }
        var claves = marcadoresPropios(vigente.body);
        if (claves.length === 0) {
          campos.appendChild(texto("p", "La plantilla no pide datos adicionales.", "subtitulo"));
          return;
        }
        claves.forEach(function (clave) {
          var etiqueta = texto("label", nombreMarcador(clave));
          var area = texto("textarea");
          area.rows = 2;
          area.name = clave;
          area.placeholder = "Se completa con la atención; podés ajustarlo antes de emitir";
          // Pre-cargar desde la atención
          if (valores[clave]) { area.value = valores[clave]; }
          etiqueta.appendChild(area);
          campos.appendChild(etiqueta);
        });
      });
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      var tipo = tiposPorCodigo[select.value];
      if (!tipo) { error.textContent = "Elija un tipo de documento."; return; }

      var body = { type_code: tipo.code, patient_id: paciente.id, record_id: atencion.id };
      var areas = campos.querySelectorAll('textarea[name]');
      areas.forEach(function (a) { body[a.name] = a.value; });

      pedir("POST", "/api/documents", body).then(function (r) {
        if (!r.ok) {
          error.textContent = r.datos.error || "No se pudo emitir el documento.";
          return;
        }
        form.remove();
        recargarHistoria(entrada.closest(".panel-historia"), paciente);
      });
    });

    form.querySelector('button[type="button"]').addEventListener("click", function () { form.remove(); });

    acciones.parentNode.insertBefore(form, acciones.nextSibling);
    select.focus();
    return form;
  }

  // bloqueDocumentosAtencion muestra los documentos emitidos asociados a la atención.
  function bloqueDocumentosAtencion(atencion) {
    var panel = texto("div", undefined, "historia-documentos");
    panel.appendChild(texto("h5", "Documentos de la atención"));
    var lista = texto("div", undefined, "historia-documentos__lista");
    atencion.documents.forEach(function (doc) {
      var tarjeta = texto("div", undefined, "historia-documentos__tarjeta");
      tarjeta.appendChild(texto("strong", doc.type_name + " · " + doc.number));
      tarjeta.appendChild(texto("p", fecha(doc.issued_at), "subtitulo"));
      if (doc.title) { tarjeta.appendChild(texto("p", doc.title, "subtitulo")); }
      tarjeta.appendChild(enlaceDescargaPDF(doc));
      lista.appendChild(tarjeta);
    });
    panel.appendChild(lista);
    return panel;
  }

  // fechaHoraHistoria muestra cuándo ocurrió la atención en el orden en que se
  // lee una historia: primero el día y la hora, después el contenido.
  function fechaHoraHistoria(valor) {
    if (!valor) { return ""; }
    var d = new Date(valor);
    if (isNaN(d.getTime())) { return String(valor); }
    var dia = d.toLocaleDateString("es", { day: "2-digit", month: "long", year: "numeric" });
    var hora = d.toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit" });
    return dia + " · " + hora;
  }

  // seccionesDeAtencion parte el texto de una atención en pares etiqueta/valor.
  // El contenido se guarda como líneas «Etiqueta: valor»; una línea sin etiqueta
  // continúa el valor anterior, así un párrafo escrito dentro de un campo no
  // pierde su lugar en la lectura.
  function seccionesDeAtencion(contenido) {
    var secciones = [];
    String(contenido || "").split("\n").forEach(function (linea) {
      var limpia = linea.trim();
      if (limpia === "") { return; }
      var corte = limpia.indexOf(":");
      if (corte > 0 && corte <= 60) {
        secciones.push({
          etiqueta: limpia.slice(0, corte).trim(),
          valor: limpia.slice(corte + 1).trim()
        });
        return;
      }
      if (secciones.length > 0) {
        var ultima = secciones[secciones.length - 1];
        ultima.valor = ultima.valor === "" ? limpia : ultima.valor + "\n" + limpia;
        return;
      }
      secciones.push({ etiqueta: "", valor: limpia });
    });
    return secciones;
  }

  // pintarContenidoAtencion muestra la atención como se lee en un consultorio:
  // el motivo y el diagnóstico arriba, y el resto de los campos en una grilla
  // etiquetada. El texto original no se altera: solo se ordena para leerlo.
  function pintarContenidoAtencion(atencion) {
    var secciones = seccionesDeAtencion(atencion.content);
    var bloque = texto("div", undefined, "historia-contenido");
    if (secciones.length === 0) {
      bloque.appendChild(texto("p", "(sin contenido)", "subtitulo"));
      return bloque;
    }

    var destacadas = secciones.filter(function (seccion) {
      return /^motivo/i.test(seccion.etiqueta) || /^diagn[oó]stico/i.test(seccion.etiqueta);
    });
    if (destacadas.length > 0) {
      var resumen = texto("div", undefined, "historia-resumen");
      destacadas.forEach(function (seccion) {
        var linea = texto("p", undefined, "historia-resumen__linea");
        linea.appendChild(texto("span", seccion.etiqueta, "historia-resumen__etiqueta"));
        linea.appendChild(texto("strong", seccion.valor || "—"));
        resumen.appendChild(linea);
      });
      bloque.appendChild(resumen);
    }

    var resto = secciones.filter(function (seccion) { return destacadas.indexOf(seccion) === -1; });
    if (resto.length > 0) {
      var grilla = texto("div", undefined, "historia-campos");
      resto.forEach(function (seccion) {
        var campo = texto("div", undefined, "historia-campo");
        if (seccion.etiqueta) { campo.appendChild(texto("span", seccion.etiqueta, "historia-campo__etiqueta")); }
        campo.appendChild(texto("div", seccion.valor || "—", "historia-campo__valor"));
        grilla.appendChild(campo);
      });
      bloque.appendChild(grilla);
    }
    return bloque;
  }

  // pintarAclaracion pinta la nota con su estructura obligatoria. Si todavía no
  // está firmada, ofrece cerrarla: una aclaración en borrador aún se puede
  // completar, pero no se considera parte definitiva de la historia.
  function pintarAclaracion(aclaracion, paciente, entrada) {
    var nota = texto("div", undefined, "historia-aclaracion");
    nota.appendChild(texto("p", fecha(aclaracion.created_at) + " · nota aclaratoria", "historia-aclaracion__titulo"));
    nota.appendChild(texto("p", "Decía: " + aclaracion.previous_text));
    nota.appendChild(texto("p", "Debía decir: " + aclaracion.corrected_text));
    nota.appendChild(texto("p", "Motivo: " + aclaracion.reason, "subtitulo"));

    // Una aclaración no reescribe los documentos ya emitidos: el aviso evita
    // que alguien dé por corregido un consentimiento o una receta congelados.
    var afectados = aclaracion.affected_documents || [];
    if (afectados.length > 0) {
      var detalle = afectados.map(function (documento) {
        return documento.number + " (" + (documento.type_name || documento.type_code) + ")";
      }).join(", ");
      var aviso = texto("p", "Documentos ya emitidos: " + detalle +
        ". No cambian con esta aclaración; si la corrección toca sus datos, emití uno nuevo.",
        "aviso aviso--advertencia");
      aviso.setAttribute("role", "status");
      nota.appendChild(aviso);
    }

    if (!aclaracion.signed && puede("clinical.records.sign")) {
      var acciones = texto("div", undefined, "acciones");
      acciones.appendChild(boton("Firmar aclaración", "boton", function () {
        if (!window.confirm("Al firmar, la aclaración queda cerrada. ¿Continuar?")) { return; }
        pedir("POST", "/api/clinical/records/" + aclaracion.id + "/sign").then(function (r) {
          if (r.ok) { recargarHistoria(entrada.closest(".panel-historia"), paciente); }
          else { window.alert(r.datos.error || "No se pudo firmar la aclaración."); }
        });
      }));
      nota.appendChild(acciones);
    }
    return nota;
  }

  function insignia(registro) {
    if (registro.kind === "correction") {
      return registro.signed
        ? texto("span", "Aclaración", "insignia insignia--aclaracion")
        : texto("span", "Borrador", "insignia insignia--borrador");
    }
    return registro.signed
      ? texto("span", "Firmada", "insignia insignia--firmada")
      : texto("span", "Borrador", "insignia insignia--borrador");
  }

  function formAclaracion(entrada, paciente, atencion) {
    if (entrada.querySelector(".formulario--aclaracion")) { return; }
    var form = texto("form", undefined, "formulario formulario--aclaracion");
    form.innerHTML =
      '<label>Qué decía <textarea name="previous_text" rows="2"></textarea></label>' +
      '<label>Qué debía decir <textarea name="corrected_text" rows="2"></textarea></label>' +
      '<label>Motivo <textarea name="reason" rows="2"></textarea></label>';
    form.elements.previous_text.value = atencion.content;
    var error = texto("p", undefined, "aviso aviso--error");
    error.setAttribute("role", "alert");
    form.appendChild(error);
    var acciones = texto("div", undefined, "acciones");
    acciones.appendChild(botonEnviar("Agregar aclaración", "boton"));
    acciones.appendChild(boton("Cancelar", "boton boton--secundario", function () { form.remove(); }));
    form.appendChild(acciones);
    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      pedir("POST", "/api/clinical/records/" + atencion.id + "/corrections", leer(form)).then(function (r) {
        if (r.ok) { recargarHistoria(entrada.closest(".panel-historia"), paciente); }
        else { error.textContent = r.datos.error || "No se pudo agregar la aclaración."; }
      });
    });
    entrada.appendChild(form);
    form.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }

  // --- Alergias y antecedentes ------------------------------------------

  // Etiquetas de las categorías de antecedentes, tal como las define el servidor.
  var CATEGORIAS_ANTECEDENTE = {
    personal: "Personales",
    familiar: "Familiares",
    quirurgico: "Quirúrgicos",
    medicacion: "Medicación"
  };

  // bloqueAntecedentes reúne alergias y antecedentes vigentes del paciente más sus
  // formularios de alta. Las alergias se destacan porque son un dato de seguridad.
  // Se recarga solo tras cada cambio, sin volver a pintar la historia clínica.
  function bloqueAntecedentes(paciente) {
    var seccion = texto("section", undefined, "antecedentes");
    seccion.appendChild(texto("h4", "Alergias y antecedentes"));

    var alergiasVigentes = texto("div", undefined, "alergias-vigentes");
    seccion.appendChild(alergiasVigentes);

    var antecedentesVigentes = texto("div", undefined, "antecedentes-vigentes");
    seccion.appendChild(antecedentesVigentes);

    var historial = texto("details", undefined, "antecedentes-historial");
    historial.appendChild(texto("summary", "Historial resuelto"));
    var historialLista = texto("div");
    historial.appendChild(historialLista);
    seccion.appendChild(historial);

    if (puede("clinical.records.write")) {
      var nueva = texto("details", undefined, "plegable");
      nueva.appendChild(texto("summary", "Registrar alergia o antecedente", "plegable__resumen"));
      var cuerpo = texto("div", undefined, "plegable__cuerpo");
      cuerpo.appendChild(formAlergia(paciente, recargar));
      cuerpo.appendChild(formAntecedente(paciente, recargar));
      nueva.appendChild(cuerpo);
      seccion.appendChild(nueva);
    }

    function recargar() {
      Promise.all([
        pedir("GET", "/api/patients/" + paciente.id + "/allergies"),
        pedir("GET", "/api/patients/" + paciente.id + "/history")
      ]).then(function (resultados) {
        pintarAlergiasVigentes(alergiasVigentes, resultados[0].datos.current_allergies || [], paciente, recargar);
        pintarAntecedentesVigentes(antecedentesVigentes, resultados[1].datos.current_history || [], paciente, recargar);
        pintarHistorialResuelto(historialLista, resultados[0].datos.allergies || [], resultados[1].datos.history || []);
      });
    }
    recargar();
    return seccion;
  }

  function pintarAlergiasVigentes(contenedor, alergias, paciente, recargar) {
    limpiarNodo(contenedor);
    if (alergias.length === 0) {
      contenedor.appendChild(texto("p", "Sin alergias registradas.", "alergias-vigentes__vacio"));
      return;
    }
    alergias.forEach(function (alergia) {
      var caja = texto("div", undefined, "alergia");
      caja.appendChild(texto("p", "Alergia: " + alergia.substance, "alergia__sustancia"));
      caja.appendChild(texto("p", "Reacción: " + (alergia.reaction || "no especificada")));
      if (alergia.notes) { caja.appendChild(texto("p", "Notas: " + alergia.notes, "subtitulo")); }
      if (puede("clinical.records.write")) {
        caja.appendChild(boton("Resolver", "boton boton--secundario", function () {
          resolverContenido("/api/patients/" + paciente.id + "/allergies/" + alergia.id + "/resolve", recargar, caja);
        }));
      }
      contenedor.appendChild(caja);
    });
  }

  function pintarAntecedentesVigentes(contenedor, antecedentes, paciente, recargar) {
    limpiarNodo(contenedor);
    if (antecedentes.length === 0) {
      contenedor.appendChild(texto("p", "Sin antecedentes registrados.", "subtitulo"));
      return;
    }
    var grupos = {};
    var orden = [];
    antecedentes.forEach(function (antecedente) {
      if (!grupos[antecedente.category]) { grupos[antecedente.category] = []; orden.push(antecedente.category); }
      grupos[antecedente.category].push(antecedente);
    });
    orden.forEach(function (categoria) {
      contenedor.appendChild(texto("h5", "Antecedentes " + (CATEGORIAS_ANTECEDENTE[categoria] || categoria).toLowerCase()));
      grupos[categoria].forEach(function (antecedente) {
        var item = texto("div", undefined, "antecedente");
        item.appendChild(texto("p", antecedente.description + (antecedente.detail ? " · " + antecedente.detail : "")));
        if (puede("clinical.records.write")) {
          item.appendChild(boton("Resolver", "boton boton--secundario", function () {
            resolverContenido("/api/patients/" + paciente.id + "/history/" + antecedente.id + "/resolve", recargar, item);
          }));
        }
        contenedor.appendChild(item);
      });
    });
  }

  // El historial resuelto queda plegado: no compite con lo vigente, pero sigue a
  // la vista con su motivo de resolución.
  function pintarHistorialResuelto(contenedor, alergias, antecedentes) {
    limpiarNodo(contenedor);
    var resueltas = alergias.filter(function (alergia) { return alergia.resolved; });
    var resueltos = antecedentes.filter(function (antecedente) { return antecedente.resolved; });
    if (resueltas.length === 0 && resueltos.length === 0) {
      contenedor.appendChild(texto("p", "Nada resuelto.", "subtitulo"));
      return;
    }
    resueltas.forEach(function (alergia) {
      contenedor.appendChild(texto("p", "Alergia: " + alergia.substance + " · resuelta" + (alergia.resolve_reason ? " (" + alergia.resolve_reason + ")" : ""), "subtitulo"));
    });
    resueltos.forEach(function (antecedente) {
      contenedor.appendChild(texto("p", "Antecedente: " + antecedente.description + " · resuelto" + (antecedente.resolve_reason ? " (" + antecedente.resolve_reason + ")" : ""), "subtitulo"));
    });
  }

  // pedirMotivo pide un motivo con un formulario en línea, junto a la acción que
  // lo necesita. No se usa window.prompt: el cliente embebido no lo implementa
  // y el clic se quedaría sin hacer nada.
  function pedirMotivo(contenedor, opciones) {
    opciones = opciones || {};
    if (!contenedor) { return null; }
    var existente = contenedor.querySelector(".formulario--motivo");
    if (existente) { existente.remove(); }

    var form = texto("form", undefined, "formulario formulario--motivo");
    form.innerHTML =
      '<label>' + (opciones.etiqueta || "Motivo") +
      ' <textarea name="motivo" rows="2" required></textarea></label>' +
      '<p class="aviso aviso--error" role="alert"></p>';
    var area = form.querySelector('textarea[name="motivo"]');
    var error = form.querySelector(".aviso--error");

    var botones = texto("div", undefined, "acciones");
    botones.appendChild(botonEnviar(opciones.boton || "Confirmar", "boton"));
    botones.appendChild(boton("Cancelar", "boton boton--secundario", function () { form.remove(); }));
    form.appendChild(botones);

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      var motivo = area.value.trim();
      if (motivo === "") { error.textContent = "Escriba el motivo: queda registrado."; return; }
      opciones.alConfirmar(motivo, function (fallo) {
        if (fallo) { error.textContent = fallo; return; }
        form.remove();
      });
    });

    contenedor.appendChild(form);
    area.focus();
    return form;
  }

  // resolverContenido pide el motivo y deja de considerar vigente un registro sin
  // borrarlo: alergias y antecedentes comparten el mismo gesto.
  function resolverContenido(ruta, recargar, contenedor) {
    pedirMotivo(contenedor, {
      etiqueta: "Motivo de la resolución (queda registrado)",
      alConfirmar: function (motivo, fallo) {
        pedir("POST", ruta, { reason: motivo }).then(function (r) {
          if (r.ok) { recargar(); return; }
          fallo(r.datos.error || "No se pudo resolver.");
        });
      }
    });
  }

  function formAlergia(paciente, recargar) {
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Sustancia <input name="substance" required></label>' +
      '<label>Reacción <input name="reaction"></label>' +
      '<label>Notas <input name="notes"></label>' +
      '<button type="submit">Registrar alergia</button>';
    var error = texto("p", undefined, "aviso aviso--error");
    error.setAttribute("role", "alert");
    form.appendChild(error);
    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      pedir("POST", "/api/patients/" + paciente.id + "/allergies", leer(form)).then(function (r) {
        if (r.ok) { form.reset(); recargar(); }
        else { error.textContent = r.datos.error || "No se pudo registrar la alergia."; }
      });
    });
    return form;
  }

  function formAntecedente(paciente, recargar) {
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Categoría <select name="category">' +
      '<option value="personal">Personal</option>' +
      '<option value="familiar">Familiar</option>' +
      '<option value="quirurgico">Quirúrgico</option>' +
      '<option value="medicacion">Medicación</option>' +
      '</select></label>' +
      '<label>Descripción <input name="description" required></label>' +
      '<label>Detalle <input name="detail"></label>' +
      '<button type="submit">Registrar antecedente</button>';
    var error = texto("p", undefined, "aviso aviso--error");
    error.setAttribute("role", "alert");
    form.appendChild(error);
    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      pedir("POST", "/api/patients/" + paciente.id + "/history", leer(form)).then(function (r) {
        if (r.ok) { form.reset(); recargar(); }
        else { error.textContent = r.datos.error || "No se pudo registrar el antecedente."; }
      });
    });
    return form;
  }

  // --- Adjuntos de la atención ------------------------------------------

  // bloqueAdjuntos lista los adjuntos de una atención y permite subir uno nuevo.
  // El enlace de descarga apunta al endpoint que entrega los bytes del archivo.
  function bloqueAdjuntos(atencion) {
    var bloque = texto("div", undefined, "adjuntos");
    bloque.appendChild(texto("h5", "Adjuntos", "adjuntos__titulo"));
    var lista = texto("div", undefined, "adjuntos__lista");
    bloque.appendChild(lista);

    var error = texto("p", undefined, "aviso aviso--error");
    error.setAttribute("role", "alert");
    bloque.appendChild(error);

    if (puede("clinical.records.write")) {
      var form = texto("form", undefined, "formulario formulario--adjunto");
      var etiqueta = texto("label", "Agregar archivo");
      var archivo = texto("input");
      archivo.type = "file";
      archivo.name = "file";
      archivo.required = true;
      etiqueta.appendChild(archivo);
      form.appendChild(etiqueta);
      form.appendChild(botonEnviar("Subir adjunto", "boton"));
      form.addEventListener("submit", function (evento) {
        evento.preventDefault();
        error.textContent = "";
        var seleccionado = archivo.files && archivo.files[0];
        if (!seleccionado) { error.textContent = "Elija un archivo."; return; }
        if (seleccionado.size > TAMANO_ADJUNTO) {
          error.textContent = "El archivo supera el tamaño máximo permitido (25 MB).";
          return;
        }
        var datos = new FormData();
        datos.append("file", seleccionado);
        enviarArchivo("/api/clinical/records/" + atencion.id + "/attachments", datos).then(function (r) {
          if (r.ok) { archivo.value = ""; cargarAdjuntos(atencion.id, lista); }
          else if (r.estado === 413) { error.textContent = "El archivo supera el tamaño máximo permitido (25 MB)."; }
          else { error.textContent = r.datos.error || "No se pudo subir el adjunto."; }
        });
      });
      bloque.appendChild(form);
    }

    cargarAdjuntos(atencion.id, lista);
    return bloque;
  }

  function cargarAdjuntos(recordId, lista) {
    limpiarNodo(lista);
    pedir("GET", "/api/clinical/records/" + recordId + "/attachments").then(function (r) {
      if (!r.ok) {
        lista.appendChild(texto("p", r.datos.error || "No se pudieron leer los adjuntos.", "subtitulo"));
        return;
      }
      var adjuntos = r.datos.attachments || [];
      if (adjuntos.length === 0) {
        lista.appendChild(texto("p", "Sin adjuntos.", "subtitulo"));
        return;
      }
      adjuntos.forEach(function (adjunto) {
        var item = texto("div", undefined, "adjunto");
        var enlace = texto("a", adjunto.filename || ("Adjunto " + adjunto.id));
        enlace.href = "/api/clinical/attachments/" + adjunto.id;
        enlace.setAttribute("download", "");
        item.appendChild(enlace);
        item.appendChild(texto("span", " · " + (adjunto.media_type || "tipo desconocido") + " · " + formatoBytes(adjunto.size_bytes), "subtitulo"));
        lista.appendChild(item);
      });
    });
  }

  // --- Nueva atención desde la plantilla de la especialidad -------------

  // formNuevaAtencion arma el contenido de la atención a partir de las secciones
  // de la plantilla de la especialidad elegida. Sigue enviando un texto libre: la
  // plantilla solo define cómo se compone ese texto en el cliente, en líneas
  // «Etiqueta: valor», y el registro firmado no cambia de formato.
  function formNuevaAtencion(paciente, panel, opciones) {
    opciones = opciones || {};
    var form = texto("form", undefined, "formulario formulario--atencion");

    var selector = texto("label", "Especialidad (plantilla)");
    var especialidades = texto("select");
    especialidades.appendChild(new Option("Sin plantilla", ""));
    selector.appendChild(especialidades);
    form.appendChild(selector);

    var camposPlantilla = texto("div", undefined, "plantilla-campos");
    form.appendChild(camposPlantilla);

    var controles = [];

    var label = texto("label", "Notas adicionales (opcional)");
    var area = texto("textarea");
    area.rows = 3;
    area.placeholder = "Texto libre que se agrega al final de la atención";
    label.appendChild(area);
    form.appendChild(label);

    var error = texto("p", undefined, "aviso aviso--error");
    error.setAttribute("role", "alert");
    form.appendChild(error);
    form.appendChild(botonEnviar("Registrar atención", "boton"));

    pedir("GET", "/api/catalog/specialties").then(function (r) {
      var listado = r.ok ? (r.datos.specialties || []) : [];
      actualizarOdontologiaHabilitada(listado);
      listado.filter(function (especialidad) { return especialidad.enabled; }).forEach(function (especialidad) {
        especialidades.appendChild(new Option(especialidad.label, especialidad.code));
      });
      // La cita ya dice con qué especialidad se atiende: se usa esa plantilla.
      // Sin cita, se arranca con Medicina general, que es el caso base.
      var preferida = (opciones.cita && opciones.cita.specialty_code) || "medicine";
      if (especialidades.querySelector('option[value="' + preferida + '"]')) {
        especialidades.value = preferida;
        especialidades.dispatchEvent(new Event("change", { bubbles: true }));
      }
    });

    especialidades.addEventListener("change", function () {
      error.textContent = "";
      controles = [];
      limpiarNodo(camposPlantilla);
      if (!especialidades.value) { return; }
      pedir("GET", "/api/catalog/specialties/" + encodeURIComponent(especialidades.value) + "/encounter-template").then(function (r) {
        if (!r.ok || !r.datos.fields) { return; }
        r.datos.fields.slice().sort(function (a, b) { return a.position - b.position; }).forEach(function (campo) {
          var etiqueta = texto("label", campo.label + (campo.required ? " *" : ""));
          var control = controlDePlantilla(campo);
          etiqueta.appendChild(control);
          camposPlantilla.appendChild(etiqueta);
          controles.push({ etiqueta: campo.label, control: control });
        });
      });
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      error.textContent = "";
      var lineas = [];
      controles.forEach(function (item) {
        var valor = (item.control.value || "").trim();
        if (valor !== "") { lineas.push(item.etiqueta + ": " + valor); }
      });
      var notas = area.value.trim();
      if (notas !== "") { lineas.push(notas); }
      var contenido = lineas.join("\n");
      if (contenido === "") { error.textContent = "Escriba el contenido de la atención."; return; }
      var cuerpo = { content: contenido };
      // Si la atención nace de una cita, el responsable es el profesional de la
      // cita y no quien tiene la sesión abierta (por ejemplo, la secretaría).
      if (opciones.cita && opciones.cita.professional_id) {
        cuerpo.professional_id = opciones.cita.professional_id;
      }
      pedir("POST", "/api/patients/" + paciente.id + "/clinical/records", cuerpo).then(function (r) {
        if (!r.ok) {
          error.textContent = r.datos.error || "No se pudo registrar la atención.";
          return;
        }
        var registro = r.datos.record;
        area.value = "";
        especialidades.value = "";
        controles = [];
        limpiarNodo(camposPlantilla);
        recargarHistoria(panel, paciente);

        // Al terminar, el alta se vuelve a plegar: la atención recién
        // registrada queda a la vista al final de la línea de tiempo.
        var contenedor = form.closest(".plegable");
        if (contenedor) { contenedor.open = false; }

        if (opciones.cita && registro) {
          enlazarCitaConAtencion(opciones.cita, registro.id);
        }
      });
    });

    return form;
  }

  // controlDePlantilla traduce el tipo de una sección a un control de entrada.
  function controlDePlantilla(campo) {
    if (campo.field_type === "textarea") {
      var area = texto("textarea");
      area.rows = 3;
      return area;
    }
    if (campo.field_type === "select") {
      var select = texto("select");
      (campo.options || []).forEach(function (opcion) { select.appendChild(new Option(opcion, opcion)); });
      return select;
    }
    var entrada = texto("input");
    if (campo.field_type === "number") { entrada.type = "number"; }
    else if (campo.field_type === "date") { entrada.type = "date"; }
    else { entrada.type = "text"; }
    return entrada;
  }

  // panelAutorizaciones muestra y captura las autorizaciones de datos personales
  // y de acceso de terceros. Las autorizaciones registradas no se editan: solo se
  // revocan, y el original queda a la vista.
  function panelAutorizaciones(paciente) {
    var cont = $("contenido");
    limpiarPaneles("panel-autorizaciones");
    var panel = texto("section", undefined, "panel panel-autorizaciones");
    panel.appendChild(texto("h3", "Autorizaciones de " + paciente.full_name));

    function recargar() {
      pedir("GET", "/api/patients/" + paciente.id + "/authorizations").then(function (r) {
        var datos = r.datos.data_authorizations || [];
        var terceros = r.datos.third_party_authorizations || [];
        pintarListaAutorizaciones(panel, "Datos personales", datos, paciente);
        pintarListaAutorizaciones(panel, "Acceso de terceros", terceros, paciente);
      });
    }

    if (puede("patients.data_authorization")) {
      panel.appendChild(formAutorizacion(paciente, "Datos personales", "/data-authorizations", false, recargar));
    }
    if (puede("patients.third_party")) {
      panel.appendChild(formAutorizacion(paciente, "Acceso de terceros", "/third-party-authorizations", true, recargar));
    }

    var lista = texto("div", undefined, "autorizaciones-registradas");
    lista.id = "autorizaciones-registradas";
    panel.appendChild(lista);
    panel.appendChild(seccionAvisoPrivacidad(paciente));
    if (puede("clinical.records.export")) {
      panel.appendChild(seccionCopiaHistoria(paciente));
    }
    piePanel(panel);
    cont.appendChild(panel);
    recargar();
  }

  // panelOdontograma muestra el odontograma interactivo (notación FDI).
  // Permite registrar dientes, agregar hallazgos por superficie y resolverlos.
  function panelOdontograma(paciente) {
    if (!odontologiaHabilitada) {
      window.alert("La especialidad de odontología está desactivada. Habilítela en Parametrización → Especialidades.");
      return;
    }
    var cont = $("contenido");
    limpiarPaneles("panel-odontograma");
    var panel = texto("section", undefined, "panel panel-odontograma");
    panel.appendChild(texto("h3", "Odontograma de " + paciente.full_name));
    panel.appendChild(texto("p", "Notación FDI universal. Clic en un diente para ver/agregar hallazgos por superficie.", "subtitulo"));

    var aviso = texto("p", undefined, "aviso");
    aviso.setAttribute("role", "alert");
    panel.appendChild(aviso);

    // Leyenda de cuadrantes
    var leyenda = texto("div", undefined, "odonto-leyenda");
    leyenda.appendChild(texto("span", "Cuadrante 1: Sup. Derecho (permanente)", "odonto-leyenda__item"));
    leyenda.appendChild(texto("span", "Cuadrante 2: Sup. Izquierdo (permanente)", "odonto-leyenda__item"));
    leyenda.appendChild(texto("span", "Cuadrante 3: Inf. Izquierdo (primario)", "odonto-leyenda__item"));
    leyenda.appendChild(texto("span", "Cuadrante 4: Inf. Derecho (primario)", "odonto-leyenda__item"));
    panel.appendChild(leyenda);

    var chart = texto("div", undefined, "odonto-chart");
    panel.appendChild(chart);

    var detalle = texto("div", undefined, "odonto-detalle");
    panel.appendChild(detalle);

    piePanel(panel);
    cont.appendChild(panel);

    cargarOdontograma();
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });

    function cargarOdontograma() {
      aviso.textContent = "Cargando odontograma…";
      pedir("GET", "/api/patients/" + paciente.id + "/teeth").then(function (r) {
        if (!r.ok) { aviso.textContent = r.datos.error || "No se pudo cargar el odontograma."; return; }
        var dientes = r.datos.teeth || [];
        aviso.textContent = "";
        pintarChart(dientes);
      });
    }

    function pintarChart(dientes) {
      limpiarNodo(chart);
      var porCode = {};
      dientes.forEach(function (d) { porCode[d.code] = d; });

      // Orden FDI estándar: cuadrante 1 (11-18), 2 (21-28), 3 (35-39), 4 (45-49)
      // Backend valida: q1,q2 -> 1-8; q3,q4 -> 5-9
      var cuadrantes = [
        { q: 1, start: 1, end: 8, label: "Cuadrante 1 (Sup. Der.)" },
        { q: 2, start: 1, end: 8, label: "Cuadrante 2 (Sup. Izq.)" },
        { q: 3, start: 5, end: 9, label: "Cuadrante 3 (Inf. Izq.)" },
        { q: 4, start: 5, end: 9, label: "Cuadrante 4 (Inf. Der.)" }
      ];

      cuadrantes.forEach(function (c) {
        var bloque = texto("div", undefined, "odonto-cuadrante");
        bloque.appendChild(texto("h4", c.label, "odonto-cuadrante__titulo"));
        var fila = texto("div", undefined, "odonto-fila");
        for (var t = c.start; t <= c.end; t++) {
          var code = String(c.q) + String(t);
          var diente = porCode[code];
          var el = texto("button", code, "odonto-diente");
          el.type = "button";
          el.dataset.code = code;
          if (diente) {
            el.classList.add("odonto-diente--presente");
            if (diente.resolved) { el.classList.add("odonto-diente--resuelto"); }
            el.title = "Presente" + (diente.resolved ? " (resuelto)" : "");
          } else {
            el.title = "Ausente";
          }
          el.addEventListener("click", function () { abrirDetalleDiente(code, diente); });
          fila.appendChild(el);
        }
        bloque.appendChild(fila);
        chart.appendChild(bloque);
      });
    }

    function abrirDetalleDiente(code, diente) {
      limpiarNodo(detalle);
      var sec = texto("div", undefined, "odonto-detalle__sec");
      sec.appendChild(texto("h4", "Diente " + code + (diente ? " (presente)" : " (ausente)")));

      if (!diente) {
        if (puede("clinical.records.write")) {
          sec.appendChild(texto("p", "El diente no está en el odontograma.", "subtitulo"));
          var btn = boton("Registrar diente " + code, "boton", function () {
            registrarDiente(code, sec);
          });
          sec.appendChild(btn);
        } else {
          sec.appendChild(texto("p", "El diente no está en el odontograma.", "subtitulo"));
        }
        detalle.appendChild(sec);
        return;
      }

      if (diente.resolved) {
        sec.appendChild(texto("p", "Este diente está resuelto (oculto del odontograma vigente).", "subtitulo"));
        if (puede("clinical.records.write")) {
          var btn = boton("Ver hallazgos históricos", "boton boton--secundario", function () { cargarHallazgos(code, diente.id, sec); });
          sec.appendChild(btn);
        }
        detalle.appendChild(sec);
        return;
      }

      // Diente vigente: mostrar hallazgos y permitir agregar
      var avisoDet = texto("p", undefined, "aviso");
      sec.appendChild(avisoDet);

      if (puede("clinical.records.write")) {
        var btnAgregar = boton("Agregar hallazgo", "boton boton--secundario", function () { formularioHallazgo(code, diente.id, avisoDet, sec); });
        sec.appendChild(btnAgregar);
        var btnResolver = boton("Resolver diente", "boton boton--secundario", function () {
          pedirMotivo(sec, {
            etiqueta: "Motivo de la resolución (queda registrado)",
            alConfirmar: function (motivo, fallo) {
              resolverDiente(diente.id, motivo, sec, fallo);
            }
          });
        });
        sec.appendChild(btnResolver);
      }

      cargarHallazgos(code, diente.id, sec);
      detalle.appendChild(sec);
    }

    function registrarDiente(code, contenedor) {
      var aviso = contenedor.querySelector(".aviso") || texto("p", undefined, "aviso");
      pedir("POST", "/api/patients/" + paciente.id + "/teeth", { code: code }).then(function (r) {
        if (!r.ok) { aviso.textContent = r.datos.error || "No se pudo registrar el diente."; return; }
        aviso.textContent = "";
        cargarOdontograma();
      });
    }

    function resolverDiente(toothID, motivo, contenedor, fallo) {
      var aviso = contenedor.querySelector(".aviso") || texto("p", undefined, "aviso");
      pedir("POST", "/api/patients/" + paciente.id + "/teeth/" + toothID + "/resolve", { reason: motivo }).then(function (r) {
        if (!r.ok) { fallo(r.datos.error || "No se pudo resolver el diente."); return; }
        aviso.textContent = "";
        cargarOdontograma();
        limpiarNodo(detalle);
      });
    }

    function cargarHallazgos(code, toothID, contenedor) {
      pedir("GET", "/api/patients/" + paciente.id + "/teeth/" + toothID + "/findings").then(function (r) {
        if (!r.ok) { return; }
        var hallazgos = r.datos.findings || [];
        if (hallazgos.length === 0) {
          contenedor.appendChild(texto("p", "Sin hallazgos registrados.", "subtitulo"));
          return;
        }
        var lista = texto("ul", undefined, "odonto-hallazgos");
        hallazgos.forEach(function (h) {
          var item = texto("li");
          var estado = h.resolved ? " (resuelto)" : " (vigente)";
          item.appendChild(texto("p", "Superficie: " + etiquetaSuperficie(h.surface) + " · " + h.description + estado, "odonto-hallazgo__cab"));
          if (h.detail) { item.appendChild(texto("p", "Detalle: " + h.detail, "subtitulo")); }
          item.appendChild(texto("p", "Registrado: " + fecha(h.created_at) + (h.resolved ? " · Resuelto: " + fecha(h.resolved_at) + " (" + (h.resolve_reason || "—") + ")" : ""), "subtitulo"));
          if (!h.resolved && puede("clinical.records.write")) {
            var btn = boton("Resolver", "boton boton--secundario", function () {
              pedirMotivo(item, {
                etiqueta: "Motivo de la resolución (queda registrado)",
                alConfirmar: function (motivo, fallo) {
                  resolverHallazgo(h.id, motivo, contenedor, fallo);
                }
              });
            });
            item.appendChild(btn);
          }
          lista.appendChild(item);
        });
        contenedor.appendChild(lista);
      });
    }

    function formularioHallazgo(code, toothID, aviso, contenedor) {
      var form = texto("form", undefined, "formulario");
      form.innerHTML =
        '<label>Superficie <select name="surface" required></select></label>' +
        '<label>Procedimiento <select name="description" required></select></label>' +
        '<label>Detalle <textarea name="detail" rows="2"></textarea></label>';
      var selSurf = form.querySelector('select[name="surface"]');
      var selProc = form.querySelector('select[name="description"]');
      selSurf.appendChild(new Option("—", ""));
      SUPERFICIES_ODONTOGRAMA.forEach(function (s) {
        selSurf.appendChild(new Option(s.label, s.key));
      });
      // Cargar procedimientos de la plantilla de odontología
      var procedimientos = [];
      function cargarProcedimientos() {
        pedir("GET", "/api/catalog/specialties/dentistry/dental-procedure-template").then(function (r) {
          if (!r.ok) { return; }
          procedimientos = r.datos.items || [];
          actualizarProcedimientos();
        });
      }
      function actualizarProcedimientos() {
        var surface = selSurf.value;
        selProc.innerHTML = '<option value="">—</option>';
        if (!surface) { return; }
        procedimientos.forEach(function (p) {
          var applies = p.applicable_surfaces || [];
          if (applies.length === 0 || applies.indexOf(surface) !== -1) {
            selProc.appendChild(new Option(p.label + " (" + p.procedure_code + ")", p.procedure_code));
          }
        });
      }
      selSurf.addEventListener("change", actualizarProcedimientos);
      cargarProcedimientos();

      form.appendChild(aviso);
      form.appendChild(botonEnviar("Registrar hallazgo", "boton"));
      form.addEventListener("submit", function (evento) {
        evento.preventDefault();
        aviso.textContent = "";
        var datos = leer(form);
        if (!datos.surface) { aviso.textContent = "Elija una superficie."; return; }
        if (!datos.description) { aviso.textContent = "Elija un procedimiento."; return; }
        pedir("POST", "/api/patients/" + paciente.id + "/teeth/" + toothID + "/findings", {
          tooth_id: toothID,
          surface: datos.surface,
          description: datos.description,
          detail: datos.detail
        }).then(function (r) {
          if (!r.ok) { aviso.textContent = r.datos.error || "No se pudo registrar el hallazgo."; return; }
          aviso.textContent = "";
          form.remove();
          cargarHallazgos(code, toothID, contenedor);
        });
      });
      contenedor.appendChild(form);
      form.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }

    function resolverHallazgo(findingID, motivo, contenedor, fallo) {
      var aviso = contenedor.querySelector(".aviso") || texto("p", undefined, "aviso");
      pedir("POST", "/api/patients/" + paciente.id + "/teeth/findings/" + findingID + "/resolve", { reason: motivo }).then(function (r) {
        if (!r.ok) { fallo(r.datos.error || "No se pudo resolver el hallazgo."); return; }
        aviso.textContent = "";
        // Recargar el detalle del diente actual
        var btn = contenedor.querySelector('[data-code]');
        if (btn) {
          var code = btn.dataset.code;
          var diente = null; // se recarga al abrir
          abrirDetalleDiente(code, diente);
        }
      });
    }
  }

  function etiquetaSuperficie(key) {
    for (var i = 0; i < SUPERFICIES_ODONTOGRAMA.length; i++) {
      if (SUPERFICIES_ODONTOGRAMA[i].key === key) { return SUPERFICIES_ODONTOGRAMA[i].label; }
    }
    return key;
  }

  function pintarListaAutorizaciones(panel, titulo, items, paciente) {
    var lista = panel.querySelector(".autorizaciones-registradas");
    lista.appendChild(texto("h4", titulo + " (" + items.length + ")"));
    if (items.length === 0) {
      lista.appendChild(texto("p", "Sin registros.", "subtitulo"));
      return;
    }
    items.forEach(function (auth) {
      var item = texto("div", undefined, "autorizacion");
      var descripcion = auth.third_party_name
        ? auth.third_party_name + " · " + (auth.scope || "sin alcance definido")
        : "Política " + auth.policy_version + " · " + auth.medium;
      item.appendChild(texto("p", descripcion + " · aceptada " + (auth.accepted_on || "sin fecha") + " · " + (auth.revoked ? "REVOCADA" : "vigente")));
      item.appendChild(texto("p", "Texto: " + recortar(auth.policy_text, 120), "subtitulo"));
      if (!auth.revoked && paciente) {
        var ruta = auth.third_party_name ? "/third-party-authorizations/" : "/data-authorizations/";
        item.appendChild(boton("Revocar", "boton boton--secundario", function () {
          pedirMotivo(item, {
            etiqueta: "Motivo de la revocación (queda registrado)",
            alConfirmar: function (motivo, fallo) {
              pedir("POST", "/api/patients/" + paciente.id + ruta + auth.id + "/revoke", { reason: motivo }).then(function (r) {
                if (r.ok) { limpiarPaneles("panel-autorizaciones"); panelAutorizaciones(paciente); return; }
                fallo(r.datos.error || "No se pudo revocar.");
              });
            }
          });
        }));
      }
      lista.appendChild(item);
    });
  }

  function formAutorizacion(paciente, titulo, ruta, conTercero, alGuardar) {
    var form = texto("form", undefined, "formulario");
    var html = "<h4>Registrar " + titulo.toLowerCase() + "</h4>";
    if (conTercero) {
      html +=
        '<label>Nombre del tercero <input name="third_party_name" required></label>' +
        '<label>Documento del tercero <input name="third_party_document"></label>' +
        '<label>Parentesco o relación <input name="relationship"></label>' +
        '<label>Alcance autorizado <input name="scope"></label>';
    }
    html +=
      '<label>Versión de la política <input name="policy_version" placeholder="v1" required></label>' +
      '<label>Texto aceptado <textarea name="policy_text" rows="3" required></textarea></label>' +
      '<label>Medio <select name="medium">' +
      '<option value="en_pantalla">En pantalla</option>' +
      '<option value="papel">Papel</option>' +
      '<option value="digital_firmado">Firma digital</option>' +
      '</select></label>' +
      '<label>Fecha de aceptación <input name="accepted_on" placeholder="AAAA-MM-DD"></label>';
    form.innerHTML = html;
    form.appendChild(botonEnviar("Registrar", "boton"));
    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      pedir("POST", "/api/patients/" + paciente.id + ruta, leer(form)).then(function (r) {
        if (r.ok) { form.reset(); alGuardar(); }
        else { window.alert(r.datos.error || "No se pudo registrar la autorización."); }
      });
    });
    return form;
  }

  // seccionAvisoPrivacidad muestra la versión vigente del aviso, permite registrar
  // su entrega con constancia y lista las entregas ya registradas. La constancia
  // conserva la versión y el cuerpo que se entregaron; no se edita ni se borra.
  function seccionAvisoPrivacidad(paciente) {
    var seccion = texto("div", undefined, "aviso-privacidad");
    seccion.appendChild(texto("h4", "Aviso de privacidad"));
    var vigente = texto("div", undefined, "aviso-vigente");
    var formulario = texto("div", undefined, "formulario-aviso");
    var lista = texto("div", undefined, "entregas-aviso");
    seccion.appendChild(vigente);
    seccion.appendChild(formulario);
    seccion.appendChild(lista);

    function cargar() {
      pedir("GET", "/api/document-templates/privacy_notice").then(function (r) {
        var versiones = (r.ok && r.datos.versions) || [];
        pintarVigente(versiones.length ? versiones[0] : null);
      });
      pedir("GET", "/api/patients/" + paciente.id + "/privacy-notice-deliveries").then(function (r) {
        pintarEntregas((r.ok && r.datos.deliveries) || []);
      });
    }

    function pintarVigente(version) {
      vigente.innerHTML = "";
      formulario.innerHTML = "";
      if (!version) {
        vigente.appendChild(texto("p", "El aviso de privacidad aún no tiene una versión publicada. Un administrador debe publicarla antes de entregarlo.", "subtitulo"));
        return;
      }
      vigente.appendChild(texto("p", "Versión vigente: " + version.version + " · " + version.title));
      var detalle = texto("details", undefined, "aviso-texto");
      detalle.appendChild(texto("summary", "Ver el texto que se entregará"));
      detalle.appendChild(texto("pre", version.body));
      vigente.appendChild(detalle);
      if (puede("documents.deliver")) {
        pintarFormulario();
      }
    }

    function pintarFormulario() {
      var form = texto("form", undefined, "formulario");
      form.innerHTML =
        '<h5>Registrar entrega del aviso</h5>' +
        '<label>Quien recibe <input name="recipient_name" required></label>' +
        '<label>Documento de quien recibe <input name="recipient_document"></label>' +
        '<label>Calidad <select name="recipient_relationship">' +
        '<option value="titular">Titular</option>' +
        '<option value="representante">Representante</option>' +
        '</select></label>' +
        '<label>Medio <select name="medium">' +
        '<option value="papel">Papel</option>' +
        '<option value="en_pantalla">En pantalla</option>' +
        '<option value="digital_firmado">Firma digital</option>' +
        '</select></label>' +
        '<label>Notas <input name="notes" placeholder="Opcional"></label>';
      form.querySelector('[name="recipient_name"]').value = paciente.full_name || "";
      form.querySelector('[name="recipient_document"]').value = paciente.document_number || "";
      form.appendChild(botonEnviar("Registrar entrega", "boton"));
      form.addEventListener("submit", function (evento) {
        evento.preventDefault();
        pedir("POST", "/api/patients/" + paciente.id + "/privacy-notice-deliveries", leer(form)).then(function (r) {
          if (r.ok) { form.reset(); cargar(); }
          else { window.alert(r.datos.error || "No se pudo registrar la entrega."); }
        });
      });
      formulario.appendChild(form);
    }

    function pintarEntregas(entregas) {
      lista.innerHTML = "";
      lista.appendChild(texto("h5", "Entregas registradas (" + entregas.length + ")"));
      if (entregas.length === 0) {
        lista.appendChild(texto("p", "Sin entregas registradas.", "subtitulo"));
        return;
      }
      entregas.forEach(function (entrega) {
        var item = texto("div", undefined, "entrega-aviso");
        item.appendChild(texto("p", "Versión " + entrega.template_version + " · " + fecha(entrega.delivered_at) + " · " + entrega.medium));
        item.appendChild(texto("p", entrega.recipient_name + " (" + entrega.recipient_relationship + ")" + (entrega.recipient_document ? " · " + entrega.recipient_document : "")));
        item.appendChild(texto("p", "Huella del texto: " + recortar(entrega.body_hash, 16), "subtitulo"));
        if (entrega.notes) {
          item.appendChild(texto("p", "Notas: " + entrega.notes, "subtitulo"));
        }
        lista.appendChild(item);
      });
    }

    cargar();
    return seccion;
  }

  // seccionCopiaHistoria entrega el ZIP con la historia clínica y registra la
  // constancia. La copia es gratuita, solo incluye registros firmados y queda
  // registrado a quién se entregó, cuándo y por quién.
  function seccionCopiaHistoria(paciente) {
    var seccion = texto("div", undefined, "copia-historia");
    seccion.appendChild(texto("h4", "Copia de la historia clínica"));
    seccion.appendChild(texto("p",
      "El titular o su representante puede recibir una copia gratuita. Se genera un ZIP con la historia en PDF y los adjuntos; " +
      "queda la constancia de a quién, cuándo y por quién.", "subtitulo"));

    var formulario = texto("div", undefined, "formulario-copia");
    var lista = texto("div", undefined, "copias-historia");
    seccion.appendChild(formulario);
    seccion.appendChild(texto("h5", "Copias entregadas"));
    seccion.appendChild(lista);

    function cargar() {
      pedir("GET", "/api/patients/" + paciente.id + "/history-deliveries").then(function (r) {
        pintarCopias((r.ok && r.datos.deliveries) || []);
      });
    }

    function pintarFormulario() {
      var form = texto("form", undefined, "formulario");
      form.innerHTML =
        '<label>Alcance <select name="scope">' +
        '<option value="total">Historia completa</option>' +
        '<option value="parcial">Solo un período</option>' +
        '</select></label>' +
        '<label class="solo-parcial">Desde <input type="date" name="from_date"></label>' +
        '<label class="solo-parcial">Hasta <input type="date" name="to_date"></label>' +
        '<label>Quien recibe <input name="recipient_name" required></label>' +
        '<label>Documento de quien recibe <input name="recipient_document"></label>' +
        '<label>Calidad <select name="recipient_relationship">' +
        '<option value="titular">Titular</option>' +
        '<option value="representante">Representante</option>' +
        '</select></label>' +
        '<label>Medio <select name="medium">' +
        '<option value="electronico">Electrónico</option>' +
        '<option value="impreso">Impreso</option>' +
        '</select></label>' +
        '<label>Notas <input name="notes" placeholder="Opcional"></label>';
      form.querySelector('[name="recipient_name"]').value = paciente.full_name || "";
      form.querySelector('[name="recipient_document"]').value = paciente.document_number || "";

      var baseLegal = texto("label");
      if (paciente && paciente.deceased) {
        baseLegal.innerHTML = "Base legal <select name=\"legal_basis\">" + OPCIONES_LEGAL_BASIS + "</select>";
      }
      form.appendChild(baseLegal);

      var alcance = form.querySelector('[name="scope"]');
      var bloqueFechas = form.querySelectorAll(".solo-parcial");
      function alternarFechas() {
        var parcial = alcance.value === "parcial";
        bloqueFechas.forEach(function (nodo) { nodo.hidden = !parcial; });
      }
      alcance.addEventListener("change", alternarFechas);
      alternarFechas();

      form.appendChild(botonEnviar("Generar copia", "boton"));
      form.addEventListener("submit", function (evento) {
        evento.preventDefault();

        var calidad = form.querySelector('[name="recipient_relationship"]');
        if (!calidad || !calidad.value) {
          window.alert("Seleccione la calidad de quien recibe para continuar."); return;
        }
        if (paciente.deceased) {
          var baseLegal = form.querySelector('[name="legal_basis"]');
          if (!baseLegal || !baseLegal.value) {
            window.alert("Seleccione la base legal para constancia del causahabiente."); return;
          }
        }

        pedir("POST", "/api/patients/" + paciente.id + "/history-deliveries", leer(form)).then(function (r) {
          if (!r.ok) { window.alert(r.datos.error || "No se pudo generar la copia."); return; }
          form.reset();
          form.querySelector('[name="recipient_name"]').value = paciente.full_name || "";
          form.querySelector('[name="recipient_document"]').value = paciente.document_number || "";
          alternarFechas();
          cargar();
        });
      });
      formulario.appendChild(form);
    }

    function pintarCopias(copias) {
      lista.innerHTML = "";
      lista.appendChild(texto("h5", "Copias entregadas (" + copias.length + ")"));
      if (copias.length === 0) {
        lista.appendChild(texto("p", "Sin copias registradas.", "subtitulo"));
        return;
      }
      copias.forEach(function (copia) {
        var item = texto("div", undefined, "entrega-copia");
        var alcance = copia.scope === "total"
          ? "Historia completa"
          : "Período " + copia.from_date + " a " + copia.to_date;
        item.appendChild(texto("p", alcance + " · " + fecha(copia.delivered_at) + " · " +
          (copia.medium === "electronico" ? "Electrónico" : "Impreso")));
        item.appendChild(texto("p", copia.recipient_name + " (" + copia.recipient_relationship + ")" +
          (copia.recipient_document ? " · " + copia.recipient_document : "")));
        var registros = copia.record_count === 1 ? "1 registro" : copia.record_count + " registros";
        var adjuntos = copia.attachment_count === 1 ? "1 adjunto" : copia.attachment_count + " adjuntos";
        item.appendChild(texto("p", registros + " · " + adjuntos + " · " +
          formatoBytes(copia.content_size), "subtitulo"));
        item.appendChild(texto("p", "Huella " + recortar(copia.content_sha256, 16), "subtitulo"));
        if (copia.notes) {
          item.appendChild(texto("p", "Notas: " + copia.notes, "subtitulo"));
        }
        var enlace = document.createElement("a");
        enlace.className = "boton boton--secundario";
        enlace.href = "/api/history-deliveries/" + encodeURIComponent(copia.id) + "/file";
        enlace.textContent = "Descargar ZIP";
        item.appendChild(enlace);
        lista.appendChild(item);
      });
    }

    pintarFormulario();
    cargar();
    return seccion;
  }

  // panelImportar lee una planilla, muestra la previsualización con los motivos de
  // rechazo y solo escribe al confirmar.
  function panelImportar() {
    var cont = $("contenido");
    limpiarPaneles("panel-importar");
    var panel = texto("section", undefined, "panel panel-importar");
    panel.appendChild(texto("h3", "Importar pacientes desde planilla"));
    panel.appendChild(texto("p", "Pegue el contenido de la planilla (CSV separado por coma o punto y coma). La primera fila son los encabezados.", "subtitulo"));

    var area = texto("textarea");
    area.rows = 8;
    area.placeholder = "nombre;documento;telefono\nAna Ríos;10203040;300 555 0000";
    panel.appendChild(area);

    var previsualizacion = texto("div", undefined, "resultado-importacion");
    panel.appendChild(previsualizacion);

    panel.appendChild(boton("Previsualizar", "boton", function () {
      pedir("POST", "/api/patients/import/preview", { content: area.value }).then(function (r) {
        limpiarNodo(previsualizacion);
        if (!r.ok) { window.alert(r.datos.error || "No se pudo leer la planilla."); return; }
        var filas = r.datos.rows || [];
        previsualizacion.appendChild(texto("p", r.datos.ready + " listas, " + r.datos.blocked + " bloqueadas."));
        var tabla = texto("table", undefined, "tabla");
        var cabeza = texto("thead");
        var fila = texto("tr");
        ["Línea", "Nombre", "Documento", "Estado"].forEach(function (t) { fila.appendChild(texto("th", t)); });
        cabeza.appendChild(fila);
        tabla.appendChild(cabeza);
        var cuerpo = texto("tbody");
        filas.forEach(function (f) {
          var tr = texto("tr");
          tr.appendChild(texto("td", String(f.number)));
          tr.appendChild(texto("td", f.full_name || "—"));
          tr.appendChild(texto("td", f.document_number || "—"));
          tr.appendChild(texto("td", (f.problems && f.problems.length) ? f.problems.join("; ") : "Lista"));
          cuerpo.appendChild(tr);
        });
        tabla.appendChild(cuerpo);
        previsualizacion.appendChild(tabla);

        if (r.datos.ready > 0) {
          previsualizacion.appendChild(boton("Confirmar importación", "boton", function () {
            pedir("POST", "/api/patients/import/confirm", { rows: filas }).then(function (res) {
              if (res.ok) {
                window.alert("Importados: " + res.datos.created + ". Omitidos: " + res.datos.skipped + ".");
                limpiarPaneles("panel-importar");
                cargarLista("");
              } else {
                window.alert(res.datos.error || "No se pudo importar.");
              }
            });
          }));
        }
      });
    }));

    piePanel(panel);
    cont.appendChild(panel);
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }

  // --- Sección de parametrización ---------------------------------------

  function pintarParametrizacion() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Parametrización", "seccion-titulo"));

    var seccionCampos = texto("section", undefined, "panel");
    seccionCampos.appendChild(texto("h3", "Campos de la ficha del paciente"));
    seccionCampos.appendChild(texto("p", "Agregue campos propios del consultorio. Deshabilitar un campo deja de ofrecerlo, pero conserva los datos ya cargados.", "subtitulo"));
    var listaCampos = texto("div");
    listaCampos.id = "lista-campos";
    seccionCampos.appendChild(listaCampos);
    cont.appendChild(seccionCampos);

    var seccionEspecialidades = texto("section", undefined, "panel");
    seccionEspecialidades.appendChild(texto("h3", "Especialidades del consultorio"));
    var listaEspecialidades = texto("div");
    listaEspecialidades.id = "lista-especialidades";
    seccionEspecialidades.appendChild(listaEspecialidades);
    cont.appendChild(seccionEspecialidades);

    var seccionPlantillas = texto("section", undefined, "panel");
    seccionPlantillas.appendChild(texto("h3", "Plantilla de atención por especialidad"));
    seccionPlantillas.appendChild(texto("p", "Defina las secciones que se ofrecen al registrar una atención. El registro firmado sigue siendo texto libre: la plantilla solo describe cómo se compone.", "subtitulo"));
    var editorPlantilla = texto("div");
    editorPlantilla.id = "editor-plantilla";
    seccionPlantillas.appendChild(editorPlantilla);
    cont.appendChild(seccionPlantillas);

    cargarCampos();
    cargarEspecialidades();
    cargarEditorPlantilla();
  }

  function cargarCampos() {
    var contenedor = $("lista-campos");
    if (!contenedor) { return; }
    limpiarNodo(contenedor);

    if (puede("catalog.manage")) {
      var form = texto("form", undefined, "formulario formulario--en-linea");
      form.innerHTML =
        '<label>Clave <input name="key" placeholder="segundo_telefono" required></label>' +
        '<label>Etiqueta <input name="label" required></label>' +
        '<label>Tipo <select name="type">' +
        '<option value="text">Texto</option>' +
        '<option value="textarea">Texto largo</option>' +
        '<option value="number">Número</option>' +
        '<option value="date">Fecha</option>' +
        '<option value="phone">Teléfono</option>' +
        '<option value="email">Correo</option>' +
        '<option value="select">Lista</option>' +
        '</select></label>' +
        '<label>Opciones (separadas por coma, solo lista) <input name="options"></label>' +
        '<label class="casilla"><input name="required" type="checkbox"> Obligatorio</label>' +
        '<button type="submit">Agregar campo</button>';
      form.addEventListener("submit", function (evento) {
        evento.preventDefault();
        var datos = leer(form);
        datos.required = !!datos.required;
        datos.options = datos.options ? datos.options.split(",").map(function (o) { return o.trim(); }).filter(Boolean) : [];
        pedir("POST", "/api/catalog/fields", datos).then(function (r) {
          if (r.ok) { cargarCampos(); } else { window.alert(r.datos.error || "No se pudo crear el campo."); }
        });
      });
      contenedor.appendChild(form);
    }

    pedir("GET", "/api/catalog/fields").then(function (r) {
      var campos = r.datos.fields || [];
      var tabla = texto("table", undefined, "tabla");
      var cabeza = texto("thead");
      var fila = texto("tr");
      ["Orden", "Etiqueta", "Clave", "Tipo", "Estado", "Acciones"].forEach(function (t) { fila.appendChild(texto("th", t)); });
      cabeza.appendChild(fila);
      tabla.appendChild(cabeza);
      var cuerpo = texto("tbody");
      campos.forEach(function (campo, indice) {
        var tr = texto("tr");
        tr.appendChild(texto("td", String(campo.position)));
        tr.appendChild(texto("td", campo.label + (campo.required ? " *" : "")));
        tr.appendChild(texto("td", campo.key));
        tr.appendChild(texto("td", campo.type));
        tr.appendChild(texto("td", campo.disabled ? "Deshabilitado" : "Activo"));
        var acciones = texto("td", undefined, "acciones");
        if (puede("catalog.manage")) {
          if (indice > 0) {
            acciones.appendChild(boton("Subir", "boton boton--secundario", function () { moverCampo(campos, indice, -1); }));
          }
          if (indice < campos.length - 1) {
            acciones.appendChild(boton("Bajar", "boton boton--secundario", function () { moverCampo(campos, indice, 1); }));
          }
          acciones.appendChild(boton(campo.disabled ? "Habilitar" : "Deshabilitar", "boton boton--secundario", function () {
            pedir("POST", "/api/catalog/fields/" + campo.id + (campo.disabled ? "/enable" : "/disable")).then(function () { cargarCampos(); });
          }));
        }
        tr.appendChild(acciones);
        cuerpo.appendChild(tr);
      });
      tabla.appendChild(cuerpo);
      contenedor.appendChild(tabla);
    });
  }

  function moverCampo(campos, indice, delta) {
    var ids = campos.map(function (campo) { return campo.id; });
    var destino = indice + delta;
    var temporal = ids[indice];
    ids[indice] = ids[destino];
    ids[destino] = temporal;
    pedir("POST", "/api/catalog/fields/reorder", { ids: ids }).then(function () { cargarCampos(); });
  }

  function cargarEspecialidades() {
    var contenedor = $("lista-especialidades");
    if (!contenedor) { return; }
    limpiarNodo(contenedor);

    contenedor.appendChild(texto("p",
      "El consultorio arranca con medicina general. Agregue las especialidades que atienda: cada una nace activa y con la plantilla general de atención, que puede ajustar más abajo.",
      "subtitulo"));

    if (puede("catalog.manage")) {
      var form = texto("form", undefined, "formulario formulario--en-linea");
      form.innerHTML =
        '<label>Nombre <input name="label" placeholder="Ginecología y obstetricia" required></label>' +
        '<label>Código <input name="code" placeholder="ginecologia" required></label>' +
        '<button type="submit">Agregar especialidad</button>';
      var nombre = form.elements["label"];
      var codigo = form.elements["code"];
      var codigoEditado = false;
      codigo.addEventListener("input", function () { codigoEditado = true; });
      nombre.addEventListener("input", function () {
        if (!codigoEditado) { codigo.value = codigoDeEspecialidad(nombre.value); }
      });
      form.addEventListener("submit", function (evento) {
        evento.preventDefault();
        pedir("POST", "/api/catalog/specialties", {
          code: codigo.value.trim(),
          label: nombre.value.trim()
        }).then(function (r) {
          if (!r.ok) {
            aviso("especialidad", r.datos.error || "No se pudo crear la especialidad.");
            return;
          }
          aviso("especialidad", "");
          codigoEditado = false;
          cargarEspecialidades();
          cargarEditorPlantilla();
        });
      });
      contenedor.appendChild(form);

      var error = texto("p", undefined, "aviso");
      error.dataset.error = "especialidad";
      contenedor.appendChild(error);
    }

    pedir("GET", "/api/catalog/specialties").then(function (r) {
      var especialidades = r.datos.specialties || [];
      actualizarOdontologiaHabilitada(especialidades);
      var lista = texto("div");
      especialidades.forEach(function (esp) {
        var fila = texto("div", undefined, "especialidad");
        fila.appendChild(texto("span", esp.label + " · " + esp.code + (esp.enabled ? " — activa" : " — inactiva")));
        if (puede("catalog.manage")) {
          fila.appendChild(boton(esp.enabled ? "Desactivar" : "Activar", "boton boton--secundario", function () {
            pedir("POST", "/api/catalog/specialties/" + esp.code + (esp.enabled ? "/disable" : "/enable")).then(function () { cargarEspecialidades(); });
          }));
        }
        lista.appendChild(fila);
      });
      contenedor.appendChild(lista);
    });
  }

  // El código de una especialidad viaja en rutas y en la plantilla: se deriva
  // del nombre en minúsculas, sin acentos ni signos, y se puede corregir a mano.
  function codigoDeEspecialidad(nombre) {
    var base = (nombre || "").toLowerCase();
    if (base.normalize) { base = base.normalize("NFD").replace(/[\u0300-\u036f]/g, ""); }
    base = base.replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "");
    if (!/^[a-z]/.test(base)) { base = "esp_" + base; }
    return base.slice(0, 40);
  }

  function actualizarOdontologiaHabilitada(especialidades) {
    odontologiaHabilitada = false;
    for (var i = 0; i < especialidades.length; i++) {
      if (especialidades[i].code === "dentistry" && especialidades[i].enabled) {
        odontologiaHabilitada = true;
        break;
      }
    }
  }

  // --- Editor de la plantilla de atención -------------------------------

  // cargarEditorPlantilla administra las secciones de la plantilla de cada
  // especialidad. Elegir una especialidad carga su plantilla; guardar la
  // reemplaza por completo con las filas editadas.
  function cargarEditorPlantilla() {
    var contenedor = $("editor-plantilla");
    if (!contenedor) { return; }
    limpiarNodo(contenedor);

    var barra = texto("div", undefined, "barra-plantilla");
    var select = texto("select");
    select.appendChild(new Option("Elija una especialidad", ""));
    barra.appendChild(select);
    contenedor.appendChild(barra);

    var cuerpo = texto("div", undefined, "plantilla-editor");
    contenedor.appendChild(cuerpo);

    pedir("GET", "/api/catalog/specialties").then(function (r) {
      var listado = r.datos.specialties || [];
      actualizarOdontologiaHabilitada(listado);
      listado.forEach(function (esp) {
        select.appendChild(new Option(esp.label, esp.code));
      });
    });

    select.addEventListener("change", function () {
      limpiarNodo(cuerpo);
      if (!select.value) { return; }
      cargarPlantillaEspecialidad(select.value, cuerpo);
    });
  }

  function cargarPlantillaEspecialidad(code, contenedor) {
    pedir("GET", "/api/catalog/specialties/" + encodeURIComponent(code) + "/encounter-template").then(function (r) {
      limpiarNodo(contenedor);
      if (!r.ok) {
        contenedor.appendChild(texto("p", r.datos.error || "No se pudo leer la plantilla.", "aviso--error"));
        return;
      }
      var campos = (r.datos.fields || []).slice().sort(function (a, b) { return a.position - b.position; });
      pintarTablaPlantilla(code, contenedor, campos);
    });
  }

  function pintarTablaPlantilla(code, contenedor, campos) {
    var tabla = texto("table", undefined, "tabla tabla--plantilla");
    var cabeza = texto("thead");
    var fila = texto("tr");
    ["Clave", "Etiqueta", "Tipo", "Opciones", "Posición", "Obligatorio", ""].forEach(function (titulo) {
      fila.appendChild(texto("th", titulo));
    });
    cabeza.appendChild(fila);
    tabla.appendChild(cabeza);

    var cuerpo = texto("tbody");
    tabla.appendChild(cuerpo);
    if (puede("catalog.manage")) {
      campos.forEach(function (campo) { filaPlantilla(cuerpo, campo); });
    } else {
      campos.forEach(function (campo) { filaPlantillaLectura(cuerpo, campo); });
    }
    contenedor.appendChild(tabla);

    var acciones = texto("div", undefined, "acciones");
    if (puede("catalog.manage")) {
      acciones.appendChild(boton("Agregar sección", "boton boton--secundario", function () {
        filaPlantilla(cuerpo, { key: "", label: "", field_type: "text", options: [], position: cuerpo.children.length, required: false });
      }));
      acciones.appendChild(boton("Guardar plantilla", "boton", function () { guardarPlantilla(code, contenedor, cuerpo); }));
    } else {
      acciones.appendChild(texto("p", "Su cuenta puede ver el catálogo pero no editarlo.", "subtitulo"));
    }
    contenedor.appendChild(acciones);
  }

  function filaPlantilla(cuerpo, campo) {
    var fila = texto("tr");
    fila.dataset.fila = "1";
    fila.appendChild(celdaEntrada("key", campo.key, "text", "peso"));
    fila.appendChild(celdaEntrada("label", campo.label, "text", "Peso"));
    fila.appendChild(celdaTipo(campo.field_type));
    fila.appendChild(celdaEntrada("options", (campo.options || []).join(", "), "text", "reposo, control"));
    fila.appendChild(celdaEntrada("position", String(campo.position), "number", "0"));
    var casilla = texto("td");
    var obligatorio = document.createElement("input");
    obligatorio.type = "checkbox";
    obligatorio.name = "required";
    obligatorio.checked = !!campo.required;
    casilla.appendChild(obligatorio);
    fila.appendChild(casilla);
    fila.appendChild(celdaQuitar(fila));
    cuerpo.appendChild(fila);
  }

  function filaPlantillaLectura(cuerpo, campo) {
    var fila = texto("tr");
    fila.appendChild(texto("td", campo.key));
    fila.appendChild(texto("td", campo.label));
    fila.appendChild(texto("td", campo.field_type));
    fila.appendChild(texto("td", (campo.options || []).join(", ")));
    fila.appendChild(texto("td", String(campo.position)));
    fila.appendChild(texto("td", campo.required ? "Sí" : "No"));
    fila.appendChild(texto("td"));
    cuerpo.appendChild(fila);
  }

  function celdaEntrada(nombre, valor, tipo, marcador) {
    var celda = texto("td");
    var entrada = document.createElement("input");
    entrada.name = nombre;
    entrada.type = tipo;
    entrada.value = valor === undefined || valor === null ? "" : valor;
    if (marcador) { entrada.placeholder = marcador; }
    celda.appendChild(entrada);
    return celda;
  }

  function celdaTipo(seleccionado) {
    var celda = texto("td");
    var select = document.createElement("select");
    select.name = "field_type";
    [["text", "Texto"], ["textarea", "Texto largo"], ["number", "Número"], ["date", "Fecha"], ["select", "Lista"]].forEach(function (par) {
      var opcion = new Option(par[1], par[0]);
      if (par[0] === seleccionado) { opcion.selected = true; }
      select.appendChild(opcion);
    });
    celda.appendChild(select);
    return celda;
  }

  function celdaQuitar(fila) {
    var celda = texto("td", undefined, "acciones");
    celda.appendChild(boton("Quitar", "boton boton--secundario", function () { fila.remove(); }));
    return celda;
  }

  function guardarPlantilla(code, contenedor, cuerpo) {
    var fields = [];
    Array.prototype.forEach.call(cuerpo.querySelectorAll("tr[data-fila]"), function (fila) {
      var clave = fila.querySelector('[name="key"]').value.trim();
      var etiqueta = fila.querySelector('[name="label"]').value.trim();
      if (clave === "" && etiqueta === "") { return; }
      var opciones = fila.querySelector('[name="options"]').value;
      fields.push({
        key: clave,
        label: etiqueta,
        field_type: fila.querySelector('[name="field_type"]').value,
        options: opciones ? opciones.split(",").map(function (o) { return o.trim(); }).filter(Boolean) : [],
        position: parseInt(fila.querySelector('[name="position"]').value, 10) || 0,
        required: fila.querySelector('[name="required"]').checked
      });
    });
    pedir("PUT", "/api/catalog/specialties/" + encodeURIComponent(code) + "/encounter-template", { fields: fields }).then(function (r) {
      if (r.ok) { cargarPlantillaEspecialidad(code, contenedor); }
      else { window.alert(r.datos.error || "No se pudo guardar la plantilla."); }
    });
  }

  // --- Sección de documentos ---------------------------------------------
  //
  // El tipo de documento es un dato del consultorio y la plantilla se publica
  // por versiones. Publicar nunca edita la versión anterior: el documento
  // emitido queda atado a la versión con la que se emitió y guarda su texto ya
  // resuelto, su número y su huella.

  // MARCADORES_DOCUMENTO son los que resuelve el servidor; la interfaz no pide
  // valores para ellos. Debe coincidir con internal/documents/issue.go.
  var MARCADORES_DOCUMENTO = {
    paciente: true,
    paciente_documento: true,
    fecha: true,
    numero: true,
    profesional: true,
    tipo: true
  };

  // marcadoresPropios devuelve, sin repetir, las claves que la plantilla pide
  // al usuario. El patrón espeja el del servidor: {{clave}}.
  function marcadoresPropios(cuerpo) {
    var claves = [];
    var vistos = {};
    var patron = /\{\{\s*([a-zA-Z][a-zA-Z0-9_]*)\s*\}\}/g;
    var encontrado;
    while ((encontrado = patron.exec(String(cuerpo || ""))) !== null) {
      var clave = encontrado[1].toLowerCase();
      if (MARCADORES_DOCUMENTO[clave] || vistos[clave]) { continue; }
      vistos[clave] = true;
      claves.push(clave);
    }
    return claves;
  }

  function nombreMarcador(clave) {
    var limpio = clave.replace(/_/g, " ");
    return limpio.charAt(0).toUpperCase() + limpio.slice(1);
  }

  function pintarDocumentos() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Documentos", "seccion-titulo"));

    if (puede("documents.issue")) {
      panelEmisionDocumento(cont);
    }
    if (puede("documents.read")) {
      panelDocumentosEmitidos(cont);

      var panelTipos = texto("section", undefined, "panel");
      panelTipos.appendChild(texto("h3", "Tipos de documento"));
      panelTipos.appendChild(texto("p", "El tipo define el nombre, el prefijo del número correlativo y si exige paciente. Desactivar un tipo no borra sus documentos.", "subtitulo"));
      var listaTipos = texto("div");
      listaTipos.id = "lista-tipos-documento";
      panelTipos.appendChild(listaTipos);
      cont.appendChild(panelTipos);

      var panelPlantillas = texto("section", undefined, "panel");
      panelPlantillas.appendChild(texto("h3", "Plantillas versionadas"));
      panelPlantillas.appendChild(texto("p", "Cada publicación agrega una versión. La anterior queda intacta y sigue respaldando los documentos ya emitidos.", "subtitulo"));
      var editor = texto("div");
      editor.id = "editor-plantilla-documento";
      panelPlantillas.appendChild(editor);
      cont.appendChild(panelPlantillas);

      cargarTiposDocumento();
      cargarEditorPlantillaDocumento();
    }
  }

  // panelEmisionDocumento arma el formulario de emisión. El tipo se elige entre
  // los que tienen plantilla publicada; los campos salen de los marcadores que
  // la plantilla vigente deja al usuario.
  function panelEmisionDocumento(cont) {
    var panel = texto("section", undefined, "panel");
    panel.appendChild(texto("h3", "Emitir documento"));
    panel.appendChild(texto("p", "Al emitir, el texto se resuelve y se guarda congelado con su número, su versión de plantilla y su huella. Cambiar la plantilla después no altera lo emitido.", "subtitulo"));

    var form = texto("form", undefined, "formulario formulario--documento");
    form.innerHTML =
      '<label>Tipo de documento <select name="type_code" required></select></label>' +
      '<div class="emision-paciente oculto" id="emision-paciente-documento">' +
      '  <label>Paciente <input type="search" id="busqueda-paciente-documento" placeholder="Nombre o documento"></label>' +
      '  <div class="acciones"><button type="button" class="boton boton--secundario" id="buscar-paciente-documento">Buscar paciente</button></div>' +
      '  <div id="resultados-paciente-documento" class="resultados-paciente"></div>' +
      '  <p id="paciente-elegido-documento" class="subtitulo">Ningún paciente elegido.</p>' +
      '  <div id="atencion-documento-bloque" class="oculto">' +
      '    <label>Atención (opcional) <select id="atencion-documento"></select></label>' +
      '    <p class="subtitulo">Si elegís una atención, el PDF queda adjunto en la historia clínica.</p>' +
      '  </div>' +
      '</div>' +
      '<div id="campos-emision-documento" class="campos-emision"></div>' +
      '<div class="acciones"><button type="submit" class="boton">Emitir documento</button></div>';
    panel.appendChild(form);

    var resultado = texto("div");
    resultado.id = "resultado-emision-documento";
    panel.appendChild(resultado);
    cont.appendChild(panel);

    var select = form.querySelector('[name="type_code"]');
    var campos = $("campos-emision-documento");
    var bloquePaciente = $("emision-paciente-documento");
    var resultadosPaciente = $("resultados-paciente-documento");
    var elegido = null;
    var tiposPorCodigo = {};

    pedir("GET", "/api/document-templates").then(function (r) {
      if (!r.ok) {
        select.appendChild(new Option("No se pudieron leer los tipos", ""));
        return;
      }
      var listos = (r.datos.templates || []).filter(function (item) {
        return item.has_template && item.type && item.type.enabled;
      });
      if (listos.length === 0) {
        select.appendChild(new Option("No hay tipos con plantilla publicada", ""));
        return;
      }
      select.appendChild(new Option("Elija un tipo de documento", ""));
      listos.forEach(function (item) {
        tiposPorCodigo[item.type.code] = item.type;
        select.appendChild(new Option(item.type.name + " (" + item.type.number_prefix + ")", item.type.code));
      });
    });

    function elegirPaciente(paciente) {
      elegido = paciente;
      $("paciente-elegido-documento").textContent = "Paciente: " + etiquetaPaciente(paciente);
      limpiarNodo(resultadosPaciente);
      cargarAtencionesDocumento(paciente.id);
    }

    // cargarAtencionesDocumento ofrece las atenciones del paciente como destino
    // del adjunto. Sin atención, el documento se emite igual, pero no entra en la
    // historia clínica.
    function cargarAtencionesDocumento(pacienteID) {
      var bloque = $("atencion-documento-bloque");
      var atencion = $("atencion-documento");
      limpiarNodo(atencion);
      atencion.appendChild(new Option("Sin atención", ""));
      bloque.classList.add("oculto");
      pedir("GET", "/api/patients/" + pacienteID + "/clinical/records").then(function (r) {
        if (!r.ok) { return; }
        var registros = (r.datos && r.datos.records) || [];
        if (registros.length === 0) { return; }
        registros.forEach(function (registro) {
          var etiqueta = "#" + registro.id + " · " + fecha(registro.created_at) +
            " · " + (registro.signed ? "firmada" : "borrador");
          atencion.appendChild(new Option(etiqueta, registro.id));
        });
        bloque.classList.remove("oculto");
      });
    }

    function buscarPaciente() {
      var consulta = $("busqueda-paciente-documento").value;
      limpiarNodo(resultadosPaciente);
      pedir("GET", "/api/patients?q=" + encodeURIComponent(consulta || "")).then(function (r) {
        var pacientes = (r.datos && r.datos.patients) || [];
        if (pacientes.length === 0) {
          resultadosPaciente.appendChild(texto("p", "No hay pacientes que coincidan.", "subtitulo"));
          return;
        }
        pacientes.slice(0, 8).forEach(function (paciente) {
          var fila = texto("div", undefined, "resultado-paciente");
          fila.appendChild(texto("span", etiquetaPaciente(paciente)));
          fila.appendChild(boton("Elegir", "boton boton--secundario", function () { elegirPaciente(paciente); }));
          resultadosPaciente.appendChild(fila);
        });
      });
    }

    $("buscar-paciente-documento").addEventListener("click", buscarPaciente);
    $("busqueda-paciente-documento").addEventListener("keydown", function (evento) {
      if (evento.key === "Enter") { evento.preventDefault(); buscarPaciente(); }
    });

    select.addEventListener("change", function () {
      var tipo = tiposPorCodigo[select.value];
      limpiarNodo(campos);
      limpiarNodo(resultado);
      elegido = null;
      $("paciente-elegido-documento").textContent = "Ningún paciente elegido.";
      limpiarNodo(resultadosPaciente);
      limpiarNodo($("atencion-documento"));
      $("atencion-documento").appendChild(new Option("Sin atención", ""));
      $("atencion-documento-bloque").classList.add("oculto");
      bloquePaciente.classList.toggle("oculto", !tipo || !tipo.requires_patient);
      if (!tipo) { return; }

      pedir("GET", "/api/document-templates/" + encodeURIComponent(tipo.code)).then(function (r) {
        if (!r.ok) {
          campos.appendChild(texto("p", r.datos.error || "No se pudo leer la plantilla.", "aviso aviso--error"));
          return;
        }
        var vigente = (r.datos.versions || [])[0];
        if (!vigente) {
          campos.appendChild(texto("p", "Este tipo no tiene una plantilla publicada.", "aviso aviso--error"));
          return;
        }
        var claves = marcadoresPropios(vigente.body);
        if (claves.length === 0) {
          campos.appendChild(texto("p", "La plantilla no pide datos adicionales.", "subtitulo"));
          return;
        }
        claves.forEach(function (clave) {
          var etiqueta = texto("label", nombreMarcador(clave));
          var area = texto("textarea");
          area.rows = 2;
          area.placeholder = "Se completa con la atención; podés ajustarlo antes de emitir";
          area.setAttribute("data-clave", clave);
          etiqueta.appendChild(area);
          campos.appendChild(etiqueta);
        });
      });
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      var tipo = tiposPorCodigo[select.value];
      if (!tipo) { window.alert("Elija un tipo de documento."); return; }
      if (tipo.requires_patient && !elegido) { window.alert("Elija un paciente."); return; }

      var values = {};
      Array.prototype.forEach.call(campos.querySelectorAll("[data-clave]"), function (campo) {
        values[campo.getAttribute("data-clave")] = campo.value;
      });

      pedir("POST", "/api/documents", {
        type_code: tipo.code,
        patient_id: tipo.requires_patient && elegido ? elegido.id : 0,
        record_id: tipo.requires_patient && elegido ? (Number($("atencion-documento").value) || 0) : 0,
        values: values
      }).then(function (r) {
        if (!r.ok) {
          window.alert(r.datos.error || "No se pudo emitir el documento.");
          return;
        }
        mostrarDocumentoEmitido(resultado, r.datos.document);
        Array.prototype.forEach.call(campos.querySelectorAll("textarea"), function (area) { area.value = ""; });
        cargarDocumentosEmitidos();
      });
    });
  }

  // panelDocumentosEmitidos lista los documentos ya emitidos con acceso a su
  // contenido y a su PDF.
  function panelDocumentosEmitidos(cont) {
    var panel = texto("section", undefined, "panel");
    panel.appendChild(texto("h3", "Documentos emitidos"));
    panel.appendChild(texto("p", "Los últimos documentos, del más nuevo al más viejo. Cada uno conserva el texto con el que se emitió.", "subtitulo"));
    var lista = texto("div");
    lista.id = "lista-documentos-emitidos";
    panel.appendChild(lista);
    cont.appendChild(panel);
    cargarDocumentosEmitidos();
  }

  function cargarDocumentosEmitidos() {
    var lista = $("lista-documentos-emitidos");
    if (!lista) { return; }
    limpiarNodo(lista);
    pedir("GET", "/api/documents").then(function (r) {
      if (!r.ok) {
        lista.appendChild(texto("p", r.datos.error || "No se pudieron leer los documentos emitidos.", "aviso aviso--error"));
        return;
      }
      var documentos = r.datos.documents || [];
      if (documentos.length === 0) {
        lista.appendChild(texto("p", "Todavía no se emitió ningún documento.", "subtitulo"));
        return;
      }

      var detalle = texto("div", undefined, "detalle-documento");
      var tabla = texto("table", undefined, "tabla");
      var cabeza = texto("thead");
      var fila = texto("tr");
      ["Número", "Tipo", "Paciente", "Emitido", "Acciones"].forEach(function (titulo) {
        fila.appendChild(texto("th", titulo));
      });
      cabeza.appendChild(fila);
      tabla.appendChild(cabeza);

      var cuerpo = texto("tbody");
      documentos.forEach(function (doc) {
        var tr = texto("tr");
        tr.appendChild(texto("td", doc.number));
        tr.appendChild(texto("td", doc.type_name));
        tr.appendChild(texto("td", doc.patient_name || "—"));
        tr.appendChild(texto("td", fecha(doc.issued_at)));
        var acciones = texto("td", undefined, "acciones");
        acciones.appendChild(boton("Ver", "boton boton--secundario", function () {
          pedir("GET", "/api/documents/" + encodeURIComponent(doc.id)).then(function (leido) {
            if (!leido.ok) {
              window.alert(leido.datos.error || "No se pudo leer el documento.");
              return;
            }
            mostrarDocumentoEmitido(detalle, leido.datos.document);
            detalle.scrollIntoView({ block: "nearest" });
          });
        }));
        acciones.appendChild(enlaceDescargaPDF(doc));
        tr.appendChild(acciones);
        cuerpo.appendChild(tr);
      });
      tabla.appendChild(cuerpo);
      lista.appendChild(tabla);
      lista.appendChild(detalle);
    });
  }

  function enlaceDescargaPDF(doc) {
    var enlace = document.createElement("a");
    enlace.className = "boton boton--secundario";
    enlace.href = "/api/documents/" + encodeURIComponent(doc.id) + "/pdf";
    enlace.textContent = "PDF";
    return enlace;
  }

  function mostrarDocumentoEmitido(contenedor, doc) {
    limpiarNodo(contenedor);
    var tarjeta = texto("div", undefined, "resultado-documento");
    tarjeta.appendChild(texto("strong", doc.type_name + " · " + doc.number));
    tarjeta.appendChild(texto("p", (doc.patient_name || "Sin paciente") +
      (doc.patient_document ? " · " + doc.patient_document : "") + " · " + fecha(doc.issued_at), "subtitulo"));
    tarjeta.appendChild(texto("pre", doc.body, "version-cuerpo"));
    tarjeta.appendChild(texto("p", "Huella " + doc.content_hash + " · plantilla v" + doc.template_version +
      " · PDF " + formatoBytes(doc.pdf_size), "version-hash"));
    if (doc.record_id) {
      tarjeta.appendChild(texto("p", "Adjunto a la atención #" + doc.record_id + ".", "subtitulo"));
    }
    tarjeta.appendChild(enlaceDescargaPDF(doc));
    contenedor.appendChild(tarjeta);
  }

  function cargarTiposDocumento() {
    var contenedor = $("lista-tipos-documento");
    if (!contenedor) { return; }
    limpiarNodo(contenedor);

    if (puede("documents.manage")) {
      var form = texto("form", undefined, "formulario formulario--en-linea");
      form.innerHTML =
        '<label>Nombre <input name="name" required></label>' +
        '<label>Código <input name="code" placeholder="medical_leave" required></label>' +
        '<label>Prefijo <input name="number_prefix" placeholder="INC" maxlength="8" required></label>' +
        '<label class="casilla"><input name="requires_patient" type="checkbox" checked> Exige paciente</label>' +
        '<button type="submit">Agregar tipo</button>';
      form.addEventListener("submit", function (evento) {
        evento.preventDefault();
        var datos = leer(form);
        datos.requires_patient = !!datos.requires_patient;
        pedir("POST", "/api/document-types", datos).then(function (r) {
          if (!r.ok) {
            window.alert(r.datos.error || "No se pudo crear el tipo de documento.");
            return;
          }
          cargarTiposDocumento();
          cargarEditorPlantillaDocumento();
        });
      });
      contenedor.appendChild(form);
    }

    pedir("GET", "/api/document-types").then(function (r) {
      if (!r.ok) {
        contenedor.appendChild(texto("p", r.datos.error || "No se pudieron leer los tipos de documento.", "aviso--error"));
        return;
      }
      var tipos = r.datos.types || [];
      var puedeGestionar = puede("documents.manage");
      var tabla = texto("table", undefined, "tabla");
      var cabeza = texto("thead");
      var fila = texto("tr");
      ["Nombre", "Código", "Prefijo", "Paciente", "Estado"].forEach(function (titulo) {
        fila.appendChild(texto("th", titulo));
      });
      if (puedeGestionar) { fila.appendChild(texto("th", "Acciones")); }
      cabeza.appendChild(fila);
      tabla.appendChild(cabeza);

      var cuerpo = texto("tbody");
      tipos.forEach(function (tipo) {
        var tr = texto("tr");
        tr.appendChild(texto("td", tipo.name));
        tr.appendChild(texto("td", tipo.code));
        tr.appendChild(texto("td", tipo.number_prefix));
        tr.appendChild(texto("td", tipo.requires_patient ? "Sí" : "No"));
        tr.appendChild(texto("td", tipo.enabled ? "Activo" : "Desactivado"));
        if (puedeGestionar) {
          var acciones = texto("td", undefined, "acciones");
          acciones.appendChild(boton(tipo.enabled ? "Desactivar" : "Activar", "boton boton--secundario", function () {
            pedir("POST", "/api/document-types/" + encodeURIComponent(tipo.code) + (tipo.enabled ? "/disable" : "/enable"))
              .then(function (resultado) {
                if (!resultado.ok) {
                  window.alert(resultado.datos.error || "No se pudo cambiar el estado del tipo.");
                  return;
                }
                // Activar o desactivar cambia lo que la emisión ofrece.
                pintarDocumentos();
              });
          }));
          tr.appendChild(acciones);
        }
        cuerpo.appendChild(tr);
      });
      tabla.appendChild(cuerpo);
      contenedor.appendChild(tabla);
    });
  }

  function cargarEditorPlantillaDocumento() {
    var contenedor = $("editor-plantilla-documento");
    if (!contenedor) { return; }
    limpiarNodo(contenedor);

    var barra = texto("div", undefined, "barra-plantilla");
    var select = texto("select");
    select.appendChild(new Option("Elija un tipo de documento", ""));
    barra.appendChild(select);
    contenedor.appendChild(barra);

    var cuerpo = texto("div");
    contenedor.appendChild(cuerpo);

    pedir("GET", "/api/document-types").then(function (r) {
      (r.datos.types || []).forEach(function (tipo) {
        select.appendChild(new Option(tipo.name + (tipo.enabled ? "" : " (desactivado)"), tipo.code));
      });
    });

    select.addEventListener("change", function () {
      limpiarNodo(cuerpo);
      if (select.value) { cargarPlantillaDocumento(select.value, cuerpo); }
    });
  }

  function cargarPlantillaDocumento(code, contenedor) {
    pedir("GET", "/api/document-templates/" + encodeURIComponent(code)).then(function (r) {
      limpiarNodo(contenedor);
      if (!r.ok) {
        contenedor.appendChild(texto("p", r.datos.error || "No se pudo leer la plantilla.", "aviso--error"));
        return;
      }
      var versiones = r.datos.versions || [];
      var vigente = versiones.length > 0 ? versiones[0] : null;

      if (vigente) {
        contenedor.appendChild(cabeceraVersionDocumento(vigente, "Versión vigente"));
        contenedor.appendChild(texto("pre", vigente.body, "version-cuerpo"));
      } else {
        contenedor.appendChild(texto("p", "Este tipo todavía no tiene una plantilla publicada.", "subtitulo"));
      }

      if (puede("documents.manage")) {
        contenedor.appendChild(formPublicarVersionDocumento(code, vigente, contenedor));
      }

      if (versiones.length > 0) {
        var historial = texto("div", undefined, "versiones");
        historial.appendChild(texto("h4", "Versiones publicadas"));
        versiones.forEach(function (version) {
          var item = texto("div", undefined, "version");
          item.appendChild(texto("p", "Versión " + version.version + " · " + version.title));
          item.appendChild(texto("p", (version.publisher || "autor desconocido") + " · " + fecha(version.published_at), "subtitulo"));
          if (version.change_note) {
            item.appendChild(texto("p", "Cambio: " + version.change_note, "subtitulo"));
          }
          item.appendChild(texto("p", "Hash " + recortar(version.body_hash, 16), "version-hash"));
          item.appendChild(boton("Ver esta versión", "boton boton--secundario", function () {
            var consulta = contenedor.querySelector(".version-consulta");
            if (!consulta) {
              consulta = texto("div", undefined, "version-consulta");
              contenedor.appendChild(consulta);
            }
            limpiarNodo(consulta);
            consulta.appendChild(cabeceraVersionDocumento(version, "Versión consultada"));
            consulta.appendChild(texto("pre", version.body, "version-cuerpo"));
          }));
          historial.appendChild(item);
        });
        contenedor.appendChild(historial);
      }
    });
  }

  function cabeceraVersionDocumento(version, etiqueta) {
    var cabecera = texto("div", undefined, "version-cabecera");
    cabecera.appendChild(texto("strong", etiqueta + ": versión " + version.version + " · " + version.title));
    cabecera.appendChild(texto("span", (version.publisher || "autor desconocido") + " · " + fecha(version.published_at)));
    cabecera.appendChild(texto("span", "Hash " + recortar(version.body_hash, 16), "version-hash"));
    return cabecera;
  }

  function formPublicarVersionDocumento(code, vigente, contenedor) {
    var form = texto("form", undefined, "formulario formulario--plantilla");
    form.innerHTML =
      '<label>Título <input name="title" maxlength="200" required></label>' +
      '<label>Cuerpo <textarea name="body" required></textarea></label>' +
      '<label>Nota del cambio <input name="change_note" maxlength="500" placeholder="Qué cambia y por qué"></label>' +
      '<button type="submit">Publicar versión nueva</button>';

    if (vigente) {
      form.querySelector('[name="title"]').value = vigente.title;
      form.querySelector('[name="body"]').value = vigente.body;
    }

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      var datos = leer(form);
      pedir("POST", "/api/document-templates/" + encodeURIComponent(code) + "/versions", datos).then(function (r) {
        if (!r.ok) {
          window.alert(r.datos.error || "No se pudo publicar la versión.");
          return;
        }
        // Republicar cambia lo que la emisión ofrece: se vuelve a pintar la
        // sección para que el formulario de emisión vea la versión vigente.
        pintarDocumentos();
      });
    });
    return form;
  }

  // --- Sección de agenda -------------------------------------------------
  //
  // La agenda se lee por ventana: la interfaz calcula los límites del día local y
  // los envía como instantes absolutos. El servidor no adivina qué es "hoy" para
  // el consultorio. Las citas nunca se borran: cancelar o reprogramar agrega un
  // evento y la cita sigue visible, marcada.
  //
  // La agenda se habilita primero: el profesional abre ventanas de
  // disponibilidad y solo dentro de ellas se pueden agendar citas. El calendario
  // pinta la disponibilidad como una banda de fondo y las citas encima, con un
  // color por estado.

  var ALTO_HORA = 58;

  var agenda = { fecha: "", modo: "dia", profesional: 0, carga: 0 };

  var profesionalesCache = [];

  var ESTADOS_CITA = {
    scheduled: "Agendada",
    arrived: "Llegó",
    cancelled: "Cancelada",
    no_show: "No asistió",
    completed: "Atendida"
  };

  var EVENTOS_CITA = {
    created: "Cita agendada",
    rescheduled: "Reprogramada",
    cancelled: "Cancelada",
    no_show: "Inasistencia",
    arrived: "Llegada registrada",
    completed: "Cerrada con la atención"
  };

  function dosDigitos(valor) { return valor < 10 ? "0" + valor : String(valor); }

  function isoDia(fecha) {
    return fecha.getFullYear() + "-" + dosDigitos(fecha.getMonth() + 1) + "-" + dosDigitos(fecha.getDate());
  }

  function fechaDeISO(valor) {
    var partes = String(valor).split("-");
    return new Date(Number(partes[0]), Number(partes[1]) - 1, Number(partes[2]));
  }

  function fechaHoraLocal(dia, hora) {
    var d = String(dia).split("-");
    var h = String(hora || "00:00").split(":");
    return new Date(Number(d[0]), Number(d[1]) - 1, Number(d[2]), Number(h[0]), Number(h[1]));
  }

  function sumarDias(fecha, dias) {
    return new Date(fecha.getFullYear(), fecha.getMonth(), fecha.getDate() + dias);
  }

  // sumarSemanas conserva la hora del día: sumarDias sirve para fechas, pero
  // descarta las horas y no se puede usar para repetir un bloque de agenda.
  function sumarSemanas(fecha, semanas) {
    var copia = new Date(fecha.getTime());
    copia.setDate(copia.getDate() + semanas * 7);
    return copia;
  }

  function inicioDeSemana(fecha) {
    var desdeLunes = (fecha.getDay() + 6) % 7;
    return new Date(fecha.getFullYear(), fecha.getMonth(), fecha.getDate() - desdeLunes);
  }

  function horaCorta(valor) {
    var d = new Date(valor);
    return isNaN(d.getTime()) ? "" : d.toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit" });
  }

  function diaLargo(fecha) {
    return fecha.toLocaleDateString("es", { weekday: "long", day: "numeric", month: "long" });
  }

  function diaCorto(fecha) {
    return fecha.toLocaleDateString("es", { weekday: "short" }).replace(".", "");
  }

  function horaDeMinutos(minutos) {
    return dosDigitos(Math.floor(minutos / 60)) + ":" + dosDigitos(minutos % 60);
  }

  // rangoAgenda devuelve los límites locales y los días a pintar.
  function rangoAgenda() {
    var base = fechaDeISO(agenda.fecha);
    if (agenda.modo === "semana") {
      var inicio = inicioDeSemana(base);
      var dias = [];
      for (var i = 0; i < 7; i++) { dias.push(sumarDias(inicio, i)); }
      return { desde: inicio, hasta: sumarDias(inicio, 7), dias: dias };
    }
    return { desde: base, hasta: sumarDias(base, 1), dias: [base] };
  }

  function rotuloAgenda() {
    var base = "";
    if (agenda.modo === "dia") {
      base = diaLargo(fechaDeISO(agenda.fecha));
    } else {
      var rango = rangoAgenda();
      var primero = rango.dias[0];
      var ultimo = rango.dias[6];
      var mesPrimero = primero.toLocaleDateString("es", { month: "long" });
      var mesUltimo = ultimo.toLocaleDateString("es", { month: "long" });
      if (mesPrimero === mesUltimo) {
        base = primero.getDate() + " – " + ultimo.getDate() + " de " + mesPrimero + " de " + ultimo.getFullYear();
      } else {
        base = primero.getDate() + " " + mesPrimero + " – " + ultimo.getDate() + " " + mesUltimo + " de " + ultimo.getFullYear();
      }
    }
    // Mostrar de qué profesional es la agenda
    if (agenda.profesional) {
      var prof = profesionalesCache.find(function (p) { return p.id === agenda.profesional; });
      if (prof) { base += " · " + prof.full_name; }
    } else {
      base += " · Todos los profesionales";
    }
    return base;
  }

  function profesionalesDeAgenda() {
    return pedir("GET", "/api/appointments/professionals").then(function (r) {
      return r.ok ? (r.datos.professionals || []) : [];
    });
  }

  function pintarAgenda() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Agenda", "seccion-titulo"));
    if (!agenda.fecha) { agenda.fecha = isoDia(new Date()); }

    profesionalesDeAgenda().then(function (profesionales) {
      profesionalesCache = profesionales; // cache para rotuloAgenda

      // Default: si el usuario tiene permission de agenda Y está en la lista de profesionales,
      // abrir su agenda. Si no está en la lista (ej. superadmin sin especialidad), ver todos.
      if (!agenda.profesional && sesion.usuario && puede("appointments.availability")) {
        var enLista = profesionales.some(function (p) { return p.id === sesion.usuario.id; });
        if (enLista) { agenda.profesional = sesion.usuario.id; }
      }
      var existe = profesionales.some(function (p) { return p.id === agenda.profesional; });
      if (!existe) { agenda.profesional = 0; }

      cont.appendChild(barraAgenda(profesionales));
      cont.appendChild(texto("p", rotuloAgenda(), "agenda-rotulo"));
      var destino = texto("div", undefined, "agenda");
      cont.appendChild(destino);
      cargarAgenda(destino, profesionales);
    });
  }

  function barraAgenda(profesionales) {
    var barra = texto("div", undefined, "barra-agenda");

    var navegacion = texto("div", undefined, "barra-agenda__grupo");
    navegacion.appendChild(boton("‹", "boton boton--secundario boton--icono", function () {
      moverAgenda(-1);
    })).setAttribute("aria-label", "Anterior");
    navegacion.appendChild(boton("Hoy", "boton boton--secundario", function () {
      agenda.fecha = isoDia(new Date());
      pintarAgenda();
    }));
    navegacion.appendChild(boton("›", "boton boton--secundario boton--icono", function () {
      moverAgenda(1);
    })).setAttribute("aria-label", "Siguiente");

    var selectorFecha = texto("input");
    selectorFecha.type = "date";
    selectorFecha.value = agenda.fecha;
    selectorFecha.setAttribute("aria-label", "Fecha de la agenda");
    selectorFecha.addEventListener("change", function () {
      if (selectorFecha.value) { agenda.fecha = selectorFecha.value; pintarAgenda(); }
    });
    navegacion.appendChild(selectorFecha);
    barra.appendChild(navegacion);

    var modos = texto("div", undefined, "segmentado");
    modos.appendChild(boton("Día", "segmentado__opcion" + (agenda.modo === "dia" ? " activa" : ""), function () {
      agenda.modo = "dia"; pintarAgenda();
    }));
    modos.appendChild(boton("Semana", "segmentado__opcion" + (agenda.modo === "semana" ? " activa" : ""), function () {
      agenda.modo = "semana"; pintarAgenda();
    }));
    barra.appendChild(modos);

    var selectorProfesional = texto("select");
    selectorProfesional.setAttribute("aria-label", "Profesional");
    selectorProfesional.appendChild(new Option("Todos los profesionales", "0"));
    profesionales.forEach(function (profesional) {
      selectorProfesional.appendChild(new Option(profesional.full_name, String(profesional.id)));
    });
    selectorProfesional.value = String(agenda.profesional);
    selectorProfesional.addEventListener("change", function () {
      agenda.profesional = Number(selectorProfesional.value) || 0;
      pintarAgenda();
    });
    barra.appendChild(selectorProfesional);

    var acciones = texto("div", undefined, "barra-agenda__acciones");
    if (puede("appointments.availability")) {
      acciones.appendChild(boton("Habilitar agenda", "boton boton--secundario", function () {
        panelDisponibilidad();
      }));
    }
    if (puede("appointments.manage")) {
      acciones.appendChild(boton("Nueva cita", "boton", function () { panelNuevaCita(profesionales); }));
    }
    barra.appendChild(acciones);
    return barra;
  }

  function moverAgenda(direccion) {
    var paso = agenda.modo === "semana" ? 7 * direccion : direccion;
    agenda.fecha = isoDia(sumarDias(fechaDeISO(agenda.fecha), paso));
    pintarAgenda();
  }

  function cargarAgenda(destino, profesionales) {
    var rango = rangoAgenda();
    var desde = encodeURIComponent(rango.desde.toISOString());
    var hasta = encodeURIComponent(rango.hasta.toISOString());
    var rutaCitas = "/api/appointments?from=" + desde + "&to=" + hasta;
    var rutaBloques = "/api/appointments/availability?from=" + desde + "&to=" + hasta;
    if (agenda.profesional) {
      rutaCitas += "&professional_id=" + agenda.profesional;
      rutaBloques += "&professional_id=" + agenda.profesional;
    }

    agenda.carga++;
    var token = agenda.carga;
    limpiarNodo(destino);
    destino.appendChild(texto("p", "Cargando la agenda…", "subtitulo"));

    Promise.all([
      pedir("GET", rutaCitas),
      agenda.profesional ? pedir("GET", rutaBloques) : Promise.resolve({ ok: true, datos: { blocks: [] } })
    ]).then(function (resultados) {
      if (token !== agenda.carga) { return; }
      limpiarNodo(destino);
      if (!resultados[0].ok) {
        destino.appendChild(texto("p", resultados[0].datos.error || "No se pudo leer la agenda.", "aviso aviso--error"));
        return;
      }
      if (!resultados[1].ok) {
        destino.appendChild(texto("p", resultados[1].datos.error || "No se pudo leer la disponibilidad.", "aviso aviso--error"));
        return;
      }
      var citas = resultados[0].datos.appointments || [];
      var bloques = resultados[1].datos.blocks || [];
      destino.appendChild(pintarCalendario(rango, citas, bloques, profesionales));
      if (!agenda.profesional) {
        destino.appendChild(texto("p", "Elegí un profesional para ver su disponibilidad y agendar en un horario habilitado.", "subtitulo agenda-nota"));
      } else if (bloques.length === 0 && citas.length === 0) {
        destino.appendChild(texto("p", puede("appointments.availability") ? "Todavía no habilitaste agenda en este período." : "El profesional no habilitó agenda en este período.", "subtitulo agenda-nota"));
      }
    });
  }

  // limitesCalendario calcula la primera y la última hora visible. Si no hay
  // datos usa una jornada razonable; si hay citas o bloques fuera de ella, se
  // extiende para no esconder nada.
  function limitesCalendario(citas, bloques) {
    var desde = 8 * 60;
    var hasta = 18 * 60;
    var hayDatos = false;
    function mirar(inicio, fin) {
      var a = new Date(inicio);
      var b = new Date(fin);
      if (isNaN(a.getTime()) || isNaN(b.getTime())) { return; }
      hayDatos = true;
      desde = Math.min(desde, (a.getHours() * 60) + a.getMinutes());
      hasta = Math.max(hasta, (b.getHours() * 60) + b.getMinutes());
    }
    citas.forEach(function (cita) { mirar(cita.starts_at, cita.ends_at); });
    bloques.forEach(function (bloque) { mirar(bloque.starts_at, bloque.ends_at); });
    desde = Math.floor(desde / 60) * 60;
    hasta = Math.ceil(hasta / 60) * 60;
    if (hasta > 24 * 60) { hasta = 24 * 60; }
    if (hasta - desde < 240) {
      hasta = Math.min(24 * 60, desde + 240);
      if (hasta - desde < 240) { desde = Math.max(0, hasta - 240); }
    }
    if (!hayDatos) { desde = 8 * 60; hasta = 18 * 60; }
    return { desde: desde, hasta: hasta };
  }

  function pintarCalendario(rango, citas, bloques, profesionales) {
    var limite = limitesCalendario(citas, bloques);
    var alto = ((limite.hasta - limite.desde) / 60) * ALTO_HORA;
    var calendario = texto("div", undefined, "calendario" + (rango.dias.length > 1 ? " calendario--semana" : ""));
    calendario.style.setProperty("--dias", String(rango.dias.length));
    calendario.style.setProperty("--alto-hora", ALTO_HORA + "px");
    calendario.style.setProperty("--alto-cuerpo", alto + "px");

    var eje = texto("div", undefined, "calendario__eje");
    eje.appendChild(texto("div", undefined, "calendario__eje-cabecera"));
    var ejeCuerpo = texto("div", undefined, "calendario__eje-cuerpo");
    ejeCuerpo.style.height = alto + "px";
    for (var minuto = limite.desde; minuto < limite.hasta; minuto += 60) {
      var etiqueta = texto("span", horaDeMinutos(minuto), "calendario__hora");
      etiqueta.style.top = (((minuto - limite.desde) / 60) * ALTO_HORA) + "px";
      ejeCuerpo.appendChild(etiqueta);
    }
    eje.appendChild(ejeCuerpo);
    calendario.appendChild(eje);

    var columnas = texto("div", undefined, "calendario__columnas");
    columnas.style.gridTemplateColumns = "repeat(" + rango.dias.length + ", minmax(0, 1fr))";

    rango.dias.forEach(function (dia) {
      columnas.appendChild(pintarDiaCalendario(dia, citas, bloques, limite, alto, profesionales));
    });
    calendario.appendChild(columnas);
    return calendario;
  }

  function pintarDiaCalendario(dia, citas, bloques, limite, alto, profesionales) {
    var columna = texto("section", undefined, "calendario__dia");
    var cabecera = texto("header", undefined, "calendario__dia-cabecera" +
      (isoDia(dia) === isoDia(new Date()) ? " calendario__dia-cabecera--hoy" : ""));
    cabecera.appendChild(texto("span", diaCorto(dia), "calendario__dia-nombre"));
    cabecera.appendChild(texto("span", String(dia.getDate()), "calendario__dia-numero"));
    columna.appendChild(cabecera);

    var cuerpo = texto("div", undefined, "calendario__cuerpo");
    cuerpo.style.height = alto + "px";
    cuerpo.dataset.dia = isoDia(dia);

    for (var minuto = limite.desde + 60; minuto < limite.hasta; minuto += 60) {
      var linea = texto("div", undefined, "calendario__linea");
      linea.style.top = (((minuto - limite.desde) / 60) * ALTO_HORA) + "px";
      cuerpo.appendChild(linea);
    }

    var inicioDia = dia.getTime();
    var finDia = sumarDias(dia, 1).getTime();

    bloques.forEach(function (bloque) {
      var inicio = new Date(bloque.starts_at).getTime();
      var fin = new Date(bloque.ends_at).getTime();
      if (fin <= inicioDia || inicio >= finDia) { return; }
      cuerpo.appendChild(pintarBloque(bloque, Math.max(inicio, inicioDia), Math.min(fin, finDia), inicioDia, limite));
    });

    var delDia = citas.filter(function (cita) {
      var inicio = new Date(cita.starts_at).getTime();
      var fin = new Date(cita.ends_at).getTime();
      return fin > inicioDia && inicio < finDia;
    });
    agruparEventos(delDia).forEach(function (cita) {
      var inicio = Math.max(new Date(cita.starts_at).getTime(), inicioDia);
      var fin = Math.min(new Date(cita.ends_at).getTime(), finDia);
      cuerpo.appendChild(pintarEvento(cita, inicio, fin, inicioDia, limite));
    });

    cuerpo.addEventListener("click", function (evento) {
      if (evento.target.closest(".evento, .bloque-disponible")) { return; }
      if (!puede("appointments.manage")) { return; }
      if (!agenda.profesional) {
        window.alert("Elegí un profesional para agendar en su agenda.");
        return;
      }
      var rect = cuerpo.getBoundingClientRect();
      var minutos = limite.desde + (((evento.clientY - rect.top) / ALTO_HORA) * 60);
      minutos = Math.round(minutos / 15) * 15;
      if (minutos < limite.desde || minutos >= limite.hasta) { return; }
      panelNuevaCita(profesionales, {
        fecha: isoDia(dia),
        hora: horaDeMinutos(minutos),
        professional_id: agenda.profesional
      });
    });

    columna.appendChild(cuerpo);
    return columna;
  }

  // agruparEventos reparte en carriles las citas que se superponen, para que dos
  // profesionales a la misma hora se vean lado a lado en la vista "Todos".
  function agruparEventos(eventos) {
    var orden = eventos.slice().sort(function (a, b) {
      return new Date(a.starts_at).getTime() - new Date(b.starts_at).getTime();
    });
    var grupos = [];
    var actual = [];
    var fines = [];

    function cerrar() {
      if (actual.length === 0) { return; }
      actual.forEach(function (evento) { evento._carriles = fines.length || 1; });
      actual = [];
      fines = [];
    }

    orden.forEach(function (evento) {
      var inicio = new Date(evento.starts_at).getTime();
      var fin = new Date(evento.ends_at).getTime();
      if (actual.length > 0 && inicio >= Math.max.apply(null, fines)) { cerrar(); }
      var carril = -1;
      for (var i = 0; i < fines.length; i++) {
        if (fines[i] <= inicio) { carril = i; break; }
      }
      if (carril === -1) {
        carril = fines.length;
        fines.push(fin);
      } else {
        fines[carril] = fin;
      }
      evento._carril = carril;
      actual.push(evento);
    });
    cerrar();
    return orden;
  }

  function pintarBloque(bloque, inicio, fin, inicioDia, limite) {
    var top = (((inicio - inicioDia) / 60000 - limite.desde) / 60) * ALTO_HORA;
    var alto = Math.max(18, (((fin - inicio) / 60000) / 60) * ALTO_HORA - 2);
    var propio = sesion.usuario && bloque.professional_id === sesion.usuario.id;
    var caja = texto("div", undefined, "bloque-disponible" + (propio ? " bloque-disponible--propio" : ""));
    caja.style.top = top + "px";
    caja.style.height = alto + "px";
    caja.title = "Disponible " + horaCorta(bloque.starts_at) + "–" + horaCorta(bloque.ends_at) +
      (bloque.notes ? " · " + bloque.notes : "");

    var contenido = texto("div", undefined, "bloque-disponible__texto");
    contenido.appendChild(texto("strong", horaCorta(bloque.starts_at) + "–" + horaCorta(bloque.ends_at), "bloque-disponible__hora"));
    if (!propio && agenda.modo === "semana") {
      contenido.appendChild(texto("span", bloque.professional_name, "bloque-disponible__prof"));
    }
    if (bloque.notes) { contenido.appendChild(texto("span", bloque.notes, "bloque-disponible__nota")); }
    caja.appendChild(contenido);

    if (propio && puede("appointments.availability")) {
      var cerrar = boton("×", "bloque-disponible__cerrar", function (evento) {
        evento.stopPropagation();
        cerrarBloque(bloque);
      });
      cerrar.setAttribute("aria-label", "Cerrar esta disponibilidad");
      caja.appendChild(cerrar);
    }
    return caja;
  }

  function cerrarBloque(bloque) {
    if (!window.confirm("¿Cerrar la agenda de " + horaCorta(bloque.starts_at) + " a " + horaCorta(bloque.ends_at) + "?")) {
      return;
    }
    pedir("POST", "/api/appointments/availability/" + bloque.id + "/cancel", {}).then(function (r) {
      if (r.ok) {
        pintarAgenda();
      } else {
        window.alert(r.datos.error || "No se pudo cerrar la disponibilidad.");
      }
    });
  }

  function pintarEvento(cita, inicio, fin, inicioDia, limite) {
    var top = (((inicio - inicioDia) / 60000 - limite.desde) / 60) * ALTO_HORA;
    var alto = Math.max(22, (((fin - inicio) / 60000) / 60) * ALTO_HORA - 3);
    var carriles = cita._carriles || 1;
    var carril = cita._carril || 0;
    var ancho = 100 / carriles;

    var evento = boton("", "evento evento--" + cita.status + (alto < 42 ? " evento--corto" : ""), function (click) {
      click.stopPropagation();
      panelCita(cita);
    });
    evento.type = "button";
    evento.style.top = top + "px";
    evento.style.height = alto + "px";
    evento.style.left = "calc(" + (carril * ancho) + "% + 3px)";
    evento.style.width = "calc(" + ancho + "% - 6px)";
    evento.title = horaCorta(cita.starts_at) + "–" + horaCorta(cita.ends_at) + " · " +
      cita.patient_name + " · " + (ESTADOS_CITA[cita.status] || cita.status);

    var etiquetaHora = agenda.modo === "semana"
      ? horaCorta(cita.starts_at)
      : horaCorta(cita.starts_at) + "–" + horaCorta(cita.ends_at);
    var hora = texto("span", etiquetaHora, "evento__hora");
    var paciente = texto("strong", cita.patient_name, "evento__paciente");
    evento.appendChild(hora);
    evento.appendChild(paciente);
    if (alto >= 42) {
      evento.appendChild(texto("span", cita.professional_name, "evento__prof"));
    }
    return evento;
  }

  function panelDeAgenda(titulo, subtitulo) {
    limpiarPaneles("panel-agenda");
    var panel = texto("section", undefined, "panel panel-agenda");
    panel.appendChild(texto("h3", titulo));
    if (subtitulo) { panel.appendChild(texto("p", subtitulo, "subtitulo")); }
    $("contenido").appendChild(panel);
    return panel;
  }

  function panelCita(cita) {
    var panel = panelDeAgenda(
      cita.patient_name,
      fecha(cita.starts_at) + " · " + cita.professional_name
    );
    var estado = texto("div", undefined, "ficha-cita__estado");
    estado.appendChild(texto("span", ESTADOS_CITA[cita.status] || cita.status, "insignia cita__estado--" + cita.status));
    estado.appendChild(texto("span", horaCorta(cita.starts_at) + "–" + horaCorta(cita.ends_at), "subtitulo"));
    panel.appendChild(estado);
    if (cita.notes) { panel.appendChild(texto("p", cita.notes)); }

    var acciones = texto("div", undefined, "acciones");
    if (puede("appointments.manage") && cita.status === "scheduled") {
      acciones.appendChild(boton("Llegó", "boton boton--secundario", function () {
        accionCita(cita.id, "arrive", undefined);
      }));
      acciones.appendChild(boton("Reprogramar", "boton boton--secundario", function () {
        panelReprogramar(cita);
      }));
      acciones.appendChild(boton("No asistió", "boton boton--secundario", function () {
        panelMotivo("no_show", cita);
      }));
      acciones.appendChild(boton("Cancelar", "boton boton--secundario", function () {
        panelMotivo("cancel", cita);
      }));
    }
    if (cita.status === "arrived" && puede("clinical.records.write")) {
      acciones.appendChild(boton("Iniciar atención", "boton", function () { iniciarAtencionDeCita(cita); }));
    }
    if (puede("appointments.manage") && cita.status === "arrived") {
      acciones.appendChild(boton("Enlazar atención", "boton boton--secundario", function () { panelEnlazar(cita); }));
    }
    acciones.appendChild(boton("Historia", "boton boton--secundario", function () { panelHistoriaCita(cita); }));
    panel.appendChild(acciones);
  }

  function accionCita(id, accion, cuerpo) {
    pedir("POST", "/api/appointments/" + id + "/" + accion, cuerpo).then(function (r) {
      if (r.ok) { pintarAgenda(); }
      else { window.alert(r.datos.error || "No se pudo completar la acción."); }
    });
  }

  // iniciarAtencionDeCita abre la historia del paciente con la atención del día
  // lista para cargar. Evita el recorrido Agenda → Historia → buscar paciente →
  // nueva atención justo cuando el paciente ya está en el consultorio.
  function iniciarAtencionDeCita(cita) {
    pedir("GET", "/api/patients/" + cita.patient_id).then(function (r) {
      if (!r.ok) {
        window.alert(r.datos.error || "No se pudo abrir el paciente de la cita.");
        return;
      }
      abrirSeccion("clinical");
      panelHistoria(r.datos.patient, { cita: cita });
    });
  }

  // enlazarCitaConAtencion cierra la cita con la atención recién registrada. Si
  // el enlace falla, la atención ya quedó guardada: se avisa y la cita se puede
  // enlazar a mano desde la agenda.
  function enlazarCitaConAtencion(cita, recordID) {
    pedir("POST", "/api/appointments/" + cita.id + "/link-encounter", { record_id: recordID }).then(function (r) {
      if (r.ok) { return; }
      window.alert("La atención quedó registrada, pero la cita no se pudo cerrar: " +
        (r.datos.error || "error desconocido") + ". Podés enlazarla a mano desde la agenda.");
    });
  }

  function panelNuevaCita(profesionales, sugerencia) {
    if (!puede("patients.read")) {
      window.alert("Para agendar hace falta ver el padrón de pacientes.");
      return;
    }
    sugerencia = sugerencia || {};
    var panel = panelDeAgenda("Nueva cita", "Solo se puede agendar dentro de la agenda habilitada del profesional.");
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Paciente <select name="patient_id" required></select></label>' +
      '<label>Profesional <select name="professional_id" required></select></label>' +
      '<label>Especialidad <select name="specialty_code"></select></label>' +
      '<label>Fecha <input name="fecha" type="date" required></label>' +
      '<label>Hora <input name="hora" type="time" required></label>' +
      '<label>Duración <select name="duracion">' +
      '<option value="15">15 min</option><option value="30">30 min</option>' +
      '<option value="45">45 min</option><option value="60">60 min</option></select></label>' +
      '<label>Notas <input name="notes"></label>' +
      '<button type="submit">Agendar</button>' +
      '<p class="aviso aviso--error" data-error="nueva-cita" role="alert"></p>';
    panel.appendChild(form);
    form.elements.fecha.value = sugerencia.fecha || agenda.fecha;
    form.elements.hora.value = sugerencia.hora || "09:00";
    form.elements.duracion.value = "30";

    var selector = form.elements.professional_id;
    var especialidad = form.elements.specialty_code;

    // La especialidad decide qué profesionales se ofrecen: solo los que la
    // ejercen. Al cambiar de especialidad se vuelve a armar la lista sin pedir
    // nada al servidor, porque cada profesional ya viene con las suyas.
    function refrescarProfesionales() {
      var code = especialidad.value;
      var elegido = selector.value ? Number(selector.value) : 0;
      if (!elegido) { elegido = sugerencia.professional_id || agenda.profesional || 0; }
      limpiarNodo(selector);
      var disponibles = profesionales.filter(function (profesional) {
        return !code || (profesional.specialties || []).indexOf(code) >= 0;
      });
      if (disponibles.length === 0) {
        selector.appendChild(new Option("No hay profesionales para esa especialidad", ""));
        aviso("nueva-cita", "No hay ninguna cuenta que ejerza esa especialidad. Asignala en Usuarios o elegí otra.");
        return;
      }
      disponibles.forEach(function (profesional) {
        selector.appendChild(new Option(profesional.full_name, String(profesional.id)));
      });
      var existe = disponibles.some(function (profesional) { return profesional.id === elegido; });
      selector.value = String(existe ? elegido : disponibles[0].id);
    }

    // La especialidad es la que después agrupa el reporte de pacientes. Solo se
    // ofrecen las activas; si la cuenta no puede leer el catálogo, la cita queda
    // con medicina general, que es el perfil por defecto del consultorio.
    pedir("GET", "/api/catalog/specialties").then(function (r) {
      var listado = r.ok ? (r.datos.specialties || []) : [];
      listado.filter(function (esp) { return esp.enabled; }).forEach(function (esp) {
        especialidad.appendChild(new Option(esp.label, esp.code));
      });
      if (especialidad.options.length === 0) {
        especialidad.appendChild(new Option("Medicina general", "medicine"));
      }
      especialidad.value = especialidad.querySelector('option[value="medicine"]')
        ? "medicine"
        : especialidad.options[0].value;
      if (sugerencia.specialty_code) {
        especialidad.value = sugerencia.specialty_code;
      }
      refrescarProfesionales();
    });
    especialidad.addEventListener("change", refrescarProfesionales);

    pedir("GET", "/api/patients").then(function (r) {
      var pacientes = r.ok ? (r.datos.patients || []) : [];
      var destino = form.elements.patient_id;
      if (pacientes.length === 0) {
        destino.appendChild(new Option("No hay pacientes registrados", ""));
        return;
      }
      destino.appendChild(new Option("Elegir paciente", ""));
      pacientes.forEach(function (paciente) {
        destino.appendChild(new Option(paciente.full_name, String(paciente.id)));
      });
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("nueva-cita", "");
      var datos = leer(form);
      if (!datos.patient_id) { aviso("nueva-cita", "Elegí un paciente."); return; }
      if (!datos.professional_id) { aviso("nueva-cita", "Elegí un profesional."); return; }
      var inicio = fechaHoraLocal(datos.fecha, datos.hora);
      var fin = new Date(inicio.getTime() + (parseInt(datos.duracion, 10) || 30) * 60000);
      pedir("POST", "/api/appointments", {
        patient_id: Number(datos.patient_id),
        professional_id: Number(datos.professional_id),
        specialty_code: datos.specialty_code || "",
        starts_at: inicio.toISOString(),
        ends_at: fin.toISOString(),
        notes: datos.notes
      }).then(function (r) {
        if (r.ok) { pintarAgenda(); }
        else { aviso("nueva-cita", r.datos.error || "No se pudo agendar la cita."); }
      });
    });
  }

  function panelDisponibilidad() {
    var panel = panelDeAgenda("Habilitar agenda", "Abrí una ventana concreta. Si un día no venís, cerrá ese bloque.");
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Fecha <input name="fecha" type="date" required></label>' +
      '<label>Desde <input name="desde" type="time" required></label>' +
      '<label>Hasta <input name="hasta" type="time" required></label>' +
      '<label>Repetir <select name="repetir">' +
      '<option value="1">Solo ese día</option>' +
      '<option value="2">2 semanas</option>' +
      '<option value="4">4 semanas</option>' +
      '<option value="8">8 semanas</option></select></label>' +
      '<label>Notas <input name="notes" placeholder="Consultorio 2, control, etc."></label>' +
      '<button type="submit">Habilitar</button>' +
      '<p class="aviso aviso--error" data-error="disponibilidad" role="alert"></p>';
    panel.appendChild(form);
    form.elements.fecha.value = agenda.fecha;
    form.elements.desde.value = "09:00";
    form.elements.hasta.value = "13:00";

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("disponibilidad", "");
      if (!agenda.profesional) {
        aviso("disponibilidad", "Elegí un profesional en el selector para habilitar su agenda.");
        return;
      }
      var datos = leer(form);
      var inicio = fechaHoraLocal(datos.fecha, datos.desde);
      var fin = fechaHoraLocal(datos.fecha, datos.hasta);
      if (fin <= inicio) {
        aviso("disponibilidad", "La hora de cierre debe ser posterior a la de apertura.");
        return;
      }
      var semanas = parseInt(datos.repetir, 10) || 1;
      var creados = 0;

      function guardar(indice) {
        if (indice >= semanas) { pintarAgenda(); return; }
        var dia = sumarSemanas(inicio, indice);
        var cierre = sumarSemanas(fin, indice);
        pedir("POST", "/api/appointments/availability", {
          professional_id: agenda.profesional,
          starts_at: dia.toISOString(),
          ends_at: cierre.toISOString(),
          notes: datos.notes
        }).then(function (r) {
          if (!r.ok) {
            var mensaje = r.datos.error || "No se pudo habilitar la agenda.";
            if (creados > 0) { mensaje = "Se habilitaron " + creados + " semana(s). " + mensaje; }
            window.alert(mensaje);
            pintarAgenda();
            return;
          }
          creados++;
          guardar(indice + 1);
        });
      }
      guardar(0);
    });
  }

  function panelReprogramar(cita) {
    var inicio = new Date(cita.starts_at);
    var panel = panelDeAgenda("Reprogramar la cita", cita.patient_name + " · " + fecha(cita.starts_at));
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Fecha <input name="fecha" type="date" required></label>' +
      '<label>Hora <input name="hora" type="time" required></label>' +
      '<label>Duración <select name="duracion">' +
      '<option value="15">15 min</option><option value="30">30 min</option>' +
      '<option value="45">45 min</option><option value="60">60 min</option></select></label>' +
      '<label>Motivo <select name="reason_code" required></select></label>' +
      '<label>Explicación (opcional) <input name="reason_text"></label>' +
      '<button type="submit">Mover la cita</button>' +
      '<p class="aviso aviso--error" data-error="reprogramar" role="alert"></p>';
    panel.appendChild(form);
    form.elements.fecha.value = isoDia(inicio);
    form.elements.hora.value = dosDigitos(inicio.getHours()) + ":" + dosDigitos(inicio.getMinutes());
    form.elements.duracion.value = String(cita.duration_minutes);

    var selector = form.elements.reason_code;
    pedir("GET", "/api/appointments/reasons?kind=reschedule").then(function (r) {
      (r.ok ? (r.datos.reasons || []) : []).forEach(function (motivo) {
        selector.appendChild(new Option(motivo.label, motivo.code));
      });
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("reprogramar", "");
      var datos = leer(form);
      var nuevoInicio = fechaHoraLocal(datos.fecha, datos.hora);
      var nuevoFin = new Date(nuevoInicio.getTime() + (parseInt(datos.duracion, 10) || 30) * 60000);
      pedir("POST", "/api/appointments/" + cita.id + "/reschedule", {
        starts_at: nuevoInicio.toISOString(),
        ends_at: nuevoFin.toISOString(),
        reason_code: datos.reason_code,
        reason_text: datos.reason_text
      }).then(function (r) {
        if (r.ok) { pintarAgenda(); }
        else { aviso("reprogramar", r.datos.error || "No se pudo reprogramar la cita."); }
      });
    });
  }

  function panelMotivo(tipo, cita) {
    var esCancelacion = tipo === "cancel";
    var panel = panelDeAgenda(
      esCancelacion ? "Cancelar la cita" : "Registrar la inasistencia",
      cita.patient_name + " · " + fecha(cita.starts_at)
    );
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Motivo <select name="reason_code" required></select></label>' +
      '<label>Explicación <input name="reason_text"></label>' +
      '<button type="submit">' + (esCancelacion ? "Cancelar la cita" : "Registrar la inasistencia") + '</button>' +
      '<p class="aviso aviso--error" data-error="motivo-cita" role="alert"></p>';
    panel.appendChild(form);

    var selector = form.elements.reason_code;
    pedir("GET", "/api/appointments/reasons?kind=" + tipo).then(function (r) {
      (r.ok ? (r.datos.reasons || []) : []).forEach(function (motivo) {
        selector.appendChild(new Option(motivo.label, motivo.code));
      });
    });

    form.addEventListener("submit", function (evento) {
      evento.preventDefault();
      aviso("motivo-cita", "");
      var datos = leer(form);
      pedir("POST", "/api/appointments/" + cita.id + "/" + (esCancelacion ? "cancel" : "no-show"), {
        reason_code: datos.reason_code,
        reason_text: datos.reason_text
      }).then(function (r) {
        if (r.ok) { pintarAgenda(); }
        else { aviso("motivo-cita", r.datos.error || "No se pudo registrar el motivo."); }
      });
    });
  }

  function panelEnlazar(cita) {
    var panel = panelDeAgenda("Enlazar con la atención", cita.patient_name + " · " + fecha(cita.starts_at));
    var lista = texto("div");
    panel.appendChild(lista);

    pedir("GET", "/api/patients/" + cita.patient_id + "/clinical/records").then(function (r) {
      if (!r.ok) {
        lista.appendChild(texto("p", r.datos.error || "No se pudo leer la historia clínica.", "aviso aviso--error"));
        return;
      }
      var registros = (r.datos.records || []).filter(function (registro) { return registro.kind === "encounter"; });
      if (registros.length === 0) {
        lista.appendChild(texto("p", "El paciente todavía no tiene atenciones para enlazar.", "subtitulo"));
        return;
      }
      registros.forEach(function (registro) {
        var fila = texto("div", undefined, "cita-evento");
        fila.appendChild(texto("strong", fecha(registro.created_at)));
        fila.appendChild(texto("p", recortar(registro.content, 120)));
        fila.appendChild(boton("Enlazar esta atención", "boton", function () {
          pedir("POST", "/api/appointments/" + cita.id + "/link-encounter", { record_id: registro.id }).then(function (enlace) {
            if (enlace.ok) { pintarAgenda(); }
            else { window.alert(enlace.datos.error || "No se pudo enlazar la atención."); }
          });
        }));
        lista.appendChild(fila);
      });
    });
  }

  function panelHistoriaCita(cita) {
    var panel = panelDeAgenda("Historia de la cita", cita.patient_name + " · " + fecha(cita.starts_at));
    var lista = texto("div");
    panel.appendChild(lista);

    Promise.all([
      pedir("GET", "/api/appointments/" + cita.id),
      pedir("GET", "/api/appointments/reasons?kind=cancel"),
      pedir("GET", "/api/appointments/reasons?kind=no_show"),
      pedir("GET", "/api/appointments/reasons?kind=reschedule")
    ]).then(function (resultados) {
      if (!resultados[0].ok) {
        lista.appendChild(texto("p", resultados[0].datos.error || "No se pudo leer la historia de la cita.", "aviso aviso--error"));
        return;
      }
      var etiquetas = {};
      [resultados[1], resultados[2], resultados[3]].forEach(function (r) {
        (r.ok ? (r.datos.reasons || []) : []).forEach(function (motivo) { etiquetas[motivo.code] = motivo.label; });
      });
      (resultados[0].datos.events || []).forEach(function (evento) {
        var linea = texto("div", undefined, "cita-evento");
        linea.appendChild(texto("strong", EVENTOS_CITA[evento.kind] || evento.kind));
        linea.appendChild(texto("span", " · " + fecha(evento.occurred_at)));
        linea.appendChild(texto("span", " · " + (evento.actor_name || "usuario " + evento.actor_id)));
        if (evento.reason_code) {
          linea.appendChild(texto("p", (etiquetas[evento.reason_code] || evento.reason_code) +
            (evento.reason_text ? ": " + evento.reason_text : "")));
        }
        if (evento.kind === "rescheduled") {
          linea.appendChild(texto("p", "De " + fecha(evento.previous_starts_at) + " a " + fecha(evento.new_starts_at)));
        }
        lista.appendChild(linea);
      });
    });
  }

  // --- Reportes -----------------------------------------------------------
  //
  // Los reportes se generan contra el servidor y muestran conteos del período.
  // El desde y el hasta se eligen como días locales: el servidor recibe
  // instantes UTC y no adivina qué es "hoy" para el consultorio.

  var reportes = { desde: "", hasta: "" };

  var ETIQUETAS_ESTADO_CITA = {
    scheduled: "Agendadas",
    arrived: "En sala",
    completed: "Atendidas",
    no_show: "No asistieron",
    cancelled: "Canceladas"
  };

  function pintarReportes() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Reportes", "seccion-titulo"));
    cont.appendChild(texto("p",
      "Conteos de la operación del consultorio en el período elegido. " +
      "No incluyen el contenido de las historias clínicas.",
      "subtitulo"));

    if (!reportes.desde || !reportes.hasta) {
      var hoy = new Date();
      reportes.desde = isoDia(sumarDias(hoy, -29));
      reportes.hasta = isoDia(hoy);
    }

    var filtros = texto("form", undefined, "formulario formulario--en-linea");
    filtros.innerHTML =
      '<label>Desde <input name="desde" type="date" required></label>' +
      '<label>Hasta <input name="hasta" type="date" required></label>' +
      '<button type="submit">Generar reportes</button>';
    filtros.elements.desde.value = reportes.desde;
    filtros.elements.hasta.value = reportes.hasta;
    cont.appendChild(filtros);

    var destino = texto("div", undefined, "reportes");
    cont.appendChild(destino);

    function cargar() {
      var desde = filtros.elements.desde.value;
      var hasta = filtros.elements.hasta.value;
      limpiarNodo(destino);
      if (!desde || !hasta || hasta < desde) {
        destino.appendChild(texto("p",
          "La fecha de inicio debe ser anterior o igual a la de fin.",
          "aviso aviso--error"));
        return;
      }
      reportes.desde = desde;
      reportes.hasta = hasta;
      var consulta = "?from=" + encodeURIComponent(fechaDeISO(desde).toISOString()) +
        "&to=" + encodeURIComponent(sumarDias(fechaDeISO(hasta), 1).toISOString());
      destino.appendChild(texto("p", "Generando reportes…", "subtitulo"));
      pedir("GET", "/api/reports/summary" + consulta).then(function (r) {
        limpiarNodo(destino);
        if (!r.ok) {
          destino.appendChild(texto("p",
            r.datos.error || "No se pudieron generar los reportes.",
            "aviso aviso--error"));
          return;
        }
        pintarResumenReportes(destino, r.datos, consulta);
      });
    }

    filtros.addEventListener("submit", function (evento) { evento.preventDefault(); cargar(); });
    cargar();
  }

  // pintarResumenReportes arma las cuatro secciones con la misma forma: una
  // cabecera con la exportación, métricas destacadas y, cuando aporta, la tabla
  // de detalle. Los CSV llevan el mismo rango que la pantalla.
  function pintarResumenReportes(destino, datos, consulta) {
    var tablero = datos.overview || {};
    var pacientes = datos.patients || {};
    var citas = datos.appointments || {};
    var recuperacion = datos.recall || {};
    var clinica = datos.clinical || {};
    var almacenamiento = datos.storage || {};

    // El tablero va primero: es la respuesta corta a "¿cómo nos fue este mes?".
    // Las tasas solo tienen sentido si hubo citas; sin ellas se muestra el conteo.
    if (tablero.available !== false) {
      var panelTablero = texto("section", undefined, "panel reporte reporte--tablero");
      var cabeceraTablero = texto("div", undefined, "reporte__cabecera");
      cabeceraTablero.appendChild(texto("h3", "Tablero del período"));
      panelTablero.appendChild(cabeceraTablero);
      var metricasTablero = texto("dl", undefined, "reporte__metricas");
      [
        ["Pacientes atendidos", valorMetrica(tablero.patients_seen)],
        ["Citas del período", valorMetrica(tablero.appointments)],
        ["Canceladas", metricaConTasa(tablero.cancelled, tablero.cancelled_rate, tablero.appointments)],
        ["Inasistencias", metricaConTasa(tablero.no_show, tablero.no_show_rate, tablero.appointments)]
      ].forEach(function (metrica) {
        var bloque = texto("div", undefined, "reporte__metrica");
        bloque.appendChild(texto("dt", metrica[0]));
        bloque.appendChild(texto("dd", metrica[1]));
        metricasTablero.appendChild(bloque);
      });
      panelTablero.appendChild(metricasTablero);
      destino.appendChild(panelTablero);
    }

    var panelPacientes = panelReporte("Pacientes", pacientes, [
      ["Total", pacientes.total],
      ["Activos", pacientes.active],
      ["Deshabilitados", pacientes.disabled],
      ["Nuevos en el período", pacientes.created]
    ], "patients", consulta);

    var filas = pacientes.by_specialty || [];
    if (pacientes.available === false) {
      // panelReporte ya explicó la falta de permiso.
    } else if (filas.length === 0) {
      panelPacientes.appendChild(texto("p", "Sin pacientes por especialidad en el período.", "subtitulo"));
    } else {
      var tabla = texto("table", undefined, "tabla");
      var cabeza = texto("thead");
      var fila = texto("tr");
      ["Especialidad", "Pacientes", "Citas", "Canceladas"].forEach(function (titulo) {
        fila.appendChild(texto("th", titulo));
      });
      cabeza.appendChild(fila);
      tabla.appendChild(cabeza);
      var cuerpo = texto("tbody");
      filas.forEach(function (item) {
        var filaCuerpo = texto("tr");
        filaCuerpo.appendChild(texto("td", item.label || item.code || "Sin especialidad"));
        filaCuerpo.appendChild(texto("td", valorMetrica(item.patients)));
        filaCuerpo.appendChild(texto("td", valorMetrica(item.appointments)));
        filaCuerpo.appendChild(texto("td", valorMetrica(item.cancelled)));
        cuerpo.appendChild(filaCuerpo);
      });
      tabla.appendChild(cuerpo);
      panelPacientes.appendChild(tabla);
    }
    destino.appendChild(panelPacientes);

    var panelCitas = panelReporte("Citas", citas, [
      ["Total", citas.total],
      ["Agendadas", (citas.by_status || {}).scheduled],
      ["Atendidas", (citas.by_status || {}).completed],
      ["Canceladas", (citas.by_status || {}).cancelled],
      ["No asistieron", (citas.by_status || {}).no_show]
    ], "appointments", consulta);
    if (citas.available !== false && (citas.total || 0) === 0) {
      panelCitas.appendChild(texto("p", "No hubo citas en el período.", "subtitulo"));
    }
    destino.appendChild(panelCitas);

    // Detalle de la agenda: quién atiende, por qué se canceló, quién canceló y
    // por qué no asistió. Exige el mismo permiso que la pantalla de citas, así
    // que si la sección no está disponible tampoco se muestra aquí.
    if (citas.available !== false) {
      var panelAgenda = texto("section", undefined, "panel reporte");
      var cabeceraAgenda = texto("div", undefined, "reporte__cabecera");
      cabeceraAgenda.appendChild(texto("h3", "Detalle de la agenda"));
      cabeceraAgenda.appendChild(enlacesExportacion("agenda", consulta));
      panelAgenda.appendChild(cabeceraAgenda);

      panelAgenda.appendChild(tablaReporte("Por profesional",
        ["Profesional", "Citas", "Atendidas", "En sala", "Canceladas", "No asistieron"],
        (citas.by_professional || []).map(function (item) {
          return [item.name, item.total, item.completed, item.arrived, item.cancelled, item.no_show];
        }),
        "Sin citas por profesional en el período."));

      panelAgenda.appendChild(tablaReporte("Cancelaciones por motivo",
        ["Motivo", "Canceladas"],
        (citas.cancelled_by_reason || []).map(function (item) { return [item.label, item.count]; }),
        "Sin cancelaciones en el período."));

      panelAgenda.appendChild(tablaReporte("Quién canceló",
        ["Usuario", "Canceladas"],
        (citas.cancelled_by_user || []).map(function (item) { return [item.name, item.count]; }),
        "Sin cancelaciones en el período."));

      panelAgenda.appendChild(tablaReporte("Inasistencias por motivo",
        ["Motivo", "No asistieron"],
        (citas.no_show_by_reason || []).map(function (item) { return [item.label, item.count]; }),
        "Sin inasistencias en el período."));

      destino.appendChild(panelAgenda);
    }

    // Pacientes para llamar: se atendieron antes del período y no tienen cita
    // desde entonces. Lleva teléfono, así que exige también el permiso del padrón.
    var panelRecuperacion = texto("section", undefined, "panel reporte");
    var cabeceraRecuperacion = texto("div", undefined, "reporte__cabecera");
    cabeceraRecuperacion.appendChild(texto("h3", "Pacientes para llamar"));
    panelRecuperacion.appendChild(cabeceraRecuperacion);
    if (recuperacion.available === false) {
      panelRecuperacion.appendChild(texto("p",
        "Su cuenta no tiene permiso para ver este reporte.",
        "subtitulo"));
    } else {
      cabeceraRecuperacion.appendChild(enlacesExportacion("recall", consulta));
      panelRecuperacion.appendChild(texto("p",
        "Se atendieron antes del período y no tienen ninguna cita desde entonces. " +
        "El teléfono es el del padrón.",
        "subtitulo"));
      var llamados = (recuperacion.patients || []).map(function (item) {
        return [item.name, item.phone || "sin teléfono", item.last_visit, item.days_since_last_visit];
      });
      panelRecuperacion.appendChild(tablaReporte("Lista de llamadas",
        ["Paciente", "Teléfono", "Última atención", "Días sin volver"],
        llamados,
        "Todos los pacientes atendidos volvieron en el período."));
      if ((recuperacion.total || 0) > llamados.length) {
        panelRecuperacion.appendChild(texto("p",
          "Se listan los " + llamados.length + " pacientes con atención más reciente de " +
          recuperacion.total + ". El CSV trae la misma lista.",
          "subtitulo"));
      }
    }
    destino.appendChild(panelRecuperacion);

    var panelClinica = panelReporte("Historia clínica", clinica, [
      ["Registros", clinica.total],
      ["Atenciones", clinica.encounters],
      ["Correcciones", clinica.corrections],
      ["Firmadas", clinica.signed],
      ["Borradores", clinica.drafts]
    ], "clinical", consulta);
    destino.appendChild(panelClinica);

    var panelAlmacenamiento = panelReporte("Almacenamiento", almacenamiento, [
      ["Base de datos", formatoBytes(almacenamiento.database_bytes)],
      ["Respaldos", almacenamiento.backups],
      ["Tamaño de respaldos", formatoBytes(almacenamiento.backup_bytes)],
      ["Último respaldo", almacenamiento.last_backup_at ? fecha(almacenamiento.last_backup_at) : ""]
    ], "storage", consulta);
    destino.appendChild(panelAlmacenamiento);
  }

  // tablaReporte arma una tabla de detalle con su título. Las celdas numéricas
  // se formatean igual que las métricas; sin filas se explica el vacío en lugar
  // de dejar una tabla sin cuerpo.
  function tablaReporte(titulo, columnas, filas, vacio) {
    var bloque = texto("div", undefined, "reporte__detalle");
    bloque.appendChild(texto("h4", titulo));
    if (filas.length === 0) {
      bloque.appendChild(texto("p", vacio, "subtitulo"));
      return bloque;
    }
    var tabla = texto("table", undefined, "tabla");
    var cabeza = texto("thead");
    var filaCabecera = texto("tr");
    columnas.forEach(function (nombre) { filaCabecera.appendChild(texto("th", nombre)); });
    cabeza.appendChild(filaCabecera);
    tabla.appendChild(cabeza);
    var cuerpo = texto("tbody");
    filas.forEach(function (celdas) {
      var fila = texto("tr");
      celdas.forEach(function (celda) { fila.appendChild(texto("td", valorMetrica(celda))); });
      cuerpo.appendChild(fila);
    });
    tabla.appendChild(cuerpo);
    bloque.appendChild(tabla);
    return bloque;
  }

  function panelReporte(titulo, seccion, metricas, tipo, consulta) {
    var panel = texto("section", undefined, "panel reporte");
    var cabecera = texto("div", undefined, "reporte__cabecera");
    cabecera.appendChild(texto("h3", titulo));
    panel.appendChild(cabecera);

    // Cada sección exige el permiso de la pantalla que la alimenta. Si falta, se
    // avisa y no se ofrece la descarga: exportar ceros sería engañoso.
    if (seccion.available === false) {
      panel.appendChild(texto("p",
        "Su cuenta no tiene permiso para ver este reporte.",
        "subtitulo"));
      return panel;
    }

    cabecera.appendChild(enlacesExportacion(tipo, consulta));

    var lista = texto("dl", undefined, "reporte__metricas");
    metricas.forEach(function (metrica) {
      var bloque = texto("div", undefined, "reporte__metrica");
      bloque.appendChild(texto("dt", metrica[0]));
      bloque.appendChild(texto("dd", valorMetrica(metrica[1])));
      lista.appendChild(bloque);
    });
    panel.appendChild(lista);
    return panel;
  }

  // enlacesExportacion arma la botonera de descarga de un panel: la planilla
  // para quien va a seguir trabajando en Excel y el PDF para archivar o imprimir.
  function enlacesExportacion(tipo, consulta) {
    var grupo = texto("div", undefined, "reporte__exportar");
    var base = "/api/reports/export" + consulta + "&type=" + encodeURIComponent(tipo);
    grupo.appendChild(enlaceDescarga("Exportar CSV", base + "&format=csv"));
    grupo.appendChild(enlaceDescarga("Exportar PDF", base + "&format=pdf"));
    return grupo;
  }

  function enlaceDescarga(etiqueta, url) {
    var enlace = texto("a", etiqueta, "boton boton--secundario");
    enlace.href = url;
    enlace.setAttribute("download", "");
    return enlace;
  }

  // metricaConTasa presenta un conteo con su porcentaje del total. Sin citas no
  // hay tasa que mostrar y queda solo el número.
  function metricaConTasa(valor, tasa, total) {
    var conteo = valorMetrica(valor);
    if (!total) { return conteo; }
    return conteo + " · " + Number(tasa || 0).toLocaleString("es-CO", { maximumFractionDigits: 1 }) + " %";
  }

  function valorMetrica(valor) {
    if (typeof valor === "number") { return valor.toLocaleString("es-CO"); }
    if (valor === undefined || valor === null || valor === "") { return "—"; }
    return String(valor);
  }

  function formatoBytes(bytes) {
    var n = Number(bytes) || 0;
    if (n < 1024) { return n + " B"; }
    if (n < 1024 * 1024) { return (n / 1024).toFixed(1) + " KB"; }
    if (n < 1024 * 1024 * 1024) { return (n / (1024 * 1024)).toFixed(1) + " MB"; }
    return (n / (1024 * 1024 * 1024)).toFixed(1) + " GB";
  }

  iniciar();
})();


