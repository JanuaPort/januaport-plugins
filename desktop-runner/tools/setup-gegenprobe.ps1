# Gegenprobe zum Setup (JanuaPort/januaport#2136): Jedes Programm steht byte-gleich und am Stück im Setup.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Setup, [Parameter(Mandatory)][string[]]$Programm)
$ErrorActionPreference = 'Stop'

# Latin-1 bildet jedes Byte auf genau ein Zeichen ab; so sucht die ordinale Zeichensuche Bytes.
function Read-Bytes([string]$Pfad) {
    if (-not (Test-Path -LiteralPath $Pfad -PathType Leaf)) { throw "nutzlast_fehlt: $Pfad" }
    [Text.Encoding]::Latin1.GetString([IO.File]::ReadAllBytes((Resolve-Path -LiteralPath $Pfad).ProviderPath))
}

$inhalt = Read-Bytes $Setup
foreach ($pfad in $Programm) {
    $teil = Read-Bytes $pfad
    if ($teil.Length -eq 0 -or $inhalt.IndexOf($teil, [StringComparison]::Ordinal) -lt 0) { throw "nutzlast_fehlt: $pfad" }
    Write-Host "Byte-gleich im Setup: $pfad"
}
