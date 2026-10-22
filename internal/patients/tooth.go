package patients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Superficies dentales. Son claves del catálogo tooth_surface; el texto para
// mostrar sale de ahí, no se hardcodea aquí. La validación contra la tabla
// ocurre al escribir (principio 4: las definiciones viven en datos).
const (
	// SurfaceOcclusal es la cara superior: oclusal en molares, incisal en cortezas.
	SurfaceOcclusal = "occlusal"
	// SurfaceMesial es la cara hacia el medio del arco dental.
	SurfaceMesial = "mesial"
	// SurfaceDistal es la cara lejana al medio del arco dental.
	SurfaceDistal = "distal"
	// SurfaceFacial es la cara labial o bucal, según el diente.
	SurfaceFacial = "facial"
	// SurfaceLingual es la cara opuesta a facial (palatina en maxilar).
	SurfaceLingual = "lingual"
)

// validToothCode valida la notación FDI universal: cuadrante 1-4 + diente dentro
// del cuadrante (permanente 1-8, primario 5-9). Dos dígitos exactos.
func validToothCode(code string) bool {
	code = strings.TrimSpace(code)
	if len(code) != 2 {
		return false
	}
	q := code[0] - '0'    // cuadrante 1..4
	t := code[1] - '0'    // diente dentro del cuadrante
	if q == 1 || q == 2 { // permanente por cuadrante: 1-8
		return t >= 1 && t <= 8
	}
	// q == 3 || q == 4 (primario): 5-9
	return t >= 5 && t <= 9
}

// Errores del odontograma.
var (
	// ErrToothNotFound indica que no existe el diente indicado.
	ErrToothNotFound = errors.New("el diente no existe")
	// ErrInvalidTooth indica datos de diente inválidos (código FDI o superficie).
	ErrInvalidTooth = errors.New("datos de odontograma inválidos")
	// ErrToothAlreadyResolved indica que el diente ya estaba resuelto.
	ErrToothAlreadyResolved = errors.New("el diente ya estaba resuelto")
	// ErrSurfaceUnknown indica una superficie dental no reconocida en el catálogo.
	ErrSurfaceUnknown = errors.New("la superficie dental no está registrada")
	// ErrSurfaceFindingAlreadyExists indica que esa cara del diente ya tenía hallazgo.
	ErrSurfaceFindingAlreadyExists = errors.New("esa superficie del diente ya tiene un hallazgo")
)

// Tooth es el registro inmutable de la existencia de un diente en el odontograma.
// Una vez registrado no se edita ni se elimina; para dejarlo sin vigencia se resuelve.
type Tooth struct {
	ID         int64
	PatientID  int64
	Code       string // Notación FDI universal (dos dígitos).
	RecordedBy int64
	CreatedAt  time.Time
	ResolvedAt time.Time
}

// Resolved informa si el diente dejó de considerarse vigente.
func (t Tooth) Resolved() bool { return !t.ResolvedAt.IsZero() }

// ToothResolution es el registro inmutable de la resolución de un diente.
type ToothResolution struct {
	ID         int64
	ToothID    int64
	PatientID  int64
	Reason     string
	ResolvedBy int64
	ResolvedAt time.Time
}

// SurfaceFinding es el hallazgo clínico de una superficie de un diente. Un mismo
// diente puede tener varios, uno por cada cara afectada; ninguno se edita ni se
// elimina: cuando deja de ser vigente se resuelve.
type SurfaceFinding struct {
	ID            int64
	PatientID     int64
	ToothID       int64
	Surface       string // Clave del catálogo tooth_surface.
	Description   string
	Detail        string
	RecordedBy    int64
	CreatedAt     time.Time
	ResolvedAt    time.Time
	ResolveReason string
}

// Resolved informa si el hallazgo dejó de considerarse vigente.
func (f SurfaceFinding) Resolved() bool { return !f.ResolvedAt.IsZero() }

// SurfaceFindingResolution es el registro inmutable de la resolución de un hallazgo.
type SurfaceFindingResolution struct {
	ID         int64
	FindingID  int64
	PatientID  int64
	Reason     string
	ResolvedBy int64
	ResolvedAt time.Time
}

// ToothInput reúne los datos para registrar la existencia de un diente.
type ToothInput struct {
	PatientID int64
	Code      string // Notación FDI universal (dos dígitos).
}

// SurfaceFindingInput reúne los datos para registrar el hallazgo de una superficie.
type SurfaceFindingInput struct {
	ToothID     int64
	Surface     string
	Description string
	Detail      string
}

// DentalProcedure es un procedimiento del catálogo odontológico.
type DentalProcedure struct {
	Code               string   // Clave estable (p.ej. "filling", "crown").
	Label              string   // Nombre para mostrar.
	Description        string   // Descripción larga.
	ApplicableSurfaces []string // Claves de tooth_surface; vacío = todas.
	Enabled            bool
	Position           int
}

// DentalProcedureTemplateItem es un procedimiento dentro de la plantilla de una especialidad.
type DentalProcedureTemplateItem struct {
	ProcedureCode      string
	Label              string
	Description        string
	ApplicableSurfaces []string
	Position           int
	Required           bool
	Enabled            bool
}

// procedureValid verifica que el código exista en dental_procedure y que la
// superficie esté entre las aplicables (si la lista no está vacía).
func (s *Service) procedureValid(ctx context.Context, code, surface string) (DentalProcedure, error) {
	var proc DentalProcedure
	var surfacesJSON string
	err := s.db.QueryRowContext(ctx,
		`SELECT code, label, description, applicable_surfaces, enabled, position
		 FROM dental_procedure WHERE code = ?`, code).
		Scan(&proc.Code, &proc.Label, &proc.Description, &surfacesJSON, &proc.Enabled, &proc.Position)
	if err != nil {
		if err == sql.ErrNoRows {
			return DentalProcedure{}, fmt.Errorf("%w: el procedimiento %q no existe en el catálogo", ErrInvalidTooth, code)
		}
		return DentalProcedure{}, fmt.Errorf("consultar procedimiento: %w", err)
	}
	if !proc.Enabled {
		return DentalProcedure{}, fmt.Errorf("%w: el procedimiento %q está desactivado", ErrInvalidTooth, code)
	}
	// Parsear applicable_surfaces (JSON array) si no está vacío.
	if strings.TrimSpace(surfacesJSON) != "" && surfacesJSON != "[]" {
		// JSON simple: ["a","b"] -> split manual sin dependencia externa.
		surf := strings.Trim(surfacesJSON, "[]")
		for _, s := range strings.Split(surf, ",") {
			k := strings.Trim(s, ` "`)
			if k != "" {
				proc.ApplicableSurfaces = append(proc.ApplicableSurfaces, k)
			}
		}
		// Validar que la superficie esté en la lista permitida.
		ok := false
		for _, allowed := range proc.ApplicableSurfaces {
			if allowed == surface {
				ok = true
				break
			}
		}
		if !ok {
			return DentalProcedure{}, fmt.Errorf("%w: el procedimiento %q no aplica a la superficie %q", ErrInvalidTooth, code, surface)
		}
	}
	return proc, nil
}

// ListDentalProcedures devuelve los procedimientos habilitados ordenados por posición.
func (s *Service) ListDentalProcedures(ctx context.Context) ([]DentalProcedure, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, label, description, applicable_surfaces, enabled, position
		 FROM dental_procedure WHERE enabled = 1 ORDER BY position, id`)
	if err != nil {
		return nil, fmt.Errorf("listar procedimientos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []DentalProcedure
	for rows.Next() {
		var p DentalProcedure
		var surfacesJSON string
		if err := rows.Scan(&p.Code, &p.Label, &p.Description, &surfacesJSON, &p.Enabled, &p.Position); err != nil {
			return nil, err
		}
		if strings.TrimSpace(surfacesJSON) != "" && surfacesJSON != "[]" {
			surf := strings.Trim(surfacesJSON, "[]")
			for _, s := range strings.Split(surf, ",") {
				k := strings.Trim(s, ` "`)
				if k != "" {
					p.ApplicableSurfaces = append(p.ApplicableSurfaces, k)
				}
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetDentalProcedureTemplate devuelve los ítems de la plantilla de la especialidad.
func (s *Service) GetDentalProcedureTemplate(ctx context.Context, specialtyCode string) ([]DentalProcedureTemplateItem, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.procedure_code, p.label, p.description, p.applicable_surfaces,
		        i.position, i.required, i.enabled
		 FROM dental_procedure_template_item i
		 JOIN dental_procedure_template t ON t.id = i.template_id
		 JOIN dental_procedure p ON p.code = i.procedure_code
		 WHERE t.specialty_code = ? AND t.enabled = 1 AND i.enabled = 1
		 ORDER BY i.position, i.id`, specialtyCode)
	if err != nil {
		return nil, fmt.Errorf("obtener plantilla de procedimientos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []DentalProcedureTemplateItem
	for rows.Next() {
		var item DentalProcedureTemplateItem
		var surfacesJSON string
		if err := rows.Scan(&item.ProcedureCode, &item.Label, &item.Description, &surfacesJSON,
			&item.Position, &item.Required, &item.Enabled); err != nil {
			return nil, err
		}
		if strings.TrimSpace(surfacesJSON) != "" && surfacesJSON != "[]" {
			surf := strings.Trim(surfacesJSON, "[]")
			for _, s := range strings.Split(surf, ",") {
				k := strings.Trim(s, ` "`)
				if k != "" {
					item.ApplicableSurfaces = append(item.ApplicableSurfaces, k)
				}
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const toothColumns = `a.id, a.patient_id, a.tooth_code, a.recorded_by, a.created_at, r.resolved_at`

// RecordTooth registra la existencia de un diente en el odontograma. Queda inmutable:
// no se edita ni se borra; para dejarlo sin vigencia se resuelve.
func (s *Service) RecordTooth(ctx context.Context, actorID int64, in ToothInput) (Tooth, error) {
	code := strings.TrimSpace(in.Code)
	if !validToothCode(code) {
		return Tooth{}, fmt.Errorf("%w: el código FDI %q no es válido", ErrInvalidTooth, code)
	}
	if err := s.requirePatient(ctx, in.PatientID); err != nil {
		return Tooth{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Tooth{}, fmt.Errorf("iniciar la transacción del diente: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var existing int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM patient_tooth WHERE patient_id = ? AND tooth_code = ?", in.PatientID, code).Scan(&existing); err == nil {
		return Tooth{}, fmt.Errorf("%w: el código FDI ya fue registrado para este paciente", ErrInvalidTooth)
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patient_tooth (patient_id, tooth_code, recorded_by, created_at)
		 VALUES (?, ?, ?, ?)`,
		in.PatientID, code, actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		return Tooth{}, fmt.Errorf("registrar el diente: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Tooth{}, fmt.Errorf("obtener el id del diente: %w", err)
	}

	tooth := Tooth{ID: id, PatientID: in.PatientID, Code: code, RecordedBy: actorID, CreatedAt: now}
	if err := s.auditAuth(ctx, tx, actorID, "patient.tooth.record", "patient_tooth", id, "", toothState(tooth)); err != nil {
		return Tooth{}, err
	}
	if err := tx.Commit(); err != nil {
		return Tooth{}, fmt.Errorf("confirmar el diente: %w", err)
	}
	return tooth, nil
}

// ResolveTooth deja de considerar vigente un diente sin borrarlo.
func (s *Service) ResolveTooth(ctx context.Context, actorID, toothID int64, reason string) (ToothResolution, error) {
	tooth, err := s.tooth(ctx, toothID)
	if err != nil {
		return ToothResolution{}, err
	}
	if tooth.Resolved() {
		return ToothResolution{}, ErrToothAlreadyResolved
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ToothResolution{}, fmt.Errorf("iniciar la transacción de resolución: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO patient_tooth_resolution (tooth_id, patient_id, reason, resolved_by, resolved_at)
		 VALUES (?, ?, ?, ?, ?)`,
		toothID, tooth.PatientID, strings.TrimSpace(reason), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return ToothResolution{}, ErrToothAlreadyResolved
		}
		return ToothResolution{}, fmt.Errorf("registrar la resolución: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ToothResolution{}, fmt.Errorf("obtener el id de la resolución: %w", err)
	}

	resolution := ToothResolution{ID: id, ToothID: toothID, PatientID: tooth.PatientID, Reason: strings.TrimSpace(reason), ResolvedBy: actorID, ResolvedAt: now}
	if err := s.auditAuth(ctx, tx, actorID, "patient.tooth.resolve", "patient_tooth", toothID, toothState(tooth), toothResState(resolution)); err != nil {
		return ToothResolution{}, err
	}
	if err := tx.Commit(); err != nil {
		return ToothResolution{}, fmt.Errorf("confirmar la resolución: %w", err)
	}
	return resolution, nil
}

// AddSurfaceFinding registra el hallazgo de una superficie de un diente. La
// superficie debe existir en el catálogo tooth_surface y esa cara del diente no
// puede tener ya un hallazgo (uno por cara). Queda inmutable: para dejarlo sin
// vigencia se resuelve.
// La descripción del hallazgo ahora es el código del procedimiento del catálogo
// dental_procedure; se valida que exista, esté habilitado y que la superficie
// esté entre sus aplicables (si la lista no está vacía).
func (s *Service) AddSurfaceFinding(ctx context.Context, actorID int64, in SurfaceFindingInput) (SurfaceFinding, error) {
	procCode := strings.TrimSpace(in.Description)
	if procCode == "" {
		return SurfaceFinding{}, fmt.Errorf("%w: el código de procedimiento es obligatorio", ErrInvalidTooth)
	}
	// El paciente del hallazgo se deriva del diente: la superficie pertenece a una
	// cara de un diente ya registrado, así que su identidad queda fijada por tooth_id.
	tooth, err := s.tooth(ctx, in.ToothID)
	if err != nil {
		return SurfaceFinding{}, fmt.Errorf("consultar el diente: %w", err)
	}

	surfaceKey := strings.TrimSpace(in.Surface)
	if !s.surfaceExists(ctx, surfaceKey) {
		return SurfaceFinding{}, fmt.Errorf("%w: la superficie %q no está en el catálogo dental", ErrSurfaceUnknown, surfaceKey)
	}

	// Validar procedimiento contra catálogo y que la superficie sea aplicable.
	if _, err := s.procedureValid(ctx, procCode, surfaceKey); err != nil {
		return SurfaceFinding{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SurfaceFinding{}, fmt.Errorf("iniciar la transacción del hallazgo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO tooth_surface_finding (patient_id, tooth_id, surface_key, description, detail, recorded_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tooth.PatientID, in.ToothID, surfaceKey, procCode, strings.TrimSpace(in.Detail), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return SurfaceFinding{}, ErrSurfaceFindingAlreadyExists
		}
		return SurfaceFinding{}, fmt.Errorf("registrar el hallazgo: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return SurfaceFinding{}, fmt.Errorf("obtener el id del hallazgo: %w", err)
	}

	finding := SurfaceFinding{ID: id, PatientID: tooth.PatientID, ToothID: in.ToothID, Surface: surfaceKey, Description: procCode, Detail: strings.TrimSpace(in.Detail), RecordedBy: actorID, CreatedAt: now}
	if err := s.auditAuth(ctx, tx, actorID, "patient.tooth.surface.finding.record", "tooth_surface_finding", id, "", findingState(finding)); err != nil {
		return SurfaceFinding{}, err
	}
	if err := tx.Commit(); err != nil {
		return SurfaceFinding{}, fmt.Errorf("confirmar el hallazgo: %w", err)
	}
	return finding, nil
}

// ResolveSurfaceFinding deja de considerar vigente un hallazgo sin borrarlo.
func (s *Service) ResolveSurfaceFinding(ctx context.Context, actorID, findingID int64, reason string) (SurfaceFindingResolution, error) {
	finding, err := s.finding(ctx, findingID)
	if err != nil {
		return SurfaceFindingResolution{}, err
	}
	if finding.Resolved() {
		return SurfaceFindingResolution{}, ErrToothAlreadyResolved
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SurfaceFindingResolution{}, fmt.Errorf("iniciar la transacción de resolución: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO tooth_surface_finding_resolution (finding_id, patient_id, reason, resolved_by, resolved_at)
		 VALUES (?, ?, ?, ?, ?)`,
		findingID, finding.PatientID, strings.TrimSpace(reason), actorID, now.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return SurfaceFindingResolution{}, ErrToothAlreadyResolved
		}
		return SurfaceFindingResolution{}, fmt.Errorf("registrar la resolución: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return SurfaceFindingResolution{}, fmt.Errorf("obtener el id de la resolución: %w", err)
	}

	resolution := SurfaceFindingResolution{ID: id, FindingID: findingID, PatientID: finding.PatientID, Reason: strings.TrimSpace(reason), ResolvedBy: actorID, ResolvedAt: now}
	if err := s.auditAuth(ctx, tx, actorID, "patient.tooth.surface.finding.resolve", "tooth_surface_finding", findingID, findingState(finding), findingResState(resolution)); err != nil {
		return SurfaceFindingResolution{}, err
	}
	if err := tx.Commit(); err != nil {
		return SurfaceFindingResolution{}, fmt.Errorf("confirmar la resolución: %w", err)
	}
	return resolution, nil
}

// ToothForPatient devuelve el odontograma completo del paciente, vigentes y
// resueltos, en orden de registro.
func (s *Service) ToothForPatient(ctx context.Context, patientID int64) ([]Tooth, error) {
	query := "SELECT " + toothColumns + `
		FROM patient_tooth a
		LEFT JOIN patient_tooth_resolution r ON r.tooth_id = a.id
		WHERE a.patient_id = ?
		ORDER BY a.created_at, a.id`
	return s.queryTeeth(ctx, query, patientID)
}

// CurrentTeeth devuelve los dientes vigentes del paciente. Un diente resuelto no
// cuenta como vigente.
func (s *Service) CurrentTeeth(ctx context.Context, patientID int64) ([]Tooth, error) {
	query := "SELECT " + toothColumns + `
		FROM patient_tooth a
		LEFT JOIN patient_tooth_resolution r ON r.tooth_id = a.id
		WHERE a.patient_id = ? AND r.id IS NULL
		ORDER BY a.created_at, a.id`
	return s.queryTeeth(ctx, query, patientID)
}

func (s *Service) queryTeeth(ctx context.Context, query string, patientID int64) ([]Tooth, error) {
	rows, err := s.db.QueryContext(ctx, query, patientID)
	if err != nil {
		return nil, fmt.Errorf("consultar los dientes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Tooth
	for rows.Next() {
		tooth, err := scanTooth(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tooth)
	}
	return out, rows.Err()
}

// FindingsForTooth devuelve los hallazgos de un diente, vigentes y resueltos.
func (s *Service) FindingsForTooth(ctx context.Context, toothID int64) ([]SurfaceFinding, error) {
	query := "SELECT " + findingColumns + `
		FROM tooth_surface_finding a
		LEFT JOIN tooth_surface_finding_resolution r ON r.finding_id = a.id
		WHERE a.tooth_id = ?
		ORDER BY a.created_at, a.id`
	return s.queryFindings(ctx, query, toothID)
}

// CurrentFindingsForTooth devuelve los hallazgos vigentes de un diente. Un
// hallazgo resuelto no cuenta como vigente.
func (s *Service) CurrentFindingsForTooth(ctx context.Context, toothID int64) ([]SurfaceFinding, error) {
	query := "SELECT " + findingColumns + `
		FROM tooth_surface_finding a
		LEFT JOIN tooth_surface_finding_resolution r ON r.finding_id = a.id
		WHERE a.tooth_id = ? AND r.id IS NULL
		ORDER BY a.created_at, a.id`
	return s.queryFindings(ctx, query, toothID)
}

func (s *Service) queryFindings(ctx context.Context, query string, toothID int64) ([]SurfaceFinding, error) {
	rows, err := s.db.QueryContext(ctx, query, toothID)
	if err != nil {
		return nil, fmt.Errorf("consultar los hallazgos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []SurfaceFinding
	for rows.Next() {
		finding, err := scanFinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, finding)
	}
	return out, rows.Err()
}

func (s *Service) tooth(ctx context.Context, id int64) (Tooth, error) {
	query := "SELECT " + toothColumns + `
		FROM patient_tooth a
		LEFT JOIN patient_tooth_resolution r ON r.tooth_id = a.id
		WHERE a.id = ?`
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return Tooth{}, fmt.Errorf("consultar el diente: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Tooth{}, err
		}
		return Tooth{}, ErrToothNotFound
	}
	return scanTooth(rows)
}

func (s *Service) finding(ctx context.Context, id int64) (SurfaceFinding, error) {
	query := "SELECT " + findingColumns + `
		FROM tooth_surface_finding a
		LEFT JOIN tooth_surface_finding_resolution r ON r.finding_id = a.id
		WHERE a.id = ?`
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return SurfaceFinding{}, fmt.Errorf("consultar el hallazgo: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return SurfaceFinding{}, err
		}
		return SurfaceFinding{}, ErrToothNotFound
	}
	return scanFinding(rows)
}

const findingColumns = `a.id, a.patient_id, a.tooth_id, a.surface_key, a.description, a.detail,
	a.recorded_by, a.created_at, r.resolved_at, r.reason`

func (s *Service) surfaceExists(ctx context.Context, key string) bool {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM tooth_surface WHERE key = ?", strings.TrimSpace(key)).Scan(&count)
	if err != nil {
		return false
	}
	return count > 0
}

func scanTooth(row interface{ Scan(dest ...any) error }) (Tooth, error) {
	var (
		tooth      Tooth
		createdAt  string
		resolvedAt sql.NullString
	)
	if err := row.Scan(&tooth.ID, &tooth.PatientID, &tooth.Code, &tooth.RecordedBy, &createdAt, &resolvedAt); err != nil {
		return Tooth{}, fmt.Errorf("leer un diente: %w", err)
	}
	tooth.CreatedAt = parseTime(createdAt)
	if resolvedAt.Valid {
		tooth.ResolvedAt = parseTime(resolvedAt.String)
	}
	return tooth, nil
}

func scanFinding(row interface{ Scan(dest ...any) error }) (SurfaceFinding, error) {
	var (
		finding    SurfaceFinding
		createdAt  string
		resolvedAt sql.NullString
		findReason sql.NullString
	)
	if err := row.Scan(&finding.ID, &finding.PatientID, &finding.ToothID, &finding.Surface, &finding.Description,
		&finding.Detail, &finding.RecordedBy, &createdAt, &resolvedAt, &findReason); err != nil {
		return SurfaceFinding{}, fmt.Errorf("leer un hallazgo: %w", err)
	}
	finding.CreatedAt = parseTime(createdAt)
	if resolvedAt.Valid {
		finding.ResolvedAt = parseTime(resolvedAt.String)
	}
	if findReason.Valid {
		finding.ResolveReason = findReason.String
	}
	return finding, nil
}

func toothState(t Tooth) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"tooth_code":%q,"recorded_by":%d}`, t.ID, t.PatientID, t.Code, t.RecordedBy)
}

func toothResState(r ToothResolution) string {
	return fmt.Sprintf(`{"tooth_id":%d,"patient_id":%d,"resolved_by":%d}`, r.ToothID, r.PatientID, r.ResolvedBy)
}

func findingState(f SurfaceFinding) string {
	return fmt.Sprintf(`{"id":%d,"patient_id":%d,"tooth_id":%d,"surface":%q,"description":%q}`, f.ID, f.PatientID, f.ToothID, f.Surface, f.Description)
}

func findingResState(r SurfaceFindingResolution) string {
	return fmt.Sprintf(`{"finding_id":%d,"patient_id":%d,"resolved_by":%d}`, r.FindingID, r.PatientID, r.ResolvedBy)
}
