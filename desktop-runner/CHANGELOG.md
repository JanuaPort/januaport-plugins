# Changelog

## Unveröffentlicht

- **Widerruf räumt vollständig auf** (JanuaPort/januaport#2130): Wurde ein Gerät widerrufen, während der Läufer lief, blieb
  der Zustandsordner teilweise liegen, weil der Prozess vor dem Ende des Löschens endete. Der Läufer wartet jetzt darauf
  und wiederholt das Löschen bis zu 3 Sekunden lang, wenn eine Datei kurz gesperrt ist. Am Gerät belegt (27.12.2026).
- **Setup unter Windows** (JanuaPort/januaport#2136): Programm `JanuaPort-Setup` zum Installieren, Aktualisieren und
  Entfernen je Windows-Konto ohne Adminrechte, auch still. Es ist noch nicht veröffentlicht und noch nicht am Gerät
  belegt. Autostart-Aufgaben, Startmenü-Verknüpfung und gestartete Programme arbeiten jetzt im Systemordner statt im
  Programmordner; der Startmenü-Eintrag heißt „JanuaPort“. Releases enthalten künftig zusätzlich die signierte
  `JanuaPort-Setup.exe` mit genau den beiden veröffentlichten EXE; `SHA256SUMS`, Provenance, „Auf Latest heben“ und
  Installationstest führen sie mit.
- **Skripte mit Eingabefeldern** (JanuaPort/januaport#2202, Windows, nur mit Firmenkonto): Hat ein Skript Eingabefelder,
  öffnet „Starten“ eine Ansicht mit Titel, Beschreibung und Feldern; Fehler stehen am Feld, Eingaben werden nicht
  gespeichert. Der Titel aus dem Skript steht in Liste, Laufzeile, Rückfrage und Einwilligung, der technische Name klein
  daneben. Freiwillige Felder sind gekennzeichnet; ohne Felder startet der Klick sofort und die Beschreibung steht in der
  Zeile. Ein Skript mit einer nicht darstellbaren Pflichteingabe hat keinen Startknopf. Ein geänderter Zeitplan steht
  zusätzlich im Tooltip und Menü des Infobereichs. „Einschalten“ wirkt nach einem Wechsel des Stands erst nach 700 ms.
  Ein abgewiesener Termin („belegt“, „zu viele Versuche“) wird frühestens nach 15 Sekunden erneut angenommen; „zu viele
  Versuche“ verwirft ihn nicht mehr. Braucht einen Kern mit JanuaPort/januaport#2202; ein älterer Kern startet wie
  bisher ohne Eingabe. Noch nicht am Gerät belegt.
- **Zeitpläne und Fernstart im Fenster** (JanuaPort/januaport#2136, Windows, nur mit Firmenkonto): Häkchen „Automatisch
  ausführen“ je Zeitplan mit Anzeige von Termin, Eingabe, Zugriff und Quelle, Regler „Fernstart“ (aus, mit Rückfrage,
  ohne Rückfrage) und eine native Rückfrage, die die Tastatur nicht nimmt und deren Knöpfe erst kurz nach dem Erscheinen
  wirken. Dieselbe Frage steht zusätzlich oben im Hauptfenster, dort auch mit der Tastatur zu beantworten. Braucht einen Kern mit
  JanuaPort/januaport#2191; ein älterer Kern bleibt ohne diese Bedienelemente. Gekoppelte Geräte und der Linux-Server
  bleiben unverändert. Noch nicht am Gerät belegt.
- **Anmeldung mit dem Firmenkonto und Hauptfenster** (JanuaPort/januaport#2136, Windows): Ohne Kopplung wartet der Läufer
  auf eine Anmeldung im neuen Hauptfenster (Browser, Vergleichszahl, Apps und Skripte, Abmelden, Person wechseln). Braucht
  einen Kern mit der Anmeldung am PC (JanuaPort/januaport#2134); gekoppelte Geräte und der Linux-Server bleiben unverändert.
  Der Startmenü-Eintrag ruft das Bedienfeld jetzt mit `zeigen` auf (nach dem Update `install` erneut aufrufen). Neu:
  `desktop-runner beenden` für Updates. Noch nicht am Gerät belegt.
  Auch auf gekoppelten Geräten ändern sich zwei Dinge: App-Fenster werden höchstens so groß wie der Arbeitsbereich des
  Bildschirms, und die Seite nach der App-Anmeldung sowie der Dialog „App ist nicht verfügbar“ sind neu formuliert.

## 1.2.0 — 2026-12-27 (JanuaPort/januaport#2224, #2179)

**Kompatibilität:** Läuft an jedem Kern mit Vertrag 5 ab 0.113.1. Geteilte Bibliothekspakete brauchen einen Kern ab 1.22.0, für
Pins aus Git zusätzlich den Skript-Läufer ab 1.6.0. Beide vor den Geräten aktualisieren.
**Belegt am 27.12.2026:** Geteilte Bibliothekspakete auf einem echten Windows-Gerät, samt Hochsetzen eines einzelnen Skripts.
**Noch offen:** Der Betrieb in einer RDP-Sitzung ist nicht gemessen (JanuaPort/januaport#1780).

- **Release-Punkte (BOX, 27.12.):** WebRTC-Probe samt Kontrolle vom 26.12. (WebView2 159.0.4402.78) gilt weiter, der Code von App-Fenster,
  Bedienfeld, Pipe und Prozessstart ist seit 1.1.0 unverändert; ebenso `wailsapp/go-webview2` v1.0.19 und die Python-Allowlist (3.12.10, 3.13.9).
  govulncheck für Windows: 0 Treffer.

- **Geteilte Bibliothekspakete** (JanuaPort/januaport#2224): `jnpt-desktop.yaml` darf mit
  `requirements: pakete/<name>/<nummer>/requirements.lock` auf Lock und `wheels/` eines Paketordners
  desselben Commits verweisen. Dafür braucht es ein Gateway mit Paketunterstützung für Geräte.
  Umgebungen, Siegel und der Lauf ohne Netz bleiben wie bisher.

- **JanuaPort/januaport#2179** — Pakete von der Anlage: Die Ordnerlisten
  dürfen zusammen höchstens 4 MiB groß sein. Ein aktueller Kern liefert solche Pakete gar nicht erst aus.

## 1.1.0 — 2026-12-27 (JanuaPort/januaport#1919, #2119, #1780, #2157, #2163)

**Kompatibilität:** Läuft an jedem Kern mit Vertrag 5 ab 0.113.1. Das Signal `element_fehlt`, der Fensteraufbau und das Anhalten
von Zeitplänen und Ketten wirken erst an einem Kern ab 1.18.0; an älteren Kernen bleibt das Verhalten wie bei 1.0.1.
**Rückweg:** Ein älterer Läufer startet mit dem gespeicherten Abgleich dieser Fassung nicht (aus dem Code gelesen, nicht ausprobiert).

- **Release-Punkte (BOX, 22.12.):** `wailsapp/go-webview2` v1.0.19 = 11c6e567 (Herkunft per `upstream-diff.sh` bestätigt), Upstream weiter
  v1.0.23 vom 13.11.2025, nichts relevant; govulncheck für Windows 0 Treffer. Python-Allowlist unverändert (3.12.10, 3.13.9): Für 3.12 gibt es bei
  python.org kein neueres Embeddable-ZIP, für 3.13 gibt es 3.13.10 bis 3.13.17; das Anheben ist ein eigener Schritt.
- **Geräteproben (BOX, 26.12., Kopf f01cb6d, Windows 11 26H2, WebView2 159.0.4402.78):** WebRTC-Probe 4/4 und Kontrolle 4/4; native G-L3/L4 PASS,
  `TestWindowsPipeFremdesKonto` im erhöhten Lauf; 17 von 17 nativen Mutanten rot (Liste von 1.0.0). Ein Skript aus dem Autostart bedient ein
  fremdes Programm mit dem gefilterten Token bis zum Ende. Nicht gelaufen: `TestWindowsAufgabeOhneAdmin` (eigener Opt-in-Test).
  Betrieb in einer RDP-Sitzung ist noch nicht gemessen.

- **Vertragstext zum Kopplungscode** (JanuaPort/januaport#1777): `contract/README.md` sagte, verbrauchte und verbrannte Codes
  blieben bis zum Ablauf vermerkt. Die Anlage löscht sie. Nur Text, das Verhalten ist unverändert.
- **Skripte unter Windows** (JanuaPort/januaport#1780, Teil 1): Skripte starten mit gefiltertem Token (LOCAL nur
  verweigern, ohne Privilegien); fertige Umgebungen sind nicht mehr beschreibbar (Lesen, Ausführen, Löschen).
  **Bitte prüfen:** Ein Skript oder eine Bibliothek, die Dateien neben sich ablegt, bekommt jetzt einen Zugriffsfehler und
  muss nach `TEMP` ausweichen.
- **Heben auf Latest** (JanuaPort/januaport#2163): Vor dem Heben werden die Dateien des Release geladen und gegen
  `SHA256SUMS` und den Herkunftsnachweis geprüft, danach mit den Dateien von latest verglichen. Betrifft nur den
  Release-Ablauf.
- **Linkdialog** (JanuaPort/januaport#2163): „Öffnen“ wirkt erst 700 ms nach dem Anzeigen; ein früherer Klick wird
  verworfen und der Dialog bleibt offen. „Abbrechen“ und Schließen wirken wie bisher sofort. Nach dem Schließen
  erscheint 2 s lang keine neue Linkfrage.
- **Zeiger bleiben während des Aufrufs am Ort** (JanuaPort/januaport#2157): Die Aufrufhüllen für Windows in App-Fenster,
  Bedienfeld, DPI, Startmenü-Eintrag und Job-Grenzen tragen die nötige Compiler-Anweisung oder sind selbst eine solche
  Hülle. Verhalten sonst unverändert. Die nativen Proben sind am Gerät grün. Die Lastprobe lief
  fehlerfrei. Sie belegt die Stabilität, nicht die Wirkung der Änderung.
- **Fensteraufbau: Kennungen werden wie Beschriftungen gefiltert** (JanuaPort/januaport#2163). Eine Kennung aus
  `oberflaeche.json` bleibt immer, auch wenn sie dem Fensterhandle gleicht. Andere Kennungen erscheinen als `[variabel]`, wenn der Vergleich unvollständig ist, wenn sie
  eine längere Nummer enthalten (außer Win32-Steuerelementnummern) oder wenn eines ihrer Wörter im Abgleich steht, auch ohne Akzente und ab fünf Zeichen als Teil der Kennung.
  Die Suche nach Elementen ändert sich nicht.
- **Skript-Helfer `jnpt.element`** (JanuaPort/januaport#1919, Teil D1): Ein Skript findet Elemente eines Fensters über die
  Tabelle `oberflaeche.json` seines Pakets (UIA). Fehlt ein Element, wirft der Helfer `jnpt.ElementFehlt` und der Lauf endet
  `error`. Eine ungültige `oberflaeche.json` verweigert den Lauf. Der Läufer kann dazu einen gefilterten Fensteraufbau
  bilden; er sendet ihn nur, wenn der Kern (Release mit JanuaPort/januaport#1919) den Schalter dieses Skripts als an meldet;
  ab Werk ist er aus, ein älterer Kern bekommt nichts Neues. Neu am Draht: nach einem Fehlgriff eine Anfrage `GET config` mit
  `X-Jnpt-Desktop-Oberflaeche: 1`. Unabhängig vom Schalter meldet er das fehlende Element als `element_fehlt` am Ergebnis
  (nur der Name aus der Tabelle), wenn der Kern das kann; der Kern hält dann die Zeitpläne des Skripts an. Vor dem Update vorbereitete
  Python-Umgebungen kennen den Helfer erst nach einem neuen Commit des Pins. Suche und Fehlgriff sind am Gerät gegen einen Prüfkern belegt;
  der Heilungsvorschlag mit echtem Kern noch nicht.
- **Linux-Server** (JanuaPort/januaport#2064): Bei unzulässigen Rechten im Elternordner des Zustands nennt der Läufer dort liegende Konfiguration und Zustand mit Pfad. `pair` erklärt Kopplungs-, Zeit-, Netzwerk- und TLS-Fehler, ohne Geheimnisse auszugeben.

- **Abhängigkeiten:** `github.com/pjbgf/sha1cd` v0.7.0 → v0.8.0 (JanuaPort/januaport#1883), `golang.org/x/net` v0.64.0 → v0.65.0
  (#1885), `golang.org/x/sys` v0.50.0 → v0.51.0 (#1886); Fund des Update-Wächters. `desktop-runner/contract`: `sha1cd` ebenfalls v0.8.0 (#1887), Golden-Dateien bytegleich.
  Keine Änderung an Rechten, Hosts oder Mounts.
- **Bau-Werkzeug `tools/icon`: `golang.org/x/image` v0.41.0 → v0.45.0** (GO-2026-4961, -5061, -5062, -5066, -6222; JanuaPort/januaport#1934 bis #1938).
  Nur das Werkzeug, das die Icon-Ressource erzeugt; Läufer und Bedienfeld sind nicht betroffen. Eingecheckte `.syso` unverändert.
- **Bau-Werkzeug `tools/icon`: `github.com/tc-hib/winres` v0.2.1 → v0.3.1** (JanuaPort/januaport#1939). Im Quellvergleich ändert sich nur das
  Unterpaket `version` (ungenutzt); die Icon-Ausgabe (COFF-Objekt) ist für ein Prüfbild bytegleich.

- **Bau-Werkzeug `tools/icon`: `golang.org/x/image` v0.12.0 → v0.41.0 (GO-2026-5031 und weitere, Fund des Update-Wächters, JanuaPort/januaport#1847).**
  Nur das Werkzeug, das die Icon-Ressource erzeugt; Läufer und Bedienfeld sind nicht betroffen. Neu erzeugte `.syso` bytegleich zur eingecheckten.

## 1.0.1 — 2026-12-11 (JanuaPort/januaport#1792, #1785, #1835)

- **Sicherheit:** Neubau mit Go 1.26.12 und `golang.org/x/net` v0.64.0 (#1835). Erscheint zuerst als Pre-Release; Latest erst nach Sichtprobe und PO-Freigabe.
- **Release-Punkte (SEC, BOX 11.12., #1656 c-7626350461):** WebRTC-Probe 4/4 und Kontrolle 4/4, native G-L3/L4 15 Basistests PASS ohne SKIP,
  17 von 17 nativen Mutanten rot; geprüft am Kopf b3bccd1 (desktop-runner bytegleich zu diesem Tag). `wailsapp/go-webview2` v1.0.19 = 11c6e567,
  Upstream weiter v1.0.23 vom 13.11.2025, govulncheck 0 Treffer. Stdlib GO-2026-7038 vorhanden, nicht aufgerufen, Fix erst Go 1.27.5.

- **JanuaPort/januaport#1792: Zeitplanstart prüft den Pin gegen das aktuelle Manifest (Not-Aus #1563, Variante M).** Der Not-Aus des Kerns
  nimmt einen angehaltenen Pin aus dem signierten Manifest, ein angehaltenes Gerät bekommt eines ohne Pins und Apps. Vor jedem geplanten
  Start prüft der Läufer jetzt, dass das aktuelle, geprüfte Manifest denselben Pin (Name, Commit, Pfad) trägt, sonst `refused/manifest`.
  Neue Tests belegen: kein Start eines angehaltenen Pins, auch offline und nach Neustart; eine alte Hülle hebt den Halt nicht auf;
  `cancel` im Heartbeat beendet den laufenden Lauf. Kein neuer Draht, Quittung über `manifest_seq` im Heartbeat. Grenze: Ein Gerät ohne
  Kontakt startet Pins ohne Werkzeuge bis zum Ablauf von `grace_hours` weiter.

- **JanuaPort/januaport#1785: Prüfpunkt Python-Allowlist je Läufer-Release.** Vor jedem Release ist zu prüfen, ob python.org ein neueres
  Embeddable-ZIP für 3.12/3.13 mit Sicherheitsfixes bietet; das Ergebnis steht im Release-Eintrag (`CLAUDE.md`, „Prüfpunkt je
  Läufer-Release: Python-Allowlist“). Die Allowlist selbst (3.12.10, 3.13.9) bleibt unverändert; `TestPythonAllowlistPruefpunktDokumentiert`
  bindet die Stand-Zeile an die Liste. Für dieses Release steht die Prüfung bei python.org noch aus.

- **JanuaPort/januaport#1785: Linux-Server prüft Eigentümer und Rechte von `runner.json` und `docker_path`.** Der Läufer bricht ab, wenn
  eine der beiden Dateien oder ihr Ordner nicht root oder dem Läufer gehört oder für Gruppe oder andere schreibbar ist. Wirkung beim
  Betreiber: bestehende Anlagen mit `chmod 664` oder einem fremden Eigentümer brauchen vor dem Update `chmod 644`/`chown`.

- **JanuaPort/januaport#1785: Der Link-Dialog zeigt die Länge von Pfad und Abfrage.** Bisher stand nur der Host im Dialog; eine lange
  Abfrage kann Daten aus der App an diesen Host tragen. Jetzt stehen „Pfad: n Zeichen, Abfrage: m Zeichen“ im Dialog (nie der Inhalt),
  ab 128 Zeichen mit Hinweis. Geöffnet wird weiter nur nach „Öffnen“; blockiert wird nichts zusätzlich. Die Anzeige im Windows-Dialog ist
  hier nur kompiliert, nicht am Gerät gesehen.

## 1.0.0 — 2026-12-09 (JanuaPort/januaport#1656)

Erste Hauptversion des Windows-Läufers. Gerätevertrag 5 ist für 1.x festgeschrieben (#1735): Neues kommt nur additiv hinter einem
Opt-in-Header, Brüche erst in 2.0. Erscheint wie jedes Läufer-Release zuerst als Pre-Release; Latest erst nach Sichttest und PO-Freigabe.

**Kompatibilität:** Läuft an jedem Kern mit Vertrag 5 ab 0.113.1. Sofortstart (`X-Jnpt-Desktop-Sofortstart`) und Bilder in PC-Apps
(`X-Jnpt-Desktop-App-Bilder`) wirken erst an einem Kern, der die jeweilige Fähigkeit kennt (Kern-Release mit #1726 bzw. #1729); an älteren
Kernen bleibt das Verhalten wie bei 0.6.x (Sofort-Aufträge warten auf den Leerlauf, PC-Apps ohne Bilder). Folgelauf wie seit 0.6.1.

- **Release-Strecke (JanuaPort/januaport#1779):** Alle Actions der Workflows auf Commit-SHA gepinnt; `setup-go` im Bau- und
  Testweg des Releases ohne Cache (`cache: false`). Wächter `scripts/check-release-pins.sh` im Workflow `release-latest`.
- **Release-Punkte (SEC, BOX 09.12., #1656 c-7551372003):** `TestWindowsWebViewWebRTCNull` 4/4 und Kontrolle 4/4 auf dem Testgerät gegen
  WebView2-Runtime 158.0.4370.61; native L3/L4 alle PASS ohne SKIP (auch `TestWindowsPipeFremdesKonto` erhöht); 17 von 17 nativen Mutanten rot;
  geprüft am Kopf f6b14e9, bis zum Tag-Kopf nur Doku unter `desktop-runner/`. `wailsapp/go-webview2` v1.0.19 unverändert (Upstream v1.0.23,
  kein Commit seit 13.11.2025), 0 Advisories im Repo, in der GitHub-Advisory-Datenbank und zum WebView2-SDK; die Absturzkorrekturen
  7f3bc71 und 9a5551d sind übernommen; Herkunft per `upstream-diff.sh` bestätigt (Commit 11c6e56).

### JanuaPort/januaport#1653, #1654

Stufe 1 (Sicher verbinden), Desktop-Läufer: Wiederfinden des Bedienfelds und ein Symbol für beide Exe. Setzt auf dem Stand von `feat/1726-sofortstart` auf;
keine Änderung an Läufer-Protokoll, Startregel, Kopplung, Pipe-Schema, Fokus- oder Hinweiswächtern.

- **Startmenü-Eintrag „JanuaPort Bedienfeld“ (#1653 Ziel 2):** `install` legt `%APPDATA%\Microsoft\Windows\Start Menu\Programs\JanuaPort\JanuaPort Bedienfeld.lnk`
  für den Benutzer an (Ziel `jnpt-bedienfeld.exe` im Installationsordner, ohne Argumente); `uninstall` entfernt ihn und den leeren Ordner, auch bei Teilfehlern
  der Autostartwege. Ein Installationsfehler stellt Startmenü und Autostart wieder her (Rücknahmefehler werden gemeldet). Naht `StartMenu`
  (`internal/platform/startmenu.go`, unter Linux getestet), nativ nur `IShellLink`/`IPersistFile` über go-ole ohne CGO (`startmenu_windows.go`); Ordner über
  `SHGetKnownFolderPath(Programs)`. Wer das Bedienfeld über „Bedienfeld schließen“ beendet hat, findet es so wieder.
- **Einzelinstanz, still (#1653 Ziel 2):** Ein zweites Bedienfeld desselben Benutzers beendet sich sofort und still (benanntes Mutex `Local\JanuaPort-Bedienfeld-<SID>`,
  erste Anweisung nach der DPI-Erklärung in `main`). **Entscheidung:** kein Nach-vorn-Holen und keine Sprechblase, obwohl das Ticket „bzw. ein laufendes nach vorn holt“ nennt:
  Beides hieße `SetForegroundWindow` außerhalb des Tray-Menüs (Invariante 16, `TestFokusWaechter`) oder einen dritten Hinweistext (Invariante 19,
  `TestHinweisNurAnEinerStelle`); die Wächter bleiben unverändert. Nur ein eindeutiges „gibt es schon“ beendet; fehlende API, verweigerter Zugriff oder ein von einem
  fremden Konto belegter Name lassen das Bedienfeld laufen (es ist die Bedienfläche für Pause und Anhalten). Wächter `TestEinzelinstanzBeendetStill`.
- **Ordnername (#1653 Ziel 4):** Die Installationsanleitung nennt einen versionsfreien Ordner (`…\Programs\JanuaPort\Laeufer`). Bestände werden nicht umgezogen.
- **Symbol für beide Exe (#1654):** `desktop-runner.exe` und `jnpt-bedienfeld.exe` tragen das JanuaPort-Zeichen (`Icon_Farbe2500px.png`, Kern-Repo) als Windows-Ressource
  in 16, 24, 32, 48, 64, 128 und 256 px, eingebaut als eingecheckte `rsrc_windows_amd64.syso` im Läufer- und im Bedienfeld-Ordner. Erzeuger `tools/icon` (eigenes Modul,
  `tc-hib/winres v0.2.1` gepinnt, CGO-frei, deterministisch, Quelle per SHA-256 gepinnt, Zuschnitt auf die deckende Fläche mit 4 % Rand, nichts neu gezeichnet).
  Der Dateiname bindet die `.syso` nur im Windows/amd64-Bau ein; Linux-Bau bytegleich zu vorher (belegt), Release-Workflow, Signatur und Provenance unverändert.
  **Entscheidung:** Das Infobereich-Symbol behält seine Zustandsfarben (grün, gelb, rot, violett, orange tragen Bedeutung); es bleibt ein Pixel-Symbol (`CreateIcon`),
  das Bedienfeld lädt nie ein Symbol aus der Ressource und setzt kein Klassensymbol (`TestInfobereichSymbolBleibtZustandsfarbe`).
- **Installtest:** `probe/installtest.ps1` prüft den Startmenü-Eintrag nach `install` und sein Fehlen nach `uninstall`; Offline-Tests und 5 Mutanten (`startmenu_*`).
- **Wächter und Mutanten:** `probe/startmenue_icon_mutations.py`, 32 Mutanten (Startmenü, Einzelinstanz, Icon), alle kompilieren und werden rot.
- **Offen:** Sichtprüfung am Testgerät steht aus: Symbol im Explorer, in der Taskleiste und im Startmenü (dunkles Zeichen auf transparentem Grund, Lesbarkeit auf dunkler
  Taskleiste), Startmenü-Eintrag nach `install`, das stille Ende des zweiten Bedienfelds. Die nativen Tests (`TestWindowsStartmenuVerknuepfungZielOhneArgumente`,
  `TestWindowsEinzelinstanzZweiteBeendet`) sind hier nur kompiliert; Windows-CI startet der Lead.

### JanuaPort/januaport#1735

- **Vertrag 5 festgeschrieben (Läuferseite):** Decoder-Goldens in `contract/golden-v5/antworten/` mit echten Kernantworten (Config, Manifest, Heartbeat,
  Claim, Start; mit und ohne Opt-in-Header). Der Läufer liest sie strikt; ein neues Pflichtfeld oder ein Feld ohne Opt-in-Header macht den Test rot.
  Keine Verhaltensänderung.
- **Server-Vertrag 2 festgeschrieben (Läuferseite):** `contract/golden-v2/antworten/` mit echten Kernantworten für Config und Heartbeat eines
  Server-Geräts, mit und ohne die Desktop-Opt-in-Header (byte-gleich). Der Läufer im Server-Modus liest sie strikt. Manifest liegt schon als
  Kernspiegel vor; Claim mit Container-Auftrag und Start folgen aus dem Kernteil von #1735.

### JanuaPort/januaport#1726

Läuferteil von „Sofortstart“ (Stufe 2, #1649 B/C). Setzt einen Kern mit `ClaimSofort` voraus; ohne ihn (oder an einem Kern ohne das Feld) bleibt alles wie bisher.

- **Sofort-Aufträge am Arbeitsplatz:** Der Läufer holt einen Sofort-Auftrag auch ab, wenn dem Gerät allein der Leerlauf fehlt, abhängig vom Schalter
  `sofortstart` des Geräts (`aus`, `bestaetigen`, `fern`; fehlt das Feld, gilt `aus`). Draht: Header `X-Jnpt-Desktop-Sofortstart: 1` auf jedem Geräte-Request
  (Vertrag 5), Config-Feld `sofortstart` (streng), Claim-Körper `{"sofort":"bestaetigen"|"fern"}` nur in diesem einen Zustand, 400 `sofort_ungueltig` ohne
  Neuversuch (Config wird neu geladen, 60 s Sperre, Logcode `12 1`). Ohne Sofort bleibt der Claim bytegleich; Läufer bis 0.6.x merken nichts.
- **`bestaetigen`:** Rückfrage im Bedienfeld über den vorhandenen Fragenweg (Titel Pinname, fester Text „<Pin> soll jetzt auf diesem PC laufen.“,
  `Starten`/`Ablehnen`, Frist min(Startfrist, 10 min), mindestens 5 s). Ablehnen, Frist, Halt, Pause und Trennung enden `refused/nicht_bestaetigt` ohne Start
  (neues Detail, der Kern muss es kennen).
- **`fern`:** Start ohne Rückfrage, nur mit angeschlossenem Bedienfeld (SEC R4 B1); kommt der Hinweis nicht an, endet der Auftrag `refused/nicht_bestaetigt`
  ohne Start. Je Start eine Blase „JanuaPort startet einen Fernlauf“ (fester Text) und dauerhaft die graue Menüzeile „Fernstart an“.
  Pipe: optional `zustand.fernstart` (nur `true`) und die Nachricht `hinweis{code:"fernstart"}`. Halt und Anhalten bleiben erreichbar.
- **Startregel:** Das Merkmal `sofortRunKey` (nur `adhocWith`, nur im Arbeitsspeicher) nimmt allein die Leerlaufbedingung aus; aktive, ungesperrte Sitzung und
  Konto bleiben Pflicht (`refused/account`), die Halt-Prüfung liegt direkt vor dem Spawn. Wächter und 42 Mutanten (`probe/sofort_mutations.py`).
- **Wächter angepasst:** `TestHinweisNurAnEinerStelle` erlaubt jetzt genau zwei feste Hinweistexte (je Rückfrage und je Fernstart), beide nur über `notify` in `render`;
  kein Fenster, kein Fokus. Logcode-Grenze von 11 auf 12.
- **Bilder im PC-App-Paket (#1723):** `.png`, `.jpg`, `.jpeg` werden angenommen, wenn der Inhalt mit der PNG- bzw. JPEG-Signatur beginnt und
  höchstens 512 KiB groß ist (`appbilder.go`); sonst bleibt das ganze Paket `refused/hash`. Header `X-Jnpt-Desktop-App-Bilder: 1` auf jedem
  Geräte-Request (Vertrag 5); erst damit darf der Kern Bilder an PC-Apps ausliefern. Die MIME-Liste der apphost-Kopie bleibt wortgleich;
  die Ergänzung steht in `loadAppPackage` (der angepassten Funktion). 7 Mutanten `bild-*`.
- **Offen:** Native Probe am Testgerät (Blase, gesperrte Sitzung, Rückfrage mit echtem Bedienfeld) steht aus; Modulvertrag Invariante 32.

### JanuaPort/januaport#1682

Nur Release-Betrieb im Repo, kein Eintrag in den Exe: Bau, Signatur, Provenance und Inhalt der Releases sind unverändert.

- **Release per Dispatch, auch aus Cloud-Brains:** `desktop-runner-release.yml` startet zusätzlich per `workflow_dispatch`
  (`version`, `ref`). Der Job `tag` prüft mit `scripts/release-tag-check.sh` (Version, ref einmal zur SHA, SHA auf main, kein
  `release/*`, Tag fehlt, CHANGELOG-Abschnitt `## <version>`), legt den annotierten Tag mit diesem Abschnitt als Nachricht an und
  startet den Bau auf dem Tag; Tag-Push und Dispatch teilen einen Bau-Pfad. Voraussetzung: Bypass für GitHub Actions im Tag-Ruleset
  (Admin-Einstellung). Aufruf: README, „Release auslösen“.
- **Pre-Release ist Standard:** Jedes Läufer-Release entsteht mit `prerelease: true` und `make_latest: "false"` (Tag-Push und Dispatch).
  Der bisherige Schritt „Latest“ ist entfernt.
- **Auf Latest heben:** neuer Workflow `desktop-runner-promote.yml` (nur Dispatch auf main, Pflicht-Eingabe `po_freigabe`, keine
  Environment). Er prüft Release, Draft-Zustand, Pre-Release und die vier Assets, hebt auf Latest, hängt die PO-Freigabe an die Notizen an
  und prüft, dass `releases/latest` der gehobene Tag ist. `scripts/check-release-latest.sh` erlaubt `make_latest=true` nur dort.
- **L1-Wächter:** `scripts/check-release-inputs.sh` und `TestReleaseDispatchWeg`/`TestPromoteWorkflow`: Eingaben nur über `env:`.

### JanuaPort/januaport#1653

- **Tray-Menü schließt beim Klick daneben:** Das Menü des Bedienfelds schloss bisher nur nach einer Auswahl, weil das Besitzerfenster nicht im
  Vordergrund war. `menu()` setzt es vor `TrackPopupMenu` in den Vordergrund und sendet danach WM_NULL (Microsoft-Doku). Der Fokuswächter
  `TestFokusWaechter` erlaubt dafür genau diese eine Stelle (`TestFokusWaechterVordergrundNurImTrayMenue` samt Mutantenprobe); Dialoge bleiben ohne Aktivierung.
- **„Beenden“ erklärt sich:** Der Menüeintrag heißt jetzt „Bedienfeld schließen (Läufer arbeitet weiter)“ (ID `exit` unverändert); er beendet nur das Bedienfeld, nie den Läufer.

## 0.6.1 — 2026-12-04 (JanuaPort/januaport#1649)

Erscheint als Pre-Release; Latest erst nach dem Sichttest auf der Test-VM gegen Kern 0.113.1. 0.6.0 wird nie Latest.

- **Folgelauf nur auf Anfrage (Regression Kern 0.113.0):** Kern 0.113.0 meldete `folgelauf` in der Gerätekonfiguration jedem
  Läufer mit Vertrag 5, also auch allen 0.5.x. Deren strikter Decoder verwarf das unbekannte Feld; der ganze Abgleich brach ab
  (Log `2 4`), kein neues Manifest, neue Aufträge endeten `refused/manifest`. Jetzt sendet der Windows-Läufer auf jedem
  Geräte-Request `X-Jnpt-Desktop-Folgelauf: 1`; erst damit meldet Kern 0.113.1 die Fähigkeit und nimmt den Claim-Körper an.
  Der Server-Läufer (Vertrag 2) sendet den Header nie. An einem Kern ohne Gate (0.113.0) verhält sich 0.6.1 wie 0.6.0, an einem
  Kern vor 0.113.0 fehlt die Fähigkeit, und Folgelauf bleibt aus. Test `TestFolgelaufHeaderAufJedemGeraeteRequest`.

## 0.6.0 — 2026-12-03 (JanuaPort/januaport#1649 A)

Bleibt Pre-Release und wird nie Latest (Regression Kern 0.113.0, siehe 0.6.1). Ursprünglich: Latest erst nach dem Sichttest auf der Test-VM (SEC c-7376452308: erster Klick ins inaktive Fenster abgelehnt, zweiter scharf, Sperre löscht).

- **Folgelauf am Gerät freigeben, Läuferteil (JanuaPort/januaport#1649 A):** Ein Mensch gibt in einer PC-App genau einen nächsten Lauf eines Pins frei (Brücke `folgelauf`, Pipe `folgelauf`/`folgelauf_weg`, Menüzeile samt „Freigabe zurücknehmen“); der Läufer holt ihn zehn Minuten lang ohne Leerlaufbedingung ab, nur im Arbeitsspeicher. Neu: App-Manifest-Feld `folgelauf`, Gerätekonfiguration `folgelauf`, Claim-Körper mit `seit`, `refused/folgelauf`, Logcode 11. Setzt den Kern mit #1649 voraus; ohne Freigabe ändert sich nichts. Windows-CI 47093557964 grün (native Tests); Sichttest am Bildschirm vor Latest.

## 0.5.9 — 2026-12-02 (JanuaPort/januaport#1628)

### Inhalt der PC-Apps wieder in richtiger Größe bei Skalierung über 100 %

- **Fehler in 0.5.8:** Die Schrift war scharf, aber der Inhalt der WebView bei 150/200 % winzig. `PutRasterizationScale` der Kopie von
  go-webview2 übergab den double als Zeiger (derselbe Fehler, wegen dem upstream 7f3bc71 den Aufruf entfernte); die WebView erhielt einen
  sinnlosen Maßstab statt dpi/96.
- **Jetzt:** Der Wert geht als `math.Float64bits(scale)`; unter windows/amd64 legt der Go-Aufrufweg jedes Argument zugleich ins XMM-Register.
  Nativ belegt mit `TestWindowsWebViewRasterungFolgtDPI` (144, 192, 96 DPI zurückgelesen). `TestEdgeOhneDieZweiUpstreamFehler` prüft jetzt
  auch die Übergabe; er hatte nur `internal/edge` auf Aufrufe durchsucht und den Aufruf aus `fensterio` nicht gesehen.

## 0.5.8 — 2026-12-02 (JanuaPort/januaport#1628)

### Bedienfeld ist DPI-aware: scharfe Fenster bei Skalierung über 100 %

- **Fehler:** `jnpt-bedienfeld.exe` erklärte keine DPI-Awareness (kein Manifest, kein `.syso`). Bei Windows-Skalierung über 100 % zog
  Windows deshalb jedes Fenster als Bitmap hoch; das PC-App-Fenster mit der WebView war unscharf.
- **Jetzt:** Der Prozessstart erklärt vor dem ersten Fenster PER_MONITOR_AWARE_V2 (`SetProcessDpiAwarenessContext(-4)`), mit Rückfall auf
  `SetProcessDpiAwareness(2)` und `SetProcessDPIAware`. Fehlt eine Funktion, geht es still zum nächsten Weg; ein Fehler bricht den Start nie
  ab. Neues Paket `internal/dpi` ohne neue Abhängigkeit.
- **Folge für die festen Maße:** Mit Awareness skaliert Windows nicht mehr nach. Rückfrage und Linkdialog, Startgröße, Testleiste und
  Anmeldeleiste des App-Fensters sowie die Schrift der Steuerelemente rechnen jetzt px·dpi/96 mit der DPI des Fensters (Rückfall 96). Die
  WebView setzt ihre Rasterung auf den Maßstab des Fensters und folgt ihm bei `WM_DPICHANGED` (Monitorwechsel). Bei 100 % ändert sich nichts.
- Kein neues Format, kein neues Setting, keine Änderung am Pipe-, Kopplungs- oder Lauf-Protokoll, `desktop-runner.exe` unverändert.
  Nicht am Bildschirm bei 125/150/200 % geprüft.

## 0.5.7 — 2026-11-22 (JanuaPort/januaport#1537)

### Upstream-Prüfpunkt

- `wailsapp/go-webview2` v1.0.19 unverändert (Upstream v1.0.23), 0 Advisories im Repo und in der GitHub-Advisory-Datenbank (BOX, 22.11.); Build mit gepinntem `golang:1.26.11`. Release-Punkte grün auf dem Testgerät gegen WebView2-Runtime 156.0.4314.58, dazu Moduswechsel, Instanzsperre, Abräumen und 5xx auf dem Gerät; 16 von 16 nativen Mutanten rot.

### Prüfbefunde aus #1438: Speicher, 5xx, Kürzel-Kennung, Moduswechsel, Instanzsperre (JanuaPort/januaport#1537)

- **Speicher:** `envs\<key>`, `packages\<key>` und die Siegel `env-<key>` wurden nur vom Widerruf abgeräumt; jede neue Pin-Version ließ
  die alte liegen, und `test-<job_id>` blieb für immer. **Jetzt:** Am Ende jedes erfolgreichen, geprüften Syncs löscht der Läufer unter der
  Zustandssperre alle drei, deren Schlüssel nicht im Manifest steht (nur gültige Schlüssel, kein Verweis wird verfolgt, bei Sperre bleibt der
  Rest bis zum nächsten Sync liegen, Logcode `10 2` nur beim ersten Fehlschlag). Die Umgebung des laufenden Jobs bleibt. `test-<job_id>`
  fällt nach bestätigtem `ReportTest` und gespeichertem Journal weg. Kein Takt wie beim App-Entzug (Invariante 28).
- **5xx als offline:** `IsOffline` erkennt auch `*HTTPError` mit Status ab 500. Ein 503 im Sync bucht kein `refused/hash` mehr, sondern greift
  die Offline-Kulanz bzw. `refused/offline`. Ein 5xx beim Paketabruf trifft weiter nur diesen Pin (#1391), ein 5xx ist nie ein Widerruf.
- **Kennung der Tastenkürzel:** Die Anmeldung läuft unter der Nummer der F-Taste statt unter der Listenposition. Ein `WM_HOTKEY` aus der
  Warteschlange trifft nach einer Neuanmeldung mit verschobener Liste keinen anderen Eintrag mehr. Keine Änderung an `cmd/bedienfeld`.
- **Moduswechsel b nach a:** Eine offene App vergisst beim Wechsel die persönliche Sitzung (Gateway sperren, Dokument beenden, Browserdaten
  löschen, neu laden) und nimmt danach den Gerätezweig, statt dauerhaft „nicht angemeldet“ zu liefern.
- **Instanzsperre:** Statt des benannten Mutex `Global\JanuaPort-Desktop-<SID>`, das ein anderes lokales Konto vorab belegen konnte, sperrt
  `LockFileEx` exklusiv die Datei `instance.lock` im privat abgesicherten Wurzelordner. Die zweite Instanz desselben Benutzers scheitert wie
  bisher, `main.go` unverändert. Der Widerruf löscht die Wurzel samt Sperrdatei weiter.
- Kein neues Format, kein neues Setting, keine Änderung am Pipe-Protokoll. Die Sonden auf dem Testgerät zu COM-Release
  nach dem Entzug und Verlauf nach Personenwechsel haben beide Befunde widerlegt; kein Code nötig.

## 0.5.6 — 2026-11-22 (JanuaPort/januaport#1342)

### Upstream-Prüfpunkt

- `wailsapp/go-webview2` v1.0.19 unverändert (Upstream v1.0.23), 0 Advisories im Repo und in der GitHub-Advisory-Datenbank (BOX, 22.11.); Build mit gepinntem `golang:1.26.11`. `TestWindowsWebViewWebRTCNull` samt Kontrolle grün auf dem Testgerät gegen WebView2-Runtime 156.0.4314.58.

### Bedienfeld öffnet kein Fenster mehr für eine gerade entzogene App (JanuaPort/januaport#1342)

- **Fehler:** Kam während des Öffnens einer App eine Liste ohne sie, fand `CloseMissing` noch kein Fenster; danach baute das Bedienfeld es trotzdem. Die Liste meldet nur Änderungen, das Fenster blieb offen und `webview\<app>` gesperrt, das Aufräumen des Entzugs scheiterte bis zur nächsten Listenänderung.
- **Jetzt:** `handleOpened` prüft vor dem Fensterbau die zuletzt empfangene Liste (`fensterio.StillAssigned`). Fehlt die App, wird nur das Geöffnete geschlossen: kein Fenster, kein Hinweis. Kein neues Format, kein neuer Logcode.

## 0.5.5 — 2026-11-22 (JanuaPort/januaport#1425, JanuaPort/januaport#1426, JanuaPort/januaport#1434, JanuaPort/januaport#1421, JanuaPort/januaport#1398, JanuaPort/januaport#1391, JanuaPort/januaport#1392)

### Upstream-Prüfpunkt

- `wailsapp/go-webview2` v1.0.19 unverändert (Upstream v1.0.23), 0 Advisories (BOX, 22.11.); Build mit gepinntem `golang:1.26.11`.

### Unfertige Umgebung ohne Siegel macht den Pin nicht mehr dauerhaft unbrauchbar (JanuaPort/januaport#1425)

- **Fehler:** `pinEnvironment` benennt die vorbereitete Umgebung nach `envs\<key>` um, schreibt das Paket und speichert erst
  danach das Siegel `env-<key>`. Brach der Läufer dazwischen ab (Abmelden, Herunterfahren, volle Platte), fand `Prepare` beim
  nächsten Abgleich das Verzeichnis vor und lieferte für immer `ErrHash`: Der Pin blieb ohne Umgebung, seine Läufe wurden
  abgelehnt, das Paket wurde bei jedem Abgleich erneut geladen. Der eigene Abbruch wurde wie Manipulation behandelt.
- **Jetzt wird unterschieden:** Ist für den Schlüssel **kein Siegel gespeichert**, ist das Verzeichnis ein unfertiger eigener
  Stand. Der nächste Abgleich lädt das Paket neu, prüft es vollständig und ersetzt das Verzeichnis (Entfernen nur unter `envs\`,
  ohne Symlinks oder Junctions zu folgen); dem alten Inhalt wird nie vertraut. Ist ein **Siegel gespeichert**, bleibt es bei
  `ErrHash` und `refused/hash`: Manipulation wird nicht still repariert.
- Kein neues Format, kein neuer Logcode. Journal, State und Manifest unverändert.

### Paketabruf mit Stillstandsfrist statt fester 40-s-Gesamtfrist (JanuaPort/januaport#1426)

- **Fehler:** Der Geräteclient brach jede HTTP-Antwort nach 40 s Gesamtzeit ab (30 s bis zum Kopf). Ein Paket bis 128 MiB an
  einer langsamen Leitung (zum Beispiel 40 MB bei 8 Mbit/s) scheiterte deshalb bei jedem Abgleich, und ein Lesefehler im Körper
  galt als Protokollfehler statt als Netz. App-Werkzeugaufrufe brachen vor der dokumentierten Zeitgrenze von 60 s je Befehl ab.
- **Paketabruf:** keine Gesamtfrist mehr, sondern eine Stillstandsfrist von 30 s ohne ein einziges empfangenes Byte (vor dem Kopf
  wie im Körper). Die Größengrenze von 128 MiB bleibt. Stillstand und Netzfehler im Körper zählen als offline, der nächste
  Abgleich versucht es erneut; Größe, Inhaltstyp, Hash und Format bleiben Protokollfehler. Halt und Beenden brechen den Abruf
  weiterhin sofort ab.
- **App-Gateway:** Befehle gelten bis zur Zeitgrenze von 60 s je Befehl, die der Kontext der Brücke trägt. Die Kopf-Frist liegt
  bei 60 s, der Client setzt keine kürzere Gesamtfrist mehr. Code und README stimmen überein.
- **Werkzeugaufrufe des Laufs** (`API.MCP`): wie beim App-Gateway keine Gesamtfrist und keine kurze Kopf-Frist im Client. Es gilt die
  Zeitgrenze des Laufs, die der Kontext trägt (Wandzeit und `timeout_s`); ohne Deadline im Kontext ist 86400 s die Obergrenze.
  Bisher endete ein Werkzeugaufruf nach 30 s (Kopf) oder 40 s (Körper) mit einem internen Fehler des Laufs.
- **Heartbeat, Claim, Report** und die übrigen kurzen Aufrufe behalten 30 s bis zum Kopf und 40 s insgesamt.

### Laufmarker bleibt nach gescheitertem Speichern nicht mehr stehen (JanuaPort/januaport#1434)

- **Fehler:** Scheiterte nach dem Setzen des Laufmarkers ein Speichern, kehrte die Funktion ohne Abschluss zurück. Der Marker
  blieb bis zum Neustart des Prozesses, und jeder weitere Auftrag endete mit `ErrBusy`, während der Heartbeat weiter `ready`
  meldete. Das traf drei Stellen: das Speichern der Testfreigabe im Ad-hoc-Weg, `ObserveTime` im Offline-Zweig des
  Zeitplan-Wegs und das erneute `Mark` im Wiederholungszweig nach `409 manifest`.
- **Jetzt** schließt jeder Fehler nach gesetztem Marker den Lauf als `internal` ab (der bestehende `report`-Weg), der Marker wandert
  ins Journal, und der nächste Auftrag läuft. Halt-Semantik, Journal- und State-Format unverändert.

### Feste Sperr-Reihenfolge, kein Deadlock zwischen Takt und Pause (JanuaPort/januaport#1421)

- **Fehler:** Der Aufräumtakt (`pruneStored`, nach jedem Sync und alle 60 s im Heartbeat) las das Manifest über `e.view()`
  (`e.mu`) unter der Zustandssperre (`State.mu`); Pause, Anhalten, das automatische Ende einer Pause und die
  Slot-Reservierung nehmen dagegen `e.mu` und dann `State.mu`. Trafen beide Wege zusammen, hing der Läufer dauerhaft.
- **Jetzt gilt `e.mu` vor `State.mu`, unter `State.mu` nie `e.mu`.** Der Takt liest das gespeicherte Manifest unter der
  schon gehaltenen Zustandssperre von der Platte (`State.loadLocked`, Gegenstück zu `saveLocked`). Das ist dieselbe Quelle
  wie zuvor: `Sync` speichert vor dem Setzen von `e.bundle`. Löschen, Prüfung (`VerifyManifest`), Fehlerfälle und Logcode
  `10 2` unverändert; ohne gespeichertes oder prüfbares Manifest wird nichts gelöscht.
- Halt-Semantik, Journal-Format, Manifestprüfung und Pipe unverändert.

- **Go 1.26.11** (GO-2026-6859, `net/http`, behoben in 1.26.11): `go.mod` und Build-Image `golang:1.26.11` per Digest `sha256:4165ee6b…` gepinnt, wie der Kern mit JanuaPort/januaport#1372. Ohne diesen Sprung schlägt `govulncheck` auf dem ausgelieferten Binary fehl.

### Bedienfeld zeigt „zuletzt gelaufen“ (JanuaPort/januaport#1398)

- **Eine graue Zeile unter jedem Setup im Menü:** „zuletzt gelaufen (seit Start): 17.11.2026 14:05 · ok“. Das Ergebnis ist
  genau eins von `ok`, `Fehler <Code>` (`error`, `timeout`, `limit`, `cancelled`, `internal`, `interrupted`, `refused/<Grund>`),
  `nicht bereit` (der Pin hat keine Umgebung, Zustand aus #1391) oder `nie`. Am Gerät ist damit sichtbar, wenn ein Pin nicht
  vorbereitet ist, ohne Anlage oder Log zu öffnen.
- **Quelle ist der Speicher des Läufers, kein neuer Weg und kein neues Format.** Er merkt sich je Pin/Setup nur den letzten Lauf
  aus dem Bedienfeld. Er legt dafür nichts auf der Platte ab (das Journal löscht ein Ergebnis mit der Zustellung und kennt
  keinen Pin-Namen); nach einem Neustart beginnt die Anzeige bei `nie`, die Zeile sagt deshalb „seit Start“. Zeitplan- und
  Ad-hoc-Läufe tragen keinen Setup-Namen und erscheinen hier nicht.
- **Pipe:** drei optionale, nur lesende Felder je Setup-Zeile (`zuletzt`, `ergebnis`, `code`), streng kombiniert. Nur Zeitpunkt
  und Status; Log, Ergebnis, Eingabe, Fenstertitel und Detailtexte verlassen den Läufer nicht. Befehlsschema, Serverprüfung und
  Rahmengrenze (4 KiB) bleiben unverändert; eine Zeile wird 17 bis 80 Byte länger, passt die Liste nicht, folgt wie bisher
  `fehler{stoerung}`. Ein älterer Läufer ohne die Felder zeigt keine Zeile. Kein neuer Vertrag, kein Eingriff in Kern,
  Manifest oder Paketformat.

### Kaputter Pin sperrt das Manifest nicht mehr (JanuaPort/januaport#1391)

- **Ein Pin ohne Umgebung hält den Abgleich nicht mehr auf.** Bisher verwarf jeder Fehler im Pin-Schritt (Paketabruf mit
  Antwort, `Prepare`, Umgebungsprüfung, Abweichung im Cache) den ganzen Sync: Kein neues Manifest wurde gespeichert, ein
  Entzug von App, Setup, Pin oder Recht kam nicht an, neue Apps wurden nicht abgelegt, und `syncErr` lehnte jeden
  geplanten Lauf ab, auch den der guten Pins. Jetzt trifft so ein Fehler nur diesen Pin: Er bleibt ohne Umgebung (Start
  `refused/runtime`), das Manifest wird gespeichert und angewendet. Der Pin wird an den vorhandenen Sync-Punkten neu
  versucht (Start, eine Minute vor jedem Slot, Ad-hoc, Heartbeat mit höherer Seq); keine gespeicherte Fehlerklasse, kein
  neuer Auslöser.
- **Fehler auf Manifest-Ebene verwerfen weiter alles:** Konfiguration, Gerät, Signatur, Seq, Vertrag, Uhrmarke, Speichern,
  Widerruf von überall, Abbruch und **offline auch beim Paketabruf**. Ein Netzausfall schaltet keine laufende Umgebung ab;
  der Entzug wartet nur bis zum nächsten Abgleich mit Netz, der letzte Sync bleibt dabei unverändert.
- **Unverändertes Manifest ist kein Fehler mehr:** Der Kern behält die Seq bei gleichem Inhalt, `VerifyManifest` verlangte
  aber `Seq > gespeichert`. Damit endete jeder Presync vor einem Slot (und jeder Sync nach dem Neustart) mit `ErrManifest`,
  und der Lauf wurde `refused/manifest`. Jetzt gilt dieselbe signierte Hülle (gleiche Signatur, gleiche kanonische Bytes)
  als bereits geprüft; Signatur, Gerät, Vertrag, Uhrmarke und Speichern laufen unverändert, jede andere Hülle mit gleicher
  oder kleinerer Seq bleibt `ErrManifest`.
- **Log:** Der vorhandene Code 2 (`LogSyncFailed`) wird geschrieben, `2 <Klasse>` mit 1 hash, 2 runtime, 3 manifest,
  4 sonst/IO, je Fehler auf Manifest-Ebene und je nicht bereitem Pin. Kein neuer Code, keine Namen, kein Text. Nach Widerruf
  und beim Abbruch bleibt das Log unberührt.
- Kein neuer Vertrag, kein neues Paketformat, Heartbeat und Kern unverändert.

### Reine Python-Wheels (JanuaPort/januaport#1392)

- **`py3-none-any` und `py2.py3-none-any` werden angenommen,** wenn ihr SHA-256 im Lock steht. Bisher lehnte `CheckWheels` jedes
  Wheel ohne `cp312`-Tag ab, damit scheiterte jeder Pin mit reinen Abhängigkeiten (zum Beispiel comtypes, pywinauto, six) auf
  jedem Gerät mit `refused/hash`. Die Tags werden streng zerlegt: Python-Tag nur `py2`/`py3` mit `py3`, ABI genau `none`,
  Plattform genau `any`, Groß-/Kleinschreibung zählt. `py2`, `py36`, `cp311`, `py3-none-win_amd64`, `py3-abi3-any` und
  zusammengesetzte Plattformen bleiben abgelehnt; native Wheels unverändert. Ob ein Wheel wirklich rein ist, prüft der Läufer nicht.
- **Keine Änderung an der `._pth`, kein neuer Entpackweg.** `.pth`-Dateien in Wheels bleiben wirkungslos, weil `site` aus ist. Das
  ist jetzt festgeschrieben: Der Inhalt der `._pth` ist in einem Test festgepinnt, und ein Kanarien-Wheel, dessen `.pth` eine
  Markerdatei anlegen würde, läuft gegen das echte Embed-Python (Gegenprobe mit `import site` legt den Marker an).
- Der Pin-Teil für `uia_probe` (pywin32-Pfade in `sys.path`) liegt im Pin, nicht im Läufer.

## 0.5.4 — 2026-11-10 (JanuaPort/januaport#1354, JanuaPort/januaport#1240)

### Upstream-Prüfpunkt

- `wailsapp/go-webview2` unverändert, 0 Advisories (BOX, JanuaPort/januaport#1354 c-6773924868).

### Tastenkürzel für Setups im Bedienfeld (JanuaPort/januaport#1240 F-T, ohne Beleg am Gerät)

- **Ein Kürzel tut, was der Menüklick tut:** Die Kürzel stehen im Feld `tasten` der `jnpt.app.json` der App
  (`taste`, `pin`, `setup`); erlaubt sind nur `Strg+Alt+F1` bis `Strg+Alt+F12`. Der Läufer prüft das Feld beim Ablegen der App
  streng und legt es im verschlüsselten Siegel ab, nie im Ordner der WebView; das Bedienfeld bekommt es nur bei gültigem Siegel.
  Ein Druck führt nach dem Loslassen von Strg, Alt, Shift und Win (höchstens zwei Sekunden, über den Zeitgeber, nie mit `Sleep`)
  zu `Choose("setup:<pin>/<setup>")`, also zur Prüfung des Menüklicks. Ein zweiter Druck während des Wartens wird verworfen.
- **Anmeldung:** nur in `cmd/bedienfeld/hotkey_windows.go` mit `RegisterHotKey` und `MOD_NOREPEAT`. Bei jedem Abgleich werden
  alle Kürzel ab- und neu angemeldet; fällt eine App weg, werden ihre Kürzel frei. Schlägt eine Anmeldung fehl (zum Beispiel 1409),
  zeigt das Menü „Kürzel belegt“. Steht dieselbe Taste in zwei Apps desselben Geräts, wird sie für keine angemeldet (beide
  gesperrt, Menühinweis „gesperrt (doppelt)“); nach dem Entzug einer der Apps meldet sich die verbliebene beim nächsten Abgleich an. Der Wächter `TestFokusWaechter` verbietet `RegisterHotKey` nicht mehr, `TestHotkeyWaechter*`
  verengen auf diese eine Stelle.
- **Abweisung:** Ein abgewiesener Druck (offline, beschäftigt, pausiert, angehalten, Setup fehlt, Störung, Umschalttasten
  nach zwei Sekunden noch gedrückt) gibt einen Systemton und fünf Sekunden ein orangefarbenes Symbol mit festem Code im
  Tooltip. Keine Sprechblase, kein Fenster, kein Fokuswechsel.
- **Grenzen:** Die Erkennung „belegt“ findet nur systemweit angemeldete Kürzel. Auf dem gesperrten Bildschirm löst nichts
  aus; RDP und Citrix im Vollbild fangen Strg+Alt-Kürzel ab; Terminalserver werden nicht unterstützt; `SendInput` löst Kürzel
  aus wie UI-Automation. Ein Siegel, das ein älterer Läufer ohne `tasten` angelegt hat, bekommt Kürzel erst mit der nächsten
  App-Fassung. Das signierte Geräte-Manifest und der Vertrag (Fassung 5) bleiben unverändert.

### Setups am Arbeitsplatz (JanuaPort/januaport#1354)

- **Setup im Bedienfeld ohne Leerlaufbedingung:** Auf einem Arbeitsplatz (`idle`) war ein Setup aus dem Tray nie
  startbar, weil schon der Klick den Leerlauf auf null setzt. Ein vom Menschen im Bedienfeld gestartetes Setup ist
  jetzt von der Leerlaufbedingung ausgenommen. Aktive Sitzung, Konto, Halt und Pause, Netz, Umgebung und die
  Serverprüfung der Pipe bleiben; fehlt Konto oder Sitzung, lautet die Ablehnung weiter `refused/account`.
  Zeitplan- und Ad-hoc-Läufe bleiben unter `refused/idle`. Das Merkmal „aus dem Bedienfeld“ lebt nur im Kontext
  des Pipe-Wegs, nie im Draht, Zustand oder Journal; nach einem Neustart gilt wieder die volle Startregel.
  Kein Vertragswechsel, der Kern bleibt unverändert.

## 0.5.3 — 2026-11-10 (JanuaPort/januaport#1342, JanuaPort/januaport#1343)

### Upstream-Prüfpunkt

- `wailsapp/go-webview2` nach v1.0.23: nichts Neues, kein Advisory.
- Gemessen ist nur WebView2-Runtime 156.0.4314.58, Runtime 157 ist nur vorgeladen.

### Läufer-Reste aus #1313

- **App-Entzug räumt auf (JanuaPort/januaport#1342):** Nach jedem erfolgreich geprüften Manifest-Abgleich und danach
  im Takt des Heartbeats (lokal, ohne Netz, auch ohne neue Sequenz) löscht der Läufer Ablage (`apps\<name>`), WebView-Profil (`webview\<name>`) und Siegel von Apps, die nicht mehr im
  Manifest stehen. Aufgezählt wird lokal, gelöscht nur bei gültigem App-Namen, Verweise (Symlink, Junction)
  werden nie verfolgt, die Schreibvorgänge laufen unter der Zustandssperre. Ein gesperrter Ordner (das Fenster
  schließt erst nach dem Sync) bleibt bis zum nächsten Takt liegen; ein Fehler stoppt weder Abgleich noch Läufe und
  steht nur beim ersten Fehlschlag als fester Logcode `10 2` im Log. Ist das gespeicherte Manifest leer oder nicht
  prüfbar, wird nichts gelöscht. Kommt die App zurück,
  wird sie neu geladen, das Profil beginnt leer. Alte Commits einer weiter zugewiesenen App und der Widerruf des
  Geräts bleiben unverändert.
- **Ad-hoc-Auftrag holt das Manifest nach (JanuaPort/januaport#1343):** Trägt der Auftrag eine neuere
  Manifest-Sequenz als der lokale Stand, gleicht der Läufer einmal ab und prüft dann erneut; erst danach gilt
  `refused/manifest`. Ein frisch vergebener Pin wird so nicht mehr abgelehnt, nur weil der Takt noch nicht
  aufgeholt hat. Fehlt der Pin bei passender Sequenz, gibt es kein Nachholen; es bleibt bei einem Abgleich je Auftrag.

## 0.5.2 — 2026-11-07 (JanuaPort/januaport#1340)

### Upstream-Prüfpunkt

- `wailsapp/go-webview2` nach v1.0.23: kein Tag, kein Commit, kein Advisory (letzter Commit 13.11.2025).
- WebView2-SDK: neuestes weiter 1.0.4314.35, keine Advisories. Gemessen ist nur Runtime 156.

### Werkzeugaufruf im Lauf (JanuaPort/januaport#1340)

- Der Lauf-Token-Zweig von `mcp` schickt jetzt `Accept: application/json, text/event-stream`. Ohne beide Werte
  weist das go-sdk des Kerns mit 400 ab; Pins mit `tools` konnten deshalb kein Gateway-Werkzeug aufrufen.
- Der Läufer liest die SSE-Antwort (`Cache-Control: no-cache, no-transform`, kein `Mcp-Session-Id`): Er
  überspringt Benachrichtigungen und nimmt das erste Ereignis, das die Antwort auf die eigene `id` ist, und prüft
  sie wie bisher streng. Fremde `id`, ein Strom ohne Antwort oder mehr als 8 MiB insgesamt sind Protokollfehler.
  `application/json` mit `no-store` bleibt auf diesem Zweig gültig.
- Die gelockerte `Cache-Control`-Regel gilt nur für `text/event-stream` auf diesem Zweig. Alle anderen
  Endpunkte und der App-Zweig bleiben unverändert strikt; Kern-Stand und Vertrag bleiben unverändert.
- Vertragstest gegen die Aufnahme des echten go-sdk v1.7.0 (`testdata/gosdk_v1.7.0_lauf_mcp.json`); die Aufnahme
  bestätigt zugleich, dass eine Anfrage ohne `Accept` mit 400 abgewiesen wird.

## 0.5.1 — 2026-11-05 (JanuaPort/januaport#1240)

Ersetzt 0.5.0, die als Pre-Release markiert ist: Die Bedienfeld-Probe mit signierter Exe war rot.

### Upstream-Prüfpunkt

- `wailsapp/go-webview2` v1.0.19 bis v1.0.23: 13 Commits, keine Sicherheitshinweise, nichts übernommen.
- WebView2-SDK bis 1.0.4314.35 (Runtime 156): keine CVE und kein Advisory zum SDK gefunden. Die Release Notes
  nennen Härtungen, die mit der Runtime kommen. Unsere Kopie bindet nur COM-Schnittstellen, die Fixes kommen
  über die sich selbst aktualisierende Runtime. Die Detailliste von SDK 1.0.4314.35 ist nicht gelesen, gemessen
  ist nur Runtime 156.

### Symbol nach Autostart (#1240)

- Beim ersten Neustart nach `install` blieb das Symbol violett und der Hinweis bei `jnpt.frage` blieb aus, obwohl
  Menü und Pause den echten Zustand zeigten. Weitere Neustarts waren nicht betroffen. Ursache: `NIM_ADD` scheitert bei bereits vorhandenem Symbol
  (`TaskbarCreated`), `tray` blieb falsch, und jedes weitere `render()` scheiterte ebenso; `NIM_MODIFY` und
  die Prüfung des Hinweises liefen nie. Jetzt versucht `panel.TrayUpdate` bei Scheitern die jeweils andere
  Operation (ADD ↔ MODIFY), und `tray` ist wahr, sobald eine gelingt. `trayFlags`, `notify()` und der Hinweis-Zweig bleiben unverändert.
- Mutanten `tray-no-second-attempt`, `tray-false-after-second`, `tray-render-ignores-update`. Auf der VM mit
  Gegenprobe belegt: erster Neustart nach `install` ohne Fix violett, mit Fix grün, Hinweis bei `jnpt.frage` da.

## 0.5.0 — 2026-11-05 (JanuaPort/januaport#1240, #1321, #1048)

### GUI-Läufer und Hinweis bei Rückfrage (#1240)

- Der Läufer ist ein GUI-Programm (`-H=windowsgui`, `-X main.version` bleibt). Die Benutzeraufgabe öffnet
  bei der Anmeldung kein leeres Terminalfenster mehr; dessen Schließen konnte `run` bis zur nächsten
  Anmeldung beenden. `TestReleaseUndWindowsCI` prüft beide Build-Zeilen, Mutanten `runner-build-console`
  und `panel-build-console`.
- `pair`, `install`, `status`, `uninstall` und Fehlaufrufe hängen sich bei fehlenden Standard-Handles an die
  Konsole des Aufrufers (`AttachConsole`, `CONOUT$`); Umleitungen bleiben unangetastet, `run` hängt sich nie
  an, Exit-Codes und Ausgaben unverändert. Linux-Server unverändert (No-op).
- Betrieb: PowerShell wartet auf ein GUI-Programm nicht, die Befehle in der README laufen mit `| Out-Host`.
  `run` im Vordergrund hat keine Konsole; Strg+C beendet ihn nicht mehr (Ende: Abmelden oder Prozess beenden).
- Das Bedienfeld meldet eine neue Rückfrage (`jnpt.frage`) mit einem Windows-Hinweis am Symbol
  (`NIF_INFO`, ohne Ton), festem Titel „JanuaPort“ und festem Text „JanuaPort braucht eine Antwort“, genau
  einmal je neuer Rückfrage. Weder Titel noch Text der Rückfrage noch Pin-Name erscheinen darin. Keine
  Aktivierung, der Dialog öffnet weiterhin nur per Klick. `trayFlags` bleibt ohne INFO.
- Nicht verändert: Dialog, Rechte, Vertrag, Task-XML, Installationslogik, Pipe-Schema, Neustart nach Absturz.
- Nativ zu prüfen (BOX): kein Terminalfenster bei Anmeldung, Ausgaben in PowerShell und cmd, sichtbarer
  Hinweis bei `jnpt.frage`, Verhalten bei Fokus-Assistent.

### Anmeldeleiste nach App-Modus (#1321)

- Startmeldung „Bitte mit dem eigenen Konto anmelden.“ bleibt nach dem ersten
  `Login.Pump` erhalten: `NewLogin` und Control-Anlage nutzen `anmeldung.Message("start")`.
  Nach Abmelden weiterhin „Abgemeldet.“; Regressionstest und Mutant `leistentext-start`.
- Vertrag 5 nimmt `apps[].mode` optional an (a/b/leer, sonst Manifestfehler).
  In Modus a keine Anmeldeleiste, keine Knöpfe/Meldungen; in b und bei fehlendem/leerem
  Feld wie bisher. Neue geprüfte Manifeste aktualisieren auch offene Fenster beim Abgleich.
- Ausschließlich Anzeige: Rechte, `/token`, Login-Fluss und K6b-2/K6c-Sperren unverändert.
  Browserdaten werden weiterhin beim Öffnen in beiden Modi gelöscht.
- Manifest-Golden bytegleich aus `jpwt-1321` aktualisiert und SHA-geprüft; die übrigen
  Goldens bleiben unverändert. Native Controls/Manifestwechsel prüft BOX mit
  `TestWindowsWebViewAnmeldeleisteNachModus`; hier keine GUI-Ausführung.

### K6c P3 (#1048)

- Persönliche PC-Anmeldung über nativen Knopf, Systembrowser, PKCE und zeitlich
  begrenzten IPv4-Loopback; Fehlerklassen ausschließlich als feste native Meldung.
- Personenwechsel über `person_gewechselt`, Browserdaten bei Wechsel/Abmelden
  löschen und alte Antworten verwerfen. B1–B4 und Browser-Netzsperren unverändert.
- SEC-R4: abgelaufener Einmalcode mit Zeitablaufmeldung, abgelaufene persönliche
  Sitzung ohne Kontoname/Anmeldestatus, Wiederanmeldung ohne lokale Sitzung lädt neu.
  Laufende und wartende Altantworten über Login mit zwei Mutanten gepinnt.
- Lokales Adapter-Golden und bytegleicher P2-Kernspiegel aus ea50aa7a mit SHA-Wächter.
  WebView-Bereinigung einschließlich sessionStorage bleibt bis zur neuen BOX-Sonde
  unbelegt; kein lokaler GUI-Test, kein Release.

### Weitere Änderungen seit 0.4.0

- K6b-2, SEC-R4: Netzsperre mit Pflichtargument auch für UDP-Wege, Schalter-Normalisierung, zwei Korrekturen der Kopie, Rückleseprobe der Einstellungen, Fenster schließen bei Entzug einer App.
- K6b-2 (JanuaPort/januaport#1048): App-Fenster im Bedienfeld (WebView2 über eine angepasste Kopie von
  `go-webview2` v1.0.19 in `internal/edge` und einen dünnen eigenen COM-Adapter), ohne Release. Der Start des
  WebView ist begrenzt (20 s, fester Fehler, Fenster bleibt zu, kein `os.Exit`), COM-STA auf dem UI-Thread. Menüeintrag je zugewiesener App; Zustand nur
  lesend (`client.Reader`), Gerätetoken erst beim Öffnen; Gateway, Brücke und Pipe-Gespräch nie auf dem
  UI-Thread (Halt bleibt bedienbar); Wächter je Wurzel mit der einen Tür `cmd/bedienfeld -> internal/fensterio`.
  Native Pflichtereignisse NavigationStarting, FrameNavigationStarting, NewWindowRequested, DownloadStarting,
  WebMessageReceived mit Quelle, PermissionRequested (Deny), ProcessFailed; fehlt eine Schnittstelle, öffnet das
  Fenster nicht. Nur `.html`-Seiten, externe https-Links nur nach nativem Ja-Dialog, native Testleiste,
  Benutzerdatenverzeichnis `webview\<app>` mit privater DACL. Der Läufer legt die Apps beim Sync ab
  (Logcode 10 bei Fehlern). Native Sonden je Ereignis (Opt-in), Brücken-API in der README.

- K6b-1 (JanuaPort/januaport#1048, Hyperfokus #1313 B2), fensterloser Teil des PC-Fensters, ohne
  Fenster und ohne Release. **Windows spricht Vertrag 5** (Header und JSON; Vertrag 4 plus
  `apps:[{name,commit,path,mode?}]`, optionaler Modus seit #1321); der Läufer braucht einen Kern mit K6a, ältere Caches (v1, v3, v4)
  liefern beim Upgrade nur die Sequenz. `apps` wird streng gelesen (Name, SHA-256-Commit,
  Pfad `apps/<name>`, sortiert), unter v1–v4 abgewiesen. Goldens des Kerns als
  `contract/golden-v5/` gespiegelt, alle bestehenden Goldens bytegleich.
- App-Paket: `AppStore` holt, prüft (Git-IDs, SHA-1DC/SHA-256, apphost-Regeln als markierte Kopie
  `copied_apphost.go`), legt privat unter `apps\<name>\<commit>\` ab und versiegelt; das Siegel
  wird vor jedem Öffnen geprüft. Das CSP-Literal setzt der Läufer beim Ablegen selbst als erstes
  Element in jedes `<head>` ein (vor dem Siegel); eigene CSP-Meta oder kein sauberes `<head>` wird
  abgewiesen, `Open` prüft das führende Literal; geprüft wird zuletzt mit dem HTML-Parser (SEC-R4 F1); davor steht die Zeichensatz-Meta, ESC/NUL/ungültiges UTF-8 wird abgewiesen (F4). Die apphost-CSP wird nicht übernommen.
- App-Token (`POST apps/{name}/token`) nur im RAM, bei 401 einmal neu geholt; gedruckt wird es nie.
- `internal/fenster` (reines Go, Import-Wächter): exaktes CSP-Literal, `NavigationAllowed` (nur `.html`-Seiten, SEC-R4 F2),
  `MessageAllowed`, `Settings()`-Sollliste, strikter Umschlag (256 KiB) und die Brücke mit
  `status`, `anhalten` (lokal, genau zwei Pipe-Operationen), `werkzeuge`, `werkzeug`;
  Antworten nur mit festen Codes, nie mit einem Träger. `internal/fensterio` hängt Gateway
  und Pipe-Wrapper an. Mutationen: `probe/k6b_mutations.py`. SEC-R4 F3: Tests für Träger in Escapes und
  Schlüsseln, nur `tools/list`/`tools/call`, nie zwei Träger, App-Token nur an `mcp`, Antwort-ID, Widerruf.

## 0.4.0 — 2026-11-04 (JanuaPort/januaport#1240)

- L6: gemeinsame Installation von Läufer und Bedienfeld aus demselben Ordner;
  zweite Anmelde-Aufgabe mit HKCU-Run-Rückfall, Bedienfeld ohne Argumente.
  Fehlende Bedienfeld-Exe: E1 ohne Registrierung; Fehler nehmen Autostartänderungen
  zurück. Uninstall entfernt beide Einträge und beendet das eigene Bedienfeld;
  Halt und übrige DPAPI-Dateien bleiben erhalten.
- Release baut und signiert beide Exe, prüft beide mit signtool und bindet beide
  in SHA256SUMS/Provenance. Installtest prüft beide Autostartwege und Argumentfreiheit;
  Invariante 19, Negativtests und L6-Mutationen ergänzt. G-L3 vor Geräte-Rollout:
  native Opt-in-Proben und Bedienfeld-Prozesssonde auf dem Testgerät PASS ohne SKIP.
- L6 SEC-R4 F1: Installtest hält die RunLevel-Prüfung mit eigenem Fall und Mutante fest;
  README nennt `install` nach dem Exe-Tausch (H3).
- L5 SEC-R4 F1: keine Endaufnahme nach lokalem Anhalten. L2-Haltzustand
  unmittelbar davor unter `e.mu` geprüft, Aufnahme/Upload außerhalb der Sperre;
  nach Wandzeitablauf bleibt die Endaufnahme erhalten. Regression und Mutationen
  für Halt/Wandzeit sowie H2: isolierte Bindung des Laufpins an die Testfreigabe.

- `jnpt`-Helfer (#1240 L5) neben `januaport`: lokale Rückfragen, letztes
  JSON-Ergebnis bis 64 KiB nur für Testaufträge, `None` ohne `result`-Feld.
  Sämtliche Grenzen und Testfreigaben am Go-Läufer, auch für rohe Rahmen (L3-2).
- Go-GDI-Aufnahme des primären Bildschirms nur mit signiertem `test_device`
  und Geräte-Testpin samt Jobbindung; PNG bis 4 MiB, fünf Versuche einschließlich
  automatischer Endaufnahme. Linux-Stub, Sperrbildschirm-Grenze dokumentiert.
  Tests mit gezähltem Fake-Aufnehmer und echtem HTTP-Adapter, Python-Proben und
  Mutationen. Native GDI/H3 lokal nur kompiliert, keine Aufnahme/GUI gestartet.
- Bedienfeld-Prozesssonde: `CompareObjectHandles` aus `kernelbase.dll`,
  explizite Verfügbarkeitsprüfung und begründeter Skip statt Panic.
  Produktive DLL-/Proc-Auflösung ebenfalls ohne Panic; fehlende API hält
  das Modell in Störung und sperrt die Verbindung. Bei fehlenden grundlegenden
  Tray-APIs ist keine Anzeige möglich. Negative Loader-Tests und Mutationen.
- Natives Bedienfeld (#1240 L4): Windows-GUI-Exe ohne CGO, Tray mit
  Zustand/Pause/Weiter/Anhalten/Fortsetzen/Setups/Testanzeige und lokalem Beenden.
  Reines Panel-Modell, getrennter Pipe-I/O-Adapter, UI-Thread per PostMessage.
  Dauerhafte Störung mit festem Ausweichtext bis erneuter Serverprüfung und
  gültigem Zustand; Verbindung ausschließlich über die L3-Clientbibliothek.
- Rückfragen ohne Fokusraub, erst nach Klick; Frist/Entfernung/Anhalten schließen
  ohne Antwort. H4: Pflicht-Titel aus Manifest-Pin (v4: Rückfall Pin-Name),
  Go-Prüfung roher Skript-Rahmen und höchstens eine offene Frage je Lauf.
  Pflicht-Bool `braucht_eingabe` aus verifiziertem Setup-Manifest ermöglicht den
  genauen Hinweis; Schema-Golden ergänzt. L4 selbst änderte den Python-Helfer nicht.
- Fokus- und transitive Import-Wächter (benannte Ausnahmeliste leer), Modell-,
  Adapter- und Mutationstests, native Prozesssonde im bestehenden Windows-Job.
  Kein Install-/Release-Umbau/lokaler GUI-Start; native Nachweise durch CI/GATE.

- Windows-Pipe-Sonden (#1240 L3): Instanzanlage mit geprüftem Standardtoken
  und echter zweiter Serverinstanz statt bloßem Client-Open; Besitzer- und
  Rechte-Gegenproben. Kindsonden überspringen unbenannte/unlesbare Endpunkte,
  behalten verpflichtende Erkennungskontrollen und getrennte Mutationen für
  Go- und Python-Kind. Kurzer Pfad für die eingebettete Python-Testlaufzeit.
  Produktions-DACL und Handle-Vererbung unverändert.
- H1-Positivkontrolle: direkte Benutzer-ACE, ausdrückliches Medium-NWNR und
  Deskriptoren für beide Instanzanlagen, einschließlich Besitzer/Gruppe der
  zweiten Instanz. Beide Instanzen entstehen jetzt im selben nicht erhöhten
  Hilfsprozess (`CreateProcessAsUserW`), statt die erste im erhöhten CI-Prozess
  anzulegen. Primäres Kind-Token wird vor der Pipe-Anlage geprüft; Restricting-
  SIDs müssen in Quelle, gefiltertem Token und Kind fehlen. Eigener Negativtest
  mit echter Restricting-SID und Mutationen für Kind-Token und Kind-DACL.
  Die Negativprobe gegen die Produktions-DACL des Elternprozesses bleibt erhalten.
- Die beiden H1-Hilfsprozess-Proben und ihre nativen Mutationen sind Opt-in
  über `JNPT_NATIVE_TOKEN_PROBES=1` in einer interaktiven Sitzung. Ohne Opt-in
  fester Skip-Hinweis, mit Opt-in bleiben Startfehler rot. Die Negativprobe
  gegen die Produktions-DACL und die übrigen Pipe-Sicherheitsprüfungen bleiben
  unabhängig davon; keine Änderung von Window-Station- oder Desktop-ACLs.
- Lokale Windows-Pipe zwischen Läufer und künftigem Bedienfeld (#1240 L3):
  geschlossenes JSON-Schema mit 4-KiB-Rahmen und eigenem Golden, genau ein
  benannter Listener. B1/B2, ausdrückliches Medium-Label mit No-Read-Up und
  No-Write-Up (L3-1), schmale Client-Rechte ohne Instanzrecht (H1), Remote-
  Abweisung und kein Ausweichen bei belegtem Namen (`9 1`).
- Clientbibliothek prüft Server-PID, Bildpfad, Benutzer-SID (H2) und gleiches
  Authenticode-Herausgebermerkmal; Server prüft Client-Bildpfad. A1 bleibt:
  ACL schützt nicht gegen den WebView2-Hauptprozess derselben Person.
- Setup-Zulassung am Läufer in Go (L3-2): nur verifizierte Manifest-Setups
  ohne freie Eingabe, bei Online-Beobachtung und freiem Platz; Halt/Pause
  sperren. Reservierung über HTTP und Spawn, keine Offline-Setup-Warteschlange.
  Pipe-Haltbefehle verwenden L2; interne Rückfragen samt Frist/Antwort für L5.
- Rohe Rahmen, Kanarien-Credential, Hygiene und Mutationsproben; native
  Windows-Sonden für DACL/IL, Squatting, Prozessidentität und H3 (kein
  Pipe-Handle/-Name im Kind, auch echtes Python). Native Ausführung durch
  Windows-CI. L3 selbst enthielt kein Bedienfeld/Tray und keinen Python-Helfer,
  Install- oder Release-Umbau; das Bedienfeld folgt oben unter L4.
- Lokaler Halt im Windows-Engine (#1240 L2): atomare DPAPI-Datei vor dem
  ersten Takt; fehlend bedeutet arbeitet, unlesbar/ungültig angehalten plus
  lokale Störung (`8 1`). Anhalten beendet den Job-Baum auch offline mit
  `cancelled`; Halt und Spawn verwenden dieselbe Sperre (L2-1/L2-2, B6).
- Pause für 15/60 Minuten oder bis Weiter lässt laufende Arbeit enden und
  sperrt Slots/Claims/Testaufträge. Fortsetzen ohne Nachholen und ohne Umgehen
  der Startprüfungen (B3); Heartbeat bleibt bereit. Interne Go-Steuerung,
  seit L3 zusätzlich über die lokale Pipe erreichbar.
- Letzte Halt-Meldung koalesziert nachliefern, höchstens sechs Versuche pro
  Minute, auch über Neustarts. Race-/Adaptertests und Mutationsproben;
  native Windows-Sonde für Anhalten samt Enkelprozess (Windows-CI).

## 0.3.0 — 2026-11-03

- Testgeräte synchronisieren wieder (#1298): `test_device` wird in jeder
  unterstützten Manifestfassung angenommen; Signaturprüfung bleibt verbindlich.
- Windows spricht Vertrag 4 in Header und JSON, Linux-Server weiter Vertrag 2.
  Strikte Setup-/Frei-/Pinfrist-Typen; `apps` und Beschriftungen über 40 Zeichen
  werden abgewiesen. D0-Modul und Goldens v1/v2 bleiben unverändert.
- Adapter für Setup-Start (Manifestsequenz, zufällige Nonce), Halt-Meldung,
  Testresultate und PNG-Upload. Beide Testwege prüfen signierte Freigabe und
  Geräte-Testpin; der normale Ergebnisweg weist `result` ab.
- K8: Pinfrist vor Gerätefrist, persistente DPAPI-Uhrmarke gegen Uhr-Rücksprung,
  fester Logcode `7 1` und markierte Offline-Nachmeldung. Kern-Goldens gespiegelt,
  Adapter-/Negativtests mit Mutationsproben.
- L1 enthält keine Halt-Steuerung, Pipe, Bedienfeld oder Bildschirmaufnahme.

## 0.2.0 — 2026-10-30

**Setzt einen Kern ab 0.89.0 voraus.** Ältere Kerne lehnen `refused/idle` ab; der Läufer
verwirft solche Ergebnisse nach zehnmal HTTP 400 in Folge mit Logzeile. Skripte bekommen
ein eigenes TEMP je Lauf, das nach dem Lauf gelöscht wird.

- Ablehnungsklasse `refused/idle`: fehlt bei passendem Konto und aktiver Sitzung nur
  der Leerlauf der Startregel, meldet der Läufer `idle` statt `account`, vor jedem
  Start (JanuaPort/januaport#1245 L). **Release-Hinweis: setzt einen Kern mit
  #1245 K voraus** (er nimmt `idle` an). Ein älterer Kern antwortet 400.
- Ein vom Kern zehnmal in Folge mit HTTP 400 abgewiesenes Ergebnis blockiert den
  Rückstau nicht mehr: Es wird gezählt verworfen (Verlustzähler, Logzeile `5 <n>`).
  Bisher blieb es dauerhaft an erster Stelle des Journals liegen (betrifft auch die
  offenen K1-Klassen `refused/secret` und `limit/wall`).
- Privates TEMP je Lauf: frisches Verzeichnis mit DACL des Läufer-Ordners unter
  `%LOCALAPPDATA%\JanuaPort\desktop-runner\tmp\<Lauf-ID>\` als `TEMP`, `TMP` und
  Arbeitsverzeichnis statt `envs\…\runtime`; nach dem Job-Teardown gelöscht, Rest
  räumt der Start-Besen, ohne Junctions oder Symlinks zu betreten. Die Kind-Umgebung
  bleibt ohne `LOCALAPPDATA`/`USERPROFILE`/`APPDATA`. Behebt, dass Skripte ohne TEMP
  in die geprüfte Umgebung schrieben und der nächste Lauf mit `refused/hash` endete
  (Befund 6).
- Widerruf löscht den Zustand mit demselben link-sicheren Löscher (kein `os.RemoveAll`),
  damit eine vom Skript in `tmp\` angelegte Junction nie betreten wird (SEC R1).

- Manueller Installationstest des signierten Windows-Releases in einem frischen
  Standardkonto, mit SHA-256, Authenticode/Herausgeber und GitHub-Provenance,
  Showcase-Kopplung, Installation, fünf Minuten Anlagenkontakt und Deinstallation
  einschließlich Prüfung beider Autostartwege (#1233).
- Offline-Adaptertests und isolierte Mutationsproben für die Testsperren;
  separate Provenance-Negativprobe samt Mutation mit echten Release-Assets und `gh`;
  Dokumentation der Grenzen: Windows-Code nur per argv, kein zuverlässig lokal
  abrufbarer Auftragsabschluss, WTS/Kontobindung auf Hosted-CI und
  `cancelled` beim Admin-Abbruch gegenüber `interrupted` beim Wiederanlauf.

## 0.1.0 — 2026-10-28

Erstes Release: `desktop-runner.exe` für Windows amd64, Authenticode-signiert
(JanuaPort/januaport#1163 D4). Der Linux-Server-Modus ist im Code, wird aber nicht als
Artefakt ausgeliefert; sein Release braucht den Live-Beleg mit rootless Docker (#1195).

- Fester Container-ENTRYPOINT `/bin/sh`, auch bei eigenem Image-ENTRYPOINT;
  Swap-Limit gleich RAM-Limit und Anleitung zur Lesbarkeit von Geheimnissen
  für UID 65532 einschließlich rootless Sub-UID/Sub-GID-Beispiel
  (JanuaPort/januaport#1195).

- Linux-Server-Modus mit Vertrag 2 und signierten Container-Pins
  (JanuaPort/januaport#1195); Windows und Vertrag-1-Goldens bleiben unverändert.
- Docker-CLI über eine testbare Naht, feste Sandbox-Argumente, Digestvergleich,
  tmpfs-Token über privaten stdin, read-only Betreiber-Geheimnisse und Rootless-Meldung.
- Linux-Dateispeicher 0600/0700 mit HMAC-Integrität, bisherige Journaldeckel,
  Abbruch-/Wandzeit-Bereinigung und Wiederanlauf als interrupted.
- Gehärtete systemd-Vorlage, verpflichtende echte Docker-Proben in Linux-CI
  und reproduzierbare Mutationsproben.
- K1 muss noch `refused/secret` und `limit/wall` im Ergebnisadapter akzeptieren.
  Release-Pakete, Signierung, C3, Objekt-URLs und cosign sind nicht enthalten.
