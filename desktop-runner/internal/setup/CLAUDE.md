# CLAUDE.md: desktop-runner/internal/setup

## Verantwortung

Der Ablauf von Installieren, Aktualisieren und Entfernen je Windows-Konto (JanuaPort/januaport#2136, Paket B).
Reine Fachlogik: kein Windows-Code, kein Netz, keine Pakete des Läufers (`importe_test.go`). Angeschlossen in
`internal/setupwin` (Adapter) und `cmd/setup` (Dialoge, Nutzlast, Aufruf; [CLAUDE.md](../../cmd/setup/CLAUDE.md)).
Den Release-Weg beschreibt ebenfalls `cmd/setup/CLAUDE.md`.

Einstieg: `Setup.Run(Eingabe) Ergebnis`. Eingabe: Modus (`Sichtbar`, `Still`, `Entfernen`, `EntfernenStill`,
`EntfernenStillKopplung`), Version, Nutzlast (zwei EXE mit SHA-256, Kopie des Setups), erhöht, WebView2 da.
Ergebnis: Rückgabewert (0 fertig, 2 Skript läuft, 3 neuere Version, 4 erhöht, 5 Fehler und alter Stand
wiederhergestellt, 6 Fehler und alter Stand läuft nicht bzw. nicht belegbar, 7 ein anderes Setup läuft) und fester Code `S-01` bis `S-16`.
Texte nur in `texte.go`; `TestWortlaut` hält den abgestimmten Wortlaut fest.

## Nähte (`naehte.go`) und ihre Verträge

| Naht | Vertrag |
|---|---|
| `Dateien` | `OSDateien` erfüllt sie hier schon, bis auf `Aufloesen`: `setupwin.Dateien` löst Kurznamen und Junctions über den Namen am geöffneten Ordner auf. |
| `Baum` | Löscht nie durch Verweise (`removeTree`, nie `os.RemoveAll`). Liegt die laufende Setup-Kopie im Baum, vorher auslagern. |
| `Prozesse`, `Prozess` | Geöffnetes Objekt statt Nummer. Lässt sich ein Prozess dieses Namens in der eigenen Sitzung nicht öffnen (etwa erhöht gestartet), ist das ein Fehler; aus anderen Sitzungen darf er fehlen. `Beenden` mit Code 0, wartet auf das Ende, ein beendeter ist kein Fehler. |
| `Laeufer` | `EreignisFehlt` nur, wenn das Ereignis wirklich fehlt (erlaubt den Altweg); es muss auch neben einem Fehler stimmen. `Sperren` ist `instance.lock`. `Starten` mit `Ordner` als Arbeitsverzeichnis. |
| `Autostart` | Schnappschuss umfasst beide Aufgaben, beide Run-Werte und beide Startmenü-Namen. |
| `AppEintrag` | „Installierte Apps“ in HKCU. Die Version kann die Person ändern; sie schützt nur vor versehentlichem Zurückstufen. |
| `Zustand` | `Widerrufen` ist `State.Revoke`. Der Nullwert von `Rechner` ist `Roboter`: Keine Zugangsdatei heißt `Persoenlich`. Im Zweifel bleibt eine Kopplung, auch bei unlesbarer Zugangsdatei (kein Fehler, sonst ließe sich nichts mehr entfernen). `Widerrufen` darf nicht an `OpenState` scheitern. |
| `Einzeln` | Ein Setup je Windows-Konto; das zweite sagt es im sichtbaren Lauf und endet mit 7. Die ausgelagerte Kopie beim Entfernen ist kein zweites. |
| `Herkunft` | Signatur gültig und auf unsere Firma; lokales Laufwerk nach Auflösen von Verweisen, ohne im Netz zu lesen. |
| `Dialoge`, `Uhr` | Esc und Kreuz: Antwort -1 bzw. `Abgebrochen`. Fortschritt darf erst nach etwa zwei Sekunden erscheinen. |

## Ablauf

**Installieren** (`installieren.go`): erhöht → Ende. Vorhandenen Stand lesen → Ziel, `.neu`, `.alt` müssen echte
Ordner sein oder fehlen → aufsetzen (`.neu` weg; fehlt das Ziel, wird `.alt` zurückbenannt) → Zustimmung →
anhalten → Sperre → Schnappschüsse, `.neu` schreiben, Hashes prüfen, Ziel→`.alt`, `.neu`→Ziel, Autostart und
Startmenü, alter Eintrag im Startmenü, „Installierte Apps“ → Sperre frei → Läufer über die Aufgabe (Run-Rückfall
direkt), prüfen, Bedienfeld → `.alt` weg, alte EXE → Ende. `zeigen` nur nach der ersten Installation und nur auf
„JanuaPort öffnen“.

**Fehler** beim Einsetzen oder Starten: neuen Läufer beenden, Sperre, alles in umgekehrter Reihenfolge zurück
(nur durch Umbenennen und Schnappschüsse), Sperre frei, alten Stand starten, falls er lief.

**Entfernen** (`entfernen.go`): Frage je Rechnerart → anhalten → Sperre → bei späten Ergebnissen noch einmal
fragen → Autostart und Startmenü → Widerruf (PC immer, Roboter nur auf Wunsch) → `fenster`, `.neu`, `.alt`,
Ziel → Eintrag zuletzt. Nach einem Fehler bleibt der Eintrag für einen neuen Versuch.

**Anhalten** (`anhalten.go`): „beenden“ (bei laufendem Skript warten, abbrechbar; still höchstens `Frist`), danach
immer die Prozesse aus dem Autostart-Pfad prüfen.

## Invarianten

- **W1:** Ein Fehler von „beenden“ ist kein Beweis für einen alten Läufer. Hart beendet wird nur ohne Ereignis und
  nur, wenn Konto, Sitzung und Pfad bei allen Prozessen passen; sonst Abbruch ohne Änderung.
- **W2:** Auch nach Rückgabewert 0 wird nach Prozessen gesucht.
- **W3:** 10 s am Stück ohne Kindprozess, jede Sichtung setzt zurück, letzte Prüfung direkt vor dem Beenden.
- **W4:** Instanzsperre vom Beenden bis der neue Stand liegt bzw. das Entfernen fertig ist, auch auf dem Rückweg.
  Gestartet wird erst danach.
- **W5:** Widerruf erst bei stehendem Läufer. Offene Ergebnisse werden genannt. Bleibt ein Zugang gespeichert,
  erscheint nie „JanuaPort ist entfernt.“.
- **W6:** Ordnerbäume nur über `Baum`; ein Ziel-, Neben- oder Profilordner als Verweis bricht ohne Löschen ab.
- **W7:** Aus einem fremden alten Ordner nur die zwei EXE, nur mit unserer Signatur und lokal.
- **W8:** Jeder Start, die Startmenü-Verknüpfung, beide Aufgaben und die ausgelagerte Setup-Kopie arbeiten in
  `%SystemRoot%\System32` (`Setup.Arbeitsordner`, über die Windows-API), nie im Programmordner: Ein
  Arbeitsverzeichnis sperrt seinen Ordner. Lässt er sich nicht ermitteln, startet nichts; einen Ersatz gibt es nicht
  (`platform.Systemordner`). Der Autostart-Rückfall über den HKCU-Run-Wert kann kein Verzeichnis vorgeben.
- Pfade werden erst nach dem Auflösen verglichen (`aufgeloest`): Autostart-Pfad und alles über dem Programmordner. Sonst hält das Aufräumen den eigenen Ordner für einen fremden.
- Was sich nicht prüfen lässt, gilt weder als beendet noch als laufend.
- Ein Läufer gilt erst als gestartet, wenn er drei Sekunden am Stück läuft. Ein einzelner Blick fiel in der
  Windows-CI in die kurze Laufzeit eines kaputten Läufers; er blieb dann installiert.
- Ein neuer Läufer, in dem schon ein Skript läuft, wird auch für den Rückweg nicht beendet: Er bleibt, Ergebnis 6.

## Unterbrochenes Update

Trägt das Ziel die zwei EXE der Nutzlast samt der Kopie dieses Setups und gibt es `.alt`, wird nicht neu getauscht. `.alt` ist der
Rückweg, wenn beide EXE darin liegen **und** der Eintrag noch nicht die neue Version nennt; sonst bliebe nach
einem Fehler ein älterer Stand statt des neuen. Jedes andere `.alt` ist ein Rest und fällt erst beim Tausch oder
nach dem Erfolg.

## Grenzen

- **Lücke beim Altweg:** Zwischen der letzten Kindprüfung und dem Beenden kann ein Skript starten; es endet dann
  mit. Betrifft nur den Umstieg von Läufern ohne „beenden“. Ein Skript, das zwischen zwei Blicken (0,5 s) beginnt
  und endet, sieht niemand.
- Läufer bis 0.5.6 sperren nicht über `instance.lock`; die Sperre hält sie nicht vom Start ab.
- Bricht ein Lauf beim Umzug aus einem fremden Ordner nach dem Ändern des Autostarts ab, bleiben die alten EXE
  dort liegen.
- Im Zielordner zählt nur unser Inhalt: Er wird als Ganzes ersetzt, auch wenn er früher von Hand gefüllt wurde.
- Umbenennen wird bis zu 10 s wiederholt (Virenscanner). Hält etwas die Dateien länger, scheitert der Tausch und alles bleibt beim Alten.
- Kein Selbst-Update, kein Netz, keine Installation für alle Benutzer, kein Nachladen von WebView2.

## Adapter unter Windows (`internal/setupwin`)

`Prozesse` öffnet jeden Prozess einmal und prüft und beendet auf demselben Handle. `Einzeln` sperrt eine Datei im
privaten Ordner des Kontos (kein globaler Name). `Baum` lagert die laufende EXE nach `%TEMP%` aus und löscht mit
`client.RemoveTree`; liegt `%TEMP%` auf einem anderen Laufwerk, weicht sie nach `%LOCALAPPDATA%\Temp` aus. `Zustand` liest nur über den
Reader und widerruft über `client.Widerrufen`. `Herkunft` prüft Authenticode ohne Netzabruf.

## Prüfen

`go test -race ./internal/setup/` und `GOOS=windows go vet ./internal/setup/`. `welt_test.go` baut die Umgebung
nach (echte Ordner, Attrappen für alles andere); jeder verändernde Schritt lässt sich dort einmal scheitern oder
als Prozessende setzen.
