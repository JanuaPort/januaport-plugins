# Läuft im Standardkonto, nachdem setup-durchlauf.ps1 ihm ein Recht auf den Aufgabenordner verweigert hat: Gilt genau
# der Fall, den das Setup als Richtlinie kennt (Lesen geht, Anlegen ist verweigert)? Rückgabewert 0: ja, 3: nein.
$ErrorActionPreference = 'Stop'
function Code([scriptblock]$Schritt) {
    try { & $Schritt | Out-Null; '0x00000000' } catch { '0x{0:X8}' -f $_.Exception.GetBaseException().HResult }
}
$dienst = New-Object -ComObject Schedule.Service
$dienst.Connect()
$lesen = Code { $dienst.GetFolder('\').GetTask('JanuaPort-gibt-es-nicht') }
$anlegen = Code {
    $d = $dienst.NewTask(0)
    $d.Actions.Create(0).Path = 'cmd.exe'
    $d.Principal.LogonType = 3
    $dienst.GetFolder('\').RegisterTaskDefinition('JanuaPort-Probe-Recht', $d, 6, $null, $null, 3)
}
if ($anlegen -eq '0x00000000') { $dienst.GetFolder('\').DeleteTask('JanuaPort-Probe-Recht', 0) }
Write-Host "      Aufgabenordner: lesen $lesen, anlegen $anlegen"
if ($lesen -eq '0x80070002' -and $anlegen -eq '0x80070005') { exit 0 }
exit 3
