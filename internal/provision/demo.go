package provision

import (
	"context"
	"errors"
	"fmt"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

// demoDocumentType marca a los pacientes de demostración. El padrón no tiene
// etiquetas, así que el tipo de documento es la marca visible y estable: se
// puede filtrar por ella y no se confunde con un documento real.
const demoDocumentType = "DEMO"

// demoPatient es un paciente de prueba con su atención ya redactada.
type demoPatient struct {
	fullName       string
	documentNumber string
	birthDate      string
	phone          string
	address        string
	email          string
	content        string
}

// SeedDemo carga cinco pacientes de demostración con una atención firmada cada
// uno. Es idempotente: si ya hay pacientes marcados como DEMO, no agrega nada.
//
// Las atenciones se firman con el encadenamiento real del servicio clínico, así
// que quedan tan inmutables como cualquier otra: el comando está pensado para
// una instalación de prueba, no para ensuciar la base de un consultorio real.
func (s *Service) SeedDemo(ctx context.Context, actorID int64) (int, error) {
	var existentes int
	if err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM patients WHERE document_type = ?", demoDocumentType).Scan(&existentes); err != nil {
		return 0, fmt.Errorf("verificar los pacientes de demostración: %w", err)
	}
	if existentes > 0 {
		return 0, nil
	}

	doctor, err := s.users.ByUsername(ctx, DoctorUsername)
	if err != nil {
		if errors.Is(err, auth.ErrUserNotFound) {
			return 0, fmt.Errorf("no existe la cuenta %q: completá el asistente de primer arranque", DoctorUsername)
		}
		return 0, err
	}
	if doctor.Disabled() {
		return 0, fmt.Errorf("la cuenta %q está deshabilitada: habilitala antes de cargar la demostración", DoctorUsername)
	}

	for _, demo := range demoPatients() {
		patient, err := s.patients.Create(ctx, actorID, patients.Input{
			FullName:       demo.fullName,
			DocumentType:   demoDocumentType,
			DocumentNumber: demo.documentNumber,
			BirthDate:      demo.birthDate,
			Phone:          demo.phone,
			Address:        demo.address,
			Email:          demo.email,
		})
		if err != nil {
			return 0, fmt.Errorf("crear el paciente de demostración %q: %w", demo.fullName, err)
		}

		record, err := s.clinical.CreateEncounter(ctx, doctor.ID, clinical.EncounterInput{
			PatientID:      patient.ID,
			ProfessionalID: doctor.ID,
			Content:        demo.content,
		})
		if err != nil {
			return 0, fmt.Errorf("crear la atención de %q: %w", demo.fullName, err)
		}
		if _, err := s.clinical.Sign(ctx, doctor.ID, record.ID); err != nil {
			return 0, fmt.Errorf("firmar la atención de %q: %w", demo.fullName, err)
		}
	}
	return len(demoPatients()), nil
}

// demoPatients devuelve los cinco casos. Son ficticios y están escritos para
// mostrar la plantilla general completa: motivo, enfermedad actual,
// antecedentes, signos vitales, examen físico, diagnóstico, plan y
// recomendaciones.
func demoPatients() []demoPatient {
	return []demoPatient{
		{
			fullName:       "María Fernanda Gómez",
			documentNumber: "DEMO-0001",
			birthDate:      "1991-03-14",
			phone:          "300 555 0101",
			address:        "Calle 45 # 12-30, Bogotá",
			email:          "maria.gomez@example.com",
			content: `Motivo de consulta: cefalea de tres días de evolución.
Enfermedad actual: refiere cefalea holocraneana, sorda, de intensidad moderada, que aumenta al final de la jornada y mejora con el descanso. Niega fiebre, náuseas, vómito, déficit motor o alteración visual.
Antecedentes: migraña ocasional en la adolescencia. Sin hipertensión ni diabetes conocidas. No consume alcohol ni tabaco.
Presión arterial: 118/76 mmHg
Temperatura: 36.6 °C
Peso: 62 kg
Talla: 164 cm
Examen físico: paciente alerta, orientada, afebril. Cuello sin rigidez. Fondo de ojo no realizado. Examen neurológico sin déficit. Piel y mucosas normales.
Diagnóstico: cefalea tensional. Se descartan signos de alarma.
Plan: analgesia con acetaminofén 500 mg cada 8 horas por tres días. Hidratación y pausas activas. Control si persiste o aparecen signos de alarma.
Recomendaciones: acudir a urgencias si presenta fiebre, vómito en proyectil, déficit de fuerza, alteración del habla o cefalea súbita e intensa.`,
		},
		{
			fullName:       "Jorge Iván Ramírez",
			documentNumber: "DEMO-0002",
			birthDate:      "1967-08-02",
			phone:          "310 555 0102",
			address:        "Carrera 68 # 22-14, Medellín",
			email:          "jorge.ramirez@example.com",
			content: `Motivo de consulta: control de hipertensión arterial.
Enfermedad actual: refiere adherencia al tratamiento con losartán 50 mg diarios. Niega cefalea, visión borrosa, dolor torácico o disnea. Camina 30 minutos tres veces por semana.
Antecedentes: hipertensión arterial diagnosticada hace ocho años. Dislipidemia en manejo con dieta. Padre con infarto agudo de miocardio a los 65 años.
Presión arterial: 132/84 mmHg
Temperatura: 36.4 °C
Peso: 84 kg
Talla: 172 cm
Examen físico: paciente en buen estado general, afebril, sin ingurgitación yugular. Ruidos cardíacos rítmicos sin soplos. Pulmones con murmullo vesicular conservado. Abdomen blando, no doloroso. Edema de miembros inferiores ausente.
Diagnóstico: hipertensión arterial esencial controlada. Sobrepeso.
Plan: continuar losartán 50 mg diarios. Solicitar perfil lipídico y creatinina. Valorar ajuste de dosis según resultados.
Recomendaciones: reducir el consumo de sal, mantener actividad física regular y asistir a control en tres meses con los exámenes.`,
		},
		{
			fullName:       "Luisa Fernanda Torres",
			documentNumber: "DEMO-0003",
			birthDate:      "1998-11-27",
			phone:          "320 555 0103",
			address:        "Avenida 30 # 5-60, Cali",
			email:          "luisa.torres@example.com",
			content: `Motivo de consulta: dolor de garganta y congestión nasal de cuatro días.
Enfermedad actual: comenzó con odinofagia y rinorrea, luego tos seca y malestar general. Niega disnea, dolor torácico o fiebre alta. No ha usado antibióticos.
Antecedentes: rinofaringitis frecuentes en época de lluvias. Sin alergias conocidas. No fuma.
Presión arterial: 110/70 mmHg
Temperatura: 37.8 °C
Peso: 58 kg
Talla: 160 cm
Examen físico: faringe eritematosa sin exudados. Amígdalas de tamaño normal. Congestión nasal bilateral. Auscultación pulmonar limpia. Ganglios cervicales móviles y dolorosos a la palpación.
Diagnóstico: rinofaringitis viral aguda.
Plan: manejo sintomático con acetaminofén y solución salina nasal. Reposo e hidratación. No se indica antibiótico.
Recomendaciones: consultar si aparece fiebre persistente, dificultad para respirar, dolor torácico o síntomas que empeoran después de siete días.`,
		},
		{
			fullName:       "Carlos Andrés Mejía",
			documentNumber: "DEMO-0004",
			birthDate:      "1980-05-09",
			phone:          "315 555 0104",
			address:        "Calle 100 # 15-25, Bogotá",
			email:          "carlos.mejia@example.com",
			content: `Motivo de consulta: dolor lumbar de dos semanas.
Enfermedad actual: dolor en la región lumbar baja, mecánico, que aumenta al levantar peso y mejora con el reposo. Sin irradiación a miembros inferiores. Niega pérdida de fuerza, alteración de esfínteres o fiebre.
Antecedentes: episodios previos de lumbalgia por carga laboral. Sin cirugías. Trabaja en bodega con levantamiento repetido de cargas.
Presión arterial: 124/80 mmHg
Temperatura: 36.5 °C
Peso: 88 kg
Talla: 178 cm
Examen físico: columna lumbar con contractura paravertebral bilateral. Dolor a la palpación de musculatura lumbar. Lasègue negativo bilateral. Fuerza y sensibilidad conservadas en miembros inferiores. Reflejos osteotendinosos simétricos.
Diagnóstico: lumbalgia mecánica sin signos de alarma.
Plan: analgesia con ibuprofeno 400 mg cada 8 horas con alimentos por cinco días. Calor local y ejercicios de estiramiento. Incapacidad laboral por tres días.
Recomendaciones: evitar levantar cargas sin apoyo, fortalecer el core y consultar de inmediato si aparece debilidad, adormecimiento en la zona genital o pérdida de control de esfínteres.`,
		},
		{
			fullName:       "Ana María Cárdenas",
			documentNumber: "DEMO-0005",
			birthDate:      "1963-12-01",
			phone:          "318 555 0105",
			address:        "Carrera 43 # 18-70, Barranquilla",
			email:          "ana.cardenas@example.com",
			content: `Motivo de consulta: control de diabetes mellitus tipo 2.
Enfermedad actual: refiere adherencia irregular a metformina 850 mg dos veces al día. No mide la glucemia con regularidad. Niega hipoglucemias, visión borrosa o dolor en los pies.
Antecedentes: diabetes mellitus tipo 2 diagnosticada hace doce años. Hipertensión arterial en tratamiento con enalapril 10 mg diarios. Madre con diabetes.
Presión arterial: 138/86 mmHg
Temperatura: 36.3 °C
Peso: 76 kg
Talla: 158 cm
Examen físico: paciente alerta, afebril. Piel sin lesiones. Pulsos pedios presentes y simétricos. Sensibilidad conservada al monofilamento en ambos pies. Sin úlceras.
Diagnóstico: diabetes mellitus tipo 2 con control irregular. Hipertensión arterial.
Plan: reforzar adherencia a metformina. Solicitar hemoglobina glicosilada, glucemia en ayunas, creatinina y perfil lipídico. Control en un mes con resultados.
Recomendaciones: registrar la glucemia, mantener dieta baja en azúcares y caminar al menos 30 minutos diarios. Revisar los pies a diario y consultar ante cualquier herida.`,
		},
	}
}
