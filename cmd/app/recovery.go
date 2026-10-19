package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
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
