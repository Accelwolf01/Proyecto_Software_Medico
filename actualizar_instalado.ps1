<# 
.SYNOPSIS
    Actualiza el binario instalado en "C:\Program Files\Sistema de Consultorios"

.DESCRIPTION
    Debe ejecutarse como ADMINISTRADOR (click derecho -> Ejecutar con PowerShell)
    Copia el consultorios.exe compilado en el repo al directorio de instalación,
    para el proceso/servicio actual y vuelve a arrancar el servidor.

.NOTES
    Requiere: PowerShell 5.1+ y ejecución de scripts habilitada
    Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass
#>

$RepoExe      = "D:\GitHub\Proyecto_Software_Medico\consultorios.exe"
$InstDir      = "C:\Program Files\Sistema de Consultorios"
$InstExe      = Join-Path $InstDir "consultorios.exe"
$DataDir      = Join-Path $env:LOCALAPPDATA "Consultorios\data"
$PortFile     = Join-Path $InstDir "server_port.txt"

Write-Host "`n============================================================" -ForegroundColor Cyan
Write-Host "  ACTUALIZANDO SISTEMA DE CONSULTORIOS" -ForegroundColor Cyan
Write-Host "============================================================`n" -ForegroundColor Cyan

# Verificar binario nuevo
if (-not (Test-Path $RepoExe)) {
    Write-Error "ERROR: No se encuentra $RepoExe"
    Write-Host "Compile primero con: go build -o consultorios.exe ./cmd/app"
    Read-Host "Presione Enter para salir"
    exit 1
}

# Verificar carpeta de instalación
if (-not (Test-Path $InstDir)) {
    Write-Error "ERROR: No existe $InstDir"
    Write-Host "¿Instaló la aplicación previamente?"
    Read-Host "Presione Enter para salir"
    exit 1
}

# 1. Parar proceso/servicio
Write-Host "[1/4] Parando proceso/servicio actual..." -ForegroundColor Yellow
Get-Process consultorios -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
$svc = Get-Service ConsultoriosServer -ErrorAction SilentlyContinue
if ($svc) { Stop-Service $svc -Force -ErrorAction SilentlyContinue }
Start-Sleep -Seconds 2

# 2. Copiar binario
Write-Host "[2/4] Copiando binario nuevo..." -ForegroundColor Yellow
try {
    Copy-Item $RepoExe $InstExe -Force -ErrorAction Stop
    Write-Host "      OK: $(Get-Item $InstExe | Select-Object -ExpandProperty Length) bytes" -ForegroundColor Green
} catch {
    Write-Error "ERROR copiando: $_  (¿ejecutó como administrador?)"
    Read-Host "Presione Enter para salir"
    exit 1
}

# 3. Puerto
$Puerto = "8080"
if (Test-Path $PortFile) { $Puerto = (Get-Content $PortFile).Trim() }
Write-Host "[3/4] Puerto: $Puerto" -ForegroundColor Yellow

# 4. Arrancar
Write-Host "[4/4] Arrancando servidor..." -ForegroundColor Yellow
if (-not (Test-Path $DataDir)) { New-Item -ItemType Directory -Path $DataDir -Force | Out-Null }
$proc = Start-Process -FilePath $InstExe -ArgumentList "-data","$DataDir","-addr","0.0.0.0:$Puerto" -WindowStyle Minimized -PassThru

Write-Host "`nEsperando a que levante el puerto $Puerto..." -ForegroundColor Yellow
$fin = (Get-Date).AddSeconds(20)
$ok = $false
while ((Get-Date) -lt $fin) {
    if (Get-NetTCPConnection -LocalPort $Puerto -State Listen -ErrorAction SilentlyContinue) { $ok = $true; break }
    Start-Sleep -Milliseconds 500
}

if (-not $ok) {
    Write-Warning "El servidor no respondió en $Puerto en 20s."
    Write-Host "Revise la ventana minimizada de consultorios.exe o el Visor de Eventos."
} else {
    Write-Host "`nServidor listo en https://localhost:$Puerto" -ForegroundColor Green
    Start-Process "https://localhost:$Puerto"
}

Write-Host "`n============================================================" -ForegroundColor Cyan
Write-Host "  LISTO" -ForegroundColor Cyan
Write-Host "============================================================`n" -ForegroundColor Cyan
Read-Host "Presione Enter para salir"