package historycopy

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

var fixedNow = time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)

type harness struct {
	ctx         context.Context
	db          *sql.DB
	service     *Service
	patients    *patients.Service
	clinical    *clinical.Service
	attachments *clinical.AttachmentService
	dir         string
}

func newHarness(t *testing.T) harness {
	t.Helper()
	ctx := context.Background()
	dir := stableTestDir(t)
	db, err := store.Open(ctx, filepath.Join(dir, "history.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(); cleanupTestDir(t, dir) })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}

	writer := audit.NewWriter(db)
	fieldSvc := fields.NewService(db, writer)
	patientSvc := patients.NewService(db, fieldSvc, writer)
	clinicalSvc := clinical.NewService(db, writer)
	attachmentSvc := clinical.NewAttachmentService(db, dir, writer)
	service := NewService(db, dir, patientSvc, clinicalSvc, attachmentSvc, writer)
	service.now = func() time.Time { return fixedNow }

	return harness{
		ctx: ctx, db: db, service: service, patients: patientSvc,
		clinical: clinicalSvc, attachments: attachmentSvc, dir: dir,
	}
}

func (h harness) seedUser(t *testing.T, username, fullName string) int64 {
	t.Helper()
	res, err := h.db.ExecContext(h.ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, 'hash', ?, ?)",
		username, fullName, fixedNow.Format(time.RFC3339Nano), fixedNow.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("sembrar el usuario: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id del usuario: %v", err)
	}
	return id
}

func (h harness) seedPatient(t *testing.T, name, document string) patients.Patient {
	t.Helper()
	patient, err := h.patients.Create(h.ctx, 1, patients.Input{
		FullName:       name,
		DocumentType:   "CC",
		DocumentNumber: document,
		BirthDate:      "1990-05-04",
	})
	if err != nil {
		t.Fatalf("crear el paciente: %v", err)
	}
	return patient
}

func TestSelectRecordsKeepsOnlySignedAndClosesPairs(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 1, d, 12, 0, 0, 0, time.UTC) }
	records := []clinical.Record{
		{ID: 1, Kind: clinical.KindEncounter, CreatedAt: day(2), SignedAt: day(2)},
		{ID: 2, Kind: clinical.KindEncounter, CreatedAt: day(10), SignedAt: day(10)},
		{ID: 3, Kind: clinical.KindCorrection, CorrectsRecordID: 1, CreatedAt: day(15), SignedAt: day(15)},
		{ID: 4, Kind: clinical.KindEncounter, CreatedAt: day(20)}, // borrador
	}

	partial := selectRecords(records, ScopePartial, "2026-01-10", "2026-01-20", time.UTC)
	if ids := recordIDs(partial); !equalIDs(ids, []int64{1, 2, 3}) {
		t.Fatalf("el período debía incluir el original de la aclaración: %v", ids)
	}

	early := selectRecords(records, ScopePartial, "2026-01-01", "2026-01-05", time.UTC)
	if ids := recordIDs(early); !equalIDs(ids, []int64{1, 3}) {
		t.Fatalf("la aclaración debía viajar con su original: %v", ids)
	}

	total := selectRecords(records, ScopeTotal, "", "", time.UTC)
	if ids := recordIDs(total); !equalIDs(ids, []int64{1, 2, 3}) {
		t.Fatalf("la copia total no debe incluir borradores: %v", ids)
	}
}

// TestSelectRecordsUsesTheOfficeDay: el período se juzga por la fecha que el
// usuario ve en la ficha, no por el día en UTC. Una atención de las 23:44 del 20
// en un consultorio UTC-5 no debe caer en el 21.
func TestSelectRecordsUsesTheOfficeDay(t *testing.T) {
	office := time.FixedZone("UTC-5", -5*60*60)
	late := time.Date(2026, 10, 21, 4, 44, 0, 0, time.UTC)
	records := []clinical.Record{
		{ID: 1, Kind: clinical.KindEncounter, CreatedAt: late, SignedAt: late},
	}

	got := selectRecords(records, ScopePartial, "2026-10-20", "2026-10-20", office)
	if ids := recordIDs(got); !equalIDs(ids, []int64{1}) {
		t.Fatalf("la atención del 20 local quedó fuera del período: %v", ids)
	}
	next := selectRecords(records, ScopePartial, "2026-10-21", "2026-10-21", office)
	if len(next) != 0 {
		t.Fatalf("la atención no pertenece al 21 local: %v", recordIDs(next))
	}
}

func recordIDs(records []clinical.Record) []int64 {
	out := make([]int64, 0, len(records))
	for _, record := range records {
		out = append(out, record.ID)
	}
	return out
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestDeliverBuildsArchiveAndReceipt(t *testing.T) {
	h := newHarness(t)
	actor := h.seedUser(t, "ana", "Dra. Ana Ríos")
	patient := h.seedPatient(t, "Juana Pérez", "10203040")

	encounter, err := h.clinical.CreateEncounter(h.ctx, actor, clinical.EncounterInput{
		PatientID: patient.ID,
		Content:   "Consulta por dolor lumbar. Se indica reposo.",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := h.clinical.Sign(h.ctx, actor, encounter.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}
	if _, err := h.attachments.Attach(h.ctx, actor, encounter.ID, "laboratorio.pdf", "application/pdf",
		strings.NewReader("%PDF-1.4 laboratorio")); err != nil {
		t.Fatalf("adjuntar el laboratorio: %v", err)
	}

	delivery, err := h.service.Deliver(h.ctx, actor, Input{
		PatientID:             patient.ID,
		Scope:                 ScopeTotal,
		RecipientName:         "Juana Pérez",
		RecipientDocument:     "10203040",
		RecipientRelationship: RecipientTitular,
		Medium:                MediumElectronic,
		Notes:                 "Entrega en recepción",
	})
	if err != nil {
		t.Fatalf("entregar la copia: %v", err)
	}
	if delivery.RecordCount != 1 || delivery.AttachmentCount != 1 {
		t.Fatalf("conteos inesperados: %+v", delivery)
	}
	if delivery.ContentSize <= 0 || len(delivery.ContentSHA256) != 64 || len(delivery.RecordsHash) != 64 {
		t.Fatalf("huellas o tamaño inválidos: %+v", delivery)
	}
	if delivery.PatientName != "Juana Pérez" || delivery.PatientDocument != "CC 10203040" {
		t.Fatalf("la identidad del paciente no quedó congelada: %+v", delivery)
	}
	if !delivery.DeliveredAt.Equal(fixedNow) {
		t.Fatalf("el momento debe ser el del servidor: %v", delivery.DeliveredAt)
	}

	archive, err := zip.OpenReader(h.service.archivePath(delivery.ContentSHA256))
	if err != nil {
		t.Fatalf("abrir el ZIP entregado: %v", err)
	}
	defer func() { _ = archive.Close() }()
	names := make([]string, 0, len(archive.File))
	for _, file := range archive.File {
		names = append(names, file.Name)
	}
	if len(names) != 2 || names[0] != "historia-clinica.pdf" || !strings.HasPrefix(names[1], "adjuntos/") {
		t.Fatalf("contenido inesperado del ZIP: %v", names)
	}
	pdf, err := archive.File[0].Open()
	if err != nil {
		t.Fatalf("abrir el PDF: %v", err)
	}
	content, err := io.ReadAll(pdf)
	_ = pdf.Close()
	if err != nil {
		t.Fatalf("leer el PDF: %v", err)
	}
	if !bytes.HasPrefix(content, []byte("%PDF")) {
		t.Fatalf("el PDF no empieza con %%PDF: %q", content[:min(8, len(content))])
	}

	stored, file, size, err := h.service.OpenFile(h.ctx, delivery.ID)
	if err != nil {
		t.Fatalf("abrir la copia registrada: %v", err)
	}
	defer func() { _ = file.Close() }()
	if stored.ContentSHA256 != delivery.ContentSHA256 || size != delivery.ContentSize {
		t.Fatalf("la descarga no coincide con la constancia: %+v", stored)
	}

	items, err := h.service.Deliveries(h.ctx, patient.ID)
	if err != nil {
		t.Fatalf("listar las copias: %v", err)
	}
	if len(items) != 1 || items[0].ID != delivery.ID {
		t.Fatalf("se esperaba una constancia: %+v", items)
	}

	if _, err := h.db.ExecContext(h.ctx, "UPDATE history_deliveries SET notes = 'otra' WHERE id = ?", delivery.ID); err == nil {
		t.Fatal("la constancia no debería poder modificarse")
	}
	if _, err := h.db.ExecContext(h.ctx, "DELETE FROM history_deliveries WHERE id = ?", delivery.ID); err == nil {
		t.Fatal("la constancia no debería poder eliminarse")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestDeliverFreezesPatientIdentity(t *testing.T) {
	h := newHarness(t)
	actor := h.seedUser(t, "ana", "Dra. Ana Ríos")
	patient := h.seedPatient(t, "Juana Pérez", "10203040")
	encounter, err := h.clinical.CreateEncounter(h.ctx, actor, clinical.EncounterInput{
		PatientID: patient.ID, Content: "Atención.",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := h.clinical.Sign(h.ctx, actor, encounter.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	delivery, err := h.service.Deliver(h.ctx, actor, Input{
		PatientID:             patient.ID,
		Scope:                 ScopeTotal,
		RecipientName:         "Juana Pérez",
		RecipientRelationship: RecipientTitular,
		Medium:                MediumElectronic,
	})
	if err != nil {
		t.Fatalf("entregar la copia: %v", err)
	}

	if _, err := h.patients.Update(h.ctx, actor, patient.ID, patients.Input{
		FullName: "Juana Pérez de Gómez", DocumentType: "CC", DocumentNumber: "99999999",
	}); err != nil {
		t.Fatalf("actualizar la ficha: %v", err)
	}
	stored, err := h.service.Get(h.ctx, delivery.ID)
	if err != nil {
		t.Fatalf("leer la constancia: %v", err)
	}
	if stored.PatientName != "Juana Pérez" || stored.PatientDocument != "CC 10203040" {
		t.Fatalf("la constancia no debe reescribirse con la ficha nueva: %+v", stored)
	}
}

func TestDeliverRejectsOutOfRangePeriod(t *testing.T) {
	h := newHarness(t)
	actor := h.seedUser(t, "ana", "Dra. Ana Ríos")
	patient := h.seedPatient(t, "Juana Pérez", "10203040")
	encounter, err := h.clinical.CreateEncounter(h.ctx, actor, clinical.EncounterInput{
		PatientID: patient.ID, Content: "Atención.",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := h.clinical.Sign(h.ctx, actor, encounter.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	_, err = h.service.Deliver(h.ctx, actor, Input{
		PatientID:             patient.ID,
		Scope:                 ScopePartial,
		FromDate:              "2020-01-01",
		ToDate:                "2020-01-31",
		RecipientName:         "Juana Pérez",
		RecipientRelationship: RecipientTitular,
		Medium:                MediumElectronic,
	})
	if !errors.Is(err, ErrNoHistory) {
		t.Fatalf("se esperaba ErrNoHistory, fue %v", err)
	}
}

func TestDeliverValidatesInput(t *testing.T) {
	h := newHarness(t)
	actor := h.seedUser(t, "ana", "Dra. Ana Ríos")
	patient := h.seedPatient(t, "Juana Pérez", "10203040")

	base := Input{
		PatientID:             patient.ID,
		Scope:                 ScopeTotal,
		RecipientName:         "Juana Pérez",
		RecipientRelationship: RecipientTitular,
		Medium:                MediumElectronic,
	}
	cases := []struct {
		name string
		edit func(*Input)
	}{
		{"alcance desconocido", func(in *Input) { in.Scope = "todo" }},
		{"fechas invertidas", func(in *Input) {
			in.Scope = ScopePartial
			in.FromDate, in.ToDate = "2026-10-20", "2026-10-01"
		}},
		{"fecha inválida", func(in *Input) {
			in.Scope = ScopePartial
			in.FromDate, in.ToDate = "20/10/2026", "2026-10-20"
		}},
		{"sin receptor", func(in *Input) { in.RecipientName = "  " }},
		{"calidad desconocida", func(in *Input) { in.RecipientRelationship = "vecino" }},
		{"medio desconocido", func(in *Input) { in.Medium = "fax" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.edit(&in)
			if _, err := h.service.Deliver(h.ctx, actor, in); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("se esperaba ErrInvalidInput, fue %v", err)
			}
		})
	}
}

func TestDeliverRejectsUnknownPatient(t *testing.T) {
	h := newHarness(t)
	actor := h.seedUser(t, "ana", "Dra. Ana Ríos")
	_, err := h.service.Deliver(h.ctx, actor, Input{
		PatientID:             9999,
		Scope:                 ScopeTotal,
		RecipientName:         "Nadie",
		RecipientRelationship: RecipientTitular,
		Medium:                MediumElectronic,
	})
	if !errors.Is(err, patients.ErrPatientNotFound) {
		t.Fatalf("se esperaba ErrPatientNotFound, fue %v", err)
	}
}

func TestContentHashMatchesArchive(t *testing.T) {
	h := newHarness(t)
	actor := h.seedUser(t, "ana", "Dra. Ana Ríos")
	patient := h.seedPatient(t, "Juana Pérez", "10203040")
	encounter, err := h.clinical.CreateEncounter(h.ctx, actor, clinical.EncounterInput{
		PatientID: patient.ID, Content: "Atención.",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := h.clinical.Sign(h.ctx, actor, encounter.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}
	delivery, err := h.service.Deliver(h.ctx, actor, Input{
		PatientID:             patient.ID,
		Scope:                 ScopeTotal,
		RecipientName:         "Juana Pérez",
		RecipientRelationship: RecipientTitular,
		Medium:                MediumElectronic,
	})
	if err != nil {
		t.Fatalf("entregar la copia: %v", err)
	}
	content, err := os.ReadFile(h.service.archivePath(delivery.ContentSHA256))
	if err != nil {
		t.Fatalf("leer el ZIP: %v", err)
	}
	sum := sha256.Sum256(content)
	if got := hex.EncodeToString(sum[:]); got != delivery.ContentSHA256 {
		t.Fatalf("la huella del archivo no coincide: %s != %s", got, delivery.ContentSHA256)
	}
}

// stableTestDir crea un directorio de trabajo para los tests fuera del sistema
// temporal. En Windows, t.TempDir() puede fallar al borrar archivos que el propio
// proceso retiene temporalmente; aquí se usa GOPATH/pkg/mod/t59-test y se elimina
// manualmente con reintento tolerante (no fatal).
func stableTestDir(t *testing.T) string {
	t.Helper()
	root := os.Getenv("T59_TEST_ROOT")
	if root == "" {
		root = filepath.Join(os.Getenv("USERPROFILE"), "hc-test-root")
	}
	// Go 1.26 no crea directorios intermedios en MkdirTemp: usa GetFileAttributesEx,
	// que falla cuando el padre no existe. Se crea el árbol manualmente primero.
	if err := os.Mkdir(root, 0755); err != nil && !os.IsExist(err) {
		t.Fatalf("crear la raíz del directorio de prueba: %v", err)
	}
	dir, err := os.MkdirTemp(root, "hc-")
	if err != nil {
		t.Fatalf("crear el directorio de prueba: %v", err)
	}
	return dir
}

// cleanupTestDir elimina un directorio de prueba con reintento tolerante para dar
// tiempo a que Windows libere handles temporales. No es fatal si no pudo limpiar.
func cleanupTestDir(t *testing.T, dir string) {
	t.Helper()
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if rerr := os.RemoveAll(dir); rerr == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("no se pudo borrar %s en este intento: %v", dir, err)
}
