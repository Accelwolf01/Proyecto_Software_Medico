// Package provision arma el sistema inicial de un consultorio.
package provision

import (
	"context"
	"errors"
	"fmt"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
)

// EnsureClinicalTemplates publica las plantillas v1 de los documentos clínicos
// que el médico emite al terminar la atención (receta, incapacidad, recomendaciones).
// Es idempotente: si la plantilla ya existe publicada, no hace nada.
// Necesita un actor real (published_by) por eso no puede ir en la migración.
func (s *Service) EnsureClinicalTemplates(ctx context.Context, actorID int64, docs *documents.Service) error {
	if docs == nil {
		return nil // sin servicio de documentos no hay plantillas
	}

	// receta (prescription)
	if err := s.ensureClinicalTemplate(ctx, actorID, docs, documents.TypeInput{
		Code:            "prescription",
		Name:            "Receta médica",
		NumberPrefix:    "REC",
		RequiresPatient: true,
	}, documents.VersionInput{
		Title:      "Receta médica v1",
		Body:       prescriptionTemplateV1(),
		ChangeNote: "Versión inicial",
	}); err != nil {
		return fmt.Errorf("plantilla receta: %w", err)
	}

	// incapacidad
	if err := s.ensureClinicalTemplate(ctx, actorID, docs, documents.TypeInput{
		Code:            "incapacity",
		Name:            "Incapacidad",
		NumberPrefix:    "INC",
		RequiresPatient: true,
	}, documents.VersionInput{
		Title:      "Incapacidad v1",
		Body:       incapacityTemplateV1(),
		ChangeNote: "Versión inicial",
	}); err != nil {
		return fmt.Errorf("plantilla incapacidad: %w", err)
	}

	// recomendaciones
	if err := s.ensureClinicalTemplate(ctx, actorID, docs, documents.TypeInput{
		Code:            "recommendations",
		Name:            "Recomendaciones",
		NumberPrefix:    "RMD",
		RequiresPatient: true,
	}, documents.VersionInput{
		Title:      "Recomendaciones v1",
		Body:       recommendationsTemplateV1(),
		ChangeNote: "Versión inicial",
	}); err != nil {
		return fmt.Errorf("plantilla recomendaciones: %w", err)
	}

	return nil
}

// EnsureClinicalTemplatesAtStartup publica las plantillas clínicas en una
// instalación que ya pasó el asistente. La migración agrega los tipos, pero la
// plantilla necesita un autor real (published_by) que la migración no puede
// inventar. Se elige el médico genérico y, si no existe, el primer
// superadministrador activo. Es idempotente y no aborta el arranque.
func (s *Service) EnsureClinicalTemplatesAtStartup(ctx context.Context, docs *documents.Service) error {
	if docs == nil {
		return nil
	}
	if doctor, err := s.users.ByUsername(ctx, DoctorUsername); err == nil {
		return s.EnsureClinicalTemplates(ctx, doctor.ID, docs)
	} else if !errors.Is(err, auth.ErrUserNotFound) {
		return err
	}
	users, err := s.users.List(ctx)
	if err != nil {
		return err
	}
	for _, user := range users {
		if user.IsSuperadmin && user.DisabledAt.IsZero() {
			return s.EnsureClinicalTemplates(ctx, user.ID, docs)
		}
	}
	return nil
}

func (s *Service) ensureClinicalTemplate(ctx context.Context, actorID int64, docs *documents.Service, typeIn documents.TypeInput, verIn documents.VersionInput) error { // 1. Intentar crear el tipo; si ya existe, ignorar el error
	_, err := docs.CreateType(ctx, actorID, typeIn)
	if err != nil && !errors.Is(err, documents.ErrTypeCodeTaken) {
		return fmt.Errorf("crear tipo %s: %w", typeIn.Code, err)
	}

	// 2. Verificar si ya hay versión publicada
	_, _, err = docs.CurrentVersion(ctx, typeIn.Code)
	if err == nil {
		// Ya hay versión publicada, nada que hacer
		return nil
	}
	if !errors.Is(err, documents.ErrTemplateNotFound) {
		return fmt.Errorf("verificar versión actual %s: %w", typeIn.Code, err)
	}

	// 3. Publicar versión 1 (crea la plantilla si no existe)
	_, err = docs.PublishVersion(ctx, actorID, typeIn.Code, verIn)
	if err != nil {
		return fmt.Errorf("publicar versión %s: %w", typeIn.Code, err)
	}

	return nil
}

func prescriptionTemplateV1() string {
	return `RECETA MÉDICA

{{profesional}}
{{fecha}}

Paciente: {{paciente}}
Documento: {{paciente_documento}}

Medicamentos:
{{medicamentos}}

Firma: {{profesional}}`
}

func incapacityTemplateV1() string {
	return `CERTIFICADO DE INCAPACIDAD

{{profesional}}
{{fecha}}

Paciente: {{paciente}}
Documento: {{paciente_documento}}

Se certifica que el paciente presenta incapacidad laboral por {{dias}} día(s).

Motivo: {{motivo}}
Diagnóstico: {{diagnostico}}
Observaciones: {{observaciones}}

Firma: {{profesional}}`
}

func recommendationsTemplateV1() string {
	return `RECOMENDACIONES MÉDICAS

{{profesional}}
{{fecha}}

Paciente: {{paciente}}
Documento: {{paciente_documento}}

Diagnóstico: {{diagnostico}}

Recomendaciones:
{{recomendaciones}}

Firma: {{profesional}}`
}
