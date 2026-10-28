package documents

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/audit"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/migrate"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// fixedNow es el reloj de las pruebas: fijo y en UTC para que los sellos del
// servidor sean verificables.
var fixedNow = time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC)

func newService(t *testing.T) (context.Context, *sql.DB, *Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "documents.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Run(ctx, db, migrations.FS); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", err)
	}
	svc := NewService(db, audit.NewWriter(db))
	svc.now = func() time.Time { return fixedNow }
	return ctx, db, svc
}

func seedUser(t *testing.T, ctx context.Context, db *sql.DB, name string) int64 {
	t.Helper()
	res, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		name, name, "hash", fixedNow.Format(time.RFC3339Nano), fixedNow.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("sembrar el usuario %q: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("obtener el id del usuario: %v", err)
	}
	return id
}

func bodyHash(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

func TestListTypesIncludesTheSeededCatalog(t *testing.T) {
	ctx, _, svc := newService(t)

	types, err := svc.ListTypes(ctx)
	if err != nil {
		t.Fatalf("listar los tipos: %v", err)
	}
	// 3 tipos originales + 2 nuevos de la migración 0030 (incapacity, recommendations)
	if len(types) != 5 {
		t.Fatalf("se esperaban 5 tipos sembrados, hay %d", len(types))
	}
	if types[0].Code != "prescription" || types[0].NumberPrefix != "REC" {
		t.Errorf("el primer tipo no es la receta: %+v", types[0])
	}
	if !types[0].RequiresPatient {
		t.Error("la receta debería exigir paciente")
	}

	enabled, err := svc.EnabledTypes(ctx)
	if err != nil {
		t.Fatalf("listar los tipos activos: %v", err)
	}
	if len(enabled) != 5 {
		t.Errorf("se esperaban 5 tipos activos, hay %d", len(enabled))
	}
}

func TestCreateTypeAddsARowAndRejectsDuplicates(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "admin")

	created, err := svc.CreateType(ctx, actor, TypeInput{
		Code: "Medical_Leave", Name: "Incapacidad", NumberPrefix: "inc", RequiresPatient: true,
	})
	if err != nil {
		t.Fatalf("crear el tipo: %v", err)
	}
	if created.Code != "medical_leave" {
		t.Errorf("el código no se normalizó: %q", created.Code)
	}
	if created.NumberPrefix != "INC" {
		t.Errorf("el prefijo no se normalizó: %q", created.NumberPrefix)
	}
	// 5 tipos existentes (3 originales + 2 de migración 0030 con posiciones 10 y 20), el nuevo queda en posición 21
	if created.Position != 21 || !created.Enabled {
		t.Errorf("el tipo nuevo no quedó al final y activo: %+v", created)
	}

	if _, err := svc.CreateType(ctx, actor, TypeInput{
		Code: "medical_leave", Name: "Otra", NumberPrefix: "OTR",
	}); !errors.Is(err, ErrTypeCodeTaken) {
		t.Errorf("se esperaba ErrTypeCodeTaken, se obtuvo %v", err)
	}

	bad := []TypeInput{
		{Code: "9malo", Name: "Malo", NumberPrefix: "MAL"},
		{Code: "sin_nombre", Name: "  ", NumberPrefix: "SIN"},
		{Code: "prefijo_largo", Name: "Largo", NumberPrefix: "DEMASIADOLARGO"},
	}
	for _, in := range bad {
		if _, err := svc.CreateType(ctx, actor, in); !errors.Is(err, ErrInvalidType) {
			t.Errorf("se esperaba ErrInvalidType para %+v, se obtuvo %v", in, err)
		}
	}
}

func TestDisableTypeKeepsItInTheCatalog(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "admin")

	updated, err := svc.SetTypeEnabled(ctx, actor, "prescription", false)
	if err != nil {
		t.Fatalf("desactivar el tipo: %v", err)
	}
	if updated.Enabled {
		t.Error("el tipo quedó activo después de desactivarlo")
	}

	enabled, err := svc.EnabledTypes(ctx)
	if err != nil {
		t.Fatalf("listar los tipos activos: %v", err)
	}
	for _, tp := range enabled {
		if tp.Code == "prescription" {
			t.Fatal("un tipo desactivado sigue apareciendo entre los activos")
		}
	}

	all, err := svc.ListTypes(ctx)
	if err != nil {
		t.Fatalf("listar todos los tipos: %v", err)
	}
	// 5 tipos originales (3 + 2 de migración 0030), desactivar no borra
	if len(all) != 5 {
		t.Errorf("desactivar no debe borrar el tipo: hay %d", len(all))
	}

	if _, err := svc.SetTypeEnabled(ctx, actor, "no_existe", true); !errors.Is(err, ErrTypeNotFound) {
		t.Errorf("se esperaba ErrTypeNotFound, se obtuvo %v", err)
	}
}

func TestPublishVersionKeepsThePreviousOne(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")

	first, err := svc.PublishVersion(ctx, actor, "prescription", VersionInput{
		Title:      "Receta médica",
		Body:       "Rp.\n\nMedicamentos: {{medicamentos}}\n",
		ChangeNote: "Plantilla inicial",
	})
	if err != nil {
		t.Fatalf("publicar la primera versión: %v", err)
	}
	if first.Version != 1 {
		t.Fatalf("la primera versión debería ser 1, es %d", first.Version)
	}
	if first.PublisherName != "Dra. Ana Gómez" {
		t.Errorf("el autor no se resolvió: %q", first.PublisherName)
	}
	if first.Body != "Rp.\n\nMedicamentos: {{medicamentos}}" {
		t.Errorf("el cuerpo no se normalizó: %q", first.Body)
	}
	if first.BodyHash != bodyHash(first.Body) {
		t.Errorf("el hash no corresponde al cuerpo: %q", first.BodyHash)
	}

	second, err := svc.PublishVersion(ctx, actor, "prescription", VersionInput{
		Title:      "Receta médica",
		Body:       "Rp.\n\nMedicamentos: {{medicamentos}}\nIndicaciones: {{indicaciones}}",
		ChangeNote: "Se agregan indicaciones",
	})
	if err != nil {
		t.Fatalf("publicar la segunda versión: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("la segunda versión debería ser 2, es %d", second.Version)
	}
	if second.TemplateID != first.TemplateID {
		t.Error("las dos versiones deberían pertenecer a la misma plantilla")
	}

	tmpl, versions, err := svc.TemplateHistory(ctx, "prescription")
	if err != nil {
		t.Fatalf("consultar el historial: %v", err)
	}
	if tmpl.ID != first.TemplateID {
		t.Errorf("la plantilla del historial no coincide: %d", tmpl.ID)
	}
	if len(versions) != 2 {
		t.Fatalf("se esperaban 2 versiones, hay %d", len(versions))
	}
	if versions[0].Version != 2 || versions[1].Version != 1 {
		t.Errorf("las versiones no vienen de la más nueva a la más vieja: %+v", versions)
	}
	if versions[1].Body != first.Body || versions[1].BodyHash != first.BodyHash {
		t.Error("la versión 1 cambió al publicar la 2")
	}

	currentTmpl, current, err := svc.CurrentVersion(ctx, "prescription")
	if err != nil {
		t.Fatalf("consultar la versión vigente: %v", err)
	}
	if currentTmpl.ID != tmpl.ID || current.Version != 2 {
		t.Errorf("la versión vigente no es la última: %+v / %+v", currentTmpl, current)
	}

	var stored string
	if err := db.QueryRowContext(ctx,
		"SELECT body FROM document_template_versions WHERE id = ?", first.ID).Scan(&stored); err != nil {
		t.Fatalf("leer la versión 1: %v", err)
	}
	if stored != first.Body {
		t.Errorf("la versión 1 en la base cambió: %q", stored)
	}
}

func TestConcurrentPublishesAllocateDistinctVersions(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")

	const writers = 8
	var wg sync.WaitGroup
	versions := make([]int, writers)
	errs := make([]error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v, err := svc.PublishVersion(ctx, actor, "prescription", VersionInput{
				Title: "Receta",
				Body:  "Rp. versión " + string(rune('A'+i)),
			})
			if err != nil {
				errs[i] = err
				return
			}
			versions[i] = v.Version
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("el escritor %d falló: %v", i, err)
		}
	}
	sort.Ints(versions)
	for i, v := range versions {
		if v != i+1 {
			t.Fatalf("las versiones no son correlativas: %v", versions)
		}
	}

	var count int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM document_template_versions").Scan(&count); err != nil {
		t.Fatalf("contar las versiones: %v", err)
	}
	if count != writers {
		t.Errorf("se esperaban %d versiones, hay %d", writers, count)
	}
	if err := audit.NewReader(db).VerifyChain(ctx); err != nil {
		t.Errorf("la bitácora quedó inconsistente: %v", err)
	}
}

func TestPublishRejectsUnusableInput(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")

	cases := []struct {
		name string
		code string
		in   VersionInput
		want error
	}{
		{"sin título", "prescription", VersionInput{Body: "texto"}, ErrInvalidTemplate},
		{"sin cuerpo", "prescription", VersionInput{Title: "Receta"}, ErrInvalidTemplate},
		{"tipo inexistente", "no_existe", VersionInput{Title: "Receta", Body: "texto"}, ErrTypeNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.PublishVersion(ctx, actor, tc.code, tc.in); !errors.Is(err, tc.want) {
				t.Errorf("se esperaba %v, se obtuvo %v", tc.want, err)
			}
		})
	}

	if _, err := svc.PublishVersion(ctx, actor, "prescription", VersionInput{
		Title: "Receta", Body: strings.Repeat("a", maxBodyRunes+1),
	}); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("se esperaba ErrInvalidTemplate por cuerpo demasiado largo, se obtuvo %v", err)
	}
}

func TestTemplateVersionsAndTypeCodeAreImmutable(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")

	version, err := svc.PublishVersion(ctx, actor, "prescription", VersionInput{
		Title: "Receta médica", Body: "Rp. texto",
	})
	if err != nil {
		t.Fatalf("publicar la versión: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		"UPDATE document_template_versions SET body = 'alterado' WHERE id = ?", version.ID); err == nil {
		t.Error("una versión de plantilla permitió un UPDATE")
	}
	if _, err := db.ExecContext(ctx,
		"DELETE FROM document_template_versions WHERE id = ?", version.ID); err == nil {
		t.Error("una versión de plantilla permitió un DELETE")
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE document_types SET code = 'otro' WHERE code = 'prescription'"); err == nil {
		t.Error("el código de un tipo de documento permitió un UPDATE")
	}
}

func TestPublishLeavesAnAuditRecord(t *testing.T) {
	ctx, db, svc := newService(t)
	actor := seedUser(t, ctx, db, "Dra. Ana Gómez")

	published, err := svc.PublishVersion(ctx, actor, "privacy_notice", VersionInput{
		Title: "Aviso de privacidad", Body: "Texto del aviso", ChangeNote: "Primera publicación",
	})
	if err != nil {
		t.Fatalf("publicar la versión: %v", err)
	}

	records, err := audit.NewReader(db).ByEntity(ctx, "document_template", strconv.FormatInt(published.TemplateID, 10), 10)
	if err != nil {
		t.Fatalf("consultar la auditoría: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("se esperaba 1 evento de auditoría, hay %d", len(records))
	}
	record := records[0]
	if record.Action != "document.template.publish" {
		t.Errorf("acción inesperada: %q", record.Action)
	}
	for _, want := range []string{`"version":1`, published.BodyHash, "privacy_notice"} {
		if !strings.Contains(record.Details, want) {
			t.Errorf("el detalle no contiene %q: %s", want, record.Details)
		}
	}
	if err := audit.NewReader(db).VerifyChain(ctx); err != nil {
		t.Errorf("la cadena de auditoría no verifica: %v", err)
	}
}
