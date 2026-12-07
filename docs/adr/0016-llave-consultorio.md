# ADR 0016 — La llave del consultorio cifra los respaldos

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0 (se implementa en la fase 8)

## Contexto

Un respaldo que nadie hace no protege a nadie; un respaldo que cualquiera puede
abrir entrega la historia clínica completa a quien lo encuentre. Se quería
separar la comodidad de la custodia.

## Decisión

Cualquier usuario autorizado puede **generar** un respaldo, pero el archivo sale
**cifrado con la llave del consultorio**. Sin la llave, el archivo es ilegible.
La custodia de la llave es del **dueño**.

## Consecuencias

- Que el respaldo nunca se deje de hacer por ser engorroso (el "quién" puede
  generarlo es amplio), pero solo el dueño puede abrirlo.
- Como la llave cifra el respaldo, perderla vuelve ilegible **todo** respaldo,
  no solo la base viva. Por eso la fase 8 incluye una prueba periódica de la
  llave (`T8.6`): no puede descubrirse el día de la emergencia.
- El cifrado se hace en Go puro sobre el archivo volcado: no requiere CGO y no
  queda bloqueado por DA-1 (cifrado en reposo).
- Toda generación de respaldo queda auditada.
