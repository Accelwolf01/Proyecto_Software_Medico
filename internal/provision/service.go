// Package provision arma el sistema inicial de un consultorio: los roles de
// trabajo, las cuentas genéricas de médico y secretaría, y opcionalmente un
// juego de pacientes de demostración con historia clínica firmada.
//
// El paquete es idempotente a propósito. El asistente de primer arranque lo usa
// una vez, y el comando `consultorios.exe demo` lo vuelve a usar más tarde para
// cargar los pacientes de prueba sin duplicar nada.
package provision

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// Nombres de las cuentas genéricas. Son estables: el comando demo las busca por
// nombre de usuario y la documentación las nombra así.
const (
	DoctorUsername    = "doctor"
	SecretaryUsername = "secretaria"
)

// Account describe una cuenta genérica del sistema inicial.
type Account struct {
	Username string `json:"username"`
	FullName string `json:"full_name"`
	Role     string `json:"role"`
	// Password solo viaja cuando la cuenta se acaba de crear. Una cuenta que ya
	// existía conserva su contraseña y el asistente no la vuelve a mostrar.
	Password string `json:"password,omitempty"`
	Created  bool   `json:"created"`
}

// Structure es el resultado de asegurar la estructura inicial.
type Structure struct {
	Accounts []Account
	// DoctorID es la cuenta que firma las historias de demostración.
	DoctorID int64
}

// Service arma el sistema inicial sobre los servicios ya construidos.
type Service struct {
	db        *sql.DB
	users     *auth.UserService
	perms     *permissions.Service
	catalog   *catalog.Service
	patients  *patients.Service
	clinical  *clinical.Service
	documents *documents.Service
}

// NewService construye el aprovisionador. Todos los servicios son obligatorios:
// el arranque inicial no debe quedar a medias por una dependencia olvidada.
func NewService(db *sql.DB, users *auth.UserService, perms *permissions.Service,
	cat *catalog.Service, patientSvc *patients.Service, clinicalSvc *clinical.Service, docs *documents.Service) *Service {
	return &Service{db: db, users: users, perms: perms, catalog: cat, patients: patientSvc, clinical: clinicalSvc, documents: docs}
}

// EnsureStructure crea los roles de trabajo y las cuentas genéricas si faltan.
// No pisa nada existente: si un consultorio ya renombró o ajustó sus roles, esa
// decisión se respeta. primarySpecialty es la especialidad que se le asigna al
// médico genérico cuando todavía no ejerce ninguna.
func (s *Service) EnsureStructure(ctx context.Context, actorID int64, primarySpecialty string) (Structure, error) {
	doctorRole, err := s.ensureRole(ctx, actorID, "Médico", permissions.PresetProfessional,
		"Atiende pacientes y escribe la historia clínica.")
	if err != nil {
		return Structure{}, err
	}
	secretaryRole, err := s.ensureRole(ctx, actorID, "Secretaría", permissions.PresetSecretary,
		"Registra pacientes y administra la agenda, sin acceso a la historia clínica.")
	if err != nil {
		return Structure{}, err
	}

	doctor, doctorCreated, err := s.ensureUser(ctx, actorID, DoctorUsername, "Doctor Genérico", doctorRole.ID)
	if err != nil {
		return Structure{}, err
	}
	secretary, secretaryCreated, err := s.ensureUser(ctx, actorID, SecretaryUsername, "Secretaría Genérica", secretaryRole.ID)
	if err != nil {
		return Structure{}, err
	}

	// El médico genérico tiene que poder recibir citas: si no ejerce ninguna
	// especialidad, se le asigna la del perfil del consultorio.
	codes, err := s.catalog.SpecialtiesForUser(ctx, doctor.user.ID)
	if err != nil {
		return Structure{}, err
	}
	if len(codes) == 0 && strings.TrimSpace(primarySpecialty) != "" {
		if _, err := s.catalog.SetUserSpecialties(ctx, actorID, doctor.user.ID, []string{primarySpecialty}); err != nil {
			return Structure{}, err
		}
	}

	accounts := []Account{
		{
			Username: doctor.user.Username,
			FullName: doctor.user.FullName,
			Role:     doctorRole.Name,
			Password: doctor.password,
			Created:  doctorCreated,
		},
		{
			Username: secretary.user.Username,
			FullName: secretary.user.FullName,
			Role:     secretaryRole.Name,
			Password: secretary.password,
			Created:  secretaryCreated,
		},
	}

	// Publicar plantillas clínicas v1 (receta, incapacidad, recomendaciones).
	// Usamos el médico genérico como actor para el published_by.
	if s.documents != nil {
		if err := s.EnsureClinicalTemplates(ctx, doctor.user.ID, s.documents); err != nil {
			return Structure{}, fmt.Errorf("publicar plantillas clínicas: %w", err)
		}
	}

	return Structure{Accounts: accounts, DoctorID: doctor.user.ID}, nil
}

// SeedDemoPatientsOnly crea cinco pacientes de demostración en el padrón
// SIN historia clínica. Es idempotente: si ya existen pacientes con
// document_type = 'DEMO', no agrega nada. Se usa en el asistente para que
// el consultorio arranque con datos de prueba editables/borrables.
func (s *Service) SeedDemoPatientsOnly(ctx context.Context, actorID int64) (int, error) {
	var existentes int
	if err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM patients WHERE document_type = ?", demoDocumentType).Scan(&existentes); err != nil {
		return 0, fmt.Errorf("verificar los pacientes de demostración: %w", err)
	}
	if existentes > 0 {
		return 0, nil
	}

	for _, demo := range DemoPatients() {
		_, err := s.patients.Create(ctx, actorID, patients.Input{
			FullName:       demo.fullName,
			DocumentType:   demoDocumentType,
			DocumentNumber: demo.documentNumber,
			BirthDate:      demo.birthDate,
			Phone:          demo.phone,
			Address:        demo.address,
			Email:          demo.email,
		})
		if err != nil {
			return 0, fmt.Errorf("crear el paciente de demostración %q: %w", demo.fullName, err)
		}
	}
	return len(DemoPatients()), nil
}

// ensureRole devuelve el rol con ese nombre, creándolo desde la plantilla si no
// existe. Se busca por nombre y no por plantilla porque el rol puede haber sido
// ajustado a mano después del arranque.
func (s *Service) ensureRole(ctx context.Context, actorID int64, name, presetKey, description string) (permissions.Role, error) {
	roles, err := s.perms.ListRoles(ctx)
	if err != nil {
		return permissions.Role{}, err
	}
	for _, role := range roles {
		if strings.EqualFold(role.Name, name) {
			return role, nil
		}
	}
	role, err := s.perms.CreateRole(ctx, actorID, permissions.CreateRoleInput{
		Name:        name,
		Description: description,
		PresetKey:   presetKey,
	})
	if err != nil {
		return permissions.Role{}, fmt.Errorf("crear el rol %q: %w", name, err)
	}
	return role, nil
}

type provisionedUser struct {
	user     auth.User
	password string
}

// GenericAccountPassword es la contraseña fija para las cuentas genéricas
// (doctor y secretaria). Se usa solo en el aprovisionamiento inicial y en el
// comando demo; el administrador puede cambiarla después.
const GenericAccountPassword = "12345678"

// ensureUser devuelve la cuenta con ese nombre de usuario, creándola con una
// contraseña si no existe. Para las cuentas genéricas (doctor, secretaria)
// usa una contraseña fija simple; para otras cuentas generaría una aleatoria
// (aunque hoy no se usa para otras).
func (s *Service) ensureUser(ctx context.Context, actorID int64, username, fullName string, roleID int64) (provisionedUser, bool, error) {
	existing, err := s.users.ByUsername(ctx, username)
	if err == nil {
		return provisionedUser{user: existing}, false, nil
	}
	if err != auth.ErrUserNotFound {
		return provisionedUser{}, false, err
	}

	// Cuentas genéricas usan contraseña fija simple
	password := GenericAccountPassword
	user, err := s.users.Create(ctx, actorID, auth.CreateUserInput{
		Username: username,
		FullName: fullName,
		Password: auth.PersonCredential(password),
		RoleID:   roleID,
	})
	if err != nil {
		return provisionedUser{}, false, fmt.Errorf("crear la cuenta %q: %w", username, err)
	}
	return provisionedUser{user: user, password: password}, true, nil
}
