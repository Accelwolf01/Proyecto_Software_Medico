// Package version expone la versión visible del producto.
package version

// Version identifica la versión del binario en los registros de arranque y en
// el endpoint de salud. Se puede sobrescribir en tiempo de compilación con:
//
//	go build -ldflags "-X github.com/Accelwolf01/Proyecto_Software_Medico/internal/version.Version=1.0.0"
var Version = "dev"
