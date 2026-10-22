<# 
.SYNOPSIS
    Elimina la regla de Firewall de Windows creada para el Sistema de Consultorios.
    Diseñado para ejecutarse durante la desinstalación.
#>

param()

$RuleName = "Sistema de Consultorios - Puerto 8080 (TCP)"

Write-Host "Eliminando regla de firewall: $RuleName" -ForegroundColor Cyan

$ExistingRule = Get-NetFirewallRule -DisplayName $RuleName -ErrorAction SilentlyContinue

if ($ExistingRule) {
    Remove-NetFirewallRule -DisplayName $RuleName -ErrorAction SilentlyContinue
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