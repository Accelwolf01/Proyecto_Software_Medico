package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// --- Manejadores de pacientes ---

// patientRequest es el cuerpo de alta o edición de un paciente.
type patientRequest struct {
	FullName              string            `json:"full_name"`
	DocumentType          string            `json:"document_type"`
	DocumentNumber        string            `json:"document_number"`
	BirthDate             string            `json:"birth_date"`
	Phone                 string            `json:"phone"`
	Address               string            `json:"address"`
	Email                 string            `json:"email"`
	EmergencyContactName  string            `json:"emergency_contact_name"`
	EmergencyContactPhone string            `json:"emergency_contact_phone"`
	FieldValues           map[string]string `json:"field_values"`
}

func (in patientRequest) input() patients.Input {
	return patients.Input{
		FullName:              in.FullName,
		DocumentType:          in.DocumentType,
		DocumentNumber:        in.DocumentNumber,
		BirthDate:             in.BirthDate,
		Phone:                 in.Phone,
		Address:               in.Address,
		Email:                 in.Email,
		EmergencyContactName:  in.EmergencyContactName,
		EmergencyContactPhone: in.EmergencyContactPhone,
		FieldValues:           in.FieldValues,
	}
}

func (s *server) handleListPatients(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	query := patients.ListQuery{
		Query:           strings.TrimSpace(r.URL.Query().Get("q")),
		IncludeDisabled: r.URL.Query().Get("include_disabled") == "1",
	}
	items, err := s.opts.Patients.List(r.Context(), query)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	payload := make([]map[string]any, 0, len(items))
	for _, p := range items {
		payload = append(payload, patientJSON(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"patients": payload, "count": len(payload)})
}

func (s *server) handleGetPatient(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	patient, err := s.opts.Patients.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// Abrir la ficha deja registro: alimenta el historial de accesos del paciente.
	s.auditEvent(r, currentRequest(r).user.ID, "patient.read", "patient", strconv.FormatInt(id, 10), "")
	writeJSON(w, http.StatusOK, map[string]any{"patient": patientJSON(patient)})
}

func (s *server) handleCreatePatient(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	var in patientRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	patient, err := s.opts.Patients.Create(r.Context(), currentRequest(r).user.ID, in.input())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"patient": patientJSON(patient)})
}

func (s *server) handleUpdatePatient(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in patientRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	patient, err := s.opts.Patients.Update(r.Context(), currentRequest(r).user.ID, id, in.input())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"patient": patientJSON(patient)})
}

func (s *server) handleDisablePatient(w http.ResponseWriter, r *http.Request) {
	s.setPatientDisabled(w, r, true)
}

func (s *server) handleEnablePatient(w http.ResponseWriter, r *http.Request) {
	s.setPatientDisabled(w, r, false)
}

func (s *server) setPatientDisabled(w http.ResponseWriter, r *http.Request, disabled bool) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	actor := currentRequest(r).user.ID
	var err error
	if disabled {
		err = s.opts.Patients.Disable(r.Context(), actor, id)
	} else {
		err = s.opts.Patients.Enable(r.Context(), actor, id)
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	patient, err := s.opts.Patients.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"patient": patientJSON(patient)})
}

// --- Fallecimiento del titular ---

// deceasedRequest es el cuerpo del registro de fallecimiento.
type deceasedRequest struct {
	Date   string `json:"date"`
	Reason string `json:"reason"`
}

// handleMarkPatientDeceased registra el fallecimiento del titular. Es lo que
// habilita el acceso de familiares y causahabientes a la historia clínica.
func (s *server) handleMarkPatientDeceased(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in deceasedRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	patient, err := s.opts.Patients.MarkDeceased(r.Context(), currentRequest(r).user.ID, id,
		patients.DeceasedInput{Date: in.Date, Reason: in.Reason})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// El servicio deja la constancia de auditoría patient.deceased.
	writeJSON(w, http.StatusOK, map[string]any{"patient": patientJSON(patient)})
}

// --- Odontograma (FDI) ---

// toothRequest es el cuerpo para registrar un diente.
type toothRequest struct {
	Code string `json:"code"`
}

// surfaceFindingRequest es el cuerpo para registrar un hallazgo de superficie.
type surfaceFindingRequest struct {
	ToothID     int64  `json:"tooth_id"`
	Surface     string `json:"surface"`
	Description string `json:"description"`
	Detail      string `json:"detail"`
}

// resolveRequest es el cuerpo para resolver un diente o hallazgo.
type resolveRequest struct {
	Reason string `json:"reason"`
}

// handleListTeeth devuelve los dientes vigentes del paciente (para el odontograma).
func (s *server) handleListTeeth(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	teeth, err := s.opts.Patients.CurrentTeeth(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	payload := make([]map[string]any, 0, len(teeth))
	for _, t := range teeth {
		payload = append(payload, toothJSON(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"teeth": payload, "count": len(payload)})
}

// handleRecordTooth registra un diente en el odontograma del paciente.
func (s *server) handleRecordTooth(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in toothRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	tooth, err := s.opts.Patients.RecordTooth(r.Context(), currentRequest(r).user.ID, patients.ToothInput{
		PatientID: id,
		Code:      in.Code,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"tooth": toothJSON(tooth)})
}

// handleResolveTooth resuelve (oculta) un diente sin borrarlo.
func (s *server) handleResolveTooth(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	_, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	toothID, ok := pathInt(w, r, "toothID")
	if !ok {
		return
	}
	var in resolveRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	res, err := s.opts.Patients.ResolveTooth(r.Context(), currentRequest(r).user.ID, toothID, in.Reason)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resolution": toothResolutionJSON(res)})
}

// handleListToothFindings devuelve los hallazgos de un diente (vigentes y resueltos).
func (s *server) handleListToothFindings(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	_, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	toothID, ok := pathInt(w, r, "toothID")
	if !ok {
		return
	}
	findings, err := s.opts.Patients.FindingsForTooth(r.Context(), toothID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	payload := make([]map[string]any, 0, len(findings))
	for _, f := range findings {
		payload = append(payload, surfaceFindingJSON(f))
	}
	writeJSON(w, http.StatusOK, map[string]any{"findings": payload, "count": len(payload)})
}

// handleAddSurfaceFinding registra un hallazgo en una superficie del diente.
func (s *server) handleAddSurfaceFinding(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	_, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	toothID, ok := pathInt(w, r, "toothID")
	if !ok {
		return
	}
	var in surfaceFindingRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	finding, err := s.opts.Patients.AddSurfaceFinding(r.Context(), currentRequest(r).user.ID, patients.SurfaceFindingInput{
		ToothID:     toothID,
		Surface:     in.Surface,
		Description: in.Description,
		Detail:      in.Detail,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"finding": surfaceFindingJSON(finding)})
}

// handleResolveSurfaceFinding resuelve (oculta) un hallazgo sin borrarlo.
func (s *server) handleResolveSurfaceFinding(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	_ = id // paciente se valida en el servicio vía finding.PatientID
	findingID, ok := pathInt(w, r, "findingID")
	if !ok {
		return
	}
	var in resolveRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	res, err := s.opts.Patients.ResolveSurfaceFinding(r.Context(), currentRequest(r).user.ID, findingID, in.Reason)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resolution": surfaceFindingResolutionJSON(res)})
}

// --- Catálogo de procedimientos odontológicos ---

// handleListDentalProcedures devuelve los procedimientos habilitados del catálogo.
func (s *server) handleListDentalProcedures(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	procs, err := s.opts.Patients.ListDentalProcedures(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	payload := make([]map[string]any, 0, len(procs))
	for _, p := range procs {
		payload = append(payload, dentalProcedureJSON(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"procedures": payload, "count": len(payload)})
}

// handleGetDentalProcedureTemplate devuelve la plantilla de procedimientos de una especialidad.
func (s *server) handleGetDentalProcedureTemplate(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	if !s.odontologiaHabilitada(r.Context()) {
		writeError(w, http.StatusConflict, "la especialidad de odontología está desactivada")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "falta el código de la especialidad")
		return
	}
	items, err := s.opts.Patients.GetDentalProcedureTemplate(r.Context(), code)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	payload := make([]map[string]any, 0, len(items))
	for _, it := range items {
		payload = append(payload, dentalProcedureTemplateItemJSON(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": payload, "count": len(payload)})
}

// --- Manejadores de importación ---

type importPreviewRequest struct {
	Content string `json:"content"`
}

type importConfirmRequest struct {
	Rows []patients.ImportRow `json:"rows"`
}

func (s *server) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	var in importPreviewRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	preview, err := s.opts.Patients.PreviewImport(r.Context(), strings.NewReader(in.Content))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rows":    preview.Rows,
		"ready":   preview.Ready(),
		"blocked": preview.Blocked(),
	})
}

func (s *server) handleImportConfirm(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	var in importConfirmRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	result, err := s.opts.Patients.ConfirmImport(r.Context(), currentRequest(r).user.ID, in.Rows)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": result.Created, "skipped": result.Skipped})
}

// --- Manejadores de autorizaciones ---

type dataAuthRequest struct {
	PolicyVersion string `json:"policy_version"`
	PolicyText    string `json:"policy_text"`
	Medium        string `json:"medium"`
	AcceptedOn    string `json:"accepted_on"`
}

type thirdPartyRequest struct {
	ThirdPartyName     string `json:"third_party_name"`
	ThirdPartyDocument string `json:"third_party_document"`
	Relationship       string `json:"relationship"`
	Scope              string `json:"scope"`
	PolicyVersion      string `json:"policy_version"`
	PolicyText         string `json:"policy_text"`
	Medium             string `json:"medium"`
	AcceptedOn         string `json:"accepted_on"`
}

type revokeRequest struct {
	Reason string `json:"reason"`
}

func (s *server) handleListAuthorizations(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	data, err := s.opts.Patients.DataAuthorizations(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	third, err := s.opts.Patients.ThirdPartyAuthorizations(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data_authorizations":        dataAuthJSON(data),
		"third_party_authorizations": thirdPartyJSON(third),
	})
}

func (s *server) handleRecordDataAuthorization(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in dataAuthRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	auth, err := s.opts.Patients.RecordDataAuthorization(r.Context(), currentRequest(r).user.ID, patients.DataAuthorizationInput{
		PatientID:     id,
		PolicyVersion: in.PolicyVersion,
		PolicyText:    in.PolicyText,
		Medium:        in.Medium,
		AcceptedOn:    in.AcceptedOn,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data_authorization": dataAuthJSON([]patients.DataAuthorization{auth})[0]})
}

func (s *server) handleRevokeDataAuthorization(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	authID, ok := pathInt(w, r, "authID")
	if !ok {
		return
	}
	var in revokeRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := s.opts.Patients.RevokeDataAuthorization(r.Context(), currentRequest(r).user.ID, authID, in.Reason); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (s *server) handleRecordThirdPartyAuthorization(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in thirdPartyRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	auth, err := s.opts.Patients.RecordThirdPartyAuthorization(r.Context(), currentRequest(r).user.ID, patients.ThirdPartyInput{
		PatientID:          id,
		ThirdPartyName:     in.ThirdPartyName,
		ThirdPartyDocument: in.ThirdPartyDocument,
		Relationship:       in.Relationship,
		Scope:              in.Scope,
		PolicyVersion:      in.PolicyVersion,
		PolicyText:         in.PolicyText,
		Medium:             in.Medium,
		AcceptedOn:         in.AcceptedOn,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"third_party_authorization": thirdPartyJSON([]patients.ThirdPartyAuthorization{auth})[0]})
}

func (s *server) handleRevokeThirdPartyAuthorization(w http.ResponseWriter, r *http.Request) {
	if s.opts.Patients == nil {
		writeError(w, http.StatusServiceUnavailable, "el padrón de pacientes no está disponible")
		return
	}
	authID, ok := pathInt(w, r, "authID")
	if !ok {
		return
	}
	var in revokeRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := s.opts.Patients.RevokeThirdPartyAuthorization(r.Context(), currentRequest(r).user.ID, authID, in.Reason); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

// --- Manejadores de parametrización ---

type fieldRequest struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Options  []string `json:"options"`
	Required bool     `json:"required"`
}

type fieldUpdateRequest struct {
	Label    *string   `json:"label"`
	Options  *[]string `json:"options"`
	Required *bool     `json:"required"`
}

type reorderRequest struct {
	IDs []int64 `json:"ids"`
}

func (s *server) handleListFields(w http.ResponseWriter, r *http.Request) {
	if s.opts.Fields == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	items, err := s.opts.Fields.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fields": fieldJSON(items), "count": len(items)})
}

func (s *server) handleCreateField(w http.ResponseWriter, r *http.Request) {
	if s.opts.Fields == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	var in fieldRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	def, err := s.opts.Fields.Create(r.Context(), currentRequest(r).user.ID, fields.CreateInput{
		Key: in.Key, Label: in.Label, Type: fields.FieldType(in.Type), Options: in.Options, Required: in.Required,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"field": fieldJSON([]fields.FieldDef{def})[0]})
}

func (s *server) handleUpdateField(w http.ResponseWriter, r *http.Request) {
	if s.opts.Fields == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	var in fieldUpdateRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	def, err := s.opts.Fields.Update(r.Context(), currentRequest(r).user.ID, id, fields.UpdateInput{
		Label: in.Label, Options: in.Options, Required: in.Required,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"field": fieldJSON([]fields.FieldDef{def})[0]})
}

func (s *server) handleReorderFields(w http.ResponseWriter, r *http.Request) {
	if s.opts.Fields == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	var in reorderRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := s.opts.Fields.Reorder(r.Context(), currentRequest(r).user.ID, in.IDs); err != nil {
		writeServiceError(w, err)
		return
	}
	items, err := s.opts.Fields.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fields": fieldJSON(items)})
}

func (s *server) handleDisableField(w http.ResponseWriter, r *http.Request) {
	s.setFieldDisabled(w, r, true)
}

func (s *server) handleEnableField(w http.ResponseWriter, r *http.Request) {
	s.setFieldDisabled(w, r, false)
}

func (s *server) setFieldDisabled(w http.ResponseWriter, r *http.Request, disabled bool) {
	if s.opts.Fields == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	id, ok := pathInt(w, r, "id")
	if !ok {
		return
	}
	actor := currentRequest(r).user.ID
	var err error
	if disabled {
		err = s.opts.Fields.Disable(r.Context(), actor, id)
	} else {
		err = s.opts.Fields.Enable(r.Context(), actor, id)
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	def, err := s.opts.Fields.ByID(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"field": fieldJSON([]fields.FieldDef{def})[0]})
}

func (s *server) handleListSpecialties(w http.ResponseWriter, r *http.Request) {
	if s.opts.Catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	items, err := s.opts.Catalog.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"specialties": specialtyJSON(items)})
}

func (s *server) handleEnableSpecialty(w http.ResponseWriter, r *http.Request) {
	s.setSpecialtyEnabled(w, r, true)
}

// specialtyRequest es el cuerpo del alta de una especialidad propia.
type specialtyRequest struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// handleCreateSpecialty agrega una especialidad del consultorio. Entra activa y
// con la plantilla general copiada, para que se pueda usar sin configurar nada
// más: el caso base es medicina general y lo demás se suma.
func (s *server) handleCreateSpecialty(w http.ResponseWriter, r *http.Request) {
	if s.opts.Catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	var in specialtyRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	sp, err := s.opts.Catalog.Create(r.Context(), currentRequest(r).user.ID, in.Code, in.Label)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"specialty": specialtyJSON([]catalog.Specialty{sp})[0]})
}

func (s *server) handleDisableSpecialty(w http.ResponseWriter, r *http.Request) {
	s.setSpecialtyEnabled(w, r, false)
}

func (s *server) setSpecialtyEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	if s.opts.Catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "la parametrización no está disponible")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "falta el código de la especialidad")
		return
	}
	specialty, err := s.opts.Catalog.SetEnabled(r.Context(), currentRequest(r).user.ID, code, enabled)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"specialty": specialtyJSON([]catalog.Specialty{specialty})[0]})
}

// --- Traducción a JSON ---

func patientJSON(p patients.Patient) map[string]any {
	values := p.FieldValues
	if values == nil {
		values = map[string]string{}
	}
	return map[string]any{
		"id":                      p.ID,
		"full_name":               p.FullName,
		"document_type":           p.DocumentType,
		"document_number":         p.DocumentNumber,
		"birth_date":              p.BirthDate,
		"phone":                   p.Phone,
		"address":                 p.Address,
		"email":                   p.Email,
		"emergency_contact_name":  p.EmergencyContactName,
		"emergency_contact_phone": p.EmergencyContactPhone,
		"field_values":            values,
		"disabled":                p.Disabled(),
		"deceased":                p.Deceased(),
		"deceased_at":             p.DeceasedAt,
		"deceased_reason":         p.DeceasedReason,
		"deceased_recorded_by":    p.DeceasedRecordedBy,
		"deceased_recorded_at":    formatTime(p.DeceasedRecordedAt),
		"created_at":              formatTime(p.CreatedAt),
		"updated_at":              formatTime(p.UpdatedAt),
	}
}

func fieldJSON(items []fields.FieldDef) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, def := range items {
		options := def.Options
		if options == nil {
			options = []string{}
		}
		out = append(out, map[string]any{
			"id":       def.ID,
			"key":      def.Key,
			"label":    def.Label,
			"type":     string(def.Type),
			"options":  options,
			"position": def.Position,
			"required": def.Required,
			"disabled": def.Disabled(),
		})
	}
	return out
}

func specialtyJSON(items []catalog.Specialty) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, sp := range items {
		out = append(out, map[string]any{"code": sp.Code, "label": sp.Label, "enabled": sp.Enabled})
	}
	return out
}

func dataAuthJSON(items []patients.DataAuthorization) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, auth := range items {
		out = append(out, map[string]any{
			"id":               auth.ID,
			"patient_id":       auth.PatientID,
			"policy_version":   auth.PolicyVersion,
			"policy_text":      auth.PolicyText,
			"policy_text_hash": auth.PolicyTextHash,
			"medium":           auth.Medium,
			"accepted_on":      auth.AcceptedOn,
			"registered_by":    auth.RegisteredBy,
			"created_at":       formatTime(auth.CreatedAt),
			"revoked":          auth.Revoked(),
			"revoked_at":       optTime(auth.RevokedAt),
			"revoke_reason":    auth.RevokeReason,
		})
	}
	return out
}

func thirdPartyJSON(items []patients.ThirdPartyAuthorization) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, auth := range items {
		out = append(out, map[string]any{
			"id":                   auth.ID,
			"patient_id":           auth.PatientID,
			"third_party_name":     auth.ThirdPartyName,
			"third_party_document": auth.ThirdPartyDocument,
			"relationship":         auth.Relationship,
			"scope":                auth.Scope,
			"policy_version":       auth.PolicyVersion,
			"policy_text":          auth.PolicyText,
			"policy_text_hash":     auth.PolicyTextHash,
			"medium":               auth.Medium,
			"accepted_on":          auth.AcceptedOn,
			"registered_by":        auth.RegisteredBy,
			"created_at":           formatTime(auth.CreatedAt),
			"revoked":              auth.Revoked(),
			"revoked_at":           optTime(auth.RevokedAt),
			"revoke_reason":        auth.RevokeReason,
		})
	}
	return out
}

func toothJSON(t patients.Tooth) map[string]any {
	return map[string]any{
		"id":          t.ID,
		"patient_id":  t.PatientID,
		"code":        t.Code,
		"recorded_by": t.RecordedBy,
		"created_at":  formatTime(t.CreatedAt),
		"resolved":    t.Resolved(),
		"resolved_at": formatTime(t.ResolvedAt),
	}
}

func toothResolutionJSON(r patients.ToothResolution) map[string]any {
	return map[string]any{
		"id":          r.ID,
		"tooth_id":    r.ToothID,
		"patient_id":  r.PatientID,
		"reason":      r.Reason,
		"resolved_by": r.ResolvedBy,
		"resolved_at": formatTime(r.ResolvedAt),
	}
}

func surfaceFindingJSON(f patients.SurfaceFinding) map[string]any {
	return map[string]any{
		"id":             f.ID,
		"patient_id":     f.PatientID,
		"tooth_id":       f.ToothID,
		"surface":        f.Surface,
		"description":    f.Description,
		"detail":         f.Detail,
		"recorded_by":    f.RecordedBy,
		"created_at":     formatTime(f.CreatedAt),
		"resolved":       f.Resolved(),
		"resolved_at":    formatTime(f.ResolvedAt),
		"resolve_reason": f.ResolveReason,
	}
}

func surfaceFindingResolutionJSON(r patients.SurfaceFindingResolution) map[string]any {
	return map[string]any{
		"id":          r.ID,
		"finding_id":  r.FindingID,
		"patient_id":  r.PatientID,
		"reason":      r.Reason,
		"resolved_by": r.ResolvedBy,
		"resolved_at": formatTime(r.ResolvedAt),
	}
}

func dentalProcedureJSON(p patients.DentalProcedure) map[string]any {
	return map[string]any{
		"code":                p.Code,
		"label":               p.Label,
		"description":         p.Description,
		"applicable_surfaces": p.ApplicableSurfaces,
		"enabled":             p.Enabled,
		"position":            p.Position,
	}
}

func dentalProcedureTemplateItemJSON(it patients.DentalProcedureTemplateItem) map[string]any {
	return map[string]any{
		"procedure_code":      it.ProcedureCode,
		"label":               it.Label,
		"description":         it.Description,
		"applicable_surfaces": it.ApplicableSurfaces,
		"position":            it.Position,
		"required":            it.Required,
		"enabled":             it.Enabled,
	}
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func optTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// pathID lee un identificador numérico del camino.
func pathInt(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	raw := strings.TrimSpace(r.PathValue(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("el identificador %q no es válido", name))
		return 0, false
	}
	return id, true
}

// permPatientsRead y compañía son accesos cortos al catálogo de permisos.
var (
	permPatientsRead       = permissions.PermPatientsRead
	permPatientsCreate     = permissions.PermPatientsCreate
	permPatientsUpdate     = permissions.PermPatientsUpdate
	permPatientsImport     = permissions.PermPatientsImport
	permPatientsDataAuth   = permissions.PermPatientsDataAuthorization
	permPatientsThirdParty = permissions.PermPatientsThirdParty
	permPatientsDeceased   = permissions.PermPatientsDeceased
	permCatalogRead        = permissions.PermCatalogRead
	permCatalogManage      = permissions.PermCatalogManage
)
