# Registro de decisiones de arquitectura (ADR)

Cada decisión cerrada del proyecto vive en su propio archivo, numerado y sin
reutilizar números. El objetivo es que nadie tenga que adivinar por qué el
sistema es como es, ni deshacer sin saber qué se está deshaciendo.

Este registro se siembra con las decisiones cerradas de §4 de la hoja de ruta
(`odd/tasks/sistema-consultorios-v1.md`). Cada ADR conserva el estado con el que
nació; una decisión no se borra ni se reescribe cuando cambia, se reemplaza por
un ADR nuevo que la sucede.

## Índice

| ADR | Decisión |
|---|---|
| [0001](0001-lenguaje-go.md) | Lenguaje: Go |
| [0002](0002-almacenamiento-sqlite.md) | Almacenamiento: SQLite embebido |
| [0003](0003-dueno-de-la-base-servidor.md) | El servidor es el único dueño de la base |
| [0004](0004-concurrencia-objetivo.md) | Concurrencia objetivo: 4 usuarios, escritura baja |
| [0005](0005-plataformas.md) | Plataformas: Windows primero, Linux después |
| [0006](0006-unidad-de-despliegue.md) | Unidad de despliegue: un único ejecutable |
| [0007](0007-idioma-interfaz.md) | Idioma de la interfaz: español |
| [0008](0008-idioma-documentacion.md) | Idioma de la documentación: español neutro |
| [0009](0009-idioma-identificadores.md) | Idioma de los identificadores de código: inglés |
| [0010](0010-idioma-comentarios.md) | Idioma de los comentarios de código: español |
| [0011](0011-licenciamiento.md) | Licenciamiento: gancho presente, desactivado |
| [0012](0012-alcance-licencia.md) | La licencia nunca bloquea los datos clínicos |
| [0013](0013-modelo-permisos.md) | Modelo de permisos: roles más excepciones por usuario |
| [0014](0014-identidad-individual.md) | Identidad: una cuenta por persona |
| [0015](0015-clave-servidor.md) | La clave del servidor autoriza una máquina, no una persona |
| [0016](0016-llave-consultorio.md) | La llave del consultorio cifra los respaldos |
| [0017](0017-roles-como-datos.md) | Los roles nuevos los crea el administrador |
| [0018](0018-simplicidad-por-defecto.md) | Modo simple por defecto, lo avanzado a un clic |
| [0019](0019-presets-por-tipo.md) | Presets por tipo de consultorio |
| [0020](0020-credenciales-de-persona-y-claves-de-maquina.md) | Credenciales de persona y claves de máquina |
| [0021](0021-sin-cifrado-de-la-base-viva.md) | La base viva no se cifra en la v1 |
| [0022](0022-correccion-administrativa.md) | La corrección administrativa no toca el acto clínico |
| [0023](0023-agenda-de-citas.md) | La agenda conserva la cita y su historia como eventos |
| [0024](0024-rescate-del-administrador.md) | El rescate del administrador es por presencia física |
| [0025](0025-auditoria-en-transaccion.md) | La bitácora se escribe en transacción para no bifurcar la cadena |
| [0026](0026-documentos-versionados.md) | Los documentos se emiten contra una versión de plantilla inmutable |
| [0027](0027-emision-de-documentos.md) | El documento emitido se congela y el PDF se genera con una biblioteca Go pura |
| [0028](0028-consentimiento-en-la-historia.md) | El consentimiento emitido se adjunta a la atención |
| [0029](0029-aviso-de-documentos-en-la-aclaracion.md) | El aviso de documentos emitidos se calcula al leer la aclaración |
| [0030](0030-disponibilidad-del-profesional.md) | La agenda se habilita por ventanas concretas antes de agendar |
| [0031](0031-entrega-del-aviso-de-privacidad.md) | El aviso de privacidad se entrega con constancia de la versión |
| [0032](0032-entrega-de-copia-de-la-historia-clinica.md) | La copia de la historia clínica se entrega como archivo verificable |
