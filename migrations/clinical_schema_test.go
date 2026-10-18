package migrations_test

import "testing"

// TestClinicalRecordsTableExists es la prueba de esquema de la fase clínica: la
// tabla de atenciones debe existir una vez aplicadas las migraciones. Es el
// primer peldaño de la inmutabilidad: sin tabla no hay registro que proteger.
func TestClinicalRecordsTableExists(t *testing.T) {
	ctx, db := newMigratedDB(t)

	var name string
	err := db.QueryRowContext(ctx,
		"SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", "clinical_records").Scan(&name)
	if err != nil {
		t.Fatalf("no existe la tabla %q: %v", "clinical_records", err)
	}
}

// TestClinicalRecordsRequireServerTimestamp: las marcas de tiempo las sella el
// servidor. created_at es NOT NULL y no tiene valor por defecto, de modo que la
// base rechaza una atención que llegue sin sello.
func TestClinicalRecordsRequireServerTimestamp(t *testing.T) {
	ctx, db := newMigratedDB(t)

	if _, err := db.ExecContext(ctx,
		"INSERT INTO clinical_records (patient_id, kind, professional_id, created_by) VALUES (1, 'encounter', 1, 1)"); err == nil {
		t.Error("se aceptó una atención sin marca de tiempo del servidor")
	}
}
