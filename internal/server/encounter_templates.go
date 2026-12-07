package server

import (
	"net/http"
	"strings"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
)

// --- Manejadores de plantillas de atención ---

// templateFieldRequest es una sección de la plantilla tal como llega en el
// cuerpo JSON al fijarla.
type templateFieldRequest struct {
	Key       string   `json:"key"`
	Label     string   `json:"label"`
	FieldType string   `json:"field_type"`
	Options   []string `json:"options"`
	Position  int      `json:"position"`
	Required  bool     `json:"required"`
}

// setEncounterTemplateRequest es el cuerpo con el que se reemplazan las
// secciones de la plantilla de una especialidad.
type setEncounterTemplateRequest struct {
	Fields []templateFieldRequest `json:"fields"`
}

// handleListEncounterTemplates devuelve todas las plantillas de atención.
func (s *server) handleListEncounterTemplates(w http.ResponseWriter, r *http.Request) {
	if s.opts.Templates == nil {
		writeError(w, http.StatusServiceUnavailable, "las plantillas de atención no están disponibles")
		return
	}
	items, err := s.opts.Templates.ListTemplates(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": encounterTemplateJSON(items)})
}

// handleGetEncounterTemplate devuelve la plantilla de una especialidad con sus
// secciones ordenadas por posición.
func (s *server) handleGetEncounterTemplate(w http.ResponseWriter, r *http.Request) {
	if s.opts.Templates == nil {
		writeError(w, http.StatusServiceUnavailable, "las plantillas de atención no están disponibles")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "falta el código de la especialidad")
		return
	}
	tmpl, err := s.opts.Templates.TemplateForSpecialty(r.Context(), code)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"template": encounterTemplateJSON([]clinical.EncounterTemplate{tmpl.Template})[0],
		"fields":   templateFieldJSON(tmpl.Fields),
	})
}

// handleSetEncounterTemplate reemplaza por completo las secciones de la
// plantilla de una especialidad. Crea la plantilla si no existe.
func (s *server) handleSetEncounterTemplate(w http.ResponseWriter, r *http.Request) {
	if s.opts.Templates == nil {
		writeError(w, http.StatusServiceUnavailable, "las plantillas de atención no están disponibles")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "falta el código de la especialidad")
		return
	}
	var in setEncounterTemplateRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	inputs := make([]clinical.TemplateFieldInput, 0, len(in.Fields))
	for _, f := range in.Fields {
		inputs = append(inputs, clinical.TemplateFieldInput{
			Key:       f.Key,
			Label:     f.Label,
			FieldType: f.FieldType,
			Options:   f.Options,
			Position:  f.Position,
			Required:  f.Required,
		})
	}
	tmpl, err := s.opts.Templates.SetTemplateFields(r.Context(), currentRequest(r).user.ID, code, inputs)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"template": encounterTemplateJSON([]clinical.EncounterTemplate{tmpl.Template})[0],
		"fields":   templateFieldJSON(tmpl.Fields),
	})
}

// --- Traducción a JSON ---

func encounterTemplateJSON(items []clinical.EncounterTemplate) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, tmpl := range items {
		out = append(out, map[string]any{
			"id":             tmpl.ID,
			"specialty_code": tmpl.SpecialtyCode,
			"name":           tmpl.Name,
			"enabled":        tmpl.Enabled,
			"created_at":     formatTime(tmpl.CreatedAt),
			"updated_at":     formatTime(tmpl.UpdatedAt),
		})
	}
	return out
}

func templateFieldJSON(items []clinical.TemplateField) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, field := range items {
		options := field.Options
		if options == nil {
			options = []string{}
		}
		out = append(out, map[string]any{
			"id":         field.ID,
			"key":        field.Key,
			"label":      field.Label,
			"field_type": field.FieldType,
			"options":    options,
			"position":   field.Position,
			"required":   field.Required,
		})
	}
	return out
}
