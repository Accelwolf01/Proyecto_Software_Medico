package server

import "net/http"

// integrityResponse es el cuerpo del reporte de integridad.
type integrityResponse struct {
	OK              bool   `json:"ok"`
	ClinicalChecked int64  `json:"clinical_checked"`
	Error           string `json:"error,omitempty"`
}

// handleAuditVerify comprueba a demanda que la inmutabilidad se sostiene: que el
// encadenamiento de la bitácora y el de los registros clínicos firmados estén
// intactos. Es la contraparte consultable de la verificación del arranque: la
// inmutabilidad no solo se impide, se comprueba. "ok" es false cuando alguna
// cadena no supera la comprobación, y el motivo viaja en "error".
func (s *server) handleAuditVerify(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resp := integrityResponse{OK: true}

	if s.opts.AuditReader != nil {
		if err := s.opts.AuditReader.VerifyChain(ctx); err != nil {
			resp.OK = false
			resp.Error = err.Error()
		}
	}
	if s.opts.Clinical != nil {
		checked, err := s.opts.Clinical.VerifyAllIntegrity(ctx)
		resp.ClinicalChecked = checked
		if err != nil {
			resp.OK = false
			if resp.Error == "" {
				resp.Error = err.Error()
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
