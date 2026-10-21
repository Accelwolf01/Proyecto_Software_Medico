package historycopy

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/go-pdf/fpdf"
)

// historyPDF reúne todo lo que aparece en la copia. El renderizador no consulta
// la base ni el reloj: recibe el contenido ya congelado.
type historyPDF struct {
	PatientName       string
	PatientDocument   string
	BirthDate         string
	Scope             string
	FromDate          string
	ToDate            string
	GeneratedAt       time.Time
	DeliveredByName   string
	RecipientName     string
	RecipientRelation string
	LegalBasis        string
	Medium            string
	Records           []clinical.Record
	Allergies         []patients.Allergy
	Antecedents       []patients.HistoryEntry
	Attachments       []clinical.Attachment
	ProfessionalNames map[int64]string
	RecordsHash       string
}

const (
	pdfMarginLeft  = 20.0
	pdfMarginRight = 20.0
	pdfMarginTop   = 18.0
	pdfPageWidth   = 210.0 // A4, en milímetros
)

// renderHistoryPDF arma el PDF legible de la copia. Las fuentes base usan
// cp1252, que cubre el español completo; todo texto pasa por el traductor.
func renderHistoryPDF(in historyPDF) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(pdfMarginLeft, pdfMarginTop, pdfMarginRight)
	pdf.SetAutoPageBreak(true, 26)
	pdf.SetTitle("Copia de la historia clínica", true)
	pdf.SetAuthor(in.PatientName, true)
	pdf.SetCreator("Sistema de Consultorios", true)
	pdf.AliasNbPages("{nb}")

	translate := pdf.UnicodeTranslatorFromDescriptor("cp1252")
	tr := func(value string) string { return translate(value) }

	pdf.SetFooterFunc(func() {
		pdf.SetY(-18)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(0, 4, tr("Copia de la historia clínica · huella "+shortHash(in.RecordsHash)),
			"", 1, "L", false, 0, "")
		pdf.CellFormat(0, 4, tr(fmt.Sprintf("Página %d de {nb}", pdf.PageNo())),
			"", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()

	pdf.SetFont("Helvetica", "B", 16)
	pdf.CellFormat(0, 8, tr("Copia de la historia clínica"), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 10)
	pdf.SetTextColor(90, 90, 90)
	pdf.CellFormat(0, 5, tr("Ley 1581 de 2012, artículo 24.1"), "", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)

	y := pdf.GetY() + 1
	pdf.SetDrawColor(15, 110, 92)
	pdf.SetLineWidth(0.6)
	pdf.Line(pdfMarginLeft, y, pdfPageWidth-pdfMarginRight, y)
	pdf.SetLineWidth(0.2)
	pdf.SetY(y + 4)

	meta := []struct{ label, value string }{
		{"Paciente", in.PatientName},
		{"Documento", orDash(in.PatientDocument)},
		{"Nacimiento", formatBirthDate(in.BirthDate)},
		{"Alcance", scopeLabel(in)},
		{"Generada", in.GeneratedAt.Local().Format("02/01/2006 15:04")},
		{"Entrega", in.RecipientName + " (" + relationshipLabel(in.RecipientRelation) + ")"},
		{"Medio", mediumLabel(in.Medium)},
	}
	if in.LegalBasis != "" {
		meta = append(meta, struct{ label, value string }{"Base legal", legalBasisLabel(in.LegalBasis)})
	}
	if in.DeliveredByName != "" {
		meta = append(meta, struct{ label, value string }{"Entregada por", in.DeliveredByName})
	}
	for _, item := range meta {
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(34, 5, tr(item.label+":"), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 10)
		pdf.MultiCell(0, 5, tr(item.value), "", "L", false)
	}

	drawAntecedents(pdf, tr, in.Antecedents)
	drawAllergies(pdf, tr, in.Allergies)
	drawRecords(pdf, tr, in)
	drawSummary(pdf, tr, in)

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sectionTitle dibuja un título de sección y evita que quede solo al pie de la
// página.
func sectionTitle(pdf *fpdf.Fpdf, tr func(string) string, title string) {
	if pdf.GetY() > 245 {
		pdf.AddPage()
	}
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "B", 13)
	pdf.SetTextColor(15, 110, 92)
	pdf.MultiCell(0, 6, tr(title), "", "L", false)
	pdf.SetTextColor(0, 0, 0)
	pdf.Ln(1)
}

func drawAntecedents(pdf *fpdf.Fpdf, tr func(string) string, items []patients.HistoryEntry) {
	if len(items) == 0 {
		return
	}
	sectionTitle(pdf, tr, "Antecedentes")
	for _, entry := range items {
		pdf.SetFont("Helvetica", "B", 10)
		pdf.MultiCell(0, 5, tr(categoryLabel(entry.Category)+": "+entry.Description), "", "L", false)
		if entry.Detail != "" {
			pdf.SetFont("Helvetica", "", 9.5)
			pdf.MultiCell(0, 4.8, tr(entry.Detail), "", "L", false)
		}
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(90, 90, 90)
		pdf.MultiCell(0, 4.5, tr(resolutionLabel(entry.ResolvedAt, entry.ResolveReason)), "", "L", false)
		pdf.SetTextColor(0, 0, 0)
		pdf.Ln(1)
	}
}

func drawAllergies(pdf *fpdf.Fpdf, tr func(string) string, items []patients.Allergy) {
	if len(items) == 0 {
		return
	}
	sectionTitle(pdf, tr, "Alergias")
	for _, allergy := range items {
		line := allergy.Substance
		if allergy.Reaction != "" {
			line += " · " + allergy.Reaction
		}
		pdf.SetFont("Helvetica", "B", 10)
		pdf.MultiCell(0, 5, tr(line), "", "L", false)
		if allergy.Notes != "" {
			pdf.SetFont("Helvetica", "", 9.5)
			pdf.MultiCell(0, 4.8, tr(allergy.Notes), "", "L", false)
		}
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(90, 90, 90)
		pdf.MultiCell(0, 4.5, tr(resolutionLabel(allergy.ResolvedAt, allergy.ResolveReason)), "", "L", false)
		pdf.SetTextColor(0, 0, 0)
		pdf.Ln(1)
	}
}

func drawRecords(pdf *fpdf.Fpdf, tr func(string) string, in historyPDF) {
	sectionTitle(pdf, tr, "Atenciones")
	for _, record := range in.Records {
		if record.Kind == clinical.KindCorrection {
			drawCorrection(pdf, tr, record, in.ProfessionalNames)
		} else {
			drawEncounter(pdf, tr, record, in.ProfessionalNames)
		}
		drawAttachments(pdf, tr, in.Attachments, record.ID)
		pdf.Ln(2)
	}
}

func drawEncounter(pdf *fpdf.Fpdf, tr func(string) string, record clinical.Record, names map[int64]string) {
	pdf.SetFont("Helvetica", "B", 10.5)
	pdf.MultiCell(0, 5.4, tr("Atención del "+displayTime(record.CreatedAt)+" · "+professionalName(names, record.ProfessionalID)),
		"", "L", false)
	pdf.SetFont("Helvetica", "", 10)
	if strings.TrimSpace(record.Content) != "" {
		pdf.MultiCell(0, 5.2, tr(record.Content), "", "L", false)
	}
	hashLine(pdf, tr, record.EntryHash)
}

func drawCorrection(pdf *fpdf.Fpdf, tr func(string) string, record clinical.Record, names map[int64]string) {
	pdf.SetFont("Helvetica", "B", 10.5)
	pdf.MultiCell(0, 5.4, tr(fmt.Sprintf("Aclaración del %s · %s (sobre el registro %d)",
		displayTime(record.CreatedAt), professionalName(names, record.ProfessionalID), record.CorrectsRecordID)),
		"", "L", false)
	pdf.SetFont("Helvetica", "", 10)
	fields := []struct{ label, value string }{
		{"Qué decía", record.PreviousText},
		{"Qué debía decir", record.CorrectedText},
		{"Motivo", record.Reason},
	}
	for _, field := range fields {
		if strings.TrimSpace(field.value) == "" {
			continue
		}
		pdf.SetFont("Helvetica", "B", 9.5)
		pdf.CellFormat(32, 5, tr(field.label+":"), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 9.5)
		pdf.MultiCell(0, 5, tr(field.value), "", "L", false)
	}
	hashLine(pdf, tr, record.EntryHash)
}

func drawAttachments(pdf *fpdf.Fpdf, tr func(string) string, items []clinical.Attachment, recordID int64) {
	first := true
	for _, attachment := range items {
		if attachment.RecordID != recordID {
			continue
		}
		if first {
			pdf.Ln(1)
			pdf.SetFont("Helvetica", "B", 9)
			pdf.SetTextColor(90, 90, 90)
			pdf.MultiCell(0, 4.6, tr("Adjuntos"), "", "L", false)
			pdf.SetTextColor(0, 0, 0)
			first = false
		}
		pdf.SetFont("Helvetica", "", 9)
		pdf.MultiCell(0, 4.6, tr(fmt.Sprintf("%s (%s, %s) · huella %s",
			attachment.Filename, attachment.MediaType, humanSize(attachment.SizeBytes), shortHash(attachment.SHA256))),
			"", "L", false)
	}
}

func drawSummary(pdf *fpdf.Fpdf, tr func(string) string, in historyPDF) {
	sectionTitle(pdf, tr, "Resumen de la copia")
	pdf.SetFont("Helvetica", "", 10)
	pdf.MultiCell(0, 5, tr(fmt.Sprintf("Atenciones entregadas: %d · Adjuntos: %d", len(in.Records), len(in.Attachments))),
		"", "L", false)
	pdf.MultiCell(0, 5, tr("El archivo ZIP entregado contiene este PDF y los adjuntos originales."), "", "L", false)
	pdf.SetFont("Helvetica", "", 8.5)
	pdf.SetTextColor(90, 90, 90)
	pdf.MultiCell(0, 4.4, tr("Huella del contenido clínico: "+in.RecordsHash), "", "L", false)
	pdf.SetTextColor(0, 0, 0)
}

func hashLine(pdf *fpdf.Fpdf, tr func(string) string, hash string) {
	if hash == "" {
		return
	}
	pdf.SetFont("Helvetica", "", 8.5)
	pdf.SetTextColor(90, 90, 90)
	pdf.MultiCell(0, 4.2, tr("Huella del registro: "+hash), "", "L", false)
	pdf.SetTextColor(0, 0, 0)
}

// --- etiquetas ---

func scopeLabel(in historyPDF) string {
	if in.Scope == ScopePartial {
		return "Del " + displayDate(in.FromDate) + " al " + displayDate(in.ToDate)
	}
	return "Historia completa"
}

func categoryLabel(category string) string {
	switch category {
	case patients.HistoryPersonal:
		return "Personal"
	case patients.HistoryFamiliar:
		return "Familiar"
	case patients.HistorySurgical:
		return "Quirúrgico"
	case patients.HistoryMedication:
		return "Medicación habitual"
	default:
		return category
	}
}

func resolutionLabel(resolvedAt time.Time, reason string) string {
	if resolvedAt.IsZero() {
		return "Vigente"
	}
	label := "Resuelto el " + resolvedAt.Local().Format("02/01/2006")
	if strings.TrimSpace(reason) != "" {
		label += ": " + reason
	}
	return label
}

func relationshipLabel(relationship string) string {
	if relationship == RecipientRepresentative {
		return "representante"
	}
	return "titular"
}

func mediumLabel(medium string) string {
	if medium == MediumPrinted {
		return "impreso"
	}
	return "electrónico"
}

// legalBasisLabel nombra la calidad del causahabiente que pidió la copia. Una
// base desconocida se muestra tal cual: la constancia no debe perder el dato.
func legalBasisLabel(basis string) string {
	switch basis {
	case LegalSpouse:
		return "cónyuge"
	case LegalPermanentPartner:
		return "compañero permanente"
	case LegalHeir:
		return "heredero"
	case LegalFamily:
		return "familiar"
	}
	return basis
}

func professionalName(names map[int64]string, id int64) string {
	if name := names[id]; name != "" {
		return name
	}
	if id > 0 {
		return fmt.Sprintf("Usuario %d", id)
	}
	return "Sin profesional"
}

func displayTime(t time.Time) string {
	if t.IsZero() {
		return "sin fecha"
	}
	return t.Local().Format("02/01/2006 15:04")
}

// displayDate convierte AAAA-MM-DD en DD/MM/AAAA para el texto impreso.
func displayDate(value string) string {
	if t, err := time.Parse("2006-01-02", value); err == nil {
		return t.Format("02/01/2006")
	}
	return value
}

func formatBirthDate(value string) string {
	if value == "" {
		return "—"
	}
	return displayDate(value)
}

func humanSize(size int64) string {
	const (
		kib = 1 << 10
		mib = 1 << 20
	)
	switch {
	case size >= mib:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(mib))
	case size >= kib:
		return fmt.Sprintf("%.0f KB", float64(size)/float64(kib))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}

func shortHash(value string) string {
	if len(value) > 16 {
		return value[:16]
	}
	return value
}
