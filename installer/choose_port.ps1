<#
.SYNOPSIS
    Elige el puerto del servidor y lo deja en server_port.txt, junto al ejecutable.

.DESCRIPTION
    El puerto 8080 es de los mas disputados en Windows: lo usan Apache, Tomcat,
    XAMPP y varios servicios. Si el instalador lo fija a ciegas, el servidor no
    arranca y el usuario ve una pagina que no es la suya.

    Este script deja escrito un puerto libre en server_port.txt. Si el archivo ya
    existe se respeta, para que una reinstalacion no mueva el puerto y rompa los
    clientes ya emparejados.
#>

param(
    [int]$Start = 8080,
    [int]$End = 8099
)

$PortFile = Join-Path $PSScriptRoot 'server_port.txt'

if (Test-Path $PortFile) {
    $actual = (Get-Content $PortFile -Raw).Trim()
    if ($actual -match '^\d+$') {
        Write-Host "Puerto ya configurado: $actual" -ForegroundColor Gray
        exit 0
    }
}

for ($p = $Start; $p -le $End; $p++) {
    $ocupado = Get-NetTCPConnection -LocalPort $p -State Listen -ErrorAction SilentlyContinue
    if (-not $ocupado) {
        Set-Content -Path $PortFile -Value $p -Encoding ascii
        Write-Host "Puerto del servidor: $p" -ForegroundColor Green
        exit 0
    }
    Write-Host "Puerto $p ocupado, se prueba el siguiente." -ForegroundColor Yellow
}

Write-Host "ERROR: no se encontro un puerto libre entre $Start y $End." -ForegroundColor Red
exit 1
