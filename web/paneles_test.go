package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestPanelsCloseThroughFooter protege dos cosas que se rompen fácil al tocar la
// interfaz: que ningún panel agregue el botón "Cerrar" suelto y que el pie que lo
// separa del contenido siga existiendo en el CSS.
//
// La comprobación es sobre el texto de los archivos porque el proyecto no tiene
// ejecutor de DOM: el día que lo tenga, esto se reemplaza por una prueba real.
// El caso que motiva la prueba es concreto: "Cerrar" quedaba pegado al botón de
// guardar y parecía parte del formulario.
func TestPanelsCloseThroughFooter(t *testing.T) {
	app, err := os.ReadFile("app.js")
	if err != nil {
		t.Fatalf("leer app.js: %v", err)
	}

	if !strings.Contains(string(app), "function piePanel(") {
		t.Error("falta piePanel: los paneles no tendrían un cierre separado del formulario")
	}
	if veces := strings.Count(string(app), `boton("Cerrar"`); veces != 1 {
		t.Errorf(`el botón "Cerrar" debe crearse solo dentro de piePanel; se encontraron %d usos`, veces)
	}
	if strings.Contains(string(app), `panel.appendChild(boton("Cerrar"`) {
		t.Error(`hay un "Cerrar" agregado suelto a un panel, pegado al último control`)
	}

	css, err := os.ReadFile("style.css")
	if err != nil {
		t.Fatalf("leer style.css: %v", err)
	}
	bloque := regexp.MustCompile(`(?s)\.pie-panel\s*\{(.*?)\}`).FindStringSubmatch(string(css))
	if bloque == nil {
		t.Fatal("falta la regla .pie-panel en style.css")
	}
	if !strings.Contains(bloque[1], "margin-top") {
		t.Error(".pie-panel necesita margen superior para despegarse del formulario")
	}
	if !strings.Contains(bloque[1], "border-top") {
		t.Error(".pie-panel necesita la línea que lo separa del contenido")
	}
}
