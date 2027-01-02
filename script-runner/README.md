# script-runner — Skript-Läufer für JanuaPort

Der Skript-Läufer führt **gepinnte Python-Skripte** aus dem Git-Repository des
Betreibers oder aus freigegebenen Speicherpaketen aus. Eine KI ruft ein Skript
über JanuaPort wie ein Werkzeug auf;
das Skript darf dabei selbst JanuaPort-Werkzeuge benutzen — mit genau den
Rechten des Aufrufers, begrenzt auf die Werkzeuge, die das Skript deklariert.
So wird aus einer Folge von Werkzeugaufrufen ein wiederholbarer Baustein
(Stufe 3, „Use Cases bauen“).

**Stand: Im Bau** (JanuaPort/januaport#928, Paket P2). Gebaut und getestet ist
der Beisteller selbst; die Gegenstelle für Vertragskennung 2 ist ab Gateway
0.77.0 vorhanden. Auslieferung und Katalogeintrag folgen. Noch nicht auf einer Anlage
gelaufen.

**Benannte Kompatibilitätsgrenze:** Dieser Läufer meldet `contract: 2` und
braucht ein Gateway ab **0.77.0**. Ein älteres Gateway sperrt den Läufer ganz
(„andere Vertragsfassung“). **Update-Reihenfolge: erst das Gateway, dann der Läufer.**
Den ETL-Rohstrom (`contract: 3`) bietet er nur an einem Kern ab **0.100.0** an; an einem
älteren oder nicht lesbaren Kern bleibt es bei 2 ohne `etl_stream` (siehe unten), der
Läufer wird also nicht gesperrt.

## Wie es arbeitet

Ein Vermittler, ein Abholer, je Platz eine Sandbox, optional der Apphost und ein kurzer Init-Dienst aus einem Image, neben dem Gateway:

| Dienst | Aufgabe | Netz |
|---|---|---|
| `script-runner` | nimmt Aufrufe vom Gateway an, holt Speicherlisten und -pakete als Bote, hält die Pins, übergibt den Code an die Sandbox, leitet Werkzeugaufrufe des Skripts an JanuaPort weiter | nur das interne Netz `jnpt_plugins` (kein Ausgang, nur das Gateway daneben), kein Host-Port |
| `script-runner-sandbox`, `-2`, `-3`, … | die [Plätze](#gleichzeitige-läufe), ausgeliefert acht, [einstellbar](#zahl-der-plätze): je ein getrennter Container, führt **einen** Lauf aus und wird danach mit leerem Arbeitsspeicher neu gestartet | **kein Netz** |
| `script-runner-fetcher` | prüft Git-Pins gegen den Standard-Zweig und holt Objekte per ssh mit einem Nur-Lese-Deploy-Key; prüft Speicherlisten und Pakete unabhängig davon (#1277 S4b) | eigenes Netz mit Ausgang, kein Weg zum Gateway |
| `script-runner-init` | legt die Bibliotheks- und Socket-Ordner an und beendet sich erfolgreich, bevor die Sandboxen starten | **kein Netz**, nur die Volumes `libs` und `sockets` |
| `script-runner-apphost` | liefert geprüfte Browser-Apps, bindet die Anmeldung an den Browser und reicht MCP sowie TLS-Freigaben an den privaten Gateway-Listener weiter | ausschließlich `jnpt_apps`, Profil `apps`, kein Host-Port |

Für den **Desktop-Läufer** (#1165 D2b) stellt der Beisteller zusätzlich
geprüfte Pakete bereit. JanuaPort schreibt `desktop-pins.json` atomar neben
`pins.json`; beide nutzen dasselbe Skript-Repository und dieselbe Prüfung
gegen den Standard-Zweig. Das Desktop-Manifest heißt `jnpt-desktop.yaml`
(einschließlich `python`, Timeout 1–86400 Sekunden).
Der interne Abruf `GET /desktop/package?commit=…&path=…` verlangt den
runtime-key und einen aktuell freigegebenen Desktop-Pin, maximal 128 MiB.
Status/Manifestwerte stehen in `tools/list` unter `desktop_pins`, immer mit
`name`, `commit`, `path` und `algo` aus `desktop-pins.json`. Der Kern ordnet
Deklarationen nur bei gleichem Namen, Commit und Pfad seinem eigenen Pin zu.
Bei Pinentzug beendet der Kern offene Aufträge des Pins mit `denied` und
bricht einen laufenden Lauf ab; der Beisteller liefert nur aktuelle Pins.
Desktop-Pins laufen auf dem Gerät: Der Beisteller startet dafür keine
Sandbox und entpackt keine Windows-Wheels. Auch Zeitpläne taktet das Gerät
aus seinem signierten Manifest. Details: [Weg A und Dateiformat](contract/README.md#desktop-pins-und-paketabruf-auf-weg-a-1165-d2b).

### Desktop-Skript mit Eingabefeldern (JanuaPort/januaport#2202)

`description` und `input_schema` aus `jnpt-desktop.yaml` meldet der Beisteller an den Kern, höchstens 16 KiB je Pin
(zusammen, so wie sie auf dem Draht stehen). Darüber fehlen beide und das Skript startet ohne Eingaben wie bisher.
Das JanuaPort-Fenster zeigt daraus Eingabefelder. Den Anzeigenamen trägt `title` im Schema, den eines Feldes
`properties.<feld>.title`; ein neues Manifestfeld gibt es nicht, weil jeder Läufer `jnpt-desktop.yaml` streng liest.

```yaml
name: offene_posten           # gleich dem Pin-Namen; an ihm hängen Rechte und Zustimmung
description: Liest die offenen Posten eines Kunden und schreibt eine Übersicht.
entry: main.py
python: python.zip
input_schema:
  type: object
  title: Offene Posten prüfen          # Anzeigename im Fenster
  required: [kunde]
  properties:
    kunde: {type: string, title: Kundennummer, description: "Wie in der Rechnung.", maxLength: 20}
    monat: {type: integer, title: Monat, minimum: 1, maximum: 12, default: 1}
    art:   {type: string, title: Auswahl, enum: [alle, überfällig], default: alle}
    mail:  {type: boolean, title: Auch per Mail}
tools: [kartei_find]
timeout_s: 600
```

Darstellbar sind Text, Zahl, Ganzzahl, Ja/Nein und Auswahl (`enum` aus Texten oder Zahlen) mit `required`, `enum`,
`minimum`, `maximum`, `minLength` und `maxLength`. Jeder andere Schlüssel (auch `pattern` und `format`) in einem
Pflichtfeld sperrt den Start im Fenster; in einem optionalen Feld fällt nur dieses Feld weg.

Die folgenden Sandbox-/Laufgrenzen und Bibliotheksregeln gelten für lokale
Skript-Pins.

- **Nur gepinnter Code läuft.** Ein Pin ist Name, Pfad im Repository und voller
  Commit-Hash. Pinbar sind ausschließlich Commits, die Vorfahr des aktuellen
  Kopfes des Remote-Standard-Zweigs sind, einschließlich des Kopfes selbst.
  Das gilt für jeden Pin, von Menschen und über das Admin-MCP. Der Läufer löst
  den Standard-Zweig bei jeder Prüfung frisch auf; der Name ist nicht
  konfigurierbar und muss nicht `main` sein. Commits ausschließlich auf einem
  Seitenzweig oder in einem nicht gemergten PR werden als
  `invalid/not_on_default_branch` abgewiesen. Vor jedem Lauf rechnet der
  Läufer jeden Hash des Pfads nach; Symlinks und Submodule weist er ab.
- **Die Sandbox hat nichts:** kein Netz, keinen Schlüssel, kein Repository,
  keine Ablage, schreibgeschütztes Dateisystem außer zwei kleinen,
  nicht ausführbaren Arbeitsordnern, eigene Seccomp-Sperrliste, keine
  Capabilities. Das Einzige, was sie zusätzlich sieht: die geprüften
  Python-Bibliotheken, nur lesend (siehe „Python-Bibliotheken“).
- **Fehlertexte bleiben drinnen.** Bei einem Fehler erscheinen die Art der
  Ausnahme und die Zeile im Skript; stdout und stderr werden nicht ausgegeben.
  Explizites `januaport.log` geht zusätzlich ausschließlich in die Lauf-Metadaten.
- **Das Dienstlog enthält nur Zählbares** (Ende, Dauer, Bytes, Zahl der
  Werkzeugaufrufe), nie das Lauf-Protokoll. Das Audit schreibt JanuaPort.

## Grenzen je Lauf (Vertragsfassung 5)

Das Gateway übergibt die Laufgrenzen in `X-Jnpt-Run-Limits`. Wandzeit, Ausgabe und
Werkzeugaufrufe sind je Lauf wählbar, bis zu den technischen Decken unten.
Ohne diese Kopfzeile gelten die Altgrenzen 25 s / 1 MiB / 50 Aufrufe.
Eine vorhandene, falsch geformte Kopfzeile wird vor dem Start als
Protokollfehler abgewiesen. Details und Golden-Dateien: [Vertrag](contract/README.md).

| Grenze | Wert |
|---|---|
| Wandzeit je Lauf | Minimum aus Gateway-Vorgabe, optionalem Manifest-Vorschlag und konfigurierter Decke; höchstens 24 h |
| CPU / RAM / Prozesse | 1 / 512 MiB / 128 je Lauf; wählbar [1 GiB oder 2 GiB mit je 2 CPU](#speicher-je-platz) |
| Arbeitsordner | 64 MiB `/work` (bei 1 GiB je Platz 128 MiB, bei 2 GiB 256 MiB), 16 MiB `/tmp` |
| Eingabe / Ausgabe | ≤ 256 KiB / Gateway-Vorgabe, gekürzt auf höchstens 16 MiB |
| Lauf-Protokoll | ≤ 64 KiB einschließlich `\n[gekürzt]\n`; Platz für die Marke wird reserviert |
| Werkzeugaufrufe je Lauf | Gateway-Vorgabe, gekürzt auf höchstens 10 000 |
| Ergebnis eines Werkzeugaufrufs | ≤ 8 MiB abzüglich Umschlag; ein größeres Ergebnis kommt als Werkzeugfehler („Werkzeugergebnis zu groß“) beim Skript an, der Lauf geht weiter |
| Gleichzeitige Läufe | so viele wie Plätze (ausgeliefert 8, [1 bis 1000](#zahl-der-plätze)), je Lauf ein getrennter Container; dasselbe Skript nur mit Erlaubnis eines Admins zweimal zugleich ([Einzelheiten](#gleichzeitige-läufe)) |
| Läufe in Folge | etwa 6 je Minute und Platz; ist nichts frei, wartet der Läufer bis zu 3 Sekunden und antwortet dann „belegt, in etwa 10 Sekunden erneut versuchen“ |
| Gepinnter Ordner | ≤ 4 MiB, ≤ 1000 Dateien, ≤ 4096 Ordner, ≤ 64 Ebenen tief, Ordnerlisten zusammen ≤ 4 MiB (der Code, ohne `wheels/`) |
| Bibliotheken | nur mit `requirements`: Wheels für Python 3.12 auf manylinux x86_64; ≤ 300 MiB und ≤ 30 000 Dateien je Lock installiert, ≤ 2 GiB für alle Locks; ein Thread für BLAS/OpenMP |
| Speicher-Bündel | je Pin ein eigenes Bündel samt Bibliothekspaket, höchstens 128 MiB; alle Bündel zusammen höchstens 1 GiB |
| Sprache | Python 3.12 mit Standardbibliothek; reines Python unter `vendor/` im Skriptordner; Bibliotheken nur als geprüfte Wheels (siehe unten); **kein pip**, kein Paketindex-Download |
| Git | nur ssh; ein Repository je Anlage |
| Git-Speicher | ≤ 4096 MB. Beim Holen und Neupacken ist kurz mehr belegt, also Platz darüber hinaus einplanen. Passt das Repository nicht hinein, melden neue Pins `repo_too_large`; bestehende Freigaben bleiben |

**Schritt L (0.3.0):** Die eigene 25-s-Kappe entfällt (SEC L6).
`timeout_s` ist optional und schlägt 1..86400 ganze Sekunden vor; fehlt es,
entscheidet die Kopfzeile. Ohne Kopfzeile bleiben höchstens 25 s.
Ohne `timeout_s` meldet der Läufer 25 s und dazu `timeout_default: true`
(JanuaPort/januaport#2378): Zeitpläne und Kettenschritte bekommen dann die
Standarddauer des Gateways (ab Werk 1 h), der direkte Aufruf `script_<name>`
bleibt bei 25 s. Längere Läufe im Chat startet man mit
`start_script_run(wall_s=…)`. Ein älteres Gateway überliest das Feld und bleibt
bei 25 s. Der gemeldete Ersatzwert begrenzt den Lauf mit Kopfzeile nicht
zusätzlich.
`JNPT_SCRIPT_RUNNER_MAX_WALL_S` begrenzt den Läufer zusätzlich (1..86400,
Standard 86400; ungültige Werte verhindern den Start). Der Läufer meldet
diese Decke als `max_wall_s` in den Ergebnis-Metadaten von `tools/list`,
weiterhin mit `contract: 2` (oder 3 an einem Kern ab 0.100.0, siehe ETL-Rohstrom).
**Wirkung erst mit JanuaPort-Schritt F, bis dahin bleibt der Kern-Riegel bei 25 s.**

`JNPT_SCRIPT_RUNNER_STORE_MAX_MB` begrenzt den Git-Speicher des Abholers
(64..1048576, Standard 4096; ungültige Werte verhindern seinen Start). Der
Abholer packt den Speicher selbst neu, wenn die Grenze erreicht ist oder sich
acht Packs gesammelt haben. Bleibt das Repository zu groß, versucht er denselben
Zweigkopf erst nach 5 Minuten wieder.

**Isolation:** Wo gVisor (Runtime `runsc-jnpt`) eingerichtet ist, laufen die
Sandboxen darin; sonst unter runc mit der Härtung oben und geteiltem Kernel.
Welche Isolation aktiv ist, zeigt JanuaPort an. Vor jeder Anmeldung prüft jede
Sandbox selbst, dass genau **unser** Seccomp-Profil greift (ein gesperrter
Syscall muss mit EPERM abgewiesen werden). Greift ein anderes oder gar kein
Profil, bedient der Läufer nicht.

## Gleichzeitige Läufe

Jeder Platz ist ein getrennter Container mit eigener Nutzerkennung, eigenen
Arbeitsordnern und eigenem Socket. Ausgeliefert sind acht Plätze; wie viele es
sind, [stellen Sie ein](#zahl-der-plätze). Die Obergrenze setzt der
Arbeitsspeicher, technisch sind 1000 möglich.

- **Verschiedene Skripte** laufen sofort nebeneinander.
- **Dasselbe Skript** läuft nicht neben sich selbst; der zweite Aufruf bekommt
  `busy`. Ein Admin kann das im Gateway je Skript erlauben.
- **Ein Limit setzen** kann der Admin im Gateway („Skripte gleichzeitig“), ohne
  am Läufer etwas zu ändern.
- **Stand der beiden Einstellungen:** im Bau. Sie kommen mit dem Gateway-Teil
  von JanuaPort/januaport#2321 und #2346. Bis dahin laufen verschiedene Skripte
  nebeneinander, dasselbe nie.
- **Speicher:** Jedes Skript darf bis zu 512 MiB belegen, oder so viel, wie
  [je Platz gewählt](#speicher-je-platz) ist. Ein weiteres startet
  nur, wenn der Rechner für alle laufenden und das neue je 512 MiB (bzw. den gewählten Wert) frei hat,
  dazu 256 MiB Reserve, ab dem neunten zusätzlich je 128 MiB für den
  Vermittler. Das zweite gleichzeitige Skript braucht also 1,25 GiB freien
  Speicher, das achte 4,25 GiB, das sechzehnte 9,25 GiB. Sonst antwortet der
  Läufer `busy`. Läuft nichts, startet das Skript immer. Der Vermittler darf bis acht
  Plätze 1,5 GiB belegen, ab neun je Platz 128 MiB und dazu 512 MiB. Das ist
  eine Decke, keine Reservierung.
- **Große Ausgaben:** Der Vermittler liefert große Ergebnisse nacheinander aus,
  zusammen höchstens 16 MiB auf einmal. Bis sein Ergebnis abgeholt ist,
  belegt ein Lauf weiter seinen Platz in der Zählung: Warten so viele Ergebnisse,
  wie es Plätze gibt, antwortet der Läufer auf weitere Aufrufe nach 3 Sekunden
  `busy`. Enden mehrere Läufe mit Ausgaben nahe der Obergrenze von 16 MiB kurz
  vor ihrer Wandzeit, können die hinteren zu spät beim Gateway sein. Mit der
  Ausgabe-Grenze der Gateway-Vorgabe (1 MiB) ist das deutlich entspannter.
  ([Messwerte](doc/plaetze.md#speicher-des-vermittlers))
- **CPU:** Jeder Lauf bekommt höchstens einen Kern. Unter Volllast bekommt
  das Gateway mehr CPU als jeder einzelne Platz. Alle Plätze zusammen dürfen
  mehr als das Gateway: unter cgroup v1 höchstens das Vierfache, unter cgroup v2
  je nach runc mehr (gerechnet knapp sechsfach bei 21 Plätzen, neunfach bei 100).
  Antwortet das Gateway zu langsam, geben Sie ihm ein höheres `cpu_shares`; bei Speichermangel werden Sandboxen zuerst beendet.
- **Fällt ein Platz aus der Reihe** (er meldet ein falsches Seccomp-Profil oder
  eine andere Isolation als die übrigen), nimmt der ganze Läufer keine neuen
  Läufe an, bis dieser Platz sich richtig meldet.

### Zahl der Plätze

`script-runner compose` schreibt die **vollständige** `docker-compose.yml` für
die gewünschte Zahl. Ohne Angabe (oder mit `--plaetze auto`) rechnet er sie aus
dem Arbeitsspeicher des Rechners: abzüglich 2 GiB für Gateway, Abholer,
Vermittler und Reserve, dann je Platz 666 MiB (ein 8-GiB-Rechner bekommt etwa
8 Plätze, 16 GiB etwa 21, 32 GiB etwa 45). Mit `--plaetze <n>` (1 bis 1000)
entscheiden Sie selbst. Die Rechnung steht als Kommentar oben in der Datei.

#### Speicher je Platz

Mit `--speicher-je-platz 512|1024|2048` (MiB, ohne Angabe 512) wählen Sie, wie
viel jedes Skript belegen darf. Es sind feste Stufen, alle Plätze sind gleich:

| Speicher | CPU | `/work` |
|---|---|---|
| 512 MiB | 1 | 64 MiB |
| 1024 MiB | 2 | 128 MiB |
| 2048 MiB | 2 | 256 MiB |

Alle übrigen Schranken der Sandbox bleiben. `auto` und der Speicherschutz beim
Start rechnen mit dem gewählten Wert. Bei 1024 und 2048 weist der Befehl eine
ausdrückliche Zahl von Plätzen ab, die der Arbeitsspeicher nicht trägt (ein
Platz geht immer). Beide Stufen brauchen mindestens **2 CPU-Kerne**, sonst startet Docker die
Sandbox nicht. Die Datei nennt den Wert beim Vermittler
(`JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ`); er gehört nicht in die `.env`. Läufer-Abbild und
Compose müssen zueinander passen: Erzeugen Sie die Datei mit dem Abbild, das sie startet.

Neu erzeugen, wenn sich der Arbeitsspeicher ändert, wenn Sie eine andere Zahl
oder einen anderen Speicher je Platz wollen oder **nach jedem Update des Läufers**: Ein neues Abbild bringt seine
eigene Compose mit, und die ausgelieferte Datei hat wieder acht Plätze mit 512 MiB.

Die Ausgabe bestimmt, was Docker auf dem Rechner startet. Rufen Sie den Befehl
deshalb nur so auf, mit dem festen Digest aus dem Release (er steht in `.env`),
ohne Netz und ohne Mount, und schreiben Sie erst eine neue Datei:

```sh
cd /opt/jnpt/plugins/script-runner
IMAGE=$(sed -n 's/^JNPT_SCRIPT_RUNNER_IMAGE=//p' .env)
case "$IMAGE" in *@sha256:*) ;; *) echo "Kein fester Digest in .env"; false ;; esac \
  && docker run --rm --network none --read-only --cap-drop ALL \
  --security-opt no-new-privileges "$IMAGE" compose > docker-compose.yml.neu \
  && docker compose -f docker-compose.yml.neu config -q \
  && diff -u docker-compose.yml docker-compose.yml.neu
head -12 docker-compose.yml.neu   # Zahl, Rechnung, nötiges kernel.pid_max
sysctl -n kernel.pid_max          # muss mindestens so groß sein
```

Passt alles, ersetzen und starten. `--remove-orphans` beendet die Sandboxen, die
es in der neuen Datei nicht mehr gibt:

```sh
cp -p docker-compose.yml docker-compose.yml.alt \
  && mv docker-compose.yml.neu docker-compose.yml \
  && docker compose -f docker-compose.yml up -d --remove-orphans
```

Schlägt der erste Schritt fehl, bleibt die laufende Datei unberührt. Zurück geht es mit
`docker-compose.yml.alt` und demselben `up`-Befehl. Auf der
JanuaPort-Box gehört bei `config` und `up` zusätzlich
`-f docker-compose.script-runner.box.yml` dazu.

**Grenze durch Prozesse.** Je Platz sind 128 Prozesse erlaubt. Der Befehl lehnt
eine Zahl ab, für die `kernel.pid_max` oder `kernel.threads-max` nicht reichen
(je Platz 128, dazu 4096). Ab Linux 6.14 sieht er `kernel.pid_max` des Rechners
nicht: `auto` rechnet dann mit 32768 (höchstens 224 Plätze); eine größere Zahl
geben Sie ausdrücklich an und prüfen den Wert wie oben selbst.

**Benannte Grenze.** Die Läufe liegen in getrennten Containern, nicht auf
getrennten Rechnern. Unter runc teilen sie Kernel und CPUs; das Laufzeitverhalten
anderer Läufe ist messbar, und ein Skript kann beobachten, dass ein anderes
gerade eine Bibliothek unter `/libs` öffnet (nur den Zugriff, keine Daten).

## Ein Skript anlegen

Jeder Skriptordner im Repository trägt `jnpt-script.yaml`:

```yaml
name: invoice_check            # gleich dem Pin-Namen
description: Prüft offene Rechnungen gegen die Kartei.
entry: main.py
input_schema:
  type: object
  properties:
    limit: {type: integer}
tools:                          # abschließend: nur diese Werkzeuge
  - kartei_find
timeout_s: 20                   # optionaler Vorschlag: 1 bis 86400 ganze Sekunden
# requirements: requirements.lock   # optional: Python-Bibliotheken als Wheels oder Paketverweis, siehe unten
# title: Rechnungsprüfung      # optional ab 1.1.0, nur Beschreibung für den Kern
# use_case: <Use-Case-ID>       # optional ab 1.1.0, nur Beschreibung für den Kern
```

```python
import json, sys
import januaport                       # vom Läufer bereitgestellt

found = januaport.call("kartei_find", {"q": "offen"})
json.dump({"offen": found.get("structuredContent")}, sys.stdout)
```

Die Eingabe steht als JSON auf stdin und in `januaport.input`, die Ausgabe
geht nach stdout. Ist sie ein JSON-Objekt, bekommt die KI sie zusätzlich
strukturiert.

Mit `januaport.log("geprüft", 12)` hängt das Skript `geprüft 12\n` an sein
Lauf-Protokoll an. Andere Werte werden mit `str()` umgewandelt, Teile mit
Leerzeichen getrennt; auch `januaport.log()` erzeugt eine Zeile. Das Ergebnis
steht ausschließlich in `_meta["januaport.ai/run"].log`, auch bei Skriptfehler,
Wandzeit, Speichergrenze oder Abbruch nach dem Start. Leer oder vor dem Start
fehlt das Feld. Ungültiges UTF-8 wird ersetzt. Der Wächter begrenzt bereits
seinen Speicher auf 64 KiB inklusive einmaliger Kürzungsmarke und verwirft
weiteren Text. Das Dienstlog enthält diese Texte nie. Das Gateway muss das
additive Feld übernehmen, damit Nutzer es sehen (Kern-Paket P3).

## Objekt nach /work lesen (#2067 P4a)

`januaport.objekt_lesen(ablage, schluessel, ziel)` liest beim
[Linux-Läufer](../desktop-runner/RUNBOOK-linux.md#objekte-lesen) mit
Go-Wächter, Vertrag 7 und signiertem `etl_objekt_url`. Fehlende Freigabe
ergibt `abgewiesen`. Ein leeres Objekt übernimmt das SDK nach Prüfung
des Leerhashs als leere Datei. Der Läufer braucht dafür keinen GET.
Der zentrale Vermittler meldet `nicht_verfuegbar`.
Der Rust-Wächter beantwortet das Öffnen sofort mit
`nicht_verfuegbar`. Andere Objektrahmen beenden dort den Lauf mit `limit/frame`.

```python
import januaport

januaport.objekt_lesen("archiv", "berichte/umsatz.csv", "umsatz.csv")
with open("/work/umsatz.csv", "rb") as quelle:
    kopf = quelle.readline()
```

Der Schlüssel enthält keine Personendaten. Ein Doppelpunkt ist erlaubt,
etwa in `archiv/12:30.csv`. W7 begrenzt den Schlüssel auf 256 UTF-8-Bytes
und jedes Segment auf 255. Leere Segmente, ein Punkt als Segment, die Folge
`..`, Rückstrich und Steuerzeichen sind unzulässig. Die [Regeln für Ablage und
Schlüssel](contract/README.md#objekt-lesen-2067-p4a) gelten bereits im SDK.
Das Ziel ist relativ zu `/work`. Unterordner müssen existieren. Absolute
Pfade, leere Segmente, `.`, `..`, Rückstriche und Symlinks sind unzulässig.
Das SDK legt im Zielordner eine temporäre Datei an. Erst nach Längen- und
SHA-256-Prüfung ersetzt es eine vorhandene reguläre Datei atomar.
Bei Erfolg liefert es `None`, bei Fehlern steht der feste Status in
`januaport.ObjektFehler.status`. Aufrufe über den gemeinsamen Kanal
nacheinander ausführen. Es läuft höchstens eine Objektübertragung je Lauf
zur selben Zeit. Bei Abbruch, auch bei vollem Ziel oder `KeyboardInterrupt`,
schließt das SDK die aktive Übertragung mit `objekt_close` und liest bis
zum Ende. Danach kann das Skript erneut lesen. Bei unterbrochenem Rahmen
oder gescheitertem Abschluss ist der gemeinsame Kanal für diesen Lauf
gesperrt. Der Job bleibt ohne Netz und erhält keine Speicheradresse.

## ETL-Rohstrom lesen (`etl_stream`, Vertragsfassung 3, #1215)

Ein Skript kann eine **deklarierte, lesende Abfrage** einer SQL-Integration roh und in
großen Mengen lesen. Dazu deklariert es das Strom-Recht `etl_stream` in `tools` (es ist kein
Werkzeug) und ruft `januaport.etl_stream(integration, query_id, params=None)`:

```yaml
tools:
  - etl_stream
timeout_s: 3600
```

```python
import sys
import januaport

zeilen = 0
for row in januaport.etl_stream("erp_db", "offene_posten", {"stichtag": "2026-11-18"}):
    zeilen += 1                          # row ist ein dict; hier in ein Zwischenziel schreiben
# erst hier, nach dem Endsatz fertig, das Zwischenziel übernehmen
print(zeilen)                            # nur Zähler, nie Zeilen
```

Die Sandbox hat weiter **kein Netz**: Den HTTP-Aufruf macht der Läufer mit dem Lauf-Token. Das SDK
liefert die Zeilen **fortlaufend** als Iterator und sammelt nie; gehalten wird höchstens ein Stück
(256 KiB). Es endet normal nur beim Endsatz `fertig` des Gateways. Jedes andere Ende wirft
`januaport.StreamEnded(grund, zeilen, bytes)` (auch ein Strom ohne Endsatz: `"abgebrochen"`), eine
Abweisung `januaport.StreamRefused(code, retry_after)`. **Der Lauf endet dann im Kern als `error/stream`,
auch wenn das Skript die Ausnahme schluckt und mit 0 endet.**

Regeln für Skripte:

- **Stromzeilen nie drucken oder loggen**, höchstens Zähler. Alles, was ein Skript ausgibt, steht im
  gespeicherten Lauf-Ergebnis (bis 16 MiB) und ist für KI-Zugänge mit Lauf-Rechten lesbar; Rohdaten haben die
  Pseudonymisierung des Gateways nicht durchlaufen.
- **Erst in ein Zwischenziel schreiben und nach `fertig` übernehmen.** Ein halber Strom ist kein Ergebnis.
- **Nicht in einer Schleife wiederholen.** Das SDK wiederholt nicht selbst; die Wandzeit begrenzt jeden Versuch.
- **Ein Strom je Lauf.** Mehrere Datenstände brauchen mehrere Läufe.
- Der Deckel (Bytes, Wandzeit) liegt allein im Gateway; der Läufer meldet im Lauf-Ergebnis nur Status und Zähler
  (`stream: {status, bytes, zeilen}`), nie Inhalte.

**Kompatibilität.** Der Läufer bietet Vertragsfassung 3 nur an, wenn der Kern sie kennt: Er liest die Version über
`/healthz` des Gateways und meldet 3 ab **0.100.0**, sonst (älter oder unlesbar) wie bisher 2, dann ohne
`etl_stream`. Die Update-Reihenfolge ist damit Empfehlung. Draht-Vertrag: [Fassung 6](contract/README.md#etl-rohstrom-und-rückfall-fassung-6-januaportjanuaport1215-p2).

## Python-Bibliotheken (Wheels im Repository)

Ein Skript darf Bibliotheken wie numpy oder pandas benutzen, wenn der
Skriptordner sie als **Wheels** mitbringt. Der Läufer lädt nichts nach: Es gibt
kein pip im Image und beim Pinnen keinen Zugriff auf das Internet. Die Wheels
liegen im Repository des Betreibers; ein Mensch pinnt den Commit, damit sind sie
über die Git-Hashes gesichert.

```
meine-auswertung/
  jnpt-script.yaml        # requirements: requirements.lock
  main.py
  requirements.lock       # pip-Format, jeder Eintrag name==version mit --hash=sha256:
  wheels/
    pandas-3.0.6-cp312-cp312-manylinux_2_24_x86_64.manylinux_2_28_x86_64.whl
    numpy-2.5.4-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl
    …
```

**Lock bauen.** Bequemer geht es mit dem offenen Rezept [Python-Bibliotheken bauen](https://github.com/JanuaPort/januaport-recipes/tree/main/rezepte/python-bibliotheken-bauen): `requirements.in` eingeben, Wheels und Hash-Lock beim Bauen erzeugen und als PR prüfen. Die Prüfregeln des Läufers und das Pinnen durch einen Menschen bleiben unverändert.

**Lock von Hand bauen.** Wheels für genau diese Plattform laden — aus einem Index, den
Sie benennen und prüfen (hier `pypi.org`; ein eigener Spiegel ist ebenso
möglich), samt Abhängigkeiten, und die Hashes ins Lock schreiben:

```sh
pip download --only-binary=:all: --implementation cp --python-version 3.12 \
  --platform manylinux2014_x86_64 --platform manylinux_2_28_x86_64 \
  --index-url https://pypi.org/simple -d meine-auswertung/wheels pandas
cd meine-auswertung
for w in wheels/*.whl; do
  n=$(basename "$w" | cut -d- -f1); v=$(basename "$w" | cut -d- -f2)
  printf '%s==%s \\n    %s\n' "$n" "$v" "$(pip hash "$w" | tail -1)"
done > requirements.lock
# Gegenprobe: dieselben Wheels, jetzt mit Hash-Pflicht
pip download --only-binary=:all: --require-hashes --no-deps -r requirements.lock \
  --implementation cp --python-version 3.12 --platform manylinux2014_x86_64 \
  --platform manylinux_2_28_x86_64 -d /tmp/gegenprobe
```

**Was der Läufer prüft** (jede Abweichung ergibt einen ungültigen Pin ohne
Werkzeug, der Grund steht in der Pin-Liste):

| Grund | Bedeutung |
|---|---|
| `libs_invalid` | Lock oder Wheel formal falsch; Wheel ohne Lock-Eintrag oder Eintrag ohne Wheel; eine sdist; unsicherer Inhalt (Pfadausbruch, Symlink, …) |
| `libs_hash_mismatch` | die SHA-256 eines Wheels steht nicht im Lock |
| `libs_platform` | Tags außer Python 3.12 auf manylinux x86_64 (kein arm64, kein musllinux, glibc höchstens 2.41) |
| `libs_too_large` | über den Grenzen: 300 MiB und 30 000 Dateien je Lock installiert, 2 GiB für alle Locks |

Der Läufer entpackt jedes Wheel selbst (ohne Python), gehärtet und einmal je
Lock, nach `libs/<Hash des Locks>/`. Bis dahin steht der Pin auf `pending`.
Die Sandbox hängt das Verzeichnis nur lesend an (`sys.path.append`, keine
`.pth`-Dateien, keine Entry-Points) und setzt `OPENBLAS_NUM_THREADS=1` und
`OMP_NUM_THREADS=1`. Ein neues Lock ergibt ein neues Verzeichnis; was kein Pin
mehr braucht, wird aufgeräumt, ein Wechsel der Repository-URL leert alles.

**Lieferkette — was das heißt und was nicht.** Der Hash im Lock und der Pin
durch einen Menschen binden den Lauf an **das, was in Ihrem Repository liegt**.
Sie belegen nicht, dass ein Wheel das echte Paket vom Index ist; eine
Herkunftsprüfung gibt es nicht. Die Wahl der Pakete, Schadpakete und
Typosquatting liegen beim Betreiber, ebenso die Lizenzen der Pakete.

**Benannte Grenze.** Eigene, vertrauliche Pakete teilen sich die Sichtbarkeit
mit allen Skripten der Anlage: Jede Sandbox sieht alle Locks unter `/libs`,
auch die eines anderen Pins.

**Wartung (#1096).** Der vermittler sieht das ganze Volume `libs`, bereitet
Wheels unter `/libs/staging` vor und veröffentlicht erst geprüfte Verzeichnisse
atomar unter `/libs/ready`. Jede Sandbox mountet nur den Unterordner `ready`
unter `/libs`, read-only und mit `nocopy: true`. Sie sieht weder `.tmp` noch `.wheel`; ihr Importpfad
bleibt gleich. Quelle und Ziel des Rename liegen im selben Mount, ein
Kopieren zwischen Dateisystemen ist nicht erforderlich.

Die neue Compose verlangt Docker Engine ≥ 26 und Compose ≥ 2.35 mit
Volume-Subpaths. Vor den Sandboxen läuft `script-runner-init` mit dem
Unterbefehl `init-libs` als Nutzer 65532: ohne Netz, mit read-only-Dateisystem,
allen Capabilities entzogen und ausschließlich den Volumes `libs` und `sockets`.
Er legt `ready` (0755), `staging` (0700) und je Platz den Socket-Ordner an und
erhält vorhandene Inhalte. Die Sandboxen warten auf seinen erfolgreichen
Abschluss. Das gilt auch beim
normalen Einstieg `docker compose up -d script-runner`; Image und Compose
müssen gemeinsam aktualisiert werden.

Ein Subpath-Mount legt fehlende Unterordner nicht aus dem Image an.
`nocopy: true` verhindert außerdem, dass Docker den Image-Inhalt von `/libs`
in ein leeres `ready` kopiert. Nach einem frischen Start bleibt die Sicht der
Sandbox dadurch leer, bis geprüfte Bibliotheken veröffentlicht werden.

Bei bestehenden P1-Volumes im Wartungsfenster den Stack anhalten, den neuen
Init-Dienst starten und fertige
64-Hex-Verzeichnisse nach `ready` verschieben; Zwischenreste verwerfen.
Alternativ das ableitbare Cache-Volume neu anlegen. Ein Neustart prüft jedes
fertige Verzeichnis einmal gegen sein Manifest und verwirft Abweichungen.

### Geteilte Bibliothekspakete

Mehrere Skripte können denselben Stand an Bibliotheken nutzen. Dazu liegt ein
Paketordner im selben Repository, und das Manifest verweist darauf:

```
pakete/
  auswertung/
    3/
      requirements.lock   # wie oben
      wheels/*.whl
meine-auswertung/
  jnpt-script.yaml        # requirements: pakete/auswertung/3/requirements.lock
  main.py
```

- **Form:** `pakete/<name>/<nummer>/requirements.lock`; Name
  `[a-z0-9][a-z0-9_-]{0,62}`, Nummer `[1-9][0-9]{0,5}`. Jede andere Form ergibt
  `manifest_invalid`.
- **Inhalt:** Im Paketordner stehen nur `requirements.lock` und `wheels/*.whl`.
  Ein Skriptordner mit Verweis hat kein eigenes Lock und kein `wheels/` und
  überschneidet sich nicht mit dem Paketordner. Sonst `libs_invalid`, ebenso
  bei fehlendem Paketordner.
- **Stand:** Skript und Paket kommen aus demselben gepinnten Commit. Legen Sie
  für neuen Inhalt eine neue Nummer an: Ein Probelauf mit gleichem Verweis und
  anderem Paketinhalt wird abgewiesen.
- **Verwendung:** Paketdateien gelangen nur in die Bibliotheksvorbereitung, nie
  in den Skriptordner. Pins mit demselben Lock teilen sich ein entpacktes
  Verzeichnis. Die Pin-Liste nennt Paketname, Nummer und SHA-256 des Locks.
- **Git-Pins:** Der Läufer liest den Paketordner selbst aus dem geholten Commit.
- **Speicher-Pins:** Das Gateway liefert Skript und Paket als ein Bündel. Dafür
  braucht es ein Gateway, das Bibliothekspakete unterstützt. Erst das Gateway
  aktualisieren, dann den Pin anlegen: Liefert ein älteres Gateway nur den
  Skriptordner, wird der Pin ungültig (`hash_mismatch`). Er bleibt es, bis er
  auf einen neuen Commit gesetzt oder entfernt und neu angelegt wird.
- **Grenzen:** Jeder Speicher-Pin hat sein eigenes Bündel samt Paket, höchstens
  128 MiB; alle Bündel zusammen höchstens 1 GiB. Ein Paket, das zehn Pins
  nutzen, zählt zehnmal.
- **Desktop-Pins:** Ein Verweis in `jnpt-desktop.yaml` funktioniert ebenso. Dafür
  braucht es ein Gateway und einen Desktop-Läufer, die Bibliothekspakete für
  Geräte unterstützen. Ein älterer Desktop-Läufer bekommt für diesen Pin kein
  Paket.

## Betrieb

- **Standard-Zweig (Git-Quelle):** Nur dessen Kopf und Vorfahren sind pinbar. Der Abholer
  prüft auch schon gespeicherte Pins im nächsten Durchlauf erneut (normal
  alle 5 s). Entfernt ein Force-Push einen gepinnten Commit aus der Abstammung,
  wird der Pin ungültig; neue Läufe werden verweigert. Laufende Skripte enden
  regulär. Ist der Standard-Zweig nicht auflösbar oder nicht abholbar, bleiben
  bereits geprüfte Pins für dieselbe Repository-URL freigegeben. Neue Pins
  werden mit `fetch_failed` abgewiesen; der Läufer loggt eine Warnung.
  Auch andere Prüffehler entziehen keine bestehende Zweigfreigabe: Nur ein
  negativer Vorfahren-Befund (Exit 1) widerruft. Ein Wechsel der Repository-URL
  leert weiterhin alle Git-Freigaben. Alte Stores brauchen
  nach dem Update zunächst eine erfolgreiche Zweigprüfung.
- **Speicherquelle (#1277 S4b):** Der Abholer prüft die signierte Liste
  und Pakete unter `speicher/inbox/` alle 5 s unabhängig von Git und schreibt
  Freigaben nach `speicher/state.json`. Der Vermittler holt die Liste alle
  10 s ab Abrufbeginn und fehlende Pakete im selben Durchlauf mit dem
  Plugin-Runtime-Key, ohne Umleitung und mit Größenlimit. Nach Fehlern
  wartet er mindestens 60 s, nach 404 mindestens 5 Minuten.
  `Retry-After` gilt auch bei Erfolg ab der Antwort. Vor jeder
  Codeübergabe prüft die Senke Freigabe, Frist aus `accepted.manifest.issued_at`
  und Pakethash erneut — auch nach dem Warten auf einen Platz. Entzug wirkt
  spätestens nach 12 Minuten, auch bei angehaltenem Abholer. Speicherpins
  erscheinen im bestehenden `tools/list`-Vertrag 2, ohne zusätzliche Felder.
  `runner-pins.pub` liegt neben dem Deploy-Key und wird je Durchlauf neu gelesen.
  Fehlender/gewechselter Schlüssel entfernt Speicherfreigaben sofort. Kommt
  derselbe Schlüssel zurück, geht es ohne Wartezeit weiter; ein anderer
  Schlüssel sperrt neu. Die Startreihenfolge von JanuaPort und Läufer ist
  damit gleich. Bei
  fehlender `inbox/list.json` gilt „keine Speicherpins“: einmal INFO beim ersten
  Fehlen und je Wechsel vorhanden/fehlend, kein wiederholtes WARN. Freigaben
  entfallen weiterhin sofort; Signatur-, Hash- und Lesefehler warnen je Takt. Bei
  Höchststand 0 (auch Erstinstallation, Rücksetzung und Neustart in der Sperre)
  gilt ab eigener Prozessuhr eine Sperre bis streng nach 12 Minuten (einmal
  `storage_quarantine` im Log); danach verlangt die Liste einen höchstens
  10 Minuten alten Signierzeitpunkt.
  Die Prüfung schützt gegen Transport und Fehler im Vermittler, nicht gegen
  seine Kompromittierung. Zugesagt ist nur, dass der Vermittler über den
  Abholer weder an den Deploy-Key noch an den Ausgang kommt. Technischer
  Vertrag und Belege: [CLAUDE.md](CLAUDE.md#speicherpins-1277-s4b).
- **Image:** `ghcr.io/januaport/script-runner`, gebaut von der
  Release-Strecke dieses Repos (Tag `script-runner-vX.Y.Z`, nur `linux/amd64`,
  mit SBOM und [signierter Build-Provenance](#build-provenance-prüfen)).
  Die Anlage bezieht es nur per Digest aus dem
  signierten Katalog; der Aktuator schreibt `JNPT_SCRIPT_RUNNER_IMAGE` in die
  `.env` (Beispiel: `deploy/.env.example`, Deskriptor:
  `deploy/script-runner.conf.example`). Was je Digest geprüft wurde, steht in
  `CHANGELOG.md`.
- **Ablage:** `/opt/jnpt/plugins/script-runner/` mit `docker-compose.yml`,
  `seccomp/jnpt-sandbox-seccomp.json` und einer `.env` mit
  `JNPT_SCRIPT_RUNNER_IMAGE`. Start mit
  `docker compose -f /opt/jnpt/plugins/script-runner/docker-compose.yml up -d`.
  Voraussetzung: Docker Engine ≥ 26 und Compose ≥ 2.35.
- **Update und Rückweg:** Image und `docker-compose.yml` gehören zusammen, ein
  Image-Wechsel allein bringt keine weiteren Plätze (mit alter Compose läuft
  der Läufer mit einem). Zurück auf eine Fassung ohne Plätze geht nur mit
  beiden, und mit `up -d --remove-orphans`, sonst laufen die Sandboxen `-2`,
  `-3`, … weiter. Eine andere Zahl als acht [erzeugen Sie](#zahl-der-plätze)
  nach jedem Update neu.
- **Umgebung:** `JNPT_SCRIPT_RUNNER_IMAGE` (Pflicht), `JNPT_SCRIPT_RUNNER_RUNTIME`
  (Standard `runc`, mit gVisor `runsc-jnpt`), `JNPT_GATEWAY_URL` (Standard
  `http://jnpt:8484`). Die Zahl der Plätze (`JNPT_SCRIPT_RUNNER_PLAETZE`) steht
  fest in der Compose ([Zahl der Plätze](#zahl-der-plätze)) und gehört nicht in die `.env`.
- **Wächter der Sandboxen (`JNPT_SANDBOX_WAECHTER`):** Das Image enthält zwei Wächter mit
  demselben Socket-Vertrag, den Go-Wächter und einen Rust-Wächter (`jnpt-waechter`). Ohne
  Einstellung läuft der Go-Wächter (`go`); ändern Sie nichts, ändert sich nichts.
  `JNPT_SANDBOX_WAECHTER=rs` in der `.env` wählt den Rust-Wächter. **`rs` ist eine Vorschau
  bis zur SEC-Abnahme und für den Betrieb nicht empfohlen.** Andere Werte starten keine
  Sandbox (Läufer meldet `isolation: invalid`). Rückweg: Zeile entfernen und
  `docker compose up -d` — der nächste Lauf nutzt wieder den Go-Wächter.
  Der zusätzliche [Kanal stdio](contract/waechter.md#kanal-stdio-2065) steht nur
  dem Go-Wächter beim Einzelstart außerhalb des Compose-Pools zur Verfügung.
- **Schlüssel und Pins:** JanuaPort legt sie selbst ab — `runtime-key`, `pins.json` und gegebenenfalls `desktop-pins.json` in
  `/run/jnpt/plugins/script-runner/`, den Deploy-Key in
  `/run/jnpt/plugins/script-runner-git/`. Die Ordner entstehen über
  systemd-tmpfiles; Beispiel: `deploy/jnpt-plugins-script-runner.conf.example`.
  Ein Schlüsselwechsel braucht keinen Neustart. Für den Probelauf (#1839) legt JanuaPort zusätzlich
  `probe-grant.pub` (öffentlicher Schlüssel) in `/run/jnpt/plugins/script-runner/` ab; der Vermittler sieht den
  Ordner ohnehin nur lesend, es braucht keinen weiteren Mount (JanuaPort/januaport#2110). Fehlt die Datei, laufen die
  Skripte, nur der Probelauf wird abgewiesen (Log `probe_key_missing`); kommt sie später, gilt sie ohne Neustart.
  Bei einem Update zuerst JanuaPort (mit #2110), dann den Läufer **samt neuer `docker-compose.yml`** aktualisieren.
- **gVisor:** in `/etc/docker/daemon.json` ein **eigener** Runtime-Eintrag
  `runsc-jnpt` mit `"runtimeArgs": ["--oci-seccomp", "--host-uds=open"]`
  (Vorlage: `deploy/daemon.json.example`) und `JNPT_SCRIPT_RUNNER_RUNTIME=runsc-jnpt`
  in der `.env`. Ein eigener Name, weil `runtimeArgs` für jeden Container
  gelten, der den Namen nutzt — ein vorhandenes `runsc` des Betreibers bleibt
  so unberührt. Ohne `--oci-seccomp` greift das Profil nicht (der Läufer
  bedient dann nicht); ohne `--host-uds=open` erreicht die Sandbox den Läufer
  nicht. `open` (nicht `all`) erlaubt nur das Öffnen von Unix-Sockets, die in
  die Sandbox eingehängt sind, kein Anlegen; eingehängt sind nur der
  Socket-Ordner des eigenen Platzes und `/libs` (die Bibliotheken), beide read-only —
  die Grenze ist die Mount-Liste.
- **Netz:** Der Vermittler hängt nur am Netz `jnpt_plugins`, das die Kern-Compose
  von JanuaPort mit `internal: true` anlegt; dort hängt sonst nur das Gateway.
  Er erreicht `jnpt:8484`, das Gateway ihn unter `script-runner:8090`, ins
  Internet und ins LAN kommt er nicht. Fehlt das Netz auf der Anlage, startet
  die Compose nicht; der Aktuator (ab Fassung 3) bucht dann `unprovisioned`.
- **Gesundheit:** ein Docker-Healthcheck im Container fragt
  `http://127.0.0.1:8091/healthz`: `ok`, sobald der Schlüssel da ist, sich
  mindestens eine Sandbox mit unserem Profil gemeldet hat und kein gemeldeter
  Platz schlecht oder abweichend ist, sonst `not ready` (503); jeder
  andere Pfad 404. Der Aktuator liest den Status (`HEALTH_DOCKER=1` im
  Deskriptor): `docker inspect -f '{{.State.Health.Status}}'
  jnpt-plugin-script-runner-script-runner-1` → `healthy`. Aus dem Netz
  `jnpt_plugins` ist der Port ebenfalls erreichbar und verrät dort nur
  bereit/nicht bereit.
- **Deploy-Key:** nur Leserecht auf das eine Skript-Repository. Der Läufer hat
  keinen Weg, zu schreiben.
- **Zeitpläne** (JanuaPort/januaport#1039, im Bau): Angelegt und verwaltet
  werden sie in JanuaPort (Einstellungen › Plugins › Skript-Läufer, REST oder
  Admin-MCP), nicht hier. JanuaPort legt sie als `schedules.json` neben
  `pins.json` ab — ohne Token, ohne Eingabe, ohne Secret. Für lokale Skript-Pins meldet der Läufer
  einen fälligen Termin an JanuaPort; JanuaPort prüft Fälligkeit, Identity und
  Rechte und startet den Lauf auf dem normalen Weg. Ist gerade kein Platz frei
  oder läuft dasselbe Skript noch, wird der Termin übersprungen und gezählt. **Der Läufer holt nichts
  nach:** Ein Termin, der wegen eines Neustarts, einer Pause oder einer Störung
  verpasst wurde, läuft hier nicht später; er wird gezählt. Auf Wunsch holt
  JanuaPort den jüngsten verpassten Termin selbst nach (JanuaPort/januaport#2377). Jeder Zeitplan hat eine eigene
  Zeitzone (IANA, z. B. `Europe/Berlin`); ein Termin in der Sommerzeit-Lücke
  (letzter Sonntag im März, 02:00–03:00) entfällt und wird gezählt, einer in
  der doppelten Stunde im Oktober läuft zweimal. Der kleinste Abstand ist eine Minute (JanuaPort/januaport#2377).
  Der Läufer meldet das als `min_interval_minutes`; Pläne unter fünf Minuten legt JanuaPort erst mit
  dieser Meldung an. **Vor einem Rückschritt** auf eine Fassung ohne sie die Abstände in JanuaPort
  auf mindestens fünf Minuten setzen: Ein alter Läufer verwirft die ganze `schedules.json`, dann läuft
  kein Zeitplan.
  Ein Neustart des Läufers setzt seine Zähler zurück; den letzten Lauf kennt
  JanuaPort.
- **Zahl der Zeitpläne** (JanuaPort/januaport#2371): Ab der Version nach 1.7.0 nimmt
  der Läufer 1000 (bis 1.7.0: 20) und liest höchstens 1 MiB `schedules.json`
  (bis 1.7.0: 64 KiB). Das ist eine technische Decke; was darüber liegt, überliest
  er und zählt es im Log (`schedules_over_limit`). Er meldet die Zahl als
  `max_schedules`. Mehr als 20 legt erst ein Gateway mit #2371 an (im Bau,
  Version folgt). Fällige Termine meldet der Läufer alle zugleich; wie viele Läufe
  nebeneinander laufen, begrenzen Plätze und Gateway.
- **Vor einem Rückschritt auf 1.7.0 oder älter die Zeitpläne in JanuaPort auf
  höchstens 20 verringern.** Ein alter Läufer nimmt nur die ersten 20, und eine
  Datei über 64 KiB verwirft er ganz: Dann läuft **kein** Zeitplan (Log
  `schedules_invalid`). Das trifft je nach Länge der Namen ab etwa 200 bis 350
  Zeitplänen zu.

## Verantwortung

*Platzhalter — folgt vor P4:* Abschnitt zur Rollenverteilung zwischen
Hersteller und Betreiber (was der Betreiber mit einem Skript-Repository
verantwortet, Branch-Schutz, Prüfung vor dem Pinnen).

## Prüfen

```sh
# aus dem Repo-Root
docker run --rm -v "$PWD":/repo -w /repo/script-runner golang:1.27.5 go test ./...
sh script-runner/probe/run.sh    # Docker-Sonden gegen den echten Stack (lädt numpy/pandas als Wheels per pip)
sh script-runner/probe/measure-libs.sh  # Messung: Bibliotheken im Sandbox-Image
```

Einzelheiten für Entwickler: `CLAUDE.md`. Änderungen: `CHANGELOG.md`.

### Build-Provenance prüfen

Für Releases ab JanuaPort/januaport#2068 attestiert der Build den gepushten
OCI-Index. Er enthält das Manifest für `linux/amd64` und die BuildKit-Nachweise
(SBOM und Provenance). Verwenden Sie für `<digest>` den vollständigen
Index-Digest (`sha256:…`) aus dem signierten Katalog und für `<x>` die
zugehörige Version ohne `v`. Ersetzen Sie beide Platzhalter vor dem Aufruf.

**Herkunft ist keine Freigabe.** Eine erfolgreiche `gh attestation verify`
belegt nur, wer den Digest aus welchem Ref gebaut hat. Die Attestierung
entsteht im Build, also vor den Docker-Sonden, und gilt auch für einen Digest,
dessen Sonden später scheitern. Freigegeben ist nur ein Digest aus dem
signierten Katalog oder mit Release-Tag `X.Y.Z`; beide entstehen erst nach
grünen Sonden.

```sh
gh attestation verify oci://ghcr.io/januaport/script-runner@<digest> --owner JanuaPort --signer-workflow JanuaPort/januaport-plugins/.github/workflows/script-runner-release.yml --source-ref refs/tags/script-runner-v<x>
```

**Negativprobe** nach erfolgreicher Prüfung mit demselben Digest und
absichtlich falschem Quell-Ref. Der folgende Aufruf muss wegen des
abweichenden Refs fehlschlagen (Exitcode ungleich null). Ein Fehler beim
Registry-Zugriff zählt nicht als Nachweis.

```sh
gh attestation verify oci://ghcr.io/januaport/script-runner@<digest> --owner JanuaPort --signer-workflow JanuaPort/januaport-plugins/.github/workflows/script-runner-release.yml --source-ref refs/heads/main
```

### Offline-Archiv für den Linux-Läufer

Nach erfolgreichem `publish` sichert der Job `basis` das per Index-Digest
gezogene Image mit genau dem Release-Tag über `docker save` und gzip.
Das GitHub-Release `script-runner-vX.Y.Z` enthält zwei attestierte Dateien,
`script-runner-basis.tar.gz` und `basis.json`. Die JSON-Datei enthält
`index` und `config` mit `sha256:`, den Hash `tar_sha256` der komprimierten
Bytes als Hexwert, `script_runner_version` ohne v und `erstellt` in UTC.
Die Dateigrößen stehen in der Job-Zusammenfassung.

Vor dem Linux-Release zuerst dieses Release abschließen. Maßgeblich ist
die oberste nummerierte Version in diesem [Changelog](CHANGELOG.md) am
Linux-Tag. Die Linux-Strecke prüft beide Dateien und den OCI-Index gegen
Workflow und exakten Quell-Tag. Sie liefert dieselbe `basis.json` mit.
[Prüfbefehle und Installation](../desktop-runner/RUNBOOK-linux.md#basis-image-offline-installieren-2068).

## Browser-Apps mit `apphost`

Das optionale Compose-Profil `apps` startet `script-runner-apphost` aus demselben
Image. Wer das Profil nutzt, gibt es bei jedem Start und jedem Update mit an
(`docker compose -f … --profile apps up -d`); ohne `--profile apps` bleibt der Apphost auf dem
alten Image, während die übrigen Dienste schon das neue haben. Über den Plugin-Aktuator
(Aktuator-Fassung ab 6, JanuaPort/januaport#1663) erneuert ein Update den Apphost automatisch mit, **wenn er
vorher lief**: Der Host-Deskriptor nennt dafür `PROFILES=apps` und `OPTIONAL_SERVICES=script-runner-apphost`
(auskommentiert in `deploy/script-runner.conf.example`). Ein Apphost, der aus war, bleibt aus; das Update
startet ihn nie. Die Handregel `--profile apps up -d` gilt weiter für Anlagen ohne diese zwei Zeilen und für
den ersten Start. Der Dienst liefert ausschließlich statische Browser-Dateien aus dem
Live-Paket `apps/<app>/` des Gateways. Python und Git werden dabei nicht gestartet.
Server-Code, PNG und ICO gehören nicht zum Browser-App-Format v1; SVG ist möglich.
Der HTML-Tokenizer stammt aus `golang.org/x/net/html` (BSD-3-Clause).

Für den Betrieb sind drei Werte erforderlich:

| Variable | Inhalt |
|---|---|
| `JNPT_APPS_DOMAIN` | Basissuffix ohne `apps.`, beispielsweise `example.test` |
| `JNPT_APPS_GATEWAY_URL` | URL des **privaten** App-Listeners im Netz `jnpt_apps`, ohne Pfad; niemals der öffentliche Gateway-Listener |
| `JNPT_GATEWAY_PUBLIC_URL` | öffentliche HTTPS-Origin für `/app-login/start`, ohne Pfad |

Die Vault-Stelle `plugin-apphost` wird vom Kern als
`/run/jnpt/plugins/apphost/runtime-key` materialisiert. Der einzige Mount ist
`/run/jnpt/plugins/apphost:/run/secrets/jnpt:ro`; das Verzeichnis und der Schlüssel
müssen für UID 65532 lesbar sein. Kein Schlüssel in Compose, Umgebungsvariablen
oder Aufrufargumenten. Jeder HTTP-Aufruf liest die Schlüsseldatei erneut.
Ein fehlender oder ungültiger Schlüssel verhindert den Start bzw. die Auslieferung.

Der Kern legt das interne Netz `jnpt_apps` an; Apphost hängt ausschließlich daran.
Vermittler, Abholer, Sandbox und Init hängen nie daran. `read_only`, `cap_drop: ALL`,
`no-new-privileges` und UID 65532 sind Pflicht; weder Host-Port noch Store,
Deploy-Key, Socket oder zusätzlicher Mount sind vorgesehen. Die Box-Kopie
`box/docker-compose.script-runner.yml` ist bytegleich (der feste Bridge-Name des
Abholers steht deshalb nicht dort, sondern im Box-Override
`box/docker-compose.script-runner.box.yml`) und wird zusammen mit dem
Läufer-Paket einschließlich `seccomp/` in dessen Installationsordner verwendet.
Die Box-Gateway-Compose und deren Listener-/Subnetzprüfung werden im Kern gepflegt.

Die beiden Caddy-Dateien werden gemeinsam aktiviert: `apps.caddy` liegt unter
`apps.d/`, `apps-global.caddy` unter `apps-global.d/`. Die Haupt-Caddyfile importiert
`apps-global.d/*.caddy` innerhalb des globalen Optionsblocks und `apps.d/*.caddy`
auf Site-Ebene. Ohne Apps bleiben beide Verzeichnisse leer. Die Box-Kopien liegen
unter `box/`; nur der Site-Block unterscheidet sich durch `tls internal`.
Der benannte Access-Logger `app_login_log` entfernt `code`, `verifier`, `token`
und `c` aus der URI und verwirft Request-/Response-Header im Log, einschließlich
des Session-Set-Cookie am Callback. Ein expliziter Fehlerhandler verhindert,
dass bei ausgefallenem Upstream die Callback-URI im Standard-Fehlerlog landet.

Öffentlich ausgestellte On-Demand-Zertifikate veröffentlichen App-Namen in
öffentlichen Certificate-Transparency-Logs (CT-Logs). App-Namen dürfen deshalb
keine Kunden-, Personen- oder Projektnamen enthalten; neutrale technische Namen
verwenden. Die Box mit `tls internal` veröffentlicht keine Namen in CT-Logs.

Caddy erreicht ausschließlich den Browser-Port `:8080`. Das interne Relay
`:8081/tls-ask` ergänzt den Bearer für `/internal/apps/tls-ask` und bestätigt nur
HTTP 200 des privaten Gateways. Ungültige Domain-Syntax ergibt 403 ohne Gateway-Aufruf;
weitergereicht wird ausschließlich der geprüfte Parameter `domain`. Browser-Pfade unter `/internal/` und `/tls-ask`
liefern 404. DNS benötigt gewöhnlich `*.apps.<domain>`; einzelne A-Records je App
sind ebenfalls möglich. Auf der Box: Wildcard im LAN-DNS und `tls internal`.

Der Paketabruf nutzt `GET /internal/apps/package?app=<name>` mit dem Apphost-Bearer.
ETag und `If-None-Match` tragen den Commit in Anführungszeichen. Jede Fassung wird
über `gitobjects.Objects` einschließlich `Verify` vollständig an Commit und Pfad
gebunden; es gibt kein Dateisystem-Checkout. Pro App bleibt eine Fassung im RAM,
frühestens fünf Sekunden nach Abschluss des Abrufs wird nachgefragt. Je App läuft
höchstens ein Abruf gleichzeitig; wartende Anfragen teilen sein Ergebnis und können
einzeln abbrechen, auch der erste Anfrager. Der gemeinsame Flight verwendet
`context.WithoutCancel` und eine eigene feste Frist von 30 Sekunden; ein
Anfrageabbruch erzeugt kein Fehlerergebnis im Cache.
Andere Apps und Sitzungsprüfungen warten nicht auf diesen Abruf.
304 erhält die Fassung, 404 verwirft sie,
Transport-/Prüffehler sperren die Auslieferung. Ein Neustart leert alle Caches.

Das komplette Paket muss die Ladeprüfung bestehen: höchstens 4 MiB Inhalt und
1000 Dateien, nur Modus `100644`, verpflichtende `index.html`, feste MIME-Liste
(HTML, CSS, JavaScript/MJS, SVG, JSON/Map/Webmanifest und Text). Inline-Scripts,
Event-Attribute, `javascript:` und die eigene kleine Secret-Musterliste (benannte Regeln mit Wortgrenze und Mindestlänge, ein Netz gegen Versehen, keine Garantie) sperren
alle Dateien der Fassung. `jnpt.app.json` wird mitgeprüft, aber niemals ausgeliefert.

Nur `<dns-label>.apps.<domain>` wird bedient. Dateien verlangen eine vom Apphost
registrierte, noch gültige Sitzung; bloßes Erfinden eines Session-Cookies genügt
nicht. Navigation ohne Sitzung startet die Anmeldung, Assets antworten mit 401.
Die Anmeldung ist zustandslos: Der Verifier steht ausschließlich im sicheren
HttpOnly-Login-Cookie mit fünf Minuten Laufzeit (`SameSite=Lax`), ohne Login-Tabelle
im Apphost. Ein Callback ohne Cookie oder mit ungültiger Verifier-Form löst keinen
Exchange aus; die App stammt ausschließlich aus dem Host. Der Kern prüft die
Bindung des Codes an App und S256(Verifier), seine 60 Sekunden Laufzeit und die
einmalige Verwendung. Das Login-Cookie wird bei jedem Callback gelöscht. Das Sitzungscookie ist
HttpOnly, Secure, `SameSite=Strict`, und lebt höchstens `max_age` bzw. bis
`expires_at`. Die Antwort führt mit einer skriptfreien Meta-Refresh-Seite zurück.
App-Tokens haben die Form `jnptapp_<26>.<26>`: genau ein Punkt und je Hälfte
genau 26 Zeichen aus `[A-Za-z0-9_-]`; der Kern erzeugt beide Hälften als Base32
mit `crypto/rand.Text()`. Callback und Sitzungsprüfung verwenden dieselbe eigene
Formprüfung. Das Token bleibt im `__Host-jnpt_app`-Cookie und als Bearer an
`/mcp` sowie beim Widerruf bytegleich. Für den `jnptapphost_`-Schlüssel und den
Login-Verifier gilt weiterhin `[A-Za-z0-9_-]{43,256}` ohne Punkt.
Ein Apphost-Neustart verwirft bestehende Sitzungen; ein bereits begonnener Login
kann mit seinem Cookie abgeschlossen werden. Die Sitzungstabelle hält höchstens
4096 Einträge. Nach dem Entfernen abgelaufener Einträge verdrängt eine neue Sitzung
bei voller Tabelle die Sitzung mit dem frühesten Ablauf; sie sperrt keine Anmeldung.
Beide Cookies tragen kein
`Domain`-Attribut und gelten damit nur auf ihrem jeweiligen Host. Der Verifier
besteht aus 32 Byte `crypto/rand`, base64url-kodiert. `SameSite=Strict` ist eine
zweite Schicht: Apps und Gateway sind regelmäßig same-site, deshalb trennt es
weder Apps untereinander noch Apps vom Admin. Die Grenze bilden eigener Origin,
`X-Jnpt-App: 1`, CSP und das vollständige Fehlen von `Access-Control-*`-Antwortheadern,
auch bei Gateway-Antworten. Apps-Hosts gehören nie in eine Admin-Trusted-Origin-Liste.

`POST /mcp` und `POST /_jnpt/logout` verlangen den eigenen HTTPS-Origin und
`X-Jnpt-App: 1`. Der Proxy akzeptiert höchstens 8 MiB, setzt den App-Bearer selbst
und übernimmt nur MIME-/MCP-Protokollheader. Browser-Cookies, Authorization,
Forwarded- und X-Jnpt-Header gehen nicht weiter; Gateway-Cookies kommen nicht
zurück. 401 löscht die lokale Sitzung und das Cookie. Logout widerruft über
`exchange {revoke}`, auch wenn der Browser die Verbindung dabei trennt; dieser Aufruf
endet nach höchstens 10 Sekunden. Es gibt keine Gateway-Redirects und keinen Umgebungsproxy.
Ein `/mcp`-Aufruf hat keine 30-Sekunden-Grenze mehr (Werkzeuge laufen bis zur Wandzeit,
höchstens 24 h): Der Proxy hat einen eigenen Client ohne Gesamtfrist, die Obergrenze
ist die Wandzeit-Decke des Vertrags plus eine Minute, und ein Abbruch des Browsers
bricht den Upstream-Aufruf ab. Paketabruf und Anmeldung behalten ihre 30 Sekunden.
Logs enthalten keine Cookies, Tokens, Codes, Verifier oder Query-Werte.

Alle Antworten tragen `no-store`, `nosniff`, `no-referrer` und die feste CSP:

```text
default-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'
```

Beide Listener und der ausgehende Dialer setzen `SetMultipathTCP(false)`; der
Dienst setzt zusätzlich `GODEBUG=multipathtcp=0`. Der Start erfolgt in exec-Form
direkt auf das Go-Binary. Python und Shell bleiben als Restrisiko des gemeinsamen
Images vorhanden, bekommen aber keine zusätzlichen Netze oder Mounts.
Die CI prüft das aus dem gebauten Image entnommene Binary mit
`govulncheck -mode binary`; Basis-Digests und `apt-get upgrade` bleiben Pflicht.

Die vollständige Caddy-/Netzprobe läuft unter Windows über
`pwsh -File script-runner/probe/apphost.ps1` (zuvor Image `k4-apphost:1048` bauen).
Sie startet ausschließlich eigene benannte Docker-Container und räumt sie ab.
