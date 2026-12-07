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

// TestClinicalRecordSealIsAllOrNothing: el cierre no se sella a medias. Un
// signed_at sin signed_by (o al revés) es rechazado por la base.
func TestClinicalRecordSealIsAllOrNothing(t *testing.T) {
	ctx, db := newMigratedDB(t)
	const now = "2026-10-17T15:04:05.123Z"

	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES ('ana', 'Ana', 'h', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el usuario: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO patients (full_name, created_at, updated_at) VALUES ('Paciente', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el paciente: %v", err)
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, created_by, created_at, updated_at, signed_at)
		VALUES (1, 'encounter', 1, 1, ?, ?, ?)`, now, now, now); err == nil {
		t.Error("se aceptó un cierre a medias: signed_at sin signed_by")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, created_by, created_at, updated_at, signed_by)
		VALUES (1, 'encounter', 1, 1, ?, ?, 1)`, now, now); err == nil {
		t.Error("se aceptó un cierre a medias: signed_by sin signed_at")
	}
}

// TestClinicalRecordsRejectMutationOfSignedRecords es la prueba negativa de la
// fase: una vez firmado, un registro no puede modificarse ni borrarse. Un
// borrador sí se edita (lo exige el ciclo de firma), pero nunca se borra: la
// historia no se destruye por ninguna vía.
func TestClinicalRecordsRejectMutationOfSignedRecords(t *testing.T) {
	ctx, db := newMigratedDB(t)
	const now = "2026-10-17T15:04:05.123Z"

	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES ('ana', 'Ana', 'h', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el usuario: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO patients (full_name, created_at, updated_at) VALUES ('Paciente', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el paciente: %v", err)
	}

	// Fila ya firmada: el cierre completo (sello y encadenamiento) es obligatorio.
	res, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, content, created_by, created_at, updated_at, signed_by, signed_at, chain_seq, entry_hash)
		VALUES (1, 'encounter', 1, 'original', 1, ?, ?, 1, ?, 1, 'hash-1')`, now, now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar la fila firmada: %v", err)
	}
	signedID, _ := res.LastInsertId()

	if _, err := db.ExecContext(ctx, "UPDATE clinical_records SET content = 'alterado' WHERE id = ?", signedID); err == nil {
		t.Error("un registro firmado permitió UPDATE")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM clinical_records WHERE id = ?", signedID); err == nil {
		t.Error("un registro firmado permitió DELETE")
	}

	var content string
	if err := db.QueryRowContext(ctx, "SELECT content FROM clinical_records WHERE id = ?", signedID).Scan(&content); err != nil {
		t.Fatalf("la fila firmada desapareció: %v", err)
	}
	if content != "original" {
		t.Errorf("el contenido de la fila firmada cambió: %q", content)
	}

	// Un borrador sí se edita, porque todavía no está cerrado.
	draft, err := db.ExecContext(ctx,
		"INSERT INTO clinical_records (patient_id, kind, professional_id, content, created_by, created_at, updated_at) VALUES (1, 'encounter', 1, 'borrador', 1, ?, ?)",
		now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar el borrador: %v", err)
	}
	draftID, _ := draft.LastInsertId()
	if _, err := db.ExecContext(ctx, "UPDATE clinical_records SET content = 'editado' WHERE id = ?", draftID); err != nil {
		t.Errorf("un borrador no pudo editarse: %v", err)
	}
	// Pero un borrador tampoco se borra: no existe vía de destrucción.
	if _, err := db.ExecContext(ctx, "DELETE FROM clinical_records WHERE id = ?", draftID); err == nil {
		t.Error("un borrador permitió DELETE")
	}
}

// TestCorrectionRequiresStructureAtDatabaseLevel: la estructura forzada no es
// solo una validación de la aplicación. La base rechaza una corrección sin qué
// decía, sin qué debía decir o sin motivo.
func TestCorrectionRequiresStructureAtDatabaseLevel(t *testing.T) {
	ctx, db := newMigratedDB(t)
	const now = "2026-10-17T15:04:05.123Z"

	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES ('ana', 'Ana', 'h', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el usuario: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO patients (full_name, created_at, updated_at) VALUES ('Paciente', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el paciente: %v", err)
	}
	original, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, content, created_by, created_at, updated_at, signed_by, signed_at)
		VALUES (1, 'encounter', 1, 'original', 1, ?, ?, 1, ?)`, now, now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar el original firmado: %v", err)
	}
	originalID, _ := original.LastInsertId()

	cases := []struct {
		name                             string
		previous, corrected, reasonValue string
	}{
		{"sin qué decía", "", "b", "c"},
		{"sin qué debía decir", "a", "", "c"},
		{"sin motivo", "a", "b", ""},
	}
	for _, tc := range cases {
		if _, err := db.ExecContext(ctx, `INSERT INTO clinical_records
			(patient_id, kind, professional_id, content, corrects_record_id, previous_text, corrected_text, reason, created_by, created_at, updated_at)
			VALUES (1, 'correction', 1, '', ?, ?, ?, ?, 1, ?, ?)`,
			originalID, tc.previous, tc.corrected, tc.reasonValue, now, now); err == nil {
			t.Errorf("%s: la base aceptó una corrección incompleta", tc.name)
		}
	}
}

// TestSignedCorrectionRejectsMutationAtDatabaseLevel: la aclaración firmada
// queda protegida por el mismo trigger que la atención. Cambiar cualquiera de
// sus textos, quitarle el sello o borrarla aborta. Un borrador de aclaración,
// en cambio, todavía se puede completar.
func TestSignedCorrectionRejectsMutationAtDatabaseLevel(t *testing.T) {
	ctx, db := newMigratedDB(t)
	const now = "2026-10-17T15:04:05.123Z"

	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES ('ana', 'Ana', 'h', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el usuario: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO patients (full_name, created_at, updated_at) VALUES ('Paciente', ?, ?)",
		now, now); err != nil {
		t.Fatalf("no se pudo sembrar el paciente: %v", err)
	}

	original, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, content, created_by, created_at, updated_at, signed_by, signed_at, chain_seq, entry_hash)
		VALUES (1, 'encounter', 1, 'dosis original', 1, ?, ?, 1, ?, 1, 'hash-1')`, now, now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar la atención firmada: %v", err)
	}
	originalID, _ := original.LastInsertId()

	signed, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, content, corrects_record_id, previous_text, corrected_text, reason,
		 created_by, created_at, updated_at, signed_by, signed_at, chain_seq, entry_hash)
		VALUES (1, 'correction', 1, '', ?, 'dosis original', 'dosis correcta', 'error de transcripción',
		 1, ?, ?, 1, ?, 2, 'hash-2')`, originalID, now, now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar la aclaración firmada: %v", err)
	}
	signedID, _ := signed.LastInsertId()

	attempts := []struct {
		name string
		sql  string
	}{
		{"qué decía", "UPDATE clinical_records SET previous_text = 'alterado' WHERE id = ?"},
		{"qué debía decir", "UPDATE clinical_records SET corrected_text = 'alterado' WHERE id = ?"},
		{"motivo", "UPDATE clinical_records SET reason = 'alterado' WHERE id = ?"},
		{"contenido", "UPDATE clinical_records SET content = 'alterado' WHERE id = ?"},
		{"sello", "UPDATE clinical_records SET signed_at = NULL, signed_by = NULL WHERE id = ?"},
		{"borrado", "DELETE FROM clinical_records WHERE id = ?"},
	}
	for _, attempt := range attempts {
		if _, err := db.ExecContext(ctx, attempt.sql, signedID); err == nil {
			t.Errorf("%s: se aceptó la mutación de una aclaración firmada", attempt.name)
		}
	}

	var previous, corrected, reason string
	if err := db.QueryRowContext(ctx,
		"SELECT previous_text, corrected_text, reason FROM clinical_records WHERE id = ?", signedID).
		Scan(&previous, &corrected, &reason); err != nil {
		t.Fatalf("la aclaración firmada desapareció: %v", err)
	}
	if previous != "dosis original" || corrected != "dosis correcta" || reason != "error de transcripción" {
		t.Errorf("la aclaración cambió: %q / %q / %q", previous, corrected, reason)
	}

	// INSERT OR REPLACE borra la fila en conflicto antes de insertar. El rechazo
	// al borrado también cierra esa puerta.
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO clinical_records
		(id, patient_id, kind, professional_id, content, corrects_record_id, previous_text, corrected_text, reason,
		 created_by, created_at, updated_at, signed_by, signed_at, chain_seq, entry_hash)
		VALUES (?, 1, 'correction', 1, '', ?, 'alterado', 'alterado', 'alterado', 1, ?, ?, 1, ?, 2, 'hash-2')`,
		signedID, originalID, now, now, now); err == nil {
		t.Error("INSERT OR REPLACE reemplazó una aclaración firmada")
	}

	// El borrador sigue el ciclo normal: se completa antes de firmarse.
	draft, err := db.ExecContext(ctx, `INSERT INTO clinical_records
		(patient_id, kind, professional_id, content, corrects_record_id, previous_text, corrected_text, reason,
		 created_by, created_at, updated_at)
		VALUES (1, 'correction', 1, '', ?, 'dosis original', 'dosis correcta', 'motivo', 1, ?, ?)`,
		originalID, now, now)
	if err != nil {
		t.Fatalf("no se pudo insertar la aclaración en borrador: %v", err)
	}
	draftID, _ := draft.LastInsertId()
	if _, err := db.ExecContext(ctx,
		"UPDATE clinical_records SET corrected_text = 'dosis corregida' WHERE id = ?", draftID); err != nil {
		t.Errorf("un borrador de aclaración debe poder editarse: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO clinical_records
		(id, patient_id, kind, professional_id, content, created_by, created_at, updated_at)
		VALUES (?, 1, 'encounter', 1, 'reemplazo', 1, ?, ?)`, draftID, now, now); err == nil {
		t.Error("INSERT OR REPLACE reemplazó un borrador")
	}
}
