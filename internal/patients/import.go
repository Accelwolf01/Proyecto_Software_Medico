package patients

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
)

// ImportRow es una fila de la planilla de importación, ya normalizada.
//
// Problems acumula los motivos por los que la fila no puede importarse. Una fila
// con problemas nunca se escribe: la previsualización existe para que la
// secretaría los vea antes de confirmar.
type ImportRow struct {
	Number                int    `json:"number"`
	FullName              string `json:"full_name"`
	DocumentType          string `json:"document_type"`
	DocumentNumber        string `json:"document_number"`
	BirthDate             string `json:"birth_date"`
	Phone                 string `json:"phone"`
	Address               string `json:"address"`
	Email                 string `json:"email"`
	EmergencyContactName  string `json:"emergency_contact_name"`
	EmergencyContactPhone string `json:"emergency_contact_phone"`

	// FieldValues lleva los valores de las columnas extra que coinciden con un
	// campo configurado del consultorio.
	FieldValues map[string]string `json:"field_values"`
	// Problems enumera los motivos de rechazo. Vacío significa fila importable.
	Problems []string `json:"problems"`
}

// Valid informa si la fila puede importarse.
func (r ImportRow) Valid() bool { return len(r.Problems) == 0 }

// ImportPreview es el resultado de leer una planilla sin escribir nada.
type ImportPreview struct {
	Rows []ImportRow
}

// Ready cuenta las filas importables.
func (p ImportPreview) Ready() int {
	count := 0
	for _, row := range p.Rows {
		if row.Valid() {
			count++
		}
	}
	return count
}

// Blocked cuenta las filas rechazadas.
func (p ImportPreview) Blocked() int { return len(p.Rows) - p.Ready() }

// ImportResult informa cuántos pacientes se crearon y cuántos se omitieron.
type ImportResult struct {
	Created int
	Skipped int
}

// importColumns traduce los encabezados conocidos de la planilla a las columnas
// administrativas del paciente.
var importColumns = map[string]string{
	"nombre":              "full_name",
	"nombre_completo":     "full_name",
	"full_name":           "full_name",
	"tipo_documento":      "document_type",
	"document_type":       "document_type",
	"documento":           "document_number",
	"numero_documento":    "document_number",
	"cedula":              "document_number",
	"document_number":     "document_number",
	"fecha_nacimiento":    "birth_date",
	"birth_date":          "birth_date",
	"telefono":            "phone",
	"phone":               "phone",
	"direccion":           "address",
	"address":             "address",
	"correo":              "email",
	"email":               "email",
	"contacto_emergencia": "emergency_contact_name",
	"telefono_emergencia": "emergency_contact_phone",
}

// PreviewImport lee una planilla CSV y devuelve una vista previa con las filas
// normalizadas y los motivos de rechazo. No escribe nada. Detecta duplicados
// contra el padrón y dentro del propio archivo.
func (s *Service) PreviewImport(ctx context.Context, r io.Reader) (ImportPreview, error) {
	records, err := readCSV(r)
	if err != nil {
		return ImportPreview{}, err
	}
	if len(records) == 0 {
		return ImportPreview{}, fmt.Errorf("%w: la planilla está vacía", ErrInvalidPatient)
	}

	defs, err := s.fields.List(ctx)
	if err != nil {
		return ImportPreview{}, err
	}

	header := records[0]
	columns := make([]string, len(header))
	fieldKeys := make([]string, len(header))
	for i, raw := range header {
		columns[i], fieldKeys[i] = classifyHeader(raw, defs)
	}

	existing, err := s.existingDocuments(ctx)
	if err != nil {
		return ImportPreview{}, err
	}

	preview := ImportPreview{}
	seen := map[string]bool{}
	for line, record := range records[1:] {
		row := ImportRow{Number: line + 2, FieldValues: map[string]string{}}
		for i, value := range record {
			if i >= len(columns) {
				break
			}
			value = strings.TrimSpace(value)
			switch columns[i] {
			case "full_name":
				row.FullName = value
			case "document_type":
				row.DocumentType = value
			case "document_number":
				row.DocumentNumber = value
			case "birth_date":
				row.BirthDate = value
			case "phone":
				row.Phone = value
			case "address":
				row.Address = value
			case "email":
				row.Email = value
			case "emergency_contact_name":
				row.EmergencyContactName = value
			case "emergency_contact_phone":
				row.EmergencyContactPhone = value
			case "field":
				if fieldKeys[i] != "" && value != "" {
					row.FieldValues[fieldKeys[i]] = value
				}
			}
		}

		if row.FullName == "" {
			row.Problems = append(row.Problems, "falta el nombre")
		}
		if row.BirthDate != "" {
			if _, err := time.Parse("2006-01-02", row.BirthDate); err != nil {
				row.Problems = append(row.Problems, "fecha de nacimiento inválida (use AAAA-MM-DD)")
			}
		}
		if row.DocumentNumber != "" {
			if existing[row.DocumentNumber] {
				row.Problems = append(row.Problems, "documento ya registrado en el padrón")
			} else if seen[row.DocumentNumber] {
				row.Problems = append(row.Problems, "documento repetido dentro de la planilla")
			}
			seen[row.DocumentNumber] = true
		}

		preview.Rows = append(preview.Rows, row)
	}
	return preview, nil
}

// ConfirmImport escribe las filas válidas. Vuelve a comprobar los duplicados
// contra el padrón en el momento de confirmar: entre la previsualización y la
// confirmación el padrón pudo cambiar. Las filas bloqueadas o ya existentes se
// omiten y se cuentan en Skipped.
func (s *Service) ConfirmImport(ctx context.Context, actorID int64, rows []ImportRow) (ImportResult, error) {
	var result ImportResult
	for _, row := range rows {
		if !row.Valid() {
			result.Skipped++
			continue
		}
		if row.DocumentNumber != "" {
			var exists int
			err := s.db.QueryRowContext(ctx, "SELECT 1 FROM patients WHERE document_number = ?", row.DocumentNumber).Scan(&exists)
			if err == nil {
				result.Skipped++
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return ImportResult{}, fmt.Errorf("comprobar el duplicado al importar: %w", err)
			}
		}
		_, err := s.Create(ctx, actorID, Input{
			FullName:              row.FullName,
			DocumentType:          row.DocumentType,
			DocumentNumber:        row.DocumentNumber,
			BirthDate:             row.BirthDate,
			Phone:                 row.Phone,
			Address:               row.Address,
			Email:                 row.Email,
			EmergencyContactName:  row.EmergencyContactName,
			EmergencyContactPhone: row.EmergencyContactPhone,
			FieldValues:           row.FieldValues,
		})
		if err != nil {
			if errors.Is(err, ErrDocumentTaken) {
				result.Skipped++
				continue
			}
			return ImportResult{}, err
		}
		result.Created++
	}
	return result, nil
}

// existingDocuments devuelve el conjunto de documentos ya registrados.
func (s *Service) existingDocuments(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT document_number FROM patients WHERE document_number <> ''")
	if err != nil {
		return nil, fmt.Errorf("leer los documentos existentes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := map[string]bool{}
	for rows.Next() {
		var document string
		if err := rows.Scan(&document); err != nil {
			return nil, fmt.Errorf("leer un documento existente: %w", err)
		}
		out[document] = true
	}
	return out, rows.Err()
}

// readCSV lee la planilla completa, detectando el separador (coma o punto y
// coma) y descartando el BOM.
func readCSV(r io.Reader) ([][]string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("leer la planilla: %w", err)
	}
	content := strings.TrimPrefix(string(data), "\ufeff")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("%w: la planilla está vacía", ErrInvalidPatient)
	}

	reader := csv.NewReader(strings.NewReader(content))
	reader.Comma = detectDelimiter(content)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo leer la planilla CSV: %v", ErrInvalidPatient, err)
	}
	return records, nil
}

// detectDelimiter elige el separador más frecuente en la primera línea no vacía.
func detectDelimiter(content string) rune {
	first := ""
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) != "" {
			first = line
			break
		}
	}
	if strings.Count(first, ";") > strings.Count(first, ",") {
		return ';'
	}
	return ','
}

// classifyHeader decide el destino de una columna: una columna administrativa
// conocida, un campo configurado del consultorio, o nada.
func classifyHeader(raw string, defs []fields.FieldDef) (kind, fieldKey string) {
	normalized := normalizeHeader(raw)
	if canonical, ok := importColumns[normalized]; ok {
		return canonical, ""
	}
	for _, def := range defs {
		if normalizeHeader(def.Key) == normalized || normalizeHeader(def.Label) == normalized {
			return "field", def.Key
		}
	}
	return "", ""
}

// normalizeHeader deja un encabezado comparable: minúsculas, sin acentos, con
// guion bajo en lugar de espacios y signos.
func normalizeHeader(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastUnderscore = false
		case r == '_':
			if !lastUnderscore {
				b.WriteRune('_')
				lastUnderscore = true
			}
		default:
			if accent, ok := deaccent(r); ok {
				b.WriteRune(accent)
				lastUnderscore = false
				continue
			}
			if !lastUnderscore {
				b.WriteRune('_')
				lastUnderscore = true
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

// deaccent traduce las vocales acentuadas y la eñe a su forma sin acento.
func deaccent(r rune) (rune, bool) {
	switch r {
	case 'á', 'à', 'ä', 'â':
		return 'a', true
	case 'é', 'è', 'ë', 'ê':
		return 'e', true
	case 'í', 'ì', 'ï', 'î':
		return 'i', true
	case 'ó', 'ò', 'ö', 'ô':
		return 'o', true
	case 'ú', 'ù', 'ü', 'û':
		return 'u', true
	case 'ñ':
		return 'n', true
	}
	return 0, false
}
