@echo off
REM Script para desinstalar el servicio de Windows
REM Uso: service_uninstall.bat <ruta_instalacion>

set INSTALL_DIR=%~1
set SERVICE_NAME=ConsultoriosServer

echo Desinstalando servicio "%SERVICE_NAME%"...

REM Detener servicio si está corriendo
sc.exe query "%SERVICE_NAME%" >nul 2>&1
if %errorlevel% equ 0 (
    echo Deteniendo servicio...
    net stop "%SERVICE_NAME%" >nul 2>&1
    timeout /t 3 /nobreak >nul
)

REM Eliminar servicio
sc.exe delete "%SERVICE_NAME%"

if %errorlevel% neq 0 (
    echo ERROR: No se pudo eliminar el servicio. Ejecute como administrador.
    exit /b 1
)

echo Servicio desinstalado correctamente.
exit /b 0