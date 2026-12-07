package server_test

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/client"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/discovery"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/server"
)

// servidorFalso levanta un servidor del consultorio en miniatura: entrega su
// certificado y valida la clave de emparejamiento. Sirve para probar el camino
// completo sin depender de la red local.
func servidorFalso(t *testing.T, clave string) (*httptest.Server, string) {
	t.Helper()

	var pemCA string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/setup/ca", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"pem": pemCA})
	})
	mux.HandleFunc("/api/setup/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"setup_required": false})
	})
	mux.HandleFunc("/api/setup/pairing", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.Header().Set("Content-Type", "application/json")
		if in.Key != clave {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "clave inválida"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})

	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)

	// El certificado del servidor de prueba es autofirmado: es exactamente el
	// caso de la CA propia del consultorio.
	pemCA = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	return srv, pemCA
}

// TestSetupPairingSavesTheClientConfig cubre el camino completo del puesto: baja
// el certificado del servidor, valida la clave con ese certificado y deja el
// emparejamiento guardado en la carpeta del usuario.
func TestSetupPairingSavesTheClientConfig(t *testing.T) {
	srv, _ := servidorFalso(t, "clave-correcta")
	h := newHarness(t, false)

	rec := h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"client","server_address":"`+srv.URL+`","server_key":"clave-correcta"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("emparejamiento: código = %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	if body["paired"] != true {
		t.Errorf("paired = %v, se esperaba true", body["paired"])
	}
	if body["mode"] != "client" {
		t.Errorf("mode = %v, se esperaba client", body["mode"])
	}

	cfg, err := client.Load(h.clientDir)
	if err != nil {
		t.Fatalf("el emparejamiento no quedó guardado: %v", err)
	}
	if cfg.ServerAddress != srv.URL {
		t.Errorf("dirección guardada = %q, se esperaba %q", cfg.ServerAddress, srv.URL)
	}
	if cfg.ServerKey != "clave-correcta" {
		t.Errorf("clave guardada = %q", cfg.ServerKey)
	}
	if !strings.Contains(cfg.CAPEM, "BEGIN CERTIFICATE") {
		t.Errorf("no se guardó el certificado del servidor: %q", cfg.CAPEM)
	}

	// El emparejamiento tiene que servir para conectarse: el cliente HTTP del
	// puesto valida el certificado del servidor con la CA que se guardó.
	if err := client.Probe(context.Background(), cfg); err != nil {
		t.Errorf("el puesto no puede conectarse con lo que guardó: %v", err)
	}
}

// TestSetupPairingRejectsTheWrongKey protege lo único que separa un puesto de
// trabajo de cualquier equipo de la red: si la clave no coincide, no se guarda
// nada y el puesto queda como estaba.
func TestSetupPairingRejectsTheWrongKey(t *testing.T) {
	srv, _ := servidorFalso(t, "clave-correcta")
	h := newHarness(t, false)

	rec := h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"client","server_address":"`+srv.URL+`","server_key":"clave-equivocada"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("con clave equivocada: código = %d, se esperaba %d (%s)", rec.Code, http.StatusUnauthorized, rec.Body.String())
	}
	if client.Exists(h.clientDir) {
		t.Error("se guardó un emparejamiento con una clave que el servidor rechazó")
	}
}

// TestSetupPairingWithoutSchemeAsumesHTTPS: nadie escribe el esquema en el
// formulario, y el servidor del consultorio atiende en HTTPS.
func TestSetupPairingWithoutSchemeAsumesHTTPS(t *testing.T) {
	srv, _ := servidorFalso(t, "clave-correcta")
	h := newHarness(t, false)

	sinEsquema := strings.TrimPrefix(srv.URL, "https://")
	rec := h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"client","server_address":"`+sinEsquema+`","server_key":"clave-correcta"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("código = %d (%s)", rec.Code, rec.Body.String())
	}
	cfg, err := client.Load(h.clientDir)
	if err != nil {
		t.Fatalf("no se guardó el emparejamiento: %v", err)
	}
	if !strings.HasPrefix(cfg.ServerAddress, "https://") {
		t.Errorf("dirección guardada = %q, se esperaba con esquema https", cfg.ServerAddress)
	}
}

// TestSetupPairingFailsWhenTheServerHasNoCA: un servidor sin certificado no
// puede emparejar a nadie, y el puesto tiene que enterarse en ese momento.
func TestSetupPairingFailsWhenTheServerHasNoCA(t *testing.T) {
	mudo := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(mudo.Close)

	h := newHarness(t, false)
	rec := h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"client","server_address":"`+mudo.URL+`","server_key":"cualquiera"}`, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("código = %d, se esperaba %d (%s)", rec.Code, http.StatusBadGateway, rec.Body.String())
	}
	if client.Exists(h.clientDir) {
		t.Error("se guardó un emparejamiento contra un servidor sin certificado")
	}
}

// TestSetupPairingRejectedOnAServerMachine: un equipo ya configurado como
// servidor no puede convertirse en puesto sin reinstalar; el mensaje tiene que
// decirlo en vez de dejar la instalación a medias.
func TestSetupPairingRejectedOnAServerMachine(t *testing.T) {
	h := newAPI(t)
	rec := h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"server","profile":"medical","full_name":"Admin","username":"admin","password":"Clave-Segura-1"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup del servidor: código = %d (%s)", rec.Code, rec.Body.String())
	}

	rec = h.request(t, http.MethodPost, "/api/setup",
		`{"mode":"client","server_address":"https://192.168.1.50:8080","server_key":"x"}`, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("código = %d, se esperaba %d", rec.Code, http.StatusConflict)
	}
	if !strings.Contains(rec.Body.String(), "ya está configurado como servidor") {
		t.Errorf("el mensaje no explica el conflicto: %s", rec.Body.String())
	}
}

// TestServerCAMissingBeforeTLS protege el caso de un servidor que todavía no
// generó su certificado: el puesto recibe un 404 claro, no un PEM vacío.
func TestServerCAMissingBeforeTLS(t *testing.T) {
	h := newHarness(t, false)
	rec := h.request(t, http.MethodGet, "/api/setup/ca", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("sin ca.pem: código = %d, se esperaba %d", rec.Code, http.StatusNotFound)
	}

	pemFalso := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"
	if err := os.WriteFile(filepath.Join(h.dataDir, "ca.pem"), []byte(pemFalso), 0o600); err != nil {
		t.Fatalf("escribir ca.pem: %v", err)
	}
	rec = h.request(t, http.MethodGet, "/api/setup/ca", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("con ca.pem: código = %d (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeMap(t, rec)["pem"]; got != pemFalso {
		t.Errorf("pem = %v", got)
	}
}

// TestDiscoveryListsServers comprueba lo que ve el asistente al buscar en la
// red. El descubrimiento se inyecta: la prueba no depende del multicast del
// equipo donde corre.
func TestDiscoveryListsServers(t *testing.T) {
	h := newHarnessCon(t, false, func(o *server.Options) {
		o.Discover = func(ctx context.Context, timeoutSec int) ([]*discovery.ServerInfo, error) {
			return []*discovery.ServerInfo{
				{Addr: "192.168.1.50", Port: 8080, Version: "1.0.0", Scheme: "https"},
				{Addr: "192.168.1.51", Port: 9090, Version: "1.0.0", Scheme: "http"},
			}, nil
		}
	})

	rec := h.request(t, http.MethodGet, "/api/discovery/servers", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("código = %d (%s)", rec.Code, rec.Body.String())
	}
	servers, ok := decodeMap(t, rec)["servers"].([]any)
	if !ok || len(servers) != 2 {
		t.Fatalf("servers = %v", decodeMap(t, rec)["servers"])
	}
	primero, _ := servers[0].(map[string]any)
	if primero["address"] != "https://192.168.1.50:8080" {
		t.Errorf("address = %v", primero["address"])
	}
	segundo, _ := servers[1].(map[string]any)
	if segundo["address"] != "http://192.168.1.51:9090" {
		t.Errorf("address = %v", segundo["address"])
	}
}

// TestDiscoveryIsAvailableBeforeSetup: un puesto que se suma al consultorio
// busca servidores antes de tener cuenta, así que la ruta no puede quedar
// detrás de la barrera del arranque inicial.
func TestDiscoveryIsAvailableBeforeSetup(t *testing.T) {
	h := newHarnessCon(t, false, func(o *server.Options) {
		o.Discover = func(ctx context.Context, timeoutSec int) ([]*discovery.ServerInfo, error) {
			return nil, nil
		}
	})
	if rec := h.request(t, http.MethodGet, "/api/setup/status", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("el servidor de prueba debería estar sin configurar: %d", rec.Code)
	}
	rec := h.request(t, http.MethodGet, "/api/discovery/servers", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("descubrimiento antes del setup: código = %d (%s)", rec.Code, rec.Body.String())
	}
}
