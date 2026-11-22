package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/appointments"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/backup"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/cleanup"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/client"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/discovery"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/historycopy"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/server"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	tlspkg "github.com/Accelwolf01/Proyecto_Software_Medico/internal/tls"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/version"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
	"github.com/Accelwolf01/Proyecto_Software_Medico/web"
)

// recoveryCommand es el subcomando de rescate. Se reconoce antes de leer los
// indicadores del servidor para que la forma natural
// "consultorios rescate-admin -data ..." funcione.
const recoveryCommand = "rescate-admin"

// runRecovery ejecuta el rescate del administrador por presencia física.
//
// El procedimiento es deliberadamente incómodo: hay que detener el servidor,
// escribir el nombre de usuario para confirmar y repetir la contraseña nueva.
// No hay secreto que probar (DA-4), así que la protección es el acceso a la
// máquina y el registro imborrable que queda en la bitácora.
func runRecovery(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet(recoveryCommand, flag.ContinueOnError)
	dataDir := fs.String("data", defaultDataDir(), "directorio donde el servidor guarda la base de datos")
	username := fs.String("usuario", "", "nombre de usuario del superadministrador (obligatorio si hay más de uno activo)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Uso: consultorios %s -data <carpeta> [-usuario <nombre>]\n\n", recoveryCommand)
		fmt.Fprintln(fs.Output(), "Detené el servidor antes de ejecutarlo. Fija una contraseña nueva para la")
		fmt.Fprintln(fs.Output(), "única cuenta de superadministrador activa y deja el rescate en la bitácora.")
		fmt.Fprintln(fs.Output(), "Si hay más de una cuenta activa, -usuario es obligatorio.")
		fmt.Fprintln(fs.Output())
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("argumento inesperado: %q", fs.Arg(0))
	}

	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		return errors.New("no se pudo resolver el directorio de datos: " + err.Error())
	}
	dbPath := filepath.Join(abs, "consultorios.db")
	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no existe una base de datos en %s; revisá la carpeta indicada con -data", dbPath)
	} else if err != nil {
		return fmt.Errorf("no se pudo leer la base de datos: %w", err)
	}

	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		return err
	}

	admins, err := auth.ActiveSuperadmins(ctx, db)
	if err != nil {
		return err
	}
	if len(admins) == 0 {
		return auth.ErrNoActiveSuperadmin
	}

	fmt.Println("Rescate del administrador")
	fmt.Println("=========================")
	fmt.Printf("Base de datos: %s\n", dbPath)
	fmt.Println("Superadministradores activos:")
	for _, admin := range admins {
		fmt.Printf("  - %s (%s)\n", admin.Username, admin.FullName)
	}

	target, err := pickAdmin(admins, strings.TrimSpace(*username))
	if err != nil {
		return err
	}

	reader := bufio.NewReader(os.Stdin)
	fmt.Printf("\nSe va a fijar una contraseña nueva para %s (%s).\n", target.FullName, target.Username)
	fmt.Printf("Escribí el nombre de usuario (%s) para confirmar: ", target.Username)
	confirmation, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("leer la confirmación: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(confirmation), target.Username) {
		return errors.New("la confirmación no coincide: no se cambió nada")
	}

	first, err := readSecret(reader, "Contraseña nueva (mínimo 8 caracteres): ")
	if err != nil {
		return err
	}
	second, err := readSecret(reader, "Repetí la contraseña nueva: ")
	if err != nil {
		return err
	}
	if first != second {
		return errors.New("las contraseñas no coinciden: no se cambió nada")
	}

	host, _ := os.Hostname()
	result, err := auth.RecoverSuperadmin(ctx, db, audit.NewWriter(db), auth.RecoveryInput{
		Username: target.Username,
		Password: auth.PersonCredential(first),
		Host:     host,
	})
	if err != nil {
		return explainRecoveryError(err)
	}

	fmt.Printf("\nListo. La contraseña de %s quedó cambiada.\n", result.Username)
	fmt.Printf("  Sesiones cerradas: %d\n", result.SessionsClosed)
	fmt.Printf("  Rescate registrado en la bitácora: admin.recover, %s\n",
		result.RecoveredAt.Format("2006-01-02 15:04:05 UTC"))
	fmt.Println("Arrancá el servidor y entrá con la contraseña nueva.")
	return nil
}

// pickAdmin aplica la misma regla que el servicio, pero antes de pedir nada:
// con una sola cuenta activa se usa esa; con varias, hay que nombrarla.
func pickAdmin(admins []auth.Superadmin, username string) (auth.Superadmin, error) {
	if username == "" {
		if len(admins) > 1 {
			names := make([]string, 0, len(admins))
			for _, admin := range admins {
				names = append(names, admin.Username)
			}
			return auth.Superadmin{}, fmt.Errorf("%w; agregá -usuario con uno de: %s",
				auth.ErrAmbiguousSuperadmin, strings.Join(names, ", "))
		}
		return admins[0], nil
	}
	for _, admin := range admins {
		if strings.EqualFold(admin.Username, username) {
			return admin, nil
		}
	}
	return auth.Superadmin{}, fmt.Errorf("%w: %q", auth.ErrRecoveryTargetNotSuperadmin, username)
}

// readSecret lee una contraseña sin mostrarla cuando la entrada es una
// terminal. Con la entrada redirigida (por ejemplo, una prueba) lee una línea:
// ocultar lo que no se muestra en pantalla no aporta nada.
func readSecret(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	if term.IsTerminal(int(os.Stdin.Fd())) {
		raw, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return "", fmt.Errorf("leer la contraseña: %w", err)
		}
		return string(raw), nil
	}
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("leer la contraseña: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// explainRecoveryError traduce el bloqueo de SQLite, que en la práctica
// significa que el servidor sigue escribiendo, a una instrucción concreta.
func explainRecoveryError(err error) error {
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "locked") || strings.Contains(message, "busy") {
		return fmt.Errorf("%w; si el servidor está en ejecución, detenelo y volvé a intentar", err)
	}
	return err
}

// restoreCommand es el subcomando para restaurar desde un respaldo.
const restoreCommand = "restore"

// runRestore ejecuta la restauración de un respaldo.
// Requiere que el servidor esté detenido (base de datos cerrada).
func runRestore(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet(restoreCommand, flag.ContinueOnError)
	dataDir := fs.String("data", defaultDataDir(), "directorio donde el servidor guarda la base de datos")
	backupPath := fs.String("backup", "", "ruta al archivo .zip del respaldo (obligatorio)")
	force := fs.Bool("force", false, "sobrescribir sin confirmación (peligroso)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Uso: consultorios %s -backup <archivo.zip> -data <carpeta> [-force]\n\n", restoreCommand)
		fmt.Fprintln(fs.Output(), "ADVERTENCIA: Esta operación REEMPLAZARÁ la base de datos y los archivos")
		fmt.Fprintln(fs.Output(), "de datos actuales. El servidor DEBE estar detenido.")
		fmt.Fprintln(fs.Output())
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *backupPath == "" {
		return errors.New("falta -backup con la ruta al archivo .zip del respaldo")
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("argumento inesperado: %q", fs.Arg(0))
	}

	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		return errors.New("no se pudo resolver el directorio de datos: " + err.Error())
	}

	backupAbs, err := filepath.Abs(*backupPath)
	if err != nil {
		return errors.New("no se pudo resolver la ruta del respaldo: " + err.Error())
	}

	if _, err := os.Stat(backupAbs); err != nil {
		return fmt.Errorf("el archivo de respaldo no existe: %w", err)
	}

	dbPath := filepath.Join(abs, "consultorios.db")

	// Verificar que el servidor no esté corriendo (la BD no debe estar bloqueada).
	// Intentamos abrir la BD; si falla por "locked" o "busy", el servidor sigue vivo.
	testDB, err := store.Open(ctx, dbPath)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "locked") || strings.Contains(strings.ToLower(err.Error()), "busy") {
			return fmt.Errorf("la base de datos está bloqueada: el servidor sigue en ejecución. Detenelo antes de restaurar: %w", err)
		}
		// Si no existe, está bien (puede ser primera restauración).
	} else {
		_ = testDB.Close()
	}

	if !*force {
		fmt.Println("⚠️  ADVERTENCIA: Esta operación DESTRUIRÁ la base de datos actual y la reemplazará con el respaldo.")
		fmt.Printf("Directorio de datos: %s\n", abs)
		fmt.Printf("Archivo de respaldo: %s\n", backupAbs)
		fmt.Print("\nEscribí \"RESTAURAR\" para confirmar: ")

		reader := bufio.NewReader(os.Stdin)
		confirmation, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("leer la confirmación: %w", err)
		}
		if strings.TrimSpace(confirmation) != "RESTAURAR" {
			return errors.New("confirmación incorrecta: no se cambió nada")
		}
	}

	// Verificar integridad del respaldo antes de restaurar.
	fmt.Println("\nVerificando integridad del respaldo...")
	// El backup.Verify acepta tanto .zip como _manifest.json
	if _, err := backup.Verify(backupAbs); err != nil {
		return fmt.Errorf("el respaldo no pasa la verificación de integridad: %w", err)
	}
	fmt.Println("✓ Integridad verificada")

	// Restaurar.
	fmt.Println("Restaurando...")
	targetDataDir := abs
	err = backup.Restore(ctx, backupAbs, dbPath, targetDataDir)
	if err != nil {
		return fmt.Errorf("error durante la restauración: %w", err)
	}

	// Ejecutar migraciones por si el respaldo es de una versión anterior.
	fmt.Println("Ejecutando migraciones...")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("abrir BD restaurada: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		return fmt.Errorf("migrar BD restaurada: %w", err)
	}

	fmt.Println("\n✓ Restauración completada con éxito.")
	fmt.Println("Ahora podés iniciar el servidor normalmente.")
	return nil
}

// promoteCommand es el subcomando para promover un cliente a servidor.
const promoteCommand = "promote"

// runPromote ejecuta la promoción de cliente a servidor:
// 1. Restaura el respaldo
// 2. Arranca el servidor (bloquea hasta Ctrl+C)
func runPromote(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet(promoteCommand, flag.ContinueOnError)
	dataDir := fs.String("data", defaultDataDir(), "directorio donde el servidor guardará la base de datos")
	backupPath := fs.String("backup", "", "ruta al archivo .zip del respaldo (obligatorio)")
	addr := fs.String("addr", "0.0.0.0:8080", "dirección de escucha del servidor (0.0.0.0 para red local)")
	force := fs.Bool("force", false, "sobrescribir sin confirmación (peligroso)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Uso: consultorios %s -backup <archivo.zip> -data <carpeta> [-addr <ip:puerto>] [-force]\n\n", promoteCommand)
		fmt.Fprintln(fs.Output(), "PROMOCIÓN CLIENTE → SERVIDOR")
		fmt.Fprintln(fs.Output(), "=============================")
		fmt.Fprintln(fs.Output(), "Este comando restaura un respaldo y arranca el servidor en la misma máquina.")
		fmt.Fprintln(fs.Output(), "Útil cuando el servidor original falló y este cliente debe tomar el control.")
		fmt.Fprintln(fs.Output())
		fmt.Fprintln(fs.Output(), "ADVERTENCIA: Esta operación DESTRUIRÁ cualquier base de datos existente en -data.")
		fmt.Fprintln(fs.Output(), "El servidor DEBE estar detenido en la máquina original.")
		fmt.Fprintln(fs.Output())
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *backupPath == "" {
		return errors.New("falta -backup con la ruta al archivo .zip del respaldo")
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("argumento inesperado: %q", fs.Arg(0))
	}

	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		return errors.New("no se pudo resolver el directorio de datos: " + err.Error())
	}

	backupAbs, err := filepath.Abs(*backupPath)
	if err != nil {
		return errors.New("no se pudo resolver la ruta del respaldo: " + err.Error())
	}

	if _, err := os.Stat(backupAbs); err != nil {
		return fmt.Errorf("el archivo de respaldo no existe: %w", err)
	}

	dbPath := filepath.Join(abs, "consultorios.db")

	// Verificar que no haya servidor corriendo en esta máquina (BD bloqueada).
	testDB, err := store.Open(ctx, dbPath)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "locked") || strings.Contains(strings.ToLower(err.Error()), "busy") {
			return fmt.Errorf("la base de datos está bloqueada: hay un servidor corriendo en esta máquina. Detenelo antes de promover: %w", err)
		}
	} else {
		_ = testDB.Close()
	}

	if !*force {
		fmt.Println("⚠️  PROMOCIÓN CLIENTE → SERVIDOR")
		fmt.Println("================================")
		fmt.Printf("Directorio de datos: %s\n", abs)
		fmt.Printf("Archivo de respaldo: %s\n", backupAbs)
		fmt.Printf("Servidor escuchará en: %s\n", *addr)
		fmt.Println()
		fmt.Println("ADVERTENCIA: Esto REEMPLAZARÁ la base de datos actual si existe.")
		fmt.Println("El servidor original DEBE estar detenido (apagado).")
		fmt.Print("\nEscribí \"PROMOVER\" para confirmar: ")

		reader := bufio.NewReader(os.Stdin)
		confirmation, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("leer la confirmación: %w", err)
		}
		if strings.TrimSpace(confirmation) != "PROMOVER" {
			return errors.New("confirmación incorrecta: no se cambió nada")
		}
	}

	// Paso 1: Verificar integridad del respaldo.
	fmt.Println("\n[1/3] Verificando integridad del respaldo...")
	if _, err := backup.Verify(backupAbs); err != nil {
		return fmt.Errorf("el respaldo no pasa la verificación de integridad: %w", err)
	}
	fmt.Println("    ✓ Integridad verificada")

	// Paso 2: Restaurar.
	fmt.Println("[2/3] Restaurando base de datos, adjuntos y documentos...")
	err = backup.Restore(ctx, backupAbs, dbPath, abs)
	if err != nil {
		return fmt.Errorf("error durante la restauración: %w", err)
	}
	fmt.Println("    ✓ Restauración completada")

	// Paso 3: Ejecutar migraciones por si el respaldo es de versión anterior.
	fmt.Println("[3/3] Ejecutando migraciones...")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("abrir BD restaurada: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		return fmt.Errorf("migrar BD restaurada: %w", err)
	}
	fmt.Println("    ✓ Migraciones aplicadas")

	fmt.Println("\n✓ Promoción completada. Iniciando servidor...")
	fmt.Println("   Presioná Ctrl+C para detener.")

	// Eliminar client_config.json si existe (ya no es cliente).
	clientConfigPath := filepath.Join(abs, "client_config.json")
	if _, err := os.Stat(clientConfigPath); err == nil {
		_ = os.Remove(clientConfigPath)
		fmt.Println("   (client_config.json eliminado: esta máquina ya no es cliente)")
	}

	// Arrancar el servidor (reutilizar run() pero con addr personalizado).
	return runServer(ctx, abs, *addr)
}

// runServer arranca el servidor HTTP (extraído de run() para reutilizar en promote).
func runServer(ctx context.Context, dataDir, addr string) error {
	dbPath := filepath.Join(dataDir, "consultorios.db")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		return err
	}

	machineKey, _ := getMachineKey(ctx, db)

	registry := permissions.NewRegistry()
	if err := registry.RegisterModules(permissions.ProductModules()...); err != nil {
		return err
	}
	if err := registry.RegisterModules(permissions.Modules()...); err != nil {
		return err
	}
	if err := registry.RegisterModules(auth.Modules()...); err != nil {
		return err
	}
	if err := registry.Register(permissions.ProductCapabilities()...); err != nil {
		return err
	}
	if err := registry.Register(auth.Capabilities()...); err != nil {
		return err
	}
	if err := registry.Register(permissions.Capabilities()...); err != nil {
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
	attachmentSvc := clinical.NewAttachmentService(db, dataDir, writer)
	appointmentSvc := appointments.NewService(db, writer)
	documentSvc := documents.NewService(db, writer)
	issuingSvc := documents.NewIssuingService(db, dataDir, documents.NewFPDFRenderer(), writer, attachmentSvc)
	deliverySvc := documents.NewDeliveryService(db, writer)
	historySvc := historycopy.NewService(db, dataDir, patientSvc, clinicalSvc, attachmentSvc, writer)

	verifyIntegrity(ctx, reader, clinicalSvc)

	hostnames, _ := tlspkg.GetLocalHostnames()
	certPaths, err := tlspkg.EnsureCerts(dataDir, hostnames...)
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
		Addr: addr,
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
			DataDir:           dataDir,
			ClientConfigDir:   client.Dir(),
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	esquema := "http"
	if certPathsValid {
		esquema = "https"
	}
	var mdnsServer *discovery.Server
	if machineKey != "" {
		host, portStr, _ := net.SplitHostPort(addr)
		port, _ := strconv.Atoi(portStr)
		mdnsServer = discovery.NewServer(host, port, version.Version, esquema)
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

	proto := esquema
	log.Printf("sistema de consultorios %s", version.Version)
	log.Printf("base de datos: %s", dbPath)
	log.Printf("escuchando en %s://%s", proto, addr)

	var serveErr error
	if certPathsValid {
		certPaths, _ := tlspkg.EnsureCerts(dataDir, hostnames...)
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

// runCleanup ejecuta la limpieza de mantenimiento (T8.11).
// Purgar sesiones expiradas, archivos temporales antiguos.
func runCleanup(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("cleanup", flag.ContinueOnError)
	dataDir := fs.String("data", defaultDataDir(), "directorio de datos del servidor")
	sessionTTL := fs.Duration("session-ttl", 30*24*time.Hour, "tiempo tras expiración para purgar sesión (ej: 720h=30d)")
	auditRetention := fs.Duration("audit-retention", 730*24*time.Hour, "retención auditoría (NO se usa en v1, inmutable)")
	tempRetention := fs.Duration("temp-retention", 7*24*time.Hour, "retención archivos temporales")
	dryRun := fs.Bool("dry-run", false, "solo mostrar qué se haría, sin borrar")
	force := fs.Bool("force", false, "ejecutar sin confirmación (peligroso)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Uso: consultorios cleanup -data <carpeta> [-session-ttl <duración>] [-temp-retention <duración>] [-dry-run] [-force]\n\n")
		fmt.Fprintln(fs.Output(), "LIMPIEZA DE MANTENIMIENTO (T8.11)")
		fmt.Fprintln(fs.Output(), "=================================")
		fmt.Fprintln(fs.Output(), "Purga datos NO clínicos que ya no son necesarios:")
		fmt.Fprintln(fs.Output(), "  - Sesiones cerradas/expiradas antiguas")
		fmt.Fprintln(fs.Output(), "  - Archivos temporales (data/tmp/, data/uploads/)")
		fmt.Fprintln(fs.Output())
		fmt.Fprintln(fs.Output(), "IMPORTANTE: La bitácora de auditoría NO se purga (inmutable por ley, 15 años retención).")
		fmt.Fprintln(fs.Output(), "El servidor DEBE estar detenido.")
		fmt.Fprintln(fs.Output())
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("argumento inesperado: %q", fs.Arg(0))
	}

	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		return errors.New("no se pudo resolver el directorio de datos: " + err.Error())
	}

	dbPath := filepath.Join(abs, "consultorios.db")
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("no existe base de datos en %s", dbPath)
	}

	// Verificar que el servidor no esté corriendo.
	testDB, err := store.Open(ctx, dbPath)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "locked") || strings.Contains(strings.ToLower(err.Error()), "busy") {
			return fmt.Errorf("la base de datos está bloqueada: el servidor sigue en ejecución. Detenelo antes de limpiar: %w", err)
		}
	} else {
		_ = testDB.Close()
	}

	if !*force && !*dryRun {
		fmt.Println("⚠️  LIMPIEZA DE MANTENIMIENTO")
		fmt.Println("=============================")
		fmt.Printf("Directorio de datos: %s\n", abs)
		fmt.Printf("Sesiones > %v tras expirar: SE PURGARÁN\n", *sessionTTL)
		fmt.Printf("Archivos temp > %v: SE ELIMINARÁN\n", *tempRetention)
		fmt.Println()
		fmt.Println("La bitácora de auditoría NO se toca (inmutable por ley).")
		fmt.Print("\nEscribí \"LIMPIAR\" para confirmar: ")

		reader := bufio.NewReader(os.Stdin)
		confirmation, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("leer confirmación: %w", err)
		}
		if strings.TrimSpace(confirmation) != "LIMPIAR" {
			return errors.New("confirmación incorrecta: no se cambió nada")
		}
	}

	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("abrir BD: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		return fmt.Errorf("migrar BD: %w", err)
	}

	writer := audit.NewWriter(db)

	cfg := cleanup.DefaultConfig(abs)
	cfg.SessionTTL = *sessionTTL
	cfg.AuditLogRetention = *auditRetention
	cfg.TempDirRetention = *tempRetention

	if *dryRun {
		fmt.Println("=== DRY RUN (no se borra nada) ===")
		// Solo contar qué se borraría.
		cutoff := time.Now().UTC().Add(-cfg.SessionTTL)
		cutoffStr := cutoff.Format(time.RFC3339Nano)
		var wouldPurge int64
		_ = db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sessions
			 WHERE (closed_at IS NOT NULL AND closed_at < ?)
			    OR (closed_at IS NULL AND expires_at < ?)`,
			cutoffStr, cutoffStr).Scan(&wouldPurge)
		fmt.Printf("Sesiones que se purgarían: %d\n", wouldPurge)

		// Temp files.
		tempDirs := []string{
			filepath.Join(abs, "tmp"),
			filepath.Join(abs, "uploads"),
		}
		var wouldRemoveFiles, wouldRemoveDirs int64
		cutoffTemp := time.Now().Add(-cfg.TempDirRetention)
		for _, dir := range tempDirs {
			if _, err := os.Stat(dir); os.IsNotExist(err) {
				continue
			}
			_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() && info.ModTime().Before(cutoffTemp) {
					wouldRemoveFiles++
				}
				return nil
			})
			_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
				if err == nil && info.IsDir() && path != dir {
					entries, _ := os.ReadDir(path)
					if len(entries) == 0 {
						wouldRemoveDirs++
					}
				}
				return nil
			})
		}
		fmt.Printf("Archivos temp que se eliminarían: %d\n", wouldRemoveFiles)
		fmt.Printf("Directorios temp vacíos que se eliminarían: %d\n", wouldRemoveDirs)
		fmt.Println("\nPara ejecutar realmente, omití -dry-run")
		return nil
	}

	fmt.Println("Ejecutando limpieza...")
	result := cleanup.Run(ctx, db, cfg, writer)

	fmt.Printf("\n✓ Limpieza completada en %d ms\n", result.DurationMs)
	fmt.Printf("  Sesiones purgadas:       %d\n", result.SessionsPurged)
	fmt.Printf("  Entradas auditoría:      %d (no se purga, inmutable)\n", result.AuditEntriesPurged)
	fmt.Printf("  Archivos temp eliminados: %d\n", result.TempFilesRemoved)
	fmt.Printf("  Directorios vacíos:       %d\n", result.TempDirsRemoved)

	if result.Warning != "" {
		fmt.Printf("\n⚠️  %s\n", result.Warning)
	}
	if result.Error != "" {
		return fmt.Errorf("error durante limpieza: %s", result.Error)
	}

	return nil
}
