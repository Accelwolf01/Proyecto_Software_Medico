# Sistema de Consultorios — Documentación técnica

| Campo | Valor |
| --- | --- |
| **Proyecto** | Proyecto_Software_Medico — Sistema de Consultorios |
| **Autor** | Leidy Liliana Jiménez León |
| **Repositorio** | `github.com/Accelwolf01/Proyecto_Software_Medico` |
| **Versión del producto** | 1.0.0 (en construcción) |
| **Rama de referencia** | `develop` |
| **Tecnología principal** | Go 1.26.5 · SQLite · HTML/CSS/JS vanilla |
| **Ámbito** | Consultorios médicos y odontológicos pequeños en Colombia |
| **Última actualización** | 2026-12-07 |

---

## 1. Resumen ejecutivo

Aplicación **local-first** para la gestión de consultorios médicos y odontológicos
pequeños. Un único instalador para Windows permite que el equipo funcione como
**servidor** o como **puesto de trabajo (cliente)**: toda la información vive en
una base de datos local en el servidor y ningún cliente abre el archivo
directamente.

El sistema cubre, entre otros: padrón de pacientes, historia clínica inmutable,
odontograma, alergias y antecedentes, agenda de citas, emisión de documentos y
PDF, consentimientos y avisos de privacidad, auditoría con cadena de hashes,
respaldos verificables, red local con TLS propio y descubrimiento automático.

El principio de diseño central es la **trazabilidad**: nada clínico se borra ni
se sobrescribe; toda corrección es un registro nuevo que referencia al original,
y toda operación (incluidas las lecturas) queda en una bitácora que la propia
base impide modificar.

---

## 2. Autoría y cuentas de desarrollo

Este proyecto fue desarrollado por **Leidy Liliana Jiménez León**.

Durante la etapa de construcción y pruebas se utilizaron **dos cuentas de
GitHub, ambas propiedad de la misma persona**. El uso de dos cuentas no responde
a dos autores distintos: fue una estrategia deliberada para **probar la
comunicación entre cliente y servidor** tal como ocurre en un consultorio real,
donde el servidor y el puesto de trabajo son equipos (y sesiones) diferentes.

| Cuenta de GitHub | Correo en los commits | Commits | Papel en las pruebas |
| --- | --- | --- | --- |
| `Accelwolf01` | `164278069+Accelwolf01@users.noreply.github.com` | 176 | Desarrollo e integración |
| `lilianajimenezleon` | `lilianita8806@gmail.com` | 1 (merge) | Pruebas desde el puesto cliente |

> **Motivo documentado.** Se hicieron commits desde dos cuentas para verificar el
> flujo completo cliente ↔ servidor: emparejamiento del puesto, autenticación,
> permisos por rol, acceso a la misma base desde dos identidades y comportamiento
> de la auditoría frente a acciones de usuarios distintos. Ambas cuentas
> pertenecen a Leidy Liliana Jiménez León.

### 2.1 Nota sobre el historial de commits

Los commits aparecen repartidos entre las dos cuentas porque GitHub identifica
al autor por el correo configurado en `git config user.email`. Es un efecto del
entorno de pruebas descrito arriba y **no implica dos autores ni colaboradores
externos**: la autoría del proyecto corresponde en su totalidad a Leidy Liliana
Jiménez León.

---

## 3. Alcance funcional

| Área | Funcionalidad |
| --- | --- |
| Identidad y acceso | Usuarios, roles, presets, permisos por excepción, sesiones, PIN, bloqueo de sesión, rescate del administrador |
| Pacientes | Padrón, datos administrativos, campos configurables, importación, autorizaciones de datos y de terceros, correcciones administrativas, fallecimiento |
| Historia clínica | Atenciones en borrador, firma, inmutabilidad, correcciones con estructura legal, archivo central a 15 años |
| Odontología | Odontograma FDI, superficies, hallazgos, procedimientos dentales y plantillas por especialidad |
| Datos clínicos | Alergias, antecedentes, adjuntos, plantillas de encuentro |
| Agenda | Disponibilidad del profesional, citas, reprogramación, cancelación, no-show, llegada, vínculo con la atención |
| Documentos | Tipos, plantillas versionadas, emisión inmutable, PDF, consentimientos, aviso de privacidad, copia de historia clínica |
| Auditoría | Bitácora *append-only* con cadena de hashes, verificación, exportación, accesos por paciente |
| Reportes | Resumen y exportación |
| Operación | Respaldos verificables, restauración, copia externa, prueba de restauración, actualizaciones, limpieza |
| Red local | TLS con CA propia, descubrimiento mDNS, emparejamiento de puestos |

---

## 4. Stack tecnológico

| Componente | Elección | Notas |
| --- | --- | --- |
| Lenguaje | **Go 1.26.5** | ADR 0001 |
| Base de datos | **SQLite** embebido | Driver `modernc.org/sqlite` (Go puro, sin CGO) — ADR 0002 |
| Servidor HTTP | `net/http` (stdlib, `ServeMux` con patrones por método) | Sin framework |
| Frontend | HTML + CSS + **JavaScript vanilla**, embebido con `//go:embed` | SPA con Service Worker |
| PDF | `github.com/go-pdf/fpdf` | Generación en Go puro — ADR 0027 |
| Descubrimiento | `github.com/hashicorp/mdns` | mDNS en la red local |
| Criptografía | `golang.org/x/crypto` | Hash de contraseñas, TLS |
| Empaquetado | `build.ps1` + **Inno Setup 6** | Un binario y un instalador |
| Pruebas | `go test` + `cmd/devtool` | `fmt` + `vet` + `test` en un comando |

**Decisiones deliberadas:**

- **CGO desactivado** en la compilación: el servidor no lo necesita y así el
  binario cruza de Windows a Linux sin toolchain. En modo cliente, sin CGO, se
  abre el navegador del sistema en lugar de una ventana WebView nativa.
- **Un solo ejecutable** para servidor, cliente y tareas de mantenimiento.

---

## 5. Arquitectura

### 5.1 Estilo

Arquitectura **Clean/Hexagonal** organizada por dominio. Cada paquete de
`internal/` expone un `Service` que concentra las reglas del dominio y usa la
base de datos a través de `database/sql`. El transporte HTTP vive únicamente en
`internal/server`; el dominio no conoce HTTP.

Reglas transversales:

- **El servidor es el único dueño de la base** (ADR 0003). Los clientes nunca
  abren el archivo.
- **Concurrencia objetivo**: 4 usuarios con escritura baja (ADR 0004).
- **Roles y permisos son datos**, no nombres comparados en el código (ADR 0013,
  0017).
- **Inmutabilidad clínica**: la base rechaza `UPDATE`/`DELETE` sobre registros
  firmados mediante triggers (ADR 0025 y migraciones 0009/0010).
- **Auditoría en la misma transacción** que la operación auditada (ADR 0025).

### 5.2 Flujo de una petición

```
Navegador / PWA
   │  HTTPS (CA propia)
   ▼
internal/server
   │  ServeMux  →  authGuard (sesión + permiso)
   ▼
internal/<dominio> (Service)
   │  validaciones y reglas de negocio
   ▼
SQLite (consultorios.db, WAL)
   │
   └─ audit.Writer → audit_log (hash chain)
```

`authGuard` está presente en **todas** las rutas de API, salvo las de
arranque/emparejamiento (`/api/setup*`, `/api/login`, `/healthz`).

### 5.3 Modos de ejecución

Un mismo binario, `consultorios.exe`, decide qué hacer según el subcomando o la
presencia de un emparejamiento guardado:

| Modo | Cómo se activa | Qué hace |
| --- | --- | --- |
| Servidor | sin subcomando | Abre la base, migra, levanta HTTP/HTTPS, anuncia mDNS |
| Cliente | `client -data <dir>` o puesto ya emparejado | Abre el sistema del servidor en el navegador/WebView |
| Servicio Windows | lo lanza el SCM | Atiende el protocolo de servicios y corre como SYSTEM |
| Rescate | `rescate-admin` | Fija contraseña nueva con el servidor detenido |
| Restauración | `restore` | Restaura un respaldo |
| Promoción | `promote` | Convierte un puesto en servidor |
| Limpieza | `cleanup` | Purga sesiones expiradas y temporales |
| Demo | `demo` | Carga datos de demostración |

---

## 6. Estructura del repositorio

```
Proyecto_Software_Medico/
├── cmd/
│   ├── app/                 # Binario principal: servidor, cliente, rescate, restore…
│   └── devtool/             # gofmt + go vet + go test en un solo comando
├── internal/                # Dominio y adaptadores (ver §7)
├── web/                     # SPA embebida (index.html, app.js, style.css, sw.js)
├── migrations/              # 30 migraciones SQL versionadas
├── docs/
│   ├── adr/                 # 33 ADR + índice
│   └── procedimiento-respaldo-restauracion.md
├── installer/               # Inno Setup, scripts de servicio y firewall
├── odd/                     # Hoja de ruta y tareas del proyecto
├── build.ps1                # Compilación Windows + Linux con SHA-256
├── actualizar_instalado.ps1 # Actualización de una instalación existente
├── go.mod / go.sum
├── AGENTS.md                # Guía para agentes/desarrolladores
├── README.md
└── LICENSE
```

Artefactos generados (fuera de control de versiones): `dist/`, `.tmp/`,
`consultorios.exe` local.

---

## 7. Paquetes internos

| Paquete | Responsabilidad | Archivos clave |
| --- | --- | --- |
| `appointments` | Agenda: disponibilidad, citas, eventos, motivos | `service.go` |
| `audit` | Bitácora *append-only*, cadena de hashes, verificación | `audit.go`, `reader.go` |
| `auth` | Usuarios, credenciales, contraseñas, PIN, sesiones, rescate | `user.go`, `credential.go`, `password.go`, `pin.go`, `session.go`, `recovery.go` |
| `backup` | Respaldo ZIP con manifiesto y SHA-256, restauración, copia externa | `backup.go` |
| `catalog` | Especialidades, personal, catálogos | `service.go`, `staff.go` |
| `cleanup` | Purga de sesiones y temporales | `cleanup.go` |
| `client` | Modo puesto: emparejamiento, WebView o navegador | `client.go` |
| `clinical` | Historia clínica, plantillas, adjuntos, integridad | `service.go`, `templates.go`, `attachments.go` |
| `discovery` | Anuncio y búsqueda mDNS | `discovery.go` |
| `documents` | Tipos, plantillas versionadas, emisión, PDF, entregas | `service.go`, `issue.go`, `pdf.go`, `deliveries.go` |
| `fields` | Campos configurables del consultorio | `service.go` |
| `historycopy` | Copia verificable de la historia clínica (PDF) | `service.go`, `pdf.go` |
| `migrate` | Motor de migraciones transaccionales | `migrate.go` |
| `patients` | Padrón, alergias, antecedentes, odontograma, importación, correcciones | `service.go`, `allergies.go`, `history.go`, `tooth.go`, `import.go`, `corrections.go`, `authorizations.go` |
| `permissions` | Catálogo de permisos, roles, presets, resolución efectiva | `catalog.go`, `capabilities.go`, `presets.go`, `roles.go`, `service.go` |
| `provision` | Aprovisionamiento inicial, credenciales, demo, plantillas | `service.go`, `credentials.go`, `demo.go`, `templates.go` |
| `server` | HTTP, rutas, `authGuard`, handlers por dominio | `server.go`, `api.go` y un archivo por dominio |
| `store` | Apertura y configuración de SQLite (WAL) | `store.go` |
| `tls` | CA propia y certificado del servidor con SAN dinámico | `tls.go` |
| `version` | Versión inyectada en compilación | `version.go` |
| `versioncheck` | Consulta de nuevas versiones publicadas | `versioncheck.go` |

---

## 8. Modelo de dominio

| Entidad | Descripción |
| --- | --- |
| **Usuario** | Persona con credenciales. Una cuenta por persona (ADR 0014). Tiene rol, puede tener PIN y excepciones de permisos. |
| **Rol** | Conjunto de permisos. Es un dato editable, con presets por tipo de consultorio. |
| **Paciente** | Ficha administrativa mutable. Los datos clínicos no viven aquí. |
| **Atención (`encounter`)** | Registro clínico. Nace en borrador y, al firmarse, pasa a ser inmutable. |
| **Corrección (`correction`)** | Nota aclaratoria que enmienda una atención. Exige qué decía, qué debía decir y por qué (Res. 1995/99, art. 18). |
| **Alergia / Antecedente** | Hallazgos aditivos con resolución (no se borran). |
| **Odontograma** | Diente, superficies, hallazgos por superficie y sus resoluciones (nomenclatura FDI). |
| **Cita** | Evento de agenda con estados y bitácora de eventos. |
| **Documento** | Tipo + plantilla versionada + documento emitido congelado + PDF. |
| **Entrega** | Constancia de entrega de aviso de privacidad o de copia de historia. |
| **Respaldo** | ZIP con base, adjuntos, documentos y manifiesto verificable. |

---

## 9. Modelo de datos

La base se versiona con migraciones SQL en `migrations/`. Todas las marcas de
tiempo las sella el servidor en **UTC**; el esquema no usa `DEFAULT` de fecha.
Las entidades con historia se **deshabilitan** (`disabled_at`), no se eliminan.

| Migración | Tablas / cambios |
| --- | --- |
| 0001 | `roles`, `users`, `audit_log` (+ triggers de inmutabilidad) |
| 0002 | `role_permissions`, `user_permission_overrides` |
| 0003 | `sessions` |
| 0004 | PIN y bloqueo de sesión |
| 0005 | `field_defs`, `specialties` |
| 0006 | `patients` |
| 0007 | `data_authorizations`, `data_authorization_revocations`, `third_party_authorizations`, `third_party_authorization_revocations` |
| 0008 | `clinical_records` |
| 0009 | Triggers de inmutabilidad clínica |
| 0010 | Rechazo de reemplazo de registros |
| 0011 | `patient_allergies`, `patient_allergy_resolutions` |
| 0012 | `patient_history`, `patient_history_resolutions` |
| 0013 | `record_attachments` |
| 0014 | `encounter_templates`, `encounter_template_fields` |
| 0015 | `patient_administrative_corrections`, `patient_administrative_correction_changes` |
| 0016 | `appointments`, `appointment_events`, `appointment_reasons` |
| 0017 | `document_types`, `document_templates`, `document_template_versions` |
| 0018 | `issued_documents` |
| 0019 | `issued_document_attachments` |
| 0020 | `availability_blocks` |
| 0021 | `privacy_notice_deliveries` |
| 0022 | `history_deliveries` |
| 0023 | Acceso a pacientes fallecidos |
| 0024 | `tooth_surface`, `patient_tooth`, `tooth_surface_finding`, `patient_tooth_resolution`, `tooth_surface_finding_resolution` |
| 0025 | `dental_procedure`, `dental_procedure_template`, `dental_procedure_template_item` |
| 0026 | `system_config` |
| 0027 | Archivo central de historia (`archived_at`, `archived_by`, `archive_reason` + triggers) |
| 0028 | `user_specialties` |
| 0029 | Plantilla clínica general |
| 0030 | Tipos de documento clínico |

### 9.1 Reglas que impone el esquema

- `audit_log`: triggers `BEFORE UPDATE/DELETE` → `RAISE(ABORT)`. Solo inserciones.
- `clinical_records`: una vez firmado no se modifica; corregir es insertar otra
  fila con `corrects_record_id`.
- Solo se archiva lo firmado, y **no se desarchiva**: si el paciente vuelve se
  crea una atención nueva (migración 0027).
- `patients.document_number` es único cuando no está vacío.
- `clinical_records` exige `signed_at`/`signed_by` juntos y coherencia del hash
  de encadenamiento.

---

## 10. API HTTP

Base: `https://<servidor>:<puerto>/api`. Todas las rutas pasan por `authGuard`
salvo las marcadas como públicas. El permiso indicado es el que exige la ruta.

### 10.1 Arranque, sesión y estado

| Método | Ruta | Permiso | Uso |
| --- | --- | --- | --- |
| GET | `/healthz` | público | Estado y versión |
| GET | `/api/setup/status` | público | ¿Primera configuración? |
| GET | `/api/setup/ca` | público | Certificado de la CA del servidor |
| POST | `/api/setup` | público (solo 1.ª vez) | Asistente de configuración |
| POST | `/api/setup/pairing` | público | Emparejar un puesto |
| POST | `/api/setup/client/trust` | público | Confiar en la CA del servidor |
| GET | `/api/discovery/servers` | público | Servidores visibles por mDNS |
| POST | `/api/login` | público | Iniciar sesión |
| POST | `/api/logout` | sesión | Cerrar sesión |
| GET | `/api/me` | sesión | Usuario actual |
| PUT | `/api/me/password` | sesión | Cambiar contraseña propia |
| PUT | `/api/me/pin` | sesión | Definir PIN |
| GET | `/api/permissions` | sesión | Catálogo de permisos |
| GET | `/api/system/update` | sesión | Estado de actualización |
| POST | `/api/session/lock` | sesión | Bloquear pantalla |
| POST | `/api/session/unlock` | sesión | Desbloquear con PIN |
| GET | `/api/session/users` | sesión | Usuarios con PIN |
| POST | `/api/session/switch` | sesión | Cambiar de usuario |

### 10.2 Usuarios, roles y permisos

| Método | Ruta | Permiso |
| --- | --- | --- |
| GET | `/api/roles` | `roles.read` |
| GET | `/api/role-presets` | `roles.read` |
| POST | `/api/roles` | `roles.manage` |
| GET | `/api/roles/{id}` | `roles.read` |
| PUT | `/api/roles/{id}` | `roles.manage` |
| GET | `/api/users` | `users.read` |
| POST | `/api/users` | `users.create` |
| PATCH | `/api/users/{id}` | `users.update` |
| PUT | `/api/users/{id}/password` | `users.update` |
| GET | `/api/users/{id}/specialties` | `users.read` |
| PUT | `/api/users/{id}/specialties` | `users.update` |
| POST | `/api/users/{id}/disable` | `users.disable` |
| POST | `/api/users/{id}/enable` | `users.disable` |
| GET | `/api/users/{id}/effective` | `permissions.manage` |
| GET | `/api/users/{id}/overrides` | `permissions.manage` |
| PUT | `/api/users/{id}/overrides` | `permissions.manage` |
| DELETE | `/api/users/{id}/overrides/{permission}` | `permissions.manage` |

### 10.3 Pacientes

| Método | Ruta | Permiso |
| --- | --- | --- |
| GET | `/api/patients` | `patients.read` |
| POST | `/api/patients` | `patients.create` |
| POST | `/api/patients/import/preview` | `patients.import` |
| POST | `/api/patients/import/confirm` | `patients.import` |
| GET | `/api/patients/{id}` | `patients.read` |
| PUT | `/api/patients/{id}` | `patients.update` |
| POST | `/api/patients/{id}/disable` | `patients.update` |
| POST | `/api/patients/{id}/enable` | `patients.update` |
| POST | `/api/patients/{id}/deceased` | `patients.deceased` |
| GET | `/api/patients/{id}/authorizations` | `patients.read` |
| POST | `/api/patients/{id}/data-authorizations` | `patients.data_authorization` |
| POST | `/api/patients/{id}/data-authorizations/{authID}/revoke` | `patients.data_authorization` |
| POST | `/api/patients/{id}/third-party-authorizations` | `patients.third_party` |
| POST | `/api/patients/{id}/third-party-authorizations/{authID}/revoke` | `patients.third_party` |
| GET | `/api/patients/{id}/administrative-corrections` | `patients.read` |
| POST | `/api/patients/{id}/administrative-corrections` | `patients.administrative_correction` |

### 10.4 Historia clínica

| Método | Ruta | Permiso |
| --- | --- | --- |
| POST | `/api/patients/{id}/clinical/records` | `clinical.records.write` |
| GET | `/api/patients/{id}/clinical/records` | `clinical.records.read` |
| GET | `/api/clinical/records/{id}` | `clinical.records.read` |
| PUT | `/api/clinical/records/{id}` | `clinical.records.write` |
| POST | `/api/clinical/records/{id}/sign` | `clinical.records.sign` |
| POST | `/api/clinical/records/{id}/corrections` | `clinical.records.correct` |
| GET | `/api/patients/{id}/clinical/active` | `clinical.records.read` |
| GET | `/api/patients/{id}/clinical/archived` | `clinical.records.read` |
| POST | `/api/patients/{id}/clinical/archive` | `clinical.records.write` |
| POST | `/api/patients/{id}/clinical/restore-archive` | `clinical.records.write` |
| GET | `/api/clinical/records/{id}/attachments` | `clinical.records.read` |
| POST | `/api/clinical/records/{id}/attachments` | `clinical.records.write` |
| GET | `/api/clinical/attachments/{id}` | `clinical.records.read` |
| GET | `/api/patients/{id}/allergies` | `clinical.records.read` |
| POST | `/api/patients/{id}/allergies` | `clinical.records.write` |
| POST | `/api/patients/{id}/allergies/{allergyID}/resolve` | `clinical.records.write` |
| GET | `/api/patients/{id}/history` | `clinical.records.read` |
| POST | `/api/patients/{id}/history` | `clinical.records.write` |
| POST | `/api/patients/{id}/history/{historyID}/resolve` | `clinical.records.write` |
| GET | `/api/patients/{id}/teeth` | `clinical.records.read` |
| POST | `/api/patients/{id}/teeth` | `clinical.records.write` |
| POST | `/api/patients/{id}/teeth/{toothID}/resolve` | `clinical.records.write` |
| GET | `/api/patients/{id}/teeth/{toothID}/findings` | `clinical.records.read` |
| POST | `/api/patients/{id}/teeth/{toothID}/findings` | `clinical.records.write` |
| POST | `/api/patients/{id}/teeth/findings/{findingID}/resolve` | `clinical.records.write` |
| POST | `/api/patients/{id}/history-deliveries` | `clinical.records.export` |
| GET | `/api/patients/{id}/history-deliveries` | `clinical.records.read` |
| GET | `/api/history-deliveries/{id}/file` | `clinical.records.export` |

### 10.5 Agenda

| Método | Ruta | Permiso |
| --- | --- | --- |
| GET | `/api/appointments` | `appointments.read` |
| GET | `/api/appointments/reasons` | `appointments.read` |
| GET | `/api/appointments/professionals` | `appointments.read` |
| GET | `/api/appointments/availability` | `appointments.read` |
| POST | `/api/appointments/availability` | `appointments.availability` |
| POST | `/api/appointments/availability/{id}/cancel` | `appointments.availability` |
| GET | `/api/appointments/{id}` | `appointments.read` |
| POST | `/api/appointments` | `appointments.manage` |
| POST | `/api/appointments/{id}/reschedule` | `appointments.manage` |
| POST | `/api/appointments/{id}/cancel` | `appointments.manage` |
| POST | `/api/appointments/{id}/no-show` | `appointments.manage` |
| POST | `/api/appointments/{id}/arrive` | `appointments.manage` |
| POST | `/api/appointments/{id}/link-encounter` | `appointments.manage` |

### 10.6 Documentos

| Método | Ruta | Permiso |
| --- | --- | --- |
| GET | `/api/document-types` | `documents.read` |
| POST | `/api/document-types` | `documents.manage` |
| POST | `/api/document-types/{code}/enable` | `documents.manage` |
| POST | `/api/document-types/{code}/disable` | `documents.manage` |
| GET | `/api/document-templates` | `documents.read` |
| GET | `/api/document-templates/{code}` | `documents.read` |
| POST | `/api/document-templates/{code}/versions` | `documents.manage` |
| POST | `/api/documents` | `documents.issue` |
| GET | `/api/documents` | `documents.read` |
| GET | `/api/documents/{id}` | `documents.read` |
| GET | `/api/documents/{id}/pdf` | `documents.read` |
| POST | `/api/patients/{id}/privacy-notice-deliveries` | `documents.deliver` |
| GET | `/api/patients/{id}/privacy-notice-deliveries` | `documents.read` |

### 10.7 Catálogos

| Método | Ruta | Permiso |
| --- | --- | --- |
| GET | `/api/catalog/fields` | `catalog.read` |
| POST | `/api/catalog/fields` | `catalog.manage` |
| POST | `/api/catalog/fields/reorder` | `catalog.manage` |
| PUT | `/api/catalog/fields/{id}` | `catalog.manage` |
| POST | `/api/catalog/fields/{id}/disable` | `catalog.manage` |
| POST | `/api/catalog/fields/{id}/enable` | `catalog.manage` |
| GET | `/api/catalog/specialties` | `clinical.records.read` |
| POST | `/api/catalog/specialties` | `catalog.manage` |
| POST | `/api/catalog/specialties/{code}/enable` | `catalog.manage` |
| POST | `/api/catalog/specialties/{code}/disable` | `catalog.manage` |
| GET | `/api/catalog/encounter-templates` | `catalog.read` |
| GET | `/api/catalog/specialties/{code}/encounter-template` | `clinical.records.read` |
| PUT | `/api/catalog/specialties/{code}/encounter-template` | `catalog.manage` |
| GET | `/api/catalog/dental-procedures` | `clinical.records.read` |
| GET | `/api/catalog/specialties/{code}/dental-procedure-template` | `clinical.records.read` |

### 10.8 Auditoría

| Método | Ruta | Permiso |
| --- | --- | --- |
| GET | `/api/audit` | `audit.read` |
| GET | `/api/audit/verify` | `audit.read` |
| GET | `/api/audit/export` | `data.export` |
| GET | `/api/clinical/records/{patient}/access` | `audit.patient_access` |

### 10.9 Reportes y respaldos

| Método | Ruta | Permiso |
| --- | --- | --- |
| GET | `/api/reports/summary` | `reports.read` |
| GET | `/api/reports/export` | `reports.read` |
| POST | `/api/backup` | `backup.run` |
| GET | `/api/backups` | `backup.run` |
| POST | `/api/restore` | `backup.run` |
| GET | `/api/backups/{id}/verify` | `backup.run` |
| GET | `/api/backup/external-config` | `backup.run` |
| PUT | `/api/backup/external-config` | `data.export` |
| GET | `/api/backup/external-status` | `backup.run` |
| GET | `/api/backup/storage-estimate` | `backup.run` |
| GET | `/api/backup/restore-test` | `backup.run` |
| POST | `/api/backup/restore-test` | `data.export` |

---

## 11. Seguridad

### 11.1 Autenticación y sesiones

- Contraseñas con hash (`golang.org/x/crypto`), nunca en claro.
- Sesiones de **12 horas** (`sessionTTL`), suficientes para una jornada.
- **PIN** para desbloquear/cambiar de usuario sin reescribir la contraseña.
- Bloqueo de pantalla y cambio de usuario dentro de la misma sesión.
- Rescate del administrador por **presencia física** (ADR 0024): con el servidor
  detenido, `consultorios.exe rescate-admin` fija una contraseña nueva, cierra
  las sesiones de esa cuenta, borra el PIN y deja constancia en la bitácora.

### 11.2 Permisos

Modelo de **rol + excepciones por usuario** (ADR 0013):

1. Cada módulo declara sus *capabilities* al arrancar
   (`permissions.ProductModules()`, `Modules()`, `auth.Modules()`).
2. Los roles componen permisos (`role_permissions`).
3. Las excepciones por usuario (`user_permission_overrides`) permiten o deniegan
   puntualmente; **la denegación explícita gana**.
4. El superadministrador tiene todos los permisos, incluidos los futuros.

Catálogo de permisos: `permissions.manage`, `roles.read/manage`,
`users.read/create/update/disable`, `patients.read/create/update/import/
data_authorization/third_party/administrative_correction/deceased`,
`catalog.read/manage`, `clinical.records.read/write/sign/correct/export`,
`documents.read/manage/issue/deliver`, `appointments.read/manage/availability`,
`reports.read`, `audit.read/patient_access`, `backup.run`, `data.export`.

### 11.3 Inmutabilidad y auditoría

- `audit_log` es *append-only* por triggers; incluye lecturas.
- Cada entrada encadena `prev_hash` + `entry_hash`: alterar una fila rompe la
  cadena y se detecta con `GET /api/audit/verify`.
- Los registros clínicos firmados se encadenan igual (`chain_seq`, `prev_hash`,
  `entry_hash`) y se verifican al arrancar y bajo demanda.
- Al arrancar, el servidor **no aborta** si detecta una alteración: registra una
  advertencia y deja el consultorio operable, con la evidencia disponible.
- La bitácora se escribe en la misma transacción que la operación (ADR 0025).

### 11.4 TLS y red local

- El servidor genera una **CA propia** (10 años) y un certificado de servidor
  (2 años) con SAN dinámico: IPs de la LAN, hostname y localhost (ADR 0015/0016).
- Si TLS falla, cae a HTTP y lo advierte en el log.
- El puesto cliente confía en la CA durante el emparejamiento; si el certificado
  deja de ser confiable, hay que volver a emparejar.

### 11.5 Datos en reposo

- La **base viva no está cifrada** en la v1 (ADR 0021). La protección real es el
  cifrado de disco del sistema operativo (BitLocker/LUKS), a cargo del dueño.
- Los **respaldos tampoco están cifrados** (ADR 0033). Contienen base, adjuntos y
  documentos en claro con SHA-256 para detectar corrupción. Su seguridad depende
  de la custodia física; copiarlos a una carpeta sincronizada en la nube los deja
  legibles en la nube.
- El cifrado queda **diferido, no descartado**: el acceso a datos está preparado.

---

## 12. Cliente, descubrimiento y emparejamiento

- **Descubrimiento**: el servidor anuncia `_consultorios._tcp` por mDNS cuando ya
  tiene `machine_key` (configuración completada). El cliente consulta
  `/api/discovery/servers`.
- **Emparejamiento**: el puesto obtiene la CA del servidor, la guarda y registra
  su confianza; el archivo de emparejamiento vive en el perfil del usuario:
  `%LOCALAPPDATA%\Consultorios` (override con la variable de entorno del cliente
  o `-data`).
- **Cliente**: si existe emparejamiento, el binario abre el sistema del servidor.
  Con CGO usa WebView nativo; sin CGO abre el navegador del sistema.
- Un puesto emparejado puede seguir ejecutando `restore`, `promote` y
  `rescate-admin`.

---

## 13. Interfaz web y modo offline

- SPA en JavaScript vanilla, sin framework, servida desde el propio binario
  (`//go:embed web.FS`).
- Tema claro/oscuro/automático; el tema se aplica antes de pintar para evitar
  destellos.
- **Service Worker** (`sw.js`): caché del *app shell* (cache-first) y API
  (network-first).
- **Cola offline** en IndexedDB para mutaciones, con *backoff* exponencial de
  1 s a 30 s y máximo 10 reintentos.
- Rutas: el servidor sirve `GET /` con los archivos estáticos y `/api/*` para la
  API.

---

## 14. Configuración y CLI

### 14.1 Subcomandos

| Comando | Uso |
| --- | --- |
| *(ninguno)* | Arranca el servidor (o el cliente si el puesto está emparejado) |
| `client -data <dir>` | Fuerza el modo puesto de trabajo |
| `restore` | Restaura un respaldo |
| `promote` | Restaura un respaldo y arranca como servidor |
| `rescate-admin -data <dir> [-usuario <nombre>]` | Rescate del administrador |
| `cleanup` | Limpieza de mantenimiento |
| `demo` | Carga datos de demostración |

### 14.2 Flags del servidor

| Flag | Defecto | Uso |
| --- | --- | --- |
| `-data` | `<ejecutable>/data` o `CONSULTORIOS_DATA` | Directorio de datos |
| `-addr` | `127.0.0.1:8080` | Dirección de escucha (solo local por defecto) |
| `-update-url` | último release del repositorio | Fuente de versiones; `""` desactiva el aviso |

### 14.3 Variables de entorno

| Variable | Uso |
| --- | --- |
| `CONSULTORIOS_DATA` | Directorio de datos por defecto del servidor |
| `LOCALAPPDATA` | Base para la configuración del puesto cliente |
| `GO` | Binario de Go que usa `devtool` (opcional) |

### 14.4 Rutas de datos

| Qué | Dónde |
| --- | --- |
| Base de datos | `<data>/consultorios.db` (WAL) |
| Adjuntos | `<data>/attachments` |
| Documentos emitidos | `<data>/documents` |
| Respaldos | `<data>/backups` |
| Certificados | `<data>` (CA + servidor) |
| Instalación con servicio | `%ProgramData%\Consultorios\data` |
| Configuración del puesto | `%LOCALAPPDATA%\Consultorios` |
| Log del servicio | `%ProgramData%\Consultorios\data\servicio.log` |

---

## 15. Compilación

```powershell
.\build.ps1                 # versión "dev" → dist\
.\build.ps1 -Version 1.0.0  # versión visible en /healthz y en el log
```

Genera:

- `dist/consultorios_windows_amd64.exe`
- `dist/consultorios_linux_amd64`
- `*.sha256` junto a cada binario

Características: `CGO_ENABLED=0`, `-trimpath` y versión inyectada con `-ldflags
-X .../internal/version.Version=<versión>`.

Desarrollo:

```powershell
go build ./...
go run ./cmd/app -addr=:8080 -data .tmp/dev
```

---

## 16. Instalación y despliegue (Windows)

El instalador (`installer/consultorios.iss`, **Inno Setup 6.2+**) hace:

1. Copia el binario, README, LICENSE y los scripts auxiliares.
2. Crea `%ProgramData%\Consultorios\{data,data\attachments,data\documents,backups}`.
3. Da acceso al grupo *Usuarios* sobre la carpeta de datos (el control real está
   en la aplicación).
4. Elige un **puerto libre** con `choose_port.ps1`.
5. Opcionalmente registra el **servicio de Windows** con arranque automático
   (`service_install.bat`).
6. Opcionalmente abre la regla de **firewall** (`firewall_add.ps1`).
7. Arranca el servidor y abre el asistente en el navegador.

Notas:

- El servicio corre como **SYSTEM**; los datos son de la máquina, no del usuario
  que instaló.
- Si hay una instalación previa con datos en `%LOCALAPPDATA%\Consultorios\data`,
  el instalador ofrece conservarlos o empezar de cero.
- La desinstalación detiene el servicio, quita la regla de firewall y cierra
  procesos abiertos.

---

## 17. Actualizaciones y migraciones

Secuencia al arrancar (`migrarConRespaldo`):

1. Detectar qué migraciones faltan.
2. Si hay alguna, crear un **respaldo completo** en `backups/` y verificarlo
   contra su manifiesto.
3. Aplicar las migraciones **en una sola transacción**.

Si el respaldo no se crea o no verifica, **el servidor no arranca**. Si una
migración falla, se deshace completa y el mensaje deja la ruta del respaldo y el
comando `restore`.

`versioncheck` consulta la fuente de versiones cada 12 horas (GET sin datos del
consultorio) y muestra un aviso; si falla, no molesta. Se desactiva con
`-update-url ""`.

---

## 18. Respaldos y restauración

- Respaldo = **ZIP** con base (snapshot consistente vía `VACUUM INTO`), adjuntos,
  documentos emitidos y **manifiesto SHA-256**.
- Copiar `.db` + `-wal` a mano **no** sirve: el snapshot se hace con
  `VACUUM INTO` y se limpian `-wal`/`-shm`.
- Verificación: `GET /api/backups/{id}/verify` y manifiesto.
- Restauración: `POST /api/restore` o subcomando `restore` con el servidor
  detenido.
- **Copia externa** opcional a una ruta configurable, con advertencia si el
  destino parece una carpeta sincronizada en la nube.
- Prueba de restauración registrada (`/api/backup/restore-test`).
- Procedimiento operativo detallado: `docs/procedimiento-respaldo-restauracion.md`.

---

## 19. Pruebas

```powershell
go run ./cmd/devtool        # gofmt + go vet + go test
go run ./cmd/devtool -v     # verbose
go run ./cmd/devtool -fix   # corrige formato
go test ./...               # solo pruebas
```

Cobertura destacada:

| Paquete | Qué prueba |
| --- | --- |
| `internal/backup` | Creación, verificación, corrupción y restauración |
| `internal/clinical` | Inmutabilidad, correcciones, hashes |
| `internal/patients` | Padrón, odontograma FDI, alergias, antecedentes |
| `internal/server` | `authGuard`, permisos, navegación, integración por dominio |
| `internal/migrate` | Aplicación transaccional de migraciones |
| `internal/auth` | Credenciales, sesiones, PIN, rescate |
| `internal/permissions` | Resolución efectiva de permisos |

Buenas prácticas en pruebas: usar `t.TempDir()` separados para evitar bloqueos de
archivo en Windows y rutas normalizadas con `filepath.ToSlash` en ZIP/manifiestos.

---

## 20. Convenciones de desarrollo

| Tema | Convención | ADR |
| --- | --- | --- |
| Lenguaje | Go | 0001 |
| Almacenamiento | SQLite embebido | 0002 |
| Interfaz | Español | 0007 |
| Documentación | Español neutro | 0008 |
| Identificadores | Inglés | 0009 |
| Comentarios | Español | 0010 |
| Licencia | Gancho presente, desactivado | 0011 |
| Identidad | Una cuenta por persona | 0014 |
| Simplicidad | Modo simple por defecto | 0018 |

Reglas de oro:

1. No se borra ni se sobrescribe historia clínica: se agrega.
2. Toda ruta de API pasa por `authGuard` con su permiso.
3. Toda operación relevante (incluidas lecturas) se audita en la misma
   transacción.
4. Deshabilitar, no eliminar (`disabled_at`).
5. Las marcas de tiempo las sella el servidor en UTC.

---

## 21. Registro de decisiones (ADR)

| ADR | Decisión |
| --- | --- |
| 0001 | Lenguaje: Go |
| 0002 | Almacenamiento: SQLite embebido |
| 0003 | El servidor es el único dueño de la base |
| 0004 | Concurrencia objetivo: 4 usuarios, escritura baja |
| 0005 | Plataformas: Windows primero, Linux después |
| 0006 | Unidad de despliegue: un único ejecutable |
| 0007 | Idioma de la interfaz: español |
| 0008 | Idioma de la documentación: español neutro |
| 0009 | Idioma de los identificadores de código: inglés |
| 0010 | Idioma de los comentarios de código: español |
| 0011 | Licenciamiento: gancho presente, desactivado |
| 0012 | La licencia nunca bloquea los datos clínicos |
| 0013 | Modelo de permisos: roles más excepciones por usuario |
| 0014 | Identidad: una cuenta por persona |
| 0015 | La clave del servidor autoriza una máquina, no una persona |
| 0016 | La llave del consultorio cifra los respaldos |
| 0017 | Los roles nuevos los crea el administrador |
| 0018 | Modo simple por defecto, lo avanzado a un clic |
| 0019 | Presets por tipo de consultorio |
| 0020 | Credenciales de persona y claves de máquina |
| 0021 | La base viva no se cifra en la v1 |
| 0022 | La corrección administrativa no toca el acto clínico |
| 0023 | La agenda conserva la cita y su historia como eventos |
| 0024 | El rescate del administrador es por presencia física |
| 0025 | La bitácora se escribe en transacción para no bifurcar la cadena |
| 0026 | Los documentos se emiten contra una versión de plantilla inmutable |
| 0027 | El documento emitido se congela y el PDF se genera con una biblioteca Go pura |
| 0028 | El consentimiento emitido se adjunta a la atención |
| 0029 | El aviso de documentos emitidos se calcula al leer la aclaración |
| 0030 | La agenda se habilita por ventanas concretas antes de agendar |
| 0031 | El aviso de privacidad se entrega con constancia de la versión |
| 0032 | La copia de la historia clínica se entrega como archivo verificable |
| 0033 | Los respaldos no se cifran en la v1 |

Texto completo en `docs/adr/`.

---

## 22. Limitaciones conocidas

1. **Sin cifrado en reposo** de la base viva ni de los respaldos (ADR 0021,
   0033): depende del cifrado de disco y de la custodia física.
2. **Modo cliente sin CGO** abre el navegador en lugar de una ventana nativa.
3. **Concurrencia** pensada para 4 usuarios con escritura baja; no es un sistema
   multiusuario masivo.
4. **Un solo servidor por instalación**; la base no se comparte ni se replica.
5. **Proyecto en construcción**: la hoja de ruta (`odd/tasks/`) puede incluir
   fases aún no cerradas.
6. Las **ramas y entregas** dependen de la disciplina del repositorio; ver §2
   sobre la atribución de commits en dos cuentas.

---

## 23. Glosario

| Término | Significado |
| --- | --- |
| **Atención / encounter** | Registro clínico de una consulta. |
| **Corrección** | Nota aclaratoria que enmienda una atención sin borrarla. |
| **FDI** | Nomenclatura internacional de numeración dental. |
| **authGuard** | Middleware que exige sesión y permiso en cada ruta. |
| **Capability** | Permiso declarado por un módulo. |
| **Override** | Excepción de permiso por usuario. |
| **CA** | Autoridad certificadora propia del servidor para TLS local. |
| **mDNS** | Descubrimiento de servicios en la red local. |
| **Snapshot** | Copia consistente de la base hecha con `VACUUM INTO`. |
| **Hash chain** | Encadenamiento de hashes que hace verificable la inmutabilidad. |
| **Puesto** | Equipo cliente emparejado con el servidor. |

---

## 24. Anexo: comandos rápidos

```powershell
# Desarrollo
go build ./...
go run ./cmd/app -addr=:8080 -data .tmp/dev
go run ./cmd/devtool -fix

# Producción
.\build.ps1 -Version 1.0.0
iscc installer\consultorios.iss

# Cliente
.\consultorios.exe client -data .tmp/client

# Rescate del administrador (servidor detenido)
.\consultorios.exe rescate-admin -data "C:\ProgramData\Consultorios\data"

# Restauración (servidor detenido)
.\consultorios.exe restore -data "C:\ProgramData\Consultorios\data"
```

---

*Documento generado a partir del código y la documentación del repositorio. Si
un detalle cambia en el código, este archivo debe actualizarse en el mismo
commit.*
