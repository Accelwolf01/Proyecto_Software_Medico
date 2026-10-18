// Package server expone el servidor HTTP del sistema de consultorios.
//
// Durante el desarrollo escucha en localhost; en la fase de red solo cambiará
// dónde vive el servidor, no cómo se comunica la aplicación. El servidor es
// siempre el dueño de la base de datos: los clientes hablan por HTTP.
package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
)

// Pinger comprueba que una dependencia crítica responde. El endpoint de salud
// depende de esta interfaz para poder probarse sin una base de datos real.
type Pinger interface {
	Ping(ctx context.Context) error
}

// DBPinger adapta *sql.DB a Pinger.
type DBPinger struct{ DB *sql.DB }

// Ping comprueba que la conexión con la base sigue viva.
func (p DBPinger) Ping(ctx context.Context) error { return p.DB.PingContext(ctx) }

// Options reúne las dependencias del servidor.
type Options struct {
	// DB es la dependencia cuya salud reporta /healthz.
	DB Pinger
	// Static es el contenido del cascarón web. Si es nil, no se sirve interfaz.
	Static fs.FS
	// Version se incluye en la respuesta del endpoint de salud.
	Version string
}

// New construye el enrutador del servidor. El cascarón web es estático y sin
// dependencias: se sirve tal cual desde el binario, sin paso de compilación.
func New(opts Options) http.Handler {
	s := &server{opts: opts}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	if opts.Static != nil {
		mux.Handle("GET /", http.FileServerFS(opts.Static))
	}
	return mux
}

type server struct {
	opts Options
}

// healthResponse es el cuerpo del endpoint de salud.
type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

// handleHealthz responde "ok" solo si la base de datos responde; en cualquier
// otro caso devuelve 503, de modo que un supervisor pueda reiniciar el proceso.
func (s *server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unhealthy", Error: "sin base de datos"})
		return
	}
	if err := s.opts.DB.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unhealthy", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok", Version: s.opts.Version})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("no se pudo escribir la respuesta JSON: %v", err)
	}
}
