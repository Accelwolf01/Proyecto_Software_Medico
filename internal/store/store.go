// Package store abre y configura la base de datos SQLite del servidor.
//
// El servidor es el único dueño del archivo .db: los clientes hablan por HTTP y
// nunca abren el archivo por una carpeta compartida. La configuración que se
// aplica al abrir (WAL, sincronización completa y tiempo de espera de bloqueo)
// está pensada para que un corte de energía en el momento equivocado no
// corrompa la base ni pierda un registro ya confirmado.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // driver de SQLite puro en Go (sin CGO)
)

// connectionParams son los parámetros que viajan en el DSN. journal_mode queda
// grabado en la cabecera de la base, pero synchronous y busy_timeout son por
// conexión: al ponerlos en el DSN cada conexión nueva del pool arranca con ellos,
// en lugar de depender de un Exec suelto que una reconexión podría perder.
const connectionParams = "_pragma=busy_timeout(5000)" +
	"&_pragma=journal_mode(WAL)" +
	"&_pragma=synchronous(FULL)" +
	"&_pragma=foreign_keys(1)"

// Open abre (y crea si hace falta) la base de datos en path, aplica la
// configuración de durabilidad y ejecuta una verificación de integridad.
//
// Si la verificación falla, devuelve error en lugar de continuar: escribir sobre
// una base corrupta puede agravar el daño y destruir información que todavía era
// recuperable.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolver la ruta de la base de datos: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		return nil, fmt.Errorf("crear el directorio de la base de datos: %w", err)
	}

	db, err := sql.Open("sqlite", dsn(abs))
	if err != nil {
		return nil, fmt.Errorf("abrir la base de datos: %w", err)
	}

	// SQLite admite un solo escritor. La carga objetivo es baja (4 usuarios) y
	// las escrituras son esporádicas, así que serializar las operaciones en una
	// única conexión elimina de raíz los bloqueos entre escritores.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("conectar con la base de datos: %w", err)
	}
	if err := IntegrityCheck(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// dsn arma el DSN del driver puro en Go. Se usa la forma URI porque es la vía
// soportada para pasar parámetros de conexión.
func dsn(absPath string) string {
	return "file:" + filepath.ToSlash(absPath) + "?" + connectionParams
}

// IntegrityCheck ejecuta PRAGMA integrity_check y exige un único veredicto
// "ok". Cualquier otra salida se considera corrupción.
func IntegrityCheck(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("ejecutar la verificación de integridad: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var results []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return fmt.Errorf("leer el resultado de la verificación de integridad: %w", err)
		}
		results = append(results, line)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("recorrer el resultado de la verificación de integridad: %w", err)
	}
	return evaluateIntegrity(results)
}

// evaluateIntegrity interpreta la salida de PRAGMA integrity_check. SQLite
// devuelve exactamente "ok" cuando la base está sana; cualquier otra cosa (o una
// salida vacía, que no debería ocurrir) es un fallo.
func evaluateIntegrity(results []string) error {
	if len(results) == 1 && strings.EqualFold(strings.TrimSpace(results[0]), "ok") {
		return nil
	}
	if len(results) == 0 {
		return errors.New("la verificación de integridad no devolvió resultados")
	}
	return fmt.Errorf("la base de datos no pasó la verificación de integridad: %s", strings.Join(results, "; "))
}
