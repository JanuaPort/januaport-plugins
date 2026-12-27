# Desktop-Läufer

Windows/amd64-Client und Linux-Server-Läufer für JanuaPort, Go ohne CGO.
Der Server-Modus unterstützt Container-Pins und Sandbox-Skripte (JanuaPort/januaport#1195, #2065).
Implementiert und mit Fake-Kern, Linux-Race-Tests und nativen Windows-Sonden
geprüft. Signiertes Windows-Release: `desktop-runner-v0.1.0` (#1163 D4).
Gemeinsame Live-Abnahme mit der Anlage steht aus.
Maßgeblich ist der [Draht-Vertrag](contract/README.md): historischer v1-D0-Vertrag und v7 mit Rückfall auf v6 für Linux-Server. Windows spricht ab 0.3.0
**Vertrag 4**, mit K6b-1 (Fenster-Teil des PC-Fensters, JanuaPort/januaport#1048, noch ohne Release)
**Vertrag 5** in Header und JSON; er braucht einen Kern mit K6a. Das D0-Modul und die alten Goldens bleiben eingefroren.

## Vertrag 4 und Testaufträge

0.3.0 behebt #1298: Signierte Manifeste mit `test_device:true` werden in allen
unterstützten Fassungen (v1 bis v5) angenommen. Der aktuelle Windows-Sync
verlangt Vertrag 5 (Vertrag 4 plus `apps`); ältere verifizierte Caches (v1, v3, v4)
liefern beim Upgrade nur die Sequenz für den neuen Sync. Der Parser bleibt strikt:
`apps` ist unter v1–v4 gesperrt und unter v5 Pflicht, Setup-Beschriftungen haben
höchstens 40 Unicode-Zeichen.
`apps[].mode` ist optional: nur `a`, `b` oder leer; andere Werte sind Manifestfehler.
Vertrag 5 bleibt unverändert. Der Modus steuert ausschließlich die native Anzeige.
`pins[].setups` enthält feste Eingabe und `frei`-Felddefinitionen;
`pins[].grace_hours` überschreibt die Gerätefrist.

Die HTTP-Adapter bieten Setup-Start mit Manifestsequenz und zufälliger Nonce,
`POST /halt`, Test-`result` und PNG-Upload unter `jobs/{id}/screenshot`.
Ein Testauftrag verlangt signiertes `test_device:true` **und**
`test_<erste 8 Zeichen der Geräte-ID>` als Pin, gebunden an den verifizierten Job.
Normale Ergebnisse dürfen kein `result` tragen; Screenshots gehen nur für
Testaufträge an die Anlage. Testresultate: JSON bis 64 KiB, PNG bis 4 MiB.
Die signierte Jobfreigabe wird für späteres Ergebnis-Replay separat mit DPAPI
gespeichert und vor dem Senden erneut geprüft. Der Kern begrenzt Bilder auf fünf
und auf laufende Tests beziehungsweise zwei Minuten nach deren Ende.

Der Werkzeugaufruf des Laufs (`mcp` mit Lauf-Token) schickt `Accept: application/json, text/event-stream`
und liest die SSE-Antwort des Kerns (go-sdk stateless, `Cache-Control: no-cache, no-transform`); die
Geräte-Token-Wege und der App-Zweig bleiben bei `application/json` mit `no-store` (#1340).

L1 enthält Adapter und K8; L2 ergänzt den lokalen Halt im Engine.
L3 ergänzt Pipe und Setup-Zulassung, L4 das native Bedienfeld.
L5 ergänzt den `jnpt`-Helfer und die Go-seitig freigegebene Bildschirmaufnahme.
Unveränderte Kernreferenzen mit SHA-256:
[golden-v3](internal/client/testdata/golden-v3/README.md).

Grenzen des geprüften Kernstands: Bei einem noch unbekannten Lauf weist die
Nachmelderoute Slots außerhalb der historischen Frist und Werkzeugläufe ab,
auch bei `refused/offline`. Die markierte Meldung erreicht dann den Offline-Zähler
nicht; es gilt die bestehende gezählte Verwerfung nach zehn HTTP-400-Antworten.
Auch `result:null` wird vom geprüften Kernstand abgewiesen. L5 lässt bei
`jnpt.ergebnis(None)` das Feld vollständig weg (Kern-Folgeänderung #1300).

## PC-Fenster, Teil 1: Vertrag 5 und fensterlose Logik (K6b-1, ohne Release)

JanuaPort/januaport#1048 (Hyperfokus #1313 B2). Dieser Stand enthält **kein Fenster**:
keinen WebView2-Adapter, keine Änderung am Bedienfeld, kein Release. Er legt die
prüfbare Grundlage, die K6b-2 an das Fenster hängt. Es gibt keinen lokalen Fensterbeleg.

- **Vertrag 5:** Windows sendet Header und `contract: 5` (siehe [contract/README.md](contract/README.md),
  Spiegel `contract/golden-v5/`). Ein Kern ohne K6a lehnt den Läufer ab; Update-Reihenfolge
  wie bisher zuerst Kern, dann Läufer.
- **App-Paket:** `AppStore` holt das Paket (`packages/{commit}?path=apps/<name>`, Quelle
  Speicher), prüft es vollständig (Git-IDs, SHA-1DC/SHA-256, Objektmenge, Namen, Modus
  100644) und danach die apphost-Regeln als markierte Kopie (`copied_apphost.go`:
  MIME-Liste, [Geheimnisregeln](../script-runner/internal/apphost/secretrules.go) mit Wortgrenzen und Mindestlängen, kein aktives Markup).
  Zusätzlich nimmt der Läufer Bilder an (#1726, `appbilder.go`): Endung genau
  `.png`, `.jpg` oder `.jpeg`, Inhalt beginnt mit der PNG- bzw. JPEG-Signatur (wie `appmanifest.ImageType` im Kern), höchstens
  512 KiB je Bild; jede Abweichung weist das ganze Paket ab (`refused/hash`). Header `X-Jnpt-Desktop-App-Bilder: 1` auf jedem
  Geräte-Request (Vertrag 5) sagt dem Kern, dass dieser Läufer das kann; Läufer bis 0.6.x senden ihn nicht. Das CSP-Literal `fenster.CSP` setzt der Läufer
  selbst als erstes Element in jedes `<head>` ein und versiegelt danach (davor `<meta charset="utf-8">`, SEC-R4 F4); HTML mit eigener CSP-Meta oder
  ohne sauberes `<head>` wird abgewiesen, `Open` prüft das führende Literal erneut. Die apphost-CSP wird
  nicht übernommen. Ablage privat unter `<Zustand>\apps\<name>\<commit>\`, Siegel (Pfad,
  Größe, SHA-256) im verschlüsselten Zustand, Prüfung vor **jedem** Öffnen, nie stilles
  Reparieren. Widerruf löscht Ablage und Siegel mit dem Zustand. Entzug einzelner Apps: siehe „App-Entzug“.
- **App-Token:** `POST apps/{name}/token`, nur im RAM (`fensterio.Gateway`), in Modus a bei 401 genau
  einmal neu geholt. Modus b verlangt den nativen Anmeldeweg unten. Das Token hat keinen Getter und druckt sich nie.
- **Fenster-Policy (`internal/fenster`, reines Go):** exaktes CSP-Literal,
  `NavigationAllowed` (nur `.html`-Seiten auf `https://app-<name>-pc.jnpt.invalid`, Einstieg `/index.html`, kein Port/Userinfo/
  Großschreibung/Schema-Tricks), `MessageAllowed` (oberster Rahmen, eigene Origin, vier
  Befehle), `Settings()` (nur Skript und Webnachrichten an), Umschlag `{id, befehl, args}`
  (höchstens 256 KiB, strikt) und die Brücke: `status`, `anhalten`, `folgelauf` (lokal, genau drei
  Pipe-Operationen), `werkzeuge` (tools/list), `werkzeug` (tools/call). Antworten tragen
  nur feste Codes (`abgelehnt`, `antwort_ungueltig`, `args`, `befehl`, `fehler`,
  `nicht_angemeldet`, `nicht_erreichbar`, `umschlag`, `zu_gross`, `zu_viele`) und nie
  einen Träger; Ergebnisse mit Token-Muster werden verworfen.

Der Fensterteil folgt im nächsten Abschnitt (K6b-2). Mutationen: `probe/k6b_mutations.py` (Container mit Go und Python).

## Persönliche Anmeldung am PC (K6c P3, noch ohne VM-Beleg)

Die Anmeldeleiste erscheint in Modus b. In Modus a erscheinen weder Anmeldeleiste
noch Anmelde-/Abmeldeknopf oder Anmeldemeldung. Fehlt `apps[].mode` oder ist es leer
(älterer Kern), erscheint die Leiste wie bisher. Ein neuer geprüfter Manifeststand
aktualisiert auch offene Fenster beim nächsten Abgleich. Rechte, `/token`, Login-Fluss
und alle Sperren aus K6b-2/K6c bleiben unverändert; der Modus ist Bedienhilfe. Eine Ausnahme: Wechselt eine
offene App von Modus b nach a, vergisst das Fenster die persönliche Sitzung wie beim Personenwechsel (Gateway
sperren, Dokument beenden, Browserdaten löschen, neu laden, #1537) und arbeitet danach mit dem Gerätezweig,
statt dauerhaft „nicht angemeldet“ zu melden. Ein Wechsel von a nach b oder ohne Änderung des Modus tut das nicht.

Die Leiste zeigt anfangs „Bitte mit dem eigenen Konto anmelden.“ auch nach dem
ersten `Login.Pump`. `NewLogin` und die native Control-Anlage verwenden dafür
`anmeldung.Message("start")`. Nach Abmelden bleibt die Meldung „Abgemeldet.“.

Bei `nicht_angemeldet` in einer Modus-b-App startet **Anmelden** in der nativen
Leiste den Systembrowser. Dort das eigene Konto wählen und die Bestätigungsseite
prüfen. Danach zum App-Fenster zurückkehren. Die Leiste zeigt das Konto; Fehler
erscheinen als feste Meldung. Die Anmeldung läuft höchstens fünf Minuten. Ein
neuer Versuch braucht einen erneuten Klick. **Abmelden** vergisst die Sitzung
lokal und löscht die Browserdaten der App; dafür gibt es keine Kern-Logout-Route.
Die Systembrowser-Anmeldung beim IdP bleibt bestehen.

Voraussetzung: Kern mit Vertrag 5/P2 und `JNPT_APPS_LISTEN`. `/token` meldet für
Modus b `409 person_required`. `/login` und `/session` laufen ausschließlich über
den Gerätekanal. Der PC hält kein JWT und keinen Refresh-Token. Nach Ablauf ist
ein neuer Browser-Login erforderlich. Sobald ein Aufruf die persönliche Sitzung
als nicht angemeldet zurückweist, verschwinden Kontoname und „Angemeldet“ aus der
nativen Leiste. Ein vorübergehender Netzfehler meldet die Person nicht ab.
Keine Anmeldung durch App-JavaScript.

Personenwechsel werden ausschließlich über `person_gewechselt` erkannt, im
Zweifel true. Gleiche Namen sind kein Gleichheitsbeweis. Bei derselben weiterhin
angemeldeten Person bleiben Seite und Eingaben; ohne lokale Anmeldung wird auch
bei `person_gewechselt=false` neu geladen; bei Wechsel und Abmelden wird das alte Dokument
beendet, Browserdaten werden über ClearBrowsingDataAll gelöscht und die App
neu geladen. Eine gescheiterte Bereinigung schließt das App-Fenster. Auch beim
Öffnen werden alte Profildaten vor der ersten App-Seite gelöscht, auch in Modus a:
Eine App am PC behält keine lokalen Daten über das Öffnen hinaus. Anzeigenamen
(maximal 128 Unicode-Zeichen, ohne Steuer-/Formatzeichen) gehören nur in die
native Leiste, nie in Log oder Brücke. Träger bleiben im RAM.

Genau ein kurzlebiger IPv4-Listener auf `127.0.0.1:<zufälliger Port>` im
Bedienfeld: nur ab Klick bis zum ersten passenden Rückruf oder fünf Minuten.
Falscher Host/State liefert 400 und verbraucht nichts. Rücksprungfehler sind
`kein_zugriff`, `platz_gesperrt`, `abgebrochen`, jeweils ohne Code/freien Text.
Nur `403 kein_zugriff` beim anschließenden `/session`-Tausch wird als Zeitablauf
angezeigt: Der Einmalcode kann während der Bestätigung ablaufen. Die
Zugriffsmeldung aus dem Callback bleibt unverändert.
Die Authorize-URL wird als HTTPS ohne Userinfo geprüft und über ShellExecuteW
geöffnet. Netzwerk und Brücke laufen außerhalb des UI-Threads; Halt bleibt
bedienbar. Die Pipe und die Wächter für panel/panelio/pipe bleiben unverändert.
Die WebView behält ihre Netzsperre einschließlich WebRTC; Service Worker umgehen
den Ressourcenfilter, dort trägt allein die Sperre im Browserprozess.

Loopback belegt nur den Browserrechner, nicht den Besitzer des Ports.
Weitergereichte Links/Codes und Mehrbenutzer-Rechner (auch ungekoppelte) bleiben
Sicherheitsgrenzen. Das Audit belegt das Konto, nicht den Menschen am Platz.
IdP-Sperren und Gruppenentzug wirken erst bei JWT-Ablauf. Keycloak und der
HTTPS→Loopback-Sprung wurden hier nicht live geprüft.

BOX fährt zusätzlich `TestWindowsWebViewAnmeldeleisteNachModus`, `TestWindowsWebViewPersonenwechselUndAbmelden` und `TestWindowsWebViewAnmeldeknopf` mit
`JNPT_NATIVE_WEBVIEW_PROBE=1`, interaktiver Sitzung und `-test.timeout 20m`:
Persistenzkontrolle, gleiche Namen, localStorage/sessionStorage/IndexedDB/Service
Worker nach Wechsel und Abmelden. Hier nur cross-kompiliert, keine GUI gestartet.
Die bestehenden WebRTC-, Netz- und Prozessbaumsonden bleiben Pflicht.
Go-HTTP-Tests `TestLoopback*` und `TestLoginVomKnopfBisSessionAmAdapter` öffnen
keinen Browser. Mutationen: `python probe/k6c_mutations.py` mit `k6cp3-test`
(anderer eigener Container über `JNPT_MUTATION_CONTAINER`, für #1321 `j1321p-mode`).
`leiste-immer` prüft ausschließlich das echte Surface-Layout ohne GUI;
`app-mode-ungueltig` entfernt die Feldprüfung am HTTP-/Manifestadapter.
`leistentext-start` entfernt die Startmeldung aus `NewLogin`; der Regressionstest
`TestLoginStartmeldungBleibtNachPumpUndAbmelden` wird rot (lokal ohne GUI/Container).
Das lokale Adapter-Golden ergänzt den bytegleichen P2-Kernspiegel aus ea50aa7a:
`contract/golden-v5/contract5_login_routes.json`, geprüft durch `TestGoldenV5AusKern` und `SHA256SUMS`.
Der Manifestspiegel enthält ab #1321 `mode` (SHA-256
`7cfb70018cb3265f39245b43de2e0c64f2859b8be366c4b34509454058656ae6`);
ein Manifest ohne das Feld bleibt ausdrücklich getestet.

## PC-Fenster, Teil 2: App-Fenster im Bedienfeld (K6b-2, ohne Release)

JanuaPort/januaport#1048. Das Bedienfeld zeigt zugewiesene PC-Apps in einem eigenen Fenster mit WebView2.
Voraussetzung auf dem PC: die **WebView2-Runtime** (Evergreen) und ein Kern mit K6a. Fehlt sie oder eine
nötige Schnittstelle, öffnet das Fenster nicht und das Bedienfeld meldet das nativ; es gibt keinen Weg ohne die Sperren.

- **Menü:** je zugewiesener App ein Eintrag „App öffnen: <name>“ (aus dem vom Läufer geprüften Manifest).
  Die Apps legt der Läufer beim Sync ab; das Bedienfeld liest nur (`client.Reader`), schreibt nie in den
  Zustand und löscht bei einem Widerruf nichts. Das Gerätetoken wird erst beim Öffnen einer App gelesen,
  steht nie in Umgebung, Kommandozeile oder Benutzerdatenverzeichnis und läuft nie über die Pipe.
- **Blockiert nie den Halt:** Gateway, Brücke und Pipe-Gespräch laufen in Goroutinen, nie auf dem
  UI-Thread. Ein hängendes Gateway hält Anhalten nicht auf, ein WebView2-Absturz schließt nur das Fenster.
- **Native Sperren** (Pflicht, sonst öffnet das Fenster nicht): NavigationStarting/FrameNavigationStarting
  (nur `.html`-Seiten der eigenen App; Abbruch der Navigation, auch Redirect und meta refresh; die Anfrage selbst sperren Ressourcenfilter und Netzsperre),
  NewWindowRequested (nie ein Fenster), DownloadStarting (Abbruch), WebMessageReceived mit Quelle,
  PermissionRequested (Deny), ProcessFailed. Externe `https`-Links öffnen nur nach einem nativen
  Ja-Dialog mit Host und den Längen von Pfad und Abfrage im Standardbrowser (ab 128 Zeichen mit Hinweis). „Öffnen“ wirkt
  erst kurz nach dem Anzeigen; nach dem Schließen erscheint 2 s lang keine neue Linkfrage. Auf Testgeräten zeigt eine native Leiste „Test – Testgerät“.
- **Benutzerdatenverzeichnis:** `%LOCALAPPDATA%\JanuaPort\desktop-runner\webview\<app>` mit privater DACL;
  der Widerruf des Läufers und der Entzug der App (siehe „App-Entzug“) löschen es, ohne Verweisen zu folgen.
- **Restgrenzen:** Die ACL der Pipe schützt nicht gegen den WebView2-Hauptprozess (gleiches Konto, mittlere
  Stufe). Die Bibliothek spiegelt jede Seitennachricht an die Seite zurück. Alte App-Fassungen unter
  `apps\` bleiben liegen. Die nativen Ereignisse sind erst durch die Sonden auf dem Testgerät belegt
  (`internal/fensterio/webview_native_windows_test.go`).

### App-Entzug (#1342)

Nach jedem erfolgreich geprüften Manifest-Abgleich und danach im Takt des Heartbeats (alle 60 s, lokal, ohne
Netz und ohne neue Sequenz) räumt der Läufer Apps ab, die nicht mehr im zuletzt geprüften, gespeicherten Manifest
stehen:
`apps\<name>`, `webview\<name>` (das WebView-Profil) und das App-Siegel. Er zählt die Ordner lokal auf und
löscht nur Einträge mit gültigem App-Namen; andere Einträge bleiben unberührt, Symlinks und Junctions werden nur als
Verweis entfernt, nie verfolgt. Ist das gespeicherte Manifest leer oder nicht prüfbar, löscht er nichts. Ist ein Ordner
gesperrt (Fenster oder WebView2-Prozess noch offen, typisch direkt nach dem Entzug, weil das Bedienfeld das Fenster
erst danach schließt), bleibt er liegen und der nächste Takt versucht es erneut; im Log steht nur beim ersten
Fehlschlag der feste Code `10 2`. Kommt die App zurück, lädt der Läufer sie neu und das Profil beginnt
leer (Anmeldung neu). Das Manifest entscheidet auch bei einer gestoppten App, die kurz fehlt. Nicht betroffen sind
alte Commits einer weiter zugewiesenen App und der Widerruf des Geräts (der löscht weiter den gesamten Zustand).

### Aufräumen alter Umgebungen (#1537)

Jeder Pin-Commit legt unter `envs\<key>` die versiegelte Umgebung, unter `packages\<key>` das geprüfte Paket und
als `env-<key>` das Siegel ab (`<key>` = Commit und Pfad-Hash). Am Ende jedes erfolgreich geprüften Manifest-Abgleichs
löscht der Läufer alle drei, deren Schlüssel zu keinem Pin des neuen Manifests gehört; so wächst die Platte nicht mit
jeder Pin-Version. Wie beim App-Entzug zählt er die Ordner lokal auf, löscht nur Einträge mit gültigem Schlüssel
(`.prepare-*` und Fremdes bleiben), entfernt Symlinks und Junctions nur als Verweis und lässt eine gesperrte Umgebung
liegen (fester Logcode `10 2`, nur beim ersten Fehlschlag in Folge); der nächste Abgleich versucht es erneut. Anders als
beim App-Entzug gibt es keinen Takt, nur den Abgleich selbst (Manifestwechsel, Vorabgleich vor einem geplanten Lauf, Start).
Die Umgebung des gerade laufenden Jobs bleibt immer. Nach einem Fehler, einer abgelehnten Signatur oder offline wird nichts
gelöscht. Die Freigabebindung `test-<job_id>` eines Testauftrags löscht der Läufer, sobald der Kern das Testergebnis
bestätigt hat. Nicht betroffen: `apps\`, der Widerruf (löscht weiter alles) und Siegel von Ergebnissen, die das Journal
verwirft.

### Brücke: Aufruf aus der Seite

```js
// Seite -> Bedienfeld: ein STRING (kein Objekt)
chrome.webview.postMessage(JSON.stringify({ id: "1", befehl: "werkzeuge", args: {} }));

// Bedienfeld -> Seite: e.data ist ein JSON-String. Nachrichten OHNE "ok" ignorieren.
chrome.webview.addEventListener("message", (e) => {
  const m = JSON.parse(e.data);
  if (typeof m !== "object" || m === null || !("ok" in m)) return;
  // { id, ok: true, ergebnis } | { id | null, ok: false, fehler: "<code>" }
});
```

| `befehl` | `args` | `ergebnis` |
|---|---|---|
| `status` | `{}` | `{zustand: "arbeitet" oder "pausiert" oder "angehalten" oder "stoerung", bis?: RFC3339, netz: bool}` |
| `anhalten` | `{}` | `{}` (erst wenn der Läufer „angehalten“ bestätigt) |
| `folgelauf` | `{pin}` | `{bis: RFC3339 UTC}` (Freigabe am Gerät, nur mit Geste, siehe „Folgelauf am Gerät freigeben“) |
| `werkzeuge` | `{}` | Ergebnis von `tools/list` des Gateways, z. B. `{tools: [...]}` |
| `werkzeug` | `{name, arguments}` | Ergebnis von `tools/call`, z. B. `{content: [...], isError?}` |

`id`: String `[A-Za-z0-9_.-]{1,64}`. `name`: `[A-Za-z0-9_.-]{1,128}`, `arguments`: ein Objekt. Höchstens 256 KiB je
Nachricht, keine unbekannten und keine doppelten Schlüssel. `id` ist in der Antwort `null`, wenn der
Umschlag nicht lesbar war. **Feste Fehlercodes:** `abgelehnt`, `antwort_ungueltig`, `args`, `befehl`,
`fehler`, `nicht_angemeldet`, `nicht_erreichbar`, `umschlag`, `zu_gross`, `zu_viele`. Nie ein Fehlertext, nie ein
Token; ein Ergebnis mit Token-Muster wird zu `antwort_ungueltig`. Zeitgrenze 60 s je Befehl (lokal 5 s; der Läufer setzt sie über den Kontext durch, der HTTP-Client hat für diese Befehle keine kürzere Gesamtfrist und wartet höchstens 60 s auf den Antwortkopf), höchstens
8 Gateway- und 4 lokale Aufrufe gleichzeitig (`zu_viele`). Die Seite sendet kein `fetch` ins Netz
(`connect-src 'none'`); alles geht über die Brücke. Der Läufer setzt `<meta charset="utf-8">` und die CSP selbst
ein, Seiten sind nur `https://app-<name mit - statt _>-pc.jnpt.invalid/<pfad>.html` (Einstieg `/index.html`).

### Folgelauf am Gerät freigeben (JanuaPort/januaport#1649 A)

Ein Mensch kann in einer PC-App einen einzelnen nächsten Lauf eines Pins freigeben, ohne dass der Leerlauf der Startregel
abgelaufen sein muss. Gedacht ist es für den Folgelauf nach der eigenen Arbeit am Gerät: Der Mensch sitzt am Rechner, ein
Skript soll sofort danach laufen, obwohl der Rechner „nicht im Leerlauf“ ist. Es ist die zweite Ausnahme neben dem Setup im
Bedienfeld (#1354); sie gilt nur für genau den freigegebenen Pin und höchstens zehn Minuten.

- **App-Manifest:** Das Feld `folgelauf` der `jnpt.app.json` nennt die Pins, die diese App freigeben darf (Liste von Pin-Namen,
  höchstens 32, jeder im Muster `[A-Za-z0-9_.-]{1,128}` ohne `..`). Es ist eine Teilmenge von `skripte`, wie `tasten`. Fehlt das Feld,
  darf die App keinen Pin freigeben. Der Läufer prüft es beim Ablegen des Pakets und legt es im verschlüsselten Siegel ab.
- **Brücke:** `folgelauf` mit `args: {pin}` antwortet `{bis}` (RFC 3339, UTC). Die App steht nicht im Aufruf, sie kommt aus
  der Brücke. Feste Fehlercodes wie bei den anderen Befehlen: `abgelehnt` (der Läufer lehnt ab oder die Geste fehlt) und `args`.
- **Geste:** Das Bedienfeld sendet den Befehl nur, wenn das Fenster der App im Vordergrund ist, die letzte echte Eingabe nach der
  letzten Aktivierung des Fensters lag und höchstens drei Sekunden alt ist. Fehlt dem Bedienfeld die Quelle, ist die Geste nie scharf.
- **Pipe:** `folgelauf{app,pin}` und `folgelauf_weg{}` (Client → Läufer), optional `zustand.folgelauf{app,pin,bis}` (Läufer → Client).
  Der Läufer prüft die Bedingungen selbst und antwortet mit `fehler{abgewiesen}`, wenn eine fehlt: Fähigkeit des Kerns
  (Gerätekonfiguration `folgelauf: true`; der Kern meldet sie ab 0.113.1 nur, wenn der Request `X-Jnpt-Desktop-Folgelauf: 1` trägt, den der Windows-Läufer ab 0.6.1 immer sendet), kein Halt, keine Pause, kein eigener Lauf (und drei Sekunden danach nicht), aktive und
  nicht gesperrte Sitzung des erwarteten Kontos, Eingabe höchstens drei Sekunden alt, App im geprüften Manifest, Pin im Feld
  `folgelauf`. Eine neue Freigabe ersetzt die alte.
- **Lebensdauer:** nur im Arbeitsspeicher, zehn Minuten. Sie endet bei Ablauf, bei `folgelauf_weg`, Halt, Pause, Entkoppeln oder
  Widerruf, App-Entzug, Sitzungssperre, Benutzerwechsel und bei der Abholung (einmalig).
- **Abholen:** Solange eine Freigabe gilt und dem Gerät nur der Leerlauf fehlt, sendet der Läufer den Claim mit Körper
  `{"folgelauf":{"app","pin","seit"}}`; `seit` ist die Scharfschaltzeit nach Läuferuhr. Ohne Freigabe ist der Claim unverändert (kein
  Körper). Der Kern antwortet 400 `folgelauf_ungueltig`, wenn er die Freigabe nicht gelten lässt: kein Neuversuch, die Freigabe verfällt
  (Logcode `11 1`). Der Läufer startet nur den freigegebenen Pin; jeder andere endet `refused/folgelauf` ohne Start.
- **Bedienfeld:** Solange eine Freigabe gilt, zeigt das Menü die graue Zeile „Folgelauf <pin> freigegeben bis HH:MM“ (lokale Zeit)
  und den Eintrag „Freigabe zurücknehmen“ (sendet `folgelauf_weg`); der Tooltip nennt die Freigabe ebenfalls.
- **Grenzen:** Sperren und Entsperren zwischen zwei Blicken des Läufers bleibt unbemerkt (der Kern prüft zusätzlich `seit`); das
  Sperrflag der Sitzung ist nur kompiliert, nicht nativ geprüft. Ein Programm desselben Benutzers kann Eingaben einspeisen
  (Vertrauensdomäne, siehe unten). Der Läufer meldet keine Laufart; `geraet_freigegeben` setzt der Kern.

### Sofortstart am Gerät (JanuaPort/januaport#1726)

Ein Sofort-Auftrag (der Kern reiht ihn aus dem Knopf „Jetzt ausführen“, aus `start_desktop_run` oder aus einer Kette mit dem Merkmal
`Sofort` ein) ist ein gewöhnlicher Auftrag. Ein Arbeitsplatz im Leerlaufmodus holt ihn normalerweise erst ab, wenn der Mensch geht. Mit dem
Schalter `sofortstart` des Geräts holt der Läufer ihn sofort ab. Der Schalter liegt am Gerät im Kern und kommt über die Config:

| Wert | Wirkung am Arbeitsplatz |
|---|---|
| `aus` (oder Feld fehlt) | Wie bisher: Auch ein Sofort-Auftrag wartet auf den Leerlauf. |
| `bestaetigen` | Der Läufer holt ab und fragt im Bedienfeld („<Pin> soll jetzt auf diesem PC laufen.“, `Starten`/`Ablehnen`). Erst „Starten“ startet. |
| `fern` | Der Läufer holt ab und startet sofort; je Start eine Blase „JanuaPort startet einen Fernlauf“, dauerhaft die graue Menüzeile „Fernstart an“. |

- **Draht (Opt-in, wie beim Folgelauf):** Der Windows-Läufer sendet ab dieser Fassung auf jedem Geräte-Request den Header
  `X-Jnpt-Desktop-Sofortstart: 1`; erst damit meldet der Kern `sofortstart` in der Config und nimmt den Claim-Körper an. Der Server-Läufer
  (Verträge 6 und 7) sendet den Header nie. Läufer bis 0.6.x merken nichts, ihre Sofort-Aufträge warten wie heute auf den Leerlauf.
- **Claim:** Fehlt dem Gerät **allein der Leerlauf** und steht der Schalter auf `bestaetigen` oder `fern`, long-pollt der Läufer mit dem
  Körper `{"sofort":"bestaetigen"}` bzw. `{"sofort":"fern"}`: der Modus, den er anwenden wird. Nie gesendet wird er bei Halt, Pause, laufendem
  eigenem Auftrag, gesperrter oder fremder Sitzung, nicht bereiter Umgebung, scharfer Freigabe des Folgelaufs (sie hat Vorrang, nie beide
  Körper), ohne angeschlossenes Bedienfeld (beide Modi: bei `fern` sähe der Mensch sonst weder Blase noch Halt-Knopf) und bei einem bereiten Gerät (dann ist der Claim bytegleich wie früher).
- **400 `sofort_ungueltig`:** Der Kern sieht den Schalter anders. Kein Neuversuch, 60 s keine Sofort-Claims, die Config wird neu geladen,
  Logcode `12 1`.
- **Start:** Aktive und ungesperrte Sitzung mit dem erwarteten Konto, sonst `refused/account` (vor jeder Rückfrage). Danach gilt die Startregel
  ohne Leerlauf; Halt und Pause gelten weiter, die letzte Halt-Prüfung liegt direkt vor dem Spawn.
- **`bestaetigen`:** Die Rückfrage geht über den vorhandenen Fragenweg des Bedienfelds (mit der Blase „JanuaPort braucht eine Antwort“). Titel ist
  der Pinname aus dem Manifest (höchstens 40 Zeichen), der Text fest, die Frist der kleinere Wert aus Rest der Startfrist und 10 min (unter 5 s
  wird sofort abgelehnt). „Ablehnen“, Fristablauf, Halt, Pause und Trennung enden gleich: `refused/nicht_bestaetigt`, ohne Start.
- **`fern`:** Start ohne Rückfrage, aber nur, wenn der Hinweis beim Bedienfeld ankommt; sonst `refused/nicht_bestaetigt` ohne Start. Halt und Anhalten bleiben jederzeit erreichbar. Der Läufer meldet Laufart und Mail nicht; beides setzt der Kern.
- **Pipe:** optional `zustand.fernstart: true` (nur wahr, solange die geladene Config `fern` sagt) und die Nachricht `hinweis{code:"fernstart"}`
  (Läufer → Client, je Start; ohne Pin, ohne Titel).
- **Grenzen:** Eingespritzte Eingabe desselben Benutzers kann „Starten“ drücken; ein kompromittierter Kern kann auf `fern` stellen (die Config ist nicht
  signiert); `fern` stört die Eingaben des Menschen am PC (gewollt). Die Rückfrage hält die Schleife bis zu 10 Minuten.

## Skript-Helfer `jnpt` (seit 0.4.0, L5)

`import jnpt` steht neben `januaport` bereit. Alle Aufrufe verwenden ausschließlich
den vorhandenen Rahmenkanal. Der Helfer eröffnet keinen Netzweg.

| Aufruf | Verhalten |
|---|---|
| `jnpt.frage(text, optionen, frist_s)` | Nullbasierter Auswahlindex; `None` ohne Bedienfeld, bei Frist oder `fehler`. Text bis 500 Zeichen, 2–4 Optionen mit je bis zu 40 Zeichen, Frist 5–3600 Sekunden. |
| `jnpt.ergebnis(wert)` | JSON bis 64 KiB; letzter Aufruf gilt. `None` löscht das Ergebnis, kein `result`-Feld. Normale Aufträge verwerfen gültige Werte still. |
| `jnpt.screenshot()` | `True` nach Aufnahme und Upload, sonst `None`. Nur für Testaufträge mit signiertem `test_device:true` und Geräte-Testpin, niemals eine Aufnahme vor dieser Prüfung. |
| `jnpt.element(eintrag, fenster, frist_s=10)` | Sucht im Fenster mit dem Handle `fenster` das Element `eintrag` aus `oberflaeche.json` des Pakets. Treffer: Objekt mit `hwnd` (0, wenn das Element keins hat) und `rechteck` `(links, oben, rechts, unten)`. Sonst `jnpt.ElementFehlt`; der Lauf endet dann `error`, auch wenn das Skript die Ausnahme fängt. `frist_s` 0–60. |

Beispiel: `jnpt.ergebnis({"wahl": jnpt.frage("Fortfahren?", ["Ja", "Nein"], 30)})`.
JSON-Größen gelten in Bytes, einschließlich der Escape-Zeichen des Reports.
Nicht serialisierbare Werte und NaN/Infinity erzeugen einen Python-Fehler.
Ungültige rohe Rahmen (auch unbekannte Felder/Typen oder übergroße Ergebnisse)
beenden den Lauf mit `internal`; gültige Screenshot-Anfragen ohne Freigabe
antworten mit `fehler`, im Helfer also `None`.

### `jnpt.element` und `oberflaeche.json` (JanuaPort/januaport#1919)

`oberflaeche.json` liegt im Paket neben dem Einstieg:

```json
{"version": 1, "elemente": {
  "buchen": {"fenster": "hauptfenster", "art": "knopf", "kennung": "110", "klasse": "Button", "beschriftung": "Buchen"}}}
```

`art`: `knopf`, `menuepunkt`, `kontrollkaestchen`, `optionsfeld`, `registerkarte`, `eingabefeld`. Mindestens `kennung`
(UIA AutomationId) oder `beschriftung`; alle gesetzten Felder müssen exakt treffen, genau ein Element. Bei WinForms
`klasse` weglassen (wechselt je Start). Höchstens 64 KiB und 200 Einträge. Eine ungültige Datei verweigert den Lauf
(`refused/manifest`). Das Fensterhandle ermittelt das Skript selbst (nur eigenes sichtbares Hauptfenster derselben
Sitzung). Im Fensteraufbau werden Kennungen wie Beschriftungen gefiltert: Eine Kennung, die nicht in
`oberflaeche.json` steht und Werte aus dem Fenster enthalten kann, erscheint als `[variabel]`. Die Suche ist davon nicht
betroffen. Nach einem Fehlgriff kann der Läufer einen gefilterten Fensteraufbau melden; das tut er nur,
wenn der Schalter „Fensteraufbau“ dieses Skripts am Kern an ist (ab Werk aus). Er fragt den Kern jedes Mal frisch, nach dem
Fehlgriff und vor dem Senden. Unabhängig davon meldet er dem Kern, dass ein Element fehlte, nur mit dem Namen aus der
Tabelle; der Kern hält dann die Zeitpläne des Skripts an. Logcode `13 1`: Ein Kern ohne diese Fähigkeit wies die Meldung ab,
die Zeitpläne laufen weiter. Ein älterer Läufer startet mit dem gespeicherten Abgleich dieser Fassung nicht (Regeln:
[internal/oberflaeche/CLAUDE.md](internal/oberflaeche/CLAUDE.md)). Schon vorbereitete Umgebungen kennen den Helfer
erst nach einem neuen Commit des Pins.

**L3-2:** Sämtliche Grenzen und Berechtigungen werden in Go am Läufer geprüft.
Python läuft im selben Interpreter wie das Skript und bildet keine Grenze.
Historische signierte Jobfreigabe, Job-ID, Sequenz, Commit und Pin/Pfad/Algo
werden vor Aufnahme und Ergebnisannahme gebunden; Setup-/Offline-Läufe sind
keine Testaufträge. Der unveränderte L1-Adapter prüft vor HTTP erneut.

GDI erfasst in Go ohne CGO den ganzen primären Bildschirm, PNG bis 4 MiB.
Höchstens fünf Aufnahmeversuche je Lauf, einschließlich Fehlern und der
automatischen Aufnahme am Laufende. Ein Versuch bleibt für diese Endaufnahme
reserviert; somit höchstens vier explizite Aufnahmen. Uploadfehler ändern das Skriptergebnis nicht; Bilder werden nicht
nachgeliefert. Bei gesperrter Sitzung zeigt die Aufnahme den Sperrbildschirm;
GDI kann je nach Sitzung auch nicht verfügbar sein. Linux liefert einen Fehler.

Nach lokalem Anhalten entfällt die Endaufnahme (SEC-R4 F1): Der Läufer prüft
den L2-Haltzustand unmittelbar davor unter seiner Sperre und nimmt außerhalb
der Sperre auf. Nach Ablauf der Wandzeit bleibt die Endaufnahme erhalten.

H3 bleibt unverändert: kein Bedienfeld-Pipe-Handle und kein `jnpt*` in der
Kind-Umgebung/Kommandozeile; das Modul wird ausschließlich im Bootstrap erzeugt.

Prüfung: `python3 -B -m unittest discover -s internal/client -p test_bootstrap.py`,
Go-Tests einschließlich echtem Python-Bootstrap und rohen Rahmen sowie
`python probe/l5_mutations.py` exklusiv in `l5-test` (Go 1.26.12).
`TestWindowsScreenshotGDI` und `TestWindowsScreenshotGDIChild` werden lokal nur
cross-kompiliert. LEAD startet CI/GATE mit `JNPT_GDI_PROBE=1`; der Hilfsprozess
hat eine feste 15-Sekunden-Grenze. Ohne Opt-in bzw. interaktive Sitzung sichtbarer
Skip, keine lokale Aufnahme. H3: `TestWindowsPythonKindOhneBedienfeldPipe`.

## Lokaler Halt (seit 0.4.0, L2)

Der Windows-Engine bietet intern `Halt(state, until)`, `Pause(15|60|0)` und
`HaltStatus()`. Es gibt in L2 noch keinen CLI-Befehl und keine Bedienoberfläche.
`until` wird als UTC gespeichert; 0 Minuten bedeutet bis zur Fortsetzung.
Seit L3 führt der Läufer die entsprechenden Pipe-Befehle über diese Schnittstelle aus.

- **Anhalten:** setzt `angehalten` und beendet den laufenden Job-Baum sofort
  über Cancel/Kill (`TerminateJobObject`), auch ohne Netz. Sein Ergebnis ist
  `cancelled`. Halt-Prüfung unmittelbar vor Spawn, Zustand und Kill liegen unter
  derselben Engine-Sperre (L2-1); auch ein bereits abgeholter Claim startet danach
  keinen Prozess.
- **Pause:** sperrt neue Slots, Claims und Testaufträge, lässt den laufenden Lauf
  regulär enden und endet bei `until` automatisch. Offene Long-Polls werden
  abgebrochen. `ready` im Heartbeat bleibt von Halt und Pause unabhängig.
  Auch die Slot-/Markerreservierung prüft Halt unter derselben Engine-Sperre.
- **Fortsetzen:** entfernt nur die lokale Einschränkung (B3). Konto, Sitzung,
  Paket, Manifest und Offline-Frist gelten weiter. Verpasste Slots einschließlich
  der angefangenen Fortsetzungsminute werden ohne Ergebnis übersprungen;
  kein Nachholen. Halt-Befehle selbst starten nichts. Eine Pause kann einen
  angehaltenen Zustand nicht abschwächen; dafür ist Fortsetzen erforderlich.

Die atomare DPAPI-CurrentUser-Datei `halt` enthält `{state, until}` und wird vor
dem ersten Takt gelesen (B6). Nur eine fehlende Datei bedeutet `arbeitet`.
Unlesbare/ungültige Dateien bedeuten `angehalten` und eine dauerhafte lokale
Störung mit festem Logcode `8 1` (L2-2). `HaltStatus()` liefert das Störungsflag;
erst ein erfolgreich gespeicherter expliziter Wechsel hebt es auf. Auch ein
Speicherfehler sperrt lokal und wird zurückgegeben; ohne erfolgreichen Schreibzugriff
kann ein neuer Halt nicht für den nächsten Neustart garantiert werden.

Wechsel werden über den vorhandenen `POST /halt`-Adapter nachgeliefert,
auch während eines laufenden Skripts. Es bleibt nur der letzte Zustand offen;
höchstens ein Versuch je zehn Sekunden, einschließlich Fehlern. Die ebenfalls
atomar geschützte Datei `halt-attempt` erhält die Bremse über Neustarts. Ist sie
unlesbar oder nicht schreibbar, bleibt die Meldung ausstehend. Eine rückwärts
gestellte Uhr verzögert die Nachlieferung. Ein Neustart meldet den letzten
gespeicherten Halt erneut. Störung wird in L nur lokal angezeigt und nicht an den Kern gemeldet (§6.6);
auf dem Draht steht der Halt-Zustand `angehalten`.

Das Bedienfeld zeigt Störungen dauerhaft mit eigener Farbe und dem festen Text
„Störung. Anhalten: abmelden oder über den Admin halten lassen.“ Der Job-Abbruch erfasst den
Job-Baum, keine über WMI, Aufgabenplanung oder COM außerhalb gestarteten Prozesse.
DPAPI und diese Schnittstelle bilden keine Grenze gegen andere Prozesse derselben
Person. UIA-Skripte desselben Benutzers können das Bedienfeld bedienen; eine Pause
kann das laufende Skript selbst aufheben, endgültig für den Baum ist nur Anhalten.
Diese Windows-Regel gilt nur für Desktop-Geräte.

Prüfung: `python probe/l2_mutations.py` im exklusiven Worktree mit Container
`l2-test` (Go 1.26.12). Linux-Race-Tests prüfen die realen HTTP-/State-Adapter;
`TestWindowsAnhaltenBeendetEnkel` prüft in Windows-CI den echten Job-Baum und
DPAPI-Neustart. Lokal wird diese native Sonde nur kompiliert.

## Bedienfeld (seit 0.4.0, L4)

`cmd/bedienfeld` baut `jnpt-bedienfeld.exe`, Windows-only, ohne CGO:
`CGO_ENABLED=0 GOOS=windows go build -ldflags=-H=windowsgui -o jnpt-bedienfeld.exe ./cmd/bedienfeld`.
Eigener Benutzerprozess; L6 installiert beide Exe aus demselben signierten
Release im selben Ordner mit jeweils einer Anmelde-Aufgabe. Ein unsignierter Branch-Build besteht absichtlich
die Serverprüfung nicht.

Tray: grün „Arbeitet“, gelb „Pausiert“, rot „Angehalten“, violett „Störung“, fünf Sekunden orange nach einem
abgewiesenen Tastenkürzel (#1240).
Menü: Zustand, Pause 15 min / 1 h / bis Weiter, Weiter, Anhalten/Fortsetzen,
bei gültiger Freigabe „Folgelauf <pin> freigegeben bis HH:MM“ und „Freigabe zurücknehmen“ (#1649 A),
Manifest-Setups, auf Testgeräten „Test“ als Anzeige, „Bedienfeld schließen (Läufer arbeitet weiter)“ (beendet nur das Bedienfeld).
Pro Benutzer läuft ein Bedienfeld: Ein zweiter Start beendet sich sofort und still (#1653). Nur der Startmenü-Eintrag
(Argument `zeigen`) bittet das laufende Bedienfeld, das Fenster zu zeigen (JanuaPort/januaport#2136).
Gesperrte Setups sind grau; nur `braucht_eingabe:true` ergänzt „braucht Eingabe“. Ein Setup im Bedienfeld
braucht keinen Leerlauf (#1354, Invariante 11); Konto, Sitzung, Halt und Pause sperren weiter.
Unter jedem Setup steht eine graue Zeile „zuletzt gelaufen (seit Start): 17.11.2026 14:05 · ok“, mit dem Ergebnis `ok`,
`Fehler <Code>` (zum Beispiel `timeout` oder `refused/runtime`), `nicht bereit` (der Pin hat keine Umgebung, #1391) oder `nie`
(#1398). Sie zeigt nur Zeitpunkt und Status des letzten Setup-Laufs, den dieser Läuferprozess aus dem Bedienfeld beendet hat;
nach einem Neustart des Läufers beginnt sie wieder bei `nie`, denn der Läufer legt dafür nichts auf der Platte ab.
`bis` erscheint als lokale Uhrzeit, offline + Fristablauf als
„offline, Frist abgelaufen“.

§6.6: `stoerung`, `fehler{stoerung}`, unerreichbare Pipe oder gescheiterte
Serverprüfung bleiben dauerhaft violett mit exakt
„Störung. Anhalten: abmelden oder über den Admin halten lassen.“
Erst erneute erfolgreiche Serverprüfung und gültiger `zustand` löschen die
Störung. Andere Fehler löschen sie nicht. Wiederverbindung nur über `pipe.Dial()`,
mit 5 bis 60 Sekunden Abstand, ohne Ausweichnamen; nichts an ungeprüfte Pipes.
Fehlender Status oder blockierendes Schreiben bricht die Verbindung nach fünf Sekunden ab.

`internal/panel` entscheidet als reines Linux-testbares Modell über Anzeige,
Menü, Dialog und Befehle. `internal/panelio` ist der getrennte I/O-Adapter.
Win32 rendert auf einem mit `runtime.LockOSThread` gebundenen UI-Thread;
Pipe-Goroutines wecken ihn über `PostMessage`, ohne Go-Zeiger in LPARAM.
Kein Credential und kein eigener Netzweg. `TestPanelImportWaechter` verbietet
transitiv `net/http`, `internal/client` und `net` außer über `internal/pipe`.
Die benannte Ausnahmeliste `importExceptions` ist leer. Win32 nutzt `syscall`
mit System32-DLLs; direktes `x/sys/windows` würde dessen transitives `net` hereinziehen.
DLL-/Proc-Auflösung ist geprüft und löst keinen Panic aus. Fehlt eine API,
bleibt das Modell in Störung und startet keine Pipe-Verbindung. Das Tray zeigt
den festen Störungstext, sofern seine grundlegenden APIs verfügbar sind;
fehlen diese, endet der Prozess ohne Anzeige und ohne Panic.

Plan-Invariante 14: Fenster erst nach Klick auf „Rückfrage anzeigen“;
Titel „JanuaPort – <titel>“, statischer Text und 2–4 gewöhnliche Knöpfe.
`WS_EX_NOACTIVATE`, `SW_SHOWNOACTIVATE`, kein Default-Knopf, Anfangsfokus,
`SetFocus` oder `SetActiveWindow`; `SetForegroundWindow` gibt es nur einmal, im Tray-Menü beim Mausklick (#1653), nie für Dialoge. Keine Toasts. Hotkeys gibt es nur für
Setups, genau wie unter „Tastenkürzel für Setups“ beschrieben (#1240 F-T).
Die einzige Sprechblase ist der Hinweis bei einer neuen Rückfrage (#1240): ein
Windows-Hinweis am Symbol (`NIF_INFO`, ohne Ton) mit festem Titel „JanuaPort“ und festem
Text „JanuaPort braucht eine Antwort“, genau einmal je neuer Rückfrage. Er trägt weder Titel
noch Text der Rückfrage noch den Pin-Namen, weil er sichtbar auf dem Bildschirm steht; der
Inhalt bleibt in Menü und Dialog. Er aktiviert nichts und öffnet den Dialog nicht.
Höchstens ein Dialog; zweite Frage nicht anzeigen.
`frage_weg`, Anhalten, Trennung und Frist schließen ohne Antwort. X verbirgt
die Frage bis zum erneuten Klick oder Fristende.
UIA-Skripte desselben Benutzers können das Bedienfeld bedienen;
endgültig für den Baum ist nur Anhalten.

**Tastenkürzel für Setups (#1240 F-T).** Ein Tastenkürzel tut genau das, was der Klick auf den Setup-Eintrag im
Infobereich-Menü tut, mit derselben Prüfung (`panel.Model.Choose("setup:<pin>/<setup>")`): Es gibt keinen zweiten Weg.
Erlaubt sind nur `Strg+Alt+F1` bis `Strg+Alt+F12`. Die Kürzel stehen im Feld `tasten` der `jnpt.app.json` der App
(Liste aus `taste`, `pin`, `setup`); der Kern lässt keine andere Taste zu, der Läufer prüft das Feld beim Ablegen
der App noch einmal, das Bedienfeld ein drittes Mal (Namen im Muster `^[a-z0-9_]{1,48}$`, damit kein Eintrag je eine andere
Menü-Kennung wie `exit` oder `pause0` erzeugt). Der Läufer legt `tasten` im verschlüsselten Siegel der App ab, nie im
Ordner der WebView, und liefert es nur bei gültigem Siegel. Das Bedienfeld meldet die Kürzel mit `RegisterHotKey` und
`MOD_NOREPEAT` an, ausschließlich in `cmd/bedienfeld/hotkey_windows.go`, am versteckten Fenster des UI-Threads. Bei jedem Abgleich
der App-Liste meldet es alle Kürzel ab und neu an (unter der Nummer der F-Taste als Kennung, nie unter der Listenposition, #1537); einen eigenen Entzugspfad gibt es nicht, und beim Beenden gibt es alle frei.
Eine App, die aus dem Manifest fällt, verliert mit dem Siegel ihre Kürzel beim nächsten Abgleich.

Ablauf eines Drucks: `WM_HOTKEY` ruft nur das Modell (`PressHotkey`), das den Druck vormerkt. Im 200-ms-Zeitgeber wartet
`PollHotkey`, bis Strg, Alt, Shift und Win losgelassen sind (höchstens zwei Sekunden, nie mit `Sleep` im Nachrichtenzweig),
und ruft dann `Choose` auf. Ein zweiter Druck während des Wartens wird verworfen, nicht vorgemerkt. Sind die Tasten nach zwei
Sekunden noch gedrückt, wird abgewiesen, und der Druck startet später nie nachträglich.

Abweisung (leere Befehle aus `Choose`, zum Beispiel offline, beschäftigt, pausiert, angehalten, Setup nicht im Manifest, Störung):
ein Systemton (`MessageBeep`) und für fünf Sekunden ein orangefarbenes Symbol mit dem Tooltip
„Kürzel abgewiesen (K<n>): <Grund>“, wobei `K1` Störung, `K2` angehalten, `K3` pausiert, `K4` offline, `K5` beschäftigt,
`K6` braucht Eingabe, `K7` Setup nicht verfügbar und `K8` Umschalttasten noch gedrückt bedeutet. Keine Sprechblase, kein Fenster,
kein Fokuswechsel; eine Störung bleibt violett. Schlägt die Anmeldung eines Kürzels fehl (zum Beispiel Fehler 1409), steht im
Menü ein deaktivierter Hinweis „Kürzel belegt: Strg+Alt+F<n>“, nie still. Steht dieselbe Taste in zwei Apps desselben
Geräts, wird sie für keine der beiden angemeldet (beide gesperrt); das Menü zeigt „Kürzel gesperrt (doppelt): Strg+Alt+F<n>“.
Wird eine der Apps entzogen, meldet sich die verbliebene beim nächsten Abgleich an.

Grenzen, ehrlich: Die Erkennung „belegt“ findet nur systemweit angemeldete Kürzel. Wertet ein Fachprogramm ein
Kürzel in seinem eigenen Fenster aus (etwa Strg+Alt+F5 zum Drucken), gelingt `RegisterHotKey` trotzdem, und das gewohnte
Kürzel startet dann das Setup; der Admin prüft die Kürzel des Fachprogramms vor der Vergabe. Auf dem gesperrten Bildschirm
(sicherer Desktop) kommt kein `WM_HOTKEY` an, es löst nichts aus. RDP und Citrix im Vollbild fangen Strg+Alt-Kürzel ab; sie
gehen in die entfernte Sitzung. Terminalserver werden nicht unterstützt. Ein Skript, das Tasten mit `SendInput` sendet, löst
Kürzel aus wie UI-Automation (dieselbe Grenze wie beim Bedienen des Menüs). Eine App, deren Siegel ein älterer Läufer ohne
`tasten` angelegt hat, bekommt Kürzel erst mit der nächsten App-Fassung, weil der Läufer das Paket nicht neu holt.
Der echte Tastendruck und die Prüfung „kein Fokusraub“ sind nur auf dem Testgerät belegbar, nicht in der CI.

Prüfung: `python probe/l4_mutations.py`, exklusiver Container `l4-test`
(Go 1.26.12), Linux-Race-Tests, Linux-/Windows-vet, GUI-Cross-Build und D0.
`TestWindowsBedienfeldProzesssonde` baut die echte Exe, startet ohne Argumente
und prüft PEB/Umgebung sowie Handle-Vererbung mit positiver Gegenprobe.
`CompareObjectHandles` wird aus `kernelbase.dll` nach erfolgreichem `Find()`
verwendet; fehlt die API, überspringt die Sonde mit Begründung.
`TestWindowsBedienfeldFehlenderProc` prüft echte fehlende DLLs/Procs ohne GUI;
`TestBedienfeldProcAufloesung` bewacht Panic-Freiheit und die Verbindungssperre.
Sie läuft bereits durch `go test ./...` im bestehenden Windows-Job;
keine Workflowänderung. Die Startsonde prüft keinen sichtbaren Tray;
ein Tray-Rauchtest ist nicht enthalten. Lokal native Tests/Mutanten nur kompilieren.
Fokusverhalten, Tray und signierte Verbindung bleiben Nachweise durch CI/GATE
auf dem Testgerät, niemals lokale GUI-Proben auf dem Arbeitsrechner.

## Lokale Pipe (seit 0.4.0, L3)

Der Windows-Läufer bietet genau einen benannten Listener unter
`\\.\pipe\JanuaPort.Bedienfeld.<SHA-256(SID)[:16]>` an; der Suffix sind die ersten
16 kleinen Hex-Zeichen des Hashes der Benutzer-SID als UTF-8. Der Linux-Server verwendet keine Bedienfeld-Pipe. L4 ergänzt Bedienfeld-Exe und Tray;
L5 ergänzt `bootstrap.py`; L6 ergänzt die gemeinsame Installation und Release-Bindung.

**B1 / L3-1 / H1:** geschützte DACL nur für Benutzer- und Logon-SID mit
`FILE_GENERIC_READ | FILE_WRITE_DATA` (`0x12008b`). Kein `GENERIC_WRITE`, weil
dessen `FILE_APPEND_DATA` bei Pipes weitere Serverinstanzen erlauben würde.
Die native Rechteprobe versucht eine echte zweite Serverinstanz mit freiem
Instanzplatz und der am Listener ausgelesenen DACL. Sie verwendet auch unter
erhöhter CI ein geprüftes nicht erhöhtes Medium-Token ohne aktive Admin-SID
oder Privilegien und prüft zusätzlich den Benutzer als Besitzer. Eine Gegenprobe
mit erweitertem Instanzrecht muss gelingen. `CreateFile(FILE_APPEND_DATA)`
öffnet nur einen Client-Endpunkt und belegt allein keine weitere Serverinstanz.
Die Gegenprobe verwendet eine ausdrückliche Benutzer-ACE und das Medium-Label
`S:(ML;;NWNR;;;ME)`. Sie läuft vollständig in einem per `CreateProcessAsUserW`
gestarteten nicht erhöhten Hilfsprozess, der beide Instanzen anlegt. Er prüft
sein primäres Token vor der ersten Pipe-Anlage; bloße Thread-Impersonation im
erhöhten CI-Prozess reicht nicht. Quelle, gefiltertes Token und Kind müssen
null Restricting-SIDs haben, damit keine zusätzliche Zugriffsprüfung einen
falsch grünen Negativtest erzeugt. Ein echtes Token mit einer Restricting-SID
wird in einer eigenen Gegenprobe abgewiesen. Schmale und breite DACL werden
im selben Kind geprüft; die Negativprobe gegen die Produktions-DACL im
Elternprozess bleibt zusätzlich erhalten. Beide Instanzen behalten ausdrückliche
Deskriptoren; Besitzer, Label und Kontroll-ACE werden am Handle nachgeprüft.
Kein Rückfall auf einen erhöhten Helfer. Die Hilfsprozess-Proben sind Opt-in
über `JNPT_NATIVE_TOKEN_PROBES=1`: `workflow_dispatch` mit gesetzter Variable
in einer interaktiven Sitzung oder GATE auf dem Testgerät. Betroffen sind nur
`TestWindowsPipeClientDarfKeineInstanzAnlegen/standard_process` und
`TestWindowsPipeRestrictingSIDsVerweigert`. Ohne Variable melden sie:
„opt-in: Hilfsprozess mit gefiltertem Token braucht interaktive Sitzung (JNPT_NATIVE_TOKEN_PROBES=1)“.
Mit gesetzter Variable bleibt ein Startfehler ein Fehler, niemals ein Skip.
Gehostete Dienst-Sitzungen können den Helfer mit `STATUS_DLL_INIT_FAILED`
abweisen; Window-Station- und Desktop-ACLs werden dafür nicht verändert.
Die Negativprobe `production_server` gegen die Produktions-DACL läuft weiterhin
ohne Hilfsprozess und ohne Opt-in. Low-IL READ/WRITE, Fremdkonto, Remote,
Squatting und die strukturellen DACL-Tests unter Linux bleiben unabhängig davon.
Ausdrückliches Label `S:(ML;;NWNR;;;ME)` sperrt Low-IL beim Lesen und Schreiben;
keine AppContainer-/Capability-ACE. `PIPE_REJECT_REMOTE_CLIENTS` sperrt Remote-
Clients. **B2:** `FILE_FLAG_FIRST_PIPE_INSTANCE`, erste Instanz bleibt auch beim
Wiederverbinden offen. Ist der Name besetzt oder die Pipe nicht anlegbar, läuft
der Läufer ohne Pipe weiter: fester Logcode `9 1`, ein Versuch, kein Ausweichname.

Der Server prüft den Client-Bildpfad auf `jnpt-bedienfeld.exe` im eigenen Ordner.
Die L4-Clientbibliothek `internal/pipe.Dial` prüft vor dem ersten Schreiben
`GetNamedPipeServerProcessId`, `desktop-runner.exe` im eigenen Ordner, die
Benutzer-SID im Server-Prozesstoken (H2) und Authenticode mit demselben
Herausgeber wie die eigene Exe. Der komplette Subject-DER stammt aus der von
WinVerifyTrust geprüften Unterzeichnerkette. Dateien bleiben während dieser
Prüfung gegen Schreiben/Löschen geöffnet. Fehler ergeben ausschließlich
„Störung“. Keine UI und kein Netzabruf für die Signaturprüfung; fehlt lokal
der erforderliche Vertrauens-/Sperrlistenstand, wird ebenfalls verweigert.

**A1 / SEC K6b (c): ACL schützt nicht gegen den WebView2-Hauptprozess.**
Er hat die Rechte derselben Person auf Medium-IL. Der Bildpfad ist
Tiefenverteidigung, keine Grenze gegen gleichberechtigte Prozesse oder
UI-Automation. Die Integritätsmarke schützt gegen Low-IL-Clients. Belegung
oder Blockieren durch gleichberechtigte Prozesse bleibt möglich. Störung ist
lokal; die dauerhafte Tray-Anzeige nennt den Ausweichweg wörtlich:
„Störung. Anhalten: abmelden oder über den Admin halten lassen.“

Das Protokoll besteht aus vier Byte Big-Endian-Länge und 1–4096 Byte UTF-8-JSON.
`DisallowUnknownFields`, genaue Feldmengen und Prüfung auf doppelte Schlüssel,
Nulls und angehängte Dokumente gelten auf beiden Seiten. Das neue Golden liegt
unter `internal/pipe/testdata/messages.json`; bestehende Vertrags-Goldens bleiben
bytegleich. Zulässige Nachrichten:

| Richtung | Nachrichten |
|---|---|
| Client → Läufer | `status`, `pause{minuten:15\|60\|0}`, `weiter`, `anhalten`, `fortsetzen`, `setup_start{pin,setup}`, `folgelauf{app,pin}`, `folgelauf_weg`, `antwort{id,wahl}` |
| Läufer → Client | `zustand{zustand,bis?,test,netz,beschaeftigt,frist_abgelaufen?,setups:[{pin,setup,label,startbar,braucht_eingabe,zuletzt?,ergebnis?,code?}]} (optional zusätzlich `folgelauf:{app,pin,bis}`, #1649 A, und `fernstart:true`, #1726)`, `frage{id,titel,text,optionen,frist_s}`, `frage_weg{id}`, `hinweis{code:"fernstart"}` (#1726), `fehler{code}` |

`zuletzt` (UTC), `ergebnis` (`ok`, `fehler`, `nicht_bereit`, `nie`) und `code` (nur bei `fehler`, fester Laufcode) sind
optional und nur lesend (#1398); `zuletzt` gehört zu `ok` und `fehler`, sonst steht keines der drei Felder in einer anderen
Kombination. Alle Nachrichten tragen `type`. `zustand` ist `arbeitet`, `pausiert`,
`angehalten` oder `stoerung`; `bis` ist UTC. Fehlercodes sind ausschließlich
`protokoll`, `abgewiesen`, `stoerung`. Niemals Credential, Token-, Eingabe-,
Pfad- oder Modusfelder: der Status wird ausdrücklich aus erlaubten Feldern
zusammengesetzt. Passt die vollständige Setup-Liste nicht in 4 KiB, folgt
`fehler{code:stoerung}`; sie wird nicht still abgeschnitten. `netz` beschreibt
die letzte Sync-/Heartbeat-Beobachtung, keine garantierte künftige Erreichbarkeit.

**L3-2:** Der Läufer prüft rohe Rahmen selbst in Go. `setup_start` wird vor der
Kernanfrage abgewiesen bei Halt/Pause, Belegung/Reservierung, fehlender Online-
Beobachtung, unpassendem Konto/Sitzung, unbekanntem oder unverifiziertem Setup
und Setups mit `frei`. Diese sind nicht startbar. Das Pflicht-Bool
`braucht_eingabe` stammt ausschließlich aus `len(frei)>0` im verifizierten Manifest;
L4 zeigt genau bei true „braucht Eingabe“, sonst keinen Zusatztext. Zulässige Starts verwenden unverändert den L1-Adapter mit Manifest-
Sequenz und Zufallsnonce. Eine gemeinsame Windows-Reservierung deckt HTTP,
Prozessvorbereitung und Lauf ab und schließt Zeitplan, Ad-hoc und direktes
Execute aus. Halt/Freigabewechsel während HTTP verhindert den Start; die L2-
Sperre unmittelbar vor Spawn bleibt erhalten; dort wird auch die Setup-Freigabe
erneut geprüft. Offene Claims werden beim Setup-Start abgebrochen, ihre Antworten
verworfen und neue Claims während des Setup-Laufs gesperrt. Ein gescheiterter Setup-Befehl
wird nicht offline vorgemerkt oder erneut gesendet (`9 2`); ausgeführte Läufe
benutzen das bestehende Ergebnisjournal mit `run_key=setup/…`, `ran_offline:false`.

`Engine.Questions` ist die interne lokale Weiterleitung: Text höchstens
500 Unicode-Zeichen, 2–4 Optionen zu höchstens 40 Zeichen, Frist 5–3600 Sekunden,
höchstens eine offene Frage je Lauf. `wahl` ist nullbasiert; fremde/abgelaufene
Antworten werden abgewiesen. H4: Pflichtfeld `titel`, höchstens 40 Zeichen,
aus dem Manifest-Pin, nie aus Skripttext. Vertrag 4 und 5 haben kein Pin-Label;
Rückfall ist der Pin-Name (auf 40 Zeichen begrenzt).
L4 bindet hierfür rohe `frage`-Rahmen an den Go-Laufkontext und prüft Grenzen,
skriptseitige Titel und parallele Fragen am echten Execute-Adapter. Ungültige
oder zweite offene Rahmen werden mit `abgewiesen` zurückgewiesen, Laufende
`internal`. Ohne Panel oder nach Frist ist die Skriptantwort `wahl:null`;
Abbruch/Anhalten schließt ohne Wahl. Panel-Antwort nur `antwort{id,wahl}`.
L5 ergänzt den Python-Helfer und die strikt geprüften Skript-Rahmen
`ergebnis`/`screenshot` (siehe Helfer-API oben). Diese sind keine Pipe-Befehle.
Die L1-Adapter erlauben Ergebnis/Screenshot weiterhin nur bei verifiziertem
Testauftrag (signiertes `test_device` und Testpin samt Jobbindung).

**H3:** Serverhandles sind nicht vererbbar; der Python-Prozess erhält über
`PROC_THREAD_ATTRIBUTE_HANDLE_LIST` ausschließlich stdin, stdout und NUL.
Der Pipe-Name wird nicht über Env oder Kommandozeile an das Kind weitergegeben.
Die Sonden prüfen die tatsächliche Handle-Tabelle und zusätzlich das echte
Python-Kind (kuratierte ZIP wie bei den vorhandenen Windows-Integrationstests).
Unbenannte oder nicht abfragbare Endpunkte dürfen die Namenssonde nicht abbrechen.
Die Eltern-Pipe muss sichtbar bleiben; ein absichtlich vererbtes Bedienfeld-Handle
muss den Kindtest rot machen. Die Python-Sonde muss zudem ihre eigene Kontrollpipe
finden. Ihr Laufzeitpfad bleibt kurz wie bei der vorhandenen Python-Adapterprobe.

Prüfung: `python probe/l3_mutations.py` im exklusiven Container `l3-test`
(`golang:1.26.12`). Linux prüft Schema, rohe Rahmen am Engine-/HTTP-Adapter,
Rückfragen, Kanarien-Credential und Hygiene mit genau einem Pipe-Listener.
Native Tests lokal nur kompilieren; Ausführung durch LEAD in Windows-CI:
`TestWindowsPipeDACLUndLabel`, `TestWindowsPipeLowILReadWrite`,
`TestWindowsPipeFremdesKonto` (temporäres fremdes Standardkonto, Anlage/Löschung
braucht erhöhte CI-Testrechte), `TestWindowsPipeFremdesToken` (anonymes Token),
`TestWindowsPipeClientDarfKeineInstanzAnlegen`, `TestWindowsPipeRestrictingSIDsVerweigert`,
`TestWindowsPipeRemoteAbgewiesen`,
`TestWindowsPipeBesetzt`, `TestWindowsClientPrueftEchtenServer`,
`TestWindowsServerPrueftClientbildUndReconnect`,
`TestWindowsKindOhneBedienfeldPipe`, `TestWindowsPythonKindOhneBedienfeldPipe`,
`TestWindowsPipeKindsondeErkenntVererbtesHandle`.
`probe/l3_mutations.py --native` führt die nativen Mutationen dort aus.
H1: `native-create-instance` und `native-create-instance-bit` erweitern die
Produktions-ACL. `native-create-instance-child` prüft die Mutation isoliert im
Hilfsprozess; `native-helper-token` entfernt dessen gefiltertes Prozesstoken,
`native-restricting-token` entfernt die Restricting-SID-Prüfung.
`native-helper-start` und `native-restricting-helper-start` erzwingen einen
Startfehler; beide Opt-in-Proben müssen dann rot werden.
Diese Hilfsprozess-Mutationen benötigen bei `--native` ebenfalls
`JNPT_NATIVE_TOKEN_PROBES=1`; ohne Opt-in werden sie ausdrücklich als übersprungen
gemeldet, nicht als erkannte Mutationen. Cross-Kompilierung bleibt ohne Opt-in möglich.
H3: `native-h3` und `native-h3-python` vererben das echte
Serverhandle; beide Kindtests müssen jeweils einzeln rot werden.
Fehlende Kontoanlage-Rechte, ein fehlender lokaler SMB-Transport oder eine fehlende Python-ZIP
wird als Skip ausgewiesen; die Struktur- und native Kindsonde bleiben aktiv.
Authenticode mit den beiden gemeinsam signierten Release-Exes bleibt zusätzlich
GATE-Aufgabe für L4/L6; ein unsignierter Testprozess muss bereits abgewiesen werden.

G-L3 vor dem ersten Geräte-Rollout: Auf dem Testgerät laufen die nativen
Opt-in-Proben mit `JNPT_NATIVE_TOKEN_PROBES=1` und die Bedienfeld-Prozesssonde
mit PASS ohne SKIP. Ein Windows-Build oder ein Hosted-CI-Skip ersetzt das nicht.

## Anmeldung mit dem Firmenkonto (persönlicher Rechner)

Ohne Kopplung arbeitet der Läufer für die Person, die am Rechner sitzt (JanuaPort/januaport#2136). Er braucht eine Anlage,
die die Anmeldung am PC eingeschaltet hat. Am Gerät noch nicht belegt.

### Anleitung für Anwender

1. Öffnen Sie „JanuaPort“ im Startmenü (oder klicken Sie das Symbol im Infobereich an).
2. Geben Sie beim ersten Mal die Adresse Ihrer Anlage ein, sofern Ihre IT sie nicht vorgegeben hat, und klicken Sie auf
   „Anmelden“. Ihr Browser öffnet sich. Bestätigen Sie dort nur, wenn dieselbe Zahl wie im Fenster erscheint. Meldet das
   Fenster, dass Sie nicht freigegeben oder gesperrt sind, und im Browser war das falsche Konto, klicken Sie auf
   „Person wechseln“.
3. Danach sehen Sie Ihre Apps und Skripte. Die Anmeldung gilt höchstens 12 Stunden. Skripte laufen nur, solange Sie
   angemeldet sind und JanuaPort läuft.
4. „Abmelden“ und „Person wechseln“ brechen laufende Skripte ab, schließen die Apps und löschen die Daten der Anmeldung auf
   dem Rechner. Bei Microsoft bleiben Sie im Browser angemeldet. Ihre Auswahl „Automatisch ausführen“ bleibt nach
   „Abmelden“ für Ihre nächste Anmeldung gespeichert; „Person wechseln“ löscht sie.
5. **Nutzen mehrere Personen einen PC, braucht jede ein eigenes Windows-Konto.** Abmelden allein genügt nicht.

### Skripte mit Eingabefeldern

Braucht eine Anlage, die die Eingabefelder nennt (JanuaPort/januaport#2202); sonst starten alle Skripte wie bisher ohne
Eingabe. Hat ein Skript Eingabefelder, öffnet „Starten“ zuerst eine Ansicht mit Titel, Beschreibung, den Feldern,
„Starten“ und „Abbrechen“. Enter in einem Textfeld startet nicht. Ihre Eingaben werden nicht gespeichert: Nach Start,
Abbrechen und Abmelden sind sie weg. Passt eine Angabe nicht, steht der Grund am Feld. Braucht ein Skript eine Eingabe,
die das Fenster nicht zeigen kann, hat seine Zeile keinen Startknopf. Zahlen geben Sie mit Komma und ohne
Tausenderpunkt ein.

Der Name in der Liste ist der Titel, den das Skript in seinem `jnpt-desktop.yaml` angibt (`title` im `input_schema`);
der technische Name steht klein daneben, auch in Rückfrage und Einwilligung. Die Befehle und Ihre Zustimmung
„Automatisch ausführen“ hängen weiter am technischen Namen.

Hat sich ein automatischer Zeitplan geändert, steht das auch im Tooltip und als Zeile im Menü des Symbols. Öffnen Sie
JanuaPort mit einem Klick auf das Symbol, um neu zu entscheiden.

### Zeitpläne und Start aus der Ferne

Braucht eine Anlage mit Zeitplänen und Fernstart für die Anmeldung am PC (JanuaPort/januaport#2191); sonst fehlen die
Bedienelemente. Beides geht nur, solange Sie angemeldet sind und JanuaPort läuft; das Fenster darf zu sein.

- **Automatisch ausführen:** Das Häkchen steht bei Skripten mit Zeitplan. Vor dem Einschalten sehen Sie Termin, Eingabe,
  Zugriff und Quelle. Ändert sich eine dieser Angaben, läuft es nicht mehr von allein, bis Sie neu entschieden haben.
  Ein neuer Stand desselben Skripts mit gleicher Quelle und gleichem Zugriff läuft weiter. Zum Termin startet es sofort, wenn an diesem PC gerade niemand arbeitet; sonst fragt ein kleines
  Fenster. Ohne Antwort entfällt der Termin; „Ablehnen“ gilt für diesen Termin auf allen Ihren PCs.
- **Fernstart** (unten im Fenster): „Aus“, „Mit Rückfrage“ (Standard) oder „Ohne Rückfrage“. Er lässt Ihre eigene KI
  und Sie selbst über die Verwaltungsoberfläche Skripte auf diesem PC starten. „Ohne Rückfrage“ geht nur, wenn Ihre IT
  es erlaubt. Die Stellung gilt bis zum Ende der Anmeldung.
- Das kleine Fenster der Rückfrage nimmt nie die Tastatur: Enter oder Leertaste starten dort nichts, nur ein Klick. Wer
  mit der Tastatur arbeitet, öffnet JanuaPort: Dieselbe Frage steht dann auch oben im Hauptfenster und ist mit der
  Tabulatortaste erreichbar. Die erste Antwort gilt. In beiden Fenstern wirken die Knöpfe erst einen kurzen Augenblick
  nach dem Erscheinen.

### Anleitung für die IT

- **Einschalten:** Die Anmeldung am PC muss in der Anlage erlaubt sein. Sonst sagt das Fenster, dass sie ausgeschaltet ist,
  mit einem Text zum Weitergeben.
- **Adresse vorgeben (optional):** `HKLM\SOFTWARE\Policies\JanuaPort\Desktop` (ersatzweise `HKCU`), Zeichenfolge
  `Anlage`, zum Beispiel `https://januaport.ihre-firma.de`. Nur HTTPS ohne Pfad. Ist der Wert leer oder unbrauchbar,
  lässt sich nichts anmelden.
- **Austritt einer Person:** Sperren Sie das Firmenkonto und beenden Sie ihre Sitzungen in der Anlage („Sitzungen der
  Person beenden“). Der Rechner bekommt dann `401` und löscht beim nächsten Aufruf die Daten der Anmeldung. Eine Sperre nur
  im Firmenkonto wirkt sonst erst mit dem Ende der Sitzung (höchstens 12 Stunden).
- **Gemeinsame PCs** brauchen eigene Windows-Konten. **Terminalserver** sind nicht unterstützt: Ein anderes Konto
  desselben Rechners könnte den Rücksprung-Port der Anmeldung belegen; die Vergleichszahl mindert das, beseitigt es nicht.
- **Roboter-Rechner** (gekoppelt) bleiben, wie sie sind; dort ist eine Anmeldung nicht möglich.
- **Voraussetzung:** Microsoft-Komponente WebView2 (bei Windows 11 dabei). Fehlt sie, sagt ein Hinweis das.
- Schadprogramme im selben Windows-Konto kann die Anmeldung nicht aufhalten.

## Setup unter Windows

`JanuaPort-Setup.exe` installiert, aktualisiert und entfernt JanuaPort für **ein Windows-Konto** (JanuaPort/januaport#2136).
Es enthält `desktop-runner.exe` und `jnpt-bedienfeld.exe` desselben Releases, ist wie diese von **JanuaPort GmbH** signiert
und braucht keine Adminrechte. Releases bis 1.2.0 enthalten noch kein Setup. Noch nicht am Gerät belegt.

### Anleitung für Anwender

1. Laden Sie [JanuaPort-Setup.exe](https://github.com/JanuaPort/januaport-plugins/releases/latest/download/JanuaPort-Setup.exe)
   herunter. Der Link gilt, sobald ein Release mit Setup als aktuell markiert ist.
2. Starten Sie die Datei mit einem Doppelklick, **nicht** mit „Als Administrator ausführen“. Klicken Sie auf „Installieren“.
3. Beim ersten Start kann Windows nachfragen (Browser-Warnung oder „Der Computer wurde durch Windows geschützt“). Fahren
   Sie nur fort, wenn als Herausgeber **JanuaPort GmbH** angezeigt wird; sonst wenden Sie sich an Ihre IT.
4. Danach finden Sie JanuaPort im Startmenü und als Symbol im Infobereich.

**Aktualisieren:** Laden Sie das neuere Setup herunter und starten Sie es. JanuaPort wird kurz beendet und danach wieder
gestartet; läuft gerade ein Skript, beginnt das Update danach. Mit Firmenkonto melden Sie sich danach neu an. Dieselbe
Version lässt sich neu installieren; eine ältere ändert nichts.

**Entfernen:** Windows-Einstellungen, „Installierte Apps“, „JanuaPort“, „Deinstallieren“. Ihre Anmeldung und Ihre Auswahl
„Automatisch ausführen“ werden gelöscht. Auf einem Roboter-Rechner fragt das Setup, ob die Kopplung mit entfernt wird; Ihre
IT muss das Gerät zusätzlich in der Verwaltung widerrufen.

Nutzen mehrere Personen einen PC, braucht jede ein eigenes Windows-Konto und installiert JanuaPort dort selbst.

### Anleitung für die IT

Das Setup läuft im Konto der Person, die JanuaPort nutzt, auch still. Erhöht gestartet (auch aus einer
Softwareverteilung mit Adminrechten) ändert es nichts und endet mit `4`.

| Aufruf | Wirkung |
|---|---|
| `JanuaPort-Setup.exe` | Installieren oder Aktualisieren mit Dialogen |
| `JanuaPort-Setup.exe still` | dasselbe ohne Dialoge |
| `JanuaPort-Setup.exe entfernen` | Entfernen mit Rückfrage |
| `JanuaPort-Setup.exe entfernen still` | Entfernen ohne Rückfrage; eine Kopplung bleibt |
| `JanuaPort-Setup.exe entfernen still kopplung` | Entfernen samt Kopplung |

Anmeldedaten und die Auswahl „Automatisch ausführen“ gehen beim Entfernen immer mit; „Installierte Apps“ ruft die Kopie im
Programmordner (`%LOCALAPPDATA%\Programs\JanuaPort\Laeufer`) mit `entfernen` auf, für stille Läufe mit `entfernen still`.

Rückgabewert abwarten (nicht `Start-Process -Wait`: das wartet auch auf den gestarteten Läufer):

~~~powershell
$p = Start-Process .\JanuaPort-Setup.exe -ArgumentList still -PassThru
$null = $p.Handle
$p.WaitForExit()
$p.ExitCode
~~~

| Code | Bedeutung |
|---|---|
| `0` | fertig; im sichtbaren Lauf auch, wenn die Person abbricht |
| `2` | ein Skript läuft noch (still nach höchstens 10 Minuten Warten, sichtbar nach Abbruch des Wartens); nichts geändert |
| `3` | es ist schon eine neuere Version installiert; nichts geändert |
| `4` | erhöht gestartet; nichts geändert |
| `5` | Fehler, der vorherige Stand ist wiederhergestellt bzw. es wurde nichts geändert (auch unbekannter Aufruf) |
| `6` | Fehler, und JanuaPort läuft nicht oder das ließ sich nicht belegen (auch unvollständiges Entfernen) |
| `7` | ein anderes Setup läuft schon |

Bei Fehlern steht ein fester Code `S-01` bis `S-16` im Dialog und auf der Fehlerausgabe.

**Grenzen:** ein Setup gleichzeitig je Konto; ein stiller Lauf wartet höchstens 10 Minuten auf ein laufendes Skript. Startet
der Autostart über den Rückfall (Registry-Eintrag statt Aufgabe), hat er kein vorgegebenes Arbeitsverzeichnis. Nach dem
Entfernen bleibt eine Kopie des Setups im Temp-Ordner liegen. Fehlt die Microsoft-Komponente WebView2, installiert das
Setup trotzdem und weist im sichtbaren Lauf darauf hin; das Fenster öffnet dann nicht. Das Setup aktualisiert sich nicht
selbst, lädt nichts nach und installiert nicht für alle Benutzer.

## Einrichten unter Windows

Für neue Installationen ist das [Setup](#setup-unter-windows) gedacht; der folgende Weg von Hand bleibt, etwa für
Releases ohne Setup.

`desktop-runner.exe` und `jnpt-bedienfeld.exe` aus demselben Release an einen
dauerhaften Ort im Benutzerprofil in denselben Ordner legen. **Der Ordnername trägt keine
Versionsnummer**, zum Beispiel `%LOCALAPPDATA%\Programs\JanuaPort\Laeufer`: Ein Update ersetzt die
beiden Dateien in diesem Ordner und ruft `install` erneut auf, der Ordner bleibt (#1653). Das gilt für neue
Installationen; ein vorhandener Ordner wie `laeufer-057` wird nicht umgezogen und funktioniert weiter
(wer ihn umbenennen will, legt die Dateien in den neuen Ordner und ruft dort `install` auf).
Die Installation
registriert beide Dateien; Verschieben erfordert erneutes Installieren. Fehlt
die reguläre Bedienfeld-Exe, scheitert `install` vor jeder Änderung mit dem festen
Fehlercode E1. Bei weiteren Fehlern stellt es die vorherigen Autostarteinträge
und den vorherigen Startmenü-Eintrag wieder her und meldet auch Fehler einer Rücknahme. Install/Update erhalten den
lokalen Halt-Zustand. Nach jedem Tausch der Exe-Dateien `install` erneut aufrufen,
damit beide Autostarteinträge und der Startmenü-Eintrag zu den neuen Dateien passen.
Eine administrative Konsole ist nicht erforderlich.

**Startmenü (#1653):** `install` legt für den Benutzer den Eintrag „JanuaPort“ an
(`%APPDATA%\Microsoft\Windows\Start Menu\Programs\JanuaPort\JanuaPort.lnk`, kein Admin nötig; den früheren Eintrag
„JanuaPort Bedienfeld“ entfernt er). Er startet
`jnpt-bedienfeld.exe` aus dem Installationsordner mit dem Argument `zeigen`; der Autostart ruft ohne Argument und öffnet kein
Fenster. Wer im Tray-Menü „Bedienfeld schließen“ gewählt hat, holt es damit zurück; `uninstall` entfernt den Eintrag (und den Ordner `JanuaPort` im Startmenü, wenn er leer ist), auch wenn ein
Autostartweg beim Entfernen scheitert. **Läuft das Bedienfeld schon,** beendet sich ein zweiter Start sofort; mit `zeigen` bittet er das erste, sein Fenster nach vorn zu
holen (nur am persönlichen Rechner das Hauptfenster, auf einem gekoppelten Gerät der Hinweis „Roboter-Rechner“). Er zeigt keine
Sprechblase. Das Symbol sitzt im Infobereich der Taskleiste, unter Umständen hinter dem Pfeil „Ausgeblendete Symbole“.

**Symbol (#1654):** Beide Exe tragen das JanuaPort-Zeichen als Windows-Symbol (16 bis 256 px) für Explorer, Taskleiste und
Startmenü-Eintrag. Das Infobereich-Symbol des Bedienfelds behält seine Zustandsfarben (grün, gelb, rot, violett, orange): Die
Farbe trägt die Bedeutung. Herkunft und Erzeugen: [tools/icon/CLAUDE.md](tools/icon/CLAUDE.md).

Beide Exe sind GUI-Programme (`-H=windowsgui`, #1240): Die Benutzeraufgabe öffnet kein
Terminalfenster. `pair`, `install`, `status` und `uninstall` hängen sich an die Konsole des
Aufrufers, wenn die Ausgabe nicht umgeleitet ist. PowerShell wartet auf ein GUI-Programm nicht
und zeigt den Prompt vor dessen Ausgabe; `| Out-Host` lässt es warten.

~~~powershell
.\desktop-runner.exe pair --url https://anlage.example --code 0123456789abcdef.ABCD-EFGH-JKMN | Out-Host
.\desktop-runner.exe install | Out-Host
.\desktop-runner.exe status | Out-Host
.\desktop-runner.exe run        # Dauerbetrieb ohne Konsole; Ende: Abmelden oder Stop-Process -Name desktop-runner
.\desktop-runner.exe beenden | Out-Host    # schließt Läufer und Bedienfeld; Exit 3, solange ein Skript läuft
.\desktop-runner.exe uninstall | Out-Host  # entfernt Autostart beider Exe und den Startmenü-Eintrag, beendet das Bedienfeld
~~~

`beenden` (JanuaPort/januaport#2136) ist für Updates gedacht: Läuft ein Skript, wird nichts beendet (Exit-Code 3, später
erneut versuchen); sonst enden Läufer und Bedienfeld (Exit 0). Eine Anmeldung mit Firmenkonto endet dabei mit.

Den einmaligen, 15 Minuten gültigen Kopplungscode erzeugt die Anlage.
Format: <code>&lt;device_id&gt;.XXXX-XXXX-XXXX</code>: 16 kleine Hex-Zeichen,
Punkt und zwölf große Crockford-Base32-Zeichen (60 Bit Geheimnis).
I/L/O/U, Alias-Schreibweisen und Codes ohne Geräte-ID werden abgewiesen.
Bei privater CA zusätzlich <code>--ca C:\Vertrauen\anlage-ca.pem</code>
verwenden; alternativ <code>--fingerprint &lt;64-Hex-Zeichen&gt;</code>
für SHA-256 des exakten DER-Serverzertifikats. Die Optionen schließen sich aus.
Der Fingerprint ersetzt die CA-Kettenprüfung durch eine ausdrückliche
Zertifikatbindung; über einen vertrauenswürdigen Weg beschaffen.
Ohne diese Optionen gilt die normale TLS-Prüfung. HTTP ist nur an numerische
Loopback-Adressen erlaubt; der verbundene Peer wird zusätzlich geprüft.
Umleitungen und Umgebungsproxys sind gesperrt. Kein Abschaltschalter für TLS.

**Fristen im Geräteclient (JanuaPort/januaport#1426):** Heartbeat, Claim, Report und die übrigen kurzen Aufrufe warten
höchstens 30 s auf den Antwortkopf und 40 s insgesamt. Der Paketabruf hat keine Gesamtfrist, sondern eine
Stillstandsfrist: 30 s ohne ein einziges empfangenes Byte (vor dem Kopf wie im Körper) brechen ab. Ein großes Paket
(bis 128 MiB) an einer langsamen, aber stetigen Leitung kommt deshalb an. Stillstand und Netzfehler im Körper zählen als
offline (der nächste Abgleich versucht es erneut), nie als Protokollfehler; Größe, Hash und Format bleiben Protokollfehler.
Ebenso gilt eine Serverstörung des Kerns (HTTP 5xx) als offline (#1537): Es greift die Offline-Kulanz oder `refused/offline`,
nie `refused/hash`. Ein 5xx beim Paketabruf trifft weiter nur diesen Pin.
Halt und Beenden brechen den Abruf sofort ab. Werkzeugaufrufe eines Laufs (Skript, `januaport.call`) haben ebenfalls keine
Gesamtfrist im Client: Es gilt die Zeitgrenze des Laufs (Wandzeit, `timeout_s`, höchstens 86400 s), die der Kontext des Laufs
trägt. Ohne Deadline im Kontext ist 86400 s die Obergrenze.

Credential und Ed25519-Key liegen DPAPI-CurrentUser-verschlüsselt mit Entropie
unter <code>%LOCALAPPDATA%\JanuaPort\desktop-runner\</code>. Der DACL erlaubt
ausschließlich dem eigenen Nutzer Zugriff; die Prüfung vergleicht binäre SIDs,
Rechte und Vererbungsflags unabhängig von SDDL-Aliasnamen. Adminrechte sind
für Kopplung und DPAPI nicht erforderlich und werden dort nicht abgewiesen.
Junctions in bestehenden Pfadkomponenten werden abgewiesen.
Ein leerer Anlagenschlüssel oder
der öffentliche RFC-8032-Testschlüssel aus den Goldens wird abgewiesen;
dabei wird nichts gespeichert und eine bestehende Kopplung bleibt unverändert.
Erneutes erfolgreiches Koppeln
ersetzt den alten Vertrauensbereich einschließlich aller lokalen Ergebnisse.
Einen laufenden Läufer vorher beenden.

Zwei COM-Benutzeraufgaben starten bei Anmeldung des eigenen Kontos:
`JanuaPort-Desktop-<SID>` den Läufer mit `run`, `JanuaPort-Bedienfeld-<SID>`
das Bedienfeld ohne Argumente, Credential oder gesetzte Umgebung. Beide nutzen
InteractiveToken, LeastPrivilege, unbegrenzte Laufzeit, drei Neustarts mit
einer Minute Abstand, IgnoreNew, ohne Akku-Bedingungen. Bei verweigerter
Registrierung durch Zugriffsschutz/Richtlinie meldet die Installation deutlich
den Rückfall auf HKCU Run. Dort fehlt die automatische Wiederaufnahme nach
Absturz. Die HKCU-Run-Werte heißen `JanuaPortDesktopLaeufer` und
`JanuaPortBedienfeld`. Deinstallation entfernt COM und HKCU Run für beide Exe und den Startmenü-Eintrag,
beendet ein laufendes Bedienfeld aus diesem Ordner für den eigenen Benutzer,
hebt den Schreibschutz der Umgebungen unter `envs\` auf (JanuaPort/januaport#1780) und
lässt die DPAPI-Dateien einschließlich Halt, Kopplung und unbestätigten Ergebnissen
liegen. Einen laufenden Läufer nötigenfalls über die Aufgabenplanung beenden.
Status zeigt nur Kopplungs-/Installations-Bools (während einer Anmeldung mit Firmenkonto steht dort ebenfalls `gekoppelt=true`,
weil er keine Zustandsdateien öffnet); installiert verlangt beide Exe;
Fehlerausgaben enthalten feste Codes.

## Betrieb und Python-Pakete unter Windows

Pins gehören zu geraet:<device_id>. Das erwartete Konto ist ein Windows-Name
(DOMÄNE\Benutzer). Konto, aktive WTS-Sitzung (auch gesperrt, nicht getrennt),
optional Leerlauf und geprüfte Pakete werden ausschließlich lokal geprüft.
Fehlt bei passendem Konto und aktiver Sitzung nur der Leerlauf der Startregel,
lautet die Verweigerung `refused/idle`, sonst `refused/account`; beides vor
jedem Prozessstart, Lauf-Verzeichnis und Laufmarker. **Voraussetzung: ein Kern
mit #1245 K** (nimmt `idle` an); der Kern wird vor dem Läufer aktualisiert. Ein
alter Kern antwortet 400 und der Läufer verwirft das Ergebnis nach zehn
Versuchen gezählt (siehe „Ergebnisse“); er deutet `idle` nie in `account` um.
**Ausnahme (JanuaPort/januaport#1354):** Ein Setup, das der Mensch im Bedienfeld startet, braucht den Leerlauf nicht,
denn schon der Klick setzt ihn auf null. Aktive Sitzung, Konto gleich `expected_account`, Halt und Pause, Netz,
vorhandene Umgebung und die Serverprüfung der Pipe gelten unverändert; fehlt Konto oder Sitzung, lautet die
Ablehnung `account`. Zeitplan- und Ad-hoc-Läufe bleiben unter `idle`. Das Merkmal „aus dem Bedienfeld“ gibt es nur
im Arbeitsspeicher, nicht im Draht und nicht über einen Neustart hinweg.
**Zweite Ausnahme (JanuaPort/januaport#1649 A):** Ein vom Menschen am Gerät freigegebener Folgelauf braucht den Leerlauf ebenfalls nicht,
zusätzlich muss die Sitzung ungesperrt sein, und es startet nur der freigegebene Pin (Einzelheiten unter „Folgelauf am Gerät freigeben“).
Jeder andere Pin im selben Auftrag endet mit `refused/folgelauf`.
Heartbeat alle 60 Sekunden: nur contract, ready, runner_version, manifest_seq.

Ed25519, eigene Geräte-ID und steigende Sequenz sichern das Manifest.
Ablehnungen erhalten alten Stand und Gnadenfrist. Lokaler Fünf-Feld-Cron
verwendet robfig/cron/v3 und eingebettete IANA-Zeitzonendaten. Eine Minute vor
fälligen Slots werden Manifest und geänderte Pakete synchronisiert.
Slot und Laufmarker werden gemeinsam dauerhaft gespeichert. Verpasste Minuten
bilden keinen Rückstau. Ad-hoc-Aufträge kommen über jobs/claim; ist das lokale Manifest älter als die
Sequenz des Auftrags, holt der Läufer es einmal nach. Bei Netzfehlern, HTTP 429 oder 5xx endet der Auftrag
mit `refused/offline`, bei fehlendem Pin oder zu alter Sequenz mit `refused/manifest`. Beide Laufarten
teilen einen Platz. Offline laufen nur werkzeuglose Pins, wenn
<code>max(Uhr, persistente Uhrmarke) - letzter erfolgreicher Sync &lt; grace_hours</code>.
Die Pinfrist hat Vorrang vor der Gerätefrist (1–72 Stunden, auch längere Fristen).
Gleichheit und fehlender Sync verweigern den Start. Die DPAPI-Datei <code>clock</code>
übersteht Neustarts; die Marke läuft während des Prozesses monoton weiter.
Ein Uhr-Rücksprung setzt die Frist nicht zurück. Eine defekte Uhrmarke sperrt.
Nach Ablauf steht der feste Logcode <code>7 1</code> im lokalen Log. Offline-Versuche
werden mit <code>ran_offline:true</code> nachgemeldet, auch bei Verweigerung.
Das Kernarchiv berücksichtigt die längste wirksame Pinfrist plus 24 Stunden
Nachmeldepuffer; das Journal verfällt nicht.
Ungültige Signaturen zählen nicht als Netzausfall. Verweigerungen werden journalisiert.

Der Pin enthält jnpt-desktop.yaml, Python-Dateien, eine exakt erlaubte
embeddable-ZIP aus [python-allowlist.json](contract/python-allowlist.json)
und gegebenenfalls requirements.lock mit wheels/*.whl. Der Client lädt
Python/Wheels ausschließlich als Bestandteil des Gitpakets von der Anlage,
ohne Paketinstaller. Git-IDs einschließlich SHA-1DC, exakte Objektmenge,
Windows-Pfade, Wheel-SHA-256 und Runtime-Allowlist werden geprüft.
Wheels: native mit `win_amd64` und `cp312` auf Python 3.12 bzw. `cp313` auf Python 3.13;
ABI `none`, `abi3` oder das jeweilige Interpreter-Tag. Python 3.13 akzeptiert zusätzlich `cp312`/`abi3`.
Reine Wheels: Python-Tag nur `py2`/`py3` mit `py3`, ABI genau `none`, Plattform genau `any`;
auch `cp312`-/`cp313`-Wheels mit passendem Interpreter-Tag und ABI `none` dürfen Plattform `any` tragen.
Alle Varianten brauchen ihren SHA-256 im Lock.

**Geteilte Bibliothekspakete** (auch Linux-Server): Statt eines eigenen Locks
nennt <code>requirements</code> einen Paketordner desselben Repositorys,
<code>pakete/&lt;name&gt;/&lt;nummer&gt;/requirements.lock</code> (Name
<code>[a-z0-9][a-z0-9_-]{0,62}</code>, Nummer <code>[1-9][0-9]{0,5}</code>). Darin liegen nur
<code>requirements.lock</code> und <code>wheels/*.whl</code>; der Skriptordner hat dann
weder eigenes Lock noch <code>wheels/</code>. Skript und Paket kommen aus demselben
gepinnten Commit und zusammen in einer Antwort, höchstens 128 MiB. Unter Windows
wandern Lock und Wheels nur in die Umgebung, nicht in den Skriptordner. Es braucht
ein Gateway mit Paketunterstützung für Geräte.

Umgebungen: <code>envs\&lt;commit&gt;-&lt;SHA256-des-Pfads&gt;\</code>.
Die ._pth aktiviert site nicht; .pth-Hooks laufen nicht automatisch.
<code>python.exe -I -B bootstrap.py</code> wird suspendiert erzeugt,
dem Job Object zugeordnet und erst danach fortgesetzt. Wandzeit, Abbruch
und Job-Close beenden den Prozessbaum. Vor jedem Start werden Paket und
Umgebungsdateien nachgerechnet; die Vergleichsliste liegt DPAPI-geschützt
außerhalb der Umgebung. Zusätzliche/geänderte Dateien verweigern den Lauf.
Bricht der Läufer ab, nachdem eine Umgebung nach `envs\` umbenannt, ihr Siegel aber noch nicht gespeichert war
(#1425), ist das Verzeichnis ein unfertiger eigener Stand: Der nächste Abgleich lädt und prüft das Paket neu und ersetzt
ihn vollständig (ohne Verweisen zu folgen). Ist dagegen ein Siegel gespeichert, bleibt ein abweichendes Verzeichnis
Manipulation (`refused/hash`) und wird nie still repariert.

**Fertige Umgebungen sind für die Person nicht beschreibbar (JanuaPort/januaport#1780).** Nach dem Verschieben
nach `envs\` und vor dem Speichern des Siegels setzt der Läufer auf den Ordner eine geschützte, vererbte Eintragung:
Lesen, Ausführen und Löschen, dazu das Recht, die Rechte zu ändern. Schreiben, Anhängen und Anlegen fehlen. Löschen
bleibt erlaubt, damit auch eine ältere Fassung die Umgebung räumen kann; eine Umgebung mit fehlenden Dateien gilt nicht
als fertig (`refused/hash`). Der Läufer löst die Rechte vor dem Aufräumen und Neubau, bei Widerruf und Neukopplung und bei `uninstall`. Beim Start von `run` holt er die Rechte an
vorhandenen Umgebungen nach (Abbruch dazwischen, Bestand älterer Fassungen). Scheitert das Setzen beim Bauen, entsteht
kein Siegel und der Pin ist nicht bereit; scheitert das Nachholen beim Start, steht `10 2` im Log und der Start geht
weiter. `__pycache__` entsteht ohnehin nicht (`-B`). Ein Skript oder eine Bibliothek, die neben sich Zwischendateien
ablegen will, bekommt einen Zugriffsfehler und muss nach `TEMP` ausweichen.

**Rückweg auf eine ältere Fassung:** Der Schreibschutz braucht dafür keinen eigenen Schritt. Eine ältere Fassung kennt
ihn nicht, darf die Dateien aber löschen und kann deshalb aufräumen, widerrufen und neu koppeln. Andere Grenzen des
Rückwegs bleiben (gespeicherter Abgleich, siehe „`jnpt.element` und `oberflaeche.json`“).

**Skripte bekommen ein privates TEMP.** Jeder Lauf erhält ein frisches, leeres
Verzeichnis <code>%LOCALAPPDATA%\JanuaPort\desktop-runner\tmp\&lt;Lauf-ID&gt;\</code>
(Lauf-ID: SHA-256 des Lauf-Schlüssels). Es ist <code>TEMP</code>, <code>TMP</code>
und Arbeitsverzeichnis des Skripts, trägt dieselbe private DACL wie der
Läufer-Ordner und wird nach dem Lauf **gelöscht**, nachdem der Prozessbaum beendet
ist; Reste eines Absturzes räumt der Läufer beim Start ab. Nichts überlebt einen
Lauf, es gibt keine Größenbremse (Wandzeit, eigene Platte). Wer Daten behalten
will, übergibt sie als Ergebnis an Werkzeuge der Anlage. Aufräumen und Start-Besen
steigen nie in Junctions oder Symlinks ein, auch nicht in solche, die das Skript
selbst angelegt hat. Schreiben ins Pin-Verzeichnis oder die Umgebung bleibt
verboten: Die Rechte lassen den Versuch mit einem Zugriffsfehler scheitern. Löscht ein Skript Dateien oder hebt es die
Rechte auf und ändert etwas, verweigert die Prüfung vor dem nächsten Start mit `refused/hash`.
`LOCALAPPDATA`, `USERPROFILE` und `APPDATA` fehlen in der Kind-Umgebung; wer sie
braucht, nimmt TEMP.

januaport.input und januaport.call stehen zur Verfügung. MCP läuft über
private vererbte Pipes und den Läufer. Lauf-Token bleiben außerhalb von
Kind-Umgebung und Argumenten. stdout/stderr werden verworfen. januaport.log
ist im Windows-Läufer wirkungslos. Das Drahtfeld log bleibt dort leer.
Das ist eine Einschränkung gegenüber dem erlaubten begrenzten Laufprotokoll.

Zusätzliche Ressourcendeckel: 30.000 Dateien, 300 MiB entpackte Umgebung,
128 MiB je Datei, 40.000 ZIP-Einträge, höchstens 64:1 oberhalb 1 MiB und
30.000 Baum-Besuche. ZIP64 und mehrteilige ZIPs werden abgewiesen.
Sehr lange Benutzerprofilpfade können Windows-Ladegrenzen erreichen;
ein fehlgeschlagener Prozessstart wird als internal gemeldet.

## Ergebnisse, Neustart und C4

Alle Ergebnisse gehen zuerst ins lokale Journal (Windows: DPAPI; Linux:
HMAC-SHA256 und Dateirechte) und ausschließlich über
runs/result zurück; jobs/{id}/result ist kein Alias. Erst 204 entfernt den
Eintrag, Transportfehler und 409 behalten ihn. Ausnahme: Weist der Kern das
älteste Ergebnis zehnmal in Folge mit HTTP 400 ab (es wird auch beim elften Mal
abgewiesen, etwa weil ein alter Kern `refused/idle` nicht kennt), verwirft der
Läufer genau dieses Ergebnis. Der Verlustzähler steigt, das Log erhält die feste
Zeile `5 <Zähler>`, nachfolgende Ergebnisse werden zugestellt. Vor dieser Grenze
blockierte ein solches Ergebnis den Rückstau dauerhaft. Der Versuchszähler lebt
nur im Speicher. Jeder andere Fehler (409, 429, 503, Netz) setzt ihn zurück und
verwirft nie. Der veröffentlichte Ciphertext
einschließlich Marker, Slot-Merkern und Verlustzähler bleibt bei höchstens
200 Ergebnissen/16 MiB. Verdrängung erhöht den dauerhaften Zähler.
Atomare Dateierneuerung benötigt kurzzeitig zusätzlichen Platz für die
geschützte Ersatzdatei. Ein beim Neustart offener Lauf wird interrupted
und nicht erneut gestartet.

401 revoked stoppt laufende Prozesse und löscht Credential, Pakete, Umgebungen,
Manifest und Journal; die Löschung folgt keiner Junction und keinem Symlink, auch
nicht in einem Lauf-Verzeichnis. Offline wird Widerruf erst beim Kontakt bekannt; bis
dahin gilt die Gnadenfrist. Schlüsselrotation in v1 braucht neue Kopplung.

**Workstation-Skripte handeln mit den Rechten der angemeldeten Person.**
Das Job Object ist keine Sicherheits- oder Netzwerksandbox. Der Client selbst
kommuniziert nur mit seiner Anlage; Skriptcode hat weiterhin die OS- und
Netzwerkrechte dieser Person. DPAPI CurrentUser schützt nicht vor Zugriff auf
dieselbe Benutzersitzung, auch nicht vor Veränderungen während eines Skripts.
Dienstlogs enthalten nur feste numerische Codes/Zähler, fünf Dateien zu je
1 MiB; keine Eingaben, Skriptlogs, Token, Konten oder Leerlaufzeiten. Codes:
1 gestartet, 2 Sync fehlgeschlagen, 3 verweigert, 4 abgeschlossen, 5 Ergebnis
verworfen (Zähler), 6 Rest eines Lauf-Verzeichnisses blieb liegen,
7 Offline-Start verweigert (K8: Frist oder Werkzeugbindung),
8 lokale Halt-Störung (Datei unlesbar/ungültig oder Speicherung fehlgeschlagen),
11 Folgelauf (n=1: der Kern hat die Freigabe im Claim abgelehnt, 400 `folgelauf_ungueltig`),
12 Sofortstart (n=1: der Kern hat den Modus im Claim abgelehnt, 400 `sofort_ungueltig`).

**Unter Windows ist ein Gerät eine Vertrauensdomäne (SEC D4 A1).** Ein Skript läuft als
derselbe Nutzer wie der Läufer. Es kann deshalb den DPAPI-geschützten
Geräte-Token öffnen und über einen eigenen Prozess `runs/start` für einen
fälligen Slot eines anderen Pins auf demselben Gerät aufrufen. Alle Pins eines
Geräts teilen damit ihr Vertrauen und ihre Werkzeugrechte. Wer getrennte
Werkzeugrechte braucht, nimmt getrennte Geräte bzw. getrennte Konten.

**Gefiltertes Token für Skripte (JanuaPort/januaport#1780, Teil 1).** Ein Skript startet mit einem eingeschränkten
Token: Die Gruppe `LOCAL` (S-1-2-0) kann nur noch verweigern, und alle Privilegien außer dem zum Durchqueren von Ordnern
fehlen. Die übrigen Gruppen, Integrität, Fenster-Station und Desktop bleiben; Kindprozesse des Skripts erben das Token.
Scheitert das Filtern, startet das Skript nicht. **Das ist noch keine Grenze:** Kein Objekt des Läufers verlangt bisher
`LOCAL`, der Absatz oben gilt unverändert. Restwege auch mit dem Schreibschutz der Umgebung:

- Ein Skript derselben Person kann die Rechte an `envs\<key>` selbst wieder ändern.
- Es kann Dateien der Umgebung löschen oder hinausschieben. Austauschen kann es sie so nicht, aber der Pin startet dann
  nicht mehr, bis ein neuer Commit des Pins oder eine neue Kopplung die Umgebung neu aufbaut.
- Der Ordner `envs\` darüber bleibt beschreibbar, ein Skript kann `envs\<key>` umbenennen und einen eigenen an die Stelle
  setzen. Vor jedem Start rechnet der Läufer weiter gegen das Siegel.
- Ein Skript kann einen Prozess mit dem Explorer als Elternprozess starten; dieser bekommt das volle Token. Dasselbe
  gilt für Prozesse, die über COM, Aufgabenplanung oder WMI entstehen.
- Läuft der Läufer erhöht, bleibt auch das Skript erhöht.

## Prüfung und Release

~~~powershell
$env:CGO_ENABLED='0'
$env:GOOS='windows'
$env:GOARCH='amd64'
go build -trimpath -ldflags=-H=windowsgui -o desktop-runner.exe .
go build -trimpath -ldflags=-H=windowsgui -o jnpt-bedienfeld.exe ./cmd/bedienfeld
go vet ./...
go test ./...
Push-Location contract
go test ./...
Pop-Location
~~~

Native Taskprobe ausdrücklich mit
<code>go test ./internal/platform -run TestWindowsAufgabeOhneAdmin</code>
aktivieren, ohne erhöhte Rechte; sie erstellt und entfernt isolierte Testaufgaben
und Run-Werte für beide Exe, ohne sie auszuführen.
Die Python-Startproben (auch TEMP je Lauf samt Junction im Kind) erwarten die
unveränderte Allowlist-ZIP in .probe/.
Windows-CI beschafft und prüft sie. probe/mutations.py entfernt Sperren
einzeln, verlangt echte rote Tests und stellt Quellen byte-genau wieder her;
nur bei exklusivem Zugriff ausführen. task-standard-user.ps1 erzeugt nur auf
GitHub-Runnern ein temporäres Standardkonto.

Tag desktop-runner-vX.Y.Z läuft als Kette (JanuaPort/januaport#2136), jeder Signierschritt über Azure OIDC/Microsoft
Artifact Signing im Environment release-signing (nur für Tags desktop-runner-v* freigegeben):

1. `build`: beide Exe ohne CGO und mit `-H=windowsgui`, ohne Signatur.
2. `sign`: beide Exe signieren, je Exe Existenzprüfung und `signtool verify /pa`.
3. `setup-build` (kein Environment, kein `id-token`, nur `contents: read`): `tools/signatur-pruefen.ps1` verlangt für beide
   signierten Exe eine gültige Signatur mit Unterzeichner genau `JanuaPort GmbH`; erst dann baut `tools/setup-bauen.ps1` das
   Setup mit diesen Dateien, ihren Prüfsummen und der Version des Tags und prüft, dass beide byte-gleich darin stehen.
4. `setup-sign`: signiert **nur** das Setup (die Exe liegen nicht im Signierordner), prüft Signatur und Herausgeber aller drei Dateien und schreibt
   `SHA256SUMS` über alle drei Dateien. Kein Checkout, kein Code aus dem Repo.
5. `publish`: prüft `SHA256SUMS` und noch einmal, dass beide Exe byte-gleich im signierten Setup stehen; Provenance und
   Release tragen alle drei Dateien.

Fehlt eine Datei oder SIGNING_PROFILE, ist eine Signatur ungültig oder scheitert ein Schritt, bricht das Release ab; ein
unsigniertes Release gibt es nicht. Ob Signatur und Freigabe des zweiten Signierschritts durchlaufen, zeigt erst das erste
Release mit Setup. Der Wächter `scripts/check-release-setup.sh` hält Reihenfolge und Rechte fest (Tabellentest in
`desktop-runner.yml`).

### Release auslösen (JanuaPort/januaport#1682)

Zwei Wege, ein Bau-Pfad (Tests, Bau, Signatur, Provenance, Veröffentlichung); beide enden in einem
**Pre-Release** (`prerelease: true`, `make_latest: "false"`):

Vor dem Auslösen: [Prüfpunkt je Läufer-Release: Python-Allowlist](CLAUDE.md#benannte-grenzen), das Ergebnis steht im Release-Eintrag.

1. **Tag-Push** `desktop-runner-vX.Y.Z` (lokal, Admin; der Tag liegt vor dem Lauf).
2. **Dispatch** (Cloud-Brains, ohne Tag-Push). Der Job `tag` löst `ref` einmal zu einer vollen SHA auf und prüft
   mit `scripts/release-tag-check.sh`: Version `^[0-9]+\.[0-9]+\.[0-9]+$`; die SHA liegt auf `origin/main` (kein
   `release/*`, SEC B1); der Tag existiert weder lokal noch am origin (nie überschrieben); `CHANGELOG.md`
   hat am `ref` einen Abschnitt `## <version>`. Der Abschnitt ist die Nachricht des **annotierten** Tags, der auf genau
   diese SHA kommt. Danach startet der Job diesen Workflow auf dem Tag; der Bau läuft also wie beim Tag-Push
   (Environment `release-signing`, Provenance-Quelle `refs/tags/desktop-runner-vX.Y.Z`). Der Dispatch gilt nur auf `main`;
   die Eingaben gehen nur über `env:` an die Skripte (L1).

~~~sh
# Abschnitt "## 0.6.2 — <Datum> (…)" steht im CHANGELOG auf main; dann:
gh api -X POST repos/JanuaPort/januaport-plugins/actions/workflows/desktop-runner-release.yml/dispatches \
  -f ref=main -f 'inputs[version]=0.6.2'          # optional: -f 'inputs[ref]=<volle SHA>'
~~~

Schlägt der Lauf nach dem Anlegen des Tags fehl (der Tag bleibt, Tags werden nie überschrieben), startet man den Bau
nach: `gh workflow run desktop-runner-release.yml --ref desktop-runner-v0.6.2 -f version=0.6.2`.

**Voraussetzung (Admin-Einstellung des PO):** Das Ruleset `desktop-runner-tags-nur-admins` verbietet für
`refs/tags/desktop-runner-v*` Anlegen, Ändern und Löschen und lässt nur die Repo-Rolle Admin durch. Der Tag-Job läuft
mit `GITHUB_TOKEN` (github-actions) und scheitert daran, bis das Ruleset für **GitHub Actions** einen Bypass erhält
(nur für Anlegen genügt der Bypass, Ändern und Löschen sollen weiter verboten bleiben). Das Ruleset wird nicht umgangen.

### Auf Latest heben

Der Kern verlinkt den festen Download
`https://github.com/JanuaPort/januaport-plugins/releases/latest/download/desktop-runner.exe`
(#1645, #1652). Ein Pre-Release wird nie Latest; das ausdrückliche Heben (`prerelease=false`, `make_latest=true`)
macht nur der Workflow `desktop-runner-promote.yml` (nur Dispatch auf `main`, keine GitHub-Environment). Pflicht-Eingabe
`po_freigabe` ist die https-URL des Threads/Kommentars mit dem PO-Ja; sie steht im Job-Summary und wird an die
Release-Notizen angehängt („Auf Latest gehoben, PO-Freigabe: …“). `scripts/release-promote-check.sh` prüft vorher: Release
`desktop-runner-v<version>` existiert, ist kein Draft, ist ein Pre-Release und hat `desktop-runner.exe`,
`jnpt-bedienfeld.exe`, `SHA256SUMS` und `provenance.jsonl`, ab Versionen nach 1.2.0 zusätzlich `JanuaPort-Setup.exe`
(bis 1.2.0 darf kein Setup dabei sein). Dann lädt der Workflow diese Dateien, prüft `SHA256SUMS` streng (genau die EXE
des Releases, je einmal, `sha256sum --check --strict`) und den Herkunftsnachweis jeder EXE
(`gh attestation verify`, Aussteller `desktop-runner-release.yml`, Quelle `refs/tags/desktop-runner-v<version>`). Erst
danach hebt er. Zum Schluss muss `releases/latest` der gehobene Tag sein, und die Digests seiner Dateien
(`assets[].digest`) müssen den geprüften Dateien entsprechen (#2163). Scheitert diese letzte Prüfung, ist das Release
**schon Latest**: Der Lauf ist rot, der Workflow nimmt nichts zurück; dann die Dateien am Release prüfen und das
vorherige Release von Hand wieder auf Latest setzen.

~~~sh
gh api -X POST repos/JanuaPort/januaport-plugins/actions/workflows/desktop-runner-promote.yml/dispatches \
  -f ref=main -f 'inputs[version]=0.6.2' -f 'inputs[po_freigabe]=https://…'
~~~

Jede andere GitHub-Release in diesem Repo setzt `make_latest=false`; `scripts/check-release-latest.sh` prüft das im
Workflow `release-latest` (dort laufen auch die Tabellentests der Release-Skripte und der L1-Wächter
`scripts/check-release-inputs.sh`).

L6: `python probe/l6_mutations.py` im exklusiven Container `l6-test` mit Go 1.26.12.
Elf kompilierende Mutanten für Installation, Rücknahme, Argumente und Release;
Containerquellen werden wiederhergestellt. Lokal kein Installtest/GUI-Start,
nur Windows-Cross-Build und PowerShell-Syntax. Windows-CI startet der LEAD.

Native Windows-Mutationen zusätzlich: probe/mutations-windows.ps1 (ohne Admin).

## Installationstest

Der manuelle Workflow `.github/workflows/desktop-runner-installtest.yml` prüft die
Client-Installation ohne PO und ohne PO-Gerät auf einem frischen `windows-latest`.
`workflow_dispatch` nimmt `version` ohne `v` entgegen, Standard `0.1.0`.
Die Probe ist Stufe 2 „Gemeinsam bauen“, nicht release-blockierend; kein Zeitplan,
Mehrgeräte- oder Lasttest. Die Logik liegt in `probe/installtest.ps1`.

GATE richtet vor dem Lauf das Environment `showcase-installtest` ein: ausschließlich
Branch `main` freigeben und einen erforderlichen Reviewer setzen (kein Selbstreview).
Diese GitHub-Einstellungen sind Voraussetzung und werden nicht durch die YAML-Datei
angelegt. Der Auftraggeber übernimmt Push und Dispatch von `main` nach Review.
GATE legt auf dem Showcase ein frisches Windows-Gerät und einen Test-Pin mit
synthetischem `print`, ohne Werkzeuge, Zugangsdaten oder Kundendaten an. Geräteart
`workstation`/`dedicated`, Startpolicy `always`; ein Ad-hoc-Auftrag muss zusätzlich
für das Gerät bereitstehen. Pin allein bedeutet noch keine Zustellung.
Unmittelbar vor dem Lauf erzeugt GATE den einmaligen, kurz gültigen Kopplungscode
per Showcase-CLI und setzt ihn als Environment-Secret `SHOWCASE_PAIR_CODE`.
Danach löscht GATE das Secret auch bei fehlgeschlagenem/abgebrochenem Lauf.

Ab 0.4.0 prüft die Probe beide Exe zusammen; ältere Releases mit nur einer Exe
werden abgewiesen. Im unveränderten manuellen Workflow die Version ausdrücklich
auf das neue Release setzen (der historische Standard bleibt 0.1.0).
Die Probe lädt beide Exe, `SHA256SUMS` und `provenance.jsonl` aus dem öffentlichen Release
in `JanuaPort/januaport-plugins`. Führt `SHA256SUMS` als dritte Zeile `JanuaPort-Setup.exe`, lädt sie auch das Setup,
prüft nur dessen Prüfsumme und legt es daneben; ausgeführt wird es nicht. Vor jeder Ausführung verlangt sie SHA-256,
Authenticode-Status `Valid`, den Herausgeber `JanuaPort GmbH` und
`gh attestation verify` mit Repository, Release-Workflow und Tag als Herkunft.
GitHub-Tokenrechte: nur `contents: read` und `attestations: read`.
Anschließend erstellt sie wie die Taskprobe ein temporäres Standardkonto,
lädt dessen Profil und legt beide geprüften Exe dauerhaft unter
`%LOCALAPPDATA%\JanuaPort\installtest\<version>\` ab.
Koppeln und Installieren laufen ohne Adminrechte; `status` muss
`gekoppelt=true installiert=true` ausgeben. Beide Installationswege zählen:
COM-Benutzeraufgabe und der vom Läufer gemeldete Richtlinien-Rückfall auf HKCU Run
werden für jede Exe geprüft; die Bedienfeld-Aufgabe und ihr Run-Wert müssen ohne
Argumente auf die richtige Datei zeigen.

Der Code liegt im Skript als `SecureString` vor und wird dem Standardkonto über
eine Named Pipe übergeben, deren DACL nur dieses Konto und den CI-Hauptnutzer
zulässt. Er wird nicht als Klartextdatei abgelegt und nicht ausgegeben;
Prozessausgaben werden auch im Fehlerfall abgefangen, Fehler bleiben fest.
**Grenze von Windows v0.1.0:** `pair` unterstützt ausschließlich `--code`, kein stdin.
Der Code ist während dieses kurzen Prozessstarts in dessen Argumentliste sichtbar.
Die stdin-Unterstützung im Linux-Server gilt nicht für die Windows-EXE.

`install` startet den Läufer erst bei der nächsten Anmeldung. Deshalb startet die
Probe zusätzlich `run` im selben Standardkonto und beobachtet ihn fünf Minuten.
Sie prüft Prozess und `status` und liest ausschließlich das lokale DPAPI-geschützte
Manifest, um einen erfolgreichen Sync als Lebenszeichen des Anlagenkontakts zu
erkennen. Ohne Sync wird der Lauf rot. Das ist kein Nachweis eines bestätigten
Heartbeats und kein `ready`-Nachweis. Der Beobachtungszeitraum bleibt für GATEs
serverseitige Prüfungen offen.

**Auftragsabschluss lokal nicht zuverlässig beobachtbar:** `status` zeigt nur die
beiden Bools. Das DPAPI-Journal enthält unbestätigte Ergebnisse; nach HTTP 204 wird
der Eintrag sofort gelöscht. Ein Polling könnte das `ok` verpassen. Die Probe liest
deshalb keine Auftragsinhalte und behauptet keinen lokal belegten Auftragsabschluss.
GATE belegt auf dem Showcase Lebenszeichen, Auftrag `ok`, Audit ohne Inhalt sowie
den Admin-Abbruch eines zweiten, absichtlich langen Pins. Dessen tatsächliche
Endklasse dokumentiert GATE: der aktuelle Heartbeat-Abbruchpfad liefert `cancelled`;
`interrupted` bezeichnet im Windows-Code einen beim Neustart offenen Laufmarker.

**Weitere Voraussetzung für die Auftragsbelege:** Der Läufer verlangt eine aktive
WTS-Sitzung und ein exakt passendes `expected_account` (`DOMÄNE\Benutzer`). Das
temporäre Konto heißt zufällig `JnptIT…`; die Hosted-CI garantiert keine aktive
Benutzersitzung dafür. Diese Probe umgeht weder Konto- noch Sitzungsprüfung.
Auftrags- und Abbruchbelege sind deshalb auf Hosted-CI nicht garantiert und müssen
gegebenenfalls auf einem dafür eingerichteten Test-PC erfolgen. Die CLI sendet
keinen Kontonamen; GATE muss die Konto-/Sitzungsvoraussetzungen separat herstellen.

Nach `install` prüft die Probe zusätzlich den Startmenü-Eintrag des Testkontos
(`Assert-InstalltestStartMenu`: Datei da, Ziel gleich der installierten `jnpt-bedienfeld.exe`, keine Argumente, deren Ordner als
Arbeitsordner, #1653); nach `uninstall` darf er nicht mehr da sein (`Assert-InstalltestStartMenuClean`, auch im Cleanup-Lauf).
In `finally` laufen `uninstall`, das Beenden des explizit gestarteten Prozesses und
die Abfrage der Aufgabenplanung über COM sowie von HKCU Run. Jede verbleibende
eigene Autostartregistrierung und jeder verbleibende Startmenü-Eintrag macht den Test rot. Ein zweiter Cleanup im Standardkonto
deckt auch einen vom Skript zeitlich abgebrochenen Worker ab. Harter Runnerverlust
kann `finally` verhindern; GATE räumt dann das Showcase-Gerät trotzdem auf.
GATE entfernt nach dem Lauf das Gerät und belegt, dass es verschwunden ist und
seine Credentials ungültig sind. `uninstall` allein widerruft keine Credentials.

Manuell auf einem frischen Windows/amd64-Testprofil ohne Administrator-Mitgliedschaft
mit PowerShell 7 und aktueller GitHub CLI (`gh attestation verify` einschließlich
`--source-ref` verfügbar):

~~~powershell
./probe/installtest.ps1 -Version 0.4.0 -Code (Read-Host 'Showcase-Code' -AsSecureString)
~~~

Ein bereits benutztes Läuferprofil oder vorhandener Autostart wird abgewiesen,
damit eine bestehende Kopplung erhalten bleibt. EXE und lokaler Zustand bleiben
nach Deinstallation im Testprofil; Showcase-Widerruf und Profilentsorgung sind
Betreiberaufgaben. `-CreateStandardUser` ist ausschließlich für GitHub-CI gedacht.

Nicht belegt: SmartScreen/Zertifikatreputation auf einem echten Arbeitsplatz-PC,
Firewall, Proxy und Virenschutz beim Pilot sowie der Linux-Server-Läufer (#1195).
Offline-Verifikation ohne Release-/Showcase-Zugriff:
`./probe/installtest-tests.ps1`; Mutationen mit echten Windows-Adaptern:
`./probe/installtest-mutations.ps1`. Mutanten laufen als isolierte Skriptkopien;
der Produktionsquelltext bleibt bytegleich. Der negative Admin-Kontotest samt Mutation
braucht ein Admin-/UAC-Konto und läuft im Windows-CI; lokale Standardkonten melden einen Skip.

GATE prüft die Provenance-Abweisung separat am echten `gh`-Adapter: Release-EXE und
`provenance.jsonl` in einem Verzeichnis bereitstellen, dann mit GitHub-CLI-Zugang
`./probe/installtest-mutations.ps1 -ReleaseDirectory C:\Probe\release -ReleaseVersion 0.1.0`
aufrufen. Erst muss die unveränderte EXE die Herkunftsprüfung bestehen; anschließend
muss eine Kopie mit angehängtem Byte abgewiesen werden. Der entsprechende Mutant
überspringt die Herkunftsprüfung und muss rot werden. Diese optionale Probe führt
`gh`, aber keine Release-EXE aus; ohne `-ReleaseDirectory` bleibt sie sichtbar übersprungen.

## Linux-Server-Modus

Nur Geräteart `server`, Startpolicy `always`, Vertrag 7 mit Rückfall auf 6. **Kern vor Läufer aktualisieren.** Der Läufer holt Manifest,
Aufträge und Abbrüche selbst ab; er öffnet keinen Port. Ein gemeinsamer Laufplatz
für Ad-hoc und Zeitpläne, pro Lauf ein eigener Container. WTS und DPAPI entfallen. Python läuft bei Sandbox-Pins im Image.
Nur die bisherige Form `container` hat immer leere `declared_tools`.

Für Sandbox und Container gilt die [Image-Bereitstellung](RUNBOOK-linux.md#image-bereitstellung-und-start-2068)
mit insgesamt 900 Sekunden vor Tokenabruf und Wandzeit. Auf einen lokalen Treffer
folgt kein Pull. Nach der Bereitstellung prüft der Läufer Stornoliste, Startfrist
und den vollständigen Pin im frisch abgerufenen, signierten Manifest.
Ohne erfolgreiche Kernprüfung startet auch ein werkzeugloser Zeitplan nicht.

Der [Image-Besen](RUNBOOK-linux.md#image-besen-2068) kann auch eigene Tags
in `ghcr.io/januaport/script-runner` entfernen. Für ungeschützte Images
gilt eine Frist von 24 Stunden seit letzter Nutzung, die bei Plattennot entfällt.

Bestätigt der Kern den [Plattenstand](contract/README.md#plattenstand-im-server-heartbeat),
meldet der Heartbeat freie und gesamte Bytes je Dateisystem für Images,
`state_dir` und `libs_dir`. Die Image-Messung verwendet wie der Besen das
lokale Docker- oder Podman-Verzeichnis. Nicht messbare Bereiche fehlen.
`belegt` bezeichnet die Differenz aus Gesamtgröße und verfügbarem Platz
auf dem Zustandsdateisystem, ersatzweise bei Images oder Bibliotheken.
`gesperrt` zeigt die Startsperre des Executors an. Pfade und Zeitstempel
bleiben lokal. Die Messung erzeugt keine Logeinträge.

### Linux-Vorschau herunterladen und prüfen

Für linux/amd64 gibt es die eigene Tag-Linie `linux-runner-v0.Y.Z`
([Änderungen](CHANGELOG-linux.md)). Sie bleibt Pre-Release und wird nie Latest.
Nach Veröffentlichung in einem leeren Verzeichnis mit aktueller GitHub CLI ausführen.
Bei einem Fehler bricht die Subshell vor der Installation ab.

```bash
(
set -eu
: "${VERSION:?Linux-Version mit Basis-Asset ohne v angeben}"
gh release download "linux-runner-v$VERSION" --repo JanuaPort/januaport-plugins \
  -p jnpt-runner-linux-amd64 -p jnpt-runner.service -p runner.example.json \
  -p buildinfo.txt -p basis.json -p SHA256SUMS -p provenance.jsonl
for file in jnpt-runner-linux-amd64 jnpt-runner.service runner.example.json buildinfo.txt SHA256SUMS basis.json; do
  gh attestation verify "$file" --repo JanuaPort/januaport-plugins \
    --signer-workflow JanuaPort/januaport-plugins/.github/workflows/linux-runner-release.yml \
    --source-ref "refs/tags/linux-runner-v$VERSION"
done
sha256sum -c SHA256SUMS
)
```

Für Vorschauen vor Einführung der Basis entfällt `basis.json` in beiden Listen.
Die [Offline-Installation](RUNBOOK-linux.md#basis-image-offline-installieren-2068)
verwendet `jnpt-runner image laden script-runner-basis.tar.gz --basis basis.json`.
Legen Sie anschließend im Kern den Pin mit `"basis"` an. Ohne passenden Pin
kann der Besen das ungenutzte Image nach 24 Stunden entfernen, bei Plattennot früher.
Die Attestierung belegt die Herkunft. Die Freigabe ergibt sich aus dem
signierten Katalog oder dem Image-Tag nach grünen Sonden.

`provenance.jsonl` enthält den Nachweis. Der manuelle Workflow
`linux-runner-installtest.yml` prüft zusätzlich das Bundle und verlangt,
dass ein falscher Quell-Tag scheitert. Eingabe ist die Version ohne `v`.
Der abschließende Aufruf `./jnpt-runner-linux-amd64 --version` gibt die eingebettete
Version auf stdout aus und endet mit Status 0. Pair und Heartbeat melden dieselbe Version.
Der Versionsaufruf benötigt keine Konfiguration,
greift auf keinen Läuferzustand zu und öffnet keine Netzwerkverbindung.

### Installation mit rootless Docker oder Podman

Standard ist ein eigener Systemnutzer `jnpt-runner` mit einem dedizierten
rootless Docker-Daemon (Docker 20.10/API 1.41 oder neuer). Der Nutzer darf nicht
root und nicht die feste Job-UID 65532 sein. Docker rootless gemäß dessen
Installationsanleitung mit Sub-UID/Sub-GID-Bereichen und dauerhaftem Userdienst
einrichten. Kein gemeinsam genutzter Daemon: Beim Neustart entfernt der Läufer
alle Container mit Label `ai.januaport.run`.

Ubuntu 24.04 beschränkt unprivilegierte User-Namespaces mit
`kernel.apparmor_restrict_unprivileged_userns=1`. Für rootless Docker braucht
`rootlesskit` ein geladenes AppArmor-Profil für den tatsächlichen Programmpfad.
Bei Paketinstallation das mitgelieferte Profil prüfen, bei manueller Installation
das Profil nach der Docker-Anleitung für Rootless-Betrieb einrichten.
Die systemweite Beschränkung bleibt aktiv.

1. Nach erfolgreicher Prüfung `install -m 0755 jnpt-runner-linux-amd64 /usr/local/bin/jnpt-runner`
   ausführen. Für einen Eigenbau im Modulordner gilt `CGO_ENABLED=0 go build -trimpath -o jnpt-runner .`.
2. Die geprüfte [Konfigurationsvorlage](systemd/runner.example.json) nach
   `/etc/jnpt-runner/runner.json` kopieren. `mode` muss `container` sein;
   `docker_path`, `state_dir`, `libs_dir` und `secrets_dir` verwenden absolute Pfade.
   Ohne `libs_dir` hängt der Läufer `-libs` an den Elternpfad von `state_dir`
   an, im Beispiel also `/var/lib/jnpt-runner-libs`. Der Cache muss vom privaten
   Elternbaum des Zustands und von den Geheimnissen getrennt sein. Wählen Sie
   einen Pfad ohne Symlinks, Komma, Doppelpunkt, doppelte Anführungszeichen
   oder Zeilenumbruch. Die Unit legt beide privaten Wurzeln mit 0700 an.
   Eigene Cache-Pfade brauchen Schreibzugriff in der Unit und müssen auch
   für die lokale Container-Laufzeit unter demselben Pfad erreichbar sein.
   Zustand und Geheimnisverzeichnis dürfen sich nicht überlappen. `runner.json`
   und das `docker_path`-Programm samt **allen** Ordnern bis `/` müssen root oder
   `jnpt-runner` gehören und dürfen für Gruppe und andere nicht schreibbar sein
   (zum Beispiel `chmod 644 /etc/jnpt-runner/runner.json`); sonst bricht der Läufer ab.
   Bei Symlinks gilt das für den Link, seinen Ordner und den ganzen Weg zum Ziel.
   Sticky-Ordner von root wie `/tmp` sind als Durchgang erlaubt.
3. `/var/lib/jnpt-runner` und `/var/lib/jnpt-runner/state` mit Eigentümer
   `jnpt-runner`, Modus 0700 anlegen. Credential, Integritätsschlüssel, Manifest,
   Journal und Sperrdatei erhalten 0600. Fremde Rechte oder Symlinks werden
   abgewiesen. Der Sperr-Inode liegt außerhalb des bei Widerruf gelöschten `state`.
   Der Elternordner von `state_dir` gehört zum privaten Bereich. Der Läufer prüft
   dort rekursiv auch Geschwister des Zustandsordners. Alle Ordner brauchen 0700,
   alle Dateien 0600 und alles muss dem Läufer gehören. Eine `runner.json` mit
   0644 oder Eigentümer root scheitert dort. Legen Sie sie deshalb getrennt unter
   `/etc/jnpt-runner/runner.json` ab. Die Fehlermeldung nennt beide Pfade.

4. Die geprüfte [systemd-Unit](systemd/jnpt-runner.service) installieren. Ein Drop-in setzt
   `Environment=DOCKER_HOST=unix:///run/user/<uid>/docker.sock` für den tatsächlichen
   Nutzer. Die Unit läuft ohne Fähigkeiten, mit `NoNewPrivileges`, read-only
   System und privatem Zustandsverzeichnis. Für Podman gilt das Rezept unten. Keine
   privilegierte Läufer-Installation; rootful erfordert allenfalls Socket-Gruppe.
5. Als `jnpt-runner` vor Dienststart koppeln:
   `jnpt-runner pair --config /etc/jnpt-runner/runner.json --url https://anlage.example`.
   Den Code über stdin eingeben, danach EOF. Denselben Laufzeit-Socket wie
   im Dienst verwenden. `--ca` oder `--fingerprint` funktionieren wie unter Windows.
   Vor dem Dienststart `jnpt-runner status --config /etc/jnpt-runner/runner.json`
   als Dienstnutzer prüfen. Dann als Administrator `systemctl enable --now jnpt-runner`
   ausführen und mit `systemctl status jnpt-runner` prüfen. Der laufende Dienst hält
   `runner.lock` exklusiv. Auch `status` meldet dann „Zustand gesperrt: Ein anderer
   Läufer ist aktiv.“

**Fehlermeldungen bei der Kopplung**

| Meldung | Was tun? |
|---|---|
| Kopplungscode ungültig oder abgelaufen | Einen neuen Code anfordern und vollständig über stdin eingeben. |
| Uhr des Servers weicht ab: `<Wert>` | Zeitsynchronisation von Läufer und Anlage prüfen. Bei TLS auch den Gültigkeitsbeginn des Zertifikats prüfen. |
| Kern nicht erreichbar: `<Host>` | DNS, Netzwerk, Port und Erreichbarkeit des Kerns prüfen. |
| TLS-Prüfung fehlgeschlagen: `<Klasse>`, Host `<Host>` | Hostnamen, Zertifikatskette, Gültigkeit und gegebenenfalls den hinterlegten Fingerabdruck prüfen. |
| Pfad `"<Pfad>"` ist nicht vertrauenswürdig: `<Grund>`. | Eigentümer oder Schreibrecht des genannten Eintrags korrigieren (`namei -l` zeigt die Kette). Erscheint auch bei `run` und `status`. |
| Desktop-Läufer: Vorgang fehlgeschlagen (E1). unbekannter Fehler | Konfiguration, Laufzeit und Anlagen-URL prüfen. Bei Rückfragen nur die Meldung weitergeben. |

Die Zeitangabe vergleicht den Gültigkeitsbeginn eines noch nicht gültigen
Zertifikats oder die Antwortzeit des Kerns (`Date`, ab einer Minute Differenz)
mit der Läuferuhr. Ein Plus bedeutet, dass der Vergleichswert später liegt.
Die Differenz allein zeigt nicht, welche Uhr falsch geht. Bei abgewiesenem
Code bleibt die Meldung für unbekannte, abgelaufene und verbrauchte Codes gleich.

Nur bei einer Anlagen-URL mit `http://` ergänzt der Läufer bei dieser Meldung
den Hinweis „Klartext-HTTP nimmt der Kern nur über Loopback an; Läufer und Kern auf einem Host: HTTPS oder Host-Netz verwenden.“
Bei einem Kern im Container kann die Portweiterleitung die Quelladresse ändern.
Das Host-Netz betrifft den Kern. Die Netzwerkregeln für Jobs bleiben unverändert.

### Podman 4 ab 0.1.1

`docker_path` auf den absoluten Pfad zu `podman-remote` setzen.
Für die gehärtete Unit einen separat gestarteten rootless Podman-API-Userdienst
und `podman-remote` verwenden; `CONTAINER_HOST` zeigt auf dessen lokalen Socket.
Mit `systemctl edit jnpt-runner.service` folgendes Drop-in anlegen und
`<uid>` durch die Ausgabe von `id -u jnpt-runner` ersetzen.

```ini
[Service]
Environment=CONTAINER_HOST=unix:///run/user/<uid>/podman/podman.sock
RuntimeDirectory=jnpt-runner
RuntimeDirectoryMode=0700
Environment=XDG_RUNTIME_DIR=/run/jnpt-runner
```

`ProtectHome=read-only` macht auch `/run/user/<uid>` im Dienst schreibgeschützt.
Der Socket bleibt dort erreichbar. systemd legt für die Schreibzugriffe des
Clients beim Dienststart `/run/jnpt-runner` privat an. Für manuelles Koppeln vor
dem Start den Socket über `CONTAINER_HOST` setzen und das beschreibbare
`XDG_RUNTIME_DIR` der Nutzersitzung beibehalten. Nach Änderungen
`systemctl daemon-reload` und bei laufendem Dienst `systemctl restart jnpt-runner` ausführen.

Scheitert die Laufzeitprüfung, benennt der Läufer einen nicht beschreibbaren
Laufzeitordner oder einen fehlenden bzw. unzugänglichen Unix-Socket über den
Variablennamen. Werte und Prozessausgaben bleiben privat. Bei der allgemeinen
Laufzeitmeldung auch den API-Dienst, den CLI-Pfad und die Mindestversion prüfen.

Der Läufer benötigt keine privilegierten Usernamespace-Helfer. Podman benötigt
für die Altform mit `--init` auch seinen Init-Helfer. Die Rootless-Erkennung prüft Docker
`SecurityOptions` bzw. Podman `host.security.rootless`, nicht den CLI-Namen.
Kopplung und Heartbeat melden `rootless`/`rootful` ehrlich. Rootful bleibt nur für `container` erlaubt.
Wer den Läufer samt rootful Socket übernimmt, kann den Host übernehmen.
Die lokalen Docker-Belege verwenden rootful Docker; Podman/rootless-Erkennung
ist über synthetische Runtime-Antworten geprüft, kein Live-Podman-Beleg.

### Sandbox-Skripte im Server-Modus

Ein Pin mit `sandbox.image` bindet das Skript im Skript-Speicher an einen
Git-Commit, einen Pfad und ein Image. Das signierte Feld enthält `sha256:`
und 64 kleine Hexziffern. Als Quelle dient `ghcr.io/januaport/script-runner`.
Das Image muss den Go-Wächter mit stdio unterstützen. Vor jedem Lauf prüft
der Läufer die tatsächliche Laufzeit. Nur rootless Docker oder Podman darf
eine Sandbox starten. Die CPU-, Speicher- und PID-Controller müssen dem
rootless Dienst zur Verfügung stehen. Prüfen Sie deren Delegation auf dem Host.

Die fünf Zahlen in [runner.json](systemd/runner.example.json) setzt der Betreiber
auf oberster Ebene. Fehlende Werte erhalten die Vorgaben. Nach Änderungen
den Dienst neu starten. Ungültige Werte verhindern den Start. Der Heartbeat
meldet die Werte als `local_limits` und fragt die Laufzeit erneut ab.

| Feld | Vorgabe | Zulässiger Bereich |
|---|---:|---:|
| `cpu_millis` | 1000 | 10–16000 |
| `memory_bytes` | 268435456 | 32 MiB–32 GiB |
| `wall_s` | 300 | 1–21600 |
| `platte_bytes` | 67108864 | 1 MiB–8 GiB |
| `output_bytes` | 1048576 | 1–8388608 |

Für das Sandbox-tmpfs unter `/work` setzt der Läufer bei Docker
`mode=0700,uid=65532,gid=65532` und bei Podman `mode=0700,U`. Podman 4.9.3
lehnt die expliziten UID- und GID-Optionen ab. Mit `U` setzt Podman den
Containerbenutzer als Eigentümer von `/work`.

Das tmpfs unter `/work` belastet den Speicher des Containers. Deshalb setzt
der Läufer `--memory` und `--memory-swap` auf RAM plus Platte, standardmäßig
320 MiB. Das ist eine gemeinsame Obergrenze. Das tmpfs selbst bleibt auf
64 MiB begrenzt. Die Unit begrenzt separat den Läufer samt CLI mit
`MemoryMax=1G` für Gitpaket, Objektprüfung und Go-Heap sowie `TasksMax=256`
für Go-Threads und CLI-Prozesse auf einem Laufplatz.

1. Ad-hoc und Zeitpläne verwenden das geprüfte Manifest. Der Läufer holt
   das Paket online, prüft Commit, Baum und Pfad sowie `jnpt-desktop.yaml`
   einschließlich Werkzeugliste. Maximal 1000 Dateien mit zusammen 4 MiB,
   ohne `wheels/`, `requirements.lock` und die ZIP aus dem Feld `python`
   (Python kommt hier aus dem Image). Ein werkzeugloser Zeitplan braucht kein Lauf-Token.
2. Der Läufer prüft den Index in den RepoDigests. Die vollständige lokale
   Image-ID aus derselben Inspektion muss dem Index oder ab Vertrag 7 der
   signierten `sandbox.config` desselben Pins entsprechen. Unter Vertrag 6
   und ohne Feld genügt der Index in den RepoDigests. Die lokale `basis.json` dient dem Import.
   Der Lauf verwendet diese geprüfte ID mit `--pull never`. Der Wächter ist PID 1, UID/GID 65532, Netzwerk `none`,
   128 Prozesse, schreibgeschützte Wurzel, keine Fähigkeiten.
   Als einzigen Host-Pfad kann der Läufer den geprüften Bibliotheksbaum einhängen.
   Erst nach `hello` mit Profil `jnpt` und Seccomp 2 folgt der gerahmte Job.
3. Der Läufer vermittelt deklarierte Werkzeuge über die feste MCP-Route.
   Beide Token bleiben außerhalb der Sandbox. Die kürzeste Frist aus
   lokalen Grenzen, Paket, Auftrag und Token gilt. Der Kern zählt Aufrufe
   zusätzlich. Der stdio-Wächter führt stdout und `januaport.log` im
   begrenzten Log. stderr geht nach `/dev/null`. Die
   Ausgabegrenze gilt für `output`-Rahmen. Das Log umfasst höchstens 64 KiB,
   bei JSON-Escapes entsprechend weniger für den 80-KiB-Bericht.
   Bei der ersten Abweisung steht am Anfang des Logs
   `Werkzeug nicht freigegeben: <name>`. Bei ungültigem Namen entfällt
   der Zusatz ab dem Doppelpunkt. Fehlt das Lauf-Token, lautet der Grund
   `Werkzeugaufruf ohne Lauf-Token`. Beim ersten JSON-RPC-Fehler oder
   Werkzeugergebnis mit `isError: true` meldet der Läufer zusätzlich
   `Werkzeug <name>: Fehler vom Gateway`. Bei ungültigem Namen lautet die
   Meldung `Werkzeug: Fehler vom Gateway`. Die Diagnosen enthalten keine
   Fehlertexte, Argumente, Skripttexte oder Token.
4. Die Sandbox startet ohne `--rm`. Nach dem Ende liest der Läufer per
   `inspect` die Felder `OOMKilled` und `ExitCode`. Anschließend entfernt er
   den Container per `rm -f <name>`, auch wenn die Abfrage fehlschlägt.
   Beim Neustart räumt er Reste über das Label `ai.januaport.run` auf.
5. `exited` bestimmt das Ergebnis. Signal 9 im Rahmen oder ein bestätigtes
   OOM bei Kanalverlust ergeben `limit/memory`. Exitcode 137 allein reicht
   dafür nicht. Ohne Abschlussrahmen und OOM-Nachweis gilt `limit/sandbox_lost`.
   Volles tmpfs ergibt einen Schreibfehler im Skript. Weitere Grenzen sind `limit/frame`,
   `limit/output`, `limit/tool_calls` und `limit/wall`. Bei falscher Laufzeit,
   falschem Profil oder fehlgeschlagener Imageprüfung folgt `refused/runtime`,
   bei Paketabweichungen `refused/state`. Unterscheiden sich die Werkzeuglisten,
   steht im Log `Werkzeugliste im Paket weicht vom Manifest-Pin ab`. Ist der
   Skriptordner zu groß, steht dort `Skriptordner zu groß: …` mit der Grenze.

#### Objekte lesen (#2067)

Mit Vertrag 7, einer im Kern freigegebenen Ablage und dem Go-Wächter
kann die Sandbox einzelne Objekte nach `/work` lesen. Deklarieren Sie
`etl_objekt_url` im signierten Pin und im Paket wie beim Rohstrom.
`etl_stream` ist dafür entbehrlich. Der Läufer fragt pro Öffnung beim
Kern an. Bei Objekten mit Inhalt erhält er eine kurz gültige URL.
Der Job empfängt ausschließlich Rahmen über stdio.

```python
import januaport

januaport.objekt_lesen("lager", "eingang/a.csv", "a.csv")
```

Prüfen Sie vor der Freigabe [Speicherzugriff und Grenzen](RUNBOOK-linux.md#objekte-lesen).
Der Kern prüft Größe und ETag per HEAD. Leere Objekte werden ohne GET
als leere Datei übernommen. Ändert sich der ETag vor dem GET, bricht
der Läufer ab. Siehe [Objektlesen](../docs/objekt-urls.md).

#### ETL-Rohstrom für Sandbox-Pins (#2066)

Mit Vertrag 7 können Ad-hoc-Läufe und Zeitpläne eine freigegebene Abfrage
lesen. Tragen Sie `etl_stream` in die signierten `declared_tools` und in
`tools` der `jnpt-desktop.yaml` ein. Im Skript genügt zum Zählen der Zeilen

```python
import januaport

anzahl = sum(1 for _ in januaport.etl_stream("erp", "offene_posten"))
januaport.log("Zeilen", anzahl)
```

Der Läufer öffnet die Geräteroute beim ersten Abruf. Die Sandbox bleibt
ohne Netz und Token. Pro Lauf gibt es einen Strom mit höchstens 256 KiB
Rohdaten je Abruf. Die Wandzeit des Laufs gilt auch beim Warten auf Daten.
Das Arbeitsverzeichnis bleibt ein begrenztes tmpfs. Container-Pins mit
eigenem Image und Windows erhalten keinen Rohstrom.

**Die Daten sind roh.** Geben Sie keine Zeilen über stdout oder das Log
aus. Übernehmen Sie das Ergebnis erst nach dem Endsatz `fertig`. Auch wenn
das Skript einen Abbruch abfängt und erfolgreich endet, wertet der Kern den
unvollständigen Strom als `error/stream`. Bei einem älteren Kern mit Vertrag 6
endet der Abruf lokal mit `vertrag`. Siehe [Betrieb](RUNBOOK-linux.md#rohstrom)
und [BOX-Probe](probe/strom.md).

#### Python-Bibliotheken für Sandbox-Pins (#2066)

Legen Sie `requirements.lock` und die passenden `wheels/*.whl` neben das Skript.
Setzen Sie in `jnpt-desktop.yaml` das Feld `requirements: requirements.lock`.
Mehrere Skripte können stattdessen ein Paket desselben Commits nutzen:
`requirements: pakete/<name>/<nummer>/requirements.lock`, mit `requirements.lock`
und `wheels/*.whl` in diesem Ordner und ohne beides neben dem Skript. Gleiches
Lock heißt gleicher Bibliotheksbaum unter `libs_dir`.
Jeder Eintrag enthält `name==version --hash=sha256:<64 kleine Hexzeichen>`.
Pro Eintrag braucht es genau ein Wheel für Python 3.12 auf manylinux x86_64
(bis glibc 2.41, kompatible abi3- und reine Python-Wheels sind möglich).
Der Läufer weist unter anderem sdists, Windows-Tags, doppelte oder fehlende
Zuordnungen und falsche Prüfsummen mit `refused/state` ab. Das Log nennt
Datei und Grund. Es gibt keine Installation im Job. Python hängt den geprüften
Baum direkt an `sys.path` an, sodass `.pth` wirkungslos bleibt.

Das **gesamte Gitpaket bleibt auf 128 MiB** einschließlich Skript, Kopf und
Rahmen begrenzt. Die Vormessung vom 20.12.2026 (#2066 c-7887986125) ergibt
folgende Richtwerte für die gepackten Wheels einschließlich Laufzeitpaketen.

| Kombination | Größe | Einschätzung |
|---|---:|---|
| polars + duckdb + numpy | ca. 90 MiB | passt |
| pandas + pyarrow + numpy | ca. 80 MiB | passt |
| polars + pyarrow + duckdb | ca. 127–129 MiB | kein verlässlicher Spielraum, aufteilen |
| alle fünf | ca. 154 MiB | zu groß |

Der Läufer holt das signierte Paket je Lauf und verwendet den entpackten Baum
je Lock-Hash erneut. Der Cache belastet die Host-Platte außerhalb von `/work`.
Vor dem ersten Start des rootless Dienstes den Cache nach dem
[systemd-Rezept im Runbook](RUNBOOK-linux.md#quellmount-mit-systemd-einrichten)
auf sich selbst binden und den [Plattenplatz prüfen](RUNBOOK-linux.md#platz-und-bereinigung).
Bei Docker und Podman prüft der Läufer vor jedem Bibliothekslauf mit
`statfs`, ob `libs_dir` mit `nosuid,nodev` eingehängt ist. Das gilt auch
für `/var/lib/jnpt-runner-libs` und Cache-Treffer. Fehlende Flags oder
Lesefehler führen zu `refused/runtime`. Die [Prüfung im Job](RUNBOOK-linux.md#bibliotheken)
bleibt zusätzlich aktiv.

### Container-Pins mit eigenem Image, Eingabe und Lauf-Token

Nur `repo@sha256:<64 kleine Hex-Zeichen>`, ohne Tag. Vor jedem Lauf müssen
`.RepoDigests` den freigegebenen Digest enthalten und `.Id` eine vollständige
Image-ID liefern. Bei Abweichung folgt `refused/hash`. Der Start verwendet die
lokale ID `sha256:<64 kleine Hex-Zeichen>` und
`--pull never`, Nicht-root UID/GID 65532, read-only Wurzel, `cap-drop ALL`,
`no-new-privileges`, 128 Prozesse, Pin-CPU/RAM/Wandzeit, `--init` und `--rm`.
`--memory-swap` ist gleich `--memory`: Das gemeinsame RAM-plus-Swap-Limit
entspricht dem RAM-Limit; zusätzlicher Swap ist damit ausgeschlossen.
Die CPU-/RAM-/Wandzeit-Obergrenzen entsprechen K1: 16000 mCPU, 32 GiB, 86400 s.
`/tmp` (64 MiB) und `/run/jnpt` (1 MiB) sind `noexec,nosuid,nodev`-tmpfs.
Für `/run/jnpt` verwendet Docker `mode=0700,uid=65532,gid=65532`.
Podman 4.9.3 weist `uid=` zurück. Daher setzt der Läufer bei Podman
`mode=0700,U` für den festen Containerbenutzer 65532:65532.
Der Containername ist `jnpt-run-` plus den ersten 32 Hex-Zeichen von SHA256 des
Laufschlüssels; das Label enthält den ursprünglichen Schlüssel.

**Image-Voraussetzung:** Das Job-Image muss `/bin/sh` und `tar` enthalten.
Der Läufer setzt ausdrücklich `--entrypoint /bin/sh` und überschreibt damit
auch einen eigenen Image-ENTRYPOINT. Der feste Startcode im Job entpackt einen
vom Läufer erzeugten Tar-Stream aus stdin und
führt anschließend den signierten Befehl mit `exec "$@"` aus. Pin-Argumente
werden nicht in Shelltext eingesetzt. Der Host startet ausschließlich die CLI
per Argumentliste. Der Pin kann den festen ENTRYPOINT nicht überschreiben.
Diese Image-Konvention erweitert das K1-Pin-JSON nicht.

Der Stream enthält `/run/jnpt/input.json`, `/run/jnpt/token` und zuletzt `ready`,
jeweils UID/GID 65532, Modus 0400. Vor dem signierten Befehl ist alles verfügbar.
Der Lauf-Token steht weder in Env, Argumenten noch Labels und bleibt im Job-tmpfs.
Der gewählte exec-freie Weg funktioniert auch bei rootless UID-Abbildung.
`docker cp` ist hierfür ungeeignet: Docker verweigert das Schreiben bei read-only
Wurzel mit `--tmpfs`; alternative Mount-Formen liefern keinen verlässlichen
Zugriff auf das laufende tmpfs. Es gibt keinen Bind-Mount des Läufer-Verzeichnisses,
Gerätetokens oder Docker-Sockets. Die echte Jobprobe belegt fehlenden Zugriff
auf den Gerätetoken (im Job fehlt der Hostpfad) und beide üblichen Socketpfade.

K1-Zeitpläne sind werkzeuglos und erhalten keinen Lauf-Token: K1 verweigert dann
`runs/start`. Der Client prüft die Freigabe online im signierten Manifest. Die Token-Datei ist dabei leer. Ad-hoc
verwendet Claim → Bereitstellung → erneute Prüfung → Start. Ausgabe wird verworfen, Docker-Logging ist abgeschaltet.
Ist das Image lokal vorhanden, benötigt der Läufer keinen Registry-Zugriff.

### Container-Pins mit Betreiber-Geheimnissen und Netz

Geheimnisse sind kernseitig ab Werk aus. Das Betreiber-Verzeichnis, beispielsweise
`/etc/jnpt-runner/secrets`, gehört `jnpt-runner` mit Modus 0700. Eine reguläre Datei
je Name; keine Symlinks, auch nicht im Verzeichnispfad. Die Datei muss für die
Container-UID 65532 lesbar sein: etwa Modus 0444 innerhalb des 0700-
Verzeichnisses oder passend zugeordnete UID. Werte werden nicht eingelesen oder
als Env übertragen. Pro Name genau ein read-only Bind nach `/run/secrets/<name>`.
Ein deklarierter und erlaubter, aber fehlender Eintrag ergibt `refused/secret`.

Bei rootful Docker ohne zusätzliche Usernamespace-Abbildung entspricht
Container-UID/GID 65532 der Host-UID/GID 65532. Rootless Docker und Podman bilden
die IDs hingegen über die Bereiche aus `/etc/subuid` und `/etc/subgid` ab.
Synthetisches Beispiel für beide Runtimes mit Standard-Abbildung:

```text
/etc/subuid:  jnpt-runner:100000:65536
/etc/subgid:  jnpt-runner:100000:65536

uid_map:     Container-ID  Host-ID  Anzahl
                       0     1000       1
                       1   100000   65536
gid_map:               0     1000       1
                       1   100000   65536
```

Bei dieser Abbildung gilt `Host-ID = 100000 + (Container-ID - 1)`:
Container-UID/GID **65532 entspricht Host-UID/GID 165531**. UID 0 im Namespace
entspricht hier dem Läufer-Nutzer mit Host-UID/GID 1000. Die Bereiche und
Abbildungen sind installationsabhängig; bei abweichenden Sub-GIDs die GID
getrennt berechnen. Maßgeblich ist die tatsächliche Abbildung des Jobs auf dem
Linux-Host des Daemons. Für einen laufenden Job prüfen:

```sh
job_name=jnpt-run-... # tatsächlichen Containernamen einsetzen
job_pid=$(docker inspect --format '{{.State.Pid}}' "$job_name")
sudo cat "/proc/$job_pid/uid_map" "/proc/$job_pid/gid_map"
```

Bei Podman denselben Aufruf mit `podman inspect` verwenden. Auf diesem Host
lassen sich die Rechte für die obige Beispiel-Abbildung so setzen:

```sh
sudo install -d -m 0700 -o jnpt-runner -g jnpt-runner /etc/jnpt-runner/secrets
sudo install -m 0400 -o 165531 -g 165531 ./synthetic-secret /etc/jnpt-runner/secrets/alpha
```

Das Verzeichnis bleibt Eigentum des Läufer-Nutzers; nur die Geheimnis-Datei
gehört der abgebildeten Job-UID. Bei lokalem rootless Podman kann alternativ
als `jnpt-runner` außerhalb der gehärteten Unit `podman unshare chown 65532:65532
/etc/jnpt-runner/secrets/alpha` und anschließend `podman unshare chmod 0400
/etc/jnpt-runner/secrets/alpha` verwendet werden. Das gilt für die gezeigte
Standard-Abbildung; bei weiteren Usernamespaces wieder die Job-Abbildung prüfen.

Ad-hoc bindet ausschließlich `allowed_secret_names` ∩ signierte `secret_names`.
Fehlende/leere Claim-Liste bindet nichts; lokale Konfiguration erweitert keine
Freigabe. Zeitpläne verwenden die erneut geprüfte signierte Deklaration. K1-Namen: `[a-z0-9][a-z0-9_.-]{0,62}`, kein `..`, eindeutig,
höchstens 16.
Ergebnisse senden `mounted_secret_names`, ausdrücklich auch `[]`. Nur nachgewiesene Starts melden Mount-Namen. Bei einem Absturz vor der
Ergebnissicherung meldet der Marker die leere, unbekannte Teilmenge; die signierte
Deklaration bleibt im Kern-Audit erhalten. Ein fehlgeschlagener Start wird nicht
als ausgeführter Geheimnis-Mount ausgegeben.

Netz: `none` oder ein vorab vom Betreiber angelegtes benanntes Netz. `host`,
`bridge`, `default`, `private`, `pasta`, `slirp4netns`, `container:` und `ns:` sind
gesperrt. Keine DNS-/Host-/IP-Zusatzoptionen. Beispiel:
`docker network create --internal jnpt_jobs`; nur den Kern und diese Jobs mit
diesem Netz verbinden. Das begrenzt externen Ausgang, ist aber keine Ziel-Allowlist:
Andere Netzteilnehmer bleiben erreichbar. Weitere Ziele, Firewall und Routing
verantwortet der Betreiber; der Kern prüft sie nicht. `none` isoliert das Netz.

Bei der Altform `container` versucht der Läufer bei jedem Ende `kill` und `rm --force`.
Neustart räumt zuerst gelabelte Container ab, dann journalisiert er offene Läufe
als `interrupted`. Bei fehlgeschlagener Bereinigung startet der Dienst nicht.
Keine Wiederholung alter Läufe. Ein fehlgeschlagener Cleanup sperrt weitere
Containerstarts bis zum Neustart. Das Linux-Journal behält dieselben Deckel:
200 Ergebnisse/16 MiB einschließlich HMAC, Markern und Zähler; HMAC prüft Integrität,
Dateirechte schützen Vertraulichkeit. Der Integritätsschlüssel liegt separat 0600.

### Server-Prüfung und K1-Abstimmung

`go vet ./...`, `go test ./...` und unter Linux `go test -race -count=1 ./...`.
`JNPT_DOCKER_REQUIRED=1` macht fehlendes Docker zum Fehler; im Linux-CI-Job ist
das gesetzt. Ohne Docker überspringen die echten Proben sichtbar. Docker-Tests
prüfen Token/Inspect, Gerätetoken-/Socket-Isolation, read-only Geheimnisse sowie
Abbruch, Wandzeit und Wiederanlauf. Das synthetische Testimage Alpine wird per Digest geprüft
und per lokaler ID gestartet. Optional `JNPT_TEST_IMAGE=repo@sha256:…` vorgeben.
`python probe/container_mutations.py` prüft die neuen Sperren mit exakter
Wiederherstellung, optional `--container <lokaler Linux-Prüfcontainer>`.

Für die Abnahme auf Linux mit einem veröffentlichten P2-Digest je einmal
`sh probe/s2.sh docker sha256:…` und `sh probe/s2.sh podman sha256:…`
ausführen. Die Probe prüft im Job Seccomp, UID-Abbildung, fehlenden Zugriff
auf Netz, DNS, Socket und Token sowie den Aufruf beim Fake-Kern.
Die [Wheels-Probe für BOX](probe/S2-Wheels.md) ergänzt Imports, Mount-Flags und Schreibversuch.
`python3 probe/sandbox_mutations.py` prüft die Sperren über Go-Overlays.

Der Kern nimmt Sandbox-Berichte ohne `mounted_secret_names` an (ab P3 `eddb15110`).
