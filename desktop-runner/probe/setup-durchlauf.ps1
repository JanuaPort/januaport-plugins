# CI only (JanuaPort/januaport#2136): das Setup im echten Standardkonto, ohne Adminrechte und ohne Dialoge.
# Nutzlast sind die hier gebauten EXE (unsigniert); als kaputter Läufer dient ein Programm, das sofort endet.
# Schritte: installieren, aktualisieren, Fehlschlag mit Rückweg, ältere Version, entfernen.
# Eine Aufgabe mit InteractiveToken startet nur in einer Anmeldesitzung am Bildschirm, die eine Prüfmaschine ohne
# Sitzung nicht hat. Dann verweigert die Probe dem Konto das Anlegen von Aufgaben und misst den Autostart-Rückfall
# (HKCU Run); die Ausgabe nennt den Weg.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'ci_only' }
$dir = Join-Path (Get-Location) '.probe\setup'
New-Item -ItemType Directory -Force $dir, "$dir\konto" | Out-Null
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'

function Baue([string]$Aus, [string]$Ld, [string[]]$Rest) {
    go build -o $Aus -ldflags "-H=windowsgui $Ld" @Rest
    if ($LASTEXITCODE -ne 0) { throw 'build_failed' }
}
function Summe([string]$Datei) { (Get-FileHash $Datei -Algorithm SHA256).Hash.ToLowerInvariant() }

Baue "$dir\laeufer-1.exe" '-X main.version=0.1.0' @('.')
Baue "$dir\laeufer-2.exe" '-X main.version=0.2.0' @('.')
Baue "$dir\bedienfeld.exe" '' @('./cmd/bedienfeld')
Set-Content -LiteralPath "$dir\kaputt.go" -Value "package main`n`nimport `"os`"`n`nfunc main() { os.Exit(1) }"
Baue "$dir\kaputt.exe" '' @("$dir\kaputt.go")

$nutzlast = 'cmd\setup\nutzlast'
try {
    foreach ($s in @(@('1', '0.1.0', 'laeufer-1.exe'), @('2', '0.2.0', 'laeufer-2.exe'), @('3', '0.3.0', 'kaputt.exe'))) {
        Copy-Item "$dir\$($s[2])" "$nutzlast\desktop-runner.exe" -Force
        Copy-Item "$dir\bedienfeld.exe" "$nutzlast\jnpt-bedienfeld.exe" -Force
        $ld = "-X main.version=$($s[1]) -X main.pruefsummeLaeufer=$(Summe "$nutzlast\desktop-runner.exe") " +
              "-X main.pruefsummeBedienfeld=$(Summe "$nutzlast\jnpt-bedienfeld.exe")"
        Baue "$dir\konto\setup-$($s[0]).exe" $ld @('-tags', 'nutzlast', './cmd/setup')
    }
} finally {
    Remove-Item "$nutzlast\desktop-runner.exe", "$nutzlast\jnpt-bedienfeld.exe" -ErrorAction SilentlyContinue
}
# Attrappen neben der EXE, wie in einem Download-Ordner: Sie dürfen nicht geladen werden.
foreach ($n in 'version.dll', 'comctl32.dll', 'uxtheme.dll', 'dwmapi.dll') { Set-Content -LiteralPath "$dir\konto\$n" -Value 'keine Bibliothek' }
Set-Content -LiteralPath "$dir\konto\summen.txt" -Value @((Summe "$dir\laeufer-1.exe"), (Summe "$dir\laeufer-2.exe"))
Copy-Item probe\setup-durchlauf-konto.ps1, probe\setup-aufgabe-probe.ps1, probe\setup-rechte-probe.ps1 "$dir\konto\"

$name = 'JnptSetup' + [guid]::NewGuid().ToString('N').Substring(0, 8)
$kennwort = ConvertTo-SecureString ([guid]::NewGuid().ToString('N') + '!Aa1') -AsPlainText -Force
$konto = New-LocalUser -Name $name -Password $kennwort -AccountNeverExpires
try {
    Add-LocalGroupMember -SID 'S-1-5-32-545' -Member $konto
    $ordner = (Resolve-Path "$dir\konto").Path
    & icacls $ordner /grant "${name}:(OI)(CI)M" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'acl_failed' }
    $anmeldung = [pscredential]::new("$env:COMPUTERNAME\$name", $kennwort)
    # Führt ein Skript unter dem Konto aus. Nicht -Wait: Das wartete auch auf den Läufer, den das Setup startet.
    function AlsKonto([string]$Skript, [int]$Millisekunden) {
        $p = Start-Process -FilePath (Get-Command pwsh).Source -ArgumentList '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', "$ordner\$Skript" `
            -WorkingDirectory $ordner -Credential $anmeldung -LoadUserProfile -WindowStyle Hidden -PassThru `
            -RedirectStandardOutput "$ordner\$Skript.out" -RedirectStandardError "$ordner\$Skript.err"
        $null = $p.Handle
        $fertig = $p.WaitForExit($Millisekunden)
        Get-Content -LiteralPath "$ordner\$Skript.out", "$ordner\$Skript.err" -ErrorAction SilentlyContinue | Out-Host
        if (-not $fertig) { throw 'durchlauf_zeitlimit' }
        $p.ExitCode
    }
    $probe = AlsKonto 'setup-aufgabe-probe.ps1' 120000
    if ($probe -ne 0 -and $probe -ne 3) { throw "aufgabenprobe_fehler $probe" }
    $weg = 'aufgabe'
    if ($probe -eq 3) {
        $weg = 'rueckfall'
        $dienst = New-Object -ComObject Schedule.Service
        $dienst.Connect()
        $wurzel = $dienst.GetFolder('\')
        $rechte = $wurzel.GetSecurityDescriptor(4)
        Write-Host "      Rechte des Aufgabenordners: $rechte"
        # Die erste Fassung, mit der Lesen geht und Anlegen verweigert ist, gilt. Die Maschine ist wegwerfbar, und die
        # Rechte werden danach zurückgesetzt.
        $sid = $konto.SID.Value
        $fassungen = [ordered]@{
            'angemeldete Benutzer nur lesend' = $rechte.Replace('(A;CI;FW;;;AU)', '(A;CI;FR;;;AU)')
            'Konto lesen ja, schreiben nein'  = [regex]::new('D:[A-Z]*').Replace($rechte, "`$0(D;;0x2;;;$sid)(A;;FR;;;$sid)", 1)
            'Konto anhaengen nein'            = [regex]::new('D:[A-Z]*').Replace($rechte, "`$0(D;;0x4;;;$sid)", 1)
        }
        $hergestellt = $false
        foreach ($fassung in $fassungen.GetEnumerator()) {
            $wurzel.SetSecurityDescriptor($fassung.Value, 0)
            Write-Host "      Fassung: $($fassung.Key)"
            if ((AlsKonto 'setup-rechte-probe.ps1' 120000) -eq 0) { $hergestellt = $true; break }
        }
        if (-not $hergestellt) { throw 'rueckfall_nicht_herstellbar' }
    }
    Write-Host "Autostart-Weg der Probe: $weg"
    Set-Content -LiteralPath "$ordner\weg.txt" -Value $weg
    $code = AlsKonto 'setup-durchlauf-konto.ps1' 600000
    if ($code -ne 0) { throw "durchlauf_fehler $code" }
} finally {
    if ($rechte) { $wurzel.SetSecurityDescriptor($rechte, 0) }
    # Was das Konto noch laufen hat, gehört zu dieser Probe.
    Get-Process -IncludeUserName -ErrorAction SilentlyContinue | Where-Object { $_.UserName -eq "$env:COMPUTERNAME\$name" } |
        Stop-Process -Force -ErrorAction SilentlyContinue
    Remove-LocalUser -Name $name
}
