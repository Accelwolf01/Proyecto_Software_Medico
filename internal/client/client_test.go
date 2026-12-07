package client_test

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/client"
)

// servidorDePrueba levanta un servidor HTTPS autofirmado que responde la
// comprobación de estado, como el servidor del consultorio. Devuelve su
// certificado en PEM para fijarlo en la configuración del puesto.
func servidorDePrueba(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/setup/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"setup_required": false})
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	pemCA := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	return srv, pemCA
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if client.Exists(dir) {
		t.Fatal("el directorio nuevo no debería tener emparejamiento")
	}

	original := &client.Config{
		Mode:          "client",
		ServerAddress: "https://192.168.1.50:8080",
		ServerKey:     "clave-del-consultorio",
		CAPEM:         "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n",
		PairedAt:      "2026-11-20T08:00:00-05:00",
	}
	if err := client.Save(dir, original); err != nil {
		t.Fatalf("guardar: %v", err)
	}
	if !client.Exists(dir) {
		t.Fatal("el emparejamiento no quedó en disco")
	}

	leido, err := client.Load(dir)
	if err != nil {
		t.Fatalf("leer: %v", err)
	}
	if *leido != *original {
		t.Errorf("lo leído no coincide:\n leído = %+v\noriginal = %+v", *leido, *original)
	}

	// La clave del servidor es una credencial de la máquina: el archivo no puede
	// quedar legible por otros usuarios. En Windows los bits de permiso de Unix
	// no aplican, así que la comprobación solo tiene sentido en el resto.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(client.Path(dir))
		if err != nil {
			t.Fatalf("stat: %v", err)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("permisos del archivo = %o, se esperaba acceso solo del dueño", perm)
		}
	}
}

func TestLoadWithoutFileReportsNotPaired(t *testing.T) {
	_, err := client.Load(t.TempDir())
	if err == nil {
		t.Fatal("se esperaba un error sin archivo de emparejamiento")
	}
	if !strings.Contains(err.Error(), "todavía no está emparejado") {
		t.Errorf("el mensaje no explica el estado: %v", err)
	}
}

func TestLoadRejectsAServerConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(client.Path(dir), []byte(`{"mode":"server","server_address":"https://x:1"}`), 0o600); err != nil {
		t.Fatalf("preparar archivo: %v", err)
	}
	if _, err := client.Load(dir); err == nil {
		t.Fatal("un archivo en modo servidor no puede tomarse como puesto")
	}
}

func TestSaveRejectsIncompleteConfig(t *testing.T) {
	dir := t.TempDir()
	if err := client.Save(dir, &client.Config{Mode: "client"}); err == nil {
		t.Fatal("se guardó un emparejamiento sin dirección de servidor")
	}
	if client.Exists(dir) {
		t.Error("quedó un archivo a medio escribir")
	}
}

func TestRemoveDeletesThePairing(t *testing.T) {
	dir := t.TempDir()
	if err := client.Save(dir, &client.Config{Mode: "client", ServerAddress: "https://192.168.1.50:8080"}); err != nil {
		t.Fatalf("guardar: %v", err)
	}
	if err := client.Remove(dir); err != nil {
		t.Fatalf("borrar: %v", err)
	}
	if client.Exists(dir) {
		t.Error("el emparejamiento sigue ahí")
	}
	// Borrar dos veces no es un error: el equipo puede reintentar la operación.
	if err := client.Remove(dir); err != nil {
		t.Errorf("borrar de nuevo: %v", err)
	}
}

func TestNormalizeAddress(t *testing.T) {
	casos := []struct{ entrada, esperado string }{
		{"192.168.1.50:8080", "https://192.168.1.50:8080"},
		{"https://192.168.1.50:8080", "https://192.168.1.50:8080"},
		{"https://192.168.1.50:8080/", "https://192.168.1.50:8080"},
		{"  http://servidor.local:9090  ", "http://servidor.local:9090"},
		{"", ""},
		{"https://", ""},
	}
	for _, caso := range casos {
		if got := client.NormalizeAddress(caso.entrada); got != caso.esperado {
			t.Errorf("NormalizeAddress(%q) = %q, se esperaba %q", caso.entrada, got, caso.esperado)
		}
	}
}

func TestProbeAcceptsThePinnedCA(t *testing.T) {
	srv, pemCA := servidorDePrueba(t)
	cfg := &client.Config{Mode: "client", ServerAddress: srv.URL, ServerKey: "k", CAPEM: pemCA}
	if err := client.Probe(context.Background(), cfg); err != nil {
		t.Fatalf("el puesto no confía en el certificado que guardó: %v", err)
	}
}

// TestProbeRejectsAnUnknownCA cubre el fallo que hacía inutilizable el modo
// cliente: el servidor usa una CA propia y el puesto no la conoce.
func TestProbeRejectsAnUnknownCA(t *testing.T) {
	srv, _ := servidorDePrueba(t)
	cfg := &client.Config{Mode: "client", ServerAddress: srv.URL, ServerKey: "k"}
	err := client.Probe(context.Background(), cfg)
	if err == nil {
		t.Fatal("se aceptó un certificado de una CA desconocida")
	}
	if !strings.Contains(err.Error(), "no confía en el certificado") {
		t.Errorf("el mensaje no explica el problema: %v", err)
	}
}

func TestHTTPClientRejectsABrokenCA(t *testing.T) {
	cfg := &client.Config{Mode: "client", ServerAddress: "https://x:1", CAPEM: "no es un certificado"}
	if _, err := client.HTTPClient(cfg); err == nil {
		t.Fatal("se aceptó como CA algo que no es un certificado")
	}
}

func TestDirHonorsTheEnvironmentOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONSULTORIOS_CLIENT_DATA", dir)
	if got := client.Dir(); got != dir {
		t.Errorf("Dir() = %q, se esperaba %q", got, dir)
	}
	if got := client.Path(dir); got != filepath.Join(dir, client.FileName) {
		t.Errorf("Path() = %q", got)
	}
}
