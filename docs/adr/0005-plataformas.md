# ADR 0005 — Plataformas: Windows primero, Linux después

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El destinatario inmediato es un consultorio pequeño en Colombia, que
habitualmente tiene equipos con Windows. No se quiere descartar Linux a futuro
ni mantener dos cuerpos de código.

## Decisión

Priorizar **Windows** y habilitar **Linux** más adelante, desde el **mismo árbol
de código**.

## Consecuencias

- La compilación cruzada se verifica desde la fase 0: `CGO_ENABLED=0` y
  `GOOS=linux` deben compilar sin ajustes.
- Nada que dependa de una plataforma (rutas, separadores, atajos) se escribe en
  el dominio; se aísla en el punto de entrada.
- La herramienta de trabajo (`cmd/devtool`) se escribe en Go, no en una shell
  concreta, para funcionar igual en las dos plataformas.
