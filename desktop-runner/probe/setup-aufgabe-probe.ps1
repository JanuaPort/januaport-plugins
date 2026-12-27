# Läuft im Standardkonto vor dem Setup-Durchlauf: Startet hier eine Aufgabe mit InteractiveToken?
# Rückgabewert 0: ja, 3: nein, sonst: die Probe selbst ging nicht.
$ErrorActionPreference = 'Continue'
$hier = Split-Path -Parent $MyInvocation.MyCommand.Path
$aufgabe = "JanuaPort-Probe-$([Security.Principal.WindowsIdentity]::GetCurrent().User.Value)"
$spur = Join-Path $hier 'aufgabe-lief.txt'
$befehl = Join-Path $hier 'aufgabe.cmd'
Set-Content -LiteralPath $befehl -Value "@echo x> `"$spur`""
schtasks /create /tn $aufgabe /tr $befehl /sc once /st 23:59 /it /f
if ($LASTEXITCODE -ne 0) { exit 4 }
schtasks /run /tn $aufgabe
for ($i = 0; $i -lt 20 -and -not (Test-Path -LiteralPath $spur); $i++) { Start-Sleep 1 }
schtasks /delete /tn $aufgabe /f
if (Test-Path -LiteralPath $spur) { Write-Host 'Aufgabe startet'; exit 0 }
Write-Host 'Aufgabe startet in diesem Konto nicht (keine Anmeldesitzung)'
exit 3
