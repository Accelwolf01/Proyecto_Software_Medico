@echo off
REM ============================================================
REM  Actualiza el binario instalado en Program Files
REM  Ejecutar como ADMINISTRADOR (click derecho -> Ejecutar como administrador)
REM ============================================================

set "REPO_EXE=D:\GitHub\Proyecto_Software_Medico\consultorios.exe"
set "INST_DIR=C:\Program Files\Sistema de Consultorios"
set "INST_EXE=%INST_DIR%\consultorios.exe"
set "DATA_DIR=%LOCALAPPDATA%\Consultorios\data"

echo.
echo ============================================================
echo  ACTUALIZANDO SISTEMA DE CONSULTORIOS
echo ============================================================
echo.

REM Verificar que existe el binario nuevo
if not exist "%REPO_EXE%" (
    echo ERROR: No se encuentra %REPO_EXE%
    echo Compile primero con: go build -o consultorios.exe ./cmd/app
    pause
    exit /b 1
)

REM Verificar carpeta de instalacion
if not exist "%INST_DIR%" (
    echo ERROR: No existe %INST_DIR%
    echo ¿Instaló la aplicación previamente?
    pause
    exit /b 1
)

echo [1/4] Parando proceso/servicio actual...
taskkill /F /IM consultorios.exe >nul 2>&1
sc stop ConsultoriosServer >nul 2>&1
timeout /t 2 /nobreak >nul

echo [2/4] Copiando binario nuevo...
copy /Y "%REPO_EXE%" "%INST_EXE%" >nul
if %errorlevel% neq 0 (
    echo ERROR: No se pudo copiar (¿ejecutó como administrador?)
    pause
    exit /b 1
)

echo [3/4] Verificando puerto...
set "PUERTO=8080"
if exist "%INST_DIR%\server_port.txt" (
    set /p PUERTO=<"%INST_DIR%\server_port.txt"
)
echo      Puerto: %PUERTO%

echo [4/4] Arrancando servidor...
if not exist "%DATA_DIR%" mkdir "%DATA_DIR%"
start "" /min "%INST_EXE%" -data "%DATA_DIR%" -addr 0.0.0.0:%PUERTO%

echo.
echo Esperando a que levante el puerto...
powershell -NoProfile -Command "$fin = (Get-Date).AddSeconds(20); while ((Get-Date) -lt $fin) { if (Get-NetTCPConnection -LocalPort %PUERTO% -State Listen -ErrorAction SilentlyContinue) { exit 0 }; Start-Sleep -Milliseconds 500 }; exit 1"
if %errorlevel% neq 0 (
    echo ADVERTENCIA: El servidor no respondió en %PUERTO% en 20s.
    echo Revise la ventana minimizada de consultorios.exe.
) else (
    echo Servidor listo en https://localhost:%PUERTO%
    start "" "https://localhost:%PUERTO%"
)

echo.
echo ============================================================
echo  LISTO
echo ============================================================
pause