# JanuaPort kartei-rpa - PAD-Aktion 1 von 4: die Arbeitsliste holen.
#
# Inhalt der PAD-Aktion "PowerShell-Skript ausfuehren" (Run PowerShell script).
# Der Skripttext ist konstant: Die Werte kommen aus der Uebergabedatei, die der
# Flow direkt vor dieser Aktion schreibt (pad/FLOW-VORLAGE.md). Flow-Variablen
# gehoeren nie in den Text einer Skript-Aktion. Der Token steht in keiner
# Datei - er kommt aus dem Windows-Credential-Manager (README).
#
# Uebergabedatei: <Benutzerordner>\JanuaPort\uebergabe\1-arbeitsliste.txt
#
# Timeout der Aktion: 120 Sekunden (der Default 10 reisst den Lauf).
# "Bei Fehler wiederholen": AUS.
#
# Ausgabe (PowershellOutput), eine Zeile JSON:
#   {"lauf":"...","anzahl":2,"saetze":[{"id":"...", <Ausgabefelder>}]}
# Ausgabefelder sind per Voreinstellung beleg_nummer, nummer_art, betrag,
# buchungsdatum - genau die Werte, die die Klickfolge im Fachsystem tippt.
# Fehler landen in ScriptError; der Flow prueft ScriptError nach JEDER Aktion.
#
# Diese Aktion bricht ab, wenn schon ein Satz auf in_buchung steht: Dann ist
# ein frueherer Lauf mittendrin gestorben, und ein Mensch muss im Fachsystem
# nachsehen. Das ist die Bremse, kein Schaden.

$ErrorActionPreference = 'Stop'

# Uebergabedatei des Flows: einmal lesen, sofort loeschen, dann erst arbeiten.
# Je Zeile Name=Wert in fester Reihenfolge, der letzte Wert reicht bis zum Ende.
$datei = Join-Path (Join-Path (Join-Path $env:USERPROFILE 'JanuaPort') 'uebergabe') '1-arbeitsliste.txt'
$namen = @('Modulpfad', 'Endpoint', 'Satzart')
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

$jnpt  = Connect-JnptKartei -Endpoint $werte.Endpoint -Satzart $werte.Satzart
$lauf  = New-JnptLauf
$liste = @(Get-JnptArbeitsliste -Session $jnpt)
$saetze = @(foreach ($s in $liste) { ConvertTo-JnptAusgabe -Session $jnpt -Satz $s })

Write-Output (ConvertTo-Json ([ordered]@{
    lauf   = $lauf
    anzahl = $saetze.Count
    saetze = $saetze
}) -Depth 5 -Compress)
