# Proyecto_Software_Medico

Aplicación local-first para la gestión de consultorios médicos y odontológicos
pequeños en Colombia. Un único instalador para Windows permite ejecutar la
máquina como servidor o como cliente; toda la información vive en una base de
datos local en el servidor y ningún cliente abre el archivo directamente.

## Estado

En construcción. La hoja de ruta y el detalle de cada fase viven en
`odd/tasks/sistema-consultorios-v1.md`. Las decisiones de arquitectura están en
`docs/adr/`.

## Compilar

`build.ps1` produce el mismo binario para Windows y para Linux desde una sola
fuente, con la versión visible en `/healthz` y en el log de arranque:

```powershell
.\build.ps1 -Version 1.0.0
```

Los artefactos quedan en `dist/` con su suma SHA-256 al lado. CGO queda apagado
a propósito: el servidor no lo necesita y así el binario cruza de Windows a
Linux sin toolchain adicional; en modo cliente, sin CGO, se abre el navegador
del sistema en lugar de la ventana nativa.

## Instalación en Windows

El instalador (`installer/consultorios.iss`, Inno Setup 6) elige un puerto libre,
abre la regla de firewall y, si se elige en el asistente, registra el servidor
como **servicio de Windows con arranque automático**.

El servicio corre como SYSTEM y guarda los datos en
`%ProgramData%\Consultorios\data`: son de la máquina, no de la cuenta que
instaló. El registro del servicio queda en `servicio.log`, dentro de esa misma
carpeta, porque un servicio no tiene consola. Las versiones anteriores a 1.0.0
guardaban los datos en `%LOCALAPPDATA%\Consultorios`; al instalar sobre una
instalación previa, el instalador ofrece copiarlos a la ubicación nueva.

Si el servicio no se instala, el acceso directo del menú Inicio arranca el
servidor como proceso normal con los mismos datos.

## Actualizar el sistema

La actualización es el mismo instalador con una versión nueva. Antes de tocar
el esquema, el servidor:

1. averigua qué migraciones le faltan a la base;
2. si hay alguna, crea un respaldo completo en `backups/` dentro del directorio
   de datos y lo verifica contra su manifiesto;
3. recién entonces aplica las migraciones, todas en una sola transacción.

Si el respaldo no se puede crear o no verifica, el servidor no arranca: no hay
actualización sin copia de vuelta. Si una migración falla, la transacción se
deshace entera y la base queda como estaba; el mensaje de error deja la ruta del
respaldo y el comando `restore`. Volver atrás del todo significa restaurar ese
respaldo con la **versión anterior del binario**: el binario nuevo vuelve a
intentar la misma migración al arrancar.

El binario consulta una fuente de versiones publicadas y muestra un aviso a
quien esté usando el sistema cuando hay una más nueva. La fuente por defecto es
el último release del repositorio; se cambia con `-update-url` y se desactiva
con `-update-url ""` para un consultorio que no quiera que el servidor salga a
internet. La consulta es un GET sin datos del consultorio, se repite cada doce
horas y, si falla, no muestra nada: el aviso nunca frena el trabajo.

## Seguridad de los datos en reposo

La base de datos **viva no está cifrada** en la versión 1. Quien tenga acceso
físico al equipo del servidor, o copie el archivo de base de datos, puede leer
las historias clínicas y los datos personales de los pacientes. El software no
protege el archivo en reposo y no debe entenderse que lo hace.

La medida recomendada está a cargo del dueño del consultorio: activar el
**cifrado de disco del sistema operativo** en el equipo que hace de servidor
(BitLocker en Windows, LUKS en Linux). Esa es la única protección real del
archivo en reposo en esta versión.

Los **respaldos NO están cifrados** en la v1 (ver [ADR 0033](docs/adr/0033-respaldos-sin-cifrado.md)). El archivo de respaldo contiene la base de datos completa, los adjuntos y los documentos emitidos en claro, con sumas de verificación SHA-256 para detectar corrupción. Su protección depende de la **custodia física** del medio donde se guarde: un respaldo copiado a una carpeta sincronizada en la nube (OneDrive, Google Drive, Dropbox, etc.) deja las historias clínicas legibles en la nube. El producto advierte esto explícitamente en la interfaz y en la documentación.

La decisión y sus consecuencias están documentadas en
[ADR 0021](docs/adr/0021-sin-cifrado-de-la-base-viva.md) (base viva) y
[ADR 0033](docs/adr/0033-respaldos-sin-cifrado.md) (respaldos). El cifrado de la base
viva y de los respaldos queda diferido, no descartado: el acceso a datos se
mantiene preparado para añadirlo más adelante sin reescribir la aplicación.

## Si se pierde la contraseña del administrador

El rescate es por **presencia física**, no por una llave: quien tenga acceso al
equipo del servidor puede fijar una contraseña nueva para el único
superadministrador activo. Por eso el servidor debe estar detenido y el rescate
queda registrado para siempre en la bitácora, con la marca de tiempo del
servidor y la máquina donde se ejecutó.

1. Detené el servidor.
2. En esa misma máquina, desde la carpeta del ejecutable:

   ```text
   consultorios.exe rescate-admin -data "C:\ruta\a\los\datos"
   ```

   Si hay más de un superadministrador activo, agregá `-usuario <nombre>`.
3. Escribí el nombre de usuario para confirmar y la contraseña nueva dos veces.
4. Arrancá el servidor e iniciá sesión con la contraseña nueva.

El rescate cierra las sesiones abiertas de esa cuenta y borra su PIN. La
decisión y sus límites están en
[ADR 0024](docs/adr/0024-rescate-del-administrador.md).
