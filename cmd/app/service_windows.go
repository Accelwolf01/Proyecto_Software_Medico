//go:build windows

package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
)

// serviceName es el nombre con el que el instalador registra el servicio. Tiene
// que coincidir con el de installer\service_install.bat: es la llave con la que
// el administrador de servicios encuentra este proceso.
const serviceName = "ConsultoriosServer"

// isWindowsService responde si el proceso lo lanzó el administrador de
// servicios. En ese caso no hay consola ni entrada estándar: el binario tiene
// que hablar el protocolo del SCM o Windows lo mata a los 30 segundos con el
// error 1053 ("el servicio no respondió oportunamente").
func isWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// runAsWindowsService conecta el servidor con el administrador de servicios.
// Devuelve cuando el servicio se detiene; el error de arranque se informa por
// el código de salida que reporta svc.Run.
func runAsWindowsService() error {
	redirectServiceLog()
	if err := svc.Run(serviceName, &serviceHandler{}); err != nil {
		log.Printf("servicio: %v", err)
		return err
	}
	return nil
}

// serviceHandler traduce las órdenes del administrador de servicios al ciclo de
// vida del servidor: arrancar, informar que está corriendo, y apagarse ordenado
// cuando llega la parada.
type serviceHandler struct{}

func (h *serviceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	// El SCM espera el estado de arranque mientras se abre la base y se levanta
	// el servidor; sin ese aviso la parada se rechaza.
	status <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- run(ctx) }()

	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for {
		select {
		case err := <-done:
			if err != nil {
				log.Printf("servidor detenido: %v", err)
				return false, 1
			}
			return false, 0
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- request.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				// El apagado cierra la base y anuncia por mDNS que se va; se le
				// da tiempo a terminar antes de soltar el servicio.
				select {
				case <-done:
				case <-time.After(15 * time.Second):
					log.Printf("el apagado no terminó en 15 segundos")
				}
				return false, 0
			}
		}
	}
}

// redirectServiceLog manda el registro a un archivo del directorio de datos. Un
// servicio no tiene consola: sin esto los avisos de arranque y de integridad no
// los vería nadie.
func redirectServiceLog() {
	dir := dataDirFromArgs()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return
	}
	file, err := os.OpenFile(filepath.Join(dir, "servicio.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return
	}
	log.SetOutput(file)
}

// dataDirFromArgs busca el -data con el que el SCM lanzó el proceso. Se lee a
// mano porque el registro tiene que quedar listo antes del flag.Parse de run.
func dataDirFromArgs() string {
	for index, arg := range os.Args[1:] {
		for _, prefix := range []string{"-data=", "--data="} {
			if strings.HasPrefix(arg, prefix) {
				return strings.TrimPrefix(arg, prefix)
			}
		}
		if (arg == "-data" || arg == "--data") && index+2 <= len(os.Args)-1 {
			return os.Args[index+2]
		}
	}
	return defaultDataDir()
}
