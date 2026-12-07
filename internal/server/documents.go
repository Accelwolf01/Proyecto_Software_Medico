package server

import (
	"net/http"
	"strings"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
)

// permDocumentsRead y compañía son accesos cortos al catálogo de permisos.
var (
	permDocumentsRead    = permissions.PermDocumentsRead
	permDocumentsManage  = permissions.PermDocumentsManage
	permDocumentsIssue   = permissions.PermDocumentsIssue
	permDocumentsDeliver = permissions.PermDocumentsDeliver
)

// --- Manejadores del catálogo de documentos ---

// createDocumentTypeRequest es el cuerpo del alta de un tipo de documento.
type createDocumentTypeRequest struct {
	Code            string `json:"code"`
	Name            string `json:"name"`
	NumberPrefix    string `json:"number_prefix"`
	RequiresPatient bool   `json:"requires_patient"`
}

// publishDocumentTemplateRequest es el cuerpo de una versión nueva.
type publishDocumentTemplateRequest struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	ChangeNote string `json:"change_note"`
}

// handleListDocumentTypes devuelve el catálogo completo, activos y
// desactivados.
func (s *server) handleListDocumentTypes(w http.ResponseWriter, r *http.Request) {
	if s.opts.Documents == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo de documentos no está disponible")
		return
	}
	items, err := s.opts.Documents.ListTypes(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": documentTypesJSON(items)})
}

// handleCreateDocumentType agrega un tipo al catálogo.
func (s *server) handleCreateDocumentType(w http.ResponseWriter, r *http.Request) {
	if s.opts.Documents == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo de documentos no está disponible")
		return
	}
	var in createDocumentTypeRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := s.opts.Documents.CreateType(r.Context(), currentRequest(r).user.ID, documents.TypeInput{
		Code:            in.Code,
		Name:            in.Name,
		NumberPrefix:    in.NumberPrefix,
		RequiresPatient: in.RequiresPatient,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"type": documentTypeJSON(created)})
}

// handleEnableDocumentType activa un tipo del catálogo.
func (s *server) handleEnableDocumentType(w http.ResponseWriter, r *http.Request) {
	s.setDocumentTypeEnabled(w, r, true)
}

// handleDisableDocumentType desactiva un tipo del catálogo sin borrarlo.
func (s *server) handleDisableDocumentType(w http.ResponseWriter, r *http.Request) {
	s.setDocumentTypeEnabled(w, r, false)
}

func (s *server) setDocumentTypeEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	if s.opts.Documents == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo de documentos no está disponible")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "falta el código del tipo de documento")
		return
	}
	updated, err := s.opts.Documents.SetTypeEnabled(r.Context(), currentRequest(r).user.ID, code, enabled)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"type": documentTypeJSON(updated)})
}

// handleListDocumentTemplates devuelve el estado de la plantilla de cada tipo:
// cuántas versiones tiene y cuál está vigente. Un tipo sin plantilla aparece
// igual, para poder publicarla.
func (s *server) handleListDocumentTemplates(w http.ResponseWriter, r *http.Request) {
	if s.opts.Documents == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo de documentos no está disponible")
		return
	}
	types, err := s.opts.Documents.ListTypes(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	summaries := make([]map[string]any, 0, len(types))
	for _, tp := range types {
		tmpl, versions, err := s.opts.Documents.TemplateHistory(r.Context(), tp.Code)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		summary := map[string]any{
			"type":          documentTypeJSON(tp),
			"template":      nil,
			"current":       nil,
			"version_count": len(versions),
			"has_template":  len(versions) > 0,
			"template_name": "",
		}
		if tmpl.ID != 0 {
			summary["template"] = documentTemplateJSON(tmpl)
			summary["template_name"] = tmpl.Name
		}
		if len(versions) > 0 {
			summary["current"] = documentVersionJSON(versions[0])
		}
		summaries = append(summaries, summary)
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": summaries})
}

// handleGetDocumentTemplate devuelve la plantilla de un tipo con todas sus
// versiones, de la más nueva a la más vieja.
func (s *server) handleGetDocumentTemplate(w http.ResponseWriter, r *http.Request) {
	if s.opts.Documents == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo de documentos no está disponible")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "falta el código del tipo de documento")
		return
	}
	tmpl, versions, err := s.opts.Documents.TemplateHistory(r.Context(), code)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"template": documentTemplateJSON(tmpl),
		"versions": documentVersionsJSON(versions),
	})
}

// handlePublishDocumentTemplate agrega una versión nueva. Nunca edita la
// anterior: la versión vigente es la de mayor número.
func (s *server) handlePublishDocumentTemplate(w http.ResponseWriter, r *http.Request) {
	if s.opts.Documents == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo de documentos no está disponible")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "falta el código del tipo de documento")
		return
	}
	var in publishDocumentTemplateRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	published, err := s.opts.Documents.PublishVersion(r.Context(), currentRequest(r).user.ID, code, documents.VersionInput{
		Title:      in.Title,
		Body:       in.Body,
		ChangeNote: in.ChangeNote,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"version": documentVersionJSON(published)})
}

// --- Traducción a JSON ---

func documentTypeJSON(t documents.Type) map[string]any {
	return map[string]any{
		"id":               t.ID,
		"code":             t.Code,
		"name":             t.Name,
		"number_prefix":    t.NumberPrefix,
		"requires_patient": t.RequiresPatient,
		"position":         t.Position,
		"enabled":          t.Enabled,
		"created_at":       formatTime(t.CreatedAt),
		"updated_at":       formatTime(t.UpdatedAt),
	}
}

func documentTypesJSON(items []documents.Type) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, documentTypeJSON(item))
	}
	return out
}

func documentTemplateJSON(t documents.Template) map[string]any {
	if t.ID == 0 {
		return nil
	}
	return map[string]any{
		"id":         t.ID,
		"type_code":  t.TypeCode,
		"name":       t.Name,
		"created_at": formatTime(t.CreatedAt),
		"updated_at": formatTime(t.UpdatedAt),
	}
}

func documentVersionJSON(v documents.Version) map[string]any {
	return map[string]any{
		"id":           v.ID,
		"template_id":  v.TemplateID,
		"version":      v.Version,
		"title":        v.Title,
		"body":         v.Body,
		"body_hash":    v.BodyHash,
		"change_note":  v.ChangeNote,
		"published_by": v.PublishedBy,
		"publisher":    v.PublisherName,
		"published_at": formatTime(v.PublishedAt),
	}
}

func documentVersionsJSON(items []documents.Version) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, documentVersionJSON(item))
	}
	return out
}
