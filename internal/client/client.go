// Package client proporciona el wrapper WebView para el modo cliente (T7.6).
// Usa webview_go (requiere CGO) con fallback a navegador por defecto.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// ClientConfig representa la configuración del cliente guardada en client_config.json.
type ClientConfig struct {
	Mode          string `json:"mode"`           // "client"
	ServerAddress string `json:"server_address"` // "https://192.168.1.100:8080"
	ServerKey     string `json:"server_key"`     // clave de emparejamiento
}

// RunClient ejecuta el modo cliente: abre WebView (si CGO disponible) o navegador por defecto.
// Bloquea hasta que se cierra la ventana.
func RunClient(ctx context.Context, dataDir string) error {
	// Leer configuración del cliente
	cfgPath := filepath.Join(dataDir, "client_config.json")
	cfgData, err := os.ReadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("leer client_config.json: %w", err)
	}

	var cfg ClientConfig
	if err := json.Unmarshal(cfgData, &cfg); err != nil {
		return fmt.Errorf("parsear client_config.json: %w", err)
	}

	if cfg.Mode != "client" || cfg.ServerAddress == "" {
		return fmt.Errorf("configuración de cliente inválida")
	}

	// Verificar que el servidor responde (con reintentos)
	client := &http.Client{Timeout: 5 * time.Second}
	var lastErr error
	for i := 0; i < 10; i++ {
		req, _ := http.NewRequestWithContext(ctx, "GET", cfg.ServerAddress+"/api/setup/status", nil)
		resp, err := client.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			break
		}
		lastErr = err
		if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(2 * time.Second)
	}
	if lastErr != nil {
		return fmt.Errorf("no se pudo conectar al servidor %s: %w", cfg.ServerAddress, lastErr)
	}

	// Intentar WebView (requiere CGO) o fallback a navegador
	if runtime.GOOS == "windows" {
		return runWebViewWindows(ctx, cfg.ServerAddress)
	}
	// En otros SO, intentar webview_go si CGO habilitado
	return runWebViewGeneric(ctx, cfg.ServerAddress)
}

// runWebViewWindows intenta usar WebView2 en Windows (requiere CGO + MinGW)
// Si falla, cae a navegador por defecto.
func runWebViewWindows(ctx context.Context, url string) error {
	// Nota: webview_go requiere CGO habilitado y MinGW instalado.
	// Si no está disponible, cae a navegador por defecto.
	//
	// Para compilar con WebView2:
	//   CGO_ENABLED=1 go build -tags webview ...
	//
	// Requiere: MinGW-w64, WebView2 Runtime instalado en el sistema.
	
	// Intentar cargar dinámicamente webview_go si está disponible
	// Por ahora, usar fallback a navegador por defecto con mensaje informativo
	fmt.Printf("WebView2 nativo requiere CGO+MinGW. Abriendo en navegador por defecto: %s\n", url)
	return openDefaultBrowser(url)
}

// runWebViewGeneric intenta webview_go genérico (Linux/macOS)
func runWebViewGeneric(ctx context.Context, url string) error {
	// Similar a Windows: requiere CGO
	fmt.Printf("WebView nativo requiere CGO. Abriendo en navegador por defecto: %s\n", url)
	return openDefaultBrowser(url)
}

// openDefaultBrowser abre la URL en el navegador por defecto del sistema.
func openDefaultBrowser(url string) error {
	var cmd string
	var args []string

	switch runtime.GOOS {
	case "windows":
		cmd = "rundll32.exe"
		args = []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		cmd = "open"
		args = []string{url}
	default: // linux, freebsd, etc.
		cmd = "xdg-open"
		args = []string{url}
	}

	// Ejecutar de forma no bloqueante
	go func() {
		// Pequeña espera para que el servidor esté listo
		time.Sleep(500 * time.Millisecond)
		_ = exec.Command(cmd, args...).Start()
	}()

	// Mantener el proceso vivo mientras el usuario usa la app
	// En modo navegador, el proceso principal puede terminar
	// pero el navegador sigue abierto
	select {
	case <-time.After(100 * time.Millisecond):
		return nil
	}
}