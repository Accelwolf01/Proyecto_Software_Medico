# ADR 0021 — La base viva no se cifra en la v1

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 1

## Contexto

Hay que decidir si la base de datos en reposo se cifra en la v1 (decisión DA-1
de la hoja de ruta). El sistema se compila sin CGO y se cruza a Linux; esa
restricción es dura y no se negocia por una comodidad de seguridad.

Las alternativas consideradas eran el cifrado a nivel de campo en Go puro más el
cifrado de disco del sistema operativo, o bien un motor con cifrado integrado que
exigiría un compilador de C y rompería la compilación cruzada.

## Decisión

La base de datos **viva** no se cifra en la v1. El respaldo **sí** sigue cifrado
con la llave del consultorio (`T8.2`), porque el respaldo es el artefacto que de
verdad circula: se copia a otra unidad, se lleva fuera del consultorio y es lo
único que salva la información si el servidor falla.

Como medida a cargo del dueño del consultorio, la documentación del producto
recomienda el **cifrado de disco del sistema operativo** (BitLocker en Windows,
LUKS en Linux). Es la única protección real del archivo en reposo dentro de esta
decisión.

La decisión queda **diferida, no descartada**: el acceso a datos debe permanecer
abierto a añadir cifrado en el futuro sin reescribir la aplicación.

## Consecuencias

- Quien se lleve el servidor físico o copie el archivo `.db` puede leer todas las
  historias clínicas y los datos personales de los pacientes. Es un riesgo
  aceptado de forma consciente por el responsable del proyecto.
- El producto **no puede insinuar que protege lo que no protege**. Ninguna
  pantalla, manual ni mensaje puede dar a entender que los datos en reposo están
  cifrados por el software.
- El respaldo conserva su cifrado con la llave del consultorio; perder esa llave
  deja ilegibles los respaldos, no la base viva.
- El acceso a datos se mantiene detrás de una capa propia (el paquete `store` y
  los servicios que lo usan), de modo que un cifrado posterior se pueda añadir
  sin reescribir los módulos de dominio.
- Este ADR deja sin efecto la opción (b) de DA-1 y deja constancia del fundamento
  para no reintroducir un motor con CGO solo por cifrado.
