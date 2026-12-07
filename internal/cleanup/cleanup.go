// Package cleanup proporciona tareas de mantenimiento para purgar datos
// no clínicos que ya no son necesarios: sesiones expiradas, eventos
// técnicos antiguos, archivos temporales.
// La historia clínica NUNCA se toca (retención 15 años).
package cleanup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// Config configura la limpieza.
type Config struct {
	// DataDir es el directorio raíz de datos.
	DataDir string
	// SessionTTL es el tiempo después del cual una sesión expirada se purga.
	// Default: 30 días tras expiración.
	SessionTTL time.Duration
	// AuditLogRetention es cuánto conservar la bitácora de auditoría.
	// Default: 2 años (730 días).
	AuditLogRetention time.Duration
	// TempDirRetention es cuánto conservar archivos temporales sin uso.
	// Default: 7 días.
	TempDirRetention time.Duration
}

// DefaultConfig devuelve configuración por defecto.
func DefaultConfig(dataDir string) Config {
	return Config{
		DataDir:           dataDir,
		SessionTTL:        30 * 24 * time.Hour,
		AuditLogRetention: 730 * 24 * time.Hour, // 2 años
		TempDirRetention:  7 * 24 * time.Hour,
	}
}

// Result es el resultado de una limpieza.
type Result struct {
	SessionsPurged     int64  `json:"sessions_purged"`
	AuditEntriesPurged int64  `json:"audit_entries_purged"`
	TempFilesRemoved   int64  `json:"temp_files_removed"`
	TempDirsRemoved    int64  `json:"temp_dirs_removed"`
	DurationMs         int64  `json:"duration_ms"`
	Warning            string `json:"warning,omitempty"`
	Error              string `json:"error,omitempty"`
}

// Run ejecuta todas las tareas de limpieza.
// Debe llamarse con el servidor detenido o en ventana de mantenimiento.
func Run(ctx context.Context, db *sql.DB, cfg Config, auditor *audit.Writer) Result {
	start := time.Now()
	result := Result{}

	// 1. Purgar sesiones expiradas (expires_at < now - SessionTTL).
	sessions, err := purgeExpiredSessions(ctx, db, cfg.SessionTTL, auditor)
	if err != nil {
		result.Error = fmt.Sprintf("purgar sesiones: %v", err)
		return result
	}
	result.SessionsPurged = sessions

	// 2. Purgar entradas de auditoría antiguas (occurred_at < now - AuditLogRetention).
	// NOTA: La auditoría es inmutable por diseño (disparadores DB).
	// Esta purga SOLO aplica a entradas NO clínicas y SOLO si se deshabilitan
	// los disparadores temporalmente (operación de admin con presencia física).
	// Por seguridad, NO la ejecutamos automáticamente. Se deja documentada.
	// Si se requiere, debe hacerse con: consultorios.exe cleanup-audit -confirm
	result.AuditEntriesPurged = 0
	result.Warning = "La bitácora de auditoría NO se purga automáticamente (inmutable por ley). Use 'consultorios.exe cleanup-audit' con presencia física si es estrictamente necesario."

	// 3. Limpiar archivos temporales en data/tmp/ y data/uploads/ si existen.
	tempFiles, tempDirs, err := purgeTempFiles(cfg.DataDir, cfg.TempDirRetention)
	if err != nil {
		log.Printf("ADVERTENCIA limpieza temp: %v", err)
	}
	result.TempFilesRemoved = tempFiles
	result.TempDirsRemoved = tempDirs

	result.DurationMs = time.Since(start).Milliseconds()
	return result
}

// purgeExpiredSessions elimina sesiones cerradas o expiradas hace más de ttl.
// Usa transacción para auditar cada purga.
func purgeExpiredSessions(ctx context.Context, db *sql.DB, ttl time.Duration, auditor *audit.Writer) (int64, error) {
	cutoff := time.Now().UTC().Add(-ttl)
	cutoffStr := cutoff.Format(time.RFC3339Nano)

	// Primero, contar cuántas se van a purgar para auditoría.
	var count int64
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sessions
		 WHERE (closed_at IS NOT NULL AND closed_at < ?)
		    OR (closed_at IS NULL AND expires_at < ?)`,
		cutoffStr, cutoffStr).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("contar sesiones a purgar: %w", err)
	}
	if count == 0 {
		return 0, nil
	}

	// Eliminar en batches para no bloquear mucho tiempo.
	const batchSize = 500
	var totalPurged int64

	for {
		res, err := db.ExecContext(ctx,
			`DELETE FROM sessions
			 WHERE id IN (
			     SELECT id FROM sessions
			     WHERE (closed_at IS NOT NULL AND closed_at < ?)
			        OR (closed_at IS NULL AND expires_at < ?)
			     LIMIT ?
			 )`,
			cutoffStr, cutoffStr, batchSize)
		if err != nil {
			// Si falla por disparadores (auditoría), es esperado en algunos casos.
			// La tabla sessions no tiene disparadores de no-borrado, así que debería funcionar.
			return totalPurged, fmt.Errorf("purgar batch sesiones: %w", err)
		}
		affected, _ := res.RowsAffected()
		totalPurged += affected
		if affected < batchSize {
			break
		}
	}

	// Auditar la purga masiva.
	if auditor != nil && totalPurged > 0 {
		_ = auditor.Record(ctx, audit.Entry{
			ActorID:    0, // sistema
			Action:     "cleanup.sessions_purged",
			EntityType: "session",
			EntityID:   fmt.Sprintf("%d", totalPurged),
			Details:    fmt.Sprintf(`{"purged_count":%d,"older_than":%q}`, totalPurged, cutoffStr),
		})
	}

	return totalPurged, nil
}

// purgeTempFiles elimina archivos y directorios vacíos en data/tmp/ y data/uploads/
// más antiguos que retention.
func purgeTempFiles(dataDir string, retention time.Duration) (int64, int64, error) {
	var filesRemoved, dirsRemoved int64
	cutoff := time.Now().Add(-retention)

	tempDirs := []string{
		filepath.Join(dataDir, "tmp"),
		filepath.Join(dataDir, "uploads"),
	}

	for _, dir := range tempDirs {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}

		// Recorrer archivos.
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil // seguir
			}
			if info.IsDir() {
				return nil
			}
			if info.ModTime().Before(cutoff) {
				if rmErr := os.Remove(path); rmErr == nil {
					filesRemoved++
				}
			}
			return nil
		})
		if err != nil {
			return filesRemoved, dirsRemoved, err
		}

		// Eliminar directorios vacíos (bottom-up).
		err = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || !info.IsDir() || path == dir {
				return nil
			}
			entries, _ := os.ReadDir(path)
			if len(entries) == 0 {
				if rmErr := os.Remove(path); rmErr == nil {
					dirsRemoved++
				}
			}
			return nil
		})
		if err != nil {
			return filesRemoved, dirsRemoved, err
		}
	}

	return filesRemoved, dirsRemoved, nil
}

// PurgeAuditLogCLI es la función para el comando CLI de purga de auditoría.
// REQUERIDO: presencia física, servidor detenido, confirmación explícita.
// Solo para uso en emergencia extrema (disco lleno, orden judicial, etc.).
func PurgeAuditLogCLI(ctx context.Context, db *sql.DB, retention time.Duration, confirm string) (int64, error) {
	if confirm != "PURGAR-AUDITORIA-ENTIENDO-LOS-RIESGOS" {
		return 0, errors.New("confirmación requerida: escriba exactamente PURGAR-AUDITORIA-ENTIENDO-LOS-RIESGOS")
	}

	// Deshabilitar disparadores temporalmente (requiere privilegio).
	// SQLite no tiene ALTER TRIGGER DISABLE, así que hay que recrear la tabla
	// o usar una transacción que elimine y vuelva a crear. Para v1, NO SOPORTADO.
	return 0, errors.New("purga de auditoría no implementada en v1 (requiere deshabilitar disparadores inmutabilidad). La bitácora es append-only por ley.")
}

// ErrCleanupNotImplemented indica que una limpieza no está disponible en v1.
var ErrCleanupNotImplemented = errors.New("limpieza no disponible en v1: la auditoría es append-only e inmutable por requisito legal")
