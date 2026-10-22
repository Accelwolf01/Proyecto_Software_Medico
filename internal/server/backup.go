package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/backup"
)

// BackupService expone la funcionalidad de respaldo y restauración.
type BackupService struct {
	// DataDir es el directorio raíz de datos del servidor (contiene consultorios.db, attachments/, documents/)
	DataDir string
	// BackupsDir es dónde se guardan los archivos de respaldo generados.
	BackupsDir string
	// ExternalCopyConfig configuración para copia automática a destino externo.
	ExternalCopyConfig *backup.ExternalCopyConfig
}

// NewBackupService crea el servicio de respaldo.
func NewBackupService(dataDir, backupsDir string) *BackupService {
	return &BackupService{
		DataDir:    dataDir,
		BackupsDir: backupsDir,
	}
}

// SetExternalCopyConfig actualiza la configuración de copia externa.
func (s *BackupService) SetExternalCopyConfig(cfg *backup.ExternalCopyConfig) {
	s.ExternalCopyConfig = cfg
}

// handleCreateBackup genera un respaldo completo bajo demanda.
// Requiere permiso backup.run.
func (s *server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)

	// El servicio de backup necesita el directorio de datos y el de respaldos.
	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	dbPath := filepath.Join(backupSvc.DataDir, "consultorios.db")

	cfg := backup.DefaultConfig(dbPath, backupSvc.DataDir, backupSvc.BackupsDir, rc.user.ID)
	cfg.IncludeAttachments = true
	cfg.IncludeDocuments = true

	info, err := backup.Create(r.Context(), cfg)
	if err != nil {
		s.auditEvent(r, rc.user.ID, "backup.create_failed", "backup", "", fmt.Sprintf(`{"error":%q}`, err.Error()))
		writeError(w, http.StatusInternalServerError, "no se pudo crear el respaldo: "+err.Error())
		return
	}

	// Auditar la creación del respaldo.
	s.auditEvent(r, rc.user.ID, "backup.created", "backup", info.ID,
		fmt.Sprintf(`{"id":%q,"size":%d,"attachments":%d,"documents":%d,"db_sha256":%q}`,
			info.ID, info.TotalSize, info.AttachmentsCount, info.DocumentsCount, info.DBSHA256))

	// Copia automática a destino externo (si configurado).
	externalResult := backup.ExternalCopyResult{Copied: false}
	if backupSvc.ExternalCopyConfig != nil && backupSvc.ExternalCopyConfig.Enabled {
		zipPath := filepath.Join(backupSvc.BackupsDir, "backup_"+info.ID+".zip")
		manifestPath := manifestPathFor(backupSvc.BackupsDir, info.ID)
		externalResult = backup.CopyToExternal(zipPath, manifestPath, backupSvc.ExternalCopyConfig)
		if externalResult.Error != "" {
			s.auditEvent(r, rc.user.ID, "backup.external_copy_failed", "backup", info.ID,
				fmt.Sprintf(`{"error":%q}`, externalResult.Error))
		} else if externalResult.Copied {
			s.auditEvent(r, rc.user.ID, "backup.external_copied", "backup", info.ID,
				fmt.Sprintf(`{"dest":%q,"size":%d,"duration_ms":%d}`, externalResult.DestPath, externalResult.SizeBytes, externalResult.DurationMs))
		}
		// Guardar resultado en system_config para el endpoint de status.
		resultJSON, _ := json.Marshal(externalResult)
		_, _ = s.db.ExecContext(r.Context(),
			`INSERT INTO system_config (key, value) VALUES ('backup_last_external_copy', ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			string(resultJSON))
	}

	// Preparar respuesta.
	resp := map[string]any{
		"id":                 info.ID,
		"created_at":         info.CreatedAt,
		"created_by":         info.CreatedBy,
		"db_size":            info.DBSize,
		"attachments_count":  info.AttachmentsCount,
		"documents_count":    info.DocumentsCount,
		"total_size":         info.TotalSize,
		"db_sha256":          info.DBSHA256,
		"zip_sha256":         info.ZipSHA256,
		"manifest_sha256":    info.ManifestSHA256,
		"warning_no_encrypt": "IMPORTANTE: Este respaldo NO está cifrado. Contiene historias clínicas legibles. Su protección depende de la custodia física del medio donde lo guarde.",
	}
	if externalResult.Copied {
		resp["external_copy"] = externalResult
	}
	writeJSON(w, http.StatusCreated, resp)
}

// handleListBackups lista los respaldos disponibles en el directorio de respaldos.
func (s *server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	entries, err := os.ReadDir(backupSvc.BackupsDir)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusOK, map[string]any{"backups": []any{}})
			return
		}
		writeError(w, http.StatusInternalServerError, "no se pudo leer el directorio de respaldos")
		return
	}

	type BackupSummary struct {
		ID               string    `json:"id"`
		Filename         string    `json:"filename"`
		Size             int64     `json:"size"`
		CreatedAt        time.Time `json:"created_at"`
		HasManifest      bool      `json:"has_manifest"`
		WarningNoEncrypt string    `json:"warning_no_encrypt"`
	}

	var backups []BackupSummary
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		// Solo archivos .zip que siguen el patrón backup_<id>.zip
		if len(name) > 11 && name[:7] == "backup_" && name[len(name)-4:] == ".zip" {
			info, _ := entry.Info()
			backupID := name[7 : len(name)-4] // quitar "backup_" y ".zip"
			manifestPath := manifestPathFor(backupSvc.BackupsDir, backupID)
			hasManifest := false
			if _, err := os.Stat(manifestPath); err == nil {
				hasManifest = true
			}
			backups = append(backups, BackupSummary{
				ID:               backupID,
				Filename:         name,
				Size:             info.Size(),
				CreatedAt:        info.ModTime(),
				HasManifest:      hasManifest,
				WarningNoEncrypt: "IMPORTANTE: Los respaldos NO están cifrados. Contienen historias clínicas legibles. Protégalos con custodia física.",
			})
		}
	}

	// Ordenar por fecha descendente (más reciente primero)
	for i := 0; i < len(backups)-1; i++ {
		for j := i + 1; j < len(backups); j++ {
			if backups[i].CreatedAt.Before(backups[j].CreatedAt) {
				backups[i], backups[j] = backups[j], backups[i]
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"backups": backups})
}

// manifestPathFor arma la ruta del manifiesto tal como lo escribe backup.Create:
// backup_<id>_manifest.json, junto a backup_<id>.zip. La lista, la verificación,
// la restauración y la copia externa tienen que usar esta misma función: cuando
// cada una armaba el nombre a mano, tres de las cuatro miraban un archivo que no
// existía.
func manifestPathFor(backupsDir, id string) string {
	return filepath.Join(backupsDir, "backup_"+id+"_manifest.json")
}

// restoreRequest es el cuerpo de la petición de restauración.
type restoreRequest struct {
	BackupID string `json:"backup_id"`
	// Confirmación explícita del usuario (requerida por seguridad).
	Confirm string `json:"confirm"`
}

// handleRestore inicia la restauración desde un respaldo.
// ADVERTENCIA: La restauración requiere que el servidor esté detenido (base de datos cerrada).
// En la v1, esta operación devuelve instrucciones para hacerlo manualmente.
func (s *server) handleRestore(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)

	var in restoreRequest
	if !decodeJSON(w, r, &in) {
		return
	}

	if in.BackupID == "" {
		writeError(w, http.StatusBadRequest, "falta el ID del respaldo")
		return
	}
	if in.Confirm != "RESTAURAR" {
		writeError(w, http.StatusBadRequest, "confirmación requerida: envíe \"RESTAURAR\" en el campo confirm")
		return
	}

	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	// Verificar que el archivo de respaldo existe.
	zipPath := filepath.Join(backupSvc.BackupsDir, "backup_"+in.BackupID+".zip")
	manifestPath := manifestPathFor(backupSvc.BackupsDir, in.BackupID)

	if _, err := os.Stat(zipPath); err != nil {
		writeError(w, http.StatusNotFound, "archivo de respaldo no encontrado")
		return
	}
	if _, err := os.Stat(manifestPath); err != nil {
		writeError(w, http.StatusNotFound, "manifest del respaldo no encontrado")
		return
	}

	// Verificar integridad antes de proceder.
	if _, err := backup.Verify(manifestPath); err != nil {
		s.auditEvent(r, rc.user.ID, "backup.restore_verify_failed", "backup", in.BackupID,
			fmt.Sprintf(`{"error":%q}`, err.Error()))
		writeError(w, http.StatusConflict, "el respaldo no pasa la verificación de integridad: "+err.Error())
		return
	}

	// Auditar el intento de restauración.
	s.auditEvent(r, rc.user.ID, "backup.restore_requested", "backup", in.BackupID, "")

	// En la v1, la restauración requiere detener el servidor manualmente.
	// Devolvemos las instrucciones para que el administrador lo haga.
	targetDBPath := filepath.Join(backupSvc.DataDir, "consultorios.db")
	targetDataDir := backupSvc.DataDir

	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "requires_manual_shutdown",
		"message": "La restauración requiere que el servidor esté detenido (base de datos cerrada).",
		"instructions": []string{
			"1. Detenga el servidor (Ctrl+C o cierre la ventana).",
			"2. Ejecute el comando de restauración desde la línea de comandos:",
			fmt.Sprintf("   consultorios.exe restore -backup %s -data \"%s\"", zipPath, backupSvc.DataDir),
			"3. Vuelva a iniciar el servidor.",
		},
		"backup_id":       in.BackupID,
		"target_db_path":  targetDBPath,
		"target_data_dir": targetDataDir,
		"warning":         "Esta operación REEMPLAZARÁ la base de datos actual. Asegúrese de tener un respaldo previo si es necesario.",
	})
}

// restoreTestConfigKey es la clave en system_config para la última prueba de restauración.
const restoreTestConfigKey = "last_restore_test"

// RestoreTestInfo contiene información sobre la prueba de restauración.
type RestoreTestInfo struct {
	LastTestAt     *time.Time `json:"last_test_at,omitempty"`
	NextTestDue    *time.Time `json:"next_test_due,omitempty"`
	DaysOverdue    int        `json:"days_overdue"`
	LastBackupID   string     `json:"last_backup_id,omitempty"`
	LastTestResult string     `json:"last_test_result,omitempty"` // "passed" | "failed"
	Warning        string     `json:"warning,omitempty"`
}

// handleGetRestoreTest devuelve el estado de la prueba periódica de restauración.
func (s *server) handleGetRestoreTest(w http.ResponseWriter, r *http.Request) {
	var lastTestStr string
	err := s.db.QueryRowContext(r.Context(),
		`SELECT value FROM system_config WHERE key = ?`, restoreTestConfigKey).
		Scan(&lastTestStr)

	var lastTest *time.Time
	if err == nil && lastTestStr != "" {
		if t, parseErr := time.Parse(time.RFC3339, lastTestStr); parseErr == nil {
			lastTest = &t
		}
	}

	// Calcular próxima prueba (30 días después de la última, o ya si nunca se hizo).
	var nextDue *time.Time
	daysOverdue := 0
	if lastTest != nil {
		next := lastTest.Add(30 * 24 * time.Hour)
		nextDue = &next
		if time.Now().UTC().After(next) {
			daysOverdue = int(time.Since(next).Hours() / 24)
		}
	} else {
		// Nunca se hizo: vence ya.
		now := time.Now().UTC()
		nextDue = &now
		daysOverdue = 0 // no "overdue" sino "due now"
	}

	// Obtener último backup ID si existe.
	lastBackupID := ""
	backupSvc := s.opts.Backup
	if backupSvc != nil {
		entries, _ := os.ReadDir(backupSvc.BackupsDir)
		for _, entry := range entries {
			if !entry.IsDir() && len(entry.Name()) > 11 && entry.Name()[:7] == "backup_" && entry.Name()[len(entry.Name())-4:] == ".zip" {
				lastBackupID = entry.Name()[7 : len(entry.Name())-4]
				break // ya están ordenados por fecha descendente en handleListBackups, pero aquí no; tomamos el primero
			}
		}
	}

	info := RestoreTestInfo{
		LastTestAt:   lastTest,
		NextTestDue:  nextDue,
		DaysOverdue:  daysOverdue,
		LastBackupID: lastBackupID,
	}

	if daysOverdue > 0 {
		info.Warning = fmt.Sprintf("⚠️ La prueba de restauración está ATRASADA %d día(s). Un respaldo sin probar no se sabe si sirve.", daysOverdue)
	} else if lastTest == nil {
		info.Warning = "⚠️ NUNCA se ha hecho una prueba de restauración. Haga una este mes."
	} else if daysOverdue == 0 && lastTest != nil {
		daysLeft := int(nextDue.Sub(time.Now().UTC()).Hours() / 24)
		if daysLeft <= 7 {
			info.Warning = fmt.Sprintf("⏰ Próxima prueba de restauración en %d día(s).", daysLeft)
		}
	}

	writeJSON(w, http.StatusOK, info)
}

// recordRestoreTestRequest es el cuerpo para registrar una prueba.
type recordRestoreTestRequest struct {
	BackupID string `json:"backup_id"` // ID del respaldo que se probó
	Result   string `json:"result"`    // "passed" | "failed"
	Notes    string `json:"notes,omitempty"`
}

// handleRecordRestoreTest registra que se hizo una prueba de restauración.
func (s *server) handleRecordRestoreTest(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)

	var in recordRestoreTestRequest
	if !decodeJSON(w, r, &in) {
		return
	}

	if in.BackupID == "" {
		writeError(w, http.StatusBadRequest, "falta backup_id del respaldo probado")
		return
	}
	if in.Result != "passed" && in.Result != "failed" {
		writeError(w, http.StatusBadRequest, "result debe ser 'passed' o 'failed'")
		return
	}

	// Verificar que el respaldo existe.
	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}
	zipPath := filepath.Join(backupSvc.BackupsDir, "backup_"+in.BackupID+".zip")
	if _, err := os.Stat(zipPath); err != nil {
		writeError(w, http.StatusNotFound, "el respaldo indicado no existe")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(r.Context(),
		`INSERT INTO system_config (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		restoreTestConfigKey, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo guardar la fecha de prueba")
		return
	}

	// Auditar.
	details := fmt.Sprintf(`{"backup_id":%q,"result":%q,"notes":%q}`, in.BackupID, in.Result, in.Notes)
	s.auditEvent(r, rc.user.ID, "backup.restore_test_recorded", "backup", in.BackupID, details)

	writeJSON(w, http.StatusOK, map[string]any{
		"recorded_at": now,
		"backup_id":   in.BackupID,
		"result":      in.Result,
		"message":     "Prueba de restauración registrada. Próxima en 30 días.",
	})
}

// handleVerifyBackupOnly verifica la integridad de un respaldo sin restaurar.
func (s *server) handleVerifyBackupOnly(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)

	backupID := r.PathValue("id")
	if backupID == "" {
		writeError(w, http.StatusBadRequest, "falta ID del respaldo")
		return
	}

	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	manifestPath := manifestPathFor(backupSvc.BackupsDir, backupID)
	if _, err := os.Stat(manifestPath); err != nil {
		writeError(w, http.StatusNotFound, "manifest del respaldo no encontrado")
		return
	}

	info, err := backup.Verify(manifestPath)
	if err != nil {
		s.auditEvent(r, rc.user.ID, "backup.verify_failed", "backup", backupID,
			fmt.Sprintf(`{"error":%q}`, err.Error()))
		writeError(w, http.StatusConflict, "verificación falló: "+err.Error())
		return
	}

	s.auditEvent(r, rc.user.ID, "backup.verified", "backup", backupID, "")

	writeJSON(w, http.StatusOK, map[string]any{
		"backup_id":       info.ID,
		"verified_at":     time.Now().UTC(),
		"db_sha256":       info.DBSHA256,
		"zip_sha256":      info.ZipSHA256,
		"manifest_sha256": info.ManifestSHA256,
		"status":          "verified",
		"message":         "Integridad del respaldo verificada correctamente.",
	})
}

// --- Copia externa automática (T8.7) ---

const externalCopyConfigKey = "backup_external_copy_config"

// ExternalCopyConfigJSON es la representación JSON de la config de copia externa.
type ExternalCopyConfigJSON struct {
	Enabled     bool   `json:"enabled"`
	DestPath    string `json:"dest_path"`
	WarnIfCloud bool   `json:"warn_if_cloud"`
}

// handleGetExternalCopyConfig devuelve la configuración actual de copia externa.
func (s *server) handleGetExternalCopyConfig(w http.ResponseWriter, r *http.Request) {
	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	var cfg ExternalCopyConfigJSON
	if backupSvc.ExternalCopyConfig != nil {
		cfg = ExternalCopyConfigJSON{
			Enabled:     backupSvc.ExternalCopyConfig.Enabled,
			DestPath:    backupSvc.ExternalCopyConfig.DestPath,
			WarnIfCloud: backupSvc.ExternalCopyConfig.WarnIfCloud,
		}
	}

	// Leer también de system_config para persistir entre reinicios.
	var stored string
	_ = s.db.QueryRowContext(r.Context(),
		`SELECT value FROM system_config WHERE key = ?`, externalCopyConfigKey).
		Scan(&stored)

	writeJSON(w, http.StatusOK, map[string]any{
		"config":        cfg,
		"stored_json":   stored,
		"warning_cloud": "Si el destino es una carpeta sincronizada (OneDrive, Google Drive, Dropbox), las historias clínicas NO cifradas se subirán a la nube. Use disco físico bajo llave.",
	})
}

// handleSetExternalCopyConfig actualiza la configuración de copia externa.
func (s *server) handleSetExternalCopyConfig(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)

	var in ExternalCopyConfigJSON
	if !decodeJSON(w, r, &in) {
		return
	}

	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	// Validar ruta si está habilitado.
	if in.Enabled && strings.TrimSpace(in.DestPath) == "" {
		writeError(w, http.StatusBadRequest, "dest_path es obligatorio si enabled=true")
		return
	}

	// Actualizar en memoria.
	backupSvc.ExternalCopyConfig = &backup.ExternalCopyConfig{
		Enabled:     in.Enabled,
		DestPath:    strings.TrimSpace(in.DestPath),
		WarnIfCloud: in.WarnIfCloud,
	}

	// Persistir en system_config.
	jsonData, _ := json.Marshal(in)
	_, err := s.db.ExecContext(r.Context(),
		`INSERT INTO system_config (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		externalCopyConfigKey, string(jsonData))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo guardar la configuración")
		return
	}

	// Auditar.
	s.auditEvent(r, rc.user.ID, "backup.external_config_updated", "backup", "",
		fmt.Sprintf(`{"enabled":%v,"dest_path":%q,"warn_if_cloud":%v}`, in.Enabled, in.DestPath, in.WarnIfCloud))

	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Configuración de copia externa actualizada.",
		"config":  in,
	})
}

// handleGetExternalCopyStatus devuelve el estado de la última copia externa.
func (s *server) handleGetExternalCopyStatus(w http.ResponseWriter, r *http.Request) {
	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	// Leer último resultado de system_config (guardado por handleCreateBackup).
	var lastResultJSON string
	_ = s.db.QueryRowContext(r.Context(),
		`SELECT value FROM system_config WHERE key = 'backup_last_external_copy'`).
		Scan(&lastResultJSON)

	var lastResult backup.ExternalCopyResult
	if lastResultJSON != "" {
		_ = json.Unmarshal([]byte(lastResultJSON), &lastResult)
	}

	// Verificar si el destino está accesible ahora.
	var destAccessible bool
	var destError string
	if backupSvc.ExternalCopyConfig != nil && backupSvc.ExternalCopyConfig.DestPath != "" {
		if _, err := os.Stat(backupSvc.ExternalCopyConfig.DestPath); err == nil {
			destAccessible = true
		} else {
			destError = err.Error()
		}
	}

	// Calcular días desde última copia exitosa.
	var daysSinceLastCopy int
	if lastResult.Copied && lastResult.CopiedAt != "" {
		if t, err := time.Parse(time.RFC3339, lastResult.CopiedAt); err == nil {
			daysSinceLastCopy = int(time.Since(t).Hours() / 24)
		}
	}

	warning := ""
	if backupSvc.ExternalCopyConfig != nil && backupSvc.ExternalCopyConfig.Enabled {
		if !destAccessible {
			warning = "⚠️ El destino configurado no está accesible ahora. Conecte el disco externo o verifique la ruta de red."
		} else if daysSinceLastCopy > 7 {
			warning = fmt.Sprintf("⚠️ Han pasado %d día(s) desde la última copia externa exitosa. Un respaldo que no se copia fuera del consultorio no protege contra incendio/robo.", daysSinceLastCopy)
		} else if lastResult.Warning != "" {
			warning = lastResult.Warning
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":         backupSvc.ExternalCopyConfig != nil && backupSvc.ExternalCopyConfig.Enabled,
		"dest_path":       backupSvc.ExternalCopyConfig.DestPath,
		"dest_accessible": destAccessible,
		"dest_error":      destError,
		"last_copy":       lastResult,
		"days_since_last": daysSinceLastCopy,
		"warning":         warning,
		"recommendation":  "Configure un disco USB/HDD externo (bajo llave) como destino. Evite carpetas sincronizadas en la nube.",
	})
}

// --- Estimación de crecimiento y avisos de almacenamiento (T8.8) ---

// StorageEstimate contiene la estimación de uso de almacenamiento.
type StorageEstimate struct {
	// Uso actual
	DatabaseSizeBytes    int64 `json:"database_size_bytes"`
	AttachmentsSizeBytes int64 `json:"attachments_size_bytes"`
	DocumentsSizeBytes   int64 `json:"documents_size_bytes"`
	BackupsSizeBytes     int64 `json:"backups_size_bytes"`
	TotalDataSizeBytes   int64 `json:"total_data_size_bytes"`
	// Crecimiento
	AvgDailyGrowthBytes int64 `json:"avg_daily_growth_bytes"` // basado en últimos 30 días de backups
	AvgBackupSizeBytes  int64 `json:"avg_backup_size_bytes"`  // tamaño promedio de backup
	BackupsCount        int   `json:"backups_count"`          // cantidad de backups en disco
	// Proyección
	Projected30DaysBytes  int64 `json:"projected_30_days_bytes"`  // estimado en 30 días
	Projected90DaysBytes  int64 `json:"projected_90_days_bytes"`  // estimado en 90 días
	Projected365DaysBytes int64 `json:"projected_365_days_bytes"` // estimado en 1 año
	// Disco
	DiskTotalBytes  int64   `json:"disk_total_bytes"`  // espacio total del disco
	DiskFreeBytes   int64   `json:"disk_free_bytes"`   // espacio libre del disco
	DiskUsedPercent float64 `json:"disk_used_percent"` // % usado
	// Avisos
	Warning  string `json:"warning,omitempty"` // aviso si hay riesgo
	Critical bool   `json:"critical"`          // true si crítico
}

// handleGetStorageEstimate devuelve la estimación de almacenamiento y proyecciones.
func (s *server) handleGetStorageEstimate(w http.ResponseWriter, r *http.Request) {
	backupSvc := s.opts.Backup
	if backupSvc == nil {
		writeError(w, http.StatusInternalServerError, "servicio de respaldo no configurado")
		return
	}

	// 1. Tamaño de base de datos.
	dbPath := filepath.Join(backupSvc.DataDir, "consultorios.db")
	dbSize := int64(0)
	if info, err := os.Stat(dbPath); err == nil {
		dbSize = info.Size()
	}

	// 2. Tamaño de adjuntos.
	attachmentsSize := int64(0)
	attachmentsDir := filepath.Join(backupSvc.DataDir, "attachments")
	_ = filepath.Walk(attachmentsDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			attachmentsSize += info.Size()
		}
		return nil
	})

	// 3. Tamaño de documentos.
	documentsSize := int64(0)
	documentsDir := filepath.Join(backupSvc.DataDir, "documents")
	_ = filepath.Walk(documentsDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			documentsSize += info.Size()
		}
		return nil
	})

	// 4. Tamaño de backups en disco local.
	backupsSize := int64(0)
	backupsCount := 0
	if backupSvc.BackupsDir != "" {
		entries, _ := os.ReadDir(backupSvc.BackupsDir)
		for _, entry := range entries {
			if !entry.IsDir() {
				info, _ := entry.Info()
				backupsSize += info.Size()
				backupsCount++
			}
		}
	}

	totalDataSize := dbSize + attachmentsSize + documentsSize + backupsSize

	// 5. Crecimiento promedio basado en historial de backups (últimos 30 días).
	avgDailyGrowth := int64(0)
	avgBackupSize := int64(0)
	if backupsCount > 0 {
		avgBackupSize = backupsSize / int64(backupsCount)
		// Estimar crecimiento diario: diferencia entre backups recientes / días.
		// Simplificado: asumimos que el tamaño de backups refleja el crecimiento de datos.
		// Para una estimación más precisa se necesitaría tracking histórico.
		// Aquí usamos: tamaño total de datos / 30 días como aproximación conservadora.
		avgDailyGrowth = totalDataSize / 30
		if avgDailyGrowth < 1024*1024 { // mínimo 1 MB/día
			avgDailyGrowth = 1024 * 1024
		}
	} else {
		// Sin backups: estimación conservadora basada en uso típico.
		avgDailyGrowth = 5 * 1024 * 1024 // 5 MB/día
		avgBackupSize = totalDataSize
	}

	// 6. Proyecciones.
	projected30 := totalDataSize + avgDailyGrowth*30
	projected90 := totalDataSize + avgDailyGrowth*90
	projected365 := totalDataSize + avgDailyGrowth*365

	// 7. Espacio en disco.
	diskTotal, diskFree := diskSpace(backupSvc.DataDir)
	diskUsedPercent := 0.0
	if diskTotal > 0 {
		diskUsedPercent = float64(diskTotal-diskFree) / float64(diskTotal) * 100
	}

	// 8. Generar avisos.
	warning := ""
	critical := false

	// Aviso por espacio en disco.
	if diskUsedPercent > 90 {
		warning = fmt.Sprintf("🔴 CRÍTICO: Disco al %.1f%% de capacidad. Quedan %s libres. Libere espacio urgentemente.", diskUsedPercent, formatBytes(diskFree))
		critical = true
	} else if diskUsedPercent > 80 {
		warning = fmt.Sprintf("🟠 ADVERTENCIA: Disco al %.1f%% de capacidad. Quedan %s libres. Planifique limpieza o disco mayor.", diskUsedPercent, formatBytes(diskFree))
	} else if diskUsedPercent > 70 {
		warning = fmt.Sprintf("🟡 ATENCIÓN: Disco al %.1f%% de capacidad. Quedan %s libres. Monitoree crecimiento.", diskUsedPercent, formatBytes(diskFree))
	}

	// Aviso por tamaño de backups (afecta tiempo de copia/restauración).
	if backupsSize > 10*1024*1024*1024 { // > 10 GB de backups
		if warning != "" {
			warning += " "
		}
		warning += fmt.Sprintf("Los backups ocupan %s en disco local. Considere limpiar backups antiguos (mantenga al menos 3).", formatBytes(backupsSize))
	}

	// Aviso por crecimiento rápido (proyectado > 50% del disco libre en 30 días).
	if diskFree > 0 && projected30-totalDataSize > diskFree/2 {
		if warning != "" {
			warning += " "
		}
		warning += fmt.Sprintf("Crecimiento proyectado: %s en 30 días. El disco libre se reduciría a la mitad.", formatBytes(projected30-totalDataSize))
	}

	// Aviso por adjuntos (son lo que más pesa).
	if attachmentsSize > totalDataSize*70/100 && attachmentsSize > 1024*1024*1024 { // > 70% y > 1GB
		if warning != "" {
			warning += " "
		}
		warning += fmt.Sprintf("Los adjuntos (%s) son el 70%%+ del almacenamiento. Verifique compresión al subir imágenes.", formatBytes(attachmentsSize))
	}

	estimate := StorageEstimate{
		DatabaseSizeBytes:     dbSize,
		AttachmentsSizeBytes:  attachmentsSize,
		DocumentsSizeBytes:    documentsSize,
		BackupsSizeBytes:      backupsSize,
		TotalDataSizeBytes:    totalDataSize,
		AvgDailyGrowthBytes:   avgDailyGrowth,
		AvgBackupSizeBytes:    avgBackupSize,
		BackupsCount:          backupsCount,
		Projected30DaysBytes:  projected30,
		Projected90DaysBytes:  projected90,
		Projected365DaysBytes: projected365,
		DiskTotalBytes:        diskTotal,
		DiskFreeBytes:         diskFree,
		DiskUsedPercent:       diskUsedPercent,
		Warning:               warning,
		Critical:              critical,
	}

	writeJSON(w, http.StatusOK, estimate)
}

// diskSpace devuelve (total, free) bytes para el directorio dado.
func diskSpace(path string) (int64, int64) {
	// En Windows usamos GetDiskFreeSpaceEx; en Unix statfs.
	// Para simplificar y ser portable, usamos una aproximación:
	// intentamos crear un archivo temporal y medimos, o usamos syscall si está disponible.
	// Aquí implementación básica portable (solo funciona bien en Linux/macOS con syscall).
	// En Windows, necesitamos CGO o WMI. Por ahora, devolvemos 0,0 para indicar "desconocido".
	// TODO: implementar con golang.org/x/sys/windows en build tag windows.
	return 0, 0
}

// formatBytes formatea bytes en string legible.
func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
