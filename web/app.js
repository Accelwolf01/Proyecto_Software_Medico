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

  // --- Acceso a la API ---------------------------------------------------

  function pedir(metodo, ruta, cuerpo) {
    var opciones = { method: metodo, headers: { Accept: "application/json" }, credentials: "same-origin" };
    if (cuerpo !== undefined) {
      opciones.headers["Content-Type"] = "application/json";
      opciones.body = JSON.stringify(cuerpo);
    }
    return fetch(ruta, opciones).then(function (respuesta) {
      if (respuesta.status === 204) {
        return { ok: respuesta.ok, estado: respuesta.status, datos: {} };
      }
      return respuesta.json().then(
        function (datos) { return { ok: respuesta.ok, estado: respuesta.status, datos: datos }; },
        function () { return { ok: respuesta.ok, estado: respuesta.status, datos: {} }; }
      );
    });
  }

  // --- Utilidades de pantalla -------------------------------------------

  function mostrar(idVista) {
    ["vista-carga", "vista-arranque", "vista-login", "vista-bloqueo", "vista-app"].forEach(function (id) {
      $(id).classList.toggle("oculto", id !== idVista);
    });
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

  // --- Estado en memoria -------------------------------------------------

  var sesion = { usuario: null, permisos: [], navegacion: [] };

  function puede(clave) {
    return sesion.permisos.indexOf(clave) !== -1;
  }

  // --- Arranque ----------------------------------------------------------

  function iniciar() {
    pedir("GET", "/api/setup/status").then(function (r) {
      if (r.datos.setup_required) {
        mostrar("vista-arranque");
        return;
      }
      pedir("GET", "/api/me").then(function (me) {
        if (!me.ok) { mostrar("vista-login"); return; }
        entrar(me.datos);
        if (me.datos.locked) { mostrarBloqueo(); }
      });
    });
  }

  // --- Formularios de acceso --------------------------------------------

  $("form-arranque").addEventListener("submit", function (evento) {
    evento.preventDefault();
    aviso("form-arranque", "");
    pedir("POST", "/api/setup", leer(this)).then(function (r) {
      if (r.ok) { entrar(r.datos); } else { aviso("form-arranque", r.datos.error || "No se pudo completar la configuración."); }
    });
  });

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

  function entrar(datos) {
    sesion.usuario = datos.user || null;
    sesion.permisos = datos.permissions || [];
    sesion.navegacion = datos.navigation || [];
    $("usuario-nombre").textContent = sesion.usuario ? sesion.usuario.full_name : "";
    mostrar("vista-app");
    pintarPestanas();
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
    if (clave === "audit") { pintarAuditoria(); return; }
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
    panel.appendChild(texto("p", "Este módulo llega en la fase 3. El permiso y la navegación ya existen para que la interfaz no cambie de forma cuando el módulo se conecte.", "subtitulo"));
    cont.appendChild(panel);
  }

  // --- Sección de usuarios ----------------------------------------------

  function pintarUsuarios() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Usuarios", "seccion-titulo"));

    Promise.all([pedir("GET", "/api/users"), pedir("GET", "/api/roles"), pedir("GET", "/api/permissions")])
      .then(function (resultados) {
        var usuarios = resultados[0].datos.users || [];
        var roles = resultados[1].ok ? (resultados[1].datos.roles || []) : [];
        var permisos = resultados[2].datos.permissions || [];

        if (puede("users.create")) { cont.appendChild(formAltaUsuario(roles)); }
        cont.appendChild(tablaUsuarios(usuarios, roles, permisos));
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

  function tablaUsuarios(usuarios, roles, permisos) {
    var tabla = texto("table", undefined, "tabla");
    var cabeza = texto("thead");
    var filaCabecera = texto("tr");
    ["Usuario", "Nombre", "Rol", "Estado", "Acciones"].forEach(function (titulo) {
      filaCabecera.appendChild(texto("th", titulo));
    });
    cabeza.appendChild(filaCabecera);
    tabla.appendChild(cabeza);

    var cuerpo = texto("tbody");
    usuarios.forEach(function (usuario) {
      cuerpo.appendChild(filaUsuario(usuario, roles, permisos));
    });
    tabla.appendChild(cuerpo);
    return tabla;
  }

  function filaUsuario(usuario, roles, permisos) {
    var fila = texto("tr");
    fila.appendChild(texto("td", usuario.username));
    fila.appendChild(texto("td", usuario.full_name));
    fila.appendChild(texto("td", nombreRol(usuario, roles)));
    fila.appendChild(texto("td", usuario.disabled ? "Deshabilitado" : "Activo"));

    var acciones = texto("td", undefined, "acciones");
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

      panel.appendChild(boton("Cerrar", "boton boton--secundario", function () { panel.remove(); }));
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
      panel.appendChild(boton("Cerrar", "boton boton--secundario", function () { panel.remove(); }));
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
    var cuerpo = texto("div");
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
    panel.appendChild(boton("Cerrar", "boton boton--secundario", function () { panel.remove(); }));
    cont.appendChild(panel);
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
  });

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

  iniciar();
})();
