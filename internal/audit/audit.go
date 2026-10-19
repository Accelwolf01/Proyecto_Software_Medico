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

// ErrChainBroken indica que la bitácora de auditoría fue alterada por fuera de
// la aplicación: una fila no coincide con su propia huella o rompe el enlace con
// la anterior.
var ErrChainBroken = errors.New("la bitácora de auditoría fue alterada por fuera de la aplicación")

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
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const insertSQL = `INSERT INTO audit_log
	(occurred_at, actor_id, action, entity_type, entity_id, before_hash, after_hash, details, prev_hash, entry_hash)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// Record inserta un evento en una transacción propia.
//
// La transacción no es decorativa: leer el último evento e insertar el nuevo son
// dos sentencias, y con una sola conexión otra goroutine puede leer la misma
// huella anterior entre ambas, bifurcando la cadena. Al sostener la conexión
// desde la lectura hasta el commit, las inserciones sueltas —inicio y cierre de
// sesión, rechazos, lecturas— se serializan y la cadena queda lineal.
func (w *Writer) Record(ctx context.Context, e Entry) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de auditoría: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := w.record(ctx, tx, e); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("confirmar el evento de auditoría: %w", err)
	}
	return nil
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

	at := w.now().UTC().Format(time.RFC3339Nano)

	// Encadenamiento: se lee la huella del último evento y se sella este con la
	// suya, que a su vez incluye la anterior. La lectura y la inserción van sobre
	// el mismo x (base o transacción) para que el enlace sea coherente con el alta.
	prevHash, err := lastEntryHash(ctx, x)
	if err != nil {
		return err
	}
	entryHash := chainHash(at, e.ActorID, e.Action, e.EntityType, e.EntityID, e.BeforeHash, e.AfterHash, e.Details, prevHash)

	if _, err := x.ExecContext(ctx, insertSQL,
		at,
		nullableInt(e.ActorID),
		e.Action,
		e.EntityType,
		nullableString(e.EntityID),
		nullableString(e.BeforeHash),
		nullableString(e.AfterHash),
		nullableString(e.Details),
		nullableString(prevHash),
		nullableString(entryHash),
	); err != nil {
		return fmt.Errorf("insertar el evento de auditoría %q: %w", e.Action, err)
	}
	return nil
}

// lastEntryHash devuelve la huella del último evento encadenado, o "" si la
// bitácora todavía no tiene ninguno.
func lastEntryHash(ctx context.Context, x execer) (string, error) {
	var h string
	err := x.QueryRowContext(ctx, "SELECT COALESCE(entry_hash, '') FROM audit_log ORDER BY id DESC LIMIT 1").Scan(&h)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("leer la huella del último evento de auditoría: %w", err)
	}
	return h, nil
}

// chainHash calcula la huella encadenada (hex SHA-256) de un evento: su contenido
// canónico más la huella del evento anterior. Usa los mismos valores normalizados
// que se persisten (los vacíos como cadena vacía) para que la verificación
// posterior coincida exactamente.
func chainHash(occurredAt string, actorID int64, action, entityType, entityID, beforeHash, afterHash, details, prevHash string) string {
	canonical := fmt.Sprintf(
		"occurred_at=%s|actor_id=%d|action=%s|entity_type=%s|entity_id=%s|before_hash=%s|after_hash=%s|details=%s|prev_hash=%s",
		occurredAt, actorID, action, entityType, entityID, beforeHash, afterHash, details, prevHash)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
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
