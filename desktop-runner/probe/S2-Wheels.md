# BOX-Abnahme der Linux-Sandbox mit Wheels (#2066 N1)

Auf der VM `jnpt-linuxlaeufer` alle drei Fälle mit **rootless Docker 29**
und **rootless Podman 4.9.3** messen. Die Ergebnisse des früheren S2-Laufs
ersetzen diese Messung nicht. Erst mit sechs belegten Ergebnissen ist die
Auflage für ein Release mit Wheels erfüllt.

## Vorbereitung

Den produktiven Läufer während der Probe gestoppt lassen. Im Modul
`desktop-runner` als `jnpt-runner` arbeiten. Für System-Units einen
Administrator verwenden. Beide Dienste müssen den lokalen Pfad sehen.
Vor jedem Mount-Wechsel die Laufzeit samt Socket wie im
[Runbook](../RUNBOOK-linux.md#quellmount-mit-systemd-einrichten) anhalten.
Erst nach Prüfung der neuen Flags die jeweils verwendete Laufzeit starten.
Bei persistenten rootless Namespaces die Test-VM zwischen Varianten mit
dem jeweiligen Unit-Stand neu starten.

Den geprüften Digest des script-runner-Images in `DIGEST` setzen (mit
`sha256:`). `PAKET` bezeichnet einen freigegebenen Ordner außerhalb des
Caches mit `requirements.lock` und `wheels/`. Benötigt werden numpy, polars,
polars_runtime_32 und alle Abhängigkeiten für CPython 3.12 manylinux x86_64,
mit Version und SHA-256 im Lock. Die Probe ergänzt im synthetisch signierten
Paket ein Kanarien-Wheel. Der Paketordner bleibt unverändert.

Der S2-Test legt seinen Cache neben dem temporären Testzustand unter
`TMPDIR` an. Damit er denselben Mount wie der Dienst prüft, muss `TMPDIR`
exakt auf das Ziel der Unit zeigen. Für den Go-Testprozess ein separates
ausführbares Dateisystem verwenden, auch im Fall `noexec`. Vor dem ersten
Durchgang das Ziel wie im Runbook mit 0700 und Eigentümer `jnpt-runner`
anlegen. Nach einem Neustart die Variablen erneut setzen.

```sh
export TMPDIR=/var/lib/jnpt-runner-libs
export GOTMPDIR="$HOME/.cache/jnpt-s2-go"
mkdir -m 0700 -p "$GOTMPDIR"
findmnt -T "$GOTMPDIR" -o TARGET,VFS-OPTIONS
```

`mkdir -m 0700` ist nötig, weil der Login-Umask unter Ubuntu `0002` ist.
Ein Ordner mit 0775 wird zu Recht als gruppenbeschreibbarer Elternordner
abgewiesen.

Das Testprogramm einmal vorab mit `GOTMPDIR` bauen und dann **ohne**
`GOTMPDIR` ausführen. Go 1.26 legt `t.TempDir()` unter `GOTMPDIR` an, nicht
unter `TMPDIR`. Mit gesetztem `GOTMPDIR` läge der Test-Cache unter
`$HOME/.cache` statt im Ziel der Unit, und Fall B scheiterte fälschlich mit
`libs_dir muss mit nosuid,nodev eingehängt sein`. `probe/s2-wheels.sh` setzt
die Variablen nicht um. Deshalb die Messung mit den folgenden Zeilen fahren.

```sh
go test -c -o "$GOTMPDIR/client.test" ./internal/client
s2() { # $1 = docker oder podman
  (cd internal/client && env -u GOTMPDIR -u JNPT_S2_SMOKE \
    JNPT_S2_LIBS="$(cd "$PAKET" && pwd -P)" \
    JNPT_S2_CLI="$(command -v "$1")" \
    JNPT_S2_DIGEST="$DIGEST" \
    "$GOTMPDIR/client.test" -test.count=1 -test.v -test.run '^TestSandboxS2$')
}
```

## Messung je Variante

Pro Laufzeit Version und Rootless-Status sichern. Docker muss in
`SecurityOptions` den Eintrag `rootless` melden, Podman bei `Rootless`
den Wert `true`. Den auf der VM eingerichteten lokalen User-Socket verwenden.
Jeweils den passenden Block ausführen.

```sh
docker version --format '{{.Server.Version}}'
docker info --format '{{json .SecurityOptions}}'
findmnt -T "$TMPDIR" -o TARGET,SOURCE,VFS-OPTIONS
s2 docker
```

```sh
podman version
podman info --format '{{.Host.Security.Rootless}}'
findmnt -T "$TMPDIR" -o TARGET,SOURCE,VFS-OPTIONS
s2 podman
```

Podman 4.9.3 hält einen eigenen rootless Mount-Namespace im Pause-Prozess
(`catatonit -P`). Ein Remount auf dem Host erreicht ihn nicht. Nach jedem
Mount-Wechsel (Rezept einrichten, Fall A, Fall C, Wiederherstellung) deshalb
vor der Podman-Messung als `jnpt-runner` `podman system migrate` ausführen.
Den wirksamen Stand belegt `nsenter -t <Pause-PID> -m findmnt --mountpoint
/var/lib/jnpt-runner-libs`. Docker braucht das nicht, weil das Stoppen von
`docker.service` den rootlesskit-Namespace beendet.

Bei beiden Gegenproben muss der Go-Test scheitern. Da der Job keinen
Werkzeugaufruf erreicht, kann zusätzlich `MCP 0` erscheinen. Entscheidend
ist die jeweils genannte Ablehnung. Ein Fehler beim Start des Go-Testprogramms,
ein fehlgeschlagener Pull oder ein anderer Containerfehler zählt nicht.

### A. Ohne Rezept

Vor Installation der Unit messen. Ist sie bereits installiert, als
Administrator bei gestoppten Diensten ausführen.

```sh
unit=$(systemd-escape --path --suffix=mount /var/lib/jnpt-runner-libs)
sudo systemctl disable --now "$unit"
```

Mit `findmnt -T` prüfen, dass dem darunterliegenden Dateisystem mindestens
eines der beiden Flags fehlt. Sind beide bereits gesetzt, die Gegenprobe
auf einer passenden Test-VM wiederholen. Keine Schutzflags des
übergeordneten Dateisystems entfernen. Beide Laufzeiten müssen vor dem
Containerstart die folgende Ablehnung melden.

> refused/runtime libs_dir muss mit nosuid,nodev eingehängt sein (Runbook Abschnitt Bibliotheken)

### B. Mit Rezept

Den [vollständigen Block aus dem Runbook](../RUNBOOK-linux.md#quellmount-mit-systemd-einrichten)
unverändert ausführen. Die Unit entspricht
[`systemd/jnpt-runner-libs.example.mount`](../systemd/jnpt-runner-libs.example.mount).
Mit `systemctl cat "$unit"` und `findmnt --mountpoint "$cache" -o TARGET,VFS-OPTIONS`
den installierten Stand belegen. Beide Läufe müssen bestehen.

- `S2 LIBS OK` enthält die importierten Versionen, EROFS und die Zeile aus
  `/proc/mounts` mit `ro,nosuid,nodev` ohne `noexec` für `/libs/<64 Hex>`.
  Die Probe rechnet mit beiden Bibliotheken, prüft die Importpfade, versucht
  eine Datei anzulegen und prüft die inaktive .pth-Kanarie sowie die
  Abwesenheit von pip und ensurepip.
- `S2 OK` belegt zusätzlich die ursprünglichen S2-Prüfungen.

### C. Mit noexec

Nach Stoppen der Laufzeiten als Administrator nur den Cache-Bind-Mount
ändern. Die Unit auf der Platte bleibt unverändert. Zwischen Remount und
Messung nicht neu booten, da sonst das Rezept mit `exec` wieder gilt.

```sh
cache=/var/lib/jnpt-runner-libs
sudo mount -o remount,bind,nosuid,nodev,noexec "$cache" "$cache"
findmnt --mountpoint "$cache" -o TARGET,VFS-OPTIONS
```

Die Ausgabe muss `nosuid,nodev,noexec` enthalten. Für Podman danach
`podman system migrate` als `jnpt-runner` ausführen, sonst misst der Lauf
den alten Mount mit `exec` und besteht fälschlich. Nach dem Start der
jeweiligen Laufzeit in einer zweiten Sitzung vor der Probe
`docker events --filter event=die --format '{{json .}}'` bzw.
`podman events --filter type=container --format json` mitlaufen lassen.
Exitcode des Probecontainers vor dem automatischen Entfernen sichern.
Erwartet wird **Exit 78** von `mount_check.py` vor dem Wächterstart.
Der Läufer meldet dafür den folgenden Fehler.

> refused/runtime Mount /libs erfordert ro,nosuid,nodev und ausführbare Bibliotheken.

Bei abweichender Vererbung oder anderem Exitcode den Befund melden.
Nach der Messung die Laufzeiten wieder stoppen, die Original-Unit mit
`sudo systemctl restart "$(systemd-escape --path --suffix=mount /var/lib/jnpt-runner-libs)"`
neu einhängen und die Flags sowie beide positiven Läufe aus B bestätigen.

Je Fall Laufzeitversion, Digest, Unit, Quellflags, Testausgabe und ggf.
Exitcode dokumentieren. Die frühere Probe ohne Bibliotheken bleibt über
`sh probe/s2.sh docker "$DIGEST"` bzw. mit `podman` verfügbar.
