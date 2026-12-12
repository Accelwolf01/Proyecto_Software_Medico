# Base de datos — scripts y modelo físico

Esta carpeta contiene la representación física portable de la base de datos
SQLite del sistema, además de los datos de demostración.

| Archivo | Contenido |
|---------|-----------|
| `esquema.sql` | DDL consolidado: 44 tablas, 368 columnas y 67 claves foráneas, generado desde una base recién migrada con las 30 migraciones del proyecto. |
| `datos_prueba.sql` | Catálogos semilla y datos de demostración: 3 cuentas, 2 especialidades, 5 pacientes y 2 historias clínicas firmadas. |

El diagrama entidad-relación vive en `docs/db/`:

| Archivo | Contenido |
|---------|-----------|
| `der-nucleo.svg` / `.png` | DER del núcleo transaccional (8 tablas, claves PK/FK). |
| `der-nucleo-detalle.svg` / `.png` | El mismo núcleo con todas las columnas. |
| `der-completo.svg` / `.png` | DER completo: las 44 tablas, solo PK/FK. |
| `*.mmd` | Fuente Mermaid de cada diagrama. |

## Cómo reconstruir una base desde cero

```bash
sqlite3 consultorios.db < database/esquema.sql
sqlite3 consultorios.db < database/datos_prueba.sql
```

Los dos scripts se probaron sobre una base vacía: reconstruyen las 44 tablas,
368 columnas y 67 claves foráneas, cargan los datos sin violaciones de
integridad referencial y conservan las dos historias clínicas firmadas con su
cadena de hashes.

> **Advertencia.** `datos_prueba.sql` incluye cuentas de demostración cuyas
> contraseñas están documentadas en el encabezado del propio archivo. No lo
> cargues en una instalación real.

## Fuente de verdad

La aplicación no usa estos scripts para arrancar. El esquema real lo aplica el
motor de migraciones embebido al iniciar el servidor, con los archivos de
`migrations/0001..0030`. `esquema.sql` se genera a partir del resultado de esas
migraciones y sirve para revisión, auditoría y reconstrucción manual.
