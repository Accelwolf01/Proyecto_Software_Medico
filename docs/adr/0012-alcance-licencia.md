# ADR 0012 — La licencia nunca bloquea los datos clínicos

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

Una historia clínica es un documento con peso legal y valor asistencial. Si un
control de licencia pudiera dejar sin acceso a las historias, un error de
licenciamiento se convertiría en un daño clínico y legal para el consultorio.

## Decisión

El alcance de cualquier control de licencia **nunca** alcanza a los datos
clínicos. Una falla de licencia no puede dejar a un consultorio sin acceso a sus
registros.

## Consecuencias

- Los datos clínicos permanecen legibles aun con la licencia vencida o inválida.
- Un eventual bloqueo podría afectar, como máximo, funciones nuevas o masivas,
  jamás la consulta de una historia clínica (ver ADR 0011).
- La entrega de copia de la historia al titular (obligación legal) nunca puede
  quedar detrás de un control de licencia.
