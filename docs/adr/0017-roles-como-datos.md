# ADR 0017 — Los roles nuevos los crea el administrador

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0 (se implementa en la fase 1)

## Contexto

Cada consultorio organiza su trabajo de una manera distinta. Si los roles
vivieran fijos en el código, agregar uno exigiría una versión nueva del
producto, y el código tendría que comparar nombres de rol para decidir.

## Decisión

**Un rol es una fila** con nombre y permisos, y **los crea el administrador**
desde la interfaz. Un rol no tiene contraseña propia.

## Consecuencias

- Los roles son **datos**: el esquema base ya los modela como tabla
  (`migrations/0001_base_schema.sql`) y `users.role_id` apunta a ella.
- El código nunca compara `if rol == "admin"` (ver ADR 0013).
- Los roles del sistema se marcan con `is_system`; no se eliminan, se
  deshabilitan, igual que todo lo demás.
