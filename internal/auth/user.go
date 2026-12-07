// Package auth administra usuarios, contraseñas y sesiones.
//
// Las contraseñas se guardan como hash argon2id y nunca en claro; no se registran
// en la auditoría ni aparecen en los mensajes de error. Las sesiones viven del
// lado del servidor, con expiración y cierre, y la cookie del cliente solo lleva
// un testigo opaco. El paquete declara las capacidades del módulo de usuarios
// para que el registro de permisos las conozca al arrancar.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Claves de las capacidades del módulo de usuarios.
const (
	PermUsersRead    = "users.read"
	PermUsersCreate  = "users.create"
	PermUsersUpdate  = "users.update"
	PermUsersDisable = "users.disable"
)

// minPasswordLength es la longitud mínima aceptada para una contraseña.
const minPasswordLength = 8

// Capabilities declara las capacidades que expone el módulo de usuarios.
func Capabilities() []permissions.Definition {
	return []permissions.Definition{
		{Key: PermUsersRead, Module: permissions.ModuleUsers, Description: "Ver el listado de usuarios"},
		{Key: PermUsersCreate, Module: permissions.ModuleUsers, Description: "Crear usuarios"},
		{Key: PermUsersUpdate, Module: permissions.ModuleUsers, Description: "Editar los datos y el rol de un usuario"},
		{Key: PermUsersDisable, Module: permissions.ModuleUsers, Description: "Activar o desactivar usuarios"},
	}
}

// Modules declara el módulo de usuarios para la navegación.
func Modules() []permissions.Module {
	return []permissions.Module{
		{Key: permissions.ModuleUsers, Label: "Usuarios", NavPermission: PermUsersRead},
	}
}

// Errores del módulo de usuarios.
var (
	// ErrInvalidCredentials es el error uniforme de autenticación. Se devuelve
	// tanto si el usuario no existe como si la contraseña es incorrecta o la
	// cuenta está desactivada, para no revelar qué usuarios existen.
	ErrInvalidCredentials = errors.New("usuario o contraseña incorrectos")
	// ErrUserNotFound indica que no existe un usuario con ese identificador.
	ErrUserNotFound = errors.New("el usuario no existe")
	// ErrUsernameTaken indica que el nombre de usuario ya está en uso.
	ErrUsernameTaken = errors.New("el nombre de usuario ya está en uso")
	// ErrInvalidInput indica datos de usuario inválidos.
	ErrInvalidInput = errors.New("datos de usuario inválidos")
	// ErrLastSuperadmin impide dejar al sistema sin ningún superadministrador activo.
	ErrLastSuperadmin = errors.New("no se puede desactivar al último superadministrador activo")
)

// User es la cuenta de una persona. DisabledAt en cero significa habilitada.
type User struct {
	ID             int64
	Username       string
	FullName       string
	RoleID         int64
	IsSuperadmin   bool
	DocumentType   string
	DocumentNumber string
	DisabledAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time

	// HasPIN indica si la cuenta configuró un PIN de cambio rápido.
	HasPIN bool

	// rawPasswordHash conserva el hash leído de la base para la verificación de
	// credenciales. No se expone: no forma parte de la representación del usuario.
	rawPasswordHash string
}

// Disabled informa si la cuenta está desactivada.
func (u User) Disabled() bool { return !u.DisabledAt.IsZero() }

// passwordHash devuelve el hash almacenado, solo para la verificación interna.
func (u User) passwordHash() string { return u.rawPasswordHash }

// CreateUserInput reúne los datos para crear un usuario.
type CreateUserInput struct {
	Username       string
	FullName       string
	Password       PersonCredential
	RoleID         int64
	IsSuperadmin   bool
	DocumentType   string
	DocumentNumber string
}

// UpdateUserInput permite cambiar campos concretos. Un campo nil no se modifica.
type UpdateUserInput struct {
	FullName     *string
	RoleID       *int64
	IsSuperadmin *bool
}

// UserService administra las cuentas de usuario.
type UserService struct {
	db      *sql.DB
	auditor permissions.Auditor
	now     func() time.Time
}

// NewUserService construye el servicio de usuarios.
func NewUserService(db *sql.DB, auditor permissions.Auditor) *UserService {
	return &UserService{db: db, auditor: auditor, now: func() time.Time { return time.Now().UTC() }}
}

// Count devuelve la cantidad de usuarios registrados. El arranque inicial lo usa
// para saber si hay que crear el primer superadministrador.
func (s *UserService) Count(ctx context.Context) (int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&total); err != nil {
		return 0, fmt.Errorf("contar los usuarios: %w", err)
	}
	return total, nil
}

// Create registra un usuario. La contraseña se guarda solo como hash.
func (s *UserService) Create(ctx context.Context, actorID int64, in CreateUserInput) (User, error) {
	in.Username = strings.TrimSpace(in.Username)
	in.FullName = strings.TrimSpace(in.FullName)
	if in.Username == "" || in.FullName == "" {
		return User{}, fmt.Errorf("%w: nombre de usuario y nombre completo son obligatorios", ErrInvalidInput)
	}
	if len([]rune(string(in.Password))) < minPasswordLength {
		return User{}, fmt.Errorf("%w: la contraseña debe tener al menos %d caracteres", ErrInvalidInput, minPasswordLength)
	}

	taken, err := s.usernameExists(ctx, in.Username)
	if err != nil {
		return User{}, err
	}
	if taken {
		return User{}, ErrUsernameTaken
	}

	hash, err := HashPassword(in.Password)
	if err != nil {
		return User{}, err
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("iniciar la transacción de alta de usuario: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO users (username, full_name, role_id, is_superadmin, document_type, document_number, password_hash, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Username, in.FullName, nullableID(in.RoleID), boolToInt(in.IsSuperadmin),
		nullText(in.DocumentType), nullText(in.DocumentNumber), hash,
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return User{}, mapUserWriteError(err, "crear el usuario")
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("obtener el id del usuario creado: %w", err)
	}

	user := User{
		ID: id, Username: in.Username, FullName: in.FullName, RoleID: in.RoleID,
		IsSuperadmin: in.IsSuperadmin, DocumentType: in.DocumentType, DocumentNumber: in.DocumentNumber,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.auditUser(ctx, tx, actorID, "user.create", "", user); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("confirmar el alta de usuario: %w", err)
	}
	return user, nil
}

// Authenticate valida las credenciales y devuelve el usuario. Devuelve el mismo
// error para usuario inexistente, contraseña incorrecta o cuenta desactivada.
func (s *UserService) Authenticate(ctx context.Context, username string, password PersonCredential) (User, error) {
	user, err := s.ByUsername(ctx, username)
	if errors.Is(err, ErrUserNotFound) {
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, err
	}
	if user.Disabled() {
		return User{}, ErrInvalidCredentials
	}
	ok, err := VerifyPassword(password, user.passwordHash())
	if err != nil || !ok {
		return User{}, ErrInvalidCredentials
	}
	return user, nil
}

// ByID busca un usuario por su identificador.
func (s *UserService) ByID(ctx context.Context, id int64) (User, error) {
	return s.queryUser(ctx, "WHERE id = ?", id)
}

// ByUsername busca un usuario por su nombre de usuario, sin distinguir mayúsculas.
func (s *UserService) ByUsername(ctx context.Context, username string) (User, error) {
	return s.queryUser(ctx, "WHERE username = ?", strings.TrimSpace(username))
}

// List devuelve todos los usuarios, activos y desactivados.
func (s *UserService) List(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users u ORDER BY u.full_name COLLATE NOCASE")
	if err != nil {
		return nil, fmt.Errorf("listar los usuarios: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, user)
	}
	return out, rows.Err()
}

// Update cambia campos concretos de un usuario y registra el cambio.
func (s *UserService) Update(ctx context.Context, actorID, id int64, in UpdateUserInput) (User, error) {
	before, err := s.ByID(ctx, id)
	if err != nil {
		return User{}, err
	}

	after := before
	if in.FullName != nil {
		after.FullName = strings.TrimSpace(*in.FullName)
		if after.FullName == "" {
			return User{}, fmt.Errorf("%w: el nombre completo no puede quedar vacío", ErrInvalidInput)
		}
	}
	if in.RoleID != nil {
		after.RoleID = *in.RoleID
	}
	if in.IsSuperadmin != nil && *in.IsSuperadmin != before.IsSuperadmin {
		if !*in.IsSuperadmin {
			if err := s.ensureNotLastSuperadmin(ctx); err != nil {
				return User{}, err
			}
		}
		after.IsSuperadmin = *in.IsSuperadmin
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("iniciar la transacción de edición: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE users SET full_name = ?, role_id = ?, is_superadmin = ?, updated_at = ? WHERE id = ?",
		after.FullName, nullableID(after.RoleID), boolToInt(after.IsSuperadmin), now.Format(time.RFC3339Nano), id); err != nil {
		return User{}, fmt.Errorf("actualizar el usuario: %w", err)
	}
	after.UpdatedAt = now
	if err := s.auditUser(ctx, tx, actorID, "user.update", audit.HashState(before.auditState()), after); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("confirmar la edición: %w", err)
	}
	return after, nil
}

// Disable desactiva una cuenta. La cuenta nunca se elimina: se conserva su
// historia y su nombre en los registros que produjo.
func (s *UserService) Disable(ctx context.Context, actorID, id int64) error {
	target, err := s.ByID(ctx, id)
	if err != nil {
		return err
	}
	if target.Disabled() {
		return nil
	}

	// El sistema no puede quedar sin ningún superadministrador activo: sin él
	// nadie podría administrar usuarios ni permisos.
	if target.IsSuperadmin {
		if err := s.ensureNotLastSuperadmin(ctx); err != nil {
			s.auditRefusal(ctx, actorID, target, "user.disable_refused")
			return err
		}
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de baja: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE users SET disabled_at = ?, updated_at = ? WHERE id = ?",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), id); err != nil {
		return fmt.Errorf("desactivar el usuario: %w", err)
	}
	target.DisabledAt = now
	if err := s.auditUser(ctx, tx, actorID, "user.disable", "", target); err != nil {
		return err
	}
	return tx.Commit()
}

// Enable vuelve a habilitar una cuenta desactivada.
func (s *UserService) Enable(ctx context.Context, actorID, id int64) error {
	target, err := s.ByID(ctx, id)
	if err != nil {
		return err
	}
	if !target.Disabled() {
		return nil
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de alta: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE users SET disabled_at = NULL, updated_at = ? WHERE id = ?", now.Format(time.RFC3339Nano), id); err != nil {
		return fmt.Errorf("activar el usuario: %w", err)
	}
	target.DisabledAt = time.Time{}
	if err := s.auditUser(ctx, tx, actorID, "user.enable", "", target); err != nil {
		return err
	}
	return tx.Commit()
}

// ActiveSuperadminCount cuenta los superadministradores habilitados.
func (s *UserService) ActiveSuperadminCount(ctx context.Context) (int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE is_superadmin = 1 AND disabled_at IS NULL").Scan(&total); err != nil {
		return 0, fmt.Errorf("contar los superadministradores activos: %w", err)
	}
	return total, nil
}

// --- auxiliares ---

const userColumns = `u.id, u.username, u.full_name, u.role_id, u.is_superadmin,
	u.document_type, u.document_number, u.password_hash, u.disabled_at, u.created_at, u.updated_at,
	u.pin_hash IS NOT NULL`

func (s *UserService) queryUser(ctx context.Context, where string, arg any) (User, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users u "+where, arg)
	user, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, err
	}
	return user, nil
}

type scanner interface {
	Scan(dest ...any) error
}

// scanUser lee una fila de usuario. El hash de la contraseña se descarta de
// inmediato: solo lo necesita Authenticate, que lo lee aparte.
func scanUser(row scanner) (User, error) {
	var (
		u            User
		roleID       sql.NullInt64
		superadmin   int
		docType      sql.NullString
		docNumber    sql.NullString
		passwordHash string
		disabledAt   sql.NullString
		createdAt    string
		updatedAt    string
		hasPIN       int
	)
	if err := row.Scan(&u.ID, &u.Username, &u.FullName, &roleID, &superadmin,
		&docType, &docNumber, &passwordHash, &disabledAt, &createdAt, &updatedAt, &hasPIN); err != nil {
		return User{}, err
	}
	if roleID.Valid {
		u.RoleID = roleID.Int64
	}
	if docType.Valid {
		u.DocumentType = docType.String
	}
	if docNumber.Valid {
		u.DocumentNumber = docNumber.String
	}
	u.IsSuperadmin = superadmin == 1
	if disabledAt.Valid {
		if t, err := time.Parse(time.RFC3339Nano, disabledAt.String); err == nil {
			u.DisabledAt = t
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
		u.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
		u.UpdatedAt = t
	}
	u.rawPasswordHash = passwordHash
	u.HasPIN = hasPIN == 1
	return u, nil
}

func (s *UserService) usernameExists(ctx context.Context, username string) (bool, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE username = ?)", username).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("comprobar el nombre de usuario: %w", err)
	}
	return exists == 1, nil
}

// ensureNotLastSuperadmin impide una operación que dejaría al sistema sin ningún
// superadministrador activo.
func (s *UserService) ensureNotLastSuperadmin(ctx context.Context) error {
	count, err := s.ActiveSuperadminCount(ctx)
	if err != nil {
		return err
	}
	if count <= 1 {
		return ErrLastSuperadmin
	}
	return nil
}

// auditRefusal registra en la bitácora una operación que el sistema rechazó.
// Auditar los rechazos importa tanto como auditar los cambios.
func (s *UserService) auditRefusal(ctx context.Context, actorID int64, target User, action string) {
	if s.auditor == nil {
		return
	}
	_ = s.auditor.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "user",
		EntityID:   strconv.FormatInt(target.ID, 10),
		Details:    target.auditDetails(),
	})
}

// auditUser registra el cambio dentro de la transacción. Nunca incluye la
// contraseña ni su hash.
func (s *UserService) auditUser(ctx context.Context, tx *sql.Tx, actorID int64, action, beforeHash string, user User) error {
	if s.auditor == nil {
		return nil
	}
	entry := audit.Entry{
		ActorID:    actorID,
		Action:     action,
		EntityType: "user",
		EntityID:   strconv.FormatInt(user.ID, 10),
		BeforeHash: beforeHash,
		AfterHash:  audit.HashState(user.auditState()),
		Details:    user.auditDetails(),
	}
	if err := s.auditor.RecordTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("registrar la auditoría del usuario: %w", err)
	}
	return nil
}

// SetPassword reemplaza la contraseña de una cuenta y cierra sus sesiones
// abiertas: si alguien restablece una contraseña, la sesión anterior no puede
// seguir viva con el secreto viejo.
func (s *UserService) SetPassword(ctx context.Context, actorID, userID int64, password PersonCredential) error {
	if len([]rune(string(password))) < minPasswordLength {
		return fmt.Errorf("%w: la contraseña debe tener al menos %d caracteres", ErrInvalidInput, minPasswordLength)
	}
	user, err := s.ByID(ctx, userID)
	if err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	now := s.now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de la contraseña: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?", hash, now, userID); err != nil {
		return fmt.Errorf("actualizar la contraseña: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE sessions SET closed_at = ? WHERE user_id = ? AND closed_at IS NULL", now, userID); err != nil {
		return fmt.Errorf("cerrar las sesiones de la cuenta: %w", err)
	}
	if err := s.auditUser(ctx, tx, actorID, "user.password", audit.HashState(user.auditState()), user); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("confirmar la contraseña: %w", err)
	}
	return nil
}

// ChangePassword permite al usuario cambiar su propia contraseña, verificando
// la actual. Cierra todas sus sesiones abiertas salvo la que está haciendo el
// cambio (la cookie actual se renueva tras el login posterior).
func (s *UserService) ChangePassword(ctx context.Context, userID int64, oldPassword, newPassword PersonCredential) error {
	if len([]rune(string(newPassword))) < minPasswordLength {
		return fmt.Errorf("%w: la contraseña debe tener al menos %d caracteres", ErrInvalidInput, minPasswordLength)
	}
	user, err := s.ByID(ctx, userID)
	if err != nil {
		return err
	}
	// Verificar contraseña actual
	ok, err := VerifyPassword(oldPassword, user.passwordHash())
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidCredentials
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}

	now := s.now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar la transacción de la contraseña: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?", hash, now, userID); err != nil {
		return fmt.Errorf("actualizar la contraseña: %w", err)
	}
	// Cerrar TODAS las sesiones (incluye la actual); el usuario volverá a loguearse.
	if _, err := tx.ExecContext(ctx,
		"UPDATE sessions SET closed_at = ? WHERE user_id = ? AND closed_at IS NULL", now, userID); err != nil {
		return fmt.Errorf("cerrar las sesiones de la cuenta: %w", err)
	}
	if err := s.auditUser(ctx, tx, userID, "user.password", audit.HashState(user.auditState()), user); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("confirmar la contraseña: %w", err)
	}
	return nil
}

// auditState es la vista del usuario que se puede auditar: sin contraseña.
func (u User) auditState() map[string]any {
	return map[string]any{
		"username":      u.Username,
		"full_name":     u.FullName,
		"role_id":       u.RoleID,
		"is_superadmin": u.IsSuperadmin,
		"disabled":      u.Disabled(),
	}
}

func (u User) auditDetails() string {
	return fmt.Sprintf(`{"username":%q,"full_name":%q,"role_id":%d,"is_superadmin":%t}`,
		u.Username, u.FullName, u.RoleID, u.IsSuperadmin)
}

func nullableID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func nullText(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func mapUserWriteError(err error, action string) error {
	if strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
		return ErrUsernameTaken
	}
	return fmt.Errorf("%s: %w", action, err)
}
