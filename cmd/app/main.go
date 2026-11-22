// Command app es el punto de entrada del servidor del sistema de consultorios.
//
// Un mismo binario cumple las funciones de servidor y, más adelante, de cliente
// según el modo elegido en el primer arranque (T7.1). Durante el desarrollo el
// servidor escucha en localhost: es el mismo camino de código que usará la red
// local, por lo que la fase de red solo cambiará dónde vive el servidor.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/appointments"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/backup"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/client"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/discovery"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/historycopy"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/provision"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/server"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	tlspkg "github.com/Accelwolf01/Proyecto_Software_Medico/internal/tls"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/version"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/versioncheck"
	"github.com/Accelwolf01/Proyecto_Software_Medico/web"
)

// sessionTTL es el tiempo de vida de una sesión: doce horas, suficiente para una
// jornada de consultorio sin obligar a reautenticar a media mañana.
const sessionTTL = 12 * time.Hour

// recoveryCommand se declara en cmd/app/recovery.go

func main() {
	// El administrador de servicios de Windows no pasa por la consola: si el
	// proceso lo lanzó él, se atiende su protocolo o Windows lo apaga con el
	// error 1053.
	if isWindowsService() {
		if err := runAsWindowsService(); err != nil {
			log.Fatalf("servicio: %v", err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Modo cliente: client
	//
	// El FlagSet tiene que ser propio y parsear desde os.Args[2:]: con el
	// FlagSet global, flag.Parse() arranca en la palabra "client", no la
	// reconoce como opción y corta ahí, con lo que -data se ignoraba.
	if len(os.Args) > 1 && os.Args[1] == "client" {
		clienteFlags := flag.NewFlagSet("client", flag.ExitOnError)
		dataDir := clienteFlags.String("data", client.Dir(), "carpeta de configuración del puesto")
		if err := clienteFlags.Parse(os.Args[2:]); err != nil {
			log.Fatalf("cliente: %v", err)
		}
		if err := client.RunClient(context.Background(), *dataDir); err != nil {
			log.Fatalf("cliente: %v", err)
		}
		return
	}

	// Comando de restauración desde respaldo (T8.3)
	if len(os.Args) > 1 && os.Args[1] == "restore" {
		if err := runRestore(ctx, os.Args[2:]); err != nil {
			log.Fatalf("no se pudo restaurar el respaldo: %v", err)
		}
		return
	}

	// Comando de promoción cliente → servidor (T8.4): restaura backup y arranca como servidor.
	if len(os.Args) > 1 && os.Args[1] == "promote" {
		if err := runPromote(ctx, os.Args[2:]); err != nil {
			log.Fatalf("no se pudo promover a servidor: %v", err)
		}
		return
	}

	// El rescate del administrador es un subcomando, no una opción del servidor:
	// tiene que poder ejecutarse con el servidor detenido y sin arrancar nada más.
	if len(os.Args) > 1 && os.Args[1] == recoveryCommand {
		if err := runRecovery(ctx, os.Args[2:]); err != nil {
			log.Fatalf("no se pudo rescatar al administrador: %v", err)
		}
		return
	}

	// Comando de limpieza de mantenimiento (T8.11): purga sesiones expiradas, temp files.
	if len(os.Args) > 1 && os.Args[1] == "cleanup" {
		if err := runCleanup(ctx, os.Args[2:]); err != nil {
			log.Fatalf("limpieza falló: %v", err)
		}
		return
	}

	// Carga de datos de demostración: cinco pacientes con historia firmada.
	// Es un comando aparte porque esas atenciones son inmutables: nadie debe
	// meterlas en la base de un consultorio real sin querer.
	if len(os.Args) > 1 && os.Args[1] == "demo" {
		if err := runDemo(ctx, os.Args[2:]); err != nil {
			log.Fatalf("no se pudieron cargar los datos de demostración: %v", err)
		}
		return
	}

	// Un equipo ya emparejado como puesto de trabajo no levanta un servidor
	// local: abre el sistema del consultorio en el navegador. Va acá, después de
	// los subcomandos explícitos, para que restore, promote y rescate-admin sigan
	// funcionando en un puesto aunque esté emparejado.
	if client.Exists(client.Dir()) {
		if err := client.RunClient(ctx, client.Dir()); err != nil {
			log.Fatalf("puesto de trabajo: %v", err)
		}
		return
	}

	if err := run(ctx); err != nil {
		log.Fatalf("no se pudo iniciar el servidor: %v", err)
	}
}

func getMachineKey(ctx context.Context, db *sql.DB) (string, error) {
	var key string
	err := db.QueryRowContext(ctx, `SELECT value FROM system_config WHERE key = 'machine_key'`).Scan(&key)
	if err != nil {
		return "", err
	}
	return key, nil
}

func run(ctx context.Context) error {
	dataDir := flag.String("data", defaultDataDir(), "directorio donde el servidor guarda la base de datos")
	addr := flag.String("addr", "127.0.0.1:8080", "dirección de escucha (por defecto solo local)")
	updateURL := flag.String("update-url", versioncheck.DefaultURL, "fuente de la última versión publicada; vacío desactiva el aviso de actualización")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Uso: %s [opciones]\n       %s %s -data <carpeta> [-usuario <nombre>]\n       %s client -data <carpeta>\n\n",
			os.Args[0], os.Args[0], recoveryCommand, os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		return errors.New("no se pudo resolver el directorio de datos: " + err.Error())
	}

	dbPath := filepath.Join(abs, "consultorios.db")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	if err := migrarConRespaldo(ctx, db, abs, dbPath); err != nil {
		return err
	}

	// El aviso de versión nueva consulta una fuente externa en segundo plano; si
	// no hay internet, falla en silencio y no frena el arranque.
	updateChecker := versioncheck.NewChecker(db, version.Version, *updateURL)
	go updateChecker.Run(ctx)

	// Leer clave de máquina para mDNS (si existe)
	machineKey, _ := getMachineKey(ctx, db)

	// Cada módulo declara sus capacidades al arrancar; el registro se compone
	// aquí y el servidor lo usa para saber qué permisos existen. El catálogo de
	// producto declara desde ya los módulos de las fases siguientes para que los
	// permisos no cambien de nombre cuando esos módulos lleguen.
	registry, err := buildRegistry()
	if err != nil {
		return err
	}

	writer := audit.NewWriter(db)
	reader := audit.NewReader(db)
	userSvc := auth.NewUserService(db, writer)
	sessionSvc := auth.NewSessionService(db, sessionTTL)
	permSvc := permissions.NewService(db, registry, writer)
	fieldSvc := fields.NewService(db, writer)
	catalogSvc := catalog.NewService(db, writer)
	patientSvc := patients.NewService(db, fieldSvc, writer)
	clinicalSvc := clinical.NewService(db, writer)
	templateSvc := clinical.NewTemplateService(db, writer)
	attachmentSvc := clinical.NewAttachmentService(db, abs, writer)
	appointmentSvc := appointments.NewService(db, writer)
	documentSvc := documents.NewService(db, writer)
	issuingSvc := documents.NewIssuingService(db, abs, documents.NewFPDFRenderer(), writer, attachmentSvc)
	deliverySvc := documents.NewDeliveryService(db, writer)
	historySvc := historycopy.NewService(db, abs, patientSvc, clinicalSvc, attachmentSvc, writer)
	provisionSvc := provision.NewService(db, userSvc, permSvc, catalogSvc, patientSvc, clinicalSvc, documentSvc)

	// Las plantillas clínicas se publican al aprovisionar, pero una instalación
	// que ya pasó el asistente no vuelve a hacerlo. La migración agrega los
	// tipos; acá se completa lo que necesita un autor real. Es idempotente.
	if err := provisionSvc.EnsureClinicalTemplatesAtStartup(ctx, documentSvc); err != nil {
		log.Printf("ADVERTENCIA: no se pudieron publicar las plantillas clínicas: %v", err)
	}

	// Servicio de respaldo (T8.2 - a demanda, T8.3 - restore flow, T8.7 - copia externa)
	backupsDir := filepath.Join(abs, "backups")
	backupSvc := server.NewBackupService(abs, backupsDir)

	// Cargar configuración de copia externa guardada en system_config (T8.7).
	var extCfgJSON string
	_ = db.QueryRowContext(ctx, `SELECT value FROM system_config WHERE key = 'backup_external_copy_config'`).Scan(&extCfgJSON)
	if extCfgJSON != "" {
		var extCfg backup.ExternalCopyConfig
		if err := json.Unmarshal([]byte(extCfgJSON), &extCfg); err == nil {
			backupSvc.SetExternalCopyConfig(&extCfg)
			if extCfg.Enabled {
				log.Printf("Copia externa automática habilitada: %s", extCfg.DestPath)
				if extCfg.WarnIfCloud && backup.IsCloudSyncPath(extCfg.DestPath) {
					log.Printf("ADVERTENCIA: El destino externo parece carpeta sincronizada en nube. Los respaldos NO están cifrados.")
				}
			}
		}
	}

	// La inmutabilidad no solo se impide, se comprueba (art. 18). Al arrancar se
	// verifican el encadenamiento de la bitácora y el de los registros clínicos
	// firmados. No se aborta a propósito: un consultorio no puede quedar
	// inutilizable por una edición hecha por fuera; la detección se registra en el
	// log y queda consultable en /api/audit/verify. A la escala de la v1 revisar
	// toda la cadena es barato; con años de bitácora hará falta un punto de control
	// incremental.
	verifyIntegrity(ctx, reader, clinicalSvc)

	// Generar/obtener certificados TLS para la red local (T7.5)
	hostnames, _ := tlspkg.GetLocalHostnames()
	certPaths, err := tlspkg.EnsureCerts(abs, hostnames...)
	certPathsValid := false
	if err == nil && certPaths != nil {
		_, tlsErr := tlspkg.TLSConfigForServer(certPaths.ServerCert, certPaths.ServerKey)
		if tlsErr != nil {
			log.Printf("ADVERTENCIA: no se pudo cargar configuración TLS: %v", tlsErr)
		} else {
			log.Printf("TLS habilitado con certificado en %s", certPaths.ServerCert)
			certPathsValid = true
		}
	} else {
		log.Printf("ADVERTENCIA: ejecutando sin TLS (HTTP): %v", err)
	}

	srv := &http.Server{
		Addr: *addr,
		Handler: server.New(server.Options{
			DB:                server.DBPinger{DB: db},
			Static:            web.FS,
			Version:           version.Version,
			Users:             userSvc,
			Sessions:          sessionSvc,
			Perms:             permSvc,
			Auditor:           writer,
			AuditReader:       reader,
			Patients:          patientSvc,
			Fields:            fieldSvc,
			Catalog:           catalogSvc,
			Clinical:          clinicalSvc,
			Templates:         templateSvc,
			Attachments:       attachmentSvc,
			Appointments:      appointmentSvc,
			Documents:         documentSvc,
			Issuing:           issuingSvc,
			Deliveries:        deliverySvc,
			HistoryDeliveries: historySvc,
			Backup:            backupSvc,
			Provision:         provisionSvc,
			Update:            updateChecker,
			DataDir:           abs,
			ClientConfigDir:   client.Dir(),
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Iniciar mDNS discovery si hay clave de máquina (setup completado)
	scheme := "http"
	if certPathsValid {
		scheme = "https"
	}
	var mdnsServer *discovery.Server
	if machineKey != "" {
		// Extraer puerto del addr
		host, portStr, _ := net.SplitHostPort(*addr)
		port, _ := strconv.Atoi(portStr)
		mdnsServer = discovery.NewServer(host, port, version.Version, scheme)
		if err := mdnsServer.Start(ctx); err != nil {
			log.Printf("ADVERTENCIA: no se pudo iniciar mDNS: %v", err)
		} else {
			log.Printf("mDNS anunciando en %s:%d", mdnsServer.Addr(), mdnsServer.Port())
		}
	}

	go func() {
		<-ctx.Done()
		if mdnsServer != nil {
			_ = mdnsServer.Stop()
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	proto := scheme
	log.Printf("sistema de consultorios %s", version.Version)
	log.Printf("base de datos: %s", dbPath)
	log.Printf("escuchando en %s://%s", proto, *addr)

	var serveErr error
	if certPathsValid {
		// Para TLS necesitamos los archivos de cert/key
		certPaths, _ := tlspkg.EnsureCerts(abs, hostnames...)
		if certPaths != nil {
			serveErr = srv.ListenAndServeTLS(certPaths.ServerCert, certPaths.ServerKey)
		} else {
			serveErr = srv.ListenAndServe()
		}
	} else {
		serveErr = srv.ListenAndServe()
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return nil
}

// buildRegistry declara las capacidades de todos los módulos. Lo usan el
// servidor y los comandos que arman servicios para que el catálogo de permisos
// sea siempre el mismo.
func buildRegistry() (*permissions.Registry, error) {
	registry := permissions.NewRegistry()
	if err := registry.RegisterModules(permissions.ProductModules()...); err != nil {
		return nil, err
	}
	if err := registry.RegisterModules(permissions.Modules()...); err != nil {
		return nil, err
	}
	if err := registry.RegisterModules(auth.Modules()...); err != nil {
		return nil, err
	}
	if err := registry.Register(permissions.ProductCapabilities()...); err != nil {
		return nil, err
	}
	if err := registry.Register(auth.Capabilities()...); err != nil {
		return nil, err
	}
	if err := registry.Register(permissions.Capabilities()...); err != nil {
		return nil, err
	}
	return registry, nil
}

// defaultDataDir resuelve el directorio de datos por defecto. Antes de aceptar
// el valor junto al ejecutable se respeta la variable de entorno
// CONSULTORIOS_DATA, que es útil para pruebas y para instalaciones portables.
func defaultDataDir() string {
	if dir := os.Getenv("CONSULTORIOS_DATA"); dir != "" {
		return dir
	}
	exe, err := os.Executable()
	if err != nil {
		return "data"
	}
	return filepath.Join(filepath.Dir(exe), "data")
}

// verifyIntegrity comprueba las cadenas de hashes y deja constancia en el log.
// No devuelve error a propósito: que una edición hecha por fuera haya alterado
// un registro no debe impedir arrancar; el consultorio tiene que poder seguir
// trabajando y la advertencia queda visible en el log y en /api/audit/verify.
func verifyIntegrity(ctx context.Context, reader *audit.Reader, clinicalSvc *clinical.Service) {
	if err := reader.VerifyChain(ctx); err != nil {
		log.Printf("ADVERTENCIA DE INTEGRIDAD: la bitácora no supera la verificación: %v", err)
	} else {
		log.Printf("integridad: encadenamiento de la bitácora verificado")
	}
	checked, err := clinicalSvc.VerifyAllIntegrity(ctx)
	if err != nil {
		log.Printf("ADVERTENCIA DE INTEGRIDAD: un registro clínico firmado fue alterado: %v", err)
	} else {
		log.Printf("integridad: %d registros clínicos firmados verificados", checked)
	}
}
