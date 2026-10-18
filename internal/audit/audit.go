// Package audit implementa el escritor del registro de auditoría.
//
// El registro es append-only: la tabla audit_log rechaza UPDATE y DELETE por
// medio de disparadores de la propia base, de modo que ni el administrador puede
// alterarlo. Este paquete nunca emite una sentencia de modificación ni de
// borrado; su única operación es insertar.
//
// La marca de tiempo la sella el servidor, en UTC, en el momento de la
// inserción. Nunca se acepta una fecha provista por el cliente, porque un reloj
// adelantado o atrasado permitiría retrofechar un registro.
package audit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Entry es un evento de auditoría listo para persistir. ActorID igual a cero
// significa que el evento no tiene un usuario asociado (por ejemplo, un intento
// de inicio de sesión fallido). BeforeHash y AfterHash son huellas del estado
// del objeto antes y después del cambio; Details es un texto libre en formato
// JSON que nunca debe contener secretos como contraseñas.
type Entry struct {
	ActorID    int64
	Action     string
	EntityType string
	EntityID   string
	BeforeHash string
	AfterHash  string
	Details    string
}

// Writer inserta eventos en la bitácora. El reloj es inyectable para que las
// pruebas sean deterministas; en producción siempre es el reloj del servidor.
type Writer struct {
	db  *sql.DB
	now func() time.Time
}

// NewWriter construye un escritor sobre la base indicada.
func NewWriter(db *sql.DB) *Writer {
	return &Writer{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// execer abstrae *sql.DB y *sql.Tx para que la misma inserción pueda ejecutarse
// dentro de una transacción junto con el cambio que la origina.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const insertSQL = `INSERT INTO audit_log
	(occurred_at, actor_id, action, entity_type, entity_id, before_hash, after_hash, details)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

// Record inserta un evento usando la conexión del escritor.
func (w *Writer) Record(ctx context.Context, e Entry) error {
	return w.record(ctx, w.db, e)
}

// RecordTx inserta un evento dentro de una transacción, de modo que el cambio y
// su rastro de auditoría se confirmen juntos o no se confirmen.
func (w *Writer) RecordTx(ctx context.Context, tx *sql.Tx, e Entry) error {
	return w.record(ctx, tx, e)
}

func (w *Writer) record(ctx context.Context, x execer, e Entry) error {
	if e.Action == "" {
		return errors.New("el evento de auditoría necesita una acción")
	}
	if e.EntityType == "" {
		return errors.New("el evento de auditoría necesita un tipo de entidad")
	}

	if _, err := x.ExecContext(ctx, insertSQL,
		w.now().UTC().Format(time.RFC3339Nano),
		nullableInt(e.ActorID),
		e.Action,
		e.EntityType,
		nullableString(e.EntityID),
		nullableString(e.BeforeHash),
		nullableString(e.AfterHash),
		nullableString(e.Details),
	); err != nil {
		return fmt.Errorf("insertar el evento de auditoría %q: %w", e.Action, err)
	}
	return nil
}

// HashState devuelve la huella de un estado serializable. Se usa para registrar
// el antes y el después sin guardar el contenido completo, y para detectar
// cambios. El llamador es responsable de no incluir secretos en v.
func HashState(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func nullableInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
