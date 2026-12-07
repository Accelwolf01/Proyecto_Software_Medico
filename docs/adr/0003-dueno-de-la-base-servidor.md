# ADR 0003 — El servidor es el único dueño de la base

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El modelo de despliegue es servidor/cliente sobre la red local. La opción
aparentemente cómoda de dejar que cada cliente abra el archivo `.db` por una
carpeta compartida rompe SQLite: su bloqueo no es confiable sobre SMB y una
escritura concurrente puede corromper el archivo.

## Decisión

**Solo el servidor abre la base de datos.** Los clientes hablan por HTTP y nunca
acceden al archivo, ni por carpeta compartida ni por ningún otro medio.

## Consecuencias

- La fase de red solo cambia **dónde** vive el servidor, no cómo se comunica la
  aplicación: durante el desarrollo el mismo camino de código corre en
  `localhost`.
- Toda validación y todo permiso se aplican en el servidor, que es el único que
  puede hacerlo de forma confiable (ver ADR 0013).
- Las marcas de tiempo las sella el servidor: el reloj del cliente no es
  autoritativo.
- Se descartan explícitamente las carpetas compartidas como mecanismo de acceso.
