# ADR 0013 — Modelo de permisos: roles más excepciones por usuario

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0 (se implementa en la fase 1)

## Contexto

Los roles agrupan capacidades, pero la realidad de un consultorio pequeño exige
excepciones concretas ("esta secretaría también puede ver reportes"). Y los
permisos no pueden decidirse comparando el nombre del rol en el código, porque
quien crea el sistema no puede prever cada rol que el consultorio inventará.

## Decisión

Un permiso puede venir del **rol** o de una **excepción individual** del usuario.
La **denegación explícita gana**. Los módulos **declaran** sus capacidades y un
rol es una **fila** compuesta por esas capacidades; el código nunca compara
`if rol == "admin"`.

## Consecuencias

- La fase 0 no implementa permisos, pero **no los obstruye**: la tabla `roles`
  ya es datos y el usuario apunta a ella por `role_id` (ver ADR 0017).
- La resolución del permiso efectivo (rol unión excepciones, menos las
  denegaciones) es un punto único y del lado del servidor.
- Por defecto se deniega; un módulo no tiene que recordar conceder.
- Los reportes y las exportaciones respetan los mismos permisos que la pantalla.
