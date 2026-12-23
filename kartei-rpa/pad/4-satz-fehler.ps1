# JanuaPort kartei-rpa - PAD-Aktion 4 von 4: den Satz auf fehler setzen.
#
# Steht im Fehlerblock ("Bei Fehler") um die Klickfolge im Fachsystem. Schritt
# ist der Name der Aktion, die gescheitert ist, Meldung die Fehlermeldung von
# PAD. Danach geht der Flow zum naechsten Satz - der Lauf endet nicht, aber das
# Fachsystem bleibt fuer diesen Beleg unangetastet.
#
# Skripttext konstant, Werte aus der Uebergabedatei (pad/FLOW-VORLAGE.md):
# <Benutzerordner>\JanuaPort\uebergabe\4-satz-fehler.txt
#
# ACHTUNG: KEINE personenbezogenen Daten in die Meldung. Schrittname und
# Oberflaechen-Meldung genuegen ("Nummer nicht gefunden", "Nummer
# mehrdeutig"). Das Modul bringt den Text auf eine Zeile und deckelt ihn auf
# 200 Zeichen - das ist eine Bremse, kein Freibrief.
#
# Timeout der Aktion: 120 Sekunden. "Bei Fehler wiederholen": AUS.
#
# Ausgabe (PowershellOutput): {"id":"...","status":"fehler"}

$ErrorActionPreference = 'Stop'

# Uebergabedatei des Flows: einmal lesen, sofort loeschen, dann erst arbeiten.
# Je Zeile Name=Wert in fester Reihenfolge, der letzte Wert reicht bis zum Ende.
$datei = Join-Path (Join-Path (Join-Path $env:USERPROFILE 'JanuaPort') 'uebergabe') '4-satz-fehler.txt'
$namen = @('Modulpfad', 'Endpoint', 'Satzart', 'SatzId', 'Lauf', 'Schritt', 'Meldung')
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
$r = Set-JnptSatzFehler -Session $jnpt -Id $werte.SatzId -Lauf $werte.Lauf `
        -Schritt $werte.Schritt -Meldung $werte.Meldung

Write-Output (ConvertTo-Json ([ordered]@{ id = $r.id; status = $r.status }) -Depth 5 -Compress)
