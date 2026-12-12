# Informe técnico — Segunda Entrega del PMV (ClinDesk)

Objetivo: producir el Informe Técnico de Avance 2 (PDF + DOCX, ≤25 páginas) con los seis
componentes de la guía SENA del 17/12/2026, más los artefactos que la rúbrica exige en el
repositorio. Rama: `Correcion_Seguridad_V2`. Entrega: `D:\GitHub\Segunda_Entrega`.
Runner: `go test ./...` / `go run ./cmd/devtool`.

## Specs

- **S1.** Informe en PDF, máximo 25 páginas, claro y con evidencias verificables. Archivo
  `Avance2_PMV_JimenezLeon.pdf`. Prohibido subir `.zip`/`.rar` con el código.
- **S2.** Portada con «Nombre del proyecto, aprendiz(ces), documento, ficha, programa,
  fecha (17/12/2026) y enlace URL directo al repositorio GitHub/GitLab».
- **S3.** Sección «Ajustes del Primer Avance»: «Tabla resumen con las observaciones recibidas
  en el Avance 1 y la forma en que fueron subsanadas». Decisión del usuario: redactar como
  autoevaluación técnica declarando que no hubo observaciones formales.
- **S4.** Sección «Modelo Físico de Base de Datos»: «Captura nítida del DER físico generado
  desde el motor de BD, diccionario de tablas ajustado y ruta del script .sql en el
  repositorio». La guía nombra los scripts «esquema.sql y datos_prueba.sql».
- **S5.** Sección «Avance de Implementación (Core)»: «Descripción técnica de los módulos
  codificados (autenticación, roles, CRUDs y flujo transaccional principal) y estructura de
  carpetas del código».
- **S6.** Sección «Evidencias Visuales de Ejecución»: «Capturas de pantalla de la interfaz
  funcionando, registros almacenados en BD y pruebas de endpoints/servicios».
- **S7.** Sección «Matriz de Pruebas y Próximos Pasos»: «Tabla con los 8+ casos de prueba
  ejecutados, dificultades técnicas resueltas y plan de cierre para la entrega final (2027)».
- **S8.** Mínimo 8 casos de prueba con ID, caso probado, datos de entrada, resultado esperado,
  resultado obtenido y estado Aprobado/Ajuste.
- **S9.** Repositorio con «Enlace URL directo y accesible… en la portada y en la sección de
  código del PDF», «Historial real de commits descriptivos… noviembre y diciembre de 2026»,
  README con instalación y ejecución, y «.env.example» sin secretos reales.
- **S10.** Autenticación con contraseñas cifradas y protección de rutas por rol; al menos 60–70 %
  de las funcionalidades Must Have y un flujo transaccional completo.
- **S11.** Actualizar el Documento Técnico del Avance 1 agregando la URL del repositorio en la
  sección 8.1 y reexportando PDF y DOCX.
- **S12.** Actas de validación con usuarios piloto: plantilla y protocolo, sin inventar
  resultados ni usuarios.

## Tasks

- **T1** - COMPLETADO. Sistema levantado y 15 capturas reales tomadas sobre la base limpia:
  login, barra de 10 módulos, pacientes, ficha, historia clínica firmada, documentos, agenda,
  reportes, auditoría, respaldo, roles, usuarios, validación de formulario, sesión de secretaría
  y registros en la base. Recortadas del relleno de fondo y guardadas en `docs/evidencias/`.
- **T2** - COMPLETADO. `database/esquema.sql`, `database/datos_prueba.sql`,
  `database/README.md`, `docs/db/der-nucleo.*`, `der-nucleo-detalle.*` y `der-completo.*`,
  todos verificados con replay sobre base vacía. `.env.example` creado con las dos variables
  reales del binario y `.env` excluido del control de versiones.
- **T3** - COMPLETADO. Informe de seis secciones en DOCX y PDF: 24 páginas, 20 tablas y 17
  figuras, generado sobre la plantilla del Avance 1. Salida en `D:\GitHub\Segunda_Entrega`.
- **T4** - COMPLETADO. Documento del Avance 1 actualizado a v1.1: URL del repositorio en 8.1,
  cifras de rutas y pruebas alineadas (136 y 389) y fecha de revisión. DOCX y PDF regenerados.
- **T5** - COMPLETADO. Protocolo de validación y plantilla de acta en el apartado 6.6 del
  informe, sin resultados inventados.

## Log

- **L1.** «si fue este el primero te quedo super bien … los 2 son lo mismo solo que diferente
  formato es para que sigas la logica y lo que piden en esta segunda entraga».
- **L2.** «tambien sse actualice documentacion desde mi otro pc … el repo tubo cambios tambien
  tenlo encuenta».
- **L3.** «ya el repocitorio lo pusi publico para poder compartir la url en caso de ser nesesario».
- **D1.** Observaciones del Avance 1: se redactan como autoevaluación técnica (decisión del usuario).
- **D2.** Capturas, DER y scripts: los genera el agente (decisión del usuario). El push queda a
  cargo del usuario.
- **E1.** Repositorio `https://github.com/Accelwolf01/Proyecto_Software_Medico`. Repo público
  (confirmado 11/12/2026): 190 commits, licencia Apache-2.0, default branch `main`. Rama local
  `Correcion_Seguridad_V2` sincronizada con origin.
- **E2.** Esquema real verificado sobre una base recién migrada: **44 tablas, 368 columnas y 67
  claves foráneas, 30/30 migraciones aplicadas**. Los números previos (43/365/65, 27 migraciones)
  venían de `data\consultorios.db`, que estaba atrasada; descartados.
- **E3.** Artefactos generados y verificados con replay sobre base vacía:
  `database/esquema.sql`, `database/datos_prueba.sql` (0 violaciones FK), `docs/db/der-nucleo.*`,
  `docs/db/der-nucleo-detalle.*`, `docs/db/der-completo.*` y sus fuentes `.mmd`.
- **E4.** Variables de entorno reales del binario: solo `CONSULTORIOS_DATA` (servidor) y
  `CONSULTORIOS_CLIENT_DATA` (cliente). `DB_PATH`, `COOKIE_FILE`, `SESSION_SECRET` y `ADDR` que
  lista `AGENTS.md` no existen en el código; no se documentan.
- **B1.** El harness bloquea escribir cualquier archivo `.env*`. Contenido de `.env.example`
  redactado y pendiente de autorización del usuario para crearlo.
- **D3.** Entorno de capturas: binario propio en `…\Temp\opencode\clin`, puerto 8099, HTTP local
  (el navegador rechaza la CA auto-firmada y no se salta). Datos demo reales: 5 pacientes y 2
  historias firmadas en UTF-8.

- **E5.** Cifras verificadas con el runner y el repositorio: 389 casos de prueba en 63 archivos
  (`go test ./... -list '^Test'`), 76 archivos Go de producción con 23.211 líneas y 136 rutas
  HTTP declaradas. Reemplazan las del Avance 1 (347 y 133), que estaban desactualizadas.
- **E6.** El Clerk de capturas dejó imágenes verticales de 733x841 con relleno de fondo; se
  recortaron cinco de ellas y se conservaron los originales en el directorio temporal. Las
  capturas viven en `docs/evidencias/01-login.jpg` … `15-registros-bd.jpg`.
- **E7.** El informe se construyó sobre la plantilla del Avance 1 para heredar estilos,
  márgenes, encabezado y pie: Calibri 11, A4 con márgenes 2,2/2,0/2,5/2,2 cm, títulos en azul
  365F91 y tablas Table Grid. Resultado: 24 páginas, dentro del límite de 25.
- **E8.** El Documento Técnico del Avance 1 pasó a v1.1. Se conservó una copia del original en
  el directorio temporal antes de editarlo.
- **B2.** RESUELTO. El entorno rechazaba escribir archivos `.env*`; con autorización explícita
  del usuario se creó el archivo por consola. Contiene solo `CONSULTORIOS_DATA` y
  `CONSULTORIOS_CLIENT_DATA`, que son las dos variables que el código lee realmente
  (`cmd/app/main.go:378` e `internal/client/client.go:33`), sin credenciales ni rutas reales.
- **E9.** Al crear el `.env.example` se detectó que `.env` no estaba en `.gitignore`: un archivo
  de configuración real se habría versionado sin aviso. Se agregaron las reglas `.env` y `.env.*`
  con la excepción `!.env.example`, verificadas con `git check-ignore` en ambos sentidos.
- **E10.** La fila 4 de la tabla de hallazgos del informe se actualizó: ya no declara que falta el
  archivo de ejemplo, sino que se agregó. El informe sigue en 24 páginas.
