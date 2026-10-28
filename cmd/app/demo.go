package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/catalog"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/documents"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/fields"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/provision"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// runDemo carga los cinco pacientes de demostración con su historia firmada.
//
// Es un comando aparte y no una opción del servidor por una razón clínica: las
// atenciones firmadas son inmutables, así que esto no debe entrar en la base de
// un consultorio real por accidente. El asistente de primer arranque lo ofrece
// como casilla, apagada por defecto.
func runDemo(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("demo", flag.ContinueOnError)
	dataDir := flags.String("data", defaultDataDir(), "directorio donde el servidor guarda la base de datos")
	if err := flags.Parse(args); err != nil {
		return err
	}

	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		return errors.New("no se pudo resolver el directorio de datos: " + err.Error())
	}
	db, err := store.Open(ctx, filepath.Join(abs, "consultorios.db"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		return err
	}

	// Los datos de demostración necesitan un administrador que quede como autor
	// de los pacientes en la bitácora.
	var actorID int64
	err = db.QueryRowContext(ctx,
		"SELECT id FROM users WHERE is_superadmin = 1 AND disabled_at IS NULL ORDER BY id LIMIT 1").Scan(&actorID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("el sistema todavía no está configurado: completá el asistente de primer arranque")
	}
	if err != nil {
		return fmt.Errorf("buscar el administrador: %w", err)
	}

	registry, err := buildRegistry()
	if err != nil {
		return err
	}
	writer := audit.NewWriter(db)
	userSvc := auth.NewUserService(db, writer)
	permSvc := permissions.NewService(db, registry, writer)
	fieldSvc := fields.NewService(db, writer)
	catalogSvc := catalog.NewService(db, writer)
	patientSvc := patients.NewService(db, fieldSvc, writer)
	clinicalSvc := clinical.NewService(db, writer)
	documentSvc := documents.NewService(db, writer)
	prov := provision.NewService(db, userSvc, permSvc, catalogSvc, patientSvc, clinicalSvc, documentSvc)

	// Los pacientes de demostración se firman con la cuenta genérica de médico,
	// así que el comando la asegura igual que el asistente. En una instalación
	// que ya tenía datos, esto agrega el médico y la secretaría si faltaban, y
	// muestra las contraseñas una sola vez.
	enabled, err := catalogSvc.Enabled(ctx)
	if err != nil {
		return err
	}
	primary := ""
	for _, especialidad := range enabled {
		if especialidad.Code == "medicine" {
			primary = "medicine"
			break
		}
	}
	if primary == "" && len(enabled) > 0 {
		primary = enabled[0].Code
	}
	structure, err := prov.EnsureStructure(ctx, actorID, primary)
	if err != nil {
		return err
	}
	for _, account := range structure.Accounts {
		if account.Created {
			fmt.Printf("Cuenta creada: %s (%s) — usuario %s, contraseña %s\n",
				account.FullName, account.Role, account.Username, account.Password)
		}
	}

	cargados, err := prov.SeedDemo(ctx, actorID)
	if err != nil {
		return err
	}
	if cargados == 0 {
		fmt.Println("Los pacientes de demostración ya estaban cargados; no se agregó nada.")
		return nil
	}
	fmt.Printf("%d pacientes de demostración cargados, con su historia clínica firmada.\n", cargados)
	return nil
}
