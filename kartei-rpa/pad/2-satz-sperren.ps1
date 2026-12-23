# JanuaPort kartei-rpa - PAD-Aktion 2 von 4: einen Satz sperren.
#
# Erste Aktion INNERHALB der Schleife (For each ueber saetze). Setzt den Satz
# von geprueft auf in_buchung und schreibt die Lauf-Kennung hinein - der
# Status IST die Sperre, es gibt kein If-Match.
#
# Skripttext konstant, Werte aus der Uebergabedatei (pad/FLOW-VORLAGE.md):
# <Benutzerordner>\JanuaPort\uebergabe\2-satz-sperren.txt
#
# Timeout der Aktion: 120 Sekunden. "Bei Fehler wiederholen": AUS.
#
# Ausgabe (PowershellOutput), genau eine Zeile JSON - frisch aus get, damit die
# Klickfolge mit dem arbeitet, was JETZT dasteht:
#   {"id":"...", <Ausgabefelder>, "vergeben":false}
# Das Feld vergeben steht immer da, damit der Flow es immer findet.
#
# Fall "vergeben": Hat ein gleichzeitiger Lauf den Satz zuerst gesperrt
# (Vorbedingung am update, Kern #1540), liefert Lock-JnptSatz nichts. Dann gibt
# das Skript genau eine Zeile aus, ohne Fehler und ohne Schreibzugriff:
#   {"id":"...","vergeben":true}
# Der Flow springt zum naechsten Satz - kein Buchen, kein Fehlerstatus, kein
# Aufruf von Aktion 4. Die Log-Zeile des Moduls wird unterdrueckt, damit auf
# stdout nur diese eine Zeile steht.
#
# Schlaegt sonst fehl (ScriptError), wenn der Satz nicht mehr auf geprueft steht
# oder schon eine Buchungsnummer traegt - dann hat jemand dazwischen gefunkt,
# oder der Satz ist schon gebucht. Es wird nichts geschrieben; der Flow
# beendet den Lauf.

$ErrorActionPreference = 'Stop'

# Uebergabedatei des Flows: einmal lesen, sofort loeschen, dann erst arbeiten.
# Je Zeile Name=Wert in fester Reihenfolge, der letzte Wert reicht bis zum Ende.
$datei = Join-Path (Join-Path (Join-Path $env:USERPROFILE 'JanuaPort') 'uebergabe') '2-satz-sperren.txt'
$namen = @('Modulpfad', 'Endpoint', 'Satzart', 'SatzId', 'Lauf')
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
# 6>$null: Lock-JnptSatz meldet "vergeben" per Write-Host; die Zeile soll nicht
# vor das JSON auf stdout geraten.
$satz = Lock-JnptSatz -Session $jnpt -Id $werte.SatzId -Lauf $werte.Lauf 6>$null

if ($null -eq $satz) {
    Write-Output (ConvertTo-Json ([ordered]@{ id = $werte.SatzId; vergeben = $true }) -Compress)
    return
}

$ausgabe = ConvertTo-JnptAusgabe -Session $jnpt -Satz $satz
$ausgabe['vergeben'] = $false
Write-Output (ConvertTo-Json $ausgabe -Depth 5 -Compress)
