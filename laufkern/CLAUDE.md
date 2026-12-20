# Laufkern

## Verantwortung

Der Vermittler von [script-runner](../script-runner/CLAUDE.md) und der künftige
Linux-Läufer brauchen dieselbe Entscheidung über Ende, Laufgrenzen und innere
Werkzeugaufrufe. Ein versioniertes Go-Modul hält diese Entscheidungen und ihre
Tests zusammen. Eine zweite Implementierung könnte bei einer Sicherheitskorrektur
abweichen. Das Modul verwendet ausschließlich die Standardbibliothek.

## Einbindung

Der Aufrufer prüft und übergibt den Job, startet seine Uhr und ruft
`Run(ctx, kanal, spec, werkzeuge, erw)` auf. Danach stoppt er die Uhr und
schließt den Kanal. Er verantwortet auch die Bereinigung des Prozesses.

- `Kanal` liefert Rahmen und Lesefehler geordnet über `Frames`, meldet einen
  unabhängigen Verbindungsverlust über `Lost` und schreibt Werkzeugantworten.
  `kanal.New(ctx, reader, writer)` bedient Stdio. Der Besitzer beendet den
  Lesekontext und schließt blockierende Streams. Der Unix-Adapter bleibt beim
  Vermittler, der auch Verbindungen im Leerlauf und den Handshake verwaltet.
- `Spec` enthält den Wandzeitkanal, die deklarierte Werkzeugliste und die
  Grenzen für Ausgabe und Aufrufe. Auch abgewiesene Aufrufe zählen.
  `Werkzeuge.Call(ctx, name, args)` erhält JSON und beachtet den Abbruch.
- Nur der Skript-Läufer setzt die `Erweiterung` für `etl_open` und `etl_next`.
  Der Haken erhält den geprüften Originalrahmen für seine eigene Größenprüfung.
  `Done` meldet Schreibabschlüsse, `Completed` gibt die nächste Anforderung frei.
  Ohne Haken endet ein ETL-Rahmen mit `limit/frame`.
- `Ergebnis` enthält Ende, Detail, Aufrufzahl und begrenztes Laufprotokoll.
  Ausgabe gibt es nur bei `ok`. Der Aufrufer filtert die nicht vertrauenswürdigen
  Ausnahmeangaben vor der Anzeige. Das Laufprotokoll gehört ausschließlich in
  die Laufmetadaten. `runlog.Buffer` begrenzt es samt Kürzungsmarke auf 64 KiB.

## Sicherheitsgrenzen für JanuaPort/januaport#2065

- **A2** — `frame.Read` prüft die vier Byte Länge in Big Endian vor der
  Körperreservierung. Aus der Sandbox gelten 1 MiB plus 4 KiB. `frame.Decode`
  prüft Richtung, Typ und exakte Feldnamen einschließlich doppelter Schlüssel.
  Unbekannte Felder wie `job_id` und `token` verwerfen den gesamten Rahmen.
  Freie JSON-Nutzdaten in `arguments` und `params` bleiben Nutzdaten.
  `hello` gilt ausschließlich beim Handshake. Für die Gegenrichtung prüft
  `frame.DecodeToGuard` die Umschläge von Job und Antworten einschließlich
  der Dateifelder. `input` und `result` bleiben freie Nutzdaten. Der
  [Stdio-Wächter](../script-runner/contract/waechter.md#kanal-stdio-2065)
  liest mit `frame.Read` bis 8 MiB und prüft die Phase.
- **A3** — Lauf-ID, Zugangsdaten, Zieladresse und Prozessstart bleiben beim
  Adapter. Rahmenwerte liefern weder Pfad noch URL noch Prozessargument.
  Vor jedem Aufruf prüft der Kern Namensform und Deklaration. Die Präfixe
  `script_` und `admin_` sind gesperrt. `etl_stream` bezeichnet ein Stromrecht.
  Abweisungen und Ergebnisse über 8 MiB abzüglich 4 KiB Reserve erzeugen
  `isError`. Das Profil `JNPT()` kommt aus eingebetteten Daten. Bei Änderungen
  beide JSON-Dateien aktualisieren und `TestProfilJNPT` im Vermittler ausführen.
- **A7** — EOF vor `exited` oder Kanalverlust beendet den Lauf mit
  `limit/sandbox_lost`. Wandzeit und Verlust brechen auch Werkzeugaufrufe ab.
  Signal 9 im Abschlussrahmen ergibt `limit/memory`.
- **A8** — Go 1.26.12, leere `go.sum` mitführen. Versionierung im Untermodul
  über Tags nach dem Schema `laufkern/vX` (etwa `laufkern/v1.0.0`).
  Bis zur Veröffentlichung pinnt der Auftraggeber nach dem Push die
  Pseudo-Version des eigenständigen Modul-Commits im konsumierenden Modul.

## Prüfung

`go vet -mod=readonly ./...` und `go test -mod=readonly ./...` im Modul
ausführen. `go test -run Fuzz ./frame/...` prüft die eingecheckte Saat separat.
Die Golden-Tests unter `script-runner/internal/frame` lesen weiterhin die
Originale des Drahtvertrags. Die Unix- und Gateway-Tests liegen beim Vermittler.
