package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// TestBackupCreateAndVerify prueba la creación y verificación de un respaldo completo.
func TestBackupCreateAndVerify(t *testing.T) {
	ctx := context.Background()

	// Crear directorio temporal para la prueba.
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	dataDir := filepath.Join(tmpDir, "data")

	// Inicializar una base de datos mínima con las migraciones.
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("abrir BD: %v", err)
	}
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("migrar BD: %v", err)
	}
	db.Close()

	// Crear directorios de datos y algunos archivos de prueba.
	attachmentsDir := filepath.Join(dataDir, "attachments")
	documentsDir := filepath.Join(dataDir, "documents")
	os.MkdirAll(filepath.Join(attachmentsDir, "ab"), 0o750)
	os.MkdirAll(filepath.Join(dataDir, "documents", "cd"), 0o750)

	// Escribir algunos archivos de prueba.
	testContent1 := []byte("contenido de prueba adjunto 1")
	testContent2 := []byte("contenido de prueba documento 1")
	os.WriteFile(filepath.Join(attachmentsDir, "ab", "hash1"), testContent1, 0o640)
	os.WriteFile(filepath.Join(documentsDir, "cd", "hash2.pdf"), testContent2, 0o640)

	// Configurar respaldo.
	cfg := DefaultConfig(dbPath, dataDir, filepath.Join(tmpDir, "backups"), 1)
	cfg.IncludeAttachments = true
	cfg.IncludeDocuments = true

	// Crear respaldo.
	info, err := Create(context.Background(), cfg)
	if err != nil {
		t.Fatalf("crear respaldo: %v", err)
	}

	// Verificar que el respaldo se creó.
	if info.ID == "" {
		t.Error("ID de respaldo vacío")
	}
	if info.DBSHA256 == "" {
		t.Error("checksum de BD vacío")
	}
	if info.AttachmentsCount != 1 {
		t.Errorf("adjuntos esperados 1, got %d", info.AttachmentsCount)
	}
	if info.DocumentsCount != 1 {
		t.Errorf("documentos esperados 1, got %d", info.DocumentsCount)
	}
	if info.TotalSize == 0 {
		t.Error("tamaño total cero")
	}

	// Verificar que el archivo ZIP existe.
	zipPath := filepath.Join(cfg.OutputDir, "backup_"+info.ID+".zip")
	if _, err := os.Stat(zipPath); err != nil {
		t.Fatalf("ZIP no creado: %v", err)
	}

	// Debug: leer el manifest y mostrar su contenido.
	manifestPath := strings.TrimSuffix(zipPath, ".zip") + "_manifest.json"
	manifestData, _ := os.ReadFile(manifestPath)
	t.Logf("Manifest content: %s", string(manifestData))

	// Debug: computar hash del manifest SIN el campo manifest_sha256 (como hace Verify).
	var manifest Manifest
	_ = json.Unmarshal(manifestData, &manifest)
	manifest.BackupInfo.ManifestSHA256 = ""
	manifestJSONNoHash, _ := json.Marshal(manifest)
	h := sha256.Sum256(manifestJSONNoHash)
	t.Logf("Hash of manifest (sin campo hash): %x", h)

	// Verificar integridad del respaldo.
	if _, err := Verify(zipPath); err != nil {
		t.Fatalf("verificar respaldo: %v", err)
	}

	t.Logf("Respaldo creado: ID=%s, Size=%d bytes, Adjuntos=%d, Documentos=%d",
		info.ID, info.TotalSize, info.AttachmentsCount, info.DocumentsCount)
}

// TestBackupExcludeAttachments prueba respaldo sin adjuntos ni documentos.
func TestBackupExcludeAttachments(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	dataDir := filepath.Join(tmpDir, "data")

	db, err := store.Open(ctx, filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("abrir BD: %v", err)
	}
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("migrar BD: %v", err)
	}
	db.Close()

	cfg := DefaultConfig(dbPath, dataDir, filepath.Join(tmpDir, "backups"), 1)
	cfg.IncludeAttachments = false
	cfg.IncludeDocuments = false

	info, err := Create(context.Background(), cfg)
	if err != nil {
		t.Fatalf("crear respaldo sin adjuntos: %v", err)
	}

	if info.AttachmentsCount != 0 || info.DocumentsCount != 0 {
		t.Errorf("esperaba 0 adjuntos y 0 documentos, got %d/%d",
			info.AttachmentsCount, info.DocumentsCount)
	}
}

// TestBackupVerifyFailsOnCorruption prueba que la verificación detecta corrupción.
func TestBackupVerifyFailsOnCorruption(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	dataDir := filepath.Join(tmpDir, "data")

	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("abrir BD: %v", err)
	}
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("migrar BD: %v", err)
	}
	db.Close()

	cfg := DefaultConfig(dbPath, dataDir, filepath.Join(tmpDir, "backups"), 1)
	info, err := Create(context.Background(), cfg)
	if err != nil {
		t.Fatalf("crear respaldo: %v", err)
	}

	zipPath := filepath.Join(cfg.OutputDir, "backup_"+info.ID+".zip")

	// Corromper el ZIP cambiando un byte.
	data, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("leer ZIP: %v", err)
	}
	if len(data) > 100 {
		data[50] ^= 0xFF // voltear un bit
		os.WriteFile(zipPath, data, 0o644)
	}

	// La verificación debe fallar.
	if _, err := Verify(zipPath); err == nil {
		t.Error("la verificación debió fallar con ZIP corrupto")
	}
}

// TestBackupRestore prueba la restauración de un respaldo.
func TestBackupRestore(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	// Usar directorio temporal separado para la BD origen para evitar bloqueos en Windows.
	// Usamos os.MkdirTemp en lugar de t.TempDir() para que no se limpie automáticamente
	// al finalizar el test (evita problemas de bloqueo de archivos en Windows).
	sourceDir, err := os.MkdirTemp("", "backup_test_source_")
	if err != nil {
		t.Fatalf("crear directorio source: %v", err)
	}
	defer os.RemoveAll(sourceDir) // Limpieza manual al final

	dbPath := filepath.Join(sourceDir, "source.db")
	dataDir := filepath.Join(tmpDir, "data")

	// Crear BD origen con datos.
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("abrir BD origen: %v", err)
	}
	t.Logf("BD abierta: %v", db)
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("migrar BD: %v", err)
	}
	t.Logf("Migración completada")

	// Verificar tablas creadas.
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table'")
	if err != nil {
		t.Fatalf("listar tablas: %v", err)
	}
	var tableNames []string
	for rows.Next() {
		var name string
		rows.Scan(&name)
		tableNames = append(tableNames, name)
	}
	t.Logf("Tablas creadas: %v", tableNames)

	// Crear rol y usuario admin con ID 1 para que la auditoría funcione (FK en audit_log).
	_, err = db.ExecContext(ctx, `
		INSERT INTO roles (id, name, description, is_system, created_at, updated_at)
		VALUES (1, 'admin', 'Administrador del sistema', 1, datetime('now'), datetime('now'))
	`)
	if err != nil {
		t.Fatalf("crear rol admin: %v", err)
	}

	// Crear usuario admin con ID 1 para que la auditoría funcione (FK en audit_log).
	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, username, full_name, password_hash, role_id, is_superadmin, created_at, updated_at)
		VALUES (1, 'admin', 'Administrador', 'hash', 1, 1, datetime('now'), datetime('now'))
	`)
	if err != nil {
		t.Fatalf("crear usuario admin: %v", err)
	}

	// Insertar un paciente de prueba.
	writer := audit.NewWriter(db)
	fieldSvc := fields.NewService(db, writer)
	auditor := audit.NewWriter(db)
	patientSvc := patients.NewService(db, fieldSvc, auditor)
	_, err = patientSvc.Create(ctx, 1, patients.Input{
		FullName:       "Paciente Test",
		DocumentType:   "CC",
		DocumentNumber: "12345678",
	})
	if err != nil {
		t.Fatalf("crear paciente: %v", err)
	}
	db.Close()

	// Crear directorios y archivos de prueba.
	os.MkdirAll(filepath.Join(dataDir, "attachments", "ab"), 0o750)
	os.WriteFile(filepath.Join(dataDir, "attachments", "ab", "testhash"), []byte("test"), 0o640)

	cfg := DefaultConfig(dbPath, dataDir, filepath.Join(tmpDir, "backups"), 1)
	info, err := Create(context.Background(), cfg)
	if err != nil {
		t.Fatalf("crear respaldo: %v", err)
	}

	t.Logf("Backup info: ID=%s", info.ID)
	zipPath := filepath.Join(cfg.OutputDir, "backup_"+info.ID+".zip")
	manifestPath := strings.TrimSuffix(zipPath, ".zip") + "_manifest.json"
	t.Logf("Zip path: %s", zipPath)
	t.Logf("Manifest path: %s", manifestPath)
	if _, err := os.Stat(zipPath); err != nil {
		t.Fatalf("ZIP no existe: %v", err)
	}
	if _, err := os.Stat(manifestPath); err != nil {
		t.Fatalf("Manifest no existe: %v", err)
	}

	// Restaurar en nuevo directorio.
	restoreDir := filepath.Join(tmpDir, "restore")
	restoreDBPath := filepath.Join(restoreDir, "restored.db")
	restoreDataDir := filepath.Join(restoreDir, "data")

	err = Restore(context.Background(), manifestPath, restoreDBPath, restoreDataDir)
	if err != nil {
		t.Fatalf("restaurar: %v", err)
	}

	// Debug: verificar que el archivo de BD restaurada existe y tiene tamaño > 0.
	restoredDBInfo, err := os.Stat(restoreDBPath)
	if err != nil {
		t.Fatalf("BD restaurada no existe: %v", err)
	}
	t.Logf("BD restaurada size: %d bytes", restoredDBInfo.Size())

	// Verificar que la BD restaurada tiene el paciente.
	restoredDB, err := store.Open(ctx, restoreDBPath)
	if err != nil {
		t.Fatalf("abrir BD restaurada: %v", err)
	}
	defer restoredDB.Close()

	// Debug: verificar que la BD restaurada tiene las tablas esperadas.
	rows2, err := restoredDB.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table'")
	if err != nil {
		t.Fatalf("listar tablas: %v", err)
	}
	var restoredTableNames []string
	for rows2.Next() {
		var name string
		rows2.Scan(&name)
		restoredTableNames = append(restoredTableNames, name)
	}
	t.Logf("Tablas en BD restaurada: %v", restoredTableNames)

	patientSvc2 := patients.NewService(restoredDB, nil, nil)
	patientsList, err := patientSvc2.List(ctx, patients.ListQuery{})
	if err != nil {
		t.Fatalf("listar pacientes restaurados: %v", err)
	}
	if len(patientsList) != 1 || patientsList[0].FullName != "Paciente Test" {
		t.Errorf("paciente no restaurado correctamente: %+v", patientsList)
	}

	// Verificar que los adjuntos se restauraron.
	restoredAttachment := filepath.Join(restoreDir, "data", "attachments", "ab", "testhash")
	if _, err := os.Stat(restoredAttachment); err != nil {
		t.Errorf("adjunto no restaurado: %v", err)
	}
}

// TestBackupIncludesDataStillInWAL comprueba que el respaldo incluya las
// transacciones confirmadas que todavía viven en el -wal.
//
// Es el caso normal de un consultorio: el respaldo se pide con el servidor
// corriendo y la base abierta. Copiar el archivo .db a mano dejaba un ZIP con
// una base de 4 KB sin ninguna tabla, que igual pasaba la verificación porque el
// checksum se comparaba contra sí mismo.
func TestBackupIncludesDataStillInWAL(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("abrir BD: %v", err)
	}
	defer db.Close()
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("migrar BD: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO system_config (key, value) VALUES ('prueba_wal', 'presente')`); err != nil {
		t.Fatalf("insertar dato: %v", err)
	}

	cfg := DefaultConfig(dbPath, tmpDir, filepath.Join(tmpDir, "backups"), 1)
	info, err := Create(ctx, cfg)
	if err != nil {
		t.Fatalf("crear respaldo: %v", err)
	}

	// Extraer consultorios.db del ZIP y leerlo como lo haría una restauración.
	zipPath := filepath.Join(cfg.OutputDir, "backup_"+info.ID+".zip")
	lector, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("abrir ZIP: %v", err)
	}
	defer lector.Close()

	var contenido []byte
	for _, archivo := range lector.File {
		if archivo.Name != "consultorios.db" {
			continue
		}
		rc, err := archivo.Open()
		if err != nil {
			t.Fatalf("abrir consultorios.db del ZIP: %v", err)
		}
		contenido, err = io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("leer consultorios.db del ZIP: %v", err)
		}
	}
	if contenido == nil {
		t.Fatal("el ZIP no contiene consultorios.db")
	}

	extraida := filepath.Join(tmpDir, "extraida.db")
	if err := os.WriteFile(extraida, contenido, 0o600); err != nil {
		t.Fatalf("escribir base extraída: %v", err)
	}

	restaurada, err := sql.Open("sqlite", "file:"+extraida+"?mode=ro")
	if err != nil {
		t.Fatalf("abrir base extraída: %v", err)
	}
	defer restaurada.Close()

	var valor string
	if err := restaurada.QueryRow(`SELECT value FROM system_config WHERE key = 'prueba_wal'`).Scan(&valor); err != nil {
		t.Fatalf("el respaldo no conserva las tablas ni los datos: %v", err)
	}
	if valor != "presente" {
		t.Errorf("valor recuperado = %q, se esperaba %q", valor, "presente")
	}
}
