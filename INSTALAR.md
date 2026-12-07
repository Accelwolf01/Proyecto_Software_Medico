# Instalar y probar el sistema

No hace falta compilar nada ni tener Go instalado.

## Windows 10/11 (64 bits)

1. Descarga el instalador:
   [`dist/consultorios_setup_1.0.0.1.exe`](dist/consultorios_setup_1.0.0.1.exe)
2. Ejecútalo y sigue el asistente.
3. Deja marcadas las tareas que necesites:
   - **Servicio de Windows**: el equipo queda como servidor y arranca solo.
   - **Firewall**: permite que otros puestos de la red local se conecten.
   - **Acceso directo**: crea el icono en el escritorio.
4. Al terminar se abre el asistente de configuración en el navegador. Allí se
   crea el usuario administrador y se elige el perfil del consultorio.

## Verificar la descarga

```powershell
Get-FileHash .\consultorios_setup_1.0.0.1.exe -Algorithm SHA256
```

Debe devolver:

```text
8F203F6983D451513009FD9745166070439602B9D2F4FCFF2C6EFE0B553AAFB1
```

## Dónde quedan los datos

- Programa: `C:\Program Files\Sistema de Consultorios`
- Datos, adjuntos y respaldos: `%ProgramData%\Consultorios\data`
- Registro del servicio: `%ProgramData%\Consultorios\data\servicio.log`

## Requisitos

- Windows 10/11 de 64 bits.
- Un puerto libre en la red local (el instalador lo elige).
- Para usar varios puestos, todos deben estar en la misma red.

> **Importante:** la base de datos y los respaldos **no están cifrados** en esta
> versión (ADR 0021 y ADR 0033). Activa el cifrado de disco del sistema
> operativo (BitLocker) y custodia los respaldos en un medio seguro.

Para compilar, desarrollar o conocer la arquitectura, ver `README.md` y
`documentation/DOCUMENTACION.md`.
