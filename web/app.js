// Interfaz del sistema de consultorios. Sin dependencias ni paso de compilación:
// es JavaScript de navegador que habla con la API del servidor.
//
// La interfaz oculta lo que el usuario no puede usar, pero la decisión real
// siempre la toma el servidor: esconder un botón no es un control de seguridad.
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
    ["vista-carga", "vista-arranque", "vista-login", "vista-app"].forEach(function (id) {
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

  function texto(etiqueta, contenido, clase) {
    var el = document.createElement(etiqueta);
    if (contenido !== undefined) { el.textContent = contenido; }
    if (clase) { el.className = clase; }
    return el;
  }

  // Lee un formulario y devuelve un objeto con sus campos de texto.
  function leer(formulario) {
    var salida = {};
    Array.prototype.forEach.call(formulario.elements, function (campo) {
      if (!campo.name) { return; }
      if (campo.type === "checkbox") { salida[campo.name] = campo.checked; }
      else { salida[campo.name] = campo.value; }
    });
    return salida;
  }

  // --- Estado en memoria -------------------------------------------------

  var sesion = { usuario: null, permisos: [] };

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
        if (me.ok) { entrar(me.datos); } else { mostrar("vista-login"); }
      });
    });
  }

  // --- Formularios de acceso --------------------------------------------

  $("form-arranque").addEventListener("submit", function (evento) {
    evento.preventDefault();
    aviso("form-arranque", "");
    var datos = leer(this);
    pedir("POST", "/api/setup", datos).then(function (r) {
      if (r.ok) { entrar(r.datos); } else { aviso("form-arranque", r.datos.error || "No se pudo completar la configuración."); }
    });
  });

  $("form-login").addEventListener("submit", function (evento) {
    evento.preventDefault();
    aviso("form-login", "");
    var datos = leer(this);
    pedir("POST", "/api/login", datos).then(function (r) {
      if (r.ok) { entrar(r.datos); } else { aviso("form-login", r.datos.error || "No se pudo iniciar sesión."); }
    });
  });

  $("boton-salir").addEventListener("click", function () {
    pedir("POST", "/api/logout").then(function () {
      sesion = { usuario: null, permisos: [] };
      mostrar("vista-login");
      limpiarNodo($("pestanas"));
      limpiarNodo($("contenido"));
    });
  });

  // --- Aplicación autenticada -------------------------------------------

  function entrar(datos) {
    sesion.usuario = datos.user || null;
    sesion.permisos = datos.permissions || [];
    $("usuario-nombre").textContent = sesion.usuario ? sesion.usuario.full_name : "";
    mostrar("vista-app");
    pintarPestanas();
    if (puede("users.read")) { abrirSeccion("usuarios"); }
  }

  function pintarPestanas() {
    var nav = $("pestanas");
    limpiarNodo(nav);
    if (puede("users.read")) {
      var boton = texto("button", "Usuarios", "pestana");
      boton.type = "button";
      boton.dataset.seccion = "usuarios";
      boton.addEventListener("click", function () { abrirSeccion("usuarios"); });
      nav.appendChild(boton);
    }
  }

  function abrirSeccion(seccion) {
    Array.prototype.forEach.call($("pestanas").children, function (boton) {
      boton.classList.toggle("activa", boton.dataset.seccion === seccion);
    });
    if (seccion === "usuarios") { pintarUsuarios(); }
  }

  // --- Sección de usuarios ----------------------------------------------

  function pintarUsuarios() {
    var cont = $("contenido");
    limpiarNodo(cont);
    cont.appendChild(texto("h2", "Usuarios", "seccion-titulo"));

    if (puede("users.create")) { cont.appendChild(formAltaUsuario()); }

    Promise.all([pedir("GET", "/api/users"), pedir("GET", "/api/roles"), pedir("GET", "/api/permissions")])
      .then(function (resultados) {
        var usuarios = resultados[0].datos.users || [];
        var roles = resultados[1].datos.roles || [];
        var permisos = resultados[2].datos.permissions || [];
        cont.appendChild(tablaUsuarios(usuarios, roles, permisos));
      });
  }

  function formAltaUsuario() {
    var form = texto("form", undefined, "formulario formulario--en-linea");
    form.innerHTML =
      '<label>Nombre completo <input name="full_name" required></label>' +
      '<label>Usuario <input name="username" autocomplete="off" required></label>' +
      '<label>Contraseña <input name="password" type="password" minlength="8" autocomplete="new-password" required></label>' +
      '<label>Rol <input name="role_id" type="number" min="0" value="0"></label>' +
      '<label class="casilla"><input name="is_superadmin" type="checkbox"> Superadministrador</label>' +
      '<button type="submit">Agregar usuario</button>' +
      '<p class="aviso aviso--error" data-error="form-alta" role="alert"></p>';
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
      var alternar = texto("button", usuario.disabled ? "Habilitar" : "Deshabilitar", "boton boton--secundario");
      alternar.type = "button";
      alternar.addEventListener("click", function () {
        var ruta = "/api/users/" + usuario.id + (usuario.disabled ? "/enable" : "/disable");
        pedir("POST", ruta).then(function () { pintarUsuarios(); });
      });
      acciones.appendChild(alternar);
    }
    if (puede("permissions.manage") && !usuario.is_superadmin) {
      var boton = texto("button", "Permisos", "boton boton--secundario");
      boton.type = "button";
      boton.addEventListener("click", function () { panelPermisos(usuario, permisos); });
      acciones.appendChild(boton);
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

  // --- Excepciones individuales de permiso -------------------------------

  function panelPermisos(usuario, permisos) {
    var cont = $("contenido");
    var panel = texto("section", undefined, "panel");
    panel.appendChild(texto("h3", "Permisos de " + usuario.full_name));

    pedir("GET", "/api/users/" + usuario.id + "/overrides").then(function (r) {
      var actuales = r.datos.overrides || [];
      if (actuales.length === 0) {
        panel.appendChild(texto("p", "Sin excepciones: rigen los permisos del rol.", "subtitulo"));
      } else {
        var lista = texto("ul", undefined, "lista-permisos");
        actuales.forEach(function (excepcion) {
          var item = texto("li");
          item.appendChild(texto("span", excepcion.permission + " · " + excepcion.effect));
          if (puede("permissions.manage")) {
            var quitar = texto("button", "Quitar", "boton boton--secundario");
            quitar.type = "button";
            quitar.addEventListener("click", function () {
              pedir("DELETE", "/api/users/" + usuario.id + "/overrides/" + encodeURIComponent(excepcion.permission))
                .then(function () { panelPermisos(usuario, permisos); });
            });
            item.appendChild(quitar);
          }
          lista.appendChild(item);
        });
        panel.appendChild(lista);
      }
    });

    if (puede("permissions.manage")) {
      var form = texto("form", undefined, "formulario formulario--en-linea");
      var opciones = permisos.map(function (p) {
        return '<option value="' + p.key + '">' + p.key + " · " + p.description + "</option>";
      }).join("");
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

    var cerrar = texto("button", "Cerrar", "boton boton--secundario");
    cerrar.type = "button";
    cerrar.addEventListener("click", function () { panel.remove(); });
    panel.appendChild(cerrar);
    cont.appendChild(panel);
    panel.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }

  iniciar();
})();
