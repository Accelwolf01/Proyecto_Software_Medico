# ADR 0033 — Los respaldos NO se cifran en la v1 (corrección de ADR 0016)

- **Estado:** aceptada
- **Fecha:** 2026-10-21
- **Fase:** 8
- **Sustituye:** parte del ADR 0016 (solo lo referido a cifrado de respaldos)

## Contexto

El ADR 0016 establecía que los respaldos saldrían "cifrados con la llave del consultorio". Sin embargo, la decisión DA-4 de la hoja de ruta (2026-10-17) resolvió: **"sin llave del consultorio y sin cifrado en la v1, por decisión del responsable"**.

El ADR 0021 (aceptado el mismo día 2026-10-17) menciona en su §19: "El respaldo **sí** sigue cifrado con la llave del consultorio", contradiciendo DA-4. El README.md también afirma que los respaldos salen cifrados.

Esta contradicción debe resolverse explícitamente: la decisión DA-4 es la que prevalece por ser la del responsable del proyecto. No hay llave del consultorio en la v1 y, por tanto, **los respaldos no se cifran**.

## Decisión

Los respaldos generados en la v1 **no están cifrados**. El archivo `.zip` resultante contiene:
- La base de datos SQLite completa (`consultorios.db`)
- Los adjuntos (`attachments/`)
- Los documentos emitidos (`documents/`)
- Un `manifest.json` con checksums SHA-256 de todo

**La protección del respaldo es la custodia física del medio donde se guarde**, no la criptografía.

La decisión DA-4 queda **diferida, no descartada**: el cifrado de respaldos (y de la base viva) se puede añadir en el futuro, pero la v1 no lo tiene.

## Consecuencias

### Aceptadas (riesgos conscientes)

1. **Quien tenga acceso al archivo de respaldo puede leer todas las historias clínicas y datos personales**. No hay barrera criptográfica.

2. **Una carpeta sincronizada en la nube (OneDrive, Google Drive, Dropbox, etc.) dejaría las historias clínicas en claro** en la nube. El producto debe advertir esto sin eufemismos.

3. **El rescate del administrador (`T1.29`) no puede depender de ningún secreto** (porque no hay llave). Por eso es **por presencia física** en la máquina del servidor, dejando un registro imborrable en la bitácora.

4. **La prueba periódica de la llave (`T8.6` original) deja de tener sentido** como estaba planteada. Se reemplaza por la **prueba periódica de restauración (`T8.6` actual)**: restaurar un respaldo en un entorno de prueba y confirmar que los datos están completos. Un respaldo que nunca se probó no se sabe si sirve.

### Implementación

- El código de backup (`internal/backup/backup.go`) **no cifra** el ZIP. Solo comprime (deflate) y genera checksums SHA-256.
- La API `POST /api/backup` y `GET /api/backups` devuelven un campo `warning_no_encrypt` advirtiendo explícitamente que el respaldo no está cifrado.
- El comando CLI `restore` no pide llave ni frase de recuperación.
- La interfaz de usuario (pendiente, T8.2) debe mostrar el mismo aviso en la pantalla de respaldos.

### ADRs afectados

| ADR | Qué cambia |
|-----|------------|
| **0016** | Se **sustituye** la parte que dice "el archivo sale cifrado con la llave del consultorio". El ADR 0016 queda marcado como **superado** en lo referido a cifrado de respaldos. |
| **0021** | Se aclara que su mención al cifrado del respaldo **quedó superada** por este ADR. La base viva sigue sin cifrar (vigente). |
| **README.md** | Debe corregirse la sección "Seguridad de los datos en reposo" (líneas 26-28) para eliminar la afirmación de que los respaldos salen cifrados. |

## Cumplimiento de principios

- **Principio 11 (Auditoría para el que abusa)**: La generación del respaldo queda auditada (`backup.created`) con actor, momento y checksums. La solicitud de restauración también (`backup.restore_requested`, `backup.restore_verify_failed`).

- **Principio 10 (Datos del paciente son del paciente)**: El producto declara honestamente qué protege y qué no. No insinúa protección criptográfica que no existe.

- **Regla ADR**: Este ADR **no reescribe** el 0016 ni el 0021; los sucede y ellos quedan marcados como superados. La historia de decisiones se mantiene trazable.

## Plan de migración futura (cuando se añada cifrado)

Cuando se decida añadir cifrado (DA-1 y DA-4 diferidas):

1. El formato de respaldo incluirá versión (`Version` en `BackupInfo`, ya existe).
2. v1 = sin cifrado (actual). v2 = con cifrado opcional/obligatorio.
3. La restauración debe soportar ambas versiones (detectar por `Version` o por presencia de campo de cifrado en el manifest).
4. La llave del consultorio se gestiona por separado (generación, resguardo, rotación).
5. El rescate del administrador podrá volver a depender de la llave si se desea, pero la opción de presencia física debe permanecer como fallback.