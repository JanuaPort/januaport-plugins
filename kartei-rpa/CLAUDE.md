# CLAUDE.md — `kartei-rpa` (Beisteller: Kartei-Arbeitsliste für RPA)

Für Agenten, die an diesem Ordner arbeiten. Die Anleitung für Betreiber steht
in `README.md` — hier steht, warum das Ding so aussieht, wie es aussieht.

## Verantwortung

PowerShell, das die Kartei-Werkzeuge einer Satzart über JanuaPorts `/mcp`
aufruft, damit ein RPA-Werkzeug (vorgesehen: Power Automate Desktop) eine
Arbeitsliste abarbeitet. Kein Gateway-Code, kein Go, nichts davon läuft in der
Anlage. Entstanden in JanuaPort/januaport#806 als verallgemeinerte Neufassung
eines Pilot-Beistellers; Muster `arbeitsliste-rpa`, Voreinstellungen = Satzart
`zahlungseingang` des Rezepts in `januaport-recipes`.

## Aufbau: Datei → Verantwortung

| Datei | Verantwortung |
|---|---|
| `JanuaPort.Kartei.psm1` | Verbindet MCP-Transport, Credential-Manager, Einstellungen und Kartei-Laufschritte. |
| `Invoke-Lauf.ps1` | Führt die Arbeitslisten-Schleife mit einer Beispiel-Klickfolge und optionalem Laufdeckel aus. |
| `Test-JnptAnschluss.ps1` | Prüft Namensauflösung, TCP, TLS und den MCP-Anschluss vom Roboter-Rechner aus. |
| `kartei-rpa.einstellungen.example.psd1` | Zeigt konfigurierbare Quelle, Credential-Ziel, Feldzuordnung und Ausgabefelder. |
| `pad/1-arbeitsliste.ps1` | Liefert Laufkennung und Arbeitsliste als JSON an den PAD-Flow. |
| `pad/2-satz-sperren.ps1` | Sperrt den ausgewählten Satz für den Lauf und liefert seine aktuellen Ausgabefelder. |
| `pad/3-satz-verbuchen.ps1` | Meldet die Buchungsnummer an den Kartei-Laufschritt und liefert ID und Status. |
| `pad/4-satz-fehler.ps1` | Meldet Schritt und Fehlertext an den Kartei-Laufschritt und liefert ID und Status. |
| `tests/TestHelfer.ps1` | Stellt synthetische Sitzungen, Sätze und Werkzeugaufrufe für die Pester-Proben bereit. |

## Öffentliche Schnittstelle

`JanuaPort.Kartei.psm1` exportiert vierzehn Funktionen:

| Gruppe | Funktionen |
|---|---|
| Transport | `Invoke-JnptRpc`, `Connect-Jnpt`, `Invoke-JnptTool` |
| Zugangsdaten | `Get-JnptTokenFromCredentialManager` (Parameter `-Ziel`) |
| Einstellungen | `Get-JnptKarteiEinstellungen` (`-Pfad`, `-Vorgabe`) |
| Kartei-Eigenheiten | `ConvertTo-JnptSaetze`, `New-JnptUpdateArgs`, `ConvertTo-JnptAusgabe` |
| Lauf | `Connect-JnptKartei`, `New-JnptLauf`, `Get-JnptArbeitsliste`, `Lock-JnptSatz`, `Set-JnptSatzErgebnis`, `Set-JnptSatzFehler` |

Nicht exportiert und frei änderbar: `Find-JnptSaetze`, `Get-JnptSatz`,
`Set-JnptSatz` (optional `-Erwartet`), `New-JnptAenderung`,
`New-JnptEigenerLaufErwartung`, `Test-JnptVorbedingungVerfehlt`, `Get-JnptFeld`,
`Assert-JnptEigenerLauf`, `Format-JnptFehlerText`, `Merge-JnptEinstellungen`,
`Assert-JnptEinstellungen`, `Assert-JnptHttps`.

**Rückgabe von `Lock-JnptSatz`:** der gelesene Satz, oder `$null`, wenn ein
gleichzeitiger Lauf den Satz zuerst reserviert hat (siehe Invariante 11). Jeder
Aufrufer prüft auf `$null`; `Invoke-Lauf.ps1` überspringt den Satz,
`pad/2-satz-sperren.ps1` meldet ihn als `vergeben` (Stand #1545, siehe
„Ausgabeformen“).

**Mindest-Kernversion:** ein Kern mit #1540 (Kartei-Vorbedingung `erwartet`).
Ein älterer Kern lehnt `erwartet` als nicht deklariertes Feld ab (fail-closed:
nichts wird geschrieben). Eine Versionsprüfung im Modul ist ausdrücklich nicht
gewollt.

Das **Sitzungsobjekt** aus `Connect-JnptKartei` trägt `Endpoint`, `Token`,
`Satzart`, `Protokollfassung`, `TimeoutSec`, `Quelle`, `Felder` (Hashtable mit
`Buchungsnr`, `Lauf`, `FehlerText`, `BearbeitetAm`) und `Ausgabefelder`. Es ist
die einzige Form, in der der Token durch den Code reist.

Die **Übergabedateien** sind Teil der Schnittstelle. Jedes Skript liest
`<Benutzerprofil>\JanuaPort\uebergabe\<Skriptname>.txt`, eine Zeile `Name=Wert`
je Wert. **Die Reihenfolge ist der Vertrag mit dem Flow:**

| Datei | Zeilen |
|---|---|
| `1-arbeitsliste.txt` | `Modulpfad`, `Endpoint`, `Satzart` |
| `2-satz-sperren.txt` | dazu `SatzId`, `Lauf` |
| `3-satz-verbuchen.txt` | dazu `SatzId`, `Lauf`, `Buchungsnr` |
| `4-satz-fehler.txt` | dazu `SatzId`, `Lauf`, `Schritt`, `Meldung` |

Der letzte Wert reicht bis zum Dateiende und darf mehrzeilig sein; ein Wert
reicht bis zur Zeile mit dem nächsten erwarteten Namen, ein späterer
überschreibt also keinen früheren. Werte werden getrimmt; `Modulpfad`,
`Endpoint`, `Satzart`, `SatzId`, `Lauf` sind nicht leer. Eine neue Zeile bricht
jeden gebauten Flow; neue Werte gehören in die Einstellungsdatei.

Die **Ausgabeformen** der vier Skripte sind der Vertrag mit dem Flow:
Schritt 1 `{"lauf","anzahl","saetze":[{"id",<Ausgabefelder>}]}`, Schritt 2
`{"id",<Ausgabefelder>,"vergeben":false}` frisch aus `get`, Schritte 3/4
`{"id","status"}`, Abbruch = `throw` (ScriptError).

**Schritt 2 und „vergeben“ (#1545):** Das Feld `vergeben` steht in jeder Ausgabe
von Schritt 2, damit PAD es immer findet; ein Ausgabefeld gleichen Namens würde
es überschreiben, also nicht so nennen. Liefert `Lock-JnptSatz` `$null` (ein
paralleler Lauf hat den Satz reserviert, Invariante 11), schreibt das Skript
genau eine Zeile `{"id":"<SatzId>","vergeben":true}`, ohne Fehler und ohne
weitere Ausgabe — das Skript leitet den Informationsstrom von `Lock-JnptSatz`
mit `6>$null` um, sonst stünde die Log-Zeile des Moduls als zweite Zeile vor dem
JSON. Der Flow springt bei `Aktuell.vergeben` = `true` zum nächsten
Schleifenelement: kein Fehlerblock, kein `Fehlerhaft`-Zähler, kein Schritt 4
(`Set-JnptSatzFehler` erwartet den eigenen Lauf und träfe den fremden Satz
nicht). Jeder andere Fehler in Schritt 2 bleibt `throw`/ScriptError und beendet
den Flow (Invariante 4).

## Einstellungen

Drei Ebenen, jede überschreibt die vorige: **Voreinstellung** im Modul →
**Datei** `kartei-rpa.einstellungen.psd1` neben dem Modul
(`Import-PowerShellDataFile`) → **Parameter** von `Connect-JnptKartei`.
`Felder` wird je Schlüssel zusammengeführt, `Ausgabefelder` als Ganzes ersetzt.
Geprüft wird in `Get-JnptKarteiEinstellungen`, **bevor** ein Token geholt wird.

**Nicht einstellbar, mit Absicht:** die Status-Werte (`geprueft`,
`in_buchung`, `verbucht`, `fehler`) — sie sind der Vertrag des Musters; und die
Satzart — sie ist eine Flow-Variable, weil ein Rechner mehrere Flows für
verschiedene Satzarten tragen kann.

## Invarianten (die tragen die Sicherheit dieses Pakets)

1. **Jedes Schreiben liest vorher.** Genau eine Stelle ruft `…_update`:
   `Set-JnptSatz`. Jeder Aufrufer hat davor `Get-JnptSatz` gerufen und den
   Zustand geprüft. `update` führt seit Kern #930 zusammen (nicht genannte
   Felder bleiben erhalten); `New-JnptUpdateArgs` schickt trotzdem alle
   gelesenen Felder zurück — überflüssig, aber bewusst unverändert. Folge:
   Ein zwischen `get` und `update` von Hand geändertes Feld fällt auf den
   gelesenen Stand zurück — **außer** Status und Lauf-Kennung: Die gehen seit
   #1540 als Vorbedingung `erwartet` mit (Invariante 11) und lassen das
   `update` am Kern scheitern, statt still zu überschreiben.
2. **Kein Retry auf Schreibschritten.** JanuaPort sendet einen `tools/call`
   genau einmal, ohne Deduplizierung. Eine Wiederholungsschleife hier wäre ein
   Fehler, kein Feature.
3. **Nur eigene Sätze fortschreiben.** `Assert-JnptEigenerLauf` verlangt
   `status = in_buchung` **und** Lauf-Feld = dieser Lauf.
4. **Nie doppelt buchen.** `Lock-JnptSatz` prüft Status **und** leere
   Buchungsnummer (nur Leerraum gilt als leer): Ein `geprueft`-Satz mit
   gesetzter Buchungsnummer ist im Fachsystem gebucht und wird nicht gesperrt,
   es wird nichts geschrieben (JanuaPort/januaport#1514). `Set-JnptSatzErgebnis`
   verweigert ein gefülltes Buchungsnummer-Feld und eine leere Buchungsnummer
   (letzteres ohne Aufruf). Das Rezept `zahlungseingang` verspricht dieselbe
   Regel für Schritt 2. Der Abbruch an der gesetzten Buchungsnummer ist ein
   `throw` und beendet den Lauf — **kein Überspringen** (anders als der
   Konflikt in Invariante 11): `pad/2` meldet `ScriptError`, der Flow beendet
   sich; `Invoke-Lauf.ps1` bricht ab (`tests/Invoke-Lauf.Tests.ps1`). Der Satz
   bleibt `geprueft` und stoppt auch jeden Folgelauf, bis ein Mensch ihn
   berichtigt.
5. **Kein Aufräumen.** Ein hängender `in_buchung`-Satz bricht den nächsten
   Lauf ab (`Get-JnptArbeitsliste`). Wer das „repariert", nimmt dem Betreiber
   die einzige Absicherung gegen Doppelbuchungen.
6. **Suche bis leer, Deckel 100 je Abfrage.** `Invoke-Lauf.ps1` holt in Runden,
   bis `geprueft` leer ist; `-Seitengroesse` ist kein Lauf-Deckel, nur
   `-Hoechstens` ist einer.
7. **Der Token erscheint nie** in Log, Ausgabe oder Fehlertext. Er steht in
   keiner Flow-Variablen und keiner Übergabedatei — er kommt aus dem
   Credential-Manager.
8. **Der Fehlertext ist eine Meldung:** eine Zeile, höchstens 200 Zeichen.
9. **Eingestellte Feldnamen kollidieren nicht** mit `id`, `status`, `source`,
   `as_of` und nicht miteinander — sonst könnte eine Einstellung den Status
   überschreiben.
10. **Quelltext (.ps1/.psm1/.psd1) ist ASCII ohne BOM.** Windows PowerShell 5.1
    liest eine Datei ohne BOM als ANSI; ein Sonderzeichen bricht den Parser.
    Auch Meldungstexte („Saetze", nicht „Sätze").
11. **Die Sperre ist atomar, nicht nur ein Gegenlesen (#1540).** `get` und
    Statusprüfung allein lassen zwei gleichzeitige Läufe denselben `geprueft`-Satz
    sperren und doppelt buchen. Deshalb sendet `Lock-JnptSatz` mit dem `update`
    `erwartet = {status: geprueft}`; der Kern prüft es in jedem Schreibversuch
    gegen den frischen Stand. Antwortet er mit dem Satz `Konflikt: Vorbedingung …`
    (`Test-JnptVorbedingungVerfehlt`), gehört der Satz einem anderen Lauf: Log-Zeile,
    Rückgabe `$null`, keine Buchung, kein Fehlerstatus. **Nur dieser Satz** heißt
    „vergeben" — jeder andere Fehler (auch der Konflikt der parallelen Schreiber
    ohne Vorbedingung) wirft wie bisher. `Set-JnptSatzErgebnis` und
    `Set-JnptSatzFehler` erwarten `status = in_buchung` und die eigene Lauf-Kennung
    (`New-JnptEigenerLaufErwartung`); dort ist ein Konflikt ein Abbruch, denn die
    Klickfolge im Fachsystem ist dann schon gelaufen und ein Mensch klärt.
    `erwartet` auf die Buchungsnummer bewusst nicht: „fehlend" ist für den Kern
    weder `null` noch `""`, ein leeres Feld könnte falsch scheitern. Ohne `-Erwartet`
    bleibt die Anfrage von `Set-JnptSatz` byte-gleich wie vor #1540.

12. **Der Skripttext ist konstant.** `pad/*.ps1` enthalten kein
    Prozentzeichen, auch nicht in Kommentaren; PAD hat darin nichts einzusetzen.
    Werte kommen nur aus der Übergabedatei.
13. **Die Übergabedatei wird vor jeder Wirkung gelöscht** — vor Import und vor
    jeder Anfrage; scheitert das Löschen, bricht der Schritt ab. Ein
    wiederholter Schritt ohne neue Datei schreibt nichts, die Datei eines anderen
    Schritts wird nie gelesen. Fehlermeldungen nennen den Dateinamen, nie den
    Inhalt.
14. **Nur https.** `Assert-JnptHttps` läuft in `Connect-JnptKartei` vor dem Token
    und in `Invoke-JnptRpc` vor dem Senden; `Test-JnptAnschluss.ps1` bricht vor
    Stufe 1 ab. Keine Ausnahme für `localhost`.
15. **Keine Weiterleitung, kein stiller Status.** `Invoke-JnptRpc` folgt keiner
    Weiterleitung und nimmt nur `200` und `202` an; sonst sähe ein Schreiben mit
    leerer Antwort aus wie gelungen. Je nach PowerShell-Fassung kommt eine 3xx
    als Antwort oder als Ausnahme, deshalb prüft das Modul beide Wege. Die
    Meldung nennt den Status, nie Token oder Zieladresse.

Die Tests in `tests/Quelltext.Tests.ps1` erzwingen 10; 11 belegt der „Kern im
Speicher" (`New-TestKern` in `tests/TestHelfer.ps1`), der `erwartet` wirklich
prüft — eine feste Antwort-Warteschlange könnte nicht erkennen, dass das Modul
`erwartet` weglässt. Dazu: kein Token-Wert,
keine Kennung des Pilotbetriebs (Sperrliste als SHA-256), nur `example.com` und
`localhost` als Host im Code. `tests/Pad.Tests.ps1` erzwingt 12 und 13 und
vergleicht den Lese-Block der vier Skripte.

## Bewusste Design-Entscheidungen

- **Die Schleife lebt im Flow, nicht im Modul.** Jede PAD-Aktion „PowerShell-
  Skript ausführen" ist ein eigener Prozess, und die Klickfolge ist eine Folge
  von UI-Aktionen. Deshalb liefert das Modul Schritte, `pad/*.ps1` ist je ein
  Schritt mit einer Zeile JSON. `Invoke-Lauf.ps1` ist dieselbe Schleife am
  Stück, für Probeläufe.
- **Einstellungsdatei statt neuer Zeilen.** Neue Zeilen in den Übergabedateien
  hätten jeden Flow gebrochen und die Fehlerfläche in PAD vergrößert; eine
  optionale Datei neben dem Modul ändert nichts, solange sie fehlt.
- **Der Ort liegt im Benutzerprofil.** Das Skript bildet ihn selbst. Nicht unter
  AppData (die Store-Fassung von PAD kann dorthin umleiten) und nicht unter
  `C:\` (dort dürfen andere Konten schreiben).
- **Unbekannter Schlüssel = Fehler.** Ein still ignorierter Tippfehler hieße:
  der Roboter schreibt in das Voreinstellungsfeld, das es in dieser Satzart
  vielleicht gar nicht gibt — und die Doppelbuchungs-Prüfung sähe ein leeres
  Feld.
- **Eine Mindest-Kernversion statt Versionsprüfung.** Ein Kern ohne #1540 lehnt
  `erwartet` ab (`additionalProperties: false`); das ist fail-closed und braucht
  keine Prüfung im Modul. Wer es doch baut, hat zwei Wahrheiten über die Version.
- **Überspringen im Modul, in `Invoke-Lauf.ps1` und im PAD-Flow (#1545).**
  Das Modul liefert `$null`; `Invoke-Lauf.ps1` zählt den Satz als übersprungen;
  `pad/2-satz-sperren.ps1` übersetzt `$null` in die Ausgabe `vergeben`, weil ein
  PAD-Schritt nur Text liefern kann und der Flow sonst nur zwischen „Fehler“ und
  „Satz“ unterscheiden könnte. Vor #1545 reichte das Skript `$null` an
  `ConvertTo-JnptAusgabe` weiter und endete mit einem Parameter-Bindungsfehler.
  Ein Flow, der vor #1545 gebaut wurde, kennt `vergeben` nicht und braucht den
  Schritt 6c′ aus `pad/FLOW-VORLAGE.md`.
- **Kein `Set-StrictMode`.** Der Transport lebt davon, dass ein fehlendes Feld
  `$null` ist (`isError`, `structuredContent.record`).
- **Kein Modul-Manifest, kein Installer.** Eine `.psm1`, vier `.ps1` und eine
  optionale `.psd1` sind kopierbar; mehr wäre Ballast.
- **`@(…)` um jedes gezählte Ergebnis.** PowerShell 5.1 packt eine
  einelementige Liste aus; `.Count` ist danach leer statt `1`.
- **Kein Alias `-Limit` an `Invoke-Lauf.ps1`.** Die Vorfassung trug ihn für
  alte Aufrufe; dieses Paket hat keine.

## Stolperfallen

- **PAD ersetzt jedes Prozent-Paar im Skripttext — auch in Kommentaren.** In
  `pad/` steht deshalb keines; ein Test wacht darüber.
- **Der Lese-Block steht in jedem der vier Skripte.** Das Modul ist erst ladbar,
  wenn `Modulpfad` gelesen ist. Außer Dateiname und `$namen` ist er gleich; wer
  ihn ändert, ändert alle vier (Test).
- **Die Datei mit `[System.IO.File]::ReadAllText` lesen.** Es erkennt UTF-8 mit
  und ohne BOM sowie UTF-16 mit BOM; `Get-Content` läse unter 5.1 UTF-8 ohne BOM
  als ANSI.
- **Die PAD-Tests setzen `$env:USERPROFILE` auf `$TestDrive`** und stellen es
  danach wieder her. `Invoke-TestPad` schreibt die Übergabedatei und ersetzt
  zusätzlich Prozent-Paare wie PAD.
- **`Mock -ModuleName`.** Die Mocks laufen in der Sitzung des Moduls, die
  Tests in ihrer eigenen. Gemeinsamer Zustand geht über `$global:JnptTest`
  (`tests/TestHelfer.ps1`).
- **Skripte testen, die ihr Modul selbst neu laden.** `Invoke-Lauf.ps1` und
  `pad/*.ps1` rufen `Import-Module … -Force`. Die Tests mocken `Import-Module`
  (ohne `-ModuleName`) als No-Op und fahren das Skript per Punkt-Operator. Ein
  Mock einer exportierten Funktion, die das Skript direkt ruft (`New-JnptLauf`),
  braucht ebenfalls kein `-ModuleName`; eine Funktion, die das Modul intern
  ruft (`Get-JnptTokenFromCredentialManager`), braucht es.
- **`Get-JnptTokenFromCredentialManager` ist Windows-only** (P/Invoke auf
  `advapi32`). Die Tests rufen sie nie echt auf.
- **Die Ären-Falle:** den Header `Mcp-Protocol-Version` nicht setzen. Ein Test
  hält das fest.
- **Die Sperrliste der Pilot-Kennungen erweitern:** SHA-256 des
  kleingeschriebenen Worts berechnen und in `tests/Quelltext.Tests.ps1`
  eintragen — das Wort selbst gehört in keine Datei dieses Repos.

## Verwandt

`README.md` (Betreiber) · `pad/FLOW-VORLAGE.md` (Schrittfolge in PAD-Begriffen)
· Rezept „Zahlungseingang" in `januaport-recipes` (Satzart und Use Case) ·
Workflow `.github/workflows/kartei-rpa.yml`.
