package audit

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// defaultListLimit es el tope de filas que devuelve una consulta sin límite
// explícito. La bitácora crece sin pausa: nunca se lista completa en una
// respuesta HTTP.
const defaultListLimit = 200

// maxListLimit es el tope duro, para que una consulta no arrastre la tabla entera.
const maxListLimit = 1000

// Record es una fila leída de la bitácora, con el nombre del actor resuelto.
type Record struct {
	ID         int64
	OccurredAt time.Time
	ActorID    int64
	ActorName  string
	Action     string
	EntityType string
	EntityID   string
	BeforeHash string
	AfterHash  string
	Details    string
}

// Filter acota una consulta a la bitácora. Todos los campos son opcionales; un
// campo vacío o en cero no filtra.
type Filter struct {
	Action     string
	EntityType string
	EntityID   string
	ActorID    int64
	Since      time.Time
	Until      time.Time
	Limit      int
}

// Reader consulta la bitácora. Es de solo lectura: la tabla rechaza las
// modificaciones por medio de disparadores.
type Reader struct {
	db *sql.DB
}

// NewReader construye un lector sobre la base indicada.
func NewReader(db *sql.DB) *Reader {
	return &Reader{db: db}
}

// List devuelve los eventos que cumplen el filtro, del más reciente al más
// antiguo. El nombre del actor se resuelve con una unión: la bitácora guarda el
// identificador, no una copia del nombre.
func (r *Reader) List(ctx context.Context, f Filter) ([]Record, error) {
	var (
		conditions []string
		args       []any
	)
	if f.Action != "" {
		conditions = append(conditions, "a.action = ?")
		args = append(args, f.Action)
	}
	if f.EntityType != "" {
		conditions = append(conditions, "a.entity_type = ?")
		args = append(args, f.EntityType)
	}
	if f.EntityID != "" {
		conditions = append(conditions, "a.entity_id = ?")
		args = append(args, f.EntityID)
	}
	if f.ActorID != 0 {
		conditions = append(conditions, "a.actor_id = ?")
		args = append(args, f.ActorID)
	}
	if !f.Since.IsZero() {
		conditions = append(conditions, "a.occurred_at >= ?")
		args = append(args, f.Since.UTC().Format(time.RFC3339Nano))
	}
	if !f.Until.IsZero() {
		conditions = append(conditions, "a.occurred_at <= ?")
		args = append(args, f.Until.UTC().Format(time.RFC3339Nano))
	}

	limit := f.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	args = append(args, limit)

	query := `SELECT a.id, a.occurred_at, a.actor_id, COALESCE(u.full_name, ''), a.action,
		a.entity_type, COALESCE(a.entity_id, ''), COALESCE(a.before_hash, ''),
		COALESCE(a.after_hash, ''), COALESCE(a.details, '')
		FROM audit_log a LEFT JOIN users u ON u.id = a.actor_id`
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY a.id DESC LIMIT ?"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar la bitácora: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Record
	for rows.Next() {
		var (
			rec        Record
			occurredAt string
			actorID    sql.NullInt64
			actorName  string
		)
		if err := rows.Scan(&rec.ID, &occurredAt, &actorID, &actorName, &rec.Action,
			&rec.EntityType, &rec.EntityID, &rec.BeforeHash, &rec.AfterHash, &rec.Details); err != nil {
			return nil, fmt.Errorf("leer un evento de la bitácora: %w", err)
		}
		rec.OccurredAt, _ = time.Parse(time.RFC3339Nano, occurredAt)
		if actorID.Valid {
			rec.ActorID = actorID.Int64
		}
		rec.ActorName = actorName
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ByEntity devuelve la historia de una entidad concreta, por ejemplo todos los
// accesos registrados a la historia clínica de un paciente.
func (r *Reader) ByEntity(ctx context.Context, entityType, entityID string, limit int) ([]Record, error) {
	return r.List(ctx, Filter{EntityType: entityType, EntityID: entityID, Limit: limit})
}

// ByActor devuelve las acciones de un usuario concreto.
func (r *Reader) ByActor(ctx context.Context, actorID int64, limit int) ([]Record, error) {
	return r.List(ctx, Filter{ActorID: actorID, Limit: limit})
}

// VerifyChain recorre la bitácora en orden de inserción y comprueba que el
// encadenamiento por hash esté intacto: cada fila debe llevar la huella de su
// propio contenido y enlazar (prev_hash) con la huella de la fila anterior.
// Devuelve ErrChainBroken en la primera fila alterada. Una bitácora vacía no
// falla: sin filas no hay cadena que romper.
func (r *Reader) VerifyChain(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, `SELECT id, occurred_at, COALESCE(actor_id, 0),
		action, entity_type, COALESCE(entity_id, ''), COALESCE(before_hash, ''),
		COALESCE(after_hash, ''), COALESCE(details, ''), COALESCE(prev_hash, ''),
		COALESCE(entry_hash, '') FROM audit_log ORDER BY id ASC`)
	if err != nil {
		return fmt.Errorf("leer la bitácora para verificar la cadena: %w", err)
	}
	defer func() { _ = rows.Close() }()

	prev := ""
	for rows.Next() {
		var (
			id                             int64
			actorID                        int64
			occurredAt, action, entityType string
			entityID, beforeHash           string
			afterHash, details             string
			prevHash, entryHash            string
		)
		if err := rows.Scan(&id, &occurredAt, &actorID, &action, &entityType,
			&entityID, &beforeHash, &afterHash, &details, &prevHash, &entryHash); err != nil {
			return fmt.Errorf("leer un evento de la bitácora: %w", err)
		}
		if prevHash != prev {
			return fmt.Errorf("%w: la fila %d enlaza con una huella distinta de la anterior", ErrChainBroken, id)
		}
		want := chainHash(occurredAt, actorID, action, entityType, entityID, beforeHash, afterHash, details, prevHash)
		if !strings.EqualFold(want, entryHash) {
			return fmt.Errorf("%w: la huella de la fila %d no coincide", ErrChainBroken, id)
		}
		prev = entryHash
	}
	return rows.Err()
}

// RecordRead registra una lectura de datos. La acción se deriva del tipo de
// entidad ("patient.read", "clinical_record.read") para que el historial de
// accesos se consulte siempre igual. Es el mecanismo que la fase clínica usará
// para dejar constancia de quién consultó una historia: una consulta a la
// historia se registra contra el paciente (entidad "patient", acción
// "patient.read") y el detalle lleva el identificador de la historia, para que
// la consulta por paciente siga siendo una sola búsqueda indexada.
func (w *Writer) RecordRead(ctx context.Context, actorID int64, entityType, entityID, details string) error {
	return w.Record(ctx, Entry{
		ActorID:    actorID,
		Action:     entityType + ".read",
		EntityType: entityType,
		EntityID:   entityID,
		Details:    details,
	})
}
