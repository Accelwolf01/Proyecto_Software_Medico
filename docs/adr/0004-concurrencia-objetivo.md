# ADR 0004 — Concurrencia objetivo: 4 usuarios, escritura baja

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El diseño de la estrategia de bloqueo y la elección de SQLite dependen de cuánta
gente usa el sistema al mismo tiempo y cuánto escribe. Un consultorio pequeño no
es un sistema de alta concurrencia.

## Decisión

Dimensionar para **4 usuarios simultáneos** con **escritura baja**.

## Consecuencias

- SQLite es suficiente y no hace falta un motor cliente/servidor.
- La conexión se serializa a un solo escritor (`SetMaxOpenConns(1)`), lo que
  elimina de raíz los bloqueos entre escritores.
- El trabajo pesado (adjuntos grandes, reportes) no debe ejecutarse dentro de una
  transacción de escritura, para no bloquear a los demás usuarios.
- Si el objetivo cambiara, esta es la decisión a revisar primero, porque
  condiciona la elección de almacenamiento.
