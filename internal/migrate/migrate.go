// Package migrate aplica las migraciones de esquema embebidas en el binario.
//
// El ejecutor es idempotente: volver a arrancar no repite trabajo. También
// registra la huella (checksum) de cada migración aplicada, de modo que una
// migración ya aplicada no pueda cambiar de contenido, y se niega a aplicar una
// migración que dejaría un hueco por debajo de una versión ya aplicada, porque
// eso produciría bases distintas según el orden en que aparecieron los archivos.
package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// filePattern reconoce los nombres de migración: una versión numérica, un guion
// bajo y un nombre descriptivo, con extensión .sql. El ejemplo canónico es
// "0001_base_schema.sql".
var filePattern = regexp.MustCompile(`^(\d+)_(.+)\.sql$`)

// createTableSQL crea el registro de migraciones aplicadas. Es la única tabla
// que el ejecutor mantiene por su cuenta.
const createTableSQL = `CREATE TABLE IF NOT EXISTS schema_migrations (
	version    INTEGER PRIMARY KEY,
	name       TEXT    NOT NULL,
	checksum   TEXT    NOT NULL,
	applied_at TEXT    NOT NULL
);`

type migration struct {
	version  int64
	name     string
	content  string
	checksum string
}

// Run aplica, en orden ascendente, todas las migraciones pendientes de fsys.
// Devuelve error sin aplicar nada cuando encuentra una inconsistencia.
func Run(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	if err := ensureRegistry(ctx, db); err != nil {
		return err
	}

	available, err := loadMigrations(fsys)
	if err != nil {
		return err
	}

	applied, err := loadApplied(ctx, db)
	if err != nil {
		return err
	}

	// Una migración ya aplicada cuyo archivo desapareció impide auditar de
	// dónde salió el esquema actual.
	for version := range applied {
		if !containsVersion(available, version) {
			return fmt.Errorf("falta el archivo de la migración %d, que ya está aplicada", version)
		}
	}

	maxApplied := int64(0)
	for version := range applied {
		if version > maxApplied {
			maxApplied = version
		}
	}

	for _, m := range available {
		if checksum, ok := applied[m.version]; ok {
			if checksum != m.checksum {
				return fmt.Errorf("la migración %d (%s) cambió después de aplicarse", m.version, m.name)
			}
			continue
		}
		if m.version < maxApplied {
			return fmt.Errorf("migración %d (%s) fuera de orden: ya hay una versión %d aplicada", m.version, m.name, maxApplied)
		}
		if err := apply(ctx, db, m); err != nil {
			return err
		}
	}
	return nil
}

// ensureRegistry crea la tabla de control si todavía no existe.
func ensureRegistry(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, createTableSQL); err != nil {
		return fmt.Errorf("crear el registro de migraciones: %w", err)
	}
	return nil
}

// loadMigrations lee, valida y ordena las migraciones del sistema de archivos.
func loadMigrations(fsys fs.FS) ([]migration, error) {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return nil, fmt.Errorf("listar las migraciones: %w", err)
	}

	seen := make(map[int64]string, len(names))
	migrations := make([]migration, 0, len(names))
	for _, name := range names {
		m, err := parseMigration(fsys, name)
		if err != nil {
			return nil, err
		}
		if previous, ok := seen[m.version]; ok {
			return nil, fmt.Errorf("dos migraciones comparten la versión %d: %s y %s", m.version, previous, name)
		}
		seen[m.version] = name
		migrations = append(migrations, m)
	}

	sort.Slice(migrations, func(i, j int) bool { return migrations[i].version < migrations[j].version })
	return migrations, nil
}

// parseMigration convierte un archivo de migración en su representación interna.
func parseMigration(fsys fs.FS, name string) (migration, error) {
	matches := filePattern.FindStringSubmatch(name)
	if matches == nil {
		return migration{}, fmt.Errorf("nombre de migración inválido %q: se espera NNNN_nombre.sql", name)
	}
	version, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil {
		return migration{}, fmt.Errorf("versión inválida en la migración %q: %w", name, err)
	}
	content, err := fs.ReadFile(fsys, name)
	if err != nil {
		return migration{}, fmt.Errorf("leer la migración %q: %w", name, err)
	}
	sum := sha256.Sum256(content)
	return migration{
		version:  version,
		name:     matches[2],
		content:  string(content),
		checksum: hex.EncodeToString(sum[:]),
	}, nil
}

// loadApplied devuelve el mapa versión -> checksum de lo ya aplicado.
func loadApplied(ctx context.Context, db *sql.DB) (map[int64]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT version, checksum FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("leer las migraciones aplicadas: %w", err)
	}
	defer func() { _ = rows.Close() }()

	applied := map[int64]string{}
	for rows.Next() {
		var version int64
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			return nil, fmt.Errorf("leer una migración aplicada: %w", err)
		}
		applied[version] = checksum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("recorrer las migraciones aplicadas: %w", err)
	}
	return applied, nil
}

// apply ejecuta el contenido de una migración y registra su versión de forma
// atómica: si algo falla, no queda ni el cambio de esquema ni la anotación.
func apply(ctx context.Context, db *sql.DB, m migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de la migración %d: %w", m.version, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, m.content); err != nil {
		return fmt.Errorf("aplicar la migración %d (%s): %w", m.version, m.name, err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)",
		m.version, m.name, m.checksum, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		return fmt.Errorf("registrar la migración %d: %w", m.version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("confirmar la migración %d: %w", m.version, err)
	}
	return nil
}

func containsVersion(migrations []migration, version int64) bool {
	for _, m := range migrations {
		if m.version == version {
			return true
		}
	}
	return false
}
