# CLAUDE.md — hauptfenster

Es gelten zusätzlich die Regeln in `../../CLAUDE.md`, vor allem Invarianten 16, 18 und 35.

## Verantwortung

Steuerung und Oberfläche des Hauptfensters für die Anmeldung mit dem Firmenkonto (JanuaPort/januaport#2136): Erststart,
Weiter im Browser, Startseite mit Apps und Skripten, Abmelden, Personenwechsel, Zeitpläne und Fernstart (Kern
JanuaPort/januaport#2191), Skripte mit Eingabefeldern (#2202) und alle Fehlerbilder. Reines Go ohne Netz,
Datei und Windows; alles Äußere kommt über die Nähte in `Config`. Die Tests laufen deshalb unter Linux.

| Datei | Verantwortung |
|---|---|
| `typen.go` | Nähte (`Anlage`, `Sitzung`, `Ruecksprung`, `Apps`, `Config`), feste Fehlerklasse `Fehler`, Fristen |
| `steuerung.go` | Zustandsmaschine: Zustand des Läufers, Anmeldeversuch, Sitzung, Läufe, geschlossene Befehlsliste |
| `angebot.go` | Angebote aus Fernstart und Zeitplan: Takt, Entscheidung, Rückfrage, Annehmen/Ablehnen, Regler, Zustimmung |
| `eingabe.go` | Eingabeansicht: Felder zeigen, Texte der Seite in JSON-Werte übersetzen, Ablehnung am Feld, Anzeigename |
| `zeitplan.go` | Zeitpläne in Worten: cron, Zeitzone, Eingabe als Text, Merkmale der Zustimmung, „bisher, jetzt“ |
| `ansicht.go` | Das Bild zum Stand in Worten: jeder Text für den Anwender steht hier (Sie-Form) |
| `seite.go`, `seite/` | HTML, CSS und Skript der Oberfläche, als `embed` Teil der signierten Exe |

Den Windows-Teil (Fenster, WebView2, Loopback, Profilordner `%LOCALAPPDATA%\JanuaPort\fenster`) baut
`internal/fensterio` (`haupt_windows.go`, `inhalt_windows.go`); die HTTP-Seite ist `client.PCAnlage`/`PCSitzung`.

## Schnittstelle

`Neu(Config)`, `Nachricht` (Pipe), `Befehl` (Seite), `Ausgang` (Seite: Ansicht bei Änderung, danach `{"typ":"vorn"}`),
`Vorn`, `Antwort` (auf die Rückfrage), `Ansicht`, `Bereit`, `Persoenlich`, `Beschaeftigt`, `ZeitplanPruefen`, `Close`,
`Seite()`. Alles ist nebenläufig sicher;
`Befehl` und `Nachricht` blockieren nie, Wirkungen laufen außerhalb der Sperre.

## Invarianten

1. **Die Seite sieht nie ein Geheimnis.** Startgeheimnis und App-Sitzung stecken in `Sitzung` (hinter `fensterio`), der
   Einmalschlüssel geht sofort an den Läufer (`lauf_abholen`) und wird nicht gehalten. Die Vergleichszahl ist das einzige
   Kennzeichen der Anmeldung auf der Seite.
2. **Geschlossene Befehlsliste** (`befehl`, `Befehl`): flaches JSON aus Zeichenketten ohne Doppelte; `name` nur bei
   `app_oeffnen`, `starten`, `lauf_abbrechen`, `automatik`, `einschalten`, `weiter_auto`, `nicht_mehr`, `fern`,
   `angebot_starten`, `angebot_ablehnen`, `eingabe_starten`, `adresse` nur bei `anmelden`, `werte` genau bei
   `eingabe_starten` (selbst ein flaches Objekt aus Texten); Unbekanntes und gerade nicht Angebotenes bleibt ohne Wirkung.
   Nachrichten sind höchstens 1 KiB groß, nur `eingabe_starten` bis 512 KiB. In den Ansichten „Einwilligung“,
   „Fernstart“ und „Eingabe“ wirken nur deren eigene Befehle. **Die Seite beantwortet
   eine Rückfrage nur über `angebot_starten` und `angebot_ablehnen`**, mit der Nummer des Angebots, das sie gerade zeigt,
   und erst nach der Sperre (Invariante 13); „ja“, „nein“ und „starten“ beantworten sie nie. Keine Brücke der Apps.
3. **Nach dem Ablauf kein Aufruf** (`abgelaufen`) und nach 401 oder Abmelden keiner mit dem alten Geheimnis; 429 wartet im
   Client `Retry-After`.
4. **Abmelden und Personenwechsel (E8):** Läufe abbrechen, `anmeldung/ende`, App-Fenster schließen, dann erst löscht der
   Läufer die Personendaten. „Person wechseln“ setzt das Merkmal für den Kern (A13). Bei Rest meldet die Seite „noch nicht
   vollständig gelöscht“ und der Läufer holt es vor der nächsten Anmeldung nach.
5. **Sichere Antwort vorgewählt, kein versehentliches Ja (F3):** Eine neue Rückfrage fokussiert nur „Angemeldet bleiben“;
   nach `vorn` verliert jedes Element den Fokus (`entschaerfe` in `app.js`). Nativ:
   `TestWindowsWebViewSpeicher/nach_vorn_kein_versehentliches_ja`.
6. Feste Fehlerklassen (`client.PCKlasse`), nie Text der Anlage. Namen aus der Anlage setzt `app.js` nur als Text ein.
7. **Aktualisieren ohne Neuaufbau:** Bei gleichem `stand` gleicht `app.js` die gezeigten Elemente an (`merkmal`,
   `kinder`), damit Klick, Tastendruck, Fokus und Bildlauf die sekündliche Ansicht überstehen. Ein Knopf bleibt nur bei
   gleichem Befehl, Namen, Text und gleicher Sperre; Zeilen und Abschnitte tragen `data-schluessel`. Deshalb keine
   Zuhörer an einzelnen Elementen, sondern am Dokument. Nativ:
   `TestWindowsWebViewSpeicher/aktualisieren_ohne_neuaufbau`.
8. **Vorlesen und Tastatur:** Nur beim Wechsel des `stand` setzt `app.js` den Fokus, und zwar auf Überschrift, Name der
   Person oder Text (`data-ziel`), nie auf einen Knopf; einzig ein eben erschienener Fehler zur Adresse führt ins Feld.
   Es ist nur der Fokus in der Seite, das Programm ruft dafür kein `MoveFocus` und holt nichts nach vorn (F1). Zeilenknöpfe
   und Häkchen heißen „Name: Text“; `Zeile.Ergebnis` wird genau einmal angesagt (`#ansage`), der Sekundenzähler nie. Nativ:
   `TestWindowsWebViewSpeicher/vorlesen_und_tastatur`.
9. **Ohne Verbindung** sind „Öffnen“ und „Starten“ gesperrt, im Bild und in `oeffne`/`starte`. Aus `kein_zugriff` und
   `platz_gesperrt` führt „Person wechseln“ heraus: „Erneut anmelden“ nähme wieder dasselbe Browser-Konto.
10. Die Oberfläche kommt nur aus dem Arbeitsspeicher (CSP ohne `inline`, ohne `connect`); es gibt keinen Ordner auf der
   Platte und keinen Ersatzweg, wenn WebView2 fehlt (dann nativer Dialog).

11. **Zeitpläne und Fernstart** (`angebot.go`): Gefragt wird alle 3 s (`AngebotTakt`), auch bei geschlossenem Fenster,
    nur mit bekannter Funktion, Verbindung, Läufer `arbeitet` und gültiger Sitzung. Fehlen Route oder Felder (älterer
    Kern), fehlt die Funktion still. Den Regler führt der Kern; zwei Stellungen gehen nacheinander, die letzte gilt.
12. **Ein Termin startet von allein nur mit Zustimmung:** gespeicherter Prüfwert gleich dem des Angebots. Sonst bleibt
    das Angebot liegen (Ablehnen gälte für alle PCs der Person). Freier Rechner (`frei` des Läufers): sofort; sonst
    Rückfrage. Läuft ein Skript: nichts, der Kern hält den Termin. Ein Angebot wird höchstens einmal angenommen;
    `rueckfrage_noetig` führt zur Rückfrage, `angebot_weg` verwirft still.
13. **Die Rückfrage ist immer ein natives Fenster** (`Config.Rueckfrage`, `cmd/bedienfeld/frage_windows.go`), auch bei
    offenem Hauptfenster. Dessen Startseite zeigt dieselbe Frage zusätzlich oben als Kasten (Tastaturweg; nicht in
    „Einwilligung“, „Fernstart“ und „Eingabe“). **Eine Antwort, eine Nummer, eine Funktion** (`antworte`): Die erste schließt beide
    Anzeigen; endet das Angebot (Frist, anderer PC, Halt, Verbindung), geht es ohne Meldung. Beide tragen dieselben Worte
    (`sitz.worte`, einmal beim Erscheinen gesetzt). **Die Sperre des Kastens liegt in Go** (`fenster.OeffnenWartezeit`):
    Sie zählt ab der Ansicht, die ihn wirklich an die Seite bringt (`Ausgang`), und neu nach `Vorn` und `bereit`;
    dieselbe Zeit sperrt beim Erscheinen und Verschwinden die Knöpfe darunter (`darunter`). Der Kasten nimmt keinen
    Fokus und wird einmal angesagt; endet er mit dem Fokus darin, geht der auf die Überschrift. Skript- und Eingabetext sind nur Text, gekürzt, ohne Steuerzeichen. Die Eingabe steht eingerückt
    und in Anführungszeichen unter „Mit diesen Angaben:“, ihr eigene Anführungszeichen werden ersetzt
    (`RueckfrageTexte`): Die KI bestimmt Namen und Werte. Das Fenster misst den Text und nimmt die erste Fassung aus
    `Rueckfrage.Kuerzer`, die hineinpasst. Die Knöpfe wirken erst nach
    `fenster.OeffnenWartezeit`. Das Fenster schließt sich beim Klick selbst, darum leert `nimmAn` die gezeigte Frage:
    Scheitert die Annahme und kommt das Angebot wieder, wird neu gefragt.
14. **Zustimmung** liegt beim Läufer (Pipe `zustimmung_lesen`/`zustimmung_setzen`), nie beim Fenster auf der Platte. Die
    Person geht nur als Prüfwert aus Adresse und Anzeigename mit; der Prüfwert des Kerns enthält die Person. Die
    Merkmale enthalten keinen Namen. Gespeichert wird nur der gezeigte Stand: „Einschalten“ und „Weiter automatisch“
    tragen den Prüfwert, ein Knopf von vor einer Änderung speichert nichts und die Ansicht sagt es. Gekürzt wird nur das
    Gespeicherte (`pipe.MaxMerkmal`); Einwilligung und Hinweis zeigen die Worte aus `inWorten` ganz.

15. **Eingaben und Anzeigename** (#2202, `eingabe.go`): Die Anlage leitet die Felder ab und prüft; hier wird nur
    übersetzt (Komma als Dezimalzeichen, `1.000` wird nicht geraten, leeres Feld fehlt, Auswahl als Index). Ein Skript
    ohne Felder startet direkt und zeigt seine Beschreibung in der Zeile, eines mit Feldern heißt dort „Starten …“, ein
    nicht darstellbares (`NichtStartbar`) hat keinen Knopf. Werte hält weder Zustand noch
    Ansicht: Sie leben in den Feldern der Seite (`data-feld`, das Angleichen lässt ihren Wert in Ruhe) und fallen beim
    Wechsel des Bilds weg; in die Ansicht geht nur die Vorgabe der Anlage. `abgelehnt` stellt bei Fehlern den vorigen
    Lauf wieder her; `eingabe_ungueltig` geht ans Feld und lädt neu, `restzeit`, `kein_zugriff` und `nicht_startbar`
    schließen die Ansicht und stehen an der Zeile. Der Titel stammt aus dem Skript und kann täuschen: In Rückfrage,
    Einwilligung und Hinweis zum Zeitplan steht der technische Name dabei, Befehle, Zustimmung und Prüfwert hängen nur an
    ihm; in Anführungszeichen wird er entschärft (`ohneAnfuehrung`).
    Eine Auswahl kommt als Position: Haben sich die Felder gegenüber der zuletzt gesendeten Ansicht geändert, wirkt
    „Starten“ erst nach `KlickSperre` (`veraltet`). Auswahlwerte stehen bis 200 Zeichen da, gleiche Feldtitel bekommen den
    technischen Namen dazu.
16. **Wartezeiten:** „Einschalten“ wirkt nach einem Wechsel des Stands unter der offenen Einwilligung erst nach
    `KlickSperre`, gezählt ab der Ansicht, die ihn an die Seite brachte. Ein Termin, den die Anlage mit `belegt` oder
    `zu_viele` abweist, bleibt offen und wird frühestens nach 15 s (`annahmeWartezeit`) wieder von allein angenommen; bei
    Fernstart ist `zu_viele` endgültig.

**Auslöser:** Ein Lauf entsteht aus einem Klick (`starte`) oder aus der Annahme eines Angebots (`nimmAn`); beide laufen
über `laufe` und `lauf_abholen`.

## Tests

`hauptfenster_test.go` (Zustände, Texte, Fristen, E8-Reihenfolge, Befehlsliste), `angebot_test.go` (Zeitpläne,
Fernstart, Rückfrage, Zustimmung), `angebot_beantwortet_test.go` (beantwortet ist beantwortet), `kasten_test.go`
(Rückfrage im Hauptfenster), `eingabe_test.go` (Eingabeansicht, Anzeigename, Wartezeiten), `seite_test.go` (CSP, kein
Inline, keine Fremdadressen). Die Seite im echten Browser belegen die nativen Sonden in
`fensterio/webview_speicher_windows_test.go`, die Rückfrage `cmd/bedienfeld/frage_windows_test.go`. Die Eingabefelder
haben keine eigene Sonde.
