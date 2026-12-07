# ADR 0025 — La bitácora se escribe en transacción

- **Estado:** aceptada
- **Fecha:** 2026-10-19
- **Fase:** 3 (corrección posterior)

## Contexto

Desde `T3.9`, cada fila de `audit_log` se sella con la huella del evento anterior
(`prev_hash`) y con la suya (`entry_hash`). `VerifyChain` recorre la tabla y
denuncia como manipulación cualquier fila que no enlace con la anterior.

Las escrituras que acompañan a un cambio de negocio ya usan `RecordTx` y corren
dentro de la transacción de ese cambio. Pero las escrituras sueltas —inicio de
sesión, intento fallido, cierre de sesión y lecturas auditadas— usaban
`Writer.Record`, que hacía dos sentencias: leer la última huella e insertar la
nueva.

Con `MaxOpenConns(1)`, esas dos sentencias se serializan individualmente, pero
no como secuencia. Dos goroutines pueden leer la misma última huella y luego
insertar cada una su fila. El resultado es una **bifurcación**: dos filas enlazan
con la misma anterior y cada una abre su propia rama.

La verificación de la bitácora de la demostración lo mostró con filas repetidas
en `prev_hash`. La prueba de regresión con ocho escritores en paralelo reprodujo
once bifurcaciones. El daño es peor que el síntoma: `VerifyChain` no puede
distinguir una bifurcación de una edición externa, así que denunciaba una
manipulación que nunca ocurrió.

## Decisión

`Writer.Record` abre una transacción propia, lee la última huella, inserta y
confirma dentro de ella. Al sostener la conexión desde la lectura hasta el
commit, las inserciones sueltas quedan serializadas y la cadena vuelve a ser
lineal.

`RecordTx` no cambia: sigue escribiendo dentro de la transacción del cambio de
negocio. Con una sola conexión, dos transacciones tampoco pueden intercalarse.

La prueba `TestConcurrentRecordsKeepTheChainLinear` es la regresión obligatoria:
ocho goroutines, cuatro eventos cada una, cero huellas anteriores repetidas y
`VerifyChain` en verde.

## Alternativas consideradas

- **Un mutex en el `Writer`.** Descartada: protege solo a los escritores de una
  instancia. No aporta nada frente a dos procesos y agrega estado compartido que
  la base ya puede resolver sola con la transacción.
- **Una tabla de secuencia o un contador aparte.** Descartada por ahora: el
  problema es la atomicidad de leer e insertar, no la generación de números.
- **Aceptar la bifurcación y hacer que `VerifyChain` la tolere.** Descartada:
  debilitaría la detección de ediciones externas, que es el objetivo de la
  cadena.
- **Insertar siempre dentro de la transacción del llamador.** Es lo deseable,
  pero no todos los eventos tienen una transacción de negocio: un inicio de
  sesión no modifica otra tabla. Para esos casos, la transacción propia es la
  unidad correcta.

## Consecuencias

- Cada evento suelto cuesta una transacción más. A la escala de la v1
  (cuatro usuarios, escrituras esporádicas) es despreciable.
- La bitácora de una base escrita con la versión anterior puede tener
  bifurcaciones reales. No se reparan editando la tabla, porque la bitácora es
  append-only: en una instalación afectada hay que evaluar el caso y dejar
  constancia. Las bases nuevas y las filas escritas después de este cambio
  quedan lineales.
- La condición de "servidor detenido" para el rescate del administrador
  (ADR 0024) también evita que dos procesos escriban la cadena a la vez. Si en
  el futuro hubiera más de un proceso escritor, la cadena necesitaría un bloqueo
  de escritura explícito entre procesos.

## Referencias

- `internal/audit/audit.go` (`Writer.Record`)
- `internal/audit/audit_test.go` (`TestConcurrentRecordsKeepTheChainLinear`)
- `internal/audit/reader.go` (`Reader.VerifyChain`)
- ADR 0002 (SQLite), ADR 0024 (rescate con el servidor detenido)
