# Vor dem Einbetten ins Setup (JanuaPort/januaport#2136): Jede Datei ist nach Authenticode gültig signiert und
# der Unterzeichner heißt genau „JanuaPort GmbH“. Eigener Schritt vor setup-bauen.ps1, ohne Ausnahmen.
[CmdletBinding()]
param([Parameter(Mandatory)][string[]]$Datei)
$ErrorActionPreference = 'Stop'

foreach ($pfad in $Datei) {
    if (-not (Test-Path -LiteralPath $pfad -PathType Leaf)) { throw "signature_file_missing: $pfad" }
    $signatur = Get-AuthenticodeSignature -LiteralPath $pfad
    if ("$($signatur.Status)" -cne 'Valid') { throw "signature_invalid: $pfad" }
    $zertifikat = $signatur.SignerCertificate
    if (-not $zertifikat -or
        $zertifikat.GetNameInfo([Security.Cryptography.X509Certificates.X509NameType]::SimpleName, $false) -cne 'JanuaPort GmbH') {
        throw "publisher_invalid: $pfad"
    }
    Write-Host "Signatur geprüft: $pfad"
}
