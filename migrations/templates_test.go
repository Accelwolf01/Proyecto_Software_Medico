package migrations_test

import (
	"database/sql"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/migrations"
)

// camposDePlantilla devuelve las claves de una plantilla en orden de presentación.
func camposDePlantilla(t *testing.T, db *sql.DB, specialty string) []string {
	t.Helper()
	rows, err := db.Query(
		`SELECT f.key
		 FROM encounter_template_fields f
		 JOIN encounter_templates t ON t.id = f.template_id
		 WHERE t.specialty_code = ?
		 ORDER BY f.position`, specialty)
	if err != nil {
		t.Fatalf("leer los campos de %q: %v", specialty, err)
	}
	defer func() { _ = rows.Close() }()

	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatalf("leer un campo de %q: %v", specialty, err)
		}
		keys = append(keys, key)
	}
	return keys
}

// TestGeneralTemplateHasFullSections: la plantilla general trae las secciones
// que se esperan de una atención, con el motivo de consulta primero.
func TestGeneralTemplateHasFullSections(t *testing.T) {
	_, db := newMigratedDB(t)

	keys := camposDePlantilla(t, db, "medicine")
	esperadas := []string{
		"motivo_consulta", "enfermedad_actual", "antecedentes", "presion_arterial",
		"temperatura", "peso_kg", "talla_cm", "examen_fisico", "diagnostico",
		"plan", "recomendaciones",
	}
	if len(keys) != len(esperadas) {
		t.Fatalf("campos = %v, se esperaban %d", keys, len(esperadas))
	}
	for i, key := range esperadas {
		if keys[i] != key {
			t.Errorf("posición %d = %q, se esperaba %q", i, keys[i], key)
		}
	}
}

// TestTemplateUpgradeRespectsCustomSections: la migración completa solo las
// plantillas intactas. Una plantilla con secciones propias no se pisa.
func TestTemplateUpgradeRespectsCustomSections(t *testing.T) {
	ctx, db := newMigratedDB(t)

	// Se vuelve la plantilla general al juego original y se personaliza
	// odontología, para reproducir una instalación anterior a esta migración.
	if _, err := db.ExecContext(ctx,
		`DELETE FROM encounter_template_fields
		 WHERE template_id = (SELECT id FROM encounter_templates WHERE specialty_code = 'medicine')`); err != nil {
		t.Fatalf("limpiar la plantilla general: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO encounter_template_fields (template_id, key, label, field_type, options, position, required)
		 SELECT id, 'motivo_consulta', 'Motivo de consulta', 'textarea', '[]', 0, 0
		 FROM encounter_templates WHERE specialty_code = 'medicine'`); err != nil {
		t.Fatalf("sembrar el juego original: %v", err)
	}
	legado := []struct {
		key, label string
	}{
		{"hallazgos", "Hallazgos"},
		{"diagnostico", "Diagnóstico"},
		{"plan", "Plan"},
	}
	for position, campo := range legado {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO encounter_template_fields (template_id, key, label, field_type, options, position, required)
			 SELECT id, ?, ?, 'textarea', '[]', ?, 0
			 FROM encounter_templates WHERE specialty_code = 'medicine'`, campo.key, campo.label, position+1); err != nil {
			t.Fatalf("sembrar %q: %v", campo.key, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO encounter_template_fields (template_id, key, label, field_type, options, position, required)
		 SELECT id, 'propia', 'Sección propia', 'textarea', '[]', 99, 0
		 FROM encounter_templates WHERE specialty_code = 'dentistry'`); err != nil {
		t.Fatalf("personalizar odontología: %v", err)
	}

	upgrade, err := migrations.FS.ReadFile("0029_general_clinical_template.sql")
	if err != nil {
		t.Fatalf("leer la migración: %v", err)
	}
	if _, err := db.ExecContext(ctx, string(upgrade)); err != nil {
		t.Fatalf("aplicar la migración de plantilla: %v", err)
	}

	if keys := camposDePlantilla(t, db, "medicine"); len(keys) != 11 {
		t.Errorf("la plantilla general quedó con %d campos: %v", len(keys), keys)
	}
	odontologia := camposDePlantilla(t, db, "dentistry")
	propias := 0
	for _, key := range odontologia {
		if key == "propia" {
			propias++
		}
	}
	if propias != 1 {
		t.Errorf("la sección propia de odontología se perdió: %v", odontologia)
	}
}
