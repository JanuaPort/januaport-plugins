# Geteilte Bibliothekspakete (JanuaPort/januaport#2224)

Mehrere Skript-Pins teilen einen Stand an Wheels: beim zentralen Läufer und,
über `/desktop/package`, beim Desktop-Läufer für Windows und Linux. Vertrag: [contract/README.md](../contract/README.md#bibliothekspakete-januaportjanuaport2224).

## Formen

- **Verweis:** `requirements: pakete/<name>/<nummer>/requirements.lock`; Name
  `[a-z0-9][a-z0-9_-]{0,62}`, Nummer `[1-9][0-9]{0,5}`
  (`manifest.Manifest.Package`). Neben `requirements.lock` die einzige gültige
  Form. Der Paketpfad entsteht nur aus dem geprüften Manifest.
- **Paketordner:** nur `requirements.lock` und `wheels/*.whl`
  (`store.LoadLibsPackage`). Fehlt er oder das Lock, oder liegt mehr darin:
  `libs_invalid`. Symlink und Gitlink behalten ihre Gründe.
- **Skriptordner neben einem Verweis:** kein eigenes `requirements.lock`, kein
  `wheels`, keine Überschneidung mit dem Paketordner, sonst `libs_invalid`
  (`mediator.packageFolder`).

## Invarianten

1. Skript und Paket stammen aus demselben Commit. Die Speicherquelle öffnet
   außer dem Pin-Pfad nur den abgeleiteten Paketpfad (`store.openObjects`).
2. Paketdateien gehen nur in die Bibliotheksvorbereitung, nie in den
   Skriptbaum und nie als `entry`.
3. Der Cache hängt weiter an der Lock-Prüfsumme: Zwei Pins mit demselben Paket
   teilen einen entpackten Baum.
4. Hülle und Verweis gehören zusammen (`huelle.Open`): Verweis ohne zweites
   Bündel und zweites Bündel ohne Verweis sind ein Fehler, ebenso anderer
   Commit, anderer Pfad, Restbytes und mehr als 128 MiB. Das gilt an jeder
   Stelle, die ein Bündel öffnet: Abholer, erneutes Lesen vor dem Lauf, Bote
   (Content-Type passend zum Inhalt) und Probe. App-Bündel nehmen nie eine Hülle.
5. Der Probelauf rechnet `libs` aus dem Lock des Pakets und verlangt dieselbe
   Baum-ID des Paketordners wie bei der Basis. Gleicher Verweis mit anderem
   Inhalt wird abgewiesen.
6. Ist das Paket eines Verweises noch nicht gelesen (vorübergehender Fehler),
   räumt der Abgleich den Cache nicht auf.

## Meldung und Fähigkeit

- `PinStatus.Package`, `ListedPin.Package` und `DesktopPinStatus.Package`: `{name,number,lock_sha256}`,
  gesetzt, sobald das Lock des Pakets gelesen ist, auch bei späterem Fehler.
  Ohne Verweis fehlt das Feld. Der Kern liest die Metadaten ohne strenge
  Feldprüfung; ein älterer Kern ignoriert es.
- Der Bote sendet `X-Jnpt-Bibliothekspaket: 1` beim Holen von Speicherbündeln
  und Probe-Paketen, nicht bei der Pin-Liste.

## Geräte-Pins (`mediator/desktop.go`)

- Ein Geräte-Pin mit Verweis ist `ready`, wenn der Paketordner desselben
  Commits den Formen oben genügt (`store.LoadLibsPackage`), der Skriptordner
  weder eigenes Lock noch `wheels` hat und sich nicht mit ihm überschneidet
  (`libs_invalid`; Symlink, Gitlink und Namen behalten ihre Gründe) und beide
  Bündel samt Rahmen in 128 MiB passen (`libs_too_large`, Abruf 413).
- `/desktop/package` liefert die Hülle nur bei genau einem Kopf
  `X-Jnpt-Bibliothekspaket: 1`, sonst 404 wie bei einem unbekannten Paar. Ohne
  Verweis bleibt die Antwort mit und ohne Kopf bytegleich.
- Wheels und Laufzeit bleiben für den Vermittler undurchsichtig: Der
  Bibliotheksbau für die Linux-Sandbox läuft für Geräte-Pins nicht, die Prüfung
  liegt beim Gerät.
- `desktop_pins[].package` nennt `{name,number,lock_sha256}` wie bei
  Skript-Pins, sobald das Lock gelesen ist; ohne Verweis fehlt das Feld.
- Die Hülle für Geräte hat eine eigene Golden, die beide Läufer nachrechnen:
  [desktop-runner/contract/golden-paket](../../desktop-runner/contract/golden-paket/README.md).

## Stolperfalle

Der Bote lädt ein vorhandenes `<name>-<commit>.pkg` nicht neu. Liefert ein Kern
ohne Paketunterstützung für einen Pin mit Verweis ein einfaches Bündel, bleibt
der Pin `invalid/hash_mismatch`, auch nach einem Kern-Update, bis er auf einen
neuen Commit gesetzt oder entfernt und neu angelegt wird. Reihenfolge: erst der
Kern, dann der Pin.

## Tests

`internal/manifest/paket_test.go`, `internal/huelle/huelle_test.go` (samt Golden
`contract/golden/paket-huelle/`, Bausteine in `internal/huelle/huelletest`),
`internal/store/paket_test.go`, `internal/fetcher/paket_test.go`,
`internal/apphost/huelle_test.go`, `internal/mediator/paket_test.go`,
`internal/contract/paket_test.go`, `internal/mediator/paket_geraet_test.go`.
