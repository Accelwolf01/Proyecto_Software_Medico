# ADR 0014 — Identidad: una cuenta por persona

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

La historia clínica exige saber con exactitud quién registró cada anotación y
quién consultó qué. Un rol con contraseña compartida entre varias personas
destruye esa trazabilidad: no hay forma de saber cuál de ellas actuó.

## Decisión

**Una cuenta por persona.** Un rol agrupa permisos y se asigna a personas, pero
no tiene contraseña propia ni se comparte.

## Consecuencias

- Sin identidad individual no hay auditoría, y sin auditoría la historia clínica
  pierde valor probatorio.
- El usuario del sistema (`users`) es siempre una persona física.
- Se descarta expresamente el modelo de "un rol con contraseña compartida".
- El cambio rápido de usuario en puestos compartidos (fase 1) se resuelve con
  identidad individual, no con credenciales compartidas.
