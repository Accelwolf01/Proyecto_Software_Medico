package server

import (
	"fmt"
	"io"
	"time"

	"github.com/go-pdf/fpdf"
)

// --- Reportes en PDF ---
//
// El PDF se arma con la misma biblioteca que los documentos de la historia
// clínica: es puro Go, no necesita navegador y sale igual en Windows y Linux.
// Lleva los mismos conteos que el CSV, nunca el contenido de una historia.
//
// El nombre del archivo lo pone el manejador; aquí solo se dibuja el documento.

const (
	reportPDFMarginLeft  = 18.0
	reportPDFMarginRight = 18.0
	reportPDFMarginTop   = 16.0
	// reportPDFContentWidth es el ancho útil de una A4 con estos márgenes.
	reportPDFContentWidth = 210.0 - reportPDFMarginLeft - reportPDFMarginRight
)

// reportPDFTitle nombra cada exportación con lo que el lector va a encontrar.
func reportPDFTitle(kind string) string {
	switch kind {
	case "patients":
		return "Pacientes por especialidad"
	case "appointments":
		return "Citas por estado"
	case "agenda":
		return "Detalle de la agenda"
	case "recall":
		return "Pacientes para llamar"
	case "clinical":
		return "Historia clínica"
	case "storage":
		return "Almacenamiento y respaldos"
	}
	return "Reporte del consultorio"
}

// reportPDFDay devuelve una fecha del reporte como día local del consultorio.
// El hasta llega exclusivo, así que se muestra el último día incluido.
func reportPDFDay(value string, exclusive bool) string {
	instant, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	if exclusive {
		instant = instant.Add(-time.Second)
	}
	return instant.UTC().Format("02/01/2006")
}

// reportPDFClip recorta un texto para que no invada la columna vecina. fpdf no
// parte las celdas de una tabla y un nombre largo correría sobre los números.
func reportPDFClip(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	if limit <= 1 {
		return string(runes[:limit])
	}
	return string(runes[:limit-1]) + "…"
}

// reportPDFTable dibuja un bloque con título y tabla. Sin filas se escribe el
// motivo del vacío en lugar de dejar un encabezado sin cuerpo.
func reportPDFTable(pdf *fpdf.Fpdf, tr func(string) string, title string,
	headers []string, widths []float64, rows [][]string, empty string) {
	pdf.Ln(3)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.SetTextColor(30, 30, 30)
	pdf.CellFormat(0, 7, tr(title), "", 1, "L", false, 0, "")

	if len(rows) == 0 {
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(0, 6, tr(empty), "", 1, "L", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
		return
	}

	pdf.SetFont("Helvetica", "B", 8)
	pdf.SetFillColor(238, 238, 238)
	pdf.SetTextColor(30, 30, 30)
	for index, header := range headers {
		align := "L"
		if index > 0 {
			align = "R"
		}
		pdf.CellFormat(widths[index], 6, tr(header), "B", 0, align, true, 0, "")
	}
	pdf.Ln(-1)

	pdf.SetFont("Helvetica", "", 8)
	for rowIndex, row := range rows {
		fill := rowIndex%2 == 1
		if fill {
			pdf.SetFillColor(248, 248, 248)
		}
		for index, cell := range row {
			align := "L"
			width := widths[index]
			if index > 0 {
				align = "R"
			}
			// El texto se recorta según el ancho de la columna: a 8 puntos, una
			// letra ocupa alrededor de 1.6 mm.
			limit := int(width/1.7) + 2
			pdf.CellFormat(width, 5.5, tr(reportPDFClip(cell, limit)), "B", 0, align, fill, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.SetTextColor(0, 0, 0)
}

// writeReportPDF dibuja la sección pedida. El tablero del período va siempre
// arriba: es el contexto que hace legible cualquier tabla que venga después.
func writeReportPDF(out io.Writer, kind string, payload reportPayload) error {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(reportPDFMarginLeft, reportPDFMarginTop, reportPDFMarginRight)
	pdf.SetAutoPageBreak(true, 20)
	pdf.SetTitle(reportPDFTitle(kind), true)
	pdf.SetCreator("Sistema de Consultorios", true)
	pdf.AliasNbPages("{nb}")

	translate := pdf.UnicodeTranslatorFromDescriptor("cp1252")
	tr := func(value string) string { return translate(value) }

	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(120, 120, 120)
		pdf.CellFormat(0, 4, tr(fmt.Sprintf("Sistema de Consultorios · página %d de {nb}", pdf.PageNo())),
			"", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()

	pdf.SetFont("Helvetica", "B", 16)
	pdf.SetTextColor(20, 20, 20)
	pdf.CellFormat(0, 8, tr(reportPDFTitle(kind)), "", 1, "L", false, 0, "")

	pdf.SetFont("Helvetica", "", 10)
	pdf.SetTextColor(90, 90, 90)
	pdf.CellFormat(0, 5, tr("Del "+reportPDFDay(payload.From, false)+" al "+reportPDFDay(payload.To, true)),
		"", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)

	if payload.Overview.Available {
		pdf.Ln(2)
		pdf.SetFont("Helvetica", "", 9)
		pdf.MultiCell(0, 5, tr(fmt.Sprintf(
			"Pacientes atendidos: %d · Citas: %d · Canceladas: %d (%.1f%%) · Inasistencias: %d (%.1f%%)",
			payload.Overview.PatientsSeen, payload.Overview.Appointments,
			payload.Overview.Cancelled, payload.Overview.CancelledRate,
			payload.Overview.NoShow, payload.Overview.NoShowRate)), "", "L", false)
	}

	switch kind {
	case "patients":
		rows := make([][]string, 0, len(payload.Patients.BySpecialty))
		for _, row := range payload.Patients.BySpecialty {
			label := row.Label
			if label == "" {
				label = "Sin especialidad"
			}
			rows = append(rows, []string{
				label,
				fmt.Sprint(row.Patients),
				fmt.Sprint(row.Appointments),
				fmt.Sprint(row.Cancelled),
			})
		}
		reportPDFTable(pdf, tr, "Pacientes por especialidad",
			[]string{"Especialidad", "Pacientes", "Citas", "Canceladas"},
			[]float64{90, 30, 26, 28}, rows, "No hubo citas en el período.")

	case "appointments":
		labels := []struct{ code, label string }{
			{"scheduled", "Agendadas"},
			{"arrived", "En sala"},
			{"completed", "Atendidas"},
			{"no_show", "No asistieron"},
			{"cancelled", "Canceladas"},
		}
		rows := make([][]string, 0, len(labels))
		for _, item := range labels {
			rows = append(rows, []string{item.label, fmt.Sprint(payload.Appointments.ByStatus[item.code])})
		}
		reportPDFTable(pdf, tr, "Citas por estado",
			[]string{"Estado", "Citas"}, []float64{140, 34}, rows, "No hubo citas en el período.")

	case "agenda":
		professionals := make([][]string, 0, len(payload.Appointments.ByProfessional))
		for _, row := range payload.Appointments.ByProfessional {
			professionals = append(professionals, []string{
				row.Name,
				fmt.Sprint(row.Total),
				fmt.Sprint(row.Completed),
				fmt.Sprint(row.Arrived),
				fmt.Sprint(row.Cancelled),
				fmt.Sprint(row.NoShow),
			})
		}
		reportPDFTable(pdf, tr, "Por profesional",
			[]string{"Profesional", "Citas", "Atendidas", "En sala", "Canceladas", "No asistieron"},
			[]float64{64, 18, 22, 20, 24, 26}, professionals, "Sin citas por profesional en el período.")

		cancelled := make([][]string, 0, len(payload.Appointments.CancelledByReason))
		for _, row := range payload.Appointments.CancelledByReason {
			cancelled = append(cancelled, []string{row.Label, fmt.Sprint(row.Count)})
		}
		reportPDFTable(pdf, tr, "Cancelaciones por motivo",
			[]string{"Motivo", "Canceladas"}, []float64{140, 34}, cancelled, "Sin cancelaciones en el período.")

		actors := make([][]string, 0, len(payload.Appointments.CancelledByUser))
		for _, row := range payload.Appointments.CancelledByUser {
			actors = append(actors, []string{row.Name, fmt.Sprint(row.Count)})
		}
		reportPDFTable(pdf, tr, "Quién canceló",
			[]string{"Usuario", "Canceladas"}, []float64{140, 34}, actors, "Sin cancelaciones en el período.")

		noShows := make([][]string, 0, len(payload.Appointments.NoShowByReason))
		for _, row := range payload.Appointments.NoShowByReason {
			noShows = append(noShows, []string{row.Label, fmt.Sprint(row.Count)})
		}
		reportPDFTable(pdf, tr, "Inasistencias por motivo",
			[]string{"Motivo", "No asistieron"}, []float64{140, 34}, noShows, "Sin inasistencias en el período.")

	case "recall":
		rows := make([][]string, 0, len(payload.Recall.Patients))
		for _, row := range payload.Recall.Patients {
			phone := row.Phone
			if phone == "" {
				phone = "sin teléfono"
			}
			rows = append(rows, []string{row.Name, phone, row.LastVisit, fmt.Sprint(row.DaysSince)})
		}
		reportPDFTable(pdf, tr, "Pacientes para llamar",
			[]string{"Paciente", "Teléfono", "Última atención", "Días sin volver"},
			[]float64{64, 44, 36, 30}, rows, "Todos los pacientes atendidos volvieron en el período.")
		if payload.Recall.Total > int64(len(payload.Recall.Patients)) {
			pdf.Ln(2)
			pdf.SetFont("Helvetica", "", 8)
			pdf.SetTextColor(110, 110, 110)
			pdf.CellFormat(0, 5, tr(fmt.Sprintf(
				"Se listan los %d pacientes con atención más reciente de %d. El CSV trae la misma lista.",
				len(payload.Recall.Patients), payload.Recall.Total)), "", 1, "L", false, 0, "")
			pdf.SetTextColor(0, 0, 0)
		}

	case "clinical":
		rows := [][]string{
			{"Atenciones", fmt.Sprint(payload.Clinical.Encounters)},
			{"Correcciones", fmt.Sprint(payload.Clinical.Corrections)},
			{"Firmadas", fmt.Sprint(payload.Clinical.Signed)},
			{"Borradores", fmt.Sprint(payload.Clinical.Drafts)},
		}
		reportPDFTable(pdf, tr, "Historia clínica",
			[]string{"Actividad", "Registros"}, []float64{140, 34}, rows, "")

	case "storage":
		rows := [][]string{
			{"Base de datos", reportPDFBytes(payload.Storage.DatabaseBytes)},
			{"Respaldos", fmt.Sprint(payload.Storage.Backups)},
			{"Tamaño de los respaldos", reportPDFBytes(payload.Storage.BackupBytes)},
			{"Último respaldo", payload.Storage.LastBackupAt},
		}
		reportPDFTable(pdf, tr, "Almacenamiento y respaldos",
			[]string{"Métrica", "Valor"}, []float64{110, 64}, rows, "")
	}

	return pdf.Output(out)
}

// reportPDFBytes presenta un tamaño en la unidad que se lee de un vistazo.
func reportPDFBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	value := float64(bytes)
	units := []string{"KB", "MB", "GB", "TB"}
	for _, name := range units {
		value /= unit
		if value < unit {
			return fmt.Sprintf("%.1f %s", value, name)
		}
	}
	return fmt.Sprintf("%.1f PB", value/unit)
}
