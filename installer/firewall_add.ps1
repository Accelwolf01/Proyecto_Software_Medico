<# 
.SYNOPSIS
    Configura la regla de Firewall de Windows para permitir conexiones entrantes
    al puerto del servidor de consultorios.
    Diseñado para ejecutarse durante la instalación del Sistema de Consultorios.
#>

param()

# El puerto lo definio el instalador en server_port.txt, junto a este script.
$PortFile = Join-Path $PSScriptRoot 'server_port.txt'
$Port = 8080
if (Test-Path $PortFile) {
    $leido = (Get-Content $PortFile -Raw).Trim()
    if ($leido -match '^\d+$') { $Port = [int]$leido }
}

$RuleName = "Sistema de Consultorios - Puerto $Port (TCP)"
$DiscoveryRule = "Sistema de Consultorios - Descubrimiento (UDP 5353)"
$Protocol = "TCP"
$Profile = "Domain,Private,Public"
$Action = "Allow"
$Direction = "Inbound"
$Program = Join-Path $PSScriptRoot 'consultorios.exe'
$Description = "Permite conexiones de clientes en red local al servidor de consultorios (puerto $Port)."

Write-Host "Configurando regla de firewall: $RuleName" -ForegroundColor Cyan

# Al reinstalar en otro puerto quedan reglas viejas abiertas. Se quitan todas las
# de este producto para que sobreviva solo la del puerto actual: una regla
# abierta que ya nadie usa es superficie de ataque que no se ve en la pantalla
# del instalador.
Get-NetFirewallRule -DisplayName 'Sistema de Consultorios - Puerto *' -ErrorAction SilentlyContinue |
    Where-Object { $_.DisplayName -ne $RuleName } |
    Remove-NetFirewallRule -ErrorAction SilentlyContinue

# Verificar si ya existe la regla
$ExistingRule = Get-NetFirewallRule -DisplayName $RuleName -ErrorAction SilentlyContinue

if ($ExistingRule) {
    Write-Host "La regla ya existe. Actualizando..." -ForegroundColor Yellow
    Set-NetFirewallRule -DisplayName $RuleName -Enabled True -Action $Action -Direction $Direction -Protocol $Protocol -LocalPort $Port -Profile $Profile -Program $Program -Description $Description
} else {
    Write-Host "Creando nueva regla..." -ForegroundColor Green
    New-NetFirewallRule -DisplayName $RuleName -Enabled True -Action $Action -Direction $Direction -Protocol $Protocol -LocalPort $Port -Profile $Profile -Program $Program -Description $Description
}

if ($?) {
    Write-Host "Regla de firewall configurada correctamente." -ForegroundColor Green
    Write-Host "  Puerto: $Port/$Protocol" -ForegroundColor Gray
    Write-Host "  Perfiles: $Profile" -ForegroundColor Gray
    Write-Host "  Programa: $Program" -ForegroundColor Gray
} else {
    Write-Host "ERROR: No se pudo configurar la regla de firewall." -ForegroundColor Red
    Write-Host "Ejecute PowerShell como administrador e intente manualmente:" -ForegroundColor Yellow
    Write-Host "  New-NetFirewallRule -DisplayName '$RuleName' -Direction Inbound -Protocol TCP -LocalPort $Port -Action Allow -Profile Domain,Private,Public" -ForegroundColor Gray
    exit 1
}

# El descubrimiento automatico del servidor usa mDNS sobre UDP 5353. Windows
# bloquea ese trafico en un equipo recien instalado, asi que el boton «Buscar en
# la red» del asistente no encuentra nada aunque el servidor este anunciandose.
# La regla vale para el mismo programa: sin ella el puesto solo puede emparejarse
# escribiendo la direccion a mano.
$DiscoveryDescription = "Permite descubrir el servidor de consultorios en la red local (mDNS, UDP 5353)."
$DiscoveryRuleActual = Get-NetFirewallRule -DisplayName $DiscoveryRule -ErrorAction SilentlyContinue

if ($DiscoveryRuleActual) {
    Set-NetFirewallRule -DisplayName $DiscoveryRule -Enabled True -Action $Action -Direction $Direction -Protocol "UDP" -LocalPort 5353 -Profile $Profile -Program $Program -Description $DiscoveryDescription
} else {
    New-NetFirewallRule -DisplayName $DiscoveryRule -Enabled True -Action $Action -Direction $Direction -Protocol "UDP" -LocalPort 5353 -Profile $Profile -Program $Program -Description $DiscoveryDescription
}

if ($?) {
    Write-Host "Regla de descubrimiento configurada (UDP 5353)." -ForegroundColor Green
    exit 0
} else {
    Write-Host "ADVERTENCIA: no se pudo abrir UDP 5353; el puesto puede emparejarse escribiendo la direccion." -ForegroundColor Yellow
    exit 0
}
