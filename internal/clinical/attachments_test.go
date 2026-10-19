package clinical

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
)

// newAttachmentHarness arma el servicio de adjuntos sobre la misma base migrada
// que usan las pruebas clínicas y un directorio de almacenamiento temporal.
func newAttachmentHarness(t *testing.T) (context.Context, *sql.DB, *Service, *AttachmentService, string) {
	t.Helper()
	ctx, db, records := newClinicalService(t)
	dir := t.TempDir()
	attachments := NewAttachmentService(db, dir, audit.NewWriter(db))
	attachments.now = func() time.Time { return fixedNow }
	return ctx, db, records, attachments, dir
}

// TestAttachStoresFileAndMetadata: un adjunto se guarda una sola vez en disco,
// direccionado por su SHA-256, y su fila de metadatos queda ligada a la atención
// y al paciente. La lectura devuelve exactamente los mismos bytes.
func TestAttachStoresFileAndMetadata(t *testing.T) {
	ctx, db, records, attachments, dir := newAttachmentHarness(t)
	userID := seedUser(t, ctx, db, "ana")
	patientID := seedPatient(t, ctx, db, "Paciente Uno")

	rec, err := records.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "control"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	content := []byte("resultados de laboratorio: hemograma completo")
	got, err := attachments.Attach(ctx, userID, rec.ID, "  hemograma.pdf  ", "application/pdf", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("adjuntar el archivo: %v", err)
	}

	sum := sha256.Sum256(content)
	wantSHA := hex.EncodeToString(sum[:])
	if got.ID == 0 {
		t.Error("el adjunto quedó sin identificador")
	}
	if got.RecordID != rec.ID {
		t.Errorf("record_id = %d, se esperaba %d", got.RecordID, rec.ID)
	}
	if got.PatientID != patientID {
		t.Errorf("patient_id = %d, se esperaba %d", got.PatientID, patientID)
	}
	if got.Filename != "hemograma.pdf" {
		t.Errorf("filename = %q, se esperaba el nombre recortado", got.Filename)
	}
	if got.MediaType != "application/pdf" {
		t.Errorf("media_type = %q, se esperaba application/pdf", got.MediaType)
	}
	if got.SizeBytes != int64(len(content)) {
		t.Errorf("size_bytes = %d, se esperaban %d", got.SizeBytes, len(content))
	}
	if got.SHA256 != wantSHA {
		t.Errorf("sha256 = %q, se esperaba %q", got.SHA256, wantSHA)
	}
	if got.UploadedBy != userID {
		t.Errorf("uploaded_by = %d, se esperaba %d", got.UploadedBy, userID)
	}
	if !got.CreatedAt.Equal(fixedNow) {
		t.Errorf("created_at = %v, se esperaba el reloj del servidor %v", got.CreatedAt, fixedNow)
	}

	// La fila de metadatos está en la base con los mismos valores.
	var (
		recordID  int64
		patient   int64
		size      int64
		uploaded  int64
		filename  string
		mediaType string
		sha       string
		createdAt string
	)
	if err := db.QueryRowContext(ctx,
		`SELECT record_id, patient_id, filename, media_type, size_bytes, sha256, uploaded_by, created_at
		 FROM record_attachments WHERE id = ?`, got.ID).
		Scan(&recordID, &patient, &filename, &mediaType, &size, &sha, &uploaded, &createdAt); err != nil {
		t.Fatalf("leer los metadatos del adjunto: %v", err)
	}
	if recordID != rec.ID || patient != patientID || filename != "hemograma.pdf" ||
		mediaType != "application/pdf" || size != int64(len(content)) || sha != wantSHA ||
		uploaded != userID || createdAt != stamp(fixedNow) {
		t.Errorf("los metadatos guardados no coinciden: %d / %d / %q / %q / %d / %q / %d / %q",
			recordID, patient, filename, mediaType, size, sha, uploaded, createdAt)
	}

	// El archivo existe en la ruta direccionada por el hash y conserva los bytes.
	path := filepath.Join(dir, "attachments", wantSHA[:2], wantSHA)
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("leer el archivo guardado: %v", err)
	}
	if !bytes.Equal(stored, content) {
		t.Errorf("los bytes guardados no coinciden con los adjuntados")
	}

	// La lectura por id y la apertura devuelven el mismo contenido.
	byID, err := attachments.AttachmentByID(ctx, got.ID)
	if err != nil {
		t.Fatalf("leer el adjunto por id: %v", err)
	}
	if byID.SHA256 != wantSHA || byID.Filename != "hemograma.pdf" {
		t.Errorf("la lectura por id difiere del alta: %+v", byID)
	}
	loaded, reader, err := attachments.Open(ctx, got.ID)
	if err != nil {
		t.Fatalf("abrir el adjunto: %v", err)
	}
	opened, err := io.ReadAll(reader)
	if err != nil {
		_ = reader.Close()
		t.Fatalf("leer el adjunto abierto: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("cerrar el adjunto abierto: %v", err)
	}
	if loaded.ID != got.ID || loaded.SHA256 != wantSHA {
		t.Errorf("la apertura devolvió otros metadatos: %+v", loaded)
	}
	if !bytes.Equal(opened, content) {
		t.Errorf("Open devolvió bytes distintos de los adjuntados")
	}
}

// TestAttachmentsAreImmutable: la inmutabilidad no depende del servicio. La
// propia base rechaza editar o eliminar un adjunto registrado, y la fila queda
// intacta tras los intentos.
func TestAttachmentsAreImmutable(t *testing.T) {
	ctx, db, records, attachments, _ := newAttachmentHarness(t)
	userID := seedUser(t, ctx, db, "beto")
	patientID := seedPatient(t, ctx, db, "Paciente Dos")

	rec, err := records.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "control"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	att, err := attachments.Attach(ctx, userID, rec.ID, "radiografia.png", "image/png", bytes.NewReader([]byte("imagen")))
	if err != nil {
		t.Fatalf("adjuntar el archivo: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		"UPDATE record_attachments SET filename = 'alterado.png' WHERE id = ?", att.ID); err == nil {
		t.Error("un adjunto registrado permitió UPDATE")
	}
	if _, err := db.ExecContext(ctx,
		"DELETE FROM record_attachments WHERE id = ?", att.ID); err == nil {
		t.Error("un adjunto registrado permitió DELETE")
	}

	var filename, sha string
	if err := db.QueryRowContext(ctx,
		"SELECT filename, sha256 FROM record_attachments WHERE id = ?", att.ID).Scan(&filename, &sha); err != nil {
		t.Fatalf("la fila del adjunto desapareció: %v", err)
	}
	if filename != "radiografia.png" || sha != att.SHA256 {
		t.Errorf("la fila del adjunto cambió: %q / %q", filename, sha)
	}
}

// TestAttachRejectsUnknownRecord: un adjunto siempre cuelga de una atención
// existente; sin atención no se guarda nada.
func TestAttachRejectsUnknownRecord(t *testing.T) {
	ctx, _, _, attachments, _ := newAttachmentHarness(t)

	_, err := attachments.Attach(ctx, 1, 9999, "informe.pdf", "application/pdf", bytes.NewReader([]byte("x")))
	if !errors.Is(err, ErrUnknownRecord) {
		t.Fatalf("err = %v, se esperaba ErrUnknownRecord", err)
	}
}

// TestAttachRejectsEmptyContent: un adjunto vacío no se registra.
func TestAttachRejectsEmptyContent(t *testing.T) {
	ctx, db, records, attachments, _ := newAttachmentHarness(t)
	userID := seedUser(t, ctx, db, "carla")
	patientID := seedPatient(t, ctx, db, "Paciente Tres")

	rec, err := records.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "control"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	_, err = attachments.Attach(ctx, userID, rec.ID, "vacio.pdf", "application/pdf", bytes.NewReader(nil))
	if !errors.Is(err, ErrEmptyAttachment) {
		t.Fatalf("err = %v, se esperaba ErrEmptyAttachment", err)
	}
}

// TestAttachRejectsTooLargeContent: por encima del tope no se guarda el archivo
// ni la fila.
func TestAttachRejectsTooLargeContent(t *testing.T) {
	ctx, db, records, attachments, _ := newAttachmentHarness(t)
	userID := seedUser(t, ctx, db, "dora")
	patientID := seedPatient(t, ctx, db, "Paciente Cuatro")

	rec, err := records.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "control"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	content := make([]byte, int(maxAttachmentBytes)+1)
	_, err = attachments.Attach(ctx, userID, rec.ID, "enorme.bin", "", bytes.NewReader(content))
	if !errors.Is(err, ErrAttachmentTooLarge) {
		t.Fatalf("err = %v, se esperaba ErrAttachmentTooLarge", err)
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM record_attachments").Scan(&count); err != nil {
		t.Fatalf("contar los adjuntos: %v", err)
	}
	if count != 0 {
		t.Errorf("se guardaron %d adjuntos por encima del tope", count)
	}
}

// TestAttachDeduplicatesIdenticalContent: el mismo contenido se guarda una sola
// vez en disco, pero cada alta conserva sus propios metadatos.
func TestAttachDeduplicatesIdenticalContent(t *testing.T) {
	ctx, db, records, attachments, dir := newAttachmentHarness(t)
	userID := seedUser(t, ctx, db, "elena")
	patientID := seedPatient(t, ctx, db, "Paciente Cinco")

	rec, err := records.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "control"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	content := []byte("mismo resultado de laboratorio")
	first, err := attachments.Attach(ctx, userID, rec.ID, "informe.pdf", "application/pdf", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("adjuntar el primer archivo: %v", err)
	}
	second, err := attachments.Attach(ctx, userID, rec.ID, "copia.pdf", "application/pdf", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("adjuntar el segundo archivo: %v", err)
	}
	if first.SHA256 != second.SHA256 {
		t.Fatalf("el mismo contenido produjo hashes distintos: %q / %q", first.SHA256, second.SHA256)
	}
	if first.ID == second.ID {
		t.Error("las dos altas compartieron la misma fila de metadatos")
	}

	var count int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM record_attachments WHERE sha256 = ?", first.SHA256).Scan(&count); err != nil {
		t.Fatalf("contar los metadatos del mismo contenido: %v", err)
	}
	if count != 2 {
		t.Errorf("se esperaban 2 filas de metadatos, se obtuvieron %d", count)
	}

	entries, err := os.ReadDir(filepath.Join(dir, "attachments", first.SHA256[:2]))
	if err != nil {
		t.Fatalf("leer el directorio del contenido: %v", err)
	}
	files := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			files++
		}
	}
	if files != 1 {
		t.Errorf("se esperaba un solo archivo para el mismo contenido, se encontraron %d", files)
	}
}

// TestAttachmentsForRecordOrdering: los adjuntos de una atención se leen en
// orden de alta (created_at, id) y nunca se mezclan con los de otra atención.
func TestAttachmentsForRecordOrdering(t *testing.T) {
	ctx, db, records, attachments, _ := newAttachmentHarness(t)
	userID := seedUser(t, ctx, db, "fabio")
	patientID := seedPatient(t, ctx, db, "Paciente Seis")

	rec, err := records.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "control"})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	other, err := records.CreateEncounter(ctx, userID, EncounterInput{PatientID: patientID, Content: "otra"})
	if err != nil {
		t.Fatalf("crear la otra atención: %v", err)
	}
	if _, err := attachments.Attach(ctx, userID, other.ID, "ajeno.pdf", "", bytes.NewReader([]byte("ajeno"))); err != nil {
		t.Fatalf("adjuntar a la otra atención: %v", err)
	}

	// Se insertan a propósito fuera del orden temporal: la lectura debe ordenar
	// por created_at y, en empate, por id.
	stamps := []time.Time{
		fixedNow.Add(2 * time.Minute),
		fixedNow.Add(1 * time.Minute),
		fixedNow.Add(3 * time.Minute),
		fixedNow.Add(1 * time.Minute),
	}
	ids := make([]int64, 0, len(stamps))
	for i, at := range stamps {
		attachments.now = func() time.Time { return at }
		att, err := attachments.Attach(ctx, userID, rec.ID,
			fmt.Sprintf("archivo-%d.txt", i), "text/plain", bytes.NewReader([]byte(fmt.Sprintf("contenido %d", i))))
		if err != nil {
			t.Fatalf("adjuntar el archivo %d: %v", i, err)
		}
		ids = append(ids, att.ID)
	}

	list, err := attachments.AttachmentsForRecord(ctx, rec.ID)
	if err != nil {
		t.Fatalf("listar los adjuntos: %v", err)
	}
	if len(list) != len(stamps) {
		t.Fatalf("se esperaban %d adjuntos, se obtuvieron %d", len(stamps), len(list))
	}
	want := []int64{ids[1], ids[3], ids[0], ids[2]}
	for i, att := range list {
		if att.ID != want[i] {
			t.Errorf("posición %d: id = %d, se esperaba %d", i, att.ID, want[i])
		}
		if att.RecordID != rec.ID {
			t.Errorf("posición %d: record_id = %d, se esperaba %d", i, att.RecordID, rec.ID)
		}
	}
}
