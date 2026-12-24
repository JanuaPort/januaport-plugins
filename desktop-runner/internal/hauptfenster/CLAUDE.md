# CLAUDE.md — hauptfenster

Es gelten zusätzlich die Regeln in `../../CLAUDE.md`, vor allem Invarianten 16, 18 und 35.

## Verantwortung

Steuerung und Oberfläche des Hauptfensters für die Anmeldung mit dem Firmenkonto (JanuaPort/januaport#2136): Erststart,
Weiter im Browser, Startseite mit Apps und Skripten, Abmelden, Personenwechsel und alle Fehlerbilder. Reines Go ohne Netz,
Datei und Windows; alles Äußere kommt über die Nähte in `Config`. Die Tests laufen deshalb unter Linux.

| Datei | Verantwortung |
|---|---|
| `typen.go` | Nähte (`Anlage`, `Sitzung`, `Ruecksprung`, `Apps`, `Config`), feste Fehlerklasse `Fehler`, Fristen |
| `steuerung.go` | Zustandsmaschine: Zustand des Läufers, Anmeldeversuch, Sitzung, Läufe, geschlossene Befehlsliste |
| `ansicht.go` | Das Bild zum Stand in Worten: jeder Text für den Anwender steht hier (Sie-Form) |
| `seite.go`, `seite/` | HTML, CSS und Skript der Oberfläche, als `embed` Teil der signierten Exe |

Den Windows-Teil (Fenster, WebView2, Loopback, Profilordner `%LOCALAPPDATA%\JanuaPort\fenster`) baut
`internal/fensterio` (`haupt_windows.go`, `inhalt_windows.go`); die HTTP-Seite ist `client.PCAnlage`/`PCSitzung`.

## Schnittstelle

`Neu(Config)`, `Nachricht` (Pipe), `Befehl` (Seite), `Ausgang` (Seite: Ansicht bei Änderung, danach `{"typ":"vorn"}`),
`Vorn`, `Ansicht`, `Bereit`, `Persoenlich`, `Beschaeftigt`, `Close`, `Seite()`. Alles ist nebenläufig sicher;
`Befehl` und `Nachricht` blockieren nie, Wirkungen laufen außerhalb der Sperre.

## Invarianten

1. **Die Seite sieht nie ein Geheimnis.** Startgeheimnis und App-Sitzung stecken in `Sitzung` (hinter `fensterio`), der
   Einmalschlüssel geht sofort an den Läufer (`lauf_abholen`) und wird nicht gehalten. Die Vergleichszahl ist das einzige
   Kennzeichen der Anmeldung auf der Seite.
2. **Geschlossene Befehlsliste** (`befehl`, `Befehl`): flaches JSON aus Zeichenketten ohne Doppelte; `name` nur bei
   `app_oeffnen`, `starten`, `lauf_abbrechen`, `adresse` nur bei `anmelden`; Unbekanntes und gerade nicht Angebotenes
   bleibt ohne Wirkung. Keine Brücke der Apps.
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
   heißen „Name: Text“; `Zeile.Ergebnis` wird genau einmal angesagt (`#ansage`), der Sekundenzähler nie. Nativ:
   `TestWindowsWebViewSpeicher/vorlesen_und_tastatur`.
9. **Ohne Verbindung** sind „Öffnen“ und „Starten“ gesperrt, im Bild und in `oeffne`/`starte`. Aus `kein_zugriff` und
   `platz_gesperrt` führt „Person wechseln“ heraus: „Erneut anmelden“ nähme wieder dasselbe Browser-Konto.
10. Die Oberfläche kommt nur aus dem Arbeitsspeicher (CSP ohne `inline`, ohne `connect`); es gibt keinen Ordner auf der
   Platte und keinen Ersatzweg, wenn WebView2 fehlt (dann nativer Dialog).

**Auslöser austauschbar:** Ein Lauf entsteht in `starte` aus einem Klick. Zeitpläne und Fernstart (JanuaPort/januaport#2191)
sind nicht gebaut; der Kern dafür fehlt.

## Tests

`hauptfenster_test.go` (Zustände, Texte, Fristen, E8-Reihenfolge, Befehlsliste), `seite_test.go` (CSP, kein Inline, keine
Fremdadressen). Die Seite im echten Browser belegen die nativen Sonden in `fensterio/webview_speicher_windows_test.go`.
