# Linux-Betrieb von Sandbox und Containern

Nach einem Update die Ausgabe von `jnpt-runner --version` mit der Version
im ersten Heartbeat vergleichen. Beide und die Kopplung verwenden die Release-Version.

## Ad-hoc-Start nach Dienststart oder vorigem Lauf (#2076)

Bei `refused/offline` im Dienstjournal nach `Nachhol-Sync` oder `Startprüfung`
suchen. Der erste Eintrag betrifft einen veralteten lokalen Stand. Der zweite
betrifft den erneuten Manifestabruf nach der Image-Prüfung. Dieser Abruf ist
auch bei lokal vorhandener Basis und erfolgreichem erstem Sync erforderlich.
`Drosselung` bedeutet HTTP 429, `Netz- oder Serverfehler` einen Netzfehler oder HTTP 5xx.
Der Läufer holt ein veraltetes Manifest einmal nach. Nach Behebung der Störung
oder Ablauf der Drosselung den Auftrag erneut auslösen. Bei `refused/manifest`
die Klasse hinter `Manifest:` prüfen. Bei `Startprüfung Signatur oder Inhalt`
die signierte Hülle und Gerätebindung prüfen, bei `Startprüfung Sequenz`
den Stand mit Heartbeat und Auftrag vergleichen, bei `Startprüfung Pin`
Änderungen oder Entzug des Pins prüfen. `Sandbox-Paket` und `Wheels`
verweisen auf den Paket- bzw. Bibliotheksschritt bei `refused/state`.

## Basis-Image offline installieren (#2068)

**Attestierung belegt Herkunft, keine Freigabe.** Die Index-Attestierung
entsteht vor den Sonden. Gleichen Sie den Index mit dem signierten Katalog
oder dem nach grünen Sonden gesetzten Image-Tag ab. Die Offline-Dateien
entstehen erst nach diesem Tag. Der Pin enthält weiter den vollen Index-Digest.

1. Auf einem Rechner mit Netz die [Linux-Vorschau prüfen](README.md#linux-vorschau-herunterladen-und-prüfen).
   Im selben Verzeichnis steht jetzt die geprüfte `basis.json`. Mit GitHub CLI
   und jq das zugehörige Archiv holen und alle drei Herkunftsnachweise prüfen.

```bash
(
set -eu
repo=JanuaPort/januaport-plugins
version=$(jq -er .script_runner_version basis.json)
tag="script-runner-v$version"
index=$(jq -er .index basis.json)
gh release download "$tag" --repo "$repo" -p script-runner-basis.tar.gz
for subject in basis.json script-runner-basis.tar.gz "oci://ghcr.io/januaport/script-runner@$index"; do
  gh attestation verify "$subject" --repo "$repo" \
    --signer-workflow JanuaPort/januaport-plugins/.github/workflows/script-runner-release.yml \
    --source-ref "refs/tags/$tag"
done
printf '%s  script-runner-basis.tar.gz\n' "$(jq -er .tar_sha256 basis.json)" | sha256sum -c -
printf 'Freigabe prüfen für %s, Index %s\n' "$tag" "$index"
)
```

2. Beide geprüften Dateien gegen Austausch geschützt auf den Zielrechner
   übertragen. Den Dienst stoppen. Als Dienstnutzer mit derselben rootless
   Docker- oder Podman-Umgebung und aus dem Übergabeverzeichnis aufrufen.
   Im Zustandsverzeichnis zusätzlich Platz für eine Archivkopie vorsehen.

```sh
jnpt-runner image laden script-runner-basis.tar.gz --basis basis.json
```

3. Der Läufer prüft lokal SHA-256 und Tags der privaten Kopie. Zeigt der Release-Tag
   bereits auf `index` oder `config`, meldet er „Basis bereits vorhanden und
   geprüft, Archiv nicht geladen.“ Sonst lädt er über
   stdin und vergleicht die vollständige ID. Dann meldet er bei Erfolg
   „Basis-Image geladen und geprüft.“ Beide Erfolge haben Exitcode 0. Bei Abweisung versucht er,
   ein fremdes Image per vollständiger ID zu entfernen und die vorige
   Tag-Zuordnung wiederherzustellen. Ohne verlässliche ID bleibt das Image erhalten.
   Bei Fehler den lokalen Tag und freien Platz prüfen. Die Herkunftsprüfung
   erfolgt ausschließlich vor der Übergabe.
4. **Nach dem Laden im Kern den Pin mit `"basis"` als Wert für `sandbox.image` anlegen.**
   Vergleichen Sie den aufgelösten Index mit dem geladenen Release.
   Erst der synchronisierte Pin schützt das Image. Ohne Pin kann der
   [Image-Besen](#image-besen-2068) die ungenutzte Basis nach 24 Stunden
   entfernen, bei Plattennot schon früher.
5. Vor dem Dienststart mit dem Wert von `index` aus Schritt 1 prüfen
   (bei Podman `docker` durch `podman` ersetzen).

```sh
docker image inspect --format '{{.Id}} {{.RepoDigests}}' "ghcr.io/januaport/script-runner@$index"
```

   Manche Stores verlieren beim Import die Registry-Zuordnung. Fehlt der
   Index in den RepoDigests oder lässt sich die Referenz nicht auflösen,
   braucht der reguläre Start weiterhin Registry-Zugriff. Die Verbindung
   zum Kern bleibt für Aufträge erforderlich.

## Image-Bereitstellung und Start (#2068)

**Kern vor Läufer aktualisieren.** Der Server verwendet weiter Vertrag 7 mit
Rückfall auf 6. Prüfen Sie beim Wechsel einen Ad-hoc-Auftrag und einen Zeitplan.

1. Docker oder Podman prüft vor jedem Lauf die freigegebene Referenz
   `repo@sha256:<Digest>` mit `image inspect --format '{{.Id}} {{.RepoDigests}}'`.
   Bei lokalem Treffer entfällt der Pull. Scheitert der Aufruf, zieht der
   Läufer genau diese Referenz einmal und prüft sie erneut. Eine erfolgreiche
   Inspektion mit ungültiger ID oder abweichendem Digest sperrt den Start.
2. Für beide Inspektionen und den möglichen Pull zusammen gelten fest **900 Sekunden**.
   Bei `refused/runtime` mit „Image-Bereitstellung nach 900 Sekunden abgebrochen.“
   prüfen Sie die lokale Laufzeit, Registry-Erreichbarkeit und Leserechte des
   Dienstnutzers. Bis dahin fordert der Läufer kein Lauf-Token an. Die Wandzeit
   des Jobs läuft erst nach der Bereitstellung. Die Startfrist des Auftrags gilt weiter.
3. Der Läufer fragt die Stornoliste per Heartbeat ab und prüft das neu gelesene,
   signierte Manifest. Bei Storno, geändertem oder entzogenem Pin, abgelaufener
   Startfrist oder fehlender Kernverbindung bleibt der Lauf gesperrt. Das gilt
   auch für werkzeuglose Zeitpläne, die weiterhin kein Lauf-Token benötigen.
4. Erst danach folgt bei Bedarf die Startfreigabe. `run --pull never` verwendet
   die vollständige lokale Image-ID `sha256:<64 kleine Hex-Zeichen>` aus demselben
   Aufruf wie die geprüften RepoDigests. Bei einer Sandbox muss die ID dem
   Index `sandbox.image` entsprechen. Ab Vertrag 7 gilt zusätzlich die vom
   Kern signierte `sandbox.config` desselben Pins. Unter 6 und ohne Feld
   (etwa bei einem eigenen Digest) genügt der Index in den RepoDigests. Passt
   das Image nicht, steht im Lauf-Log
   `Lokales Image passt nicht zum freigegebenen Digest`. Die lokale `basis.json` erteilt keine Startfreigabe.
   Ein zwischenzeitlich entferntes Image führt zum Fehler.

## Image-Besen (#2068)

**Auch selbst gesetzte Tags unter `ghcr.io/januaport/script-runner` können
verschwinden.** Verwenden Sie für eigene Tags ein separates Repository.
Der Läufer entfernt nur Referenzen in genau diesem Repository mit
`image rm repo@sha256:…` oder `image rm repo:tag`. Er verwendet dafür
weder Image-IDs noch Force oder Prune. Gemeinsame Schichten und andere
Referenzen können weiter Platz belegen.

Nach erfolgreicher Synchronisierung prüft der Läufer ungefähr stündlich
zwischen den Jobs. Er schützt Images, deren lokale ID oder RepoDigest zu
einem Sandbox- oder Container-Pin im signierten Manifest passt. Ab Vertrag 7
zählt auch `sandbox.config`. Der Läufer behält zudem alle Images
von Containern mit Label `ai.januaport.run`, auch von gestoppten.
Die separate Bereinigung verwaister Container beim Dienststart bleibt bestehen.

Für jedes lokale Image merkt sich der Prozess nur den letzten Nutzungszeitpunkt
im RAM. Bei unbekannter Nutzung beginnen die 24 Stunden mit der ersten Sichtung
neu, auch nach Dienstneustart. Ein Lauf aktualisiert die Zeit am Ende.
Bei **weniger als 5 % oder weniger als 1 GiB** freiem Platz entfällt nur
die Frist. Gemessen wird mit `statfs` am lokalen `DockerRootDir` (Docker)
oder `store.graphRoot` (Podman) aus `info --format '{{json .}}'`.
Prüfen Sie dort als Dienstnutzer mit `df -h`. Ist die Messung nicht möglich,
bleibt die Frist bestehen. Fehlgeschlagene Löschungen können beim nächsten
Durchgang erneut versucht werden.

Der [Plattenstand im Heartbeat](contract/README.md#plattenstand-im-server-heartbeat)
nutzt dieselbe Messung. Fehlt bei bestätigtem Opt-in nur `images`, prüfen
Sie, ob der vom Daemon gemeldete absolute Pfad dem Dienst lokal zugänglich
ist. Für `zustand` und `libs` prüfen Sie `state_dir` und `libs_dir` getrennt.

## Objekte lesen

1. Prüfen Sie beim Kern die Geräterouten für Vertrag 7, die Lesefreigabe
   der Ablage und die Berechtigung des Laufs. Verwenden Sie eine rootless
   Sandbox mit Go-Wächter. Tragen Sie `etl_objekt_url` in `declared_tools`
   des signierten Pins und in `tools` der `jnpt-desktop.yaml` ein.
   Das gilt für Zeitplan und Ad-hoc. Ohne Scope oder unter Vertrag 6
   antwortet der Läufer lokal mit `abgewiesen`. Der Rohstrom ist unabhängig.
2. Erlauben Sie dem Läufer DNS und direktes HTTPS zum Speicher mit
   vertrauenswürdiger Zertifikatskette. Der Host muss vom Gateway abweichen.
   Derselbe Hostname wird auch auf einem anderen Port abgewiesen (`vertrag`).
   Trägt der Speicher ein Zertifikat der eigenen Firma, nehmen Sie deren
   Stelle in den Zertifikatsspeicher des Servers auf und starten den Dienst
   neu. `--ca` beim Koppeln gilt nur für das Gateway, nicht für den Speicher.
   Steht das Gateway hinter einem Proxy, muss dort `JNPT_TRUSTED_PROXY_CIDR`
   gesetzt sein. Sonst endet jede Anfrage mit `abgewiesen`.
   Umgebungsproxy, Cookies, Umleitungen und automatische Kompression sind
   ausgeschaltet. Die Sandbox bleibt ohne Netz. Pro Verbindung prüft der
   Läufer nach DNS jede Adresse, einschließlich IPv4 in IPv6-Schreibweise.
   Gesperrt sind 0.0.0.0/8, 127.0.0.0/8, 169.254.0.0/16, 224.0.0.0/4,
   ::/96 (mit :: und ::1), fe80::/10, ff00::/8, fd00:ec2::254 und
   100.100.100.200. Andere private Netze bleiben für
   internes MinIO erreichbar. Beschränken Sie den ausgehenden Verkehr
   zusätzlich auf die vorgesehenen Speicherziele.
3. Prüfen Sie je Ablage auf AWS bzw. MinIO vor der Freigabe mit Testdaten
   [HEAD und If-Match](../docs/objekt-urls.md). HEAD muss Größe und
   einen starken ETag liefern. Ein GET ohne oder mit geändertem signiertem
   Range muss jeweils 403 ergeben. Ein korrekt signierter GET mit absichtlich
   falschem If-Match muss 412 ergeben. Andernfalls bleibt Lesen aus.
   Empfohlen sind höchstens 120 s
   Gültigkeit und eine passende Obergrenze für `s3:signatureAge` von
   120000 ms. S3 prüft beim Start. Eine geänderte Ablagefreigabe greift
   beim nächsten Öffnen. Ein Laufabbruch beendet den laufenden Abruf.
   Keine Personendaten in Schlüsseln, keine signierten URLs oder ETags in Diagnosen.
4. Testen Sie ein kleines Objekt mit bekannter Länge und SHA-256. Prüfen
   Sie Platz im tmpfs unter `/work`. Pro Lauf ist eine Übertragung zugleich
   möglich. Erst `ok` bestätigt das vollständige Objekt. Der Läufer
   wiederholt den GET nicht. Das Ergebnis an den Kern ist ein eigener
   Versuch mit einer Sekunde Frist. Eine fehlende Meldung allein beweist
   keinen Fehler des Jobs.
5. Testen Sie auch eine leere Datei. Die Kernantwort enthält nur
   Transfer-ID und Länge null. Es folgt kein GET. Prüfen Sie die leere
   Zieldatei und genau einen Beleg mit null Bytes und dem SHA-256 der
   leeren Eingabe. Nach HEAD bucht der Kern ein Objekt und null Bytes.
   Belege ändern das Budget nie.

| Status | Prüfung |
|---|---|
| `abgewiesen` | Vertrag, Scope, Geräteausweis, Rechte und laufende Übertragung prüfen. |
| `zu_gross` | Bei HTTP 413 vom Kern Restbudget, Objektgröße (höchstens 5 GiB) und Anzahl (höchstens 1000 je Lauf) prüfen. |
| `vertrag` | Form der Antwort, Länge, Gültigkeit, GET, Range, If-Match, Ziel und Rahmenfolge prüfen. Auch ein vorzeitiges Dateiende kann diesen Status auslösen. |
| `abgebrochen` | HTTP 412 deutet auf eine Änderung seit HEAD hin. Nur 206 mit genau passendem Content-Range und exakter Länge ist zulässig. Auch RequestTimeout, Verbindungsfehler oder ein langsamer Leser können den Abruf abbrechen. |
| `fehler` | Erreichbarkeit, Drosselung und Verfügbarkeit des Kerns prüfen. |

Es gilt die frühere Grenze aus Wandzeit und Lauf-Token. Innerhalb dieser
Frist gelten 15 s für die Ausstellung, je 10 s für Verbindungsaufbau und TLS,
15 s für Antwortköpfe, 30 s für Stillstand einschließlich Abrufpausen und
10 s je Schreibvorgang zum Job. Bei blockierter Pipe kann der Endrahmen
ausbleiben. Der Läufer meldet den Abbruch mit den vollständig gesendeten Bytes.

## Rohstrom

Prüfen Sie zuerst Vertrag 7, die rootless Laufzeit und `etl_stream` im
signierten Pin sowie im Paket. Ohne Deklaration endet ein Stromrahmen mit
`limit/frame`. Unter Vertrag 6 erhält das Skript beim Abruf `vertrag`.
Unter Vertrag 7 steht der Status im Ergebnisfeld `stream`. Nur `fertig`
bestätigt den vollständigen Empfang.

Bei einer Abweisung enthält `etl_end` den Status `abgewiesen`, den HTTP-Code
und gegebenenfalls `retry_after_s`. Das Python-SDK liefert diese Zahlen in
`StreamRefused.code` und `StreamRefused.retry_after`. Der Bericht enthält
nur Status und Zähler. Prüfen Sie die Ursache vor einem neuen Lauf.

| Code | Prüfung |
|---|---|
| 401 | Kopplung, Gerätewiderruf und Ablauf des Lauf-Tokens prüfen. Keine Token in Diagnosen übernehmen. |
| 403 | Freigabe der Abfrage, Datenfilter und Rechte des Laufs prüfen. |
| 409 | Belegten Strom oder Konflikt mit einem laufenden Auftrag prüfen. |
| 429 | Auslastung und Abrufgrenzen prüfen. |

Warten Sie mindestens die angegebene Zahl Sekunden vor einem neuen Lauf.
Fehlt sie, gibt der Kern keine Wartezeit vor. Keine Wiederholungsschleife
im Skript. Bei Widerruf oder Verbindungsverlust Teilergebnisse verwerfen.
Ein abgebrochener Strom führt bei sonst erfolgreichem Skript zu `error/stream`.
`limit/wall` und `limit/sandbox_lost` bleiben erhalten. Für die Abnahme auf
beiden Laufzeiten siehe [Probe](probe/strom.md).

## Bibliotheken

In [runner.json](systemd/runner.example.json) zeigt `libs_dir` auf einen eigenen
lokalen Ordner für genau einen Läufer. Ohne Angabe verwendet der Läufer bei
`state_dir=/var/lib/jnpt-runner/state` den Ordner `/var/lib/jnpt-runner-libs`.
Der private Elternordner des Zustands unterliegt rekursiv 0700/0600. Die Unit
legt den getrennten Cache mit Eigentümer `jnpt-runner` und 0700 an. Nur der
fertige Baum unter dem Lock-Hash erhält 0755 für Ordner und 0644 für Dateien.
Der Container sieht nur diesen Baum. Für eigene Pfade den Ordner mit 0700
vorbereiten. Elternordner müssen root oder dem Läufer gehören. Schreibrechte für Gruppe oder andere erfordern das Sticky-Bit. Den Pfad in der Unit unter `ReadWritePaths` ergänzen.

Der Läufer prüft bei Docker und Podman vor jedem Lauf mit Bibliotheken per
`statfs` auf `libs_dir` die Flags `ST_NOSUID` und `ST_NODEV`. Das gilt auch
für den Standardort und bei Cache-Treffern. Fehlt ein Flag oder scheitert
die Abfrage, endet der Lauf vor Startfreigabe und Image-Inspektion mit
`refused/runtime` und der Meldung

> libs_dir muss mit nosuid,nodev eingehängt sein (Runbook Abschnitt Bibliotheken)

### Quellmount mit systemd einrichten

Läufer und rootless Laufzeit müssen denselben lokalen Pfad sehen. Das
[Beispiel](systemd/jnpt-runner-libs.example.mount) bindet das Cache-Verzeichnis
auf sich selbst. `systemd-escape --path --suffix=mount /var/lib/jnpt-runner-libs`
ergibt `var-lib-jnpt\x2drunner\x2dlibs.mount`. Der installierte Dateiname muss
genau so lauten. Die Shell-Variable im Rezept erhält die Backslashes.

1. Im Wartungsfenster die Läuferjobs beenden und `jnpt-runner.service` stoppen.
   Vor dem ersten Start des rootless Daemons einrichten. Läuft er bereits,
   als Dienstnutzer die verwendete Laufzeit einschließlich Socket anhalten
   (Docker mit `systemctl --user stop docker.socket docker.service`, Podman
   mit `systemctl --user stop podman.socket podman.service`, jeweils nur
   installierte Units). Laufende Container vorher geordnet beenden.
2. Als Administrator auf dem Host mit vorhandenem Konto `jnpt-runner` ausführen.
   Den Ordner vorab anlegen, weil die Mount-Unit vor dem Läufer startet.
   Am Ziel darf es keinen anderen Mount oder fstab-Eintrag geben.

```sh
set -eu
cache=/var/lib/jnpt-runner-libs
unit=$(systemd-escape --path --suffix=mount "$cache")
sudo install -d -o jnpt-runner -g jnpt-runner -m 0700 "$cache"
sudo tee "/etc/systemd/system/$unit" >/dev/null <<'UNIT'
[Unit]
Description=JanuaPort-Bibliothekscache mit nosuid und nodev
Before=jnpt-runner.service

[Mount]
What=/var/lib/jnpt-runner-libs
Where=/var/lib/jnpt-runner-libs
Type=none
Options=bind,nosuid,nodev,exec

[Install]
WantedBy=local-fs.target
UNIT
sudo systemd-analyze verify "/etc/systemd/system/$unit"
sudo systemctl daemon-reload
sudo systemctl enable --now "$unit"
sudo systemctl is-active "$unit"
findmnt --mountpoint "$cache" -o TARGET,SOURCE,VFS-OPTIONS
```

3. Prüfen, dass der Zielpfad selbst eingehängt ist und die VFS-Optionen
   `nosuid,nodev` enthalten. `exec` zeigt sich durch das Fehlen von `noexec`.
   Beim Booten startet systemd den Mount über `local-fs.target` vor den
   regulären Benutzerdiensten. `Before=jnpt-runner.service` ordnet den
   Läufer dahinter ein. Der rootless Docker-Daemon läuft im separaten
   Benutzer-Manager. Beim Einrichten erst jetzt als Dienstnutzer
   `systemctl --user start docker.service` oder
   `systemctl --user start podman.socket` ausführen. Bleibt ein älterer
   rootless Mount-Namespace bestehen, den Host im Wartungsfenster neu starten.
   Podman behält die alten Mount-Flags im Mount-Namespace seines
   Pause-Prozesses, bis `podman system migrate` läuft. Wurde das Rezept
   aktiviert, während Podman für `jnpt-runner` schon lief, deshalb als
   Dienstnutzer `podman system migrate` ausführen, bevor Podman wieder
   startet. Eine Sicherheitslücke ist das nicht: Der Läufer prüft die
   Flags vor jedem Lauf per `statfs`, und der Job prüft den wirksamen Mount
   in `mount_check.py`. Ohne `migrate` lehnt Podman also höchstens
   fälschlich ab oder läuft mit dem alten, ebenfalls geprüften Mount.
4. Nach erfolgreicher [BOX-Abnahme](probe/S2-Wheels.md) den Läufer mit
   `sudo systemctl start jnpt-runner.service` starten. Ein Flag nur im
   Mount-Namespace des Läufers reicht dem separaten Daemon nicht.

Für ein eigenes `libs_dir` die Variable `cache` sowie `What` und `Where` auf
denselben absoluten Pfad setzen. Den Unit-Namen neu berechnen.

### Prüfung im Container

| Laufzeit | Argument und Grenzen |
|---|---|
| Docker | [Bind-Mount](https://docs.docker.com/engine/storage/bind-mounts/#options-for---mount) mit `--mount type=bind,src=QUELLE,dst=/libs/HASH,readonly`. Die CLI kennt hier kein nosuid oder nodev. [runc v1.2.6](https://github.com/opencontainers/runc/blob/v1.2.6/libcontainer/rootfs_linux.go) übernimmt beim erneuten Bind-Remount mit gesperrten Flags die Quellflags (siehe `mntLockFlags`). Die konkrete Laufzeit entscheidet über die Vererbung. |
| Podman | [Volume-Optionen 4.9.3](https://github.com/containers/podman/blob/v4.9.3/docs/source/markdown/options/volume.md) erlauben `-v QUELLE:/libs/HASH:ro,nosuid,nodev`. |

Bei beiden Laufzeiten prüft der feste Einstieg mit Python `-I -S -B` die
wirksamen Optionen in `/proc/self/mountinfo`, bevor er sich per exec durch den
Wächter ersetzt. Fehlt der eindeutige Mount, fehlt ein Flag, ist ein Unterbaum
überdeckt oder gilt `noexec`, endet er mit 78 vor dem ersten Jobrahmen
(`refused/runtime`). Native Python-Module benötigen ausführbare Mappings.
Bei einem Fehler Quellmount und Laufzeit prüfen, danach die
[BOX-Probe](probe/S2-Wheels.md) wiederholen. Keine Flags abschalten.

### Gegenproben auf der Test-VM

- **Ohne Rezept** auf einem Dateisystem, dem mindestens eines der beiden
  Flags fehlt, muss der Läufer vor dem Containerstart mit `refused/runtime`
  und der oben angegebenen Meldung „libs_dir muss mit nosuid,nodev eingehängt
  sein (Runbook Abschnitt Bibliotheken)“ abbrechen.
- **Mit `noexec`** statt `exec` bleiben `nosuid,nodev` gesetzt. Die Hostprüfung
  lässt den Start zu. Im Container muss `mount_check.py` mit **Exit 78** vor dem
  Wächterstart abbrechen. Erwartet wird `refused/runtime` mit
  „Mount /libs erfordert ro,nosuid,nodev und ausführbare Bibliotheken.“

Die [Messanleitung](probe/S2-Wheels.md) beschreibt beide Laufzeiten und
die Wiederherstellung. Vor einem Release mit Wheels müssen alle drei Fälle
je Laufzeit belegt sein.

## Platz und Bereinigung

- Größe mit `du -sh /var/lib/jnpt-runner-libs` und freien Platz mit
  `df -h /var/lib/jnpt-runner-libs` prüfen. Platz je unterschiedlichem
  Lock zusätzlich zu `/work` einplanen. Die Messung nennt bis ca. 490 MiB
  entpackt. Es gelten 512 MiB Nutzdaten und 30 000 Dateien je Lock,
  300 MiB je Wheel und 256 MiB je entpackter Datei. Das Paket bleibt bei
  128 MiB. Staging braucht zusätzlich Platz für einen Neubau und ein Wheel.
- Es gibt keine automatische Verdrängung nach Alter oder Gesamtgröße.
  Bei knappem Platz den Dienst stoppen, als Läufer-Nutzer
  `jnpt-runner prune-libs --config /etc/jnpt-runner/runner.json`
  ausführen und den Dienst wieder starten. Der Befehl entfernt alle
  Hash-Bäume, Siegel und privaten Bauverzeichnisse einschließlich
  Absturzresten. Er braucht die Läufersperre und die exklusive Cache-Sperre.
- Beim nächsten Lauf baut der Läufer fehlende oder manipulierte Bäume
  aus geprüften Paketbytes neu auf. Bei Prüffehlern oder Platzmangel
  endet der Lauf mit `refused/state`. Widerruf und Neukopplung räumen
  den Cache ebenfalls auf.
