# Proyecto_Software_Medico

Aplicación local-first para la gestión de consultorios médicos y odontológicos
pequeños en Colombia. Un único instalador para Windows permite ejecutar la
máquina como servidor o como cliente; toda la información vive en una base de
datos local en el servidor y ningún cliente abre el archivo directamente.

## Estado

En construcción. La hoja de ruta y el detalle de cada fase viven en
`odd/tasks/sistema-consultorios-v1.md`. Las decisiones de arquitectura están en
`docs/adr/`.

## Seguridad de los datos en reposo

La base de datos **viva no está cifrada** en la versión 1. Quien tenga acceso
físico al equipo del servidor, o copie el archivo de base de datos, puede leer
las historias clínicas y los datos personales de los pacientes. El software no
protege el archivo en reposo y no debe entenderse que lo hace.

La medida recomendada está a cargo del dueño del consultorio: activar el
**cifrado de disco del sistema operativo** en el equipo que hace de servidor
(BitLocker en Windows, LUKS en Linux). Esa es la única protección real del
archivo en reposo en esta versión.

Los **respaldos** sí salen cifrados con la llave del consultorio, de modo que un
archivo de respaldo copiado fuera del consultorio es ilegible sin esa llave. La
base viva y el respaldo no comparten ese tratamiento.

La decisión y sus consecuencias están documentadas en
[ADR 0021](docs/adr/0021-sin-cifrado-de-la-base-viva.md). El cifrado de la base
viva queda diferido, no descartado: el acceso a datos se mantiene preparado para
añadirlo más adelante sin reescribir la aplicación.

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
