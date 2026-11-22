# Sistema Consultorios v1 — Hoja de ruta de tareas (ODD)

**Estado:** aprobada y en ejecución — fases 0 a 8 completas; la fase 10 completa (tablero, desgloses de agenda, pacientes para llamar y exportación en CSV y PDF); en la fase 9 están verificados el arranque como servicio, la compilación para Linux, la actualización con respaldo previo y aviso de versión, la ayuda integrada y el aviso de UPS; el instalador está escrito y compila, y **su prueba en un Windows limpio, junto con la validación con usuarios reales, está a cargo del usuario**; quedan el canal de videos y el video de reinstalación (T9.10 y T9.11), cuya grabación también está a cargo del usuario
**Creado:** 2026-10-17
**Repositorio:** `Proyecto_Software_Medico`
**Rama de trabajo:** `feature/v1-core`, creada desde `develop`. La rama se publica en `origin` con cada avance; el PR sigue pendiente de decisión

---

## 1. Objetivo

Entregar una aplicación **gratuita y local-first** para la gestión de consultorios
médicos y odontológicos pequeños en Colombia.

Un único instalador para Windows permite que un usuario no técnico ejecute la máquina
como **servidor** o como **cliente**. Los clientes se conectan al servidor por la red
local usando una clave que el dueño del servidor configuró. Toda la información vive en
una base de datos local en el servidor. Cualquier cliente puede generar un **respaldo
completo** y, restaurándolo, **promoverse a servidor** si el servidor original falla.

Todo debe ser usable por una persona no técnica, sin capacitación.

## 2. Por qué

Los consultorios pequeños en Colombia funcionan con papel o Excel, o pagan un SaaS en la
nube que no pueden costear y al que no quieren entregar datos de pacientes. Un producto
local-first que el consultorio posee resuelve al mismo tiempo el costo, la conectividad y
la custodia de la información.

## 3. Alcance — v1

**Dentro:**

- Usuarios y roles (administrador, médico, odontólogo, secretaría) con autenticación
- Trazabilidad completa (quién accedió, creó o corrigió qué, y cuándo)
- Registro de pacientes con **campos administrativos configurables**
- **Historia clínica inmutable** con correcciones aditivas (*nota aclaratoria*)
- Agenda de citas
- **Motor de documentos**: receta, orden de exámenes, certificado, consentimiento informado
- **Alergias y antecedentes** del paciente, destacados al abrir la historia
- **Adjuntos de la atención**: resultados de laboratorio, imágenes y fotografías
- **Reportes operativos** para el dueño del consultorio
- **Importación de pacientes** desde una planilla existente
- **Odontograma**
- **Derechos del titular**: autorización de tratamiento de datos, entrega de copia de la
  historia clínica, consulta de quién accedió a ella, y autorización o revocación de terceros
- Modelo servidor/cliente sobre red local
- Respaldo y promoción de cliente a servidor
- Instalador para Windows; compilación para Linux desde el mismo código

**Fuera (diferido, con los ganchos ya previstos):**

- Firma digital certificada (Ley 527 de 1999)
- RDA — *Resumen Digital de Atención en Salud* (Resolución 1888 de 2025)
- Interoperabilidad con la *Plataforma Nacional de Interoperabilidad* (Resolución 866 de 2021)
- Facturación, RIPS y cobros
- Recordatorios automáticos al paciente (WhatsApp, SMS o correo)
- Varias sedes dentro de una misma instalación
- Portal o acceso propio para el paciente
- Periodontograma
- Replicación multi-maestro
- Procesamiento de pagos y control de licencia (**solo el gancho, desactivado por defecto**)

## 4. Restricciones y decisiones cerradas

| Decisión | Valor | Justificación |
|---|---|---|
| Lenguaje | **Go** | Binario único y estático, servidor HTTP en la biblioteca estándar, compilación cruzada a Linux sin costo |
| Almacenamiento | **SQLite** embebido | 4 usuarios concurrentes con escritura esporádica; sin proceso de base de datos que administrar |
| Dueño de la base | **Solo el servidor** | Los clientes hablan por HTTP; el archivo `.db` nunca se abre por una carpeta compartida |
| Concurrencia objetivo | **4 usuarios simultáneos**, escritura baja | Insumo de dimensionamiento para SQLite y la estrategia de bloqueo |
| Plataformas | Windows primero, Linux después | Mismo árbol de código; distinto `GOOS` |
| Unidad de despliegue | Un único `.exe` más instalador | Usuario final no técnico |
| Idioma de la interfaz | **Español** | Contexto destino: personal de consultorio en Colombia |
| Idioma de la documentación | **Español neutro profesional** | Decisión del responsable del proyecto |
| Idioma de identificadores de código | **Inglés** | Convención universal; evita problemas de codificación y facilita librerías de terceros |
| Idioma de comentarios de código | **Español** | Coherente con la documentación |
| Licenciamiento | Gancho presente, **desactivado** | Gratuito ahora; pago único podría venir después |
| Alcance de la licencia | **Nunca bloquea datos clínicos** | Una falla de licencia jamás puede dejar a un consultorio sin acceso a sus registros |
| Modelo de permisos | **Roles + excepciones por usuario** | Un permiso puede venir del rol o de una excepción individual; la denegación explícita gana |
| Identidad | **Una cuenta por persona** | La historia clínica exige saber con exactitud quién registró cada anotación; las credenciales compartidas destruyen esa posibilidad |
| Clave del servidor | **Autoriza una máquina, no una persona** | Sirve para emparejar un equipo cliente con el servidor; no identifica a nadie ni otorga permisos |
| Llave del consultorio | **Sin llave y sin cifrado en la v1**, por decisión del responsable (ver DA-4) | Ni la base viva ni el respaldo se cifran. Consecuencia aceptada: el respaldo es un archivo plano con todas las historias clínicas legibles, así que su protección es la **custodia física** y no la criptografía. El producto tiene que decirlo y **nunca insinuar que protege lo que no protege** |
| Roles nuevos | **Los crea el administrador desde la interfaz** | Un rol es una fila con nombre y permisos; no tiene contraseña propia |
| Simplicidad | **Modo simple por defecto, lo avanzado a un clic** | El administrador parte de plantillas y nunca ve la matriz de permisos salvo que la pida |
| Presets | **Por tipo de consultorio** | El asistente inicial crea los roles estándar según el perfil elegido |

## 5. Principios transversales

Se aplican en todas partes, no solo donde resulte cómodo.

1. **Deshabilitar, nunca eliminar.**
   Aplica a campos clínicos, especialidades, usuarios, catálogos y tipos de documento.
   Quitar algo lo oculta y detiene su uso nuevo; nunca destruye información histórica.
   Tampoco se borra una cita: se **cancela**, y la cancelación queda con su autor, su
   momento y su motivo. Si a un paciente le cancelan una cita, el consultorio tiene que
   poder decirle **por qué**.
   Y cuando el volumen aprieta, la historia clínica **se archiva, no se purga**: la ley
   obliga a conservarla quince años, así que el sistema **nunca** ofrece un botón que
   permita destruirla antes. Un producto que facilita incumplir no es neutral: es cómplice.

2. **Los registros clínicos son aditivos.**
   Una corrección es un registro **nuevo** que referencia al original por su ID. El
   original nunca se modifica. Es una exigencia legal, no una preferencia (ver §6).

3. **Marcas de tiempo autoritativas del servidor.**
   Todo momento registrado lo sella el servidor. Nunca se confía en el reloj del cliente:
   de lo contrario, un usuario cambia la hora de su PC y retrasa la fecha de un registro
   (*retrofechado*), que es la falta documental más grave.

4. **Las definiciones viven en datos, no en código.**
   Campos personalizados, tipos de documento, catálogos y activación de especialidades
   son filas en tablas. Agregar un tipo de documento o un campo de paciente no debe
   requerir jamás un cambio de código ni una migración de esquema.

5. **Los documentos emitidos son artefactos congelados.**
   Un documento emitido guarda su propio contenido renderizado más la versión de la
   plantilla. Nunca se vuelve a renderizar desde los datos actuales: eso produciría en
   silencio un documento distinto del que recibió el paciente.

6. **Los permisos los declaran los módulos, se componen en roles y se aplican en el servidor.**
   Cada módulo registra las capacidades que expone. Un rol es una fila compuesta por esas
   capacidades, nunca una comparación fija del tipo `if rol == "admin"`. Un módulo
   agregado después declara sus propios permisos y su pestaña aparece de forma automática
   para quien los tenga concedidos. Por defecto se deniega. Los reportes y las
   exportaciones respetan los mismos permisos que la pantalla: un reporte nunca revela un
   dato que el usuario no podría abrir individualmente.

7. **También se auditan las lecturas.**
   Abrir una historia clínica es un evento registrado, no solo crearla o corregirla. En un
   sistema con peso legal, "quién podía ver qué, y cuándo" es parte del registro.

8. **La identidad es individual; la clave de máquina no es una identidad.**
   Un rol agrupa permisos y se asigna a personas: no tiene contraseña propia ni se comparte
   entre varias personas. La clave del servidor solo autoriza a un equipo a conectarse, no
   identifica a nadie. Sin identidad individual no existe auditoría, y sin auditoría la
   historia clínica pierde valor probatorio.

9. **Lo complejo existe, pero no se muestra.**
   El sistema es simple por defecto y profundo a demanda. Toda capacidad avanzada vive
   detrás de un enlace explícito; el camino por defecto nunca obliga a entenderla.

10. **Los datos del paciente son del paciente.**
    El consultorio los **custodia**, no los posee. Por eso el sistema debe poder entregarle
    al titular su historia completa, decirle quién la consultó y permitirle autorizar o
    revocar a terceros. No es un trámite que se resuelve por fuera con papel: es una
    función del producto.

11. **La auditoría está para el que abusa, no solo para el que se equivoca.**
    Un registro que el propio involucrado puede borrar no sirve contra la mala fe: solo
    atrapa al honesto que se equivoca. El registro de auditoría es **append-only** y
    encadenado por hash; **ni el administrador puede modificarlo**. Y **nadie está por
    encima de él**: las acciones del administrador son las que más importan, porque es
    quien más puede. En un consultorio pequeño el dueño no es el administrador — es un
    empleado. El dueño tiene que poder ver qué hizo quien administra.

## 6. Base legal (verificada)

Verificado contra fuentes normativas de MinSalud y las compilaciones jurídicas de
SuperSalud e Invima.

**Resolución 1995 de 1999** (norma base; la retención fue modificada por la
**Resolución 839 de 2017**):

- **Art. 5 — Diligenciamiento.** La historia se diligencia "sin tachones, enmendaduras,
  intercalaciones, sin dejar espacios en blanco y sin utilizar siglas". Cada anotación
  lleva fecha, hora, nombre completo y firma de su autor.
- **Art. 16 — Seguridad del archivo.** La historia debe conservarse en un área restringida,
  "con acceso limitado al personal de salud autorizado", sin adulteración. Restringir el
  acceso es una obligación legal: por eso los permisos se *aplican*, no solo se ocultan en
  la interfaz.
- **Art. 18 — Medios técnicos.** Los programas que manejen historias clínicas **deben**
  tener mecanismos de seguridad que imposibiliten modificar un registro una vez guardado,
  e identificar con exactitud quién hizo cada anotación, con fecha y hora.

> **Integridad frente a la manipulación externa.** El art. 18 exige que el software
> *imposibilite* modificar un registro una vez guardado. Rechazar `UPDATE` y `DELETE` dentro
> de la aplicación **no alcanza**: el archivo `.db` es un archivo local, y cualquiera con
> acceso al disco del servidor puede abrirlo con otra herramienta y editarlo. En un
> consultorio de un solo equipo, ese "cualquiera" es el mismo personal. Por eso la
> inmutabilidad también tiene que ser **verificable** y no solo impedida: encadenamiento de
> hashes que detecte una edición hecha por fuera de la aplicación.

**Proyecto de resolución consolidatoria (PDF fechado 2026-07-22 — vigencia AÚN sin confirmar):**

- **Art. 12.** Soporte electrónico: "los sistemas deberán garantizar la trazabilidad de
  toda modificación, con registro de quién, cuándo y qué fue modificado, **preservando el
  registro original**." Es la base legal explícita de la nota aclaratoria.
- **Art. 22 — Reserva.** Solo pueden acceder a la historia: el titular o su representante
  legal, el equipo de salud que interviene directamente en la atención, los entes de
  inspección, vigilancia y control, las autoridades judiciales por orden motivada, y los
  auditores bajo protocolos de confidencialidad. Cualquier otro tercero requiere
  **autorización expresa, escrita y específica del titular**.
- **Art. 24 — Derecho del titular.** El titular o su representante puede: (1) solicitar
  **copia total o parcial** de su historia clínica en cualquier momento, **gratuita en
  formato electrónico**; (2) **conocer qué actores han accedido** a su información clínica;
  (3) solicitar la corrección de "datos inexactos o incompletos, **sin que ello implique
  modificar registros médicos que respondan a hechos clínicos documentados**" — la norma
  misma separa los datos administrativos (corregibles) de los actos clínicos documentados
  (inmutables); (4) **autorizar o revocar** el acceso de terceros no contemplados en el
  art. 22.
  - **Parágrafo.** En caso de fallecimiento del titular, pueden acceder sus familiares en
    primer grado de consanguinidad, el cónyuge o compañero permanente y los causahabientes
    legalmente reconocidos, con interés legítimo acreditado.
- **Art. 26.** Requisitos mínimos de los sistemas de historia clínica. El numeral 3 exige
  trazabilidad de **accesos, modificaciones y consultas**: las lecturas cuentan, no solo
  las escrituras. Los numerales 1, 3, 4, 5 y 6 están dentro de la v1; los numerales 2, 7 y
  8 quedan diferidos.

**Ley 1581 de 2012 — Protección de Datos Personales** (vigente; aplica a la información de salud):

- **Art. 8 — Derechos del titular.** Conocer, actualizar y rectificar sus datos; solicitar
  **prueba de la autorización** otorgada; ser informado del uso dado a sus datos; revocar
  la autorización; y **acceder de forma gratuita** a sus datos.
- **Art. 9 — Autorización.** El tratamiento requiere autorización **previa e informada**,
  obtenida por cualquier medio que pueda ser objeto de **consulta posterior**.
- **Art. 10 — Excepciones.** No se requiere autorización, entre otros casos, en urgencia
  médica o sanitaria.
- **Art. 12 — Deber de informar.** Antes de recoger los datos hay que informar la finalidad,
  el carácter facultativo de responder sobre datos sensibles, los derechos del titular y la
  identificación del responsable. El parágrafo obliga a **conservar prueba** de ese aviso y
  a entregarle copia al titular.
- **Art. 14 — Consultas.** Deben responderse en un máximo de **10 días hábiles**.
- **Art. 17.b y 17.d — Deberes del responsable.** Conservar copia de la autorización y
  guardar la información bajo condiciones de seguridad que impidan el acceso no autorizado.

> **Consecuencia de diseño:** el consultorio es el *Responsable del Tratamiento*. El sistema
> debe **capturar, versionar y conservar como prueba** la autorización de datos de cada
> paciente, y poder exhibirla a solicitud del titular o de la autoridad. Esto es **distinto**
> del consentimiento informado clínico: uno autoriza tratar los datos, el otro autoriza el
> procedimiento. Se requieren ambos.

**Retención:** 15 años desde la última atención (5 en *archivo de gestión*, 10 en
*archivo central*). Se duplica para víctimas de violaciones graves a los derechos humanos;
es permanente para crímenes de lesa humanidad.

> **Consecuencia de diseño:** la norma nombra ella misma las dos etapas —*archivo de
> gestión* y *archivo central*—, así que **no hace falta inventar ninguna excepción para
> resolver el volumen**: cuando una historia sale de la ventana de gestión se **mueve** al
> archivo central, que es exactamente lo que la norma describe. Lo que la ley no autoriza
> es borrar antes de los quince años, y por eso el sistema no expone ninguna vía para
> hacerlo. El problema real de tamaño no es la historia clínica, que es texto y pesa poco,
> sino los **adjuntos** (fotografías y radiografías), que se resuelven con compresión y
> tamaño máximo, no con purgas.

**Custodia:** la responsabilidad legal recae en el **prestador de servicios de salud**, no
en el autor del software. El producto debe declararlo explícitamente y nunca debe insinuar
certificaciones que no posee.

> **Pendiente:** confirmar si la resolución consolidatoria está vigente.
> Bloquea la sección de cumplimiento de la especificación, no el trabajo de las fases 0 a 2.

## 7. Arquitectura

```
[ Cliente .exe ]                            [ Servidor .exe ]
  WebView / navegador  ──── HTTP (LAN) ────►  Servidor HTTP en Go
  guarda respaldos                            ├── SQLite (un solo escritor)
                                              ├── registro de auditoría
                                              └── renderizador de documentos
```

- Durante el desarrollo, el servidor y la interfaz corren en `localhost`: es el mismo
  camino de código.
- La capa de red (fase 7) solo cambia **dónde vive** el servidor, no cómo se comunica la
  aplicación. Por eso está programada al final.
- Sin carpetas compartidas. Sin acceso a la base de datos a nivel de archivo, nunca.

**Nota sobre el driver:** usar un driver de SQLite **puro en Go** (`modernc.org/sqlite`)
para que la compilación no requiera un compilador de C y la compilación cruzada a Linux
siga siendo trivial. Se revisa solo si un requisito duro obliga a usar CGO (ver DA-1).

## 8. Política de verificación y pruebas

- Desarrollo guiado por pruebas donde exista un RED significativo y ejecutable: reglas de
  dominio, inmutabilidad, autorización, semántica de correcciones y congelamiento de
  documentos.
- Por tarea: pruebas focalizadas, `go vet`, `gofmt`.
- Por fase: un escenario de extremo a extremo ejecutado a mano contra un servidor real.
- **La inmutabilidad se verifica con pruebas negativas**: se intentan `UPDATE` y `DELETE`
  contra las tablas clínicas y se exige un rechazo explícito.
- **El corte de energía se prueba de verdad**: se interrumpe el proceso durante una
  escritura y se exige que la base arranque íntegra y sin pérdida del registro firmado.
- La suite completa y las compilaciones se delegan; solo regresan conteos, `--stat` y
  resúmenes.

## 9. Estrategia de entrega

- **Commits por unidad de trabajo** en una rama de funcionalidad, cada uno con sus pruebas
  y su documentación.
- Conventional Commits. Sin atribución de IA.
- La evaluación nativa de revisión se ejecuta por cada commit de unidad de trabajo cuando
  el desarrollo guiado por recibo esté habilitado; el límite revisado avanza solo con el
  acuse correspondiente.
- Unas `~400` líneas autoradas por tarea es una **heurística de planificación** para el
  foco de revisión, nunca un criterio de aceptación, un tope duro ni una razón para
  dividir de forma artificial.
- Publicar, abrir PR y fusionar siguen siendo decisiones humanas.

## 10. Fases

Cada fase termina con algo ejecutable y demostrable.

> **Regla de módulos:** toda fase que agregue una pantalla también declara sus permisos en
> el registro (`T1.2`). Una pestaña nueva nunca debe exigir tocar el código de permisos.

> **Franja transversal — Derechos del titular.** No es una fase aparte: la ley exige que el
> sistema pueda entregarle al titular copia de su historia, decirle quién la consultó y
> recoger y conservar su autorización de datos. Se reparte sobre las fases 1, 2, 3 y 5:
> `T1.24` (consulta de accesos), `T2.7`–`T2.8` (autorización de datos y de terceros),
> `T3.8` (corrección a solicitud del titular) y `T5.7`–`T5.9` (documentos y copia de la
> historia).

### Fase 0 — Fundamentos
Establece la forma del repositorio, las herramientas y las decisiones sobre las que se
apoya todo lo demás.

- [x] `T0.1` Crear la rama de trabajo `feature/v1-core` desde `develop`
- [x] `T0.2` Inicializar el módulo Go y fijar la versión de Go
- [x] `T0.3` Estructura del proyecto: `cmd/`, `internal/`, `migrations/`, `web/`
- [x] `T0.4` Agregar el driver de SQLite puro en Go; probar la compilación con `CGO_ENABLED=0`
- [x] `T0.5` Ejecutor de migraciones sobre archivos `*.sql` embebidos
- [x] `T0.6` Esquema base: `users`, `roles`, `audit_log`
- [x] `T0.7` Servidor HTTP embebido con `/healthz`
- [x] `T0.8` Arnés de pruebas, `go vet` y `gofmt` unificados en un solo comando
- [x] `T0.9` Cascarón mínimo de interfaz web servido por el binario
- [x] `T0.10` Registro de ADR sembrado con las decisiones de §4
- [x] `T0.11` **Durabilidad ante corte de energía**: configuración de SQLite (WAL y sincronización segura) y verificación de integridad al arrancar. El cliente le teme más a perder datos que a que se los roben, y un apagón en el momento equivocado no puede corromper la base

**Demostrable:** `app.exe` arranca, crea la base de datos, sirve una página y pasa las pruebas.

### Fase 1 — Seguridad, permisos y auditoría

> Fase más grande de la hoja de ruta. Puede entregarse en dos unidades de trabajo:
> primero la espina dorsal —identidad, permisos y auditoría— (`T1.1`–`T1.9`, `T1.11`,
> `T1.16`, `T1.17`, `T1.25`, `T1.26`, `T1.30`), y después el modelo de permisos completo,
> la administración y los derechos del titular (`T1.10`, `T1.12`–`T1.15`, `T1.18`–`T1.24`,
> `T1.27`–`T1.29`).
>
> **El orden importa.** El editor de roles (`T1.13`) depende del registro de permisos
> (`T1.2`), de las tablas de rol (`T1.3`) y de la resolución del permiso efectivo
> (`T1.6`). Construir la interfaz antes que el modelo obliga a rehacerla, así que el
> corte original que arrancaba por `T1.13` estaba mal armado.

- [x] `T1.1` Modelo de usuario; hash de contraseñas (argon2id o bcrypt)
- [x] `T1.2` **Registro de permisos**: cada módulo declara sus capacidades al arrancar
- [x] `T1.3` Tablas `roles` y `role_permissions`; los roles son datos, nunca `if rol == "admin"`
- [x] `T1.4` Bandera de superadministrador: posee implícitamente todos los permisos, incluidos los creados después
- [x] `T1.5` Tabla `user_permission_overrides` (usuario, permiso, efecto permitir/denegar, otorgado por, fecha, motivo)
- [x] `T1.6` Resolución del permiso efectivo: rol ∪ excepciones concedidas − excepciones denegadas; la denegación explícita gana
- [x] `T1.7` Aplicación "por defecto denegado" en un único punto de control del servidor por petición
- [x] `T1.8` Manejo de sesión (del lado del servidor, con expiración y cierre)
- [x] `T1.9` Escritor del registro de auditoría: actor, acción, entidad, hash antes/después, marca de tiempo del servidor
- [x] `T1.10` Auditar las **lecturas** de historia clínica, no solo las escrituras
- [x] `T1.11` Auditar los cambios de permisos y las excepciones: quién otorgó o revocó qué, y cuándo
- [x] `T1.12` Navegación dirigida por permisos: el servidor devuelve qué módulos puede ver el usuario
- [x] `T1.13` Interfaz de administración: editor de roles agrupado por módulo, con presets clonables
- [x] `T1.14` Editor de usuario que muestra el **origen** de cada permiso efectivo (rol / excepción / ambos)
- [x] `T1.15` Detección de excepciones redundantes o contradictorias respecto del rol
- [x] `T1.16` Protección: el último superadministrador activo no puede desactivarse
- [x] `T1.17` Interfaz de inicio de sesión y de administración de usuarios
- [x] `T1.18` **Cifrado en reposo**: decidido no cifrar la base viva en la v1 (ver DA-1). Lo que queda es la tarea de honestidad: dejarlo escrito en el ADR y en la documentación del producto, recomendar el cifrado de disco del sistema operativo como medida a cargo del dueño, y dejar el acceso a datos preparado para poder añadirlo más adelante sin reescribir. **El producto no puede insinuar que protege lo que no protege**
- [x] `T1.19` Separar explícitamente la clave del servidor (autoriza una **máquina**) de las credenciales de usuario (identifican una **persona**); nunca se intercambian
- [x] `T1.20` Bloqueo de sesión y cambio rápido de usuario con PIN, para puestos compartidos
- [x] `T1.21` Prohibir a nivel de sistema la reutilización del mismo nombre de usuario por dos personas
- [x] `T1.22` Creación de roles por plantilla: partir de un preset y ajustar, sin construir desde cero
- [x] `T1.23` Administración en dos niveles: modo simple por defecto, matriz avanzada bajo demanda
- [x] `T1.24` Consulta de accesos por paciente: listar qué usuarios abrieron la historia, para poder responderle al titular (art. 24.2)
- [x] `T1.25` Registro de auditoría **append-only**: no se puede modificar ni borrar, ni por el administrador
- [x] `T1.26` Las acciones del administrador también se auditan; nadie queda fuera del registro
- [x] `T1.27` Vista de auditoría **por usuario**: qué hizo cada persona, en el rango de fechas que el dueño elija
- [x] `T1.28` Permiso explícito y auditoría para las operaciones que sacan datos en masa (respaldo completo y exportación)
- [x] `T1.29` **Rescate del administrador por presencia física**: cuando la única cuenta de superadministrador pierde su contraseña, se detiene el servidor y se ejecuta un comando de recuperación en esa misma máquina, que obliga a fijar una contraseña nueva. Un consultorio no puede quedar fuera de sus propias historias clínicas. Sin llave (ver DA-4) el rescate no puede depender de ningún secreto, y a cambio deja un registro imborrable del momento en que se hizo
- [x] `T1.30` **Arranque inicial**: si no existe ningún usuario, el sistema exige crear el primer superadministrador antes de permitir cualquier otra cosa. Sin esto hay un círculo cerrado — no se puede crear un usuario sin iniciar sesión, y no se puede iniciar sesión sin un usuario

**Demostrable:** crear una secretaría que no pueda abrir historias clínicas ni llamando la
API directamente; conceder el permiso y ver aparecer la pestaña; ver cada concesión en el
registro de auditoría.

### Fase 2 — Pacientes y parametrización
- [x] `T2.1` Entidad de paciente con campos **administrativos (mutables)**
- [x] `T2.2` Catálogo de definiciones de campo (`field_defs`) más columna JSON de valores
- [x] `T2.3` Aplicación de "deshabilitar en lugar de eliminar" sobre `field_defs`
- [x] `T2.4` Activación de especialidad (medicina / odontología) por instalación
- [x] `T2.5` Listado, búsqueda y detalle de pacientes
- [x] `T2.6` Interfaz de administración para agregar, reordenar y deshabilitar campos
- [x] `T2.7` **Autorización de tratamiento de datos personales** (Ley 1581): captura, versión del texto aceptado, medio y conservación como prueba ante el titular o la autoridad
- [x] `T2.8` Autorización y revocación de acceso de terceros por parte del titular (art. 22, parágrafo)
- [x] `T2.9` **Importación de pacientes** desde CSV, con previsualización (el formato `.xlsx` queda diferido: leerlo es viable sin CGO, pero no vale una dependencia grande por un clic de menú; la interfaz explica cómo exportar desde Excel) y detección de duplicados antes de confirmar

**Demostrable:** agregar un campo "segundo teléfono", usarlo, deshabilitarlo; el dato sobrevive.

### Fase 3 — Historia clínica y correcciones

Cortada en dos tandas por naturaleza distinta del trabajo. **Tanda 1 — núcleo inmutable:** modelo de atención, rechazo a nivel de base, ciclo de firma, corrección aditiva, línea de tiempo y encadenamiento de hashes (`T3.1`–`T3.7`, `T3.9`). **Tanda 2 — contenido clínico y derechos del titular:** alergias, antecedentes, adjuntos, estructura por especialidad y corrección administrativa a solicitud del titular (`T3.8`, `T3.10`–`T3.13`). La Tanda 1 va primero porque la Tanda 2 se apoya en ella: no tiene sentido modelar una alergia si todavía no existe una atención inmutable donde colgarla.

- [x] `T3.1` Modelo de atención (encuentro), aditivo, con marca de tiempo del servidor
- [x] `T3.2` Rechazo a nivel de base de datos de `UPDATE`/`DELETE` en tablas clínicas
- [x] `T3.3` Ciclo de firma y cierre; los registros firmados se vuelven inmutables
- [x] `T3.4` Nota aclaratoria que referencia al registro original por su ID
- [x] `T3.5` Estructura forzada de la corrección: qué decía / qué debía decir / motivo
- [x] `T3.6` Vista de línea de tiempo que muestra el original y su aclaración juntos
- [x] `T3.7` Pruebas negativas: toda vía de mutación sobre registros firmados debe fallar
- [x] `T3.8` Corrección de datos administrativos a solicitud del titular, sin tocar los actos clínicos documentados (art. 24.3)
- [x] `T3.9` Encadenamiento de hashes sobre los registros clínicos y de auditoría, que detecte una edición hecha por fuera de la aplicación
- [x] `T3.10` **Alergias** del paciente: se registran a nivel del paciente y se muestran de forma destacada al abrir cualquier atención
- [x] `T3.11` **Antecedentes** personales, familiares y quirúrgicos, más la medicación habitual
- [x] `T3.12` **Adjuntos de la atención**: resultados de laboratorio, imágenes y fotografías clínicas, guardados dentro de la historia y sujetos a su misma inmutabilidad
- [x] `T3.13` Estructura explícita de una atención (motivo de consulta, hallazgos, diagnóstico, plan) como datos configurables, con una plantilla por especialidad

**Demostrable:** escribir una atención, firmarla, corregirla; el original queda intacto.

### Fase 4 — Agenda
- [x] `T4.1` Modelo de cita, estados y detección de conflictos
- [x] `T4.2` **Cancelación como evento, no como borrado**: la cita conserva su historia y recibe el evento con el actor, la marca de tiempo del servidor y el **motivo obligatorio**
- [x] `T4.3` Motivo de cancelación elegido de una **lista cerrada** de opciones, con texto libre opcional. Solo texto libre no se puede contar ni reportar; la lista sí
- [x] `T4.4` Eventos de reprogramación e inasistencia con la misma estructura: actor, momento y motivo
- [x] `T4.5` Vistas de agenda (día / semana / por profesional)
- [x] `T4.6` Registro de llegada del paciente que enlaza la cita con la atención
- [x] `T4.7` **Disponibilidad del profesional**: la agenda se habilita por ventanas concretas y una cita solo cabe entera dentro de un bloque abierto. Cerrar un bloque no lo borra y no se permite si deja citas vivas afuera. Solo el propio profesional habilita y cierra su agenda

**Demostrable:** cancelar una cita y poder ver después quién la canceló, cuándo y por qué; y comprobar que no se puede agendar fuera de la agenda habilitada.

### Fase 5 — Motor de documentos
- [x] `T5.1` Catálogo de tipos de documento (por filas, no fijo en código)
- [x] `T5.2` Plantillas versionadas
- [x] `T5.3` Renderizado a PDF e impresión; numeración correlativa
- [x] `T5.4` Congelamiento del documento emitido: contenido, versión de plantilla, hash, actor y momento
- [x] `T5.5` Consentimiento informado guardado como adjunto dentro de la historia clínica
- [x] `T5.6` Aviso cuando una corrección afecta un documento ya emitido
- [x] `T5.7` **Aviso de privacidad** como documento versionado, entregado al titular con constancia (Ley 1581, art. 12)
- [x] `T5.8` **Entrega de copia total o parcial de la historia clínica** al titular o su representante, gratuita en formato electrónico, con constancia de a quién, cuándo y por quién se entregó (art. 24.1)
- [x] `T5.9` **Acceso a familiares y causahabientes en caso de fallecimiento del titular** (art. 24, parágrafo) — permiso para registrar el fallecimiento (profesional/dueno) y constancia de calidad del causahabiente en la copia

**Demostrable:** emitir una receta, cambiar la plantilla; la anterior queda igual.

### Fase 6 — Odontograma
- [x] `T6.1` Modelo de datos de diente y superficie, más hallazgos
- [x] `T6.2` Interfaz interactiva del odontograma
- [x] `T6.3` Procedimientos ligados a dientes; estado del odontograma en el tiempo
- [x] `T6.4` Ocultamiento total cuando la especialidad de odontología está desactivada

### Fase 7 — Red
- [x] `T7.1` Selección de modo servidor/cliente en el primer arranque
- [x] `T7.2` Clave del servidor a nivel de **máquina**: emparejamiento, almacenamiento en el cliente y revocación por equipo
- [x] `T7.3` Descubrimiento en la red local o ingreso asistido de la dirección
- [x] `T7.4` Manejo de reconexión y estados sin conexión claros
- [x] `T7.5` Cifrado en tránsito (TLS)
- [x] `T7.6` Cascarón del cliente (WebView) y compilación empaquetada del cliente

### Fase 8 — Respaldo y promoción
- [x] `T8.1` Instantánea consistente (base de datos más documentos) con suma de verificación
- [x] `T8.2` Respaldo programado y a demanda. Puede generarlo cualquier usuario autorizado y queda auditado. **El archivo no va cifrado** (ver DA-4), así que la interfaz advierte de forma explícita que contiene historias clínicas legibles y que su protección depende de dónde se lo guarde
- [x] `T8.3` Flujo de restauración
- [x] `T8.4` Promoción de un cliente a servidor restaurando un respaldo
- [x] `T8.5` Procedimiento de respaldo y restauración escrito para un lector no técnico
- [x] `T8.6` **Prueba de restauración**: de forma periódica, el sistema exige restaurar un respaldo en un entorno de prueba y confirmar que los datos están completos. Un respaldo que nunca se probó no se sabe si sirve, y descubrirlo el día de la emergencia es demasiado tarde
- [x] `T8.7` Respaldo **fuera del consultorio**: copia automática a un destino externo, con aviso al dueño cuando ese destino lleva demasiado tiempo sin conectarse. Un respaldo que vive al lado del original no protege del incendio ni del robo. **Pero sin cifrado (ver DA-4) una carpeta sincronizada en la nube saca las historias del consultorio en claro**, así que el destino por defecto tiene que ser un medio físico bajo custodia del dueño y la interfaz tiene que advertir la diferencia sin eufemismos
- [x] `T8.8` Estimación del crecimiento de la base con adjuntos (fotos y laboratorios) y aviso al dueño cuando el volumen empiece a comprometer el respaldo o el equipo
- [x] `T8.9` **Archivo central, no purga**: las historias que salen de la ventana de gestión se **mueven** a un archivo bajo custodia del consultorio, con recuperación en un clic cuando el paciente vuelve. Nunca se borran: la retención legal es de quince años
- [x] `T8.10` **Adjuntos**: compresión y redimensionado al guardar. Las fotografías y las radiografías son lo que de verdad pesa; el texto clínico es insignificante al lado
- [x] `T8.11` Retención y purga de lo que **no** es historia clínica: sesiones, archivos temporales y eventos técnicos
- [x] `T8.12` Prueba negativa: no debe existir ninguna vía en el sistema que destruya un registro clínico antes de su ventana de retención
- [x] `T8.13` **Nuevo ADR que suceda al `0016` (llave del consultorio) y que amplíe el `0021` al respaldo**, más la corrección del `README.md`, que todavía afirma que el respaldo va cifrado. En este repositorio el registro ADR **no reescribe** una decisión: la sucede con un ADR nuevo y el anterior queda marcado como superado. Dejar escrito sin eufemismos qué protege la custodia física y qué no

### Fase 9 — Instalador y despliegue
- [x] `T9.1` Elegir y automatizar el instalador de Windows (ver DA-2). Elegido Inno Setup; `installer/consultorios.iss` compila con ISCC 6.7.3 y genera `dist/consultorios_setup_1.0.0.exe`
- [x] `T9.2` Arranque automático del servidor al encender el equipo (ver DA-3). El binario integra `golang.org/x/sys/windows/svc`: al detectar que lo lanzó el SCM atiende su protocolo (`service_windows.go`) y los datos pasan a `%ProgramData%\Consultorios` porque el servicio corre como SYSTEM. Verificado con un servicio temporal: START_PENDING → RUNNING con parada y apagado aceptados, `servicio.log` escrito y parada limpia en 3 segundos con código 0 (el error 1053 ya no aparece)
- [x] `T9.3` Asistente de primer arranque de tres pasos que crea los roles estándar según el perfil del consultorio (odontológico, médico o mixto)
- [x] `T9.4` Guía para la regla de firewall del servidor. Los scripts de PowerShell abren y cierran el puerto que elige el instalador durante la instalación y la desinstalación
- [x] `T9.5` Tubería de compilación para Linux produciendo el mismo binario: `build.ps1` compila Windows y Linux desde la misma fuente con CGO apagado, escribe la versión con `-ldflags` y deja el SHA-256 al lado de cada binario
- [x] `T9.6` Ayuda dentro de la aplicación que cubra el camino de recuperación de punta a punta: el botón Ayuda de la barra lateral abre una guía con la energía (UPS), dónde viven los datos, qué hacer si el servidor no arranca, el rescate del administrador, la restauración de un respaldo, la reinstalación, la actualización y la comprobación de integridad, con los comandos completos y la carpeta real del servicio. `TestAyudaCubreLaRecuperacion` protege el botón, el contenedor del aviso y los comandos
- [x] `T9.7` Actualización del sistema: detección de una versión nueva, migración automática de la base con respaldo previo obligatorio y vuelta atrás si la migración falla. El arranque averigua las migraciones pendientes (`migrate.Pending`), crea y verifica un respaldo completo antes de tocar el esquema y no migra si el respaldo falla; `migrate.Run` aplica todas las pendientes en una sola transacción, así que un error en cualquiera deja la base como estaba. Verificado con `TestMigrarConRespaldoCreaCopiaVerificadaAntesDeMigrar`, `TestMigrarConRespaldoDejaLaBaseIntactaSiLaMigracionFalla` y `TestRunRollsBackEveryPendingMigrationOnFailure`; contra el binario, una base nueva creó el respaldo verificado antes de aplicar sus 30 migraciones
- [x] `T9.8` Aviso visible al dueño cuando hay una versión nueva disponible: `internal/versioncheck` consulta el último release publicado cada doce horas, guarda el resultado en `system_config` y falla en silencio sin internet; `GET /api/system/update` lo expone a cualquier sesión y la SPA muestra el aviso con enlace a la publicación. La fuente se cambia con `-update-url` y se desactiva con `-update-url ""`
- [x] `T9.9` Instalador **siguiente, siguiente, siguiente**: sin decisiones técnicas y sin preguntas que el usuario no pueda responder
- [ ] `T9.10` **Canal de videos**: instalación, funciones y uso, y un video por cada fallo garantizado, que es mejor que un teléfono de soporte porque nadie espera a que le contesten — **Responsable: el usuario.** La grabación la hace él, fuera del repositorio; se marca cerrada cuando los videos existan
- [ ] `T9.11` Reinstalar como camino de recuperación: reinstalar el sistema y restaurar el respaldo, explicado en video — **Responsable: el usuario**, igual que `T9.10`
- [x] `T9.12` Recomendación visible de **UPS** (respaldo de energía) en la guía de primeros pasos: la ayuda abre con esa recomendación y el panel de Respaldo y datos avisa que un respaldo protege de un archivo dañado, no de un corte de luz a mitad de una escritura

### Fase 10 — Reportes
Es la pregunta que el dueño se hace todos los días y que ninguna otra fase responde.

- [x] `T10.1` Tablero del dueño: pacientes atendidos, citas del período, cancelaciones y ausencias
- [x] `T10.2` Reporte por profesional y por rango de fechas
- [x] `T10.3` Pacientes que no volvieron, para poder llamarlos
- [x] `T10.4` Los reportes respetan los permisos de pantalla: ninguno revela un dato que el usuario no podría abrir individualmente
- [x] `T10.5` Exportación de reportes a PDF y CSV, auditada
- [x] `T10.6` Citas canceladas por motivo y por usuario, e inasistencias, para ver de un vistazo qué está pasando con la agenda

**Demostrable:** el dueño abre el sistema, elige el mes y ve cuántos pacientes atendió, cuántas citas se cancelaron y quién no volvió.

## 11. Experiencia objetivo del usuario final

Regla de diseño: **ninguna tarea de administración debe requerir más de tres pasos.** Si un
flujo necesita más, el flujo está mal diseñado — no el usuario.

Toda la maquinaria de permisos, auditoría y trazabilidad es **invisible**. El usuario final
nunca ve una matriz de permisos, un registro de auditoría ni una tabla de excepciones.

### Asistente de primer arranque
1. Elegir modo: servidor o cliente.
2. Elegir el perfil del consultorio: odontológico, médico o mixto.
3. Datos del consultorio y del administrador.

Al terminar, el sistema ya creó los roles estándar del perfil elegido. El consultorio queda
operativo sin configurar nada más.

### Crear un rol nuevo
1. Administración → Roles → **Nuevo rol**.
2. Nombre y permisos por casillas, agrupados por módulo, partiendo de una plantilla existente.

### Crear una persona
1. Administración → Usuarios → **Nuevo usuario**.
2. Nombre, documento y rol.
3. El sistema propone una contraseña temporal; la persona la cambia al entrar.

### Uso diario
1. Abrir el cliente; aparece la pantalla de inicio de sesión.
2. Usuario y contraseña. Entra y ve únicamente sus pestañas.

### Al abrir una historia clínica
Lo primero que se ve —arriba y destacado— son las **alergias** del paciente. Antes que
cualquier otro dato, incluso antes que el motivo de consulta. Es la información que evita
un daño, y no puede quedar a un clic de distancia.

### Cuando el dueño quiere saber cómo va el consultorio
1. Inicio → **Reportes**.
2. Elige el período. Ve los atendidos, las cancelaciones y el detalle por profesional.

### Cuando hay que cancelar una cita
1. Abrir la cita → **Cancelar**.
2. Elegir el motivo de la lista. Queda registrado quién, cuándo y por qué.

La cita cancelada **nunca desaparece**: se sigue viendo en la agenda, marcada. Así, si el
paciente reclama, el consultorio le puede responder con el motivo a la vista.

### Cuando vuelve un paciente muy antiguo
1. Buscarlo por nombre o documento, como cualquier otro.
2. El sistema avisa que su historia está en el archivo central y ofrece recuperarla.
3. Confirmar. La historia vuelve completa, con todo su contenido y su trazabilidad.

Nada se perdió y nadie tuvo que buscar un respaldo a mano.

### Puesto compartido
Bloqueo de sesión y cambio rápido con PIN. Dos personas en el mismo equipo no vuelven a
escribir la contraseña completa.

### Cuando alguien sale del consultorio
El administrador desactiva **una** cuenta. Los demás siguen trabajando igual. Todos los
registros que hizo esa persona conservan su nombre.

### Cuando el administrador quiere más control
Un enlace discreto **Avanzado** revela la matriz completa de permisos, las excepciones por
usuario y la auditoría. Nadie que no lo busque se topa con eso.

## 12. Decisiones abiertas

| ID | Decisión | Opciones | Vence en |
|---|---|---|---|
| **DA-1** | Cifrado de la base viva | **Resuelta el 2026-10-17: sin cifrado en la v1**, por decisión del responsable. Quien se lleve el servidor o copie el archivo de base puede leer todas las historias, y el producto tiene que decirlo. Queda **diferida, no descartada**: el acceso a datos no debe cerrar la puerta a añadirla más adelante | Resuelta en Fase 1 |
| **DA-2** | Herramienta del instalador | **Resuelta el 2026-10-21: Inno Setup 6**. Script único en `installer/consultorios.iss`, sin asesor de licencia ni atribución de IA; la compilación del `.exe` todavía no se ejecutó en este repositorio | Resuelta en Fase 9 |
| **DA-3** | Arranque automático del servidor | **Resuelta el 2026-10-21: servicio de Windows** instalado con `sc.exe` en modo automático y reinicio ante fallo. Descartada la entrada de inicio, que necesita una sesión abierta, y descartada la bandeja, que agrega un elemento visible que el usuario puede cerrar sin querer | Resuelta en Fase 9 |
| **DA-4** | Manejo de la **llave del consultorio** | **Resuelta el 2026-10-17: sin llave y sin cifrado en la v1**, por decisión del responsable. No hay frase de recuperación, ni archivo de resguardo, ni cifrado del respaldo (`T8.2`). Consecuencias aceptadas: la protección del respaldo pasa a ser la **custodia física** y no la criptografía; una carpeta sincronizada en la nube dejaría las historias en claro; y el rescate del administrador (`T1.29`) deja de poder depender de un secreto y pasa a ser por presencia física. Queda **diferida, no descartada** | Resuelta en Fase 1 |
| **DA-5** | Estrategia de cadena de entrega | `stacked-to-main` frente a `feature-branch-chain` | Antes del primer push |
| **DA-6** | Motor de renderizado de documentos | (a) biblioteca de PDF en Go puro, sin dependencias externas ni compilador de C, con más trabajo para plantillas ricas; (b) HTML renderizado por un motor de navegador, mucho más cómodo para plantillas vistosas pero con un binario grande y más pesado. Define además si el consultorio podrá editar sus propias plantillas | Fase 5 |
| **DA-7** | Alcance del **archivo central** frente al crecimiento de la base | (a) archivo por antigüedad en el mismo equipo, con recuperación en un clic cuando el paciente vuelve; (b) archivo en un medio externo que el dueño custodia, que libera de verdad al equipo principal pero agrega un segundo elemento que cuidar; (c) sin archivado, solo compresión de adjuntos y aviso de crecimiento. **Descartada la purga de registros clínicos**: contradice los quince años de retención. La compresión de adjuntos (`T8.10`) es obligatoria en las tres | Fase 8 |

## 13. Bitácora de progreso

| Fecha | Ítem | Resultado |
|---|---|---|
| 2026-10-17 | Hoja de ruta creada | Pendiente de aprobación |
| 2026-10-17 | Requisito de permisos agregado: registro de permisos, roles como datos, lecturas y concesiones auditadas, navegación dirigida por permisos | Fase 1 expandida; agregados los principios 6 y 7; sumados los arts. 16 y 26.3 |
| 2026-10-17 | Resuelta la granularidad de permisos: **roles más excepciones por usuario** | `T1.5` y `T1.6` agregadas; `T1.14` y `T1.15` cubren el origen y la redundancia de excepciones |
| 2026-10-17 | Documentación reescrita en español neutro profesional por decisión del responsable del proyecto | §4 actualizada con el idioma de documentación, interfaz e identificadores |
| 2026-10-17 | Aclarada la separación entre rol, usuario y credencial. Descartado el modelo de "un rol con contraseña compartida": destruye la auditoría exigida por el art. 18 | Nuevo principio 8; `T1.19` a `T1.21`; `T7.2` precisada como clave de máquina; §4 con identidad y clave de servidor |
| 2026-10-17 | Reforzado el criterio de simplicidad para el usuario final | Nuevo principio 9; nueva §11 con los flujos objetivo y la regla de tres pasos; `T1.22` y `T1.23`; `T9.3` precisada con el asistente de tres pasos |
| 2026-10-17 | Confirmada en firme la identidad individual por persona | Sin cambios de tareas: `T1.19`–`T1.21` ya la cubrían |
| 2026-10-17 | Incorporados los **derechos del titular** a la v1 (bloque completo), tras verificar los arts. 22 y 24 del proyecto consolidatorio y los arts. 8, 9, 12, 14 y 17 de la Ley 1581 de 2012 | Nuevo principio 10; §3 y §6 ampliadas; agregadas `T1.24`, `T2.7`, `T2.8`, `T3.8` y `T5.7`–`T5.9`; nueva franja transversal en §10 |
| 2026-10-17 | Endurecida la auditoría frente a la **amenaza interna**: inmutabilidad verificable, registro append-only, acciones del administrador auditadas, auditoría por usuario y control del movimiento masivo de datos | Nuevo principio 11; nota de integridad frente a manipulación externa en §6; agregadas `T1.25`–`T1.28` y `T3.9`; precisada `T8.2` |
| 2026-10-17 | Decidido el modelo de respaldo: lo genera cualquier usuario autorizado, sale **cifrado con la llave del consultorio** y queda auditado | §4 con la fila "Llave del consultorio"; `T8.2` reescrita; nueva `T8.6` (prueba periódica de la llave); alcance de DA-1 y DA-4 precisado |
| 2026-10-17 | Incorporada la **capa de producto** que faltaba: reportes, alergias y antecedentes, adjuntos, importación de pacientes, actualización del sistema, respaldo fuera del consultorio y rescate del administrador | Nueva Fase 10 (Reportes); agregadas `T1.29`, `T2.9`, `T3.10`–`T3.13`, `T8.7`, `T9.7` y `T9.8`; §3 y §5.6 ampliadas; dos flujos nuevos en §11; nueva DA-6 |
| 2026-10-17 | Declarado explícitamente lo que la v1 **no** hace: facturación y RIPS, recordatorios al paciente, varias sedes y portal del paciente | §3 "Fuera" ampliada |
| 2026-10-17 | La agenda también queda auditada: la cancelación es un evento con autor, momento y **motivo obligatorio**, y la cita cancelada nunca desaparece | Principio 1 ampliado; Fase 4 reescrita (`T4.2`–`T4.6`); nueva `T10.6`; nuevo flujo en §11 |
| 2026-10-17 | Agregadas la durabilidad ante corte de energía y la estimación de crecimiento con adjuntos | `T0.11` y `T8.8`; nueva prueba de corte de energía en §8 |
| 2026-10-17 | Rechazada la **purga de registros clínicos** propuesta por el responsable: contradice la retención legal de quince años y convertiría al producto en facilitador del incumplimiento. Se adoptó en su lugar el **archivo central**, que es la figura que la propia norma nombra | Principio 1 ampliado; consecuencia de diseño en §6; `T8.9`–`T8.12`; nuevo flujo en §11 |
| 2026-10-17 | Modelo de soporte del responsable convertido en requisitos: instalador siguiente-siguiente-siguiente, canal de videos con un tutorial por fallo garantizado, reinstalación como camino de recuperación y recomendación de UPS | `T9.9`–`T9.12` |
| 2026-10-17 | **Fase 0 completada** (T0.2–T0.11) en la rama `feature/v1-core`, en siete unidades de trabajo | Binario que arranca, base con durabilidad, migraciones embebidas, `/healthz` y cascarón web; `go vet`, `gofmt` y la suite en verde; auditoría append-only con disparadores verificada en rojo y luego en verde |
| 2026-10-17 | `T0.2` — módulo Go inicializado y versión fijada | Módulo `github.com/Accelwolf01/Proyecto_Software_Medico` con directiva `go 1.26.5`; agregado `.gitignore`; esqueleto de `cmd/app` e `internal/version` |
| 2026-10-17 | `T0.4` — driver de SQLite puro en Go | `modernc.org/sqlite` v1.60.1; compilación verificada con `CGO_ENABLED=0` y cruce a `linux/amd64`; esqueleto de `internal/store` con pruebas |
| 2026-10-17 | `T0.11` — durabilidad ante corte de energía | DSN con `journal_mode(WAL)`, `synchronous(FULL)`, `busy_timeout(5000)` y `foreign_keys(1)`; `PRAGMA integrity_check` al arrancar que aborta si la base no está sana; pruebas en `internal/store` |
| 2026-10-17 | `T0.5` — ejecutor de migraciones | `internal/migrate`: migraciones `*.sql` embebidas, idempotente, registra `checksum`, rechaza versiones fuera de orden, contenido cambiado, versiones duplicadas y archivos faltantes; pruebas positivas y negativas |
| 2026-10-17 | `T0.6` — esquema base | `migrations/0001_base_schema.sql` con `roles`, `users` y `audit_log`; `disabled_at` en lugar de borrado; disparadores que rechazan `UPDATE`/`DELETE` sobre la bitácora; prueba negativa `TestAuditLogIsAppendOnly` observó RED antes de los disparadores |
| 2026-10-17 | `T0.3` — estructura del proyecto | `cmd/` (punto de entrada), `internal/` (store, migrate, server, version), `migrations/` (esquema embebido) y `web/` (cascarón embebido); las cuatro carpetas ya tienen contenido real |
| 2026-10-17 | `T0.7` y `T0.9` — servidor HTTP y cascarón web | `internal/server` con `/healthz` (200 si la base responde, 503 si no) y archivos estáticos embebidos; `web/` en HTML, CSS y JS simples, sin Node ni paso de compilación; `main` compone store, migraciones y servidor con cierre ordenado |
| 2026-10-17 | `T0.8` — verificaciones unificadas en un solo comando | `go run ./cmd/devtool` ejecuta `gofmt -l .`, `go vet ./...` y `go test ./...` (con `-fix` y `-v`); escrito en Go para funcionar igual en PowerShell y Linux; documentado en `cmd/devtool/README.md` |
| 2026-10-17 | `T0.10` — registro de ADR sembrado | `docs/adr/` con `README.md` e 19 archivos `0001`–`0019`, uno por cada decisión cerrada de §4; cada ADR con estado, contexto, decisión y consecuencias |
| 2026-10-17 | `T0.1` — rama de trabajo | Verificada: `feature/v1-core` existe y está activa, creada desde `develop` en la sesión previa. Sin trabajo pendiente |
| 2026-10-17 | **Fase 1 cerrada salvo dos tareas**: Tanda 1 (identidad, permisos y auditoría) y Tanda 2 (modelo de permisos completo) en quince unidades de trabajo | Demostrable recorrido en el binario real: la secretaría recibe 403 en usuarios, roles, auditoría y acceso a historia; al conceder el permiso aparece la pestaña y el acceso pasa a 200; la concesión queda auditada. Bloqueo de puesto con PIN devuelve 423 con `/api/me` en 200. Quedan `T1.18` y `T1.29` |
| 2026-10-17 | Resuelta **DA-1**: la base viva **no se cifra** en la v1, por decisión del responsable. El respaldo sí sigue cifrado con la llave del consultorio | `T1.18` reescrita como tarea de honestidad documental y de no cerrar la puerta; consecuencia de seguridad aceptada y registrada en §12 |
| 2026-10-17 | Resuelta **DA-4**: **sin llave del consultorio y sin cifrado** en la v1, por decisión del responsable. Se retira el cifrado del respaldo que `T8.2` exigía | §4 y §12 actualizadas; `T8.2`, `T8.6` y `T8.7` reescritas; `T1.29` pasa a **rescate por presencia física**, sin secreto y con registro imborrable; nueva `T8.13`. Consecuencia aceptada: la protección del respaldo es la custodia física, no la criptografía |
| 2026-10-17 | Construido el **Segundo Cerebro** en Obsidian: bóveda con 18 notas, 111 wikilinks verificados sin enlaces rotos, y la regla de no duplicación escrita en la nota raíz | Bóveda `Segundo_Cerebro`: proyecto, dominio, legal, arquitectura, decisiones y bitácora. La bóveda enlaza la hoja de ruta y los ADR, nunca los copia |
| 2026-10-17 | Sincronizada la bóveda con DA-1 y DA-4: 20 notas, 123 wikilinks, 0 roto. Nueva nota "Sin llave del consultorio" | **Deuda conocida y registrada:** `docs/adr/0016-llave-consultorio.md`, `docs/adr/0021-sin-cifrado-de-la-base-viva.md` y el `README.md` **todavía afirman que el respaldo va cifrado**. Se corrigen en `T8.13`. Entre tanto la bóveda marca el ADR `0016` como "sin efecto en la v1" |
| 2026-10-17 | `T1.1` — modelo de usuario y hash de contraseñas | `internal/auth/password.go` con argon2id (memoria 64 MiB, 1 iteración, paralelismo 4, clave de 32 bytes, sal de 16), formato PHC y comparación en tiempo constante; `Create`, `Authenticate`, `Update`, `Disable` y `Enable` en `internal/auth/user.go`; la contraseña nunca se guarda, se registra ni aparece en un error |
| 2026-10-17 | `T1.2` — registro de permisos | `internal/permissions`: cada módulo declara sus capacidades al arrancar (`auth.Capabilities`, `permissions.Capabilities`) y `main` compone el registro; una pantalla nueva no obliga a tocar el código de permisos |
| 2026-10-17 | `T1.3` — roles como datos | `migrations/0002_permissions.sql` con `role_permissions`; `ListRoles` para asignarlos y mostrarlos; no existe ningún `if rol == "admin"` en el código |
| 2026-10-17 | `T1.4` — superadministrador | La bandera otorga todos los permisos registrados, incluidos los declarados después; no se enumeran uno por uno |
| 2026-10-17 | `T1.5` — excepciones individuales | `user_permission_overrides` con efecto permitir/denegar, otorgado por, fecha y motivo |
| 2026-10-17 | `T1.6` — permiso efectivo | Rol ∪ concedidas − denegadas, con la denegación explícita ganando. La primera versión resolvía solo por rol: las pruebas de denegación observaron RED y luego pasaron en verde |
| 2026-10-17 | `T1.7` — denegación por defecto | `authGuard` es el único punto de control por petición; ninguna ruta se registra fuera de él. Al desactivar la comprobación, la prueba de denegación por defecto observó RED (200 en lugar de 403) |
| 2026-10-17 | `T1.8` — sesiones | `migrations/0003_sessions.sql`; se guarda el SHA-256 del testigo y no el testigo; expiración, cierre, último uso y cookie `HttpOnly` y `SameSite=Lax` |
| 2026-10-17 | `T1.9` — escritor de auditoría | `internal/audit`: actor, acción, entidad, detalles, hashes antes/después y marca de tiempo puesta por el servidor. La escritura ocurre dentro de la transacción del cambio: usar el grupo de conexiones con la transacción abierta bloqueaba la base de un solo escritor |
| 2026-10-17 | `T1.11` — auditoría de permisos | Cada concesión y cada revocación queda registrada con su actor, su momento y el estado anterior y posterior |
| 2026-10-17 | `T1.16` — último superadministrador | Desactivar al último superadministrador activo falla con 409. La prueba observó RED antes de la guarda |
| 2026-10-17 | `T1.17` — interfaz de sesión y usuarios | Pantalla de arranque inicial, inicio de sesión, listado y alta de usuarios, activar y desactivar, y excepciones individuales, en HTML, CSS y JavaScript sin dependencias ni paso de compilación |
| 2026-10-17 | `T1.25` — bitácora solo de inserción | Disparadores de la base que rechazan `UPDATE` y `DELETE` sobre `audit_log`; prueba negativa observada en rojo y luego en verde |
| 2026-10-17 | `T1.26` — acciones del administrador | El alta, la edición, la desactivación y los cambios de permisos quedan en la bitácora con el actor que los hizo |
| 2026-10-17 | `T1.30` — arranque inicial | Sin usuarios, el servidor solo atiende la salud, lo estático y el arranque; el resto responde 409. Verificado contra el binario real: arranque 201 con los seis permisos del superadministrador |
| 2026-10-17 | **Tanda 1 de la Fase 1 completada** | `go run ./cmd/devtool`, `go build ./...`, `CGO_ENABLED=0` y cruce a `linux/amd64` en verde; arranque real con `/healthz` 200, arranque inicial 201, login inválido 401, cierre 204 y rastro de auditoría sin contraseñas. Queda pendiente la segunda tanda (`T1.10`, `T1.12`–`T1.15`, `T1.18`–`T1.24`, `T1.27`–`T1.29`) |
| 2026-10-17 | `T1.10` — lecturas auditadas | `audit.Writer.RecordRead` deriva la acción del tipo de entidad y deja el mecanismo listo. Contrato fijado en el comentario y en la prueba: abrir una historia se registra contra el **paciente** (`patient.read`), con el identificador de la historia en el detalle, para que la consulta por paciente siga siendo una sola búsqueda indexada. El módulo clínico lo invocará en la fase 3 |
| 2026-10-17 | `T1.12` — navegación dirigida por permisos | El servidor devuelve en `/api/me` los módulos visibles según el permiso efectivo; la interfaz arma las pestañas con esa lista. Verificado en el binario real: la secretaría ve dos pestañas y el dueño ocho |
| 2026-10-17 | `T1.13` — editor de roles | Pantalla agrupada por módulo, con casillas por permiso y alta desde una plantilla. Verificado en el navegador: rol Secretaría creado desde su preset y editado con `PUT` 200 |
| 2026-10-17 | `T1.14` — origen del permiso efectivo | La tabla de permisos efectivos muestra el origen de cada uno: rol, excepción, ambos o denegación explícita |
| 2026-10-17 | `T1.15` — excepciones redundantes o contradictorias | `EffectiveDetailed` y `OverrideIssues` marcan la excepción que repite el rol o la que lo contradice; la pantalla las muestra como avisos de configuración |
| 2026-10-17 | `T1.19` — credenciales de persona y claves de máquina | `auth.PersonCredential` y `auth.MachineKey` son tipos distintos; el camino de identidad solo acepta el primero. Prueba de compilación de firmas, prueba de reflexión sobre los servicios y prueba de ejecución de que una clave de máquina no autentica. Decisión en el ADR 0020 |
| 2026-10-17 | `T1.20` — bloqueo y cambio rápido con PIN | `sessions.locked_at`, PIN con hash y límite de intentos. Bloqueada, la sesión responde 423 salvo para desbloquear y cambiar de usuario. Verificado en el binario real: 423 en operaciones y 200 en `/api/me`; cambio de dueña a secretaría con PIN sin escribir la contraseña |
| 2026-10-17 | `T1.21` — nombre de usuario único | Un nombre de usuario deshabilitado sigue reservado: reutilizarlo responde 409. Prueba `TestUsernameCannotBeReusedAfterDisable` |
| 2026-10-17 | `T1.22` — roles por plantilla | Los presets del producto se clonan en un rol nuevo; el alta desde plantilla creó Secretaría con sus cinco permisos |
| 2026-10-17 | `T1.23` — administración en dos niveles | La vista simple lista roles y personas; la matriz avanzada se abre bajo demanda al editar un rol o una excepción |
| 2026-10-17 | `T1.24` — consulta de accesos por paciente | `GET /api/clinical/records/{patient}/access` con permiso propio `audit.patient_access` y prueba que lista solo las lecturas de ese paciente, con su actor. Verificado 403 sin el permiso y 200 con él |
| 2026-10-17 | `T1.27` — auditoría por usuario y rango de fechas | La consulta acepta `actor_id`, `since` y `until`; una fecha sin hora cubre el día completo en la zona del equipo. Prueba con eventos sembrados —observada en rojo sin el filtro— y campos en la pantalla |
| 2026-10-17 | `T1.28` — salida masiva de datos | La exportación exige `data.export` (403 sin él), se audita como `audit.export` con BOM y sin el contenido exportado, y `backup.run` queda declarado para el respaldo de la fase 8 |
| 2026-10-17 | **Tanda 2 de la Fase 1 completada** | `go run ./cmd/devtool`, `go build ./...`, `CGO_ENABLED=0` y cruce a `linux/amd64` en verde. Recorrido real del demostrable: secretaría con dos pestañas y 403 en `/api/users`, `/api/roles`, `/api/audit` y `/api/clinical/records/1/access`; concesión de `clinical.records.read` y `audit.patient_access` desde la pantalla y aparición de la pestaña Historia clínica; acceso 200 y resto 403; bitácora con `role.create`, `user.create`, `permission.grant`, `user.pin_set`, `session.lock`, `session.switch` y `audit.export`; exportación CSV 200 con BOM. Siguen abiertas `T1.18` y `T1.29`, fuera de esta tanda |
| 2026-10-17 | `T1.18` — honestidad documental del cifrado en reposo | Decisión escrita en `docs/adr/0021-sin-cifrado-de-la-base-viva.md` (estado aceptada) y en el `README.md` del producto: la base viva no se cifra, el respaldo sí con la llave del consultorio, y se recomienda el cifrado de disco del sistema operativo como medida a cargo del dueño; la puerta queda abierta para añadirlo después |
| 2026-10-17 | `T2.2`, `T2.3`, `T2.4` — campos configurables y especialidades | `migrations/0005_parameterization.sql` con `field_defs` (clave, etiqueta, tipo, opciones, orden, obligatorio, `disabled_at`) y `specialties` sembradas (medicina activa, odontología inactiva). Paquetes `internal/fields` y `internal/catalog`; módulo `catalog` con `catalog.read` y `catalog.manage`, y permisos de pacientes `patients.import`, `patients.data_authorization` y `patients.third_party`. Prueba que observó RED (build sin implementación) y luego verde: crear, clave única, clave reservada, reordenar, deshabilitar conserva la fila, codificación de valores en JSON; prueba propia de que el driver puro expone `json_extract`, `json_each` y `json_object` |
| 2026-10-17 | `T2.1`, `T2.5` — padrón administrativo del paciente | `migrations/0006_patients.sql` con columnas administrativas mutables, columna JSON `field_values` e índice único parcial sobre `document_number` no vacío. `internal/patients` con alta, edición, lectura, búsqueda por nombre, documento y valores de campos configurables, y deshabilitar en lugar de eliminar. Prueba negativa obligatoria `TestDisableFieldPreservesPatientValue`: observó RED antes de conservar los valores de los campos deshabilitados |
| 2026-10-17 | `T2.7`, `T2.8` — autorizaciones como prueba legal | `migrations/0007_patient_authorizations.sql` con `data_authorizations` y `third_party_authorizations` (versión del texto aceptado, texto completo, hash, medio de captura, fecha de aceptación, quién y cuándo) y tablas de revocación aparte. Disparadores que rechazan `UPDATE` y `DELETE` sobre las cuatro tablas. Prueba negativa obligatoria `TestDataAuthorizationCannotBeUpdatedOrDeleted`: la base rechaza editar y borrar; revocar conserva el original y lo excluye de la vigente |
| 2026-10-17 | `T2.9` — importación desde planilla | `internal/patients/import.go`: lee CSV con BOM y separador coma o punto y coma, mapea encabezados conocidos y columnas extra a los campos configurados, y previsualiza con motivos de rechazo sin escribir. La confirmación vuelve a comprobar duplicados contra el padrón. Prueba negativa obligatoria `TestConfirmImportDoesNotCreateDuplicate`. **Alcance:** CSV; Excel `.xlsx` (binario) no se incluye en esta tanda |
| 2026-10-17 | `T2.6` — interfaz y API de parametrización y pacientes | `internal/server/patients.go` con las rutas `/api/patients*` y `/api/catalog/*` detrás de `authGuard`; pantallas de pacientes, ficha con campos configurables, autorizaciones y planilla en `web/app.js`. Prueba negativa obligatoria `TestPatientEndpointsRequirePermission` (403 sin permiso) |
| 2026-10-17 | **Fase 2 completada** (T2.1–T2.9) en seis unidades de trabajo | `go run ./cmd/devtool`, `go build ./...`, `CGO_ENABLED=0` y cruce a `linux/amd64` en verde. Recorrido real del demostrable en el binario: crear el campo "segundo teléfono" (201), usarlo en un paciente (201), deshabilitarlo (200), editar la ficha sin el campo (200) y comprobar que el dato sobrevive al recargar la ficha; autorización de datos registrada (201, con hash) y revocada (200); usuario sin permiso recibe 403 en pacientes |
| 2026-10-18 | `T3.7` — pruebas negativas completas sobre registros firmados | Dos unidades de trabajo adicionales que cierran `T3.7`. `bbf68bb test(migrations)`: `migrations/0010_clinical_no_replace.sql` rechaza el reemplazo por inserción con disparador `BEFORE INSERT RAISE(ABORT, ...)` y prueba obligatoria `TestClinicalRecordCannotBeReplacedByInsert`; `internal/migrations_test.go` comprueba que el guard se cablea en el arranque contra el patrón embebido (`TestNoReplaceGuardIsWiredAtStartup`). `b5c185e feat(web)`: la vista de línea de tiempo muestra original y aclaración juntos, y añade pruebas negativas de servicio e HTTP — editar un registro firmado o volver a firmarlo con otro hash devuelve error. Verificación: `go build ./...` en verde; `go test ./migrations/... ./internal/clinical/... ./internal/server/...` todas pasan |
| 2026-10-18 | `T3.9` — encadenamiento por hash sobre registros clínicos y de auditoría | Al firmar se sellan `chain_seq`, `prev_hash` y `entry_hash` en la misma transacción que la firma (`internal/clinical/service.go`), con `VerifyIntegrity` que recalcula la huella canónica y el enlace. Cada evento de la bitácora se sella con su `entry_hash` y enlaza con el anterior (`internal/audit/audit.go`), con `Reader.VerifyChain` que devuelve `ErrChainBroken` en la primera fila alterada. Pruebas negativas que quitan el disparador de inmutabilidad para simular de verdad una edición por fuera de la app. Verificación: `go build ./...`, `CGO_ENABLED=0` y `go test ./...` en verde. **Pendiente:** cablear los verificadores al arranque o a un endpoint; hoy existen y están probados pero nadie los invoca en runtime, así que la detección todavía no es operativa. |
| 2026-10-18 | **Tanda 1 completada** (`T3.1`–`T3.7`, `T3.9`) | Núcleo inmutable cerrado: modelo de atención aditivo con marca del servidor, rechazo a nivel de base de `UPDATE`/`DELETE`, ciclo de firma, corrección aditiva con estructura forzada, vista de línea de tiempo y encadenamiento por hash sobre registros clínicos y de auditoría. Verificación: `go build ./...`, `CGO_ENABLED=0` y `go test ./...` en verde. Sigue la **Tanda 2**: `T3.8` y `T3.10`–`T3.13`
| 2026-10-18 | `T3.9` — verificación de integridad operativa (arranque y endpoint) | Se cierra el pendiente de `T3.9`: los verificadores dejan de ser código muerto. `clinical.Service.VerifyAllIntegrity` recorre todos los registros sellados (huella y enlace, con los originales resueltos en un mapa); el cálculo se comparte con `VerifyIntegrity` por medio de `verifySealed`. Al arrancar, `verifyIntegrity` en `cmd/app/main.go` verifica la bitácora (`Reader.VerifyChain`) y los registros clínicos; **no aborta el arranque a propósito** —un consultorio no puede quedar inutilizable por una edición externa— y deja la advertencia en el log. Y `GET /api/audit/verify` (permiso `audit.read`) devuelve el reporte a demanda: `{ok, clinical_checked, error}`. Pruebas: `TestVerifyAllIntegrityAcceptsCleanChain` y `TestVerifyAllIntegrityDetectsOutOfAppEdit` (servicio); `TestAuditVerifyRequiresAuditPermission` y `TestAuditVerifyReportsCleanAndDetectsTampering` (HTTP, con edición simulada quitando el disparador). Verificación: `go test ./...` en verde |
| 2026-10-18 | `T3.10` — alergias del paciente, a nivel de la historia | `migrations/0011_patient_allergies.sql` con `patient_allergies` (sustancia, reacción, notas, quién y cuándo) y `patient_allergy_resolutions` en tabla aparte, con disparadores que rechazan `UPDATE`/`DELETE` sobre ambas. `internal/patients/allergies.go` con `RecordAllergy`, `ResolveAllergy`, `AllergiesForPatient` (historial completo) y `CurrentAllergies` (vigentes), auditadas con el mismo patrón que las autorizaciones. Prueba negativa obligatoria `TestRecordedAllergyCannotBeModifiedOrDeleted`: la base rechaza editar y borrar; resolver conserva el original y lo saca de las vigentes. Verificación: `gofmt`, `go vet`, `go build ./...` y `go test ./...` (sin caché en `internal/patients`) en verde. **Pendiente:** mostrar las alergias destacadas al abrir una atención queda para la capa de producto (web) |
| 2026-10-18 | `T3.11` — antecedentes y medicación habitual, a nivel de la historia | `migrations/0012_patient_history.sql` con `patient_history` en una sola tabla discriminada (`category`: `personal`, `familiar`, `quirurgico`, `medicacion`; `description`, `detail`) y `patient_history_resolutions` en tabla aparte, con disparadores que rechazan `UPDATE`/`DELETE` sobre ambas. `internal/patients/history.go` con `RecordHistory`, `ResolveHistory`, `HistoryForPatient` (historial completo) y `CurrentHistory` (vigentes), auditadas con el mismo patrón que las alergias. Prueba negativa obligatoria `TestRecordedHistoryCannotBeModifiedOrDeleted`: la base rechaza editar y borrar; resolver conserva el original y lo saca de los vigentes. Verificación: `gofmt`, `go vet`, `go build ./...` y `go test ./...` (sin caché en `internal/patients`) en verde. **Pendiente:** destacar los antecedentes al abrir la historia queda para la capa de producto (web) |
| 2026-10-18 | `T3.12` — adjuntos de la atención | `migrations/0013_record_attachments.sql` con `record_attachments` (vinculada a la atención y, por herencia, al paciente) append-only con disparadores que rechazan `UPDATE`/`DELETE`. `internal/clinical/attachments.go` con `AttachmentService` (servicio aparte para no alterar `clinical.Service`): el contenido vive en disco direccionado por su SHA-256 bajo `<datos>/attachments/`, escrito de forma atómica (temporal + `Sync` + renombre) y deduplicado por contenido; tope de 25 MiB. `Attach`, `AttachmentsForRecord`, `AttachmentByID` y `Open`, auditados como `record.attachment.add`. Prueba negativa obligatoria `TestAttachmentsAreImmutable`: la base rechaza editar y borrar el adjunto. Verificación: `gofmt`, `go vet`, `go build ./...` y `go test ./...` (sin caché en `internal/clinical`) en verde. **Pendiente:** carga y descarga por HTTP y la vista en la interface quedan para la capa de producto (web) |
| 2026-10-18 | `T3.13` — estructura explícita de la atención, con una plantilla por especialidad | `migrations/0014_encounter_templates.sql` con `encounter_templates` (una por especialidad, atada al catálogo `specialties`) y `encounter_template_fields` (secciones ordenadas: clave estable, etiqueta, tipo, opciones), sembrando las cuatro secciones base (motivo de consulta, hallazgos, diagnóstico, plan) para medicina y odontología. `internal/clinical/templates.go` con `TemplateService` (servicio aparte, sin tocar `clinical.Service`): `TemplateForSpecialty`, `ListTemplates` y `SetTemplateFields` (reemplazo transaccional validado y auditado como `encounter.template.set`). La estructura es **dato**: agregar o quitar secciones no toca código. No altera el formato del registro clínico firmado, cuyo contenido sigue siendo un texto libre. Verificación: `gofmt`, `go vet`, `go build ./...` y `go test ./...` (sin caché en `internal/clinical`) en verde. **Pendiente:** cargar una atención desde su plantilla y la administración de plantillas por HTTP quedan para la capa de producto (web) |
| 2026-10-18 | `T3.8` — corrección de datos administrativos a solicitud del titular | Capacidad propia `patients.administrative_correction`, separada de `patients.update`; `migrations/0015_patient_administrative_corrections.sql` con `patient_administrative_corrections` y `patient_administrative_correction_changes` append-only, escritas en la misma transacción que la actualización de la ficha; `internal/patients/corrections.go` con `CorrectAdministrativeData` (solo escribe en `patients` y en las dos tablas de corrección, nunca en lo clínico) y `AdministrativeCorrections`; rutas `GET`/`POST /api/patients/{id}/administrative-corrections` detrás de `authGuard`; corregir al mismo valor responde 409. Decisión registrada en `docs/adr/0022-correccion-administrativa.md`. Interfaz: bloque "Rectificación a solicitud del titular" en la ficha (`web/app.js`, `bloqueCorreccionAdministrativa`) con historial (solicitante, motivo, fecha y antes → después) y formulario que solo aparece con la capacidad; el 409 se explica en claro. Verificación: `gofmt -l web` (vacío), `go build ./...`, `go test ./...` y `node --check web/app.js` en verde. **Tanda 2 de la Fase 3 cerrada** (`T3.8`, `T3.10`–`T3.13`) |
| 2026-10-19 | `T4.1`, `T4.2`, `T4.4` — modelo de cita, eventos y servicio de agenda | `migrations/0016_appointments.sql` con `appointments` (paciente, profesional, inicio y fin, estado, notas), `appointment_events` append-only con el actor, la marca de tiempo del servidor, el motivo de lista cerrada y los horarios anterior y nuevo, y el catálogo `appointment_reasons` (`cancel`, `no_show`, `reschedule`). La cita no se borra nunca: cancelar o marcar inasistencia agrega un evento y cambia el estado. `internal/appointments/service.go` con `Create`, `Reschedule`, `Cancel`, `MarkNoShow`, `MarkArrived`, `LinkEncounter`, `Get` y `Events`, todo auditado en la misma transacción. Verificación: 17 pruebas, incluida `TestConcurrentCreatesCannotDoubleBook` (cuatro altas simultáneas al mismo horario, exactamente una gana); diez corridas sin intermitencias. **Aprendizaje:** el chequeo de conflicto debe correr dentro de la transacción con un `queryer`; hacerlo por el grupo de conexiones después del `BeginTx` bloquea para siempre porque la base usa una sola conexión |
| 2026-10-19 | `T4.2`, `T4.3`, `T4.4`, `T4.6` — HTTP de la agenda | `internal/server/appointments.go` con las rutas `GET`/`POST /api/appointments`, `GET /api/appointments/{id}`, `POST /api/appointments/{id}/reschedule`, `/cancel`, `/no-show`, `/arrive`, `/link-encounter`, más `GET /api/appointments/reasons?kind=` y `GET /api/appointments/professionals` (solo cuentas activas). Los nombres del paciente y del profesional se resuelven por JOIN al leer, y el actor de cada evento también, para que la historia de la cita se lea sin el permiso de administración de usuarios. Permisos existentes: `appointments.read` y `appointments.manage`. Verificación: pruebas de servicio y HTTP en verde; conflicto devuelve 409, motivo inválido 422 |
| 2026-10-19 | `T4.3`, `T4.5`, `T4.6` — interfaz de agenda | `web/app.js` con la pestaña Agenda ya existente: vista de día y de semana (lunes a domingo, límites en la zona del equipo), filtro por profesional, alta de cita con paciente, hora, duración y notas, y acciones por cita: reprogramar, cancelar con motivo cerrado y explicación opcional, inasistencia, llegada, enlace con una atención sin cita y consulta de la línea de tiempo con actor, momento y motivo. Estados visibles en el color de la tarjeta. Verificación contra el binario real con el navegador: alta 09:00, cancelación con "Error de agenda" y su rastro en la historia, llegada y enlace con la atención (la cita pasa a Atendida), vista de semana y filtro por profesional, sin errores de consola. `gofmt`, `go vet`, `go test ./...`, `node --check web/app.js` y cruce a `linux/amd64` en verde; captura en `.playwright-mcp/agenda-dia.png`. **Fase 4 cerrada** |
| 2026-10-19 | Cadena de auditoría: la escritura suelta se hace en transacción | Al verificar el rescate contra la base de demostración, `GET /api/audit/verify` denunció una alteración en la fila 6. No era una edición externa: las filas 5 y 6 (y 9 y 10) compartían `prev_hash`, una bifurcación real. `Writer.Record` leía la última huella e insertaba en dos sentencias; con una sola conexión, dos goroutines podían leer la misma anterior. Ahora cada inserción suelta abre su propia transacción, que sostiene la conexión desde la lectura hasta el commit; `RecordTx` no cambia. Prueba de regresión `TestConcurrentRecordsKeepTheChainLinear` (8 escritores × 4 eventos): antes, 11 bifurcaciones; después, cero y `VerifyChain` en verde. Decisión en `docs/adr/0025-auditoria-en-transaccion.md`. **La base de demostración conserva la bifurcación vieja**: la bitácora es append-only y no se repara editándola; las bases nuevas y las filas posteriores quedan lineales |
| 2026-10-19 | `T1.29` — rescate del administrador por presencia física | Subcomando `rescate-admin` en el mismo binario (`cmd/app/recovery.go`), que corre con el servidor detenido y sin arrancarlo. Reglas: con un solo superadministrador activo lo rescata; con varios exige `-usuario`; sin ninguno falla. Pide escribir el nombre de usuario para confirmar y la contraseña nueva dos veces (sin eco cuando hay terminal; por entrada estándar cuando está redirigida). `internal/auth/recovery.go` fija el hash, borra el PIN, cierra las sesiones abiertas y escribe `admin.recover` con `actor_id` NULL en la misma transacción; el detalle guarda método, máquina, usuario y sesiones cerradas, nunca la contraseña. La fila entra en la cadena de hashes y la tabla sigue rechazando `UPDATE`/`DELETE`. Procedimiento en el `README.md`; decisión en `docs/adr/0024-rescate-del-administrador.md`. Verificación contra el binario real sobre una base nueva: arranque inicial 201, rescate exitoso, contraseña vieja 401, nueva 200, `verify` con `{"ok":true}` y `admin.recover` visible en la bitácora con actor vacío. **Fase 1 cerrada** (`T1.1`–`T1.30`) |
| 2026-10-19 | `T5.1`, `T5.2` — catálogo de tipos y plantillas versionadas | `migrations/0017_documents.sql` con `document_types` (nombre, código inmutable por disparador, prefijo, exige paciente, orden, activo), una plantilla por tipo y `document_template_versions` append-only (`UNIQUE(template_id, version)`, `body_hash` SHA-256, nota del cambio, quién y cuándo). Tipos sembrados sin cuerpo: receta (REC), consentimiento informado (CON) y aviso de privacidad (AVP). `internal/documents/service.go` con `ListTypes`, `EnabledTypes`, `CreateType`, `SetTypeEnabled`, `TemplateHistory`, `CurrentVersion` y `PublishVersion`, auditados como `document.type.create|enable|disable` y `document.template.publish`. `internal/server/documents.go` expone `/api/document-types` y `/api/document-templates/{code}/versions`. Nuevo módulo `documents` con `documents.read`, `documents.manage` y `documents.issue`; preset `professional` recibe read e issue y `secretary` read. Prueba de concurrencia: ocho publicaciones simultáneas producen versiones correlativas y `VerifyChain` en verde. Decisión en `docs/adr/0026-documentos-versionados.md`. Verificación: `gofmt`, `go vet` y `go test ./...` en verde |
| 2026-10-19 | `T5.1`, `T5.2` — interfaz de documentos | `web/app.js` con la pestaña Documentos: tabla de tipos con alta y activar/desactivar, y editor de plantilla por tipo con versión vigente (título, autor, fecha y hash), formulario de publicación que prellena la versión vigente y historial completo con "Ver esta versión". Estilos en `web/style.css`. Verificación contra el binario real sobre una base nueva (8096): tipo "Incapacidad" creado (INC), receta publicada como v1, corregida como v2 y la v1 consultada desde el historial **sin la línea agregada después**, con hashes distintos; sin errores de consola; captura en `.playwright-mcp/documentos-plantillas.png`. La base de demostración (8093) se relanzó con el binario nuevo y ya sirve el catálogo. `node --check`, `gofmt`, `go vet` y `go test ./...` en verde
| 2026-10-19 | `T5.3`, `T5.4` — emisión, numeración y PDF | `migrations/0018_issued_documents.sql` con `issued_documents` append-only por disparadores: tipo, paciente opcional, `sequence`, `number UNIQUE`, título y cuerpo **ya resueltos**, nombre y documento del paciente congelados, `content_hash`, versión de plantilla y hash de su cuerpo, `pdf_sha256`/`pdf_size`, emisor y momento. `internal/documents/issue.go` con `IssuingService` (`Issue`, `Get`, `List`, `PDF`): lee la versión vigente dentro de la transacción, numera con `MAX(sequence)+1` por tipo (`REC-000001`), resuelve `{{clave}}` (builtins: paciente, paciente_documento, fecha, numero, profesional, tipo), rechaza marcadores faltantes o mal escritos sin dejar fila, calcula una huella canónica y escribe el PDF de forma atómica y direccionada por contenido en `<datos>/documents/<sha>.pdf`; al descargar re-verifica el SHA-256. `internal/documents/pdf.go` con `FPDFRenderer` sobre `github.com/go-pdf/fpdf` v0.9.0 (Go puro, compila con `CGO_ENABLED=0`). `internal/server/issued_documents.go` expone `POST /api/documents` (`documents.issue`), `GET /api/documents?patient_id=`, `GET /api/documents/{id}` y `/pdf` (`documents.read`), auditando `patient.read` al abrir datos de un paciente. Decisión en `docs/adr/0027-emision-de-documentos.md`. Pruebas: marcadores y huella, faltantes, tipo desactivado, inmutabilidad por disparador, publicar v2 no altera lo emitido, ocho emisiones concurrentes con números correlativos y detección de edición externa del PDF. `gofmt`, `go vet`, `go test ./...` y `node --check` en verde |
| 2026-10-19 | `T5.3`, `T5.4` — interfaz de emisión y verificación real | `web/app.js`: panel "Emitir documento" con los tipos que ya tienen plantilla y están activos, búsqueda y elección de paciente, campos generados a partir de los marcadores propios de la versión vigente, y tarjeta del documento emitido con número, paciente, cuerpo resuelto, huella, versión de plantilla y enlace al PDF; panel "Documentos emitidos" con número, tipo, paciente, fecha, versión y acciones Ver/PDF. Publicar una versión o activar/desactivar un tipo vuelve a pintar la sección para que la emisión vea el estado vigente. Estilos en `web/style.css`. Verificación contra el binario real sobre una base nueva (8097): receta v1 emitida como `REC-000001` con paciente, fecha y profesional resueltos; PDF `%PDF-1.3` de 1918 bytes, tipo `application/pdf`, `Content-Disposition: REC-000001.pdf` y texto extraíble con acentos; publicada la v2 con "Duración", el documento 1 conserva título, cuerpo, huella y versión 1, y la emisión siguiente usa v2 y sale `REC-000002`; sin errores de JavaScript (solo el 404 de `favicon.ico` que ya existía); captura en `.playwright-mcp/documentos-emision.png`. `node --check`, `gofmt`, `go vet` y `go test ./...` en verde |
| 2026-10-19 | `T5.5` — consentimiento adjunto a la atención | `migrations/0019_issued_document_attachments.sql` agrega `record_attachments.issued_document_id` con índice único parcial; `internal/clinical/attachments.go` gana `AttachDocumentTx`, que registra el PDF dentro de la transacción del emisor, lo copia al almacén de la historia y audita `record.attachment.add`; `internal/documents/issue.go` acepta `record_id`, hereda el paciente de la atención (y rechaza discordancia), y expone el puerto `RecordAttacher`; `POST /api/documents` y los JSON incluyen `record_id` y `document_id`. La interfaz ofrece las atenciones del paciente al emitir y avisa cuando el PDF queda adjunto. Decisión en `docs/adr/0028-consentimiento-en-la-historia.md`. Verificación contra el binario real sobre base nueva (8098): consentimiento `CON-000001` emitido solo con `record_id`, paciente heredado, adjunto `CON-000001.pdf` con el mismo SHA-256 del PDF, descarga `%PDF-1.3` y texto con acentos; desde la interfaz se emitió `CON-000003` a la misma atención y la historia mostró los tres adjuntos, con `document_id` correcto; `audit/verify` en verde con `document.issue` y `record.attachment.add` en la misma transacción. `gofmt`, `go vet`, `go test ./...`, `node --check` y cruce `linux/amd64` en verde; captura en `.playwright-mcp/t55-consentimiento-adjunto.png` |
| 2026-10-19 | `T5.6` - aviso de documentos emitidos en la aclaración | `IssuingService.ForRecords` resuelve en una sola consulta los documentos adjuntos a las atenciones corregidas; `POST .../corrections`, la relectura del registro y la línea de tiempo incluyen `affected_documents`, solo si el usuario tiene `documents.read`. La nota aclaratoria muestra el aviso con número y tipo de cada documento y recuerda que no cambia: si la corrección toca sus datos, hay que emitir uno nuevo. Decisión en `docs/adr/0029-aviso-de-documentos-en-la-aclaracion.md`. Verificación contra el binario real sobre base nueva (8099): consentimiento `CON-000001` adjunto a la atención, dos aclaraciones (una anterior y una posterior a la emisión) informan el documento al crear y al releer, y la interfaz muestra el aviso en ambas; sin errores de consola nuevos. `gofmt`, `go vet`, `go test ./...`, `node --check` y cruce `linux/amd64` en verde; captura en `.playwright-mcp/t56-aviso-aclaracion-documentos.png` |
| 2026-10-20 | `T5.7` — aviso de privacidad entregado con constancia | `migrations/0021_privacy_notice_deliveries.sql` con `privacy_notice_deliveries` append-only por disparadores: paciente, versión de plantilla entregada con `template_version_id`, `template_version`, título, cuerpo completo y `body_hash`, a quién se entregó (`recipient_name`, `recipient_document`), calidad (`titular`/`representante`), medio (`papel`/`digital_firmado`/`en_pantalla`), notas, quién la entregó y momento del servidor. `internal/documents/deliveries.go` con `DeliveryService.RecordPrivacyNoticeDelivery`, que lee la versión vigente del AVP dentro de la transacción, congela su contenido y audita `patient.privacy_notice.deliver`; sin versión publicada devuelve `ErrPrivacyNoticeNotPublished` (409). Nueva capacidad `documents.deliver` en los presets `professional` y `secretary`; leer exige `documents.read`. Rutas `POST`/`GET /api/patients/{id}/privacy-notice-deliveries`. La interfaz, dentro del panel de Autorizaciones, muestra la versión vigente con su texto, permite registrar la entrega y lista las constancias con versión, fecha, medio y huella. Decisión en `docs/adr/0031-entrega-del-aviso-de-privacidad.md`. Pruebas: congelamiento de la v1 y uso de la v2 tras publicar, falta de versión publicada, validaciones, inmutabilidad por disparador, auditoría, permiso positivo de secretaría y negativo de solo lectura. `gofmt`, `go vet`, `go test ./...`, `node --check` y cruce `linux/amd64` en verde. Verificación contra el binario real sobre base nueva (9101): AVP v1 publicada, paciente Juana Pérez creado y entrega en papel registrada (201) con versión 1, huella de 64 hex, acentos correctos y `audit/verify` en verde; desde la interfaz se registró una segunda entrega en pantalla y la lista quedó en 2; sobre una base nueva sin aviso publicado, la entrega devuelve 409 con mensaje legible y no deja filas. Captura en `.playwright-mcp/t57-aviso-privacidad-dark.png` |
| 2026-10-20 | `T4.7` — disponibilidad del profesional | `migrations/0020_availability_blocks.sql` con `availability_blocks` (ventana concreta por profesional, notas, quién la creó y cuándo, cierre con `cancelled_by`/`cancelled_at`) y disparadores que rechazan el borrado y la edición de la ventana. `internal/appointments/service.go` gana `Availability`, `CreateAvailability`, `CancelAvailability` y `checkAvailability`, que se exige dentro de la transacción de `Create` y `Reschedule`; un bloque con citas vivas no se cierra, dos bloques abiertos no se superponen y solo el propio profesional habilita/cierra su agenda. Nueva capacidad `appointments.availability` en el preset `professional`; rutas `GET`/`POST /api/appointments/availability` y `POST .../{id}/cancel`. La pestaña Agenda muestra la banda de disponibilidad, el panel "Habilitar agenda" y el botón de cierre. Decisión en `docs/adr/0030-disponibilidad-del-profesional.md`. Verificación en esta tanda: `gofmt`, `go vet`, `go test ./...`, `node --check` y cruce `linux/amd64` en verde. En la sesión previa se verificó contra el binario real: alta fuera de bloque devuelve 409 con mensaje legible, alta dentro del bloque 201, vista de semana sin scroll horizontal y la llegada pinta la tarjeta en verde. En esta sesión el binario no se pudo relanzar porque el entorno bloquea el bind de puertos TCP |
| 2026-10-20 | `T5.8` - copia de la historia clínica con constancia | `migrations/0022_history_deliveries.sql` con `history_deliveries` append-only: paciente con identidad congelada, alcance (`total`/`parcial`) con período, conteos de registros y adjuntos, `records_hash` y `content_sha256` (64 hex) con el tamaño del archivo, receptor con calidad, medio, notas, quién entregó y momento del servidor. `internal/historycopy` arma un ZIP con `historia-clinica.pdf` (portada, antecedentes, alergias, atenciones y aclaraciones) y los adjuntos, lo escribe direccionado por su SHA-256 y deduplica copias idénticas; `OpenFile` recalcula la huella antes de servir y rechaza un archivo alterado. `selectRecords` incluye solo registros firmados y cierra los pares original/aclaración dentro del período. Nueva capacidad `clinical.records.export` en el preset `professional` (no en secretaría); listar exige `clinical.records.read`. Rutas `POST`/`GET /api/patients/{id}/history-deliveries` y `GET /api/history-deliveries/{id}/file`; auditoría `patient.clinical_history.deliver` y `.download`. La interfaz, dentro del panel de Autorizaciones, permite elegir alcance y período, registrar la entrega y descargar el ZIP de cada constancia. Decisión en `docs/adr/0032-entrega-de-copia-de-la-historia-clinica.md`. Pruebas: filtrado y cierre de pares, armado del ZIP y del PDF, hashes, inmutabilidad por disparador, congelamiento de la identidad, período sin registros, validaciones, permiso positivo y negativo, y descarga HTTP. `gofmt`, `go vet`, `go test ./...`, `node --check` y cruce `linux/amd64` en verde |
| 2026-10-21 | **Fase 8 completada** (`T8.1`–`T8.13`) — respaldo, restauración y promoción | `internal/backup` con instantánea consistente (base más documentos, WAL incluido, manifiesto con SHA-256 por archivo), verificación, restauración y copia a destino externo; `internal/server/backup.go` expone respaldo a demanda, listado, estimación de crecimiento, prueba de restauración con cadencia de 30 días y configuración de la copia externa; `cmd/app/recovery.go` agrega `restore`, `promote` y `cleanup`. La restauración no se ejecuta por HTTP: `POST /api/restore` responde `requires_manual_shutdown` con las instrucciones, porque la base tiene que estar cerrada. El archivado clínico es "mover, nunca purgar": `migrations/0027_clinical_archive.sql` agrega `archived_at`, `archived_by` y `archive_reason` con disparadores que impiden desarchivar, y la recuperación crea una atención nueva. Los adjuntos se redimensionan y comprimen al guardarlos (`internal/clinical/attachments.go`). La limpieza (`internal/cleanup`) purga sesiones y archivos temporales, **nunca** la bitácora. `docs/adr/0033-respaldos-sin-cifrado.md` sucede al `0016` y corrige el `README.md`. Verificación: `gofmt`, `go vet` y `go test ./...` en verde, incluida la prueba negativa que recorre todas las mutaciones de servicios sobre registros firmados |
| 2026-10-21 | **Fase 9 parcial**: `T9.1`–`T9.4` y `T9.9` — instalador, servicio y asistente | `installer/consultorios.iss` (Inno Setup 6, español, `PrivilegesRequired=admin`, detección de instalación previa que ofrece conservar o borrar los datos, tareas opcionales de servicio y firewall); `service_install.bat` y `service_uninstall.bat` sobre `sc.exe` con inicio automático y reinicio a 1, 5 y 10 minutos; `firewall_add.ps1` y `firewall_remove.ps1` para el puerto 8080; `installer/info_before.txt` advirtiendo que el respaldo no va cifrado. El asistente de primer arranque (`T9.3`) quedó dentro de la SPA: `web/index.html` con los tres pasos y `web/app.js` con la lógica, enviando `mode`, `profile`, `full_name`, `username` y `password` o, en modo cliente, `server_address` y `server_key`. **Pendiente:** compilar el `.exe` y probarlo en un Windows limpio, la tubería de Linux (`T9.5`), la ayuda dentro de la aplicación (`T9.6`), la actualización con respaldo previo y vuelta atrás (`T9.7`), el aviso de versión nueva (`T9.8`) y el canal de videos (`T9.10`–`T9.12`) |
| 2026-10-21 | Reparación del frontend: sintaxis de `app.js` y 917 declaraciones CSS | `web/app.js` tenía un `);` suelto en `enviarArchivo` desde el commit `9100cc2`, así que **ningún navegador podía ejecutar la SPA**; `node --check` lo detecta y ahora queda en verde. El mismo commit dejó 917 declaraciones de `web/style.css` terminadas en punto en lugar de punto y coma: el navegador las descartaba en bloque y la interfaz se veía sin estilo. Se restauraron todas y se verificó el balance de llaves (406/406). El asistente de arranque se reescribió como parte de la SPA: antes se inyectaba con `innerHTML`, que no ejecuta los `<script>` del HTML inyectado, pedía un `/first_run.html` que el binario no sirve y enviaba `admin_fullname` donde la API espera `full_name`, de modo que no podía completarse ni en modo servidor ni en modo cliente. Verificación en navegador sobre un servidor de pruebas: pasos 1 → 2 → 3, mensajes de validación, panel final con la clave en modo servidor, y en modo cliente los campos de emparejamiento y el panel "Equipo emparejado"; sin errores de consola. `gofmt`, `go vet`, `go test ./...` y `node --check` en verde |
| 2026-10-21 | **Respaldo vacío corregido y dos módulos conectados** | El respaldo copiaba el `.db` a mano mientras la base vivía en WAL: el ZIP salía de 4 KB sin ninguna tabla y la verificación lo daba por bueno porque comparaba el checksum del archivo consigo mismo. `internal/backup/backup.go` usa ahora `VACUUM INTO`, borra la copia temporal con sus `-wal`/`-shm` y calcula el SHA-256 sobre la copia que viaja en el ZIP; `TestBackupIncludesDataStillInWAL` cubre el caso con la base abierta. `internal/server/backup.go` unifica el nombre del manifiesto en `manifestPathFor`: el listado, la verificación, la restauración y la copia externa buscaban `<id>_manifest.json` cuando el archivo se llama `backup_<id>_manifest.json`. En la SPA, "Historia clínica" pasa a ser el índice de pacientes que abre la misma historia de la ficha, y "Respaldo y datos" gana alta, listado, verificación, estimación de disco e instrucciones de restauración. Verificado en navegador contra el servidor real: respaldo de 24.6 KB con manifiesto, "Verificado" en la tabla y apertura de la historia de un paciente |
| 2026-10-21 | **Medicina general como caso base y especialidades propias** | El caso base del consultorio es la medicina, no la odontología: el asistente de primer arranque ofrece "Médico general" primero y marcado (`web/index.html`), y `applyProfile` cae en `medical` cuando el cuerpo no trae perfil. Como una instalación general no puede quedarse sin sus especialidades, se agrega el alta desde Parametrización: `POST /api/catalog/specialties` con `catalog.Create`, que valida el código (`^[a-z][a-z0-9_]{1,39}$`), rechaza el repetido y crea la especialidad **y** una copia de la plantilla general en la misma transacción, porque una especialidad sin secciones no puede documentar una consulta. `TestCreateSpecialtyStartsWithGeneralTemplate` y `TestCreateSpecialtyRejectsDuplicateAndBadCode` cubren el alta. La SPA suma el formulario con el código derivado del nombre (sin acentos ni signos) y refresca el editor de plantillas. Verificado en el navegador contra el servidor real: "Ginecología y obstetricia" se crea activa con las 4 secciones generales y aparece en el selector de plantillas |
| 2026-10-21 | **Tarjeta de sesión en la barra lateral** | El pie de la barra lateral tenía nombre, estado y tres botones sueltos que se veían amontonados. Pasa a ser una tarjeta con avatar de inicial, nombre y estado de conexión arriba, y las acciones abajo en mosaicos con ícono y etiqueta (`web/style.css`, `web/index.html`, `web/app.js`). En pantallas angostas sube a la barra superior como píldora con los íconos solos y por debajo de 560px queda el avatar con las tres acciones. El indicador de conexión pierde el fondo de pastilla y la insignia de la cola nace oculta, para que una cola vacía no deje un punto rojo permanente. Verificado a 1204px, 860px y 520px |
| 2026-11-18 | **Fase 10 parcial**: `T10.2`, `T10.4` y `T10.6` — reportes de agenda desglosados | El resumen de reportes suma cuatro desgloses sobre el mismo rango: por profesional (citas, atendidas, en sala, canceladas e inasistencias), por motivo de cancelación, por la persona que canceló y por motivo de inasistencia (`internal/server/reports.go`). Los conteos por profesional se ubican por la hora de la cita; los de motivo y de actor, por el sello del evento: una cita agendada en el período puede cancelarse después, y el reporte cuenta la cancelación cuando ocurrió. Se agrega el tipo de exportación `agenda` en CSV, auditado como los demás, y el panel "Detalle de la agenda" en la SPA con su enlace de descarga (`web/app.js`, `web/style.css`). `T10.4` ya estaba implementado en el commit `8f866e2` y queda cubierto por `TestReportSectionsRespectUnderlyingPermissions`. Verificación: `TestReportAgendaDetailByProfessionalReasonAndActor` observó RED (cero filas por profesional) antes de la implementación; `gofmt`, `go vet`, `go test ./...` y `node --check` en verde. **Pendiente en la fase:** `T10.1` (tablero con pacientes atendidos), `T10.3` (pacientes que no volvieron) y el PDF de `T10.5`, del que el CSV ya está |
| 2026-11-18 | **Fase 10 completa**: `T10.1`, `T10.3` y el PDF de `T10.5` | El resumen de reportes gana el tablero del período (`overview`: pacientes atendidos distintos, citas, canceladas e inasistencias, con su tasa sobre el total de citas) y la lista de recuperación (`recall`): pacientes con atención cerrada antes del período y sin ninguna cita no cancelada desde entonces, con teléfono, última atención y días sin volver, ordenados por atención más reciente y recortados a 50 con el total aparte (`internal/server/reports.go`). La exportación acepta `format=csv` (por defecto, sin romper enlaces existentes) y `format=pdf`, dibujado con la misma biblioteca que los documentos clínicos (`internal/server/report_pdf.go`): encabezado del período, tablero en una línea y las tablas de la sección, con pie de página y sin contenido de historias. Las dos exportaciones se auditan como `reports.export` con su formato. La SPA suma el panel "Tablero del período" y "Pacientes para llamar", y cada panel ofrece CSV y PDF (`web/app.js`, `web/style.css`, caché `consultorios-v11`). Verificación: `TestReportOverviewRecallAndPDF` observó RED (el resumen no traía tablero) y quedó en verde; los PDF exportados se abrieron con pypdf y muestran el período, el tablero y las tablas con acentos correctos; contra el servidor real, un paciente atendido ayer y otro el 29/10 aparecen en la lista con 1 y 20 días sin volver. `gofmt`, `go vet`, `go test ./...` y `node --check` en verde |
| 2026-11-18 | **Fase 9**: `T9.2` y `T9.5` — servicio de Windows y compilación para Linux | El error 1053 venía de que el binario era una aplicación de consola: el SCM lo registraba, lo arrancaba y lo mataba al no recibir el protocolo. `cmd/app/service_windows.go` detecta con `svc.IsWindowsService()` que lo lanzó el administrador de servicios y atiende `StartPending`, `Running` con parada y apagado, `Interrogate` y la parada ordenada (espera hasta 15 s al apagado del servidor); fuera de Windows, `service_other.go` deja el mismo binario compilando. Como el servicio corre como SYSTEM, su `%LOCALAPPDATA%` no es el del usuario que instala: los datos pasan a `%ProgramData%\Consultorios\data` en el instalador, en `service_install.bat`, en `start_server.bat` y en el script de actualización, con copia ofrecida desde la ubicación anterior en `InitializeSetup` y permiso de modificación para el grupo Usuarios sobre esa carpeta, porque el control de acceso clínico vive en la aplicación y sin él una cuenta sin privilegios ni siquiera podría arrancar el servidor con el servicio detenido. El registro del servicio va a `servicio.log` dentro del directorio de datos. `build.ps1` compila Windows y Linux con CGO apagado, escribe la versión en `-ldflags` y deja el SHA-256 junto a cada binario. Verificación: un servicio temporal con `dist\consultorios_windows_amd64.exe` pasó de START_PENDING a RUNNING con parada y apagado aceptados, escribió `servicio.log`, escuchó en HTTPS y se detuvo en 3 s con código 0; el servicio se borró y la carpeta de prueba también. `go build` para linux/amd64 produce el binario. `gofmt`, `go vet`, `go test ./...` y `node --check` en verde. **Pendiente en la fase:** `T9.6`, `T9.7`, `T9.8` y el material de soporte (`T9.10`-`T9.12`) |
| 2026-11-18 | **Fase 9**: `T9.7` y `T9.8` — actualización con respaldo previo y aviso de versión | La actualización deja de ser una promesa del instalador. `migrate.Pending` calcula las versiones que faltan sin crear ni tocar nada; el arranque lo consulta y, si hay pendientes, crea un respaldo completo con `backup.Create` y lo verifica con `backup.Verify` antes de migrar. Si el respaldo falla, aborta: la actualización no empieza sin copia de vuelta. `backup.SystemActorID` identifica esos respaldos, que no tienen usuario porque ocurren antes de que exista una sesión. El ejecutor de migraciones pasa de una transacción por archivo a una sola transacción para todas las pendientes: un fallo en la tercera deshace también la primera, y el error incluye la ruta del respaldo y el comando `restore`. El aviso de versión vive en `internal/versioncheck`: compara versiones numéricas (con prepublicación), consulta por defecto el último release del repositorio con timeout de 5 s, guarda el resultado en `system_config` y lo refresca cada 12 h desde una goroutine. Un 404 (todavía sin releases) no es error, y cualquier fallo devuelve el último estado conocido sin romper la pantalla. `GET /api/system/update` requiere sesión y la SPA muestra el aviso arriba del contenido con enlace a la publicación (`web/app.js`, `web/index.html`, `web/style.css`, caché `consultorios-v12`). Verificación: los tests de migración cubren respaldo verificado, base intacta tras fallo y rollback total; los del chequeo cubren comparación de versiones, release disponible, 404, caché vigente y vencida, y URL desactivada; contra el binario en un puerto de prueba, una base nueva registró "30 migración(es) pendiente(s)", "respaldo previo verificado" y "esquema actualizado", y el endpoint devolvió `{"current":"1.0.0","latest":"9.9.9","available":true}`. `gofmt`, `go vet`, `go test ./...` y `node --check` en verde. **Pendiente en la fase:** `T9.6` y el material de soporte (`T9.10`-`T9.12`) |
| 2026-11-18 | **Fase 9**: `T9.6` y `T9.12` — ayuda integrada y aviso de energía | La barra lateral gana el botón Ayuda, que abre en el contenido una guía pensada para el momento en que el servidor no arranca y nada dentro de la aplicación se puede consultar: recomendación de UPS, dónde viven los datos (`C:\ProgramData\Consultorios\data` y qué hay en cada subcarpeta), qué mirar si el servidor no arranca (`servicio.log`, `Get-Service`, `Start-Service`, `services.msc`, el acceso directo como alternativa cuando no hay servicio), el rescate del administrador con `rescate-admin`, la restauración con `restore -backup ... -force` y la advertencia de que reemplaza todo lo posterior al respaldo, la reinstalación que conserva los datos, la actualización con respaldo previo y la comprobación de integridad. Los comandos se muestran completos, con un bloque monoespaciado y desplazamiento horizontal, porque se copian de ahí. El panel de Respaldo y datos suma el aviso de que un respaldo protege de un archivo dañado y no de un corte de luz a mitad de una escritura: para eso hace falta una UPS. Verificación: `TestAyudaCubreLaRecuperacion` comprueba el botón, el contenedor del aviso de versión y que la guía nombre `rescate-admin`, `restore -backup`, la carpeta de datos, la UPS y la consulta de versión; el HTML y el `app.js` servidos por el binario traen el botón y la función. La pantalla no se pudo ver renderizada porque el navegador del entorno está desconectado. `gofmt`, `go vet`, `go test ./...` y `node --check` en verde |
| 2026-11-20 | **Modo cliente reparado de punta a punta** (`T7.1`, `T7.2`, `T7.3`, `T7.6`) | El puesto no podía conectarse por cinco defectos acumulados: el certificado autofirmado del servidor se rechazaba en cada pedido, el flag de datos del cliente se ignoraba, la configuración se escribía junto al ejecutable y se leía de otra carpeta, no había forma de descubrir el servidor y el asistente solo sabía crear un servidor. `internal/client` reescribe el paquete: `Config` con el PEM de la CA y la fecha de emparejamiento, `Dir()`/`Path()`/`Save()`/`Load()`/`Remove()` sobre `%LOCALAPPDATA%\Consultorios`, `HTTPClient()` con la CA fijada por confianza en el primer uso, `Probe()`, `RunClient()`, `waitForServer()` y `OpenBrowser()`. El servidor gana `Options.DataDir`/`ClientConfigDir` y las rutas `GET /api/setup/ca`, `POST /api/setup/client/trust` y `GET /api/discovery/servers`. Se quita la clave de emparejamiento de los TXT records: viajaba en el anuncio mDNS y cualquiera en la red local la leía. El asistente pregunta primero qué hace el equipo y tiene panel de puesto con búsqueda en la red, dirección y clave. `start_server.bat` deja de levantar un servidor local en un puesto emparejado. **Tres defectos encontrados al probar el binario real, no en las pruebas:** `Discover` se colgaba para siempre porque recorría con `range` un canal que el paquete mDNS nunca cierra (ahora `QueryContext` con plazo y drenaje sin bloqueo, con `TestDiscoverTerminaSinServidores` en rojo antes del arreglo); el filtro de anuncios comparaba el final del nombre contra el tipo de servicio y descartaba todos los reales (ahora `esDelServicio`); y `localIP()` tomaba la primera interfaz, que en un consultorio con Hamachi o Radmin es la VPN y no la red local (ahora pregunta la interfaz de salida). `certutil` colgaba el pedido del asistente esperando una confirmación de Windows imposible de responder: ahora corre con plazo de 8 s y, si no se instala, el puesto funciona igual con el aviso del navegador. El instalador abre además UDP 5353: sin esa regla el botón «Buscar en la red» no encuentra nada en un Windows recién instalado. Verificación con dos instancias reales del binario: A en `0.0.0.0:8097` anunciando `192.168.10.49`, B en `127.0.0.1:8098` emparejada por dirección y clave (201 en 15 ms, CA guardada, `Probe` en verde), el certificado instalado coincide con el SHA-1 de la CA del servidor, `consultorios.exe client` abre `https://192.168.10.49:8097` y el arranque sin subcomando hace lo mismo sin levantar un servidor local. Las pruebas nuevas cubren `internal/client`, `internal/discovery` y el emparejamiento HTTP contra un servidor TLS de prueba. `gofmt`, `go vet`, `go test ./...` y `node --check` en verde |
