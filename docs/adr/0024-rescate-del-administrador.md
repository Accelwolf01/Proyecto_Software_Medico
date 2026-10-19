# ADR 0024 — Rescate del administrador por presencia física

- **Estado:** aceptada
- **Fecha:** 2026-10-19
- **Fase:** 1

## Contexto

Un consultorio no puede quedar fuera de sus propias historias clínicas porque la
única cuenta de superadministrador perdió su contraseña. La hoja de ruta pide
(`T1.29`) que, cuando eso pasa, se detenga el servidor y se ejecute un comando de
recuperación **en esa misma máquina**, que obligue a fijar una contraseña nueva.

La decisión DA-4 retiró la llave del consultorio y el cifrado en la v1. Sin
llave no hay secreto que probar: cualquier mecanismo de rescate basado en una
frase de recuperación, un archivo de resguardo o una pregunta secreta tendría
que inventar y custodiar un secreto nuevo, justo lo que se decidió no hacer. La
confianza queda puesta en el **acceso físico al equipo**. A cambio, el rescate
tiene que dejar constancia imborrable de que ocurrió y cuándo.

## Decisión

### 1. Es un subcomando del mismo binario

```text
consultorios.exe rescate-admin -data <carpeta> [-usuario <nombre>]
```

Se reconoce antes de leer las opciones del servidor y no arranca el servidor.
Comprueba que la base exista en la carpeta indicada —para no crear una base
vacía por un error de tipeo—, aplica las migraciones pendientes y abre la base
con la misma configuración de durabilidad que el servidor.

### 2. Solo rescata a un superadministrador activo

- Con **una sola** cuenta activa, la rescata sin preguntar cuál.
- Con **varias**, exige `-usuario` y nunca elige por conveniencia.
- Con **ninguna**, falla: una base sin superadministrador activo es un problema
  distinto y no se resuelve adivinando.
- Si el nombre indicado no existe, está desactivado o no es superadministrador,
  falla sin tocar nada. El rescate no es un cambio de contraseña arbitrario.

### 3. Confirma con el nombre de usuario y pide la contraseña dos veces

La confirmación escrita a mano evita el accidente de ejecutar el comando sobre
la base equivocada. La contraseña se escribe sin mostrarse en pantalla cuando la
entrada es una terminal, o se lee de la entrada estándar cuando está redirigida
(pruebas y automatización). Rige la misma longitud mínima que el alta de
usuarios: ocho caracteres.

### 4. Una sola transacción: contraseña, PIN, sesiones y bitácora

El rescate fija el hash nuevo, borra el PIN (la credencial de cambio rápido no
sobrevive a la pérdida de la contraseña), cierra todas las sesiones abiertas de
esa cuenta y escribe el evento `admin.recover` en la bitácora. Todo se confirma
junto o no se confirma.

El evento queda con `actor_id` en NULL: no lo hizo una persona autenticada, lo
hizo quien tenía acceso físico. El detalle guarda el método
(`physical_presence`), el nombre de usuario, la máquina y cuántas sesiones se
cerraron. Nunca guarda la contraseña. La tabla de auditoría rechaza `UPDATE` y
`DELETE` por disparadores, y la fila entra en el encadenamiento de hashes como
cualquier otra, así que una edición posterior también se detecta.

### 5. El servidor debe estar detenido

El comando no intenta verificar de forma confiable si el servidor está en
ejecución: con SQLite abierto no hay una señal inequívoca de "hay otro proceso
atendiendo". La detención es parte del procedimiento operativo y el comando
explica el bloqueo cuando la escritura no puede tomar el turno.

## Alternativas consideradas

- **Frase de recuperación o archivo de resguardo.** Descartada por DA-4: crea un
  secreto que hay que custodiar y que puede perderse con la contraseña.
- **Restablecer por correo o por otro administrador.** Descartada: el escenario
  es justamente que no hay otro administrador con acceso.
- **Editar la base a mano.** Descartada: deja la operación fuera del producto,
  sin validación de la contraseña, sin cierre de sesiones y sin registro.
- **Permitir el rescate con el servidor en ejecución.** Descartada como
  promesa: no se puede verificar y debilita una condición que el procedimiento
  sí puede cumplir.
- **Registrar el rescate con un actor ficticio.** Descartada: atribuirle a una
  persona una acción que no hizo corrompe la bitácora. NULL significa
  exactamente "no hay una persona autenticada detrás".

## Consecuencias

- Quien tenga acceso físico al equipo puede tomar la cuenta del
  superadministrador. Es el mismo poder que ya tiene para copiar la base sin
  cifrar (ADR 0021); el rescate no amplía la superficie, la hace explícita.
- El rescate no protege contra un atacante con acceso físico. La protección
  real sigue siendo el control de acceso al equipo y el cifrado de disco.
- Cada rescate es visible para siempre en la bitácora, con su momento y su
  máquina. También se puede consultar desde la interfaz con permiso de
  auditoría.
- El procedimiento está documentado en el `README.md` para que el dueño del
  consultorio pueda ejecutarlo sin depender de soporte.

## Referencias

- `internal/auth/recovery.go`
- `cmd/app/recovery.go`
- `internal/auth/recovery_test.go`
- `README.md` (procedimiento operativo)
- Hoja de ruta: `odd/tasks/sistema-consultorios-v1.md`, `T1.29`
- ADR 0021 (base viva sin cifrar), DA-4 (sin llave del consultorio)
