// Package migrations contiene el esquema de la base embebido en el binario.
//
// Las migraciones viajan dentro del ejecutable: el instalador no tiene que
// copiar archivos .sql aparte y el ejecutor las aplica en orden al arrancar.
package migrations

import "embed"

// FS expone los archivos .sql de migración. El patrón cubre solo la raíz del
// directorio, que es donde el ejecutor los espera.
//
//go:embed *.sql
var FS embed.FS
