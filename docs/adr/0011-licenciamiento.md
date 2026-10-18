# ADR 0011 — Licenciamiento: gancho presente, desactivado

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El producto se ofrece gratuito. Un pago único podría venir después, pero no se
quiere condicionar la arquitectura actual ni construir ahora un sistema de
licencias que todavía no se va a usar.

## Decisión

Dejar el **gancho de licenciamiento presente pero desactivado** por defecto. El
pago único, si llega, se activa sin rehacer el producto.

## Consecuencias

- No se implementa ningún control de licencia en la v1.
- El punto de extensión existe en el diseño para no tener que reescribir.
- Esta decisión se limita con ADR 0012: aunque se active, la licencia nunca puede
  bloquear los datos clínicos.
