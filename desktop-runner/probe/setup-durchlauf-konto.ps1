# Läuft im Standardkonto, gestartet von setup-durchlauf.ps1. Exit-Code ist die Zahl der Fehler.
$ErrorActionPreference = 'Stop'
$hier = Split-Path -Parent $MyInvocation.MyCommand.Path
$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
# Die Umgebung kommt vom Konto der CI; die Ordner dieses Kontos stehen in seinem Profil.
$profil = (Get-ItemProperty "HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\$sid").ProfileImagePath
$env:USERPROFILE = $profil
$env:LOCALAPPDATA = "$profil\AppData\Local"
$env:APPDATA = "$profil\AppData\Roaming"
$env:TEMP = "$env:LOCALAPPDATA\Temp"; $env:TMP = $env:TEMP
New-Item -ItemType Directory -Force $env:TEMP | Out-Null

$ziel = Join-Path $env:LOCALAPPDATA 'Programs\JanuaPort\Laeufer'
$schluessel = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\JanuaPort'
$aufgabe = "JanuaPort-Desktop-$sid"
$summen = @(Get-Content "$hier\summen.txt")
$rueckfall = (Get-Content "$hier\weg.txt") -eq 'rueckfall'
$run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$script:fehler = 0

function Pruefe([string]$Name, [scriptblock]$Bedingung) {
    try { $ok = [bool](& $Bedingung) } catch { $ok = $false; Write-Host "      $($_.Exception.Message)" }
    if (-not $ok) { $script:fehler++ }
    Write-Host ("{0}  {1}" -f $(if ($ok) { 'OK    ' } else { 'FEHLER' }), $Name)
}
function Setup([string]$Exe, [string[]]$Argumente) {
    $err = "$env:TEMP\setup-err.txt"; $aus = "$env:TEMP\setup-aus.txt"
    $p = Start-Process -FilePath $Exe -ArgumentList $Argumente -WorkingDirectory $hier -PassThru `
        -RedirectStandardError $err -RedirectStandardOutput $aus
    $null = $p.Handle
    if (-not $p.WaitForExit(180000)) { Write-Host "      ${Exe}: Zeitlimit"; return -1 }
    Write-Host "      $(Split-Path -Leaf $Exe) $Argumente -> $($p.ExitCode) $(Get-Content $err -ErrorAction SilentlyContinue)"
    $p.ExitCode
}
function Laeufer { @(Get-Process -Name desktop-runner -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq "$ziel\desktop-runner.exe" }) }
# Angemeldet ist je nach Weg die Aufgabe oder der Run-Wert beider Programme.
function Angemeldet {
    if ($rueckfall) {
        $w = Get-ItemProperty $run -ErrorAction SilentlyContinue
        return $w.JanuaPortDesktopLaeufer -like "*$ziel\desktop-runner.exe* run" -and $w.JanuaPortBedienfeld -like "*$ziel\jnpt-bedienfeld.exe*"
    }
    schtasks /query /tn $aufgabe 2>$null | Out-Null
    $LASTEXITCODE -eq 0
}
function Abgemeldet {
    $w = Get-ItemProperty $run -ErrorAction SilentlyContinue
    schtasks /query /tn $aufgabe 2>$null | Out-Null
    $LASTEXITCODE -ne 0 -and -not $w.JanuaPortDesktopLaeufer -and -not $w.JanuaPortBedienfeld
}
function Summe([string]$Datei) { (Get-FileHash $Datei -Algorithm SHA256).Hash.ToLowerInvariant() }
function Steht([string]$Version, [string]$Summe) {
    Pruefe "Version $Version eingetragen" { (Get-ItemProperty $schluessel).DisplayVersion -eq $Version }
    Pruefe 'Laeufer mit erwarteter Pruefsumme' { (Summe "$ziel\desktop-runner.exe") -eq $Summe }
    Pruefe 'Bedienfeld und Setup-Kopie da' { (Test-Path "$ziel\jnpt-bedienfeld.exe") -and (Test-Path "$ziel\JanuaPort-Setup.exe") }
    Pruefe 'kein Rest .neu oder .alt' { -not (Test-Path "$ziel.neu") -and -not (Test-Path "$ziel.alt") }
    Start-Sleep 3
    Pruefe 'Laeufer laeuft aus dem Programmordner' { (Laeufer).Count -eq 1 }
}

$erhoeht = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if ($erhoeht) { Write-Host 'Abbruch: erhoeht'; exit 100 }

try {
    Write-Host "1. Installieren"
    Pruefe 'still endet mit 0' { (Setup "$hier\setup-1.exe" 'still') -eq 0 }
    Steht '0.1.0' $summen[0]
    Pruefe 'Autostart angemeldet' { Angemeldet }
    Pruefe 'Startmenue-Verknuepfung' { Test-Path (Join-Path ([Environment]::GetFolderPath('Programs')) 'JanuaPort\JanuaPort.lnk') }

    Write-Host "2. Aktualisieren"
    Pruefe 'still endet mit 0' { (Setup "$hier\setup-2.exe" 'still') -eq 0 }
    Steht '0.2.0' $summen[1]
    Pruefe 'Autostart angemeldet' { Angemeldet }

    Write-Host "3. Fehlschlag mit Rueckweg"
    Pruefe 'kaputter Laeufer endet mit 5' { (Setup "$hier\setup-3.exe" 'still') -eq 5 }
    Steht '0.2.0' $summen[1]

    Write-Host "4. Aeltere Version"
    Pruefe 'endet mit 3' { (Setup "$hier\setup-1.exe" 'still') -eq 3 }
    Steht '0.2.0' $summen[1]

    Write-Host "5. Entfernen mit der Kopie im Programmordner"
    Pruefe 'entfernen still endet mit 0' { (Setup "$ziel\JanuaPort-Setup.exe" @('entfernen', 'still')) -eq 0 }
    Start-Sleep 3
    Pruefe 'Programmordner weg' { -not (Test-Path $ziel) -and -not (Test-Path "$ziel.neu") -and -not (Test-Path "$ziel.alt") }
    Pruefe 'Eintrag weg' { -not (Test-Path $schluessel) }
    Pruefe 'Autostart weg' { Abgemeldet }
    Pruefe 'Startmenue-Verknuepfung weg' { -not (Test-Path (Join-Path ([Environment]::GetFolderPath('Programs')) 'JanuaPort\JanuaPort.lnk')) }
    Pruefe 'kein Laeufer mehr' { @(Get-Process -Name desktop-runner, jnpt-bedienfeld -ErrorAction SilentlyContinue | Where-Object { $_.Path -like "$profil\*" }).Count -eq 0 }
}
catch { $script:fehler++; Write-Host "ABBRUCH: $($_.Exception.Message)" }
if ($script:fehler) {
    Write-Host 'Diagnose'
    schtasks /query /tn $aufgabe /v /fo list 2>&1 | Out-Host
    Get-ChildItem -Recurse (Split-Path $ziel) -ErrorAction SilentlyContinue | ForEach-Object { Write-Host "      $($_.FullName)" }
}
Write-Host "Ergebnis: $script:fehler Fehler"
exit $script:fehler
