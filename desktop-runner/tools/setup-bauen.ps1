# Baut JanuaPort-Setup.exe aus den beiden EXE (JanuaPort/januaport#2136). Release und probe/setup-durchlauf.ps1
# nutzen dasselbe Skript. Es prüft keine Signaturen: Das Release ruft davor signatur-pruefen.ps1 auf.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidatePattern('\A[0-9]+\.[0-9]+\.[0-9]+\z')][string]$Version,
    [Parameter(Mandatory)][string]$Laeufer,
    [Parameter(Mandatory)][string]$Bedienfeld,
    [Parameter(Mandatory)][string]$Aus
)
$ErrorActionPreference = 'Stop'
$modul = Split-Path $PSScriptRoot -Parent
$nutzlast = Join-Path $modul 'cmd/setup/nutzlast'
# Vor dem Wechsel in das Modul auflösen: go läuft dort, die Pfade gelten beim Aufrufer.
$Laeufer = (Resolve-Path -LiteralPath $Laeufer).ProviderPath
$Bedienfeld = (Resolve-Path -LiteralPath $Bedienfeld).ProviderPath
$Aus = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Aus)
$ziele = @{ (Join-Path $nutzlast 'desktop-runner.exe') = $Laeufer; (Join-Path $nutzlast 'jnpt-bedienfeld.exe') = $Bedienfeld }

$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
function Summe([string]$Datei) { (Get-FileHash -LiteralPath $Datei -Algorithm SHA256).Hash.ToLowerInvariant() }
try {
    foreach ($ziel in $ziele.GetEnumerator()) { Copy-Item -LiteralPath $ziel.Value -Destination $ziel.Key -Force }
    $ld = "-H=windowsgui -X main.version=$Version " +
          "-X main.pruefsummeLaeufer=$(Summe $Laeufer) -X main.pruefsummeBedienfeld=$(Summe $Bedienfeld)"
    Push-Location $modul
    try {
        go build -trimpath -tags nutzlast -ldflags $ld -o $Aus ./cmd/setup
        if ($LASTEXITCODE -ne 0) { throw 'setup_build_failed' }
    } finally { Pop-Location }
    & (Join-Path $PSScriptRoot 'setup-gegenprobe.ps1') -Setup $Aus -Programm $Laeufer, $Bedienfeld
} finally {
    foreach ($ziel in $ziele.Keys) { Remove-Item -LiteralPath $ziel -ErrorAction SilentlyContinue }
}
