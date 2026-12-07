package documents

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
)

func newIssuing(t *testing.T) (context.Context, *sql.DB, *Service, *IssuingService) {
	t.Helper()
	ctx, db, catalog := newService(t)
	issuing := NewIssuingService(db, t.TempDir(), NewFPDFRenderer(), audit.NewWriter(db), nil)
	issuing.now = func() time.Time { return fixedNow }
	return ctx, db, catalog, issuing
}

func seedPatient(t *testing.T, ctx context.Context, db *sql.DB, name, docType, docNumber string) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		`INSERT INTO patients (full_name, document_type, document_number, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		name, docType, docNumber, fixedNow.Format(time.RFC3339Nano), fixedNow.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("sembrar el paciente: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id del paciente: %v", err)
	}
	return id
}

func publishPrescription(t *testing.T, ctx context.Context, catalog *Service, actor int64, body string) Version {
	t.Helper()
	version, err := catalog.PublishVersion(ctx, actor, "prescription", VersionInput{
		Title: "Receta médica", Body: body, ChangeNote: "prueba",
	})
	if err != nil {
		t.Fatalf("publicar la plantilla: %v", err)
	}
	return version
}

func TestIssueResolvesPlaceholdersAndFreezesContent(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "123456")

	template := "Rp.\n\nMedicamentos: {{medicamentos}}\n\nIndicaciones: {{indicaciones}}\n\n" +
		"Paciente: {{paciente}} ({{paciente_documento}})."
	publishPrescription(t, ctx, catalog, actor, template)

	issued, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode:  "prescription",
		PatientID: patient,
		Values: map[string]string{
			"medicamentos": "Ibuprofeno 400 mg cada 8 horas",
			"indicaciones": "Tomar con alimentos",
		},
	})
	if err != nil {
		t.Fatalf("emitir el documento: %v", err)
	}

	if issued.Number != "REC-000001" || issued.Sequence != 1 {
		t.Errorf("numeración inesperada: %q (secuencia %d)", issued.Number, issued.Sequence)
	}
	if strings.Contains(issued.Body, "{{") {
		t.Errorf("el cuerpo conserva marcadores sin resolver: %q", issued.Body)
	}
	for _, want := range []string{"Juana Pérez", "CC 123456", "Ibuprofeno 400 mg"} {
		if !strings.Contains(issued.Body, want) {
			t.Errorf("el cuerpo no contiene %q: %q", want, issued.Body)
		}
	}
	if issued.TemplateVersion != 1 || issued.TemplateBodyHash == "" {
		t.Errorf("no quedó atada la versión de plantilla: %+v", issued)
	}
	if issued.ContentHash != contentHash(issued) {
		t.Error("el hash del contenido no se puede recalcular")
	}
	if issued.PatientName != "Juana Pérez" || issued.PatientDocument != "CC 123456" {
		t.Errorf("no se congeló la identidad del paciente: %+v", issued)
	}

	_, pdf, err := issuing.PDF(ctx, issued.ID)
	if err != nil {
		t.Fatalf("leer el PDF: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("el archivo no es un PDF: %q", string(pdf[:8]))
	}
	if issued.PDFSize != int64(len(pdf)) {
		t.Errorf("el tamaño guardado no coincide: %d contra %d", issued.PDFSize, len(pdf))
	}

	var details string
	if err := db.QueryRowContext(ctx,
		"SELECT details FROM audit_log WHERE action = 'document.issue' AND entity_id = ?",
		strconv.FormatInt(issued.ID, 10)).Scan(&details); err != nil {
		t.Fatalf("leer la auditoría de la emisión: %v", err)
	}
	if !strings.Contains(details, issued.Number) || !strings.Contains(details, issued.ContentHash) {
		t.Errorf("la auditoría no registra el número y la huella: %s", details)
	}
}

func TestIssueRejectsMissingValuesAndWritesNothing(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "1")

	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}\n{{indicaciones}}")

	_, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "prescription", PatientID: patient,
		Values: map[string]string{"medicamentos": "Ibuprofeno"},
	})
	if !errors.Is(err, ErrMissingValues) {
		t.Fatalf("se esperaba ErrMissingValues, se obtuvo %v", err)
	}
	if !strings.Contains(err.Error(), "indicaciones") {
		t.Errorf("el error no dice qué marcador falta: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issued_documents").Scan(&count); err != nil {
		t.Fatalf("contar los documentos: %v", err)
	}
	if count != 0 {
		t.Errorf("una emisión fallida dejó %d filas", count)
	}
}

func TestIssueRequiresPatientWhenTheTypeDemandsIt(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")

	_, err := issuing.Issue(ctx, actor, IssueInput{TypeCode: "prescription"})
	if !errors.Is(err, ErrPatientRequired) {
		t.Fatalf("se esperaba ErrPatientRequired, se obtuvo %v", err)
	}
}

func TestIssueRefusesDisabledType(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "1")
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")
	if _, err := catalog.SetTypeEnabled(ctx, actor, "prescription", false); err != nil {
		t.Fatalf("desactivar el tipo: %v", err)
	}

	_, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "prescription", PatientID: patient,
		Values: map[string]string{"medicamentos": "Ibuprofeno"},
	})
	if !errors.Is(err, ErrDocumentTypeDisabled) {
		t.Fatalf("se esperaba ErrDocumentTypeDisabled, se obtuvo %v", err)
	}
}

func TestIssuedDocumentCannotBeUpdatedOrDeleted(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "1")
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")
	issued, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "prescription", PatientID: patient,
		Values: map[string]string{"medicamentos": "Ibuprofeno"},
	})
	if err != nil {
		t.Fatalf("emitir: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		"UPDATE issued_documents SET body = 'otro' WHERE id = ?", issued.ID); err == nil {
		t.Error("la base aceptó editar un documento emitido")
	}
	if _, err := db.ExecContext(ctx,
		"DELETE FROM issued_documents WHERE id = ?", issued.ID); err == nil {
		t.Error("la base aceptó borrar un documento emitido")
	}
}

func TestPublishingANewVersionDoesNotChangeIssuedDocuments(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "1")
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")
	issued, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "prescription", PatientID: patient,
		Values: map[string]string{"medicamentos": "Ibuprofeno"},
	})
	if err != nil {
		t.Fatalf("emitir: %v", err)
	}

	if _, err := catalog.PublishVersion(ctx, actor, "prescription", VersionInput{
		Title: "Receta médica", Body: "Rp. {{medicamentos}}\n\nDuración: {{duracion}}", ChangeNote: "nueva",
	}); err != nil {
		t.Fatalf("publicar la versión nueva: %v", err)
	}

	again, err := issuing.Get(ctx, issued.ID)
	if err != nil {
		t.Fatalf("volver a leer el documento: %v", err)
	}
	if again.Body != issued.Body || again.ContentHash != issued.ContentHash {
		t.Error("el documento emitido cambió al publicar otra versión")
	}
	if again.TemplateVersion != 1 {
		t.Errorf("la versión congelada cambió a %d", again.TemplateVersion)
	}
	_, pdf, err := issuing.PDF(ctx, issued.ID)
	if err != nil {
		t.Fatalf("leer el PDF: %v", err)
	}
	if int64(len(pdf)) != issued.PDFSize {
		t.Error("el PDF emitido cambió al publicar otra versión")
	}
}

func TestConcurrentIssuesGetCorrelativeNumbers(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "1")
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")

	const writers = 8
	numbers := make([]string, writers)
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			issued, err := issuing.Issue(ctx, actor, IssueInput{
				TypeCode: "prescription", PatientID: patient,
				Values: map[string]string{"medicamentos": "Ibuprofeno " + strconv.Itoa(i)},
			})
			errs[i] = err
			numbers[i] = issued.Number
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("la emisión %d falló: %v", i, err)
		}
	}
	sort.Strings(numbers)
	for i, number := range numbers {
		want := "REC-" + strings.Repeat("0", 5) + strconv.Itoa(i+1)
		if number != want {
			t.Errorf("número %d: se esperaba %q, se obtuvo %q", i, want, number)
		}
	}
}

func TestPDFDetectsAnOutOfAppEdit(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "1")
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")
	issued, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "prescription", PatientID: patient,
		Values: map[string]string{"medicamentos": "Ibuprofeno"},
	})
	if err != nil {
		t.Fatalf("emitir: %v", err)
	}

	path := issuing.pdfPath(issued.PDFSHA256)
	if err := os.WriteFile(path, []byte("%PDF-1.4 alterado"), 0o640); err != nil {
		t.Fatalf("alterar el archivo: %v", err)
	}
	if _, _, err := issuing.PDF(ctx, issued.ID); !errors.Is(err, ErrDocumentFile) {
		t.Fatalf("se esperaba ErrDocumentFile, se obtuvo %v", err)
	}
}

func TestListFiltersByPatient(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	actor := seedUser(t, ctx, db, "Dra. Ana")
	one := seedPatient(t, ctx, db, "Juana Pérez", "CC", "1")
	two := seedPatient(t, ctx, db, "Carlos Ruiz", "CC", "2")
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")

	for _, patient := range []int64{one, two, one} {
		if _, err := issuing.Issue(ctx, actor, IssueInput{
			TypeCode: "prescription", PatientID: patient,
			Values: map[string]string{"medicamentos": "Ibuprofeno"},
		}); err != nil {
			t.Fatalf("emitir: %v", err)
		}
	}

	items, err := issuing.List(ctx, one)
	if err != nil {
		t.Fatalf("listar: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("se esperaban 2 documentos del paciente, hay %d", len(items))
	}
	for _, item := range items {
		if item.PatientID != one {
			t.Errorf("se coló un documento de otro paciente: %+v", item)
		}
	}
	if items[0].Number != "REC-000003" {
		t.Errorf("el orden no es del más nuevo al más viejo: %q", items[0].Number)
	}
}

// TestIssueAttachesConsentToRecord: un consentimiento emitido para una atención
// se guarda como adjunto de esa atención, con el mismo PDF y el vínculo al
// documento emitido.
func TestIssueAttachesConsentToRecord(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	writer := audit.NewWriter(db)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "123456")

	attachments := clinical.NewAttachmentService(db, t.TempDir(), writer)
	issuing.records = attachments
	records := clinical.NewService(db, writer)
	record, err := records.CreateEncounter(ctx, actor, clinical.EncounterInput{
		PatientID: patient, Content: "consulta de control",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}

	if _, err := catalog.PublishVersion(ctx, actor, "informed_consent", VersionInput{
		Title:      "Consentimiento informado",
		Body:       "Yo, {{paciente}}, autorizo el procedimiento.\n\nProfesional: {{profesional}}.",
		ChangeNote: "prueba",
	}); err != nil {
		t.Fatalf("publicar el consentimiento: %v", err)
	}

	issued, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "informed_consent", PatientID: patient, RecordID: record.ID,
	})
	if err != nil {
		t.Fatalf("emitir el consentimiento: %v", err)
	}
	if issued.Number != "CON-000001" {
		t.Errorf("número = %q, se esperaba CON-000001", issued.Number)
	}
	if issued.RecordID != record.ID {
		t.Errorf("record_id = %d, se esperaba %d", issued.RecordID, record.ID)
	}

	list, err := attachments.AttachmentsForRecord(ctx, record.ID)
	if err != nil {
		t.Fatalf("listar los adjuntos: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("la atención tiene %d adjuntos, se esperaba 1", len(list))
	}
	attachment := list[0]
	if attachment.Filename != "CON-000001.pdf" || attachment.MediaType != "application/pdf" {
		t.Errorf("adjunto inesperado: %+v", attachment)
	}
	if attachment.IssuedDocumentID != issued.ID {
		t.Errorf("issued_document_id = %d, se esperaba %d", attachment.IssuedDocumentID, issued.ID)
	}
	if attachment.SHA256 != issued.PDFSHA256 {
		t.Errorf("el adjunto no conserva el PDF emitido: %q contra %q", attachment.SHA256, issued.PDFSHA256)
	}

	_, content, err := attachments.Open(ctx, attachment.ID)
	if err != nil {
		t.Fatalf("abrir el adjunto: %v", err)
	}
	defer func() { _ = content.Close() }()
	stored, err := io.ReadAll(content)
	if err != nil {
		t.Fatalf("leer el adjunto: %v", err)
	}
	if !bytes.HasPrefix(stored, []byte("%PDF-")) {
		t.Errorf("el adjunto no es un PDF: %q", stored[:min(12, len(stored))])
	}

	got, err := issuing.Get(ctx, issued.ID)
	if err != nil {
		t.Fatalf("leer el documento: %v", err)
	}
	if got.RecordID != record.ID {
		t.Errorf("al releer, record_id = %d, se esperaba %d", got.RecordID, record.ID)
	}
}

// TestForRecordsGroupsAttachedDocuments agrupa por atención los documentos
// emitidos y adjuntos, sin repetir ids ni inventar entradas vacías.
func TestForRecordsGroupsAttachedDocuments(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	writer := audit.NewWriter(db)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")
	patient := seedPatient(t, ctx, db, "Juana Pérez", "CC", "123456")

	attachments := clinical.NewAttachmentService(db, t.TempDir(), writer)
	issuing.records = attachments
	records := clinical.NewService(db, writer)
	record, err := records.CreateEncounter(ctx, actor, clinical.EncounterInput{
		PatientID: patient, Content: "consulta con consentimiento",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	other, err := records.CreateEncounter(ctx, actor, clinical.EncounterInput{
		PatientID: patient, Content: "consulta sin documentos",
	})
	if err != nil {
		t.Fatalf("crear la segunda atención: %v", err)
	}
	if _, err := catalog.PublishVersion(ctx, actor, "informed_consent", VersionInput{
		Title:      "Consentimiento informado",
		Body:       "Yo, {{paciente}}, autorizo el procedimiento.",
		ChangeNote: "prueba",
	}); err != nil {
		t.Fatalf("publicar el consentimiento: %v", err)
	}
	issued, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "informed_consent", PatientID: patient, RecordID: record.ID,
	})
	if err != nil {
		t.Fatalf("emitir el consentimiento: %v", err)
	}

	grouped, err := issuing.ForRecords(ctx, []int64{record.ID, other.ID, 0, record.ID})
	if err != nil {
		t.Fatalf("consultar los documentos por atención: %v", err)
	}
	list := grouped[record.ID]
	if len(list) != 1 {
		t.Fatalf("la atención tiene %d documentos, se esperaba 1", len(list))
	}
	if list[0].Number != issued.Number || list[0].RecordID != record.ID {
		t.Errorf("documento inesperado: %+v", list[0])
	}
	if _, ok := grouped[other.ID]; ok {
		t.Errorf("la atención sin documentos no debería tener entrada: %+v", grouped[other.ID])
	}
	if _, ok := grouped[0]; ok {
		t.Errorf("el id cero no debería tener entrada")
	}

	empty, err := issuing.ForRecords(ctx, nil)
	if err != nil {
		t.Fatalf("consultar sin atenciones: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("sin atenciones se esperaba un mapa vacío: %+v", empty)
	}
}

// TestIssueRejectsInconsistentRecord: la atención manda sobre el paciente y no
// se emite nada cuando no existe o pertenece a otro paciente.
func TestIssueRejectsInconsistentRecord(t *testing.T) {
	ctx, db, catalog, issuing := newIssuing(t)
	writer := audit.NewWriter(db)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")
	one := seedPatient(t, ctx, db, "Juana Pérez", "CC", "123456")
	two := seedPatient(t, ctx, db, "Luis Gómez", "CC", "654321")

	attachments := clinical.NewAttachmentService(db, t.TempDir(), writer)
	issuing.records = attachments
	records := clinical.NewService(db, writer)
	record, err := records.CreateEncounter(ctx, actor, clinical.EncounterInput{
		PatientID: two, Content: "consulta de Luis",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	publishPrescription(t, ctx, catalog, actor, "Rp. {{medicamentos}}")

	if _, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "prescription", PatientID: one, RecordID: record.ID,
		Values: map[string]string{"medicamentos": "x"},
	}); !errors.Is(err, ErrInvalidDocument) {
		t.Errorf("paciente discordante: err = %v, se esperaba ErrInvalidDocument", err)
	}
	if _, err := issuing.Issue(ctx, actor, IssueInput{
		TypeCode: "prescription", PatientID: one, RecordID: 999999,
		Values: map[string]string{"medicamentos": "x"},
	}); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("atención inexistente: err = %v, se esperaba ErrRecordNotFound", err)
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issued_documents").Scan(&count); err != nil {
		t.Fatalf("contar documentos: %v", err)
	}
	if count != 0 {
		t.Errorf("quedaron %d documentos emitidos tras los rechazos", count)
	}
}
