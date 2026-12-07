// Package client implementa el puesto de trabajo: guarda el emparejamiento con
// el servidor del consultorio y abre el sistema en el navegador del equipo.
//
// El cliente no guarda historia clínica ni levanta un servidor propio: la
// aplicación vive en el servidor y el puesto solo la consume por la red local.
// Lo único que este paquete persiste es el archivo de emparejamiento, con la
// dirección del servidor, su clave y el certificado de la CA que lo firma.
package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// FileName es el nombre del archivo de emparejamiento dentro del directorio de
// configuración del puesto.
const FileName = "client_config.json"

// envDir permite fijar el directorio del puesto en pruebas y en instalaciones
// portables, igual que CONSULTORIOS_DATA hace con el servidor.
const envDir = "CONSULTORIOS_CLIENT_DATA"

// Config es el emparejamiento guardado en el equipo cliente.
//
// CAPEM conserva el certificado de la CA del consultorio porque el servidor usa
// una CA propia: sin ella, cualquier cliente HTTP rechaza el certificado. Se
// fija en el emparejamiento (confianza en el primer uso) y desde entonces todas
// las conexiones del puesto se validan contra ese certificado, no contra el
// almacén de Windows.
type Config struct {
	Mode          string `json:"mode"`           // siempre "client"
	ServerAddress string `json:"server_address"` // "https://192.168.1.100:8080"
	ServerKey     string `json:"server_key"`     // clave de emparejamiento
	CAPEM         string `json:"ca_pem,omitempty"`
	PairedAt      string `json:"paired_at,omitempty"`
}

// ErrNotPaired indica que este equipo todavía no fue emparejado con un servidor.
var ErrNotPaired = errors.New("este equipo todavía no está emparejado con un servidor")

// ErrUntrusted indica que la conexión llegó al servidor pero este equipo no
// confía en su certificado. Se distingue del resto de los fallos porque no se
// arregla reintentando: hay que volver a emparejar el puesto.
var ErrUntrusted = errors.New("certificado del servidor no confiable")

// Dir resuelve el directorio de configuración del puesto.
//
// Va en el perfil del usuario que usa la máquina, no junto al ejecutable: el
// binario vive en Archivos de programa y ahí no se puede escribir sin elevar.
// Tampoco va en ProgramData, que es del servidor: el emparejamiento identifica a
// un puesto concreto, no a la máquina entera.
func Dir() string {
	if dir := os.Getenv(envDir); dir != "" {
		return dir
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "Consultorios")
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		return filepath.Join(cfg, "Consultorios")
	}
	return "."
}

// Path devuelve la ruta del archivo de emparejamiento dentro de dir.
func Path(dir string) string {
	return filepath.Join(dir, FileName)
}

// Exists informa si el equipo ya tiene un emparejamiento guardado.
func Exists(dir string) bool {
	info, err := os.Stat(Path(dir))
	return err == nil && !info.IsDir()
}

// Load lee y valida el emparejamiento guardado en dir.
func Load(dir string) (*Config, error) {
	data, err := os.ReadFile(Path(dir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotPaired
		}
		return nil, fmt.Errorf("leer %s: %w", FileName, err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s está dañado: %w", FileName, err)
	}
	if cfg.Mode != "client" {
		return nil, fmt.Errorf("%s no corresponde a un puesto cliente (modo %q)", FileName, cfg.Mode)
	}
	if strings.TrimSpace(cfg.ServerAddress) == "" {
		return nil, fmt.Errorf("%s no tiene la dirección del servidor", FileName)
	}
	return &cfg, nil
}

// Save escribe el emparejamiento en dir, creándolo si hace falta.
func Save(dir string, cfg *Config) error {
	if cfg == nil || cfg.Mode != "client" {
		return errors.New("solo se puede guardar un emparejamiento en modo cliente")
	}
	if strings.TrimSpace(cfg.ServerAddress) == "" {
		return errors.New("falta la dirección del servidor")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("crear %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	// 0600: la clave del servidor es una credencial de la máquina.
	if err := os.WriteFile(Path(dir), data, 0o600); err != nil {
		return fmt.Errorf("escribir %s: %w", FileName, err)
	}
	return nil
}

// Remove borra el emparejamiento: el equipo deja de ser un puesto.
func Remove(dir string) error {
	if err := os.Remove(Path(dir)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// NormalizeAddress deja la dirección del servidor en forma canónica: esquema
// explícito y sin barra final. Nadie escribe "https://" en un formulario, así
// que se asume HTTPS, que es el protocolo con el que el servidor se anuncia.
func NormalizeAddress(raw string) string {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return ""
	}
	if !strings.Contains(addr, "://") {
		addr = "https://" + addr
	}
	addr = strings.TrimRight(addr, "/")
	// "https://" sin host quedaría como "https:" al recortar; se devuelve vacío
	// para que la validación lo rechace con un mensaje claro.
	if strings.HasSuffix(addr, "://") || strings.HasSuffix(addr, ":") {
		return ""
	}
	return addr
}

// HTTPClient construye un cliente HTTP que confía en la CA del servidor cuando
// el emparejamiento la tiene guardada.
func HTTPClient(cfg *Config) (*http.Client, error) {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}
	if cfg != nil && cfg.CAPEM != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(cfg.CAPEM)) {
			return nil, errors.New("el certificado guardado del servidor no es una CA válida en PEM")
		}
		transport.TLSClientConfig.RootCAs = pool
	}
	return &http.Client{Transport: transport, Timeout: 10 * time.Second}, nil
}

// Probe comprueba que el servidor responde y que su certificado es de confianza.
// Es lo mismo que hace el navegador al abrir el sistema, pero antes de abrirlo.
func Probe(ctx context.Context, cfg *Config) error {
	cliente, err := HTTPClient(cfg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.ServerAddress+"/api/setup/status", nil)
	if err != nil {
		return err
	}
	resp, err := cliente.Do(req)
	if err != nil {
		if isCertificateError(err) {
			return fmt.Errorf("%w: este equipo no confía en el certificado de %s; volvé a emparejarlo para instalar el certificado del servidor", ErrUntrusted, cfg.ServerAddress)
		}
		return fmt.Errorf("no se pudo conectar con %s: %w", cfg.ServerAddress, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s respondió %d", cfg.ServerAddress, resp.StatusCode)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// isCertificateError reconoce el fallo de confianza TLS sin atarse al texto
// exacto de la cadena: el error viene envuelto por *url.Error.
func isCertificateError(err error) bool {
	var verification *tls.CertificateVerificationError
	if errors.As(err, &verification) {
		return true
	}
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "x509") || strings.Contains(msg, "certificate signed by unknown authority")
}

// RunClient abre el sistema del consultorio en el navegador del equipo.
//
// Espera unos segundos a que el servidor responda: al encender el equipo el
// puesto puede arrancar antes que el servidor, y no tiene sentido fallar por eso.
func RunClient(ctx context.Context, dir string) error {
	cfg, err := Load(dir)
	if err != nil {
		return err
	}
	if err := waitForServer(ctx, cfg); err != nil {
		return err
	}
	fmt.Printf("Abriendo el sistema del consultorio en %s\n", cfg.ServerAddress)
	return OpenBrowser(cfg.ServerAddress)
}

// waitForServer reintenta la conexión con espera creciente. Diez intentos de dos
// segundos cubren el arranque de un servidor que todavía está migrando la base.
func waitForServer(ctx context.Context, cfg *Config) error {
	var lastErr error
	for intento := 0; intento < 10; intento++ {
		if intento > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		err := Probe(ctx, cfg)
		if err == nil {
			return nil
		}
		// Un certificado no confiable no se arregla esperando: se corta acá para
		// que el mensaje llegue completo en vez de repetirse diez veces.
		if errors.Is(err, ErrUntrusted) {
			return err
		}
		lastErr = err
	}
	return lastErr
}

// OpenBrowser abre la URL en el navegador predeterminado del sistema y devuelve
// el control enseguida: el puesto no necesita quedarse corriendo.
func OpenBrowser(url string) error {
	var cmd string
	var args []string

	switch runtime.GOOS {
	case "windows":
		cmd = "rundll32.exe"
		args = []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		cmd = "open"
		args = []string{url}
	default:
		cmd = "xdg-open"
		args = []string{url}
	}

	if err := exec.Command(cmd, args...).Start(); err != nil {
		return fmt.Errorf("no se pudo abrir el navegador: %w", err)
	}
	return nil
}

// TrustCA instala el certificado de la CA del consultorio en el almacén de
// confianza del usuario actual, para que el navegador abra el sistema sin la
// advertencia de certificado.
//
// En Windows se usa el almacén del usuario (CurrentUser\Root), que NO exige
// elevación. Sin esto el puesto funciona igual, pero el navegador muestra una
// pantalla de advertencia que nadie del consultorio sabe atravesar.
func TrustCA(caPEM string) (bool, error) {
	if strings.TrimSpace(caPEM) == "" {
		return false, errors.New("el servidor no entregó su certificado")
	}
	if runtime.GOOS != "windows" {
		return false, errors.New("la instalación del certificado solo se implementó para Windows")
	}

	dir, err := os.MkdirTemp("", "consultorios-ca-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	certPath := filepath.Join(dir, "server-ca.pem")
	if err := os.WriteFile(certPath, []byte(caPEM), 0o600); err != nil {
		return false, err
	}

	// -addstore con el mismo certificado dos veces solo actualiza la entrada:
	// la operación es idempotente.
	//
	// En Windows, agregar una CA raíz al almacén del usuario exige una
	// confirmación interactiva del sistema; no hay forma silenciosa sin
	// privilegios de administrador. Por eso el proceso se corta solo si la
	// confirmación no llega: antes quedaba esperando para siempre, el pedido del
	// asistente nunca respondía y el emparejamiento parecía colgado. Si no se
	// instala, el puesto igual funciona: el navegador pide aceptar la conexión
	// una sola vez.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "certutil.exe", "-addstore", "-f", "-user", "Root", certPath)
	cmd.Stdin = nil // sin consola heredada: no hay a quién preguntarle
	salida, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return false, errors.New("Windows pidió confirmación para instalar el certificado y no hubo respuesta")
	}
	if err != nil {
		return false, fmt.Errorf("no se pudo instalar el certificado del servidor: %v (%s)", err, strings.TrimSpace(string(salida)))
	}
	return true, nil
}
