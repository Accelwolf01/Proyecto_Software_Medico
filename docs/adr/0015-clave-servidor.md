# ADR 0015 — La clave del servidor autoriza una máquina, no una persona

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0 (se implementa en la fase 7)

## Contexto

Para conectar un equipo cliente al servidor hace falta un secreto compartido. Es
tentador tratarlo como una identidad ("quien tiene la clave es del
consultorio"), pero eso reintroduce exactamente el problema que ADR 0014 evita:
varias personas actuando bajo el mismo secreto.

## Decisión

La **clave del servidor** solo empareja un **equipo** con el servidor. No
identifica a nadie ni otorga permisos. Nunca se intercambia con las credenciales
de usuario.

## Consecuencias

- Autorizar una máquina y autenticar a una persona son dos cosas distintas y no
  se mezclan en el código (`T1.19`).
- Revocar un equipo no afecta a las personas: se revoca la máquina, no la cuenta.
- Ninguna decisión de permisos puede basarse en la clave del servidor.
