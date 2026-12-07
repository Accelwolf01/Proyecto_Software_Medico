// Package web contiene el cascarón de interfaz que sirve el propio binario.
//
// Es HTML, CSS y JavaScript simples, sin paso de compilación ni dependencia de
// Node. La pila de interfaz completa todavía no está decidida: el cascarón se
// mantiene mínimo y sin framework para no condicionar esa decisión.
package web

import "embed"

// FS expone los archivos del cascarón para servirlos en la raíz del sitio.
//
//go:embed index.html style.css app.js sw.js
var FS embed.FS
