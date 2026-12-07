package documents

import (
	"bytes"
	"fmt"

	"github.com/go-pdf/fpdf"
)

// FPDFRenderer arma el PDF de un documento con la biblioteca go-pdf/fpdf. Es
// puro Go: no necesita cgo ni un motor de navegador, y compila para Windows y
// Linux con el mismo código.
//
// Las fuentes base usan cp1252, que cubre el español completo. Todo texto pasa
// por el traductor antes de dibujarse.
type FPDFRenderer struct{}

// NewFPDFRenderer construye el renderizador.
func NewFPDFRenderer() *FPDFRenderer { return &FPDFRenderer{} }

const (
	pageMarginLeft  = 20.0
	pageMarginRight = 20.0
	pageMarginTop   = 18.0
	pageWidth       = 210.0 // A4, en milímetros
)

// Render dibuja el documento congelado. No consulta la base ni el reloj: todo lo
// que aparece en el papel viene en el RenderInput.
func (r *FPDFRenderer) Render(in RenderInput) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(pageMarginLeft, pageMarginTop, pageMarginRight)
	pdf.SetAutoPageBreak(true, 26)
	pdf.SetTitle(in.TypeName+" "+in.Number, true)
	pdf.SetAuthor(in.Professional, true)
	pdf.SetCreator("Sistema de Consultorios", true)
	pdf.AliasNbPages("{nb}")

	translate := pdf.UnicodeTranslatorFromDescriptor("cp1252")
	tr := func(value string) string { return translate(value) }

	pdf.SetFooterFunc(func() {
		pdf.SetY(-18)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(0, 4, tr(fmt.Sprintf("%s · plantilla v%d · huella %s",
			in.Number, in.TemplateVersion, shortHash(in.ContentHash))),
			"", 1, "L", false, 0, "")
		pdf.CellFormat(0, 4, tr(fmt.Sprintf("Página %d de {nb}", pdf.PageNo())),
			"", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()

	// Encabezado: nombre del tipo y número visible.
	pdf.SetFont("Helvetica", "B", 16)
	pdf.CellFormat(0, 8, tr(in.TypeName), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 10)
	pdf.SetTextColor(90, 90, 90)
	pdf.CellFormat(0, 5, tr("Número "+in.Number), "", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)

	y := pdf.GetY() + 1
	pdf.SetDrawColor(15, 110, 92)
	pdf.SetLineWidth(0.6)
	pdf.Line(pageMarginLeft, y, pageWidth-pageMarginRight, y)
	pdf.SetLineWidth(0.2)
	pdf.SetY(y + 4)

	// Datos del paciente y de la emisión, congelados al emitir.
	meta := []struct{ label, value string }{
		{"Paciente", orDash(in.PatientName)},
		{"Documento", orDash(in.PatientDocument)},
		{"Fecha", in.IssuedAt.Local().Format("02/01/2006 15:04")},
		{"Profesional", orDash(in.Professional)},
	}
	for _, item := range meta {
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(30, 5, tr(item.label+":"), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 10)
		pdf.MultiCell(0, 5, tr(item.value), "", "L", false)
	}

	pdf.Ln(3)
	pdf.SetFont("Helvetica", "B", 13)
	pdf.MultiCell(0, 6, tr(in.Title), "", "L", false)
	pdf.Ln(2)
	pdf.SetFont("Helvetica", "", 11)
	pdf.MultiCell(0, 5.8, tr(in.Body), "", "L", false)

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func orDash(value string) string {
	if value == "" {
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
