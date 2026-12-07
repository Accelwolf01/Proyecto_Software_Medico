package permissions

// Claves de los módulos del sistema. Una clave agrupa capacidades y produce una
// pestaña de navegación. Se declaran aquí para que el registro, los presets y la
// interfaz de administración compartan la misma fuente.
const (
	ModuleUsers        = "users"
	ModuleRoles        = "roles"
	ModulePatients     = "patients"
	ModuleCatalog      = "catalog"
	ModuleClinical     = "clinical"
	ModuleDocuments    = "documents"
	ModuleAppointments = "appointments"
	ModuleReports      = "reports"
	ModuleAudit        = "audit"
	ModuleBackup       = "backup"
)

// Capacidades del producto que se declaran en la fase de permisos aunque su
// pantalla llegue en una fase posterior. Un módulo que se agregue después debe
// extender este catálogo en lugar de volver a declarar estas claves, porque el
// registro rechaza una capacidad repetida.
//
// La clave es estable y viaja en las tablas de concesiones; el prefijo nombra el
// módulo al que pertenece.
const (
	// PermPatientsRead permite ver y buscar pacientes.
	PermPatientsRead = "patients.read"
	// PermPatientsCreate permite registrar pacientes.
	PermPatientsCreate = "patients.create"
	// PermPatientsUpdate permite editar los datos administrativos de un paciente.
	PermPatientsUpdate = "patients.update"
	// PermPatientsImport permite importar pacientes desde una planilla.
	PermPatientsImport = "patients.import"
	// PermPatientsDataAuthorization permite registrar y revocar la autorización
	// de tratamiento de datos personales (Ley 1581).
	PermPatientsDataAuthorization = "patients.data_authorization"
	// PermPatientsThirdParty permite registrar y revocar la autorización de
	// acceso de terceros que otorga el titular.
	PermPatientsThirdParty = "patients.third_party"
	// PermPatientsAdministrativeCorrection permite corregir los datos
	// administrativos de un paciente a solicitud del titular (Ley 1581,
	// art. 24.3). Corrige la ficha, nunca el acto clínico.
	PermPatientsAdministrativeCorrection = "patients.administrative_correction"
	// PermPatientsDeceased marca el fallecimiento del titular. Habilita el
	// acceso de familiares y causahabientes a la historia (Ley 1581, art. 24).
	PermPatientsDeceased = "patients.deceased"

	// PermCatalogRead permite ver la parametrización: campos y especialidades.
	PermCatalogRead = "catalog.read"
	// PermCatalogManage permite agregar, reordenar y deshabilitar campos, y
	// activar o desactivar especialidades.
	PermCatalogManage = "catalog.manage"

	// PermClinicalRead permite abrir la historia clínica de un paciente. Es la
	// capacidad que separa a un profesional de una secretaría.
	PermClinicalRead = "clinical.records.read"
	// PermClinicalWrite permite registrar atenciones en la historia clínica.
	PermClinicalWrite = "clinical.records.write"
	// PermClinicalSign permite firmar y cerrar una atención. A partir de la
	// firma el registro es inmutable.
	PermClinicalSign = "clinical.records.sign"
	// PermClinicalCorrect permite agregar una nota aclaratoria a un registro
	// firmado. Corregir es agregar, nunca editar.
	PermClinicalCorrect = "clinical.records.correct"
	// PermClinicalExport permite entregar al titular o a su representante una
	// copia de la historia clínica, con su constancia (Ley 1581, art. 24.1).
	PermClinicalExport = "clinical.records.export"

	// PermDocumentsRead permite ver los documentos emitidos y las plantillas.
	PermDocumentsRead = "documents.read"
	// PermDocumentsManage permite administrar los tipos de documento y publicar
	// versiones de sus plantillas.
	PermDocumentsManage = "documents.manage"
	// PermDocumentsIssue permite emitir documentos a nombre del consultorio.
	PermDocumentsIssue = "documents.issue"
	// PermDocumentsDeliver permite registrar la entrega del aviso de privacidad
	// al titular o a su representante, con su constancia.
	PermDocumentsDeliver = "documents.deliver"

	// PermAppointmentsRead permite ver la agenda.
	PermAppointmentsRead = "appointments.read"
	// PermAppointmentsManage permite crear, mover y cancelar citas.
	PermAppointmentsManage = "appointments.manage"
	// PermAppointmentsAvailability permite habilitar y cerrar la disponibilidad
	// propia del profesional. Sin un bloque abierto no se pueden agendar citas.
	PermAppointmentsAvailability = "appointments.availability"

	// PermReportsRead permite ver los reportes operativos.
	PermReportsRead = "reports.read"

	// PermAuditRead permite consultar el registro de auditoría.
	PermAuditRead = "audit.read"
	// PermAuditPatientAccess permite responder al titular qué usuarios abrieron
	// su historia clínica (art. 24.2).
	PermAuditPatientAccess = "audit.patient_access"

	// PermBackupRun permite generar un respaldo completo: una operación que saca
	// todos los datos de una vez.
	PermBackupRun = "backup.run"
	// PermDataExport permite exportar datos en masa.
	PermDataExport = "data.export"
)

// ProductCapabilities declara las capacidades del producto que todavía no tienen
// código de módulo propio. Declararlas ahora permite que los presets de rol y la
// navegación las referencien sin inventar claves.
func ProductCapabilities() []Definition {
	return []Definition{
		{Key: PermPatientsRead, Module: ModulePatients, Description: "Ver y buscar pacientes"},
		{Key: PermPatientsCreate, Module: ModulePatients, Description: "Registrar pacientes"},
		{Key: PermPatientsUpdate, Module: ModulePatients, Description: "Editar los datos administrativos de un paciente"},
		{Key: PermPatientsImport, Module: ModulePatients, Description: "Importar pacientes desde una planilla"},
		{Key: PermPatientsDataAuthorization, Module: ModulePatients, Description: "Registrar y revocar la autorización de tratamiento de datos"},
		{Key: PermPatientsThirdParty, Module: ModulePatients, Description: "Registrar y revocar la autorización de acceso de terceros"},
		{Key: PermPatientsAdministrativeCorrection, Module: ModulePatients, Description: "Corregir los datos administrativos de un paciente a solicitud del titular"},
		{Key: PermPatientsDeceased, Module: ModulePatients, Description: "Registrar el fallecimiento del titular"},

		{Key: PermCatalogRead, Module: ModuleCatalog, Description: "Ver la parametrización del consultorio"},
		{Key: PermCatalogManage, Module: ModuleCatalog, Description: "Administrar campos y especialidades"},

		{Key: PermClinicalRead, Module: ModuleClinical, Description: "Abrir la historia clínica de un paciente"},
		{Key: PermClinicalWrite, Module: ModuleClinical, Description: "Registrar atenciones en la historia clínica"},
		{Key: PermClinicalSign, Module: ModuleClinical, Description: "Firmar y cerrar una atención"},
		{Key: PermClinicalCorrect, Module: ModuleClinical, Description: "Agregar una nota aclaratoria a un registro firmado"},
		{Key: PermClinicalExport, Module: ModuleClinical, Description: "Entregar una copia de la historia clínica al titular o su representante"},

		{Key: PermDocumentsRead, Module: ModuleDocuments, Description: "Ver los documentos emitidos y las plantillas"},
		{Key: PermDocumentsManage, Module: ModuleDocuments, Description: "Administrar los tipos de documento y publicar plantillas"},
		{Key: PermDocumentsIssue, Module: ModuleDocuments, Description: "Emitir documentos a nombre del consultorio"},
		{Key: PermDocumentsDeliver, Module: ModuleDocuments, Description: "Registrar la entrega del aviso de privacidad al titular"},

		{Key: PermAppointmentsRead, Module: ModuleAppointments, Description: "Ver la agenda"},
		{Key: PermAppointmentsManage, Module: ModuleAppointments, Description: "Crear, mover y cancelar citas"},
		{Key: PermAppointmentsAvailability, Module: ModuleAppointments, Description: "Habilitar y cerrar la agenda del profesional"},

		{Key: PermReportsRead, Module: ModuleReports, Description: "Ver los reportes operativos"},

		{Key: PermAuditRead, Module: ModuleAudit, Description: "Consultar el registro de auditoría"},
		{Key: PermAuditPatientAccess, Module: ModuleAudit, Description: "Consultar quién accedió a la historia de un paciente"},

		{Key: PermBackupRun, Module: ModuleBackup, Description: "Generar un respaldo completo"},
		{Key: PermDataExport, Module: ModuleBackup, Description: "Exportar datos en masa"},
	}
}

// ProductModules declara los módulos cuyas pantallas llegan en una fase
// posterior. La navegación ya los muestra a quien tenga su capacidad.
func ProductModules() []Module {
	return []Module{
		{Key: ModulePatients, Label: "Pacientes", NavPermission: PermPatientsRead},
		{Key: ModuleCatalog, Label: "Parametrización", NavPermission: PermCatalogRead},
		{Key: ModuleClinical, Label: "Historia clínica", NavPermission: PermClinicalRead},
		{Key: ModuleDocuments, Label: "Documentos", NavPermission: PermDocumentsRead},
		{Key: ModuleAppointments, Label: "Agenda", NavPermission: PermAppointmentsRead},
		{Key: ModuleReports, Label: "Reportes", NavPermission: PermReportsRead},
		{Key: ModuleAudit, Label: "Auditoría", NavPermission: PermAuditRead},
		{Key: ModuleBackup, Label: "Respaldo y datos", NavPermission: PermBackupRun},
	}
}
