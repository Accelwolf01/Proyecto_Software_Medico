package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// El rescate del administrador existe para que un consultorio no quede fuera de
// sus propias historias clínicas. Sin llave del consultorio (DA-4), no puede
// depender de ningún secreto: la confianza está puesta en la presencia física
// sobre la máquina que guarda la base. A cambio, deja un registro imborrable en
// la bitácora, con la marca de tiempo del servidor y la máquina donde se hizo.

var (
	// ErrNoActiveSuperadmin indica que no hay ninguna cuenta de superadministrador
	// activa. Sin rescate posible por esta vía, hay que revisar la base.
	ErrNoActiveSuperadmin = errors.New("no hay ningún superadministrador activo para rescatar")
	// ErrAmbiguousSuperadmin obliga a elegir cuando hay más de una cuenta con ese
	// poder: el rescate no adivina a quién pertenece la máquina.
	ErrAmbiguousSuperadmin = errors.New("hay más de un superadministrador activo: hay que indicar cuál se rescata")
	// ErrRecoveryTargetNotSuperadmin protege contra convertir el rescate en un
	// cambio de contraseña arbitrario sobre cualquier cuenta.
	ErrRecoveryTargetNotSuperadmin = errors.New("la cuenta indicada no es un superadministrador activo")
)

// Superadmin es una cuenta activa con todos los permisos, tal como la ve el
// comando de rescate para mostrar y elegir.
type Superadmin struct {
	ID       int64
	Username string
	FullName string
}

// RecoveryInput reúne lo necesario para el rescate. Username vacío significa
// "la única cuenta de superadministrador activa"; con más de una, es
// obligatorio indicarla. Host es la máquina donde se ejecutó el comando y queda
// en la bitácora.
type RecoveryInput struct {
	Username string
	Password PersonCredential
	Host     string
}

// RecoveryResult describe lo que el rescate cambió, para que el comando lo
// informe sin volver a leer la base.
type RecoveryResult struct {
	UserID         int64
	Username       string
	FullName       string
	SessionsClosed int64
	RecoveredAt    time.Time
}

// rowsQueryer abstrae la base y la transacción.
type rowsQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ActiveSuperadmins lista las cuentas de superadministrador habilitadas.
func ActiveSuperadmins(ctx context.Context, db *sql.DB) ([]Superadmin, error) {
	return queryActiveSuperadmins(ctx, db)
}

func queryActiveSuperadmins(ctx context.Context, q rowsQueryer) ([]Superadmin, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, username, full_name FROM users
		 WHERE is_superadmin = 1 AND disabled_at IS NULL
		 ORDER BY full_name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("listar los superadministradores activos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Superadmin
	for rows.Next() {
		var admin Superadmin
		if err := rows.Scan(&admin.ID, &admin.Username, &admin.FullName); err != nil {
			return nil, fmt.Errorf("leer un superadministrador activo: %w", err)
		}
		out = append(out, admin)
	}
	return out, rows.Err()
}

// RecoverSuperadmin fija una contraseña nueva, cierra las sesiones abiertas de
// esa cuenta y deja el rescate en la bitácora, todo en una sola transacción.
//
// No comprueba si el servidor está detenido: SQLite serializa la escritura y la
// operación es segura aunque ocurra en paralelo. La detención del servidor es
// una condición operativa del procedimiento, no un requisito técnico que este
// código pueda verificar de forma confiable con la base abierta.
func RecoverSuperadmin(ctx context.Context, db *sql.DB, auditor permissions.Auditor, in RecoveryInput) (RecoveryResult, error) {
	username := strings.TrimSpace(in.Username)
	if len([]rune(string(in.Password))) < minPasswordLength {
		return RecoveryResult{}, fmt.Errorf("%w: la contraseña debe tener al menos %d caracteres", ErrInvalidInput, minPasswordLength)
	}

	// La derivación de la contraseña es deliberadamente lenta: se hace antes de
	// abrir la transacción para no retener la única conexión de escritura.
	hash, err := HashPassword(in.Password)
	if err != nil {
		return RecoveryResult{}, err
	}

	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return RecoveryResult{}, fmt.Errorf("iniciar la transacción de rescate: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	admins, err := queryActiveSuperadmins(ctx, tx)
	if err != nil {
		return RecoveryResult{}, err
	}
	target, err := chooseRecoveryTarget(ctx, tx, admins, username)
	if err != nil {
		return RecoveryResult{}, err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, pin_hash = NULL, updated_at = ? WHERE id = ?`,
		hash, stamp, target.ID); err != nil {
		return RecoveryResult{}, fmt.Errorf("fijar la contraseña nueva: %w", err)
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE sessions SET closed_at = ? WHERE user_id = ? AND closed_at IS NULL`,
		stamp, target.ID)
	if err != nil {
		return RecoveryResult{}, fmt.Errorf("cerrar las sesiones del administrador: %w", err)
	}
	closed, err := res.RowsAffected()
	if err != nil {
		return RecoveryResult{}, fmt.Errorf("contar las sesiones cerradas: %w", err)
	}

	details, err := json.Marshal(map[string]any{
		"method":          "physical_presence",
		"username":        target.Username,
		"host":            strings.TrimSpace(in.Host),
		"sessions_closed": closed,
		"pin_cleared":     true,
	})
	if err != nil {
		return RecoveryResult{}, fmt.Errorf("preparar el detalle del rescate: %w", err)
	}
	// ActorID cero deja actor_id NULL: el rescate no lo hizo una persona
	// autenticada, lo hizo quien tenía acceso físico a la máquina. La bitácora
	// no admite actualizaciones ni borrados, y la fila entra en la cadena de
	// hashes como cualquier otra.
	if err := auditor.RecordTx(ctx, tx, audit.Entry{
		Action:     "admin.recover",
		EntityType: "user",
		EntityID:   strconv.FormatInt(target.ID, 10),
		Details:    string(details),
	}); err != nil {
		return RecoveryResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return RecoveryResult{}, fmt.Errorf("confirmar el rescate: %w", err)
	}
	return RecoveryResult{
		UserID:         target.ID,
		Username:       target.Username,
		FullName:       target.FullName,
		SessionsClosed: closed,
		RecoveredAt:    now,
	}, nil
}

// chooseRecoveryTarget aplica la regla del procedimiento: con una sola cuenta
// activa se rescata esa; con varias, hay que nombrarla. Nunca elige por
// conveniencia.
func chooseRecoveryTarget(ctx context.Context, q rowsQueryer, admins []Superadmin, username string) (Superadmin, error) {
	if len(admins) == 0 {
		return Superadmin{}, ErrNoActiveSuperadmin
	}
	if username == "" {
		if len(admins) > 1 {
			return Superadmin{}, fmt.Errorf("%w: %s", ErrAmbiguousSuperadmin, adminNames(admins))
		}
		return admins[0], nil
	}
	for _, admin := range admins {
		if strings.EqualFold(admin.Username, username) {
			return admin, nil
		}
	}
	var exists int
	err := q.QueryRowContext(ctx, "SELECT 1 FROM users WHERE username = ?", username).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return Superadmin{}, fmt.Errorf("%w: %q", ErrUserNotFound, username)
	}
	if err != nil {
		return Superadmin{}, fmt.Errorf("verificar la cuenta indicada: %w", err)
	}
	return Superadmin{}, fmt.Errorf("%w: %q", ErrRecoveryTargetNotSuperadmin, username)
}

// adminNames arma la lista que el error muestra, para que el operador sepa qué
// nombres puede indicar sin abrir la base por su cuenta.
func adminNames(admins []Superadmin) string {
	names := make([]string, 0, len(admins))
	for _, admin := range admins {
		names = append(names, admin.Username)
	}
	return strings.Join(names, ", ")
}
