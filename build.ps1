# Construye el mismo binario para Windows y para Linux desde una sola fuente.
#
# Uso:
#   .\build.ps1                       # versión "dev", salida en dist\
#   .\build.ps1 -Version 1.0.0        # versión visible en /healthz y en el log
#
# CGO queda apagado a propósito: el cliente con WebView nativo lo necesita, pero
# el servidor no, y sin CGO el binario cruza de Windows a Linux sin toolchain
# adicional. En modo cliente, sin CGO, la aplicación cae al navegador del sistema
# (está documentado en AGENTS.md).
param(
    [string]$Version = "dev",
    [string]$OutDir = "dist"
)

$ErrorActionPreference = "Stop"
$repo = $PSScriptRoot
Push-Location $repo
try {
    if (-not (Test-Path $OutDir)) { New-Item -ItemType Directory -Path $OutDir | Out-Null }

    $ldflags = "-s -w -X github.com/Accelwolf01/Proyecto_Software_Medico/internal/version.Version=$Version"

    $targets = @(
        @{ OS = "windows"; Arch = "amd64"; Name = "consultorios_windows_amd64.exe" },
        @{ OS = "linux";   Arch = "amd64"; Name = "consultorios_linux_amd64" }
    )

    foreach ($target in $targets) {
        $env:CGO_ENABLED = "0"
        $env:GOOS = $target.OS
        $env:GOARCH = $target.Arch
        $destino = Join-Path $OutDir $target.Name
        Write-Host "Compilando $($target.OS)/$($target.Arch) -> $destino" -ForegroundColor Cyan
        go build -trimpath -ldflags $ldflags -o $destino ./cmd/app
        if ($LASTEXITCODE -ne 0) { throw "falló la compilación para $($target.OS)/$($target.Arch)" }
    }

    # La suma de verificación queda junto al binario: es lo que se compara cuando
    # se actualiza una instalación y se duda de la copia.
    foreach ($target in $targets) {
        $ruta = Join-Path $OutDir $target.Name
        $sha = (Get-FileHash $ruta -Algorithm SHA256).Hash
        "$sha  $($target.Name)" | Out-File -FilePath "$ruta.sha256" -Encoding ascii
        Write-Host "$($target.Name)  $sha" -ForegroundColor Green
    }
}
finally {
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
