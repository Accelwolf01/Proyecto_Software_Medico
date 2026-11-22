@echo off
REM Arranca el servidor si todavia no esta escuchando y abre el asistente de
REM configuracion en el navegador. Es el destino del acceso directo y del paso
REM final del instalador.
REM
REM El puerto lo elige el instalador y queda en server_port.txt: no se fija aca
REM porque el 8080 suele estar ocupado por otros servicios.
REM
REM Uso: start_server.bat

setlocal
set APP_DIR=%~dp0

REM Un puesto de trabajo ya emparejado no levanta un servidor local: el binario
REM abre el sistema del consultorio en el navegador y termina. Sin esta salida,
REM el acceso directo arrancaria un segundo servidor en el puesto y mostraria la
REM pantalla de configuracion inicial otra vez.
if exist "%LOCALAPPDATA%\Consultorios\client_config.json" (
    start "" "%APP_DIR%consultorios.exe" client
    endlocal
    exit /b 0
)

REM Mismo directorio que usa el servicio: los datos son de la máquina, no de la
REM cuenta que abrió el acceso directo.
set DATA_DIR=%ProgramData%\Consultorios\data
set PORT=8080
if exist "%APP_DIR%server_port.txt" set /p PORT=<"%APP_DIR%server_port.txt"
set URL=https://localhost:%PORT%

if not exist "%DATA_DIR%" mkdir "%DATA_DIR%"

REM Si el puerto ya esta escuchando (servicio de Windows o instancia abierta),
REM no se arranca un segundo proceso: solo se abre el navegador.
powershell -NoProfile -Command "if (Get-NetTCPConnection -LocalPort %PORT% -State Listen -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }"
if errorlevel 1 (
    start "" /min "%APP_DIR%consultorios.exe" -data "%DATA_DIR%" -addr 0.0.0.0:%PORT%

    REM Esperar hasta 20 segundos a que el servidor levante el puerto.
    powershell -NoProfile -Command "$fin = (Get-Date).AddSeconds(20); while ((Get-Date) -lt $fin) { if (Get-NetTCPConnection -LocalPort %PORT% -State Listen -ErrorAction SilentlyContinue) { exit 0 }; Start-Sleep -Milliseconds 500 }; exit 1"
    if errorlevel 1 (
        echo.
        echo El servidor no respondio en el puerto %PORT%.
        echo Revise la ventana minimizada de consultorios.exe o el visor de eventos.
        echo.
        pause
        exit /b 1
    )
)

start "" "%URL%"
endlocal
