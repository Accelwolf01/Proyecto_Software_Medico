# ADR 0007 — Idioma de la interfaz: español

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El sistema está destinado a personal de consultorio en Colombia: secretaría,
médicos, odontólogos y el dueño del consultorio. Una interfaz en otro idioma
agrega una barrera de uso que el producto no puede permitirse.

## Decisión

Toda la **interfaz de usuario** se escribe en **español**.

## Consecuencias

- Los textos de pantalla, los mensajes de error visibles, las etiquetas y la
  ayuda **en la interfaz** van en español.
- Esto **no** alcanza a los identificadores de código (ADR 0009) ni a los
  comentarios (ADR 0010), que siguen reglas propias.
- Toda cadena literal nueva que el usuario vaya a leer debe nacer en español,
  no traducirse después.
