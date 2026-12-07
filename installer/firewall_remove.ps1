<# 
.SYNOPSIS
    Elimina la regla de Firewall de Windows creada para el Sistema de Consultorios.
    Diseñado para ejecutarse durante la desinstalación.
#>

param()

# Se borran todas las reglas del producto, sin depender del puerto: pudo haberse
# instalado con uno y desinstalarse despues de cambiarlo. El patron cubre tambien
# la regla de descubrimiento (UDP 5353).
$Patron = "Sistema de Consultorios - *"

Write-Host "Eliminando reglas de firewall: $Patron" -ForegroundColor Cyan

$Reglas = Get-NetFirewallRule -DisplayName $Patron -ErrorAction SilentlyContinue

if ($Reglas) {
    $Reglas | ForEach-Object {
        Write-Host "  Quitando: $($_.DisplayName)" -ForegroundColor Gray
        Remove-NetFirewallRule -DisplayName $_.DisplayName -ErrorAction SilentlyContinue
    }
    if ($?) {
        Write-Host "Regla de firewall eliminada correctamente." -ForegroundColor Green
        exit 0
    } else {
        Write-Host "ERROR: No se pudo eliminar la regla de firewall." -ForegroundColor Red
        exit 1
    }
} else {
    Write-Host "La regla no existe (ya fue eliminada o nunca se creó)." -ForegroundColor Yellow
    exit 0
}
