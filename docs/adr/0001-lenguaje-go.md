# ADR 0001 — Lenguaje: Go

- **Estado:** aceptada
- **Fecha:** 2026-10-17
- **Fase:** 0

## Contexto

El producto se entrega a consultorios pequeños que no tienen personal técnico.
El despliegue tiene que ser un archivo que se copia y se ejecuta, sin instalar
runtimes ni compiladores, y con la posibilidad de compilar para Linux desde el
mismo código.

## Decisión

Implementar el sistema en **Go**.

## Consecuencias

- Un binario único y estático: no hay runtime ni dependencias que instalar.
- El servidor HTTP vive en la biblioteca estándar, sin framework.
- La compilación cruzada a Linux no cuesta nada: es cambiar `GOOS`.
- El driver de SQLite elegido es puro en Go, así que no hace falta un compilador
  de C (ver ADR 0002 y §7 de la hoja de ruta).
