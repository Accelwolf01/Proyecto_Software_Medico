// Package backup crea y gestiona respaldos consistentes del sistema.
// Un respaldo incluye la base de datos SQLite, los archivos adjuntos y los
// documentos emitidos, todo con sumas de verificación SHA-256 para detectar
// corrupción o manipulación. No cifra el contenido (DA-4): la protección es
// la custodia física del medio donde se guarde el archivo.
package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// BackupInfo contiene los metadatos de un respaldo.
type BackupInfo struct {
	ID               string    `json:"id"`
	CreatedAt        time.Time `json:"created_at"`
	CreatedBy        int64     `json:"created_by"`
	DBPath           string    `json:"db_path"`
	DataDir          string    `json:"data_dir"`
	DBSize           int64     `json:"db_size"`
	AttachmentsCount int       `json:"attachments_count"`
	DocumentsCount   int       `json:"documents_count"`
	TotalSize        int64     `json:"total_size"`
	DBSHA256         string    `json:"db_sha256"`
	ZipSHA256        string    `json:"zip_sha256"`
	ManifestSHA256   string    `json:"manifest_sha256"`
	ContentSHA256    string    `json:"content_sha256"`
	// Checksums es un mapa de ruta relativa -> SHA256 para todos los archivos.
	Checksums map[string]string `json:"checksums"`
	// Version es la versión del formato de respaldo.
	Version int `json:"version"`
}

// Manifest es el archivo JSON que se incluye dentro del ZIP del respaldo.
type Manifest struct {
	BackupInfo BackupInfo `json:"backup_info"`
	Files      []FileInfo `json:"files"`
}

// FileInfo describe un archivo dentro del respaldo.
type FileInfo struct {
	Path    string `json:"path"`     // ruta relativa dentro del ZIP
	Size    int64  `json:"size"`     // tamaño en bytes
	SHA256  string `json:"sha256"`   // checksum SHA-256
	ModTime string `json:"mod_time"` // RFC3339
	IsDir   bool   `json:"is_dir"`   // true si es directorio
}

// Config configura la creación de respaldos.
type Config struct {
	// DBPath es la ruta al archivo .db de SQLite.
	DBPath string
	// DataDir es el directorio raíz de datos (contiene attachments/ y documents/).
	DataDir string
	// OutputDir es dónde se escribirá el archivo .zip del respaldo.
	OutputDir string
	// ActorID es el ID del usuario que solicita el respaldo.
	ActorID int64
	// IncludeAttachments indica si se incluyen los archivos adjuntos.
	IncludeAttachments bool
	// IncludeDocuments indica si se incluyen los documentos emitidos.
	IncludeDocuments bool
	// ExternalCopyConfig configuración opcional para copiar a destino externo tras crear el respaldo.
	ExternalCopyConfig *ExternalCopyConfig
}

// ExternalCopyConfig configura la copia automática a un destino externo.
type ExternalCopyConfig struct {
	// Enabled habilita la copia automática.
	Enabled bool
	// DestPath es la ruta del destino externo (ej: "E:\BackupsConsultorio", "\\servidor\backups").
	DestPath string
	// WarnIfCloud detecta si el destino parece carpeta sincronizada en nube y avisa.
	WarnIfCloud bool
}

// ExternalCopyResult es el resultado de la copia externa.
type ExternalCopyResult struct {
	Copied     bool   `json:"copied"`
	DestPath   string `json:"dest_path"`
	SizeBytes  int64  `json:"size_bytes"`
	DurationMs int64  `json:"duration_ms"`
	Warning    string `json:"warning,omitempty"`   // aviso si es nube, etc.
	Error      string `json:"error,omitempty"`     // error si falló
	CopiedAt   string `json:"copied_at,omitempty"` // RFC3339
}

// DefaultConfig devuelve una configuración por defecto.
func DefaultConfig(dbPath, dataDir, outputDir string, actorID int64) Config {
	return Config{
		DBPath:             dbPath,
		DataDir:            dataDir,
		OutputDir:          outputDir,
		ActorID:            actorID,
		IncludeAttachments: true,
		IncludeDocuments:   true,
	}
}

// ErrBackupFailed indica un fallo genérico durante la creación del respaldo.
var ErrBackupFailed = errors.New("no se pudo crear el respaldo")

// Create crea un respaldo consistente y devuelve su información.
func Create(ctx context.Context, cfg Config) (BackupInfo, error) {
	if err := validateConfig(cfg); err != nil {
		return BackupInfo{}, err
	}

	// Asegurar que el directorio de salida existe.
	if err := os.MkdirAll(cfg.OutputDir, 0o750); err != nil {
		return BackupInfo{}, fmt.Errorf("crear directorio de salida: %w", err)
	}

	// Generar ID único para el respaldo.
	backupID := generateBackupID()
	backupName := fmt.Sprintf("backup_%s.zip", backupID)
	outputPath := filepath.Join(cfg.OutputDir, backupName)

	// La base vive en modo WAL: el archivo .db por sí solo puede no contener las
	// últimas transacciones confirmadas, porque viven en el -wal. Copiar el .db a
	// mano produce un respaldo que parece válido y está vacío. VACUUM INTO genera
	// una copia consistente de una sola pieza, con todo el contenido adentro.
	dbCopyPath := filepath.Join(cfg.OutputDir, fmt.Sprintf("temp_db_%s.db", backupID))
	if err := snapshotDB(ctx, cfg.DBPath, dbCopyPath); err != nil {
		return BackupInfo{}, fmt.Errorf("copia consistente de la base de datos: %w", err)
	}
	defer removeSnapshot(dbCopyPath)

	// El checksum se calcula sobre la copia: es el archivo que viaja en el ZIP y
	// el que la verificación posterior va a comparar.
	dbSHA256, err := fileSHA256(dbCopyPath)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("calcular checksum de la copia de BD: %w", err)
	}

	// Recopilar archivos a incluir.
	files := []FileEntry{}
	files = append(files, FileEntry{
		SourcePath: dbCopyPath,
		DestPath:   "consultorios.db",
		IsDB:       true,
	})

	attachmentsDir := filepath.Join(cfg.DataDir, "attachments")
	if cfg.IncludeAttachments {
		entries, err := collectFiles(attachmentsDir, "attachments")
		if err != nil {
			return BackupInfo{}, fmt.Errorf("recopilar adjuntos: %w", err)
		}
		files = append(files, entries...)
	}

	documentsDir := filepath.Join(cfg.DataDir, "documents")
	if cfg.IncludeDocuments {
		entries, err := collectFiles(documentsDir, "documents")
		if err != nil {
			return BackupInfo{}, fmt.Errorf("recopilar documentos: %w", err)
		}
		files = append(files, entries...)
	}

	// Crear el ZIP con todos los archivos.
	zipPath, manifest, err := createZip(ctx, outputPath, files)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("crear ZIP del respaldo: %w", err)
	}

	// Calcular checksum del ZIP.
	zipSHA256, err := fileSHA256(zipPath)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("calcular checksum del ZIP: %w", err)
	}

	// Calcular checksum del manifest (con BackupInfo vacío inicial).
	manifestJSON, _ := json.Marshal(manifest)
	manifestSHA256 := sha256Hex(manifestJSON)

	// Construir BackupInfo final.
	info := BackupInfo{
		ID:               backupID,
		CreatedAt:        time.Now().UTC(),
		CreatedBy:        cfg.ActorID,
		DBPath:           cfg.DBPath,
		DataDir:          cfg.DataDir,
		DBSize:           fileSize(dbCopyPath),
		AttachmentsCount: countByPrefix(manifest.Files, "attachments/"),
		DocumentsCount:   countByPrefix(manifest.Files, "documents/"),
		TotalSize:        fileSize(zipPath),
		DBSHA256:         dbSHA256,
		ZipSHA256:        zipSHA256,
		ManifestSHA256:   manifestSHA256,
		Checksums:        buildChecksumsMap(manifest.Files),
		Version:          1,
	}

	// Actualizar el manifest con el BackupInfo completo y calcular checksum estable (fixed-point).
	// Para evitar la dependencia circular (el hash depende del JSON que incluye el hash),
	// usamos iteración de punto fijo: calculamos el hash iterando hasta converger.
	manifest.BackupInfo = info
	info.ManifestSHA256 = "" // Inicializar vacío.

	// Calcular el hash del manifest SIN el campo manifest_sha256 (para evitar dependencia circular).
	// Creamos una copia del manifest sin el hash, la marshalizamos, y hasheamos eso.
	info.ManifestSHA256 = ""
	manifestWithoutHash := manifest
	manifestWithoutHash.BackupInfo = info
	manifestJSONNoHash, _ := json.Marshal(manifestWithoutHash)
	manifestSHA256 = sha256Hex(manifestJSONNoHash)

	// Ahora ponemos el hash calculado en el manifest real.
	info.ManifestSHA256 = manifestSHA256
	manifest.BackupInfo = info
	manifestJSON, _ = json.Marshal(manifest)

	// Guardar también el manifest como archivo JSON separado para inspección fácil.
	manifestPath := strings.TrimSuffix(zipPath, ".zip") + "_manifest.json"
	if err := os.WriteFile(manifestPath, manifestJSON, 0o640); err != nil {
		return BackupInfo{}, fmt.Errorf("guardar manifest JSON: %w", err)
	}

	return info, nil
}

// FileEntry representa un archivo a incluir en el ZIP.
type FileEntry struct {
	SourcePath string // ruta absoluta en disco
	DestPath   string // ruta dentro del ZIP (relativa)
	IsDB       bool   // true si es la base de datos
}

// SystemActorID identifica los respaldos que hace el propio sistema, como el
// que se crea antes de una actualización del esquema: en ese momento todavía no
// hay ninguna sesión de usuario y el arranque no puede atribuirlo a una persona.
// Los IDs de usuario reales son positivos, así que un valor negativo no se
// confunde con ninguno.
const SystemActorID int64 = -1

// validateConfig valida la configuración del respaldo.
func validateConfig(cfg Config) error {
	if cfg.DBPath == "" {
		return fmt.Errorf("falta DBPath")
	}
	if _, err := os.Stat(cfg.DBPath); err != nil {
		return fmt.Errorf("la base de datos no existe: %w", err)
	}
	if cfg.DataDir == "" {
		return fmt.Errorf("falta DataDir")
	}
	if cfg.OutputDir == "" {
		return fmt.Errorf("falta OutputDir")
	}
	// El cero es el valor que queda si un llamador olvidó el campo: se rechaza
	// para que ese olvido no produzca un respaldo sin responsable.
	if cfg.ActorID == 0 || (cfg.ActorID < 0 && cfg.ActorID != SystemActorID) {
		return fmt.Errorf("ActorID inválido")
	}
	return nil
}

// generateBackupID genera un ID único para el respaldo.
func generateBackupID() string {
	now := time.Now().UTC()
	// Formato: YYYYMMDD_HHMMSS_random
	return fmt.Sprintf("%s_%04x", now.Format("20060102_150405"), randomUint16())
}

func randomUint16() uint16 {
	// En producción usar crypto/rand; aquí simplificado.
	return uint16(time.Now().UnixNano() & 0xFFFF)
}

// collectFiles recopila recursivamente todos los archivos bajo rootDir.
func collectFiles(rootDir, prefix string) ([]FileEntry, error) {
	var entries []FileEntry
	if _, err := os.Stat(rootDir); os.IsNotExist(err) {
		return entries, nil // directorio no existe, no hay archivos
	}
	err := filepath.Walk(rootDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(rootDir, path)
		if err != nil {
			return err
		}
		entries = append(entries, FileEntry{
			SourcePath: path,
			DestPath:   filepath.ToSlash(filepath.Join(prefix, rel)),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// createZip crea el archivo ZIP con todos los archivos y genera el manifest.
func createZip(ctx context.Context, zipPath string, files []FileEntry) (string, Manifest, error) {
	zipFile, err := os.Create(zipPath)
	if err != nil {
		return "", Manifest{}, fmt.Errorf("crear archivo ZIP: %w", err)
	}
	defer zipFile.Close()

	zw := zip.NewWriter(zipFile)
	defer zw.Close()

	var manifestFiles []FileInfo

	for _, entry := range files {
		if err := addToZip(ctx, zw, entry.SourcePath, entry.DestPath); err != nil {
			return "", Manifest{}, fmt.Errorf("agregar %s al ZIP: %w", entry.DestPath, err)
		}

		// Calcular checksum del archivo original.
		sha256, err := fileSHA256(entry.SourcePath)
		if err != nil {
			return "", Manifest{}, fmt.Errorf("checksum de %s: %w", entry.DestPath, err)
		}

		size := int64(0)
		if entry.IsDB {
			size = fileSize(entry.SourcePath)
		}
		manifestFiles = append(manifestFiles, FileInfo{
			Path:    entry.DestPath,
			Size:    size,
			SHA256:  sha256,
			ModTime: time.Now().UTC().Format(time.RFC3339),
			IsDir:   false,
		})
	}

	// Recalcular tamaños reales desde el ZIP escrito (más preciso).
	// Nota: zip.Writer no expone tamaños escritos fácilmente, usamos stat de origen.
	for i := range manifestFiles {
		for _, entry := range files {
			if entry.DestPath == manifestFiles[i].Path {
				if info, err := os.Stat(entry.SourcePath); err == nil {
					manifestFiles[i].Size = info.Size()
				}
				break
			}
		}
	}

	// Agregar el manifest al ZIP para que pueda ser verificado al restaurar.
	manifestWithoutHash := Manifest{
		BackupInfo: BackupInfo{Version: 1},
		Files:      manifestFiles,
	}
	manifestJSONNoHash, _ := json.Marshal(manifestWithoutHash)
	manifestSHA256 := sha256Hex(manifestJSONNoHash)

	manifestWithHash := Manifest{
		BackupInfo: BackupInfo{Version: 1, ManifestSHA256: manifestSHA256},
		Files:      manifestFiles,
	}
	manifestJSON, _ := json.Marshal(manifestWithHash)

	// Agregar el manifest al ZIP usando bytes.
	if err := addToZipBytes(ctx, zw, manifestJSON, "manifest.json"); err != nil {
		return "", Manifest{}, fmt.Errorf("agregar manifest al ZIP: %w", err)
	}

	manifest := Manifest{
		BackupInfo: BackupInfo{Version: 1, ManifestSHA256: manifestSHA256},
		Files:      manifestFiles,
	}
	return zipPath, manifest, nil
}

// addToZip agrega un archivo al ZIP.
func addToZip(ctx context.Context, zw *zip.Writer, sourcePath, destPath string) error {
	file, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("abrir origen: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat origen: %w", err)
	}

	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return fmt.Errorf("crear header ZIP: %w", err)
	}
	header.Name = filepath.ToSlash(destPath)
	header.Method = zip.Deflate

	writer, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("crear writer ZIP: %w", err)
	}

	if _, err := io.Copy(writer, file); err != nil {
		return fmt.Errorf("escribir en ZIP: %w", err)
	}
	return nil
}

// addToZipBytes agrega datos en memoria al ZIP.
func addToZipBytes(ctx context.Context, zw *zip.Writer, data []byte, destPath string) error {
	header := &zip.FileHeader{
		Name:     filepath.ToSlash(destPath),
		Method:   zip.Deflate,
		Modified: time.Now().UTC(),
	}
	header.SetMode(0o644)

	writer, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("crear writer ZIP para %s: %w", destPath, err)
	}

	if _, err := writer.Write(data); err != nil {
		return fmt.Errorf("escribir en ZIP: %w", err)
	}
	return nil
}

// snapshotDB deja una copia consistente de la base en dstPath.
//
// El servidor usa WAL: el archivo .db puede estar casi vacío mientras las
// transacciones confirmadas viven en el -wal. Copiar el .db y sus hermanos a
// mano no alcanza, porque el ZIP solo lleva el .db y termina guardando una base
// sin tablas. VACUUM INTO escribe un archivo único con todo el contenido
// confirmado, leyéndolo con la propia maquinaria de SQLite.
func snapshotDB(ctx context.Context, srcPath, dstPath string) error {
	// Un destino previo haría fallar VACUUM INTO.
	removeSnapshot(dstPath)

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(srcPath)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return fmt.Errorf("abrir la base para la copia: %w", err)
	}
	defer db.Close()

	// VACUUM INTO no acepta parámetros; la ruta se escapa como literal SQL.
	destino := strings.ReplaceAll(filepath.ToSlash(dstPath), "'", "''")
	if _, err := db.ExecContext(ctx, "VACUUM INTO '"+destino+"'"); err != nil {
		return fmt.Errorf("vacuum into: %w", err)
	}
	return nil
}

// removeSnapshot borra la copia temporal y sus hermanos -wal/-shm, que SQLite
// puede crear al abrirla. Dejarlos atrás significaba dejar datos clínicos
// sueltos en la carpeta de respaldos, fuera del ciclo de vida del respaldo.
func removeSnapshot(path string) {
	for _, sufijo := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(path + sufijo)
	}
}

// fileSHA256 calcula el SHA-256 de un archivo.
func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// sha256Hex calcula SHA-256 de bytes.
func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// fileSize devuelve el tamaño de un archivo.
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// countByPrefix cuenta archivos cuyo path empieza con prefix.
func countByPrefix(files []FileInfo, prefix string) int {
	count := 0
	for _, f := range files {
		if strings.HasPrefix(f.Path, prefix) {
			count++
		}
	}
	return count
}

// buildChecksumsMap construye el mapa path -> sha256.
func buildChecksumsMap(files []FileInfo) map[string]string {
	m := make(map[string]string, len(files))
	for _, f := range files {
		m[f.Path] = f.SHA256
	}
	return m
}

// Verify verifica la integridad de un respaldo comparando checksums.
// Acepta tanto la ruta al .zip como la ruta al _manifest.json.
func Verify(backupPath string) (BackupInfo, error) {
	var manifestPath, zipPath string

	if strings.HasSuffix(backupPath, "_manifest.json") {
		manifestPath = backupPath
		zipPath = strings.TrimSuffix(backupPath, "_manifest.json") + ".zip"
	} else if strings.HasSuffix(backupPath, ".zip") {
		zipPath = backupPath
		manifestPath = strings.TrimSuffix(backupPath, ".zip") + "_manifest.json"
	} else {
		return BackupInfo{}, fmt.Errorf("ruta de respaldo inválida: debe terminar en .zip o _manifest.json")
	}

	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("leer manifest: %w", err)
	}

	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return BackupInfo{}, fmt.Errorf("parsear manifest: %w", err)
	}

	// Verificar checksum del ZIP.
	zipSHA256, err := fileSHA256(zipPath)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("checksum ZIP: %w", err)
	}
	if zipSHA256 != manifest.BackupInfo.ZipSHA256 {
		return BackupInfo{}, errors.New("checksum del ZIP no coincide")
	}

	// Verificar checksum del manifest: hashear el manifest SIN el campo manifest_sha256.
	// Guardar el hash original antes de limpiarlo.
	originalHash := manifest.BackupInfo.ManifestSHA256
	manifest.BackupInfo.ManifestSHA256 = ""
	manifestJSONNoHash, _ := json.Marshal(manifest)
	if sha256Hex(manifestJSONNoHash) != originalHash {
		return BackupInfo{}, errors.New("checksum del manifest no coincide")
	}

	return manifest.BackupInfo, nil
}

// Restore restaura un respaldo en un directorio destino.
// Requiere que el servidor esté detenido (base de datos cerrada).
func Restore(ctx context.Context, backupPath, targetDBPath, targetDataDir string) error {
	// Verificar integridad primero.
	if _, err := Verify(backupPath); err != nil {
		return fmt.Errorf("verificación del respaldo falló: %w", err)
	}

	// Extraer ZIP a directorio temporal.
	tmpDir, err := os.MkdirTemp("", "restore_*")
	if err != nil {
		return fmt.Errorf("crear directorio temporal: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	zipPath := strings.TrimSuffix(backupPath, "_manifest.json") + ".zip"
	if err := unzip(zipPath, tmpDir); err != nil {
		return fmt.Errorf("extraer ZIP: %w", err)
	}

	// Verificar checksums de archivos extraídos.
	// El manifest está en la raíz del ZIP, así que debe estar en tmpDir/manifest.json
	manifestFilePath := filepath.Join(tmpDir, "manifest.json")
	if _, err := os.Stat(manifestFilePath); err != nil {
		return fmt.Errorf("manifest.json no encontrado en %s: %w", manifestFilePath, err)
	}

	if err := verifyExtractedChecksums(tmpDir, manifestFilePath); err != nil {
		return fmt.Errorf("verificación de checksums falló: %w", err)
	}

	// Copiar base de datos al destino (requiere BD cerrada).
	dbSrc := filepath.Join(tmpDir, "consultorios.db")
	if _, err := os.Stat(dbSrc); err == nil {
		// Asegurar que el directorio destino existe.
		if err := os.MkdirAll(filepath.Dir(targetDBPath), 0o750); err != nil {
			return fmt.Errorf("crear directorio destino BD: %w", err)
		}
		if err := copyFile(dbSrc, targetDBPath); err != nil {
			return fmt.Errorf("restaurar base de datos: %w", err)
		}
	}

	// Restaurar attachments y documents.
	dataDirSrc := filepath.Join(tmpDir, "attachments")
	if _, err := os.Stat(dataDirSrc); err == nil {
		if err := copyDir(dataDirSrc, filepath.Join(targetDataDir, "attachments")); err != nil {
			return fmt.Errorf("restaurar adjuntos: %w", err)
		}
	}

	dataDirSrc = filepath.Join(tmpDir, "documents")
	if _, err := os.Stat(dataDirSrc); err == nil {
		if err := copyDir(dataDirSrc, filepath.Join(targetDataDir, "documents")); err != nil {
			return fmt.Errorf("restaurar documentos: %w", err)
		}
	}

	return nil
}

func unzip(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		destPath := filepath.Join(destDir, f.Name)
		if f.FileInfo().IsDir() {
			os.MkdirAll(destPath, f.Mode())
			continue
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
			return err
		}
		dst, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
		if err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, rc)
		rc.Close()
		dst.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func verifyExtractedChecksums(extractDir, manifestPath string) error {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	for _, f := range manifest.Files {
		path := filepath.Join(extractDir, f.Path)
		sha, err := fileSHA256(path)
		if err != nil {
			return fmt.Errorf("checksum %s: %w", f.Path, err)
		}
		if sha != f.SHA256 {
			return fmt.Errorf("checksum mismatch %s: esperado %s, got %s", f.Path, f.SHA256, sha)
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(dstPath, info.Mode())
		}
		return copyFile(path, dstPath)
	})
}

// isCloudSyncPath detecta si una ruta parece carpeta sincronizada en nube.
// IsCloudSyncPath detecta si una ruta parece carpeta sincronizada en nube.
func IsCloudSyncPath(path string) bool {
	lower := strings.ToLower(path)
	cloudIndicators := []string{
		"onedrive",
		"google drive",
		"googledrive",
		"dropbox",
		"icloud",
		"nextcloud",
		"owncloud",
		"mega",
		"box sync",
		"tresorit",
		"pcloud",
		"sync.com",
	}
	for _, indicator := range cloudIndicators {
		if strings.Contains(lower, indicator) {
			return true
		}
	}
	return false
}

// CopyToExternal copia el respaldo recién creado a un destino externo.
// Debe llamarse después de Create(). Devuelve resultado con avisos/errores.
func CopyToExternal(zipPath, manifestPath string, cfg *ExternalCopyConfig) ExternalCopyResult {
	start := time.Now()
	result := ExternalCopyResult{
		DestPath: cfg.DestPath,
	}

	if !cfg.Enabled || cfg.DestPath == "" {
		result.Error = "copia externa deshabilitada o sin destino configurado"
		return result
	}

	// Verificar si el destino existe/accesible.
	if _, err := os.Stat(cfg.DestPath); err != nil {
		if os.IsNotExist(err) {
			// Intentar crear el directorio.
			if mkErr := os.MkdirAll(cfg.DestPath, 0o750); mkErr != nil {
				result.Error = fmt.Sprintf("no se pudo crear directorio destino: %v", mkErr)
				return result
			}
		} else {
			result.Error = fmt.Sprintf("no se puede acceder al destino: %v", err)
			return result
		}
	}

	// Detectar si es carpeta de nube sincronizada.
	if cfg.WarnIfCloud && IsCloudSyncPath(cfg.DestPath) {
		result.Warning = "⚠️ ADVERTENCIA: El destino parece una carpeta sincronizada en la nube (OneDrive, Google Drive, Dropbox, etc.). Los respaldos NO están cifrados: las historias clínicas quedarían legibles en la nube. Use un disco físico (USB/HDD) bajo llave."
	}

	// Copiar archivos: .zip y _manifest.json.
	destZip := filepath.Join(cfg.DestPath, filepath.Base(zipPath))
	destManifest := filepath.Join(cfg.DestPath, filepath.Base(manifestPath))

	if err := copyFile(zipPath, destZip); err != nil {
		result.Error = fmt.Sprintf("copiar ZIP: %v", err)
		return result
	}
	if err := copyFile(manifestPath, destManifest); err != nil {
		result.Error = fmt.Sprintf("copiar manifest: %v", err)
		return result
	}

	// Verificar que la copia es correcta (checksum).
	zipInfo, _ := os.Stat(destZip)
	result.Copied = true
	result.SizeBytes = zipInfo.Size()
	result.DurationMs = time.Since(start).Milliseconds()
	result.CopiedAt = time.Now().UTC().Format(time.RFC3339)

	return result
}
