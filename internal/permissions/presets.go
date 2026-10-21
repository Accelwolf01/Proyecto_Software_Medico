package permissions

// Preset es una plantilla de rol. El administrador parte de una plantilla y
// ajusta, en lugar de construir el rol desde cero; es el camino por defecto para
// crear un rol nuevo.
type Preset struct {
	// Key es la clave estable de la plantilla.
	Key string
	// Name es el nombre sugerido del rol, en español.
	Name string
	// Description explica para qué sirve la plantilla, en español.
	Description string
	// Permissions son las capacidades que concede. Solo incluye claves
	// declaradas por algún módulo.
	Permissions []string
}

// Claves de las plantillas de rol del producto.
const (
	// PresetOwner es el acceso total del consultorio: administra usuarios, roles
	// y respaldos, además de lo clínico.
	PresetOwner = "owner"
	// PresetProfessional es el rol de un médico u odontólogo.
	PresetProfessional = "professional"
	// PresetSecretary es el rol de secretaría: atiende pacientes y agenda, y no
	// abre historias clínicas.
	PresetSecretary = "secretary"
)

// professionalPermissions es el conjunto del profesional: lo clínico más el
// trabajo de agenda. También puede registrar y revocar las autorizaciones de
// datos y de terceros de sus pacientes, y marcar el fallecimiento del titular,
// que es lo que habilita el acceso de los causahabientes.
var professionalPermissions = []string{
	PermPatientsRead,
	PermPatientsUpdate,
	PermPatientsDataAuthorization,
	PermPatientsThirdParty,
	PermPatientsDeceased,
	PermClinicalRead,
	PermClinicalWrite,
	PermClinicalSign,
	PermClinicalCorrect,
	PermClinicalExport,
	PermDocumentsRead,
	PermDocumentsIssue,
	PermDocumentsDeliver,
	PermAppointmentsRead,
	PermAppointmentsManage,
	PermAppointmentsAvailability,
	PermReportsRead,
}

// secretaryPermissions es el conjunto de secretaría: administra pacientes y
// agenda, sin ninguna capacidad sobre la historia clínica. Es quien recibe al
// paciente y quien suele capturar las autorizaciones de datos.
var secretaryPermissions = []string{
	PermPatientsRead,
	PermPatientsCreate,
	PermPatientsUpdate,
	PermPatientsImport,
	PermPatientsDataAuthorization,
	PermPatientsThirdParty,
	PermDocumentsRead,
	PermDocumentsDeliver,
	PermAppointmentsRead,
	PermAppointmentsManage,
}

// BuildPresets arma las plantillas de rol del producto. La plantilla de dueño
// incluye todas las capacidades declaradas, incluidas las que un módulo agregue
// después; las demás son listas explícitas que se recortan a lo declarado.
func BuildPresets(reg *Registry) []Preset {
	registered := map[string]bool{}
	for _, key := range reg.Keys() {
		registered[key] = true
	}

	return []Preset{
		{
			Key:         PresetOwner,
			Name:        "Dueño / Administrador",
			Description: "Acceso total: administra usuarios, roles, respaldos y también lo clínico y lo administrativo.",
			Permissions: reg.Keys(),
		},
		{
			Key:         PresetProfessional,
			Name:        "Profesional",
			Description: "Médico u odontólogo: abre y escribe historias clínicas, y trabaja la agenda.",
			Permissions: filterRegistered(professionalPermissions, registered),
		},
		{
			Key:         PresetSecretary,
			Name:        "Secretaría",
			Description: "Atiende pacientes y agenda. No abre historias clínicas.",
			Permissions: filterRegistered(secretaryPermissions, registered),
		},
	}
}

// filterRegistered conserva solo las claves declaradas, sin repetir y en el
// orden original, de modo que un preset nunca conceda algo inexistente.
func filterRegistered(keys []string, registered map[string]bool) []string {
	out := make([]string, 0, len(keys))
	seen := map[string]bool{}
	for _, key := range keys {
		if !registered[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}
