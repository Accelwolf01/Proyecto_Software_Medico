@echo off
REM Script para instalar el servicio de Windows
REM Uso: service_install.bat <ruta_instalacion>

set INSTALL_DIR=%~1
if "%INSTALL_DIR%"=="" (
    echo Uso: %0 ^<ruta_instalacion^>
    exit /b 1
)

set EXE_PATH=%INSTALL_DIR%\consultorios.exe
REM El servicio corre como SYSTEM: su %LOCALAPPDATA% no es el del usuario que
REM instala. Los datos van a ProgramData, que es de la máquina y sobrevive a
REM cualquier cambio de cuenta.
set DATA_DIR=%ProgramData%\Consultorios\data
set SERVICE_NAME=ConsultoriosServer
set DISPLAY_NAME=Sistema de Consultorios - Servidor
set PORT=8080
if exist "%INSTALL_DIR%\server_port.txt" set /p PORT=<"%INSTALL_DIR%\server_port.txt"

echo Instalando servicio "%DISPLAY_NAME%"...
echo Ejecutable: %EXE_PATH%
echo Directorio de datos: %DATA_DIR%

REM Verificar que el ejecutable existe
if not exist "%EXE_PATH%" (
    echo ERROR: No se encuentra %EXE_PATH%
    exit /b 1
)

REM Crear directorio de datos si no existe
mkdir "%ProgramData%\Consultorios\data" 2>nul
mkdir "%ProgramData%\Consultorios\data\attachments" 2>nul
mkdir "%ProgramData%\Consultorios\data\documents" 2>nul
mkdir "%ProgramData%\Consultorios\backups" 2>nul

REM Instalar servicio usando sc.exe (requiere admin)
sc.exe create "%SERVICE_NAME%" binPath= "\"%EXE_PATH%\" -data \"%DATA_DIR%\" -addr 0.0.0.0:%PORT%" start= auto DisplayName= "%DISPLAY_NAME%"

if %errorlevel% neq 0 (
    echo ERROR: No se pudo crear el servicio. Ejecute como administrador.
    exit /b 1
)

REM Configurar descripción del servicio
sc.exe description "%SERVICE_NAME%" "Servidor del Sistema de Consultorios. Expone la API en el puerto %PORT% para clientes en red local."

REM Configurar recuperación ante fallos (reiniciar tras 1 min, luego 5 min, luego 10 min)
sc.exe failure "%SERVICE_NAME%" reset= 86400 actions= restart/60000/restart/300000/restart/600000

echo Servicio instalado correctamente.
echo Iniciando servicio...
net start "%SERVICE_NAME%"

if %errorlevel% neq 0 (
    echo ADVERTENCIA: El servicio se instaló pero no pudo iniciarse automáticamente.
    echo Intente iniciarlo manualmente desde services.msc
) else (
    echo Servicio iniciado correctamente.
)

exit /b 0