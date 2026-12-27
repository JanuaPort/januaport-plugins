# Tests der Werkzeuge des Release-Setups (JanuaPort/januaport#2136): Signaturprüfung, Gegenprobe, Bau.
# Alles mit Testdateien; echte Authenticode-Fälle nur unter Windows. -Tools zeigt auf eine verfälschte Kopie.
[CmdletBinding()]
param([string]$Tools = (Join-Path $PSScriptRoot '..\tools'), [string]$Only = '*')
$ErrorActionPreference = 'Stop'
$pruefen = Join-Path $Tools 'signatur-pruefen.ps1'
$gegenprobe = Join-Path $Tools 'setup-gegenprobe.ps1'
$bauen = Join-Path $Tools 'setup-bauen.ps1'

function Assert-Rejected {
    param([scriptblock]$Action, [string]$Reason)
    try { & $Action | Out-Null }
    catch {
        if ($_.Exception.Message -cnotlike "$Reason*") { throw "wrong_rejection: $($_.Exception.Message)" }
        return
    }
    throw "forbidden_operation_accepted: $Reason"
}

# Ersatz für Get-AuthenticodeSignature: Status und Unterzeichner je Dateiname. Die Funktion verdeckt das Cmdlet nur
# im Testblock; die echten Fälle stehen unten.
function New-Signatur {
    param([string]$Status, [string]$Name)
    $zertifikat = $null
    if ($Name) {
        $zertifikat = [pscustomobject]@{ Name = $Name }
        $zertifikat | Add-Member -MemberType ScriptMethod -Name GetNameInfo -Value { $this.Name }
    }
    [pscustomobject]@{ Status = $Status; SignerCertificate = $zertifikat }
}

function Invoke-MitSignaturen {
    param([hashtable]$Signaturen, [string[]]$Dateien)
    function Get-AuthenticodeSignature {
        param([string]$LiteralPath)
        $Signaturen[(Split-Path $LiteralPath -Leaf)]
    }
    & $pruefen -Datei $Dateien
}

$root = Join-Path ([IO.Path]::GetTempPath()) ('jnpt-setup-release-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory $root | Out-Null
try {
    function Neue-Datei([string]$Name, [int]$Laenge) {
        $pfad = Join-Path $root $Name
        $bytes = [byte[]]::new($Laenge)
        [Random]::new().NextBytes($bytes)
        [IO.File]::WriteAllBytes($pfad, $bytes)
        $pfad
    }
    $a = Neue-Datei 'desktop-runner.exe' 60000
    $b = Neue-Datei 'jnpt-bedienfeld.exe' 40000
    $gut = New-Signatur 'Valid' 'JanuaPort GmbH'

    $tests = [ordered]@{
        signatur_beide_gut = {
            Invoke-MitSignaturen @{ 'desktop-runner.exe' = $gut; 'jnpt-bedienfeld.exe' = $gut } @($a, $b)
        }
        signatur_nur_genau_unsere_firma = {
            foreach ($name in 'januaport gmbh', 'JanuaPort GmbH (Test)', 'JanuaPort', 'Microsoft Corporation', '') {
                $fremd = New-Signatur 'Valid' $name
                Assert-Rejected { Invoke-MitSignaturen @{ 'desktop-runner.exe' = $fremd; 'jnpt-bedienfeld.exe' = $gut } @($a, $b) } 'publisher_invalid'
                # Auch die zweite Datei zählt.
                Assert-Rejected { Invoke-MitSignaturen @{ 'desktop-runner.exe' = $gut; 'jnpt-bedienfeld.exe' = $fremd } @($a, $b) } 'publisher_invalid'
            }
        }
        signatur_ungueltig_trotz_name = {
            foreach ($status in 'NotSigned', 'HashMismatch', 'NotTrusted', 'UnknownError') {
                $kaputt = New-Signatur $status 'JanuaPort GmbH'
                Assert-Rejected { Invoke-MitSignaturen @{ 'desktop-runner.exe' = $gut; 'jnpt-bedienfeld.exe' = $kaputt } @($a, $b) } 'signature_invalid'
            }
        }
        signatur_datei_fehlt = {
            Assert-Rejected { Invoke-MitSignaturen @{ 'desktop-runner.exe' = $gut } @($a, (Join-Path $root 'fehlt.exe')) } 'signature_file_missing'
        }
        signatur_echt_unsigniert = {
            if (-not $IsWindows) { Write-Host 'SKIP echte Authenticode-Fälle nur unter Windows'; return }
            $quelle = Join-Path $root 'leer.go'
            Set-Content -LiteralPath $quelle -Value "package main`n`nfunc main() {}"
            $unsigniert = Join-Path $root 'unsigniert.exe'
            go build -o $unsigniert $quelle
            if ($LASTEXITCODE -ne 0) { throw 'build_failed' }
            Assert-Rejected { & $pruefen -Datei $unsigniert } 'signature_invalid'
        }
        signatur_echt_fremd = {
            if (-not $IsWindows) { Write-Host 'SKIP echte Authenticode-Fälle nur unter Windows'; return }
            # Gültig signiert, aber von Microsoft.
            Assert-Rejected { & $pruefen -Datei (Join-Path $PSHOME 'pwsh.exe') } 'publisher_invalid'
        }
        gegenprobe_bytegleich = {
            $setup = Join-Path $root 'setup.bin'
            $inhalt = [byte[]]([IO.File]::ReadAllBytes((Neue-Datei 'kopf' 500)) + [IO.File]::ReadAllBytes($a) +
                [IO.File]::ReadAllBytes((Neue-Datei 'mitte' 33)) + [IO.File]::ReadAllBytes($b) + [IO.File]::ReadAllBytes((Neue-Datei 'ende' 700)))
            [IO.File]::WriteAllBytes($setup, $inhalt)
            & $gegenprobe -Setup $setup -Programm $a, $b
            # Ein Byte im eingebetteten Läufer bzw. Bedienfeld genügt.
            foreach ($position in 500, (500 + 60000 + 33 + 39999)) {
                $anders = [byte[]]$inhalt.Clone()
                $anders[$position] = [byte](($anders[$position] + 1) % 256)
                [IO.File]::WriteAllBytes($setup, $anders)
                Assert-Rejected { & $gegenprobe -Setup $setup -Programm $a, $b } 'nutzlast_fehlt'
            }
            [IO.File]::WriteAllBytes($setup, $inhalt)
            $leer = Join-Path $root 'leer.exe'
            [IO.File]::WriteAllBytes($leer, [byte[]]::new(0))
            Assert-Rejected { & $gegenprobe -Setup $setup -Programm $a, $leer } 'nutzlast_fehlt'
            Assert-Rejected { & $gegenprobe -Setup $setup -Programm $a, (Join-Path $root 'fehlt.exe') } 'nutzlast_fehlt'
        }
        bauen_bettet_ein_und_raeumt_auf = {
            $nutzlast = Join-Path $PSScriptRoot '..\cmd\setup\nutzlast'
            $setup = Join-Path $root 'JanuaPort-Setup.exe'
            & $bauen -Version 9.8.7 -Laeufer $a -Bedienfeld $b -Aus $setup
            & $gegenprobe -Setup $setup -Programm $a, $b
            $text = [Text.Encoding]::Latin1.GetString([IO.File]::ReadAllBytes($setup))
            foreach ($datei in $a, $b) {
                if (-not $text.Contains((Get-FileHash $datei -Algorithm SHA256).Hash.ToLowerInvariant())) { throw 'pruefsumme_fehlt' }
            }
            if (@(Get-ChildItem -LiteralPath $nutzlast -Force).Name -join ',' -cne '.gitignore') { throw 'nutzlast_blieb_liegen' }
            Assert-Rejected { & $bauen -Version 'x' -Laeufer $a -Bedienfeld $b -Aus $setup } 'Cannot validate argument'
        }
    }

    foreach ($name in $tests.Keys) {
        if ($name -notlike $Only) { continue }
        try { & $tests[$name] | Out-Null } catch { Write-Host "FAIL $name"; throw }
        Write-Host "PASS $name"
    }
} finally {
    Remove-Item -LiteralPath $root -Recurse -Force
}
