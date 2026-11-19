package main

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"strings"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/backup"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// migrarConRespaldo aplica las migraciones pendientes con el respaldo previo
// obligatorio que promete la actualización del sistema (T9.7).
//
// El orden importa: primero se averigua si hay algo que migrar, después se
// respalda y verifica, y solo entonces se toca el esquema. Si el respaldo no se
// puede crear o no pasa la verificación, no se migra: una actualización sin
// copia de vuelta no es una actualización, es una apuesta.
//
// La vuelta atrás de la migración en sí no depende del respaldo: migrate.Run
// aplica todas las pendientes en una sola transacción y un error deja la base
// exactamente como estaba. El respaldo cubre lo que la transacción no cubre,
// que es el caso en que la migración termina bien y el resultado no sirve.
func migrarConRespaldo(ctx context.Context, db *sql.DB, dataDir, dbPath string) error {
	return migrarConRespaldoFS(ctx, db, dataDir, dbPath, migrations.FS)
}

// migrarConRespaldoFS es la misma operación con el sistema de archivos de
// migraciones inyectado, para poder probarla sin tocar las migraciones reales.
func migrarConRespaldoFS(ctx context.Context, db *sql.DB, dataDir, dbPath string, fsys fs.FS) error {
	pending, err := migrate.Pending(ctx, db, fsys)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}

	log.Printf("actualización del esquema: %d migración(es) pendiente(s): %s",
		len(pending), formatVersions(pending))

	backupsDir := filepath.Join(dataDir, "backups")
	cfg := backup.DefaultConfig(dbPath, dataDir, backupsDir, backup.SystemActorID)
	info, err := backup.Create(ctx, cfg)
	if err != nil {
		return fmt.Errorf("no se migra sin respaldo previo: %w", err)
	}

	zipPath := filepath.Join(backupsDir, fmt.Sprintf("backup_%s.zip", info.ID))
	if _, err := backup.Verify(zipPath); err != nil {
		return fmt.Errorf("el respaldo previo no pasó la verificación y no se migra: %w", err)
	}
	log.Printf("respaldo previo verificado: %s (%d bytes)", zipPath, info.TotalSize)

	if err := migrate.Run(ctx, db, fsys); err != nil {
		return fmt.Errorf("%w (la base quedó como estaba; para volver atrás, restaure el respaldo %q con la versión anterior del binario: consultorios.exe restore -backup %q -data %q -force)",
			err, zipPath, zipPath, dataDir)
	}

	log.Printf("esquema actualizado: versión %d", pending[len(pending)-1])
	return nil
}

// formatVersions arma la lista de versiones para el registro de arranque.
func formatVersions(versions []int64) string {
	textos := make([]string, 0, len(versions))
	for _, v := range versions {
		textos = append(textos, fmt.Sprintf("%04d", v))
	}
	return strings.Join(textos, ", ")
}
