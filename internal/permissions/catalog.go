package permissions

// Claves de los módulos del sistema. Una clave agrupa capacidades y produce una
// pestaña de navegación. Se declaran aquí para que el registro, los presets y la
// interfaz de administración compartan la misma fuente.
const (
	ModuleUsers        = "users"
	ModuleRoles        = "roles"
	ModulePatients     = "patients"
	ModuleClinical     = "clinical"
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

	// PermClinicalRead permite abrir la historia clínica de un paciente. Es la
	// capacidad que separa a un profesional de una secretaría.
	PermClinicalRead = "clinical.records.read"
	// PermClinicalWrite permite registrar atenciones en la historia clínica.
	PermClinicalWrite = "clinical.records.write"

	// PermAppointmentsRead permite ver la agenda.
	PermAppointmentsRead = "appointments.read"
	// PermAppointmentsManage permite crear, mover y cancelar citas.
	PermAppointmentsManage = "appointments.manage"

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

		{Key: PermClinicalRead, Module: ModuleClinical, Description: "Abrir la historia clínica de un paciente"},
		{Key: PermClinicalWrite, Module: ModuleClinical, Description: "Registrar atenciones en la historia clínica"},

		{Key: PermAppointmentsRead, Module: ModuleAppointments, Description: "Ver la agenda"},
		{Key: PermAppointmentsManage, Module: ModuleAppointments, Description: "Crear, mover y cancelar citas"},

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
		{Key: ModuleClinical, Label: "Historia clínica", NavPermission: PermClinicalRead},
		{Key: ModuleAppointments, Label: "Agenda", NavPermission: PermAppointmentsRead},
		{Key: ModuleReports, Label: "Reportes", NavPermission: PermReportsRead},
		{Key: ModuleAudit, Label: "Auditoría", NavPermission: PermAuditRead},
		{Key: ModuleBackup, Label: "Respaldo y datos", NavPermission: PermBackupRun},
	}
}
