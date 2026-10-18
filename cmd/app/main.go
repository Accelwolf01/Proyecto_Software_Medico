// Command app es el punto de entrada del servidor del sistema de consultorios.
//
// Un mismo binario cumple las funciones de servidor y, más adelante, de cliente
// según el modo elegido en el primer arranque (T7.1). Durante el desarrollo el
// servidor escucha en localhost: es el mismo camino de código que usará la red
// local, por lo que la fase de red solo cambiará dónde vive el servidor.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/version"
)

func main() {
	dataDir := flag.String("data", defaultDataDir(), "directorio donde el servidor guarda la base de datos")
	flag.Parse()

	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatalf("no se pudo resolver el directorio de datos: %v", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		log.Fatalf("no se pudo crear el directorio de datos %q: %v", abs, err)
	}

	log.Printf("sistema de consultorios %s", version.Version)
	log.Printf("directorio de datos: %s", abs)
}

// defaultDataDir resuelve el directorio de datos por defecto. Antes de aceptar
// el valor junto al ejecutable se respeta la variable de entorno
// CONSULTORIOS_DATA, que es útil para pruebas y para instalaciones portables.
func defaultDataDir() string {
	if dir := os.Getenv("CONSULTORIOS_DATA"); dir != "" {
		return dir
	}
	exe, err := os.Executable()
	if err != nil {
		return "data"
	}
	return filepath.Join(filepath.Dir(exe), "data")
}
