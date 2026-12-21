# Laufkern

## Verantwortung

Der Vermittler von [script-runner](../script-runner/CLAUDE.md) und der
[Linux-Läufer](../desktop-runner/CLAUDE.md) brauchen dieselbe Entscheidung über Ende, Laufgrenzen und innere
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
- Skript-Läufer und Linux-Server verwenden `etl.Session` als `Erweiterung` für `etl_open` und `etl_next`.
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

## Objekt lesen (#2067 P4a)

Die optionale Typ-Assertion auf `ObjektErweiterung` ergänzt `Erweiterung`.
Ohne sie endet eine Objektanfrage mit `limit/frame`. Der Vermittler liefert
`nicht_verfuegbar`. Der Linux-Adapter bindet die Objektquelle unter Vertrag 7
bei signiertem `etl_objekt_url` unabhängig vom ETL-Strom. Ohne Freigabe
antwortet er auf Öffnen lokal mit `abgewiesen`.
`Objekt` liefert eine Quelle mit Länge oder einen Status. Der Adapter muss
Öffnen, Lesen und `ObjektAntwort` zeitlich begrenzen. Die Schleife arbeitet
synchron und schließt die Quelle auch beim Laufende. Keine Transporttexte
oder Adressen in den Antworten. Der Werkzeugweg sperrt `etl_objekt_url`
auch mit Bindestrichen, ebenso die Manifestprüfung über `ValidToolName`.

Eine aktive Quelle je Lauf, weitere Öffnungen erhalten `abgewiesen`.
`objekt_close` schließt nur die passende aktive Quelle. Das Ende meldet
`abgebrochen` und die bereits gesendeten Bytes. Fremde oder verspätete
Schließrahmen bleiben ohne Antwort, damit nur ein Ende im Kanal steht.
W7 prüft gültiges UTF-8, höchstens 256 Byte gesamt und 255 je Segment.
Doppelpunkte sind erlaubt. Leere Segmente, ein einzelner Punkt, die Folge
`..`, Rückstrich und Steuerzeichen sind gesperrt. Go und Python verwenden
dieselben Fälle in `frame/testdata/objekt_schluessel.json`.

Je `objekt_next` höchstens 256 KiB roh. Erst EOF bei genau der angekündigten
Länge ergibt `ok` mit SHA-256. Auch nach dem letzten vollen Stück folgt ein
Abruf zur EOF-Prüfung. Über- und Unterlänge ergeben `vertrag`.
Siehe [Rahmenvertrag](../script-runner/contract/README.md#objekt-lesen-2067-p4a).

## ETL-Rohstrom (#2066 P1b)

`etl.New(opener, writer, enabled, tools)` hält die Freigabe und das Recht
`etl_stream` bei Laufbeginn fest. Der Adapter übergibt die Sitzung an
`Run`, liest danach `Session.Report` und ruft immer `Session.Shutdown` auf.
`StreamReport` und die sechs Statuswerte liegen im Paket `laufkern`.

- Nur der `Opener` kennt das Token. Er bestimmt die Route, entfernt die
  Anfrage aus der Antwort und bricht auch Lesezugriffe bei Kontextende ab.
  Der Stromkern nutzt nur Status, Inhaltstyp, Retry-After und Körper.
  Fehlertexte und Zeilen gelangen weder ins Log noch in den Bericht.
- Pull beginnt mit dem ersten `etl_next`. Pro Anforderung liest die Sitzung
  höchstens ein Stück (256 KiB roh). Ein zweites gleichzeitiges Lesen ist
  ein Vertragsbruch. Kanalverlust beendet die Anfrage auch mitten im Stück.
- Nur das erste `etl_open` kann eine Anfrage auslösen. Bis zu acht weitere
  IDs erhalten auf Abruf `abgewiesen`, unbekannte IDs danach `vertrag`.
  Kein weiterer Versuch lässt einen Bericht mit `fertig` zu.

Die [Adapterdokumentation](../script-runner/CLAUDE.md#etl-rohstrom-und-vertragsfassung-3-1215-p2)
beschreibt Endsatz, Abweisungen und HTTP-Prüfungen. Für die Geräteroute gilt der
[Server-Vertrag 7](../desktop-runner/contract/README.md#server-vertrag-7).

## Python-Bibliotheken (#2066 P1a)

`libs.NewPlan` prüft die Originalbytes von `requirements.lock` mit
`ParseLock`, die Wheel-Namen und die 1:1-Zuordnung. Nur dieser unveränderte
Plan geht an `Manager.Ensure`. Der Aufrufer liefert die Wheels über `Source`.
Git, Netz, pip und Python bleiben außerhalb des Pakets.

**V3 und A3.** Der einzige variable Pfadbestandteil im fertigen Cache ist
`plan.Lock.Hash`, SHA-256 aller Lock-Bytes einschließlich Kommentaren als
genau 64 kleine Hexzeichen. Ein Sandbox-Rahmen bestimmt keinen Cache-Pfad.
`Manager.Path` verbindet Pfadteile und setzt einen geprüften Hash voraus.
`Open` verwirft fremde Namen auch bei passendem Manifest (`TestCachePfadAusLock`).

**Veröffentlichung und Leihen.** `Ensure` bereitet höchstens einen Lock
zugleich im privaten Staging desselben Dateisystems vor. Erst nach Prüfung,
atomarem Umbenennen und Sichern ist das Verzeichnis bereit. `Identifier`
bindet die gemerkten Wheel-Prüfsummen an die jeweilige Inhaltskennung.
Fehler gehören zum Plan, fertige Bäume zum Lock. `Acquire` prüft die
Verfügbarkeit unter demselben Schloss wie `Prune`. Bis zur Freigabe bleibt
der Baum erhalten. `BeginReset` sperrt neue Leihen und Vorbereitungen sofort
und wartet im Hintergrund auf die Rückgaben.

Die vier Konstanten `libs.ReasonLibs*` liefern die Werte für die Aliase
in `script-runner/internal/contract`.

| Grund | Wann |
|---|---|
| `libs_invalid` | Lock oder Wheel-Datei formal falsch, Datei nicht Wheel (sdist, egg, README), Lock-Eintrag ohne Wheel oder Wheel ohne Eintrag, `requirements.lock` fehlt, Zip beschädigt, unsichere Namen, Symlink, Zip64, Verschlüsselung, Kollisionen |
| `libs_hash_mismatch` | SHA-256 des Wheels steht nicht im Lock (ein Git-Objekt, das nicht zu seinem Hash passt, meldet wie bisher `hash_mismatch`) |
| `libs_platform` | Tags außerhalb der festen Menge (anderes Python, arm64, musllinux, Windows, glibc über 2.41) |
| `libs_too_large` | eine der Grenzen unten |

**Erlaubte Tags:** `cp312-cp312`, `cp3N-abi3` (N ≤ 12) und `cp312`/`py3`/`py3N`
mit ABI `none`, jeweils auf `manylinux1|2010|2014|_2_N_x86_64` (N ≤
`libs.MaxGlibcMinor` = 41, die glibc des Images laut P0) oder `any` (nur ABI
`none`). Wie bei pip genügt ein zulässiges Tag eines komprimierten Satzes
(`py2.py3-none-any`, `manylinux_2_27….manylinux_2_28`).

**Grenzen v1** (`libs.DefaultLimits`, PO/LEAD 15.10.; gezählt wird beim
Entpacken, nie nach dem Zip-Kopf): 128 MiB je Datei, 300 MiB je Wheel und je
Lock („installiert“), 30 000 Dateien je Lock, 2 GiB gesamt (alle Locks auf der
Platte), 256 MiB je `.whl`-Datei, 40 000 Zip-Einträge je Wheel, höchstens
256 Wheels und 256 Lock-Einträge, Kompressionsverhältnis ≤ 64 : 1 je Wheel
(ab 1 MiB entpackt). numpy plus pandas belegen 91 MiB und 2478 Dateien.

**Entpack-Härtung (SEC B4, jede Zeile ein Tabellentest in
`libs/extract_test.go`):**

| B4 | Maßnahme | Test |
|---|---|---|
| a | Größe beim Streamen zählen (nach jedem 32-KiB-Stück: Datei, Wheel, Lock, gesamt, Verhältnis), dem Zip-Kopf nie glauben | `TestExtractLimits`, `TestExtractNeverTrustsHeaderSizes` |
| b | abgewiesen: `..`, absolut, Rückstrich, NUL und Steuerzeichen, Laufwerksbuchstabe, `.`/leere Bestandteile, kein UTF-8, zu lang, reservierter Name `.jnpt-manifest`; doppelte Namen nach Case-Folding (`unicode.ToLower(ToUpper(r))`, auch Elternordner, Datei gegen Ordner, über Wheels hinweg; Lehre #1002) | `TestExtractRejectsUnsafeNames`, `…DuplicateNames`, `…CollisionAcrossWheels` |
| c | Symlinks und Gerätedateien über die externen Attribute (Unix-Typbits, auch bei DOS-Ersteller) | `TestExtractRejectsSpecialFiles` |
| d | Dateien 0444, Ordner 0555, nie setuid/setgid/sticky | `TestExtractNormalizesModes` |
| e | Zip64 und mehrteilige Archive abgewiesen, Einträge begrenzt; das zentrale Verzeichnis wird **vor** dem Zip-Paket geprüft (lückenlos, Feldlängen begrenzt), damit dessen Speicher beschränkt bleibt; verschlüsselte Einträge und Verfahren außer Store/Deflate abgewiesen | `TestExtractRejectsZip64`, `…EncryptedAndUnknownMethods`, `…NotAZip` |
| f | Messtest mit 42.zip-artigen Bomben, misst den Spitzen-Heap während des Entpackens (Grenze 24 MiB Zuwachs, gemessen unter 1,3 MiB) | `TestExtractBombPeakHeap` |

**Manifest `libs/<hash>/.jnpt-manifest` (B3):** JSON mit Fassung, Lock-Hash,
Ordnern und je Datei Pfad, Größe, SHA-256. `libs.Open` räumt beim Start auf
(alles, was kein fertiges 64-Hex-Verzeichnis ist: `.tmp`, `.wheel`, Reste) und
prüft **jedes** Verzeichnis einmal (`verifyDir`: Dateien und Ordner decken sich
mit dem Manifest, Größe, SHA-256, Modi 0444/0555, keine Symlinks); Abweichungen
werden verworfen und der Pin bereitet neu vor. Geprüft wird nur beim Start, nie
je Lauf (Ausnahme der M5-Nachrechnung, SEC B3): Nur der vermittler schreibt
Bibliotheksinhalte; der vorgeschaltete Init legt lediglich die beiden
Wurzelordner an bzw. setzt deren Modi, ohne Inhalte zu verändern. Die Sandbox
liest nur. Je Lauf wird geprüft, dass das Lock im Baum das
bereite ist (SHA-256 gleich `libs`) und `libs/<hash>` noch da ist; sonst
`refused/state`, nie ein stilles Neubauen.

Bei Lesefehlern ohne endgültigen Grund versucht der Manager die Vorbereitung
nach 30 Sekunden erneut. Nach einem Neustart prüft er die Wheels der Pins
erneut, da die gemerkten Prüfsummen nur im Speicher liegen.
`TestStagingNeverVisibleInReadyDuringBuild` prüft die atomare Veröffentlichung,
`TestAcquireHoldsDirectoryAgainstPruneAndReset` den Leihschutz und
`TestEnsureDuringResetStartsNoJob` die Sperre während des Resets.

## Prüfung

`go vet -mod=readonly ./...` und `go test -mod=readonly ./...` im Modul
ausführen. `go test -run Fuzz ./frame/...` prüft die eingecheckte Saat separat.
Die Golden-Tests unter `script-runner/internal/frame` lesen weiterhin die
Originale des Drahtvertrags. Die Unix- und Gateway-Tests liegen beim Vermittler.
