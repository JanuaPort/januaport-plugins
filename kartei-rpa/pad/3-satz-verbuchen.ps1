# JanuaPort kartei-rpa - PAD-Aktion 3 von 4: den Satz auf verbucht setzen.
#
# Letzte Aktion in der Schleife, NACH der erfolgreichen Klickfolge im
# Fachsystem. Buchungsnr ist die Nummer, die das Fachsystem nach dem Buchen
# anzeigt - die Klickfolge liest sie aus, der Flow schreibt sie in die
# Uebergabedatei.
#
# Skripttext konstant, Werte aus der Uebergabedatei (pad/FLOW-VORLAGE.md):
# <Benutzerordner>\JanuaPort\uebergabe\3-satz-verbuchen.txt
#
# Timeout der Aktion: 120 Sekunden. "Bei Fehler wiederholen": AUS - ein
# wiederholter Schreibschritt ist genau das, was hier nie passieren darf.
#
# Ausgabe (PowershellOutput): {"id":"...","status":"verbucht"}
#
# Schlaegt fehl (ScriptError), wenn der Satz nicht auf in_buchung steht, zu
# einem fremden Lauf gehoert oder schon eine Buchungsnummer traegt. In allen
# drei Faellen wird NICHT geschrieben.

$ErrorActionPreference = 'Stop'

# Uebergabedatei des Flows: einmal lesen, sofort loeschen, dann erst arbeiten.
# Je Zeile Name=Wert in fester Reihenfolge, der letzte Wert reicht bis zum Ende.
$datei = Join-Path (Join-Path (Join-Path $env:USERPROFILE 'JanuaPort') 'uebergabe') '3-satz-verbuchen.txt'
$namen = @('Modulpfad', 'Endpoint', 'Satzart', 'SatzId', 'Lauf', 'Buchungsnr')
if (-not (Test-Path -LiteralPath $datei -PathType Leaf)) {
    throw "Uebergabedatei fehlt: $datei - der Flow schreibt sie vor jeder Aktion neu (pad/FLOW-VORLAGE.md). Ohne PAD: Invoke-Lauf.ps1."
}
$inhalt = [System.IO.File]::ReadAllText($datei)
Remove-Item -LiteralPath $datei -Force
$muster = '\A' + (@($namen | ForEach-Object { $_ + '=(.*?)' }) -join '(?:\r\n|\n|\r)') + '\z'
$treffer = [regex]::Match($inhalt, $muster, 'Singleline')
$werte = @{}
for ($i = 0; $i -lt $namen.Count; $i++) { $werte[$namen[$i]] = $treffer.Groups[$i + 1].Value.Trim() }
$leer = @($namen | Where-Object { @('Modulpfad', 'Endpoint', 'Satzart', 'SatzId', 'Lauf') -contains $_ -and -not $werte[$_] })
if (-not $treffer.Success -or $leer.Count -gt 0) {
    throw "Uebergabedatei $datei passt nicht: je Zeile Name=Wert in der Reihenfolge $($namen -join ', '); Modulpfad, Endpoint, Satzart, SatzId und Lauf sind nicht leer."
}

Import-Module (Join-Path $werte.Modulpfad 'JanuaPort.Kartei.psm1') -Force

$jnpt = Connect-JnptKartei -Endpoint $werte.Endpoint -Satzart $werte.Satzart
$r = Set-JnptSatzErgebnis -Session $jnpt -Id $werte.SatzId -Lauf $werte.Lauf -Buchungsnr $werte.Buchungsnr

Write-Output (ConvertTo-Json ([ordered]@{ id = $r.id; status = $r.status }) -Depth 5 -Compress)
