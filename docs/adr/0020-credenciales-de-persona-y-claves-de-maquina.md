# ADR 0020 — Credenciales de persona y claves de máquina

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 1

## Contexto

ADR 0014 exige una cuenta por persona y ADR 0015 reserva la clave del servidor
para emparejar un equipo. Si ambas cosas viajan como un `string` sin tipo, el
compilador no distingue una contraseña de una clave de máquina: el intercambio
solo se evita por disciplina, y la primera prisa lo rompe.

## Decisión

El paquete `auth` usa dos tipos distintos e incompatibles:

- `PersonCredential`, para lo que identifica a una **persona** (contraseña, y en
  el futuro segundo factor).
- `MachineKey`, para lo que autoriza una **máquina**.

La ruta de identidad (`Authenticate`, `HashPassword`, `VerifyPassword`) acepta
solo `PersonCredential`. Una `MachineKey` no compila contra ella. El PIN es una
credencial de persona de segundo nivel: sirve para desbloquear o cambiar de
usuario en un puesto compartido, nunca para autenticar una sesión nueva ni para
reemplazar la contraseña.

## Consecuencias

- El intercambio deja de depender de la disciplina: hay una prueba de compilación
  y una prueba de reflexión (`security_test.go`) que fallan si algún punto de
  entrada de identidad vuelve a aceptar una clave de máquina.
- La clave del servidor se guarda y se verifica por fuera de `Authenticate`; no
  produce sesiones ni permisos.
- El PIN se guarda con el mismo algoritmo de hash que la contraseña, nunca en
  claro ni en el registro de auditoría, que solo anota que se configuró.
- Bloquear una sesión conserva la sesión abierta para desbloquear o cambiar de
  usuario; el servidor responde 423 al resto de las operaciones mientras está
  bloqueada.
