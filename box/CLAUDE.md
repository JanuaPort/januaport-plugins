# CLAUDE.md — `box` (Provisionierung der JanuaPort Box)

Für Agenten, die an diesem Ordner arbeiten. Die Anleitung für Betreiber steht
in `RUNBOOK.md`, die Übersicht in `README.md` — hier steht, warum die Hülle so
aussieht, wie sie aussieht.

## Verantwortung

Die **Hülle** einer JanuaPort-Anlage auf einem Mini-PC beim Kunden: Host-Härtung,
Boot-Ordnung, Compose-Stack, Reverse-Proxy-Flächen, Vorlagen und die
Provisionierungs-Checkliste. **Kein Gateway-Code**, kein Go, kein Terraform —
eine Kiste auf einem Tisch hat keinen Provider und keine API; der Bootstrap ist
ein Mensch mit `RUNBOOK.md`.

**Nicht hier, mit Absicht:**

- **Inbetriebnahme, Sicherung/Restore, Update, Lizenz** sind Funktionen des
  Produkts (`jnpt backup`/`restore`, Update-Aktuator, Lizenz-Abruf). Die Hülle
  ruft sie auf und nennt nur ihre box-spezifischen Zusätze. Wer hier einen
  Schritt findet, den die JanuaPort-Dokumentation auch beschreibt, hat einen
  Fehler gefunden.
- **Update-Aktuator und Tunnel-Stack** (Compose, Units, tmpfiles-Regel) gelten
  für jede Anlage und kommen mit JanuaPort. Hier liegt nur das Box-Profil des
  Tunnel-Clients (`tunnel/`).
- **EBICS-Abholer** liegt in `../ebics-abholer/`; die Hülle steuert nur die
  Firewall-Regel für seine Bridge und die Netz-Anpassung bei (`RUNBOOK.md` §11).
- Kein Golden Image, kein PXE, keine Serienfertigung, kein Call-Home.

**Herkunft:** bereinigte Fassung des Pilot-Stands aus dem nicht öffentlichen
Produkt-Repository (Stand ea613985). Bis nach dem GoLive wird dort gepflegt;
die Zusammenführung ist geplant (JanuaPort/januaport#876). Wer hier ändert,
prüft, ob die Änderung dort nachgezogen werden muss — und umgekehrt.

## Aufbau: Datei → Verantwortung

| Datei | Verantwortung |
|---|---|
| `docker-compose.box.yml`, `.env.example` | Verdrahten Gateway, Proxy-Flächen, Wartungsprofil, Netze, Volumes und Betreiberwerte. Jeder Dienst trägt `mem_limit` und `pids_limit` (Gateway 1g/512, Caddy 256m/256, caddy-admin und caddy-admin-tunnel je 256m/128, Tailscale 512m/256; #1785, Wächter `ressourcen_test.go`). |
| `docker-compose.script-runner.yml` | Bindet Vermittler, die Sandboxen (Plätze, #2321; ausgeliefert acht, mehr über `script-runner compose`, #2346), Abholer, Init und optionalen Apphost an die Box an. Byte-gleich mit `../script-runner/docker-compose.yml` (Wächter `internal/hygiene`), trägt daher keinen festen Bridge-Namen. Der Sandbox-Befehl `["sandbox", "${JNPT_SANDBOX_WAECHTER:-go}"]` wählt den Wächter (Standard go, `rs` ist Vorschau, #1923); die Variable setzt der Betreiber in der `.env` des Läufers. |
| `docker-compose.script-runner.box.yml` | Box-Override, setzt nur `networks.egress.driver_opts` mit der festen Bridge `jnpt-fetch0` des Abholers. Auf der Box zusammen mit der Compose oben starten (zwei `-f`). |
| `Caddyfile`, `Caddyfile.admin` | Konfigurieren Werkzeug- und Betreiber-Fläche des Reverse-Proxys. |
| `Caddyfile.admin-tunnel` | Filter-Caddy des optionalen Admin-Kanals über den Tunnel (Profil `tunnel-admin`): lässt exakt `/admin/mcp` (plus nur lesend dessen OAuth-Metadaten) durch, sonst 404, `admin off`. |
| `apps-global.caddy`, `apps.caddy` | Konfigurieren Zertifikatsfreigabe, Apphost-Proxy und App-Zugriffsprotokoll. |
| `tailscale-serve.json` | Konfiguriert den TLS-Proxy des Wartungs-Containers zum Gateway. |
| `tunnel/profiles/box.yaml.example` | Zeigt Tunnel-Kennung, Schlüsselverweis, MCP-Kanal, Harpoon-Ziele und Gesundheitslistener des Box-Profils. |
| `scripts/hardening.sh` | Richtet Host-Härtung, Firewall, SSH- und Boot-Konfiguration auf Debian ein. |
| `scripts/lasttest.py` | Misst parallele MCP-Sitzungen mit Latenz- und Fehlerzählern. |
| `boot/jnpt-netz-warten`, `boot/10-netz-vor-docker.conf` | Binden die Prüfung von Adresse, Route und DNS vor dem Docker-Start ein. |
| `boot/jnpt-stack-nachstart.service` | Holt den Compose-Start nach dem Docker-Boot nach. |
| `smb/srv-jnpt-ablage-beispiel.mount.example`, `smb/srv-jnpt-ablage-ki.mount.example`, `smb/srv-jnpt-sicherung.mount` | Konfigurieren SMB-Mounts für Ablage-Einstiegspunkte und Sicherung. |
| `smb/jnpt-backup.sh`, `smb/jnpt-backup.service`, `smb/jnpt-backup.timer` | Erzeugen und übertragen die periodische Box-Sicherung auf die SMB-Freigabe. |
| `sharepoint/install-rclone.sh` | Installiert die gepinnte rclone-Fassung. Die SHA-256 je Version steht im Skript selbst (nicht aus der `SHA256SUMS` derselben Release-URL); jede andere Summe oder Version bricht vor dem Entpacken ab. `JNPT_RCLONE_ZIP`/`JNPT_RCLONE_ZIEL` für Offline-Installation und Tests. |
| `sharepoint/ablage.app.example`, `sharepoint/sicherung.app.example`, `sharepoint/zugang-sp.sh` | Stellen App-Kennungen und die lokale Eingabe der beiden SharePoint-Secrets bereit. |
| `sharepoint/sp-token-probe.py` | Prüft Tokenbezug, Rollen und Zugriff auf Wurzel-Site sowie Site-Suche. |
| `sharepoint/sp-einrichten.py`, `sharepoint/rclone-probe.sh` | Richten den Site-Remote ein und prüfen die rclone-Dateioperationen. |
| `sharepoint/jnpt-ablage-abgleich.sh`, `sharepoint/jnpt-ablage-abgleich.service`, `sharepoint/jnpt-ablage-abgleich.timer` | Führen den periodischen Zwei-Wege-Abgleich der Ablage mit SharePoint aus. Die Unit führt `/var/lib/jnpt/rclone-ablage` in `ReadWritePaths`; `rclone-bisync` und `rclone-ablage` gehören 65532 (0700), das Runbook legt sie vor dem Erstlauf an, `sp-einrichten.py` setzt auch das Verzeichnis (JanuaPort/januaport#1430, Wächter `box_sharepoint_test.go`). Die Unit schottet rclone ab (Invariante 16, Wächter `box_rclone_test.go`). |
| `sharepoint/jnpt-abgleich-pruefe-systemd.sh` | `ExecStartPre` der Abgleich-Unit: bricht mit festem Satz ab, wenn systemd < 257 ist oder die Version nicht lesbar ist (`PrivatePIDs` fehlte sonst still). |
| `sharepoint/jnpt-sicherung-sharepoint.sh`, `sharepoint/jnpt-sicherung-sharepoint.service`, `sharepoint/jnpt-sicherung-sharepoint.timer` | Erzeugen und übertragen die periodische Box-Sicherung nach SharePoint. |

## Öffentliche Schnittstelle

**Installationsort:** Der Ordner liegt auf der Box als `/opt/jnpt/box`. Diesen
Pfad kennen `boot/jnpt-stack-nachstart.service`, `smb/jnpt-backup.sh`,
`sharepoint/jnpt-sicherung-sharepoint.sh` und das Runbook. `hardening.sh` findet
`../boot/` relativ zu sich selbst.

**Compose (`docker-compose.box.yml`):** Projekt `jnpt` (Top-Level `name:`),
Dienste `jnpt`, `caddy`, `caddy-admin`, `caddy-admin-tunnel` (Profil `tunnel-admin`, Filter nur `/admin/mcp` und lesend dessen OAuth-Metadaten), `tailscale` (Profil `wartung`), Netz
`jnpt_default` mit Bridge `jnpt0`, internes Netz `jnpt_plugins` mit Bridge
`jnpt-plug0` (nur `jnpt` und der vermittler des Skript-Läufers), internes Netz `jnpt_apps`
mit Bridge `jnpt-apps0` (Mitglied in dieser Compose nur `caddy`; erwartet vom Apphost des
Skript-Läufers als `external`), internes Netz `jnpt_tunnel` mit Bridge `jnpt-tun0` (im Standard nur `caddy`; der Tunnel-Client hängt dort, nie an `jnpt_default`), Volumes `jnpt_jnpt-data`, `jnpt_caddy-data`,
`jnpt_caddy-admin-data`, `jnpt_tailscale-state` (+ `*-config`), Secrets
`jnpt_master_key`, `tailscale_authkey`.

**Variablen der `.env`** (nur die Hülle liest sie; `JNPT_*` des Produkts werden
nach dem Muster `${VAR:-}` durchgereicht, leer = aus):

| Variable | Wer liest | Bedeutung |
|---|---|---|
| `JANUAPORT_IMAGE` | Compose | Pflicht, gepinnter Tag |
| `JNPT_DOMAIN` | Caddy, Netz-Alias | Box-Name |
| `JNPT_CADDY_TLS` | Caddy | auf der Box `tls internal` |
| `JNPT_ACME_EMAIL` | Caddy | globale Option, bei interner CA unbenutzt |
| `JNPT_LAN_ALIAS` | Caddy | optionaler zweiter Name |
| `JNPT_BIND_ADDR` | Compose, caddy-admin | Host-Bind 443/8443, `default_sni` |
| `JNPT_ACME_BIND_ADDR` | Compose | Host-Bind 80, bleibt Loopback |
| `JNPT_ABLAGE_HOST` | Compose | Host-Pfad der Ablage (Default `/srv/jnpt/ablage`) |
| `TS_HOSTNAME` | tailscale | Knotenname des Wartungs-Containers |
| `COMPOSE_PROFILES` | Compose | `wartung` = Fernwartung eingeräumt |
| `JNPT_SSO_*`, `JNPT_PUBLIC_URL`, `JNPT_UPDATE_*`, `JNPT_LICENSE_FETCH_*`, `JNPT_MAX_VERIFY_CONCURRENCY` | Gateway | Durchreiche |

**Host-Pfade:** `/opt/jnpt/box` (Hülle), `/opt/jnpt/tunnel` (Tunnel-Stack),
`/run/jnpt/tunnel` (tmpfs, Laufzeit-Schlüssel), `/srv/jnpt/ablage` (Ablage,
`chattr +i`), `/srv/jnpt/sicherung` (nur Host), `/etc/jnpt/smb/`,
`/etc/jnpt/rclone/`, `/var/lib/jnpt/rclone-*`, `/etc/default/jnpt-netz`,
`/usr/local/share/ca-certificates/jnpt-box-{caddy,admin}-ca.crt`.

**Units:** `jnpt-stack-nachstart.service`, Drop-in
`docker.service.d/10-netz-vor-docker.conf` (+ `/usr/local/sbin/jnpt-netz-warten`),
`jnpt-backup.{service,timer}` und `srv-jnpt-*.mount` (SMB),
`jnpt-sicherung-sharepoint.{service,timer}`, `jnpt-ablage-abgleich.{service,timer}`.

**Feste Adressen:** `10.201.44.0/24`, dynamisch `.128/25`; `caddy` `.10`,
`tailscale` `.11`, `caddy-admin` `.12`; `JNPT_TRUSTED_PROXY_CIDR` = genau diese
drei.

## Invarianten

1. **`jnpt` veröffentlicht NIE einen Host-Port.** Wege hinein: `caddy`
   (gefiltert), `caddy-admin` (LAN), `tailscale` (Tailnet), Tunnel-Client
   (Compose-Netz).
2. **Die Werkzeug-Fläche (443) ist exakt die `@public`-Whitelist** in
   `Caddyfile`: `/mcp` (exakt), `/mcp/v/*`, `/healthz`,
   `/.well-known/oauth-protected-resource` (+ Subtree). Alles andere 404. Nie
   einen Admin-Pfad aufnehmen. Die Direktiven sind eine Kopie der
   Produkt-Whitelist und werden nicht eigenständig verändert.
3. **Kein öffentlicher Endpunkt.** Der Cloud-KI-Weg ist ausgehend (Tunnel).
   harpoon-Ziele zeigen nur auf Caddy (Box-Name), **nie** auf `jnpt:8484`. Der Tunnel-Client
   selbst hängt seit JanuaPort/januaport#1781 nur an `jnpt_tunnel` (intern, nur Caddy darin) und
   erreicht das Gateway nicht; der Admin-Kanal ist ein eigenes Profil `tunnel-admin` mit
   Filter-Caddy (`Caddyfile.admin-tunnel`, nur `/admin/mcp` und lesend dessen OAuth-Metadaten). Wächter: `script-runner/internal/hygiene/box_tunnel_netz_test.go`. Im
   Funnel-Rückfall ist der Ingress ausschließlich `/mcp` am Host-Knoten; der
   Wartungs-Container wird nie veröffentlicht.
4. **Deny-inbound in zwei Schichten:** Compose-Bind default `127.0.0.1`,
   Host-Firewall `policy drop`. Keine Schicht allein ist der Schutz.
5. **SSH nur über `tailscale0`, nur Public-Key.** Ohne Opt-in kein
   `tailscale0`, kein Fernzugang — Absicht.
6. **Fernwartung nur mit Opt-in.** Das Profil `wartung` steht als
   `COMPOSE_PROFILES` in der `.env` und nirgends sonst — kein Skript und keine
   Unit schaltet es selbst ein. Tailnet-ACLs sperren per Standard; der Zugang
   ist eine benannte, entfernbare Regel.
7. **Kein Phone-Home, kein stehendes Monitoring durch den Hersteller.**
8. **Kein `:latest`, kein wandernder Tag.** `JANUAPORT_IMAGE` ist Pflicht ohne
   Default; `caddy` und `tailscale` stehen mit Version **und** Digest in der
   Compose (Caddy ab 2.11.9, Tailscale v1.104.7, JanuaPort/januaport#1428).
   Anheben: Digest per `docker buildx imagetools inspect <tag>` lesen, Version
   und Digest gemeinsam ändern, `script-runner/internal/hygiene/box_proxy_test.go`
   nachziehen. Alle drei Proxys laufen mit `no-new-privileges` und
   `cap_drop: [ALL]`; Caddy ergänzt `NET_BIND_SERVICE` und läuft `read_only` mit
   tmpfs `/tmp`. Tailscale braucht im Userspace-Modus keine Capability und läuft
   bewusst ohne `read_only` (Laufzeitdateien von `containerboot` ohne Gerät nicht
   belegt). Der Start mit der Härtung ist am Gerät nicht belegt.
9. **Keine echten Secrets, Namen, Adressen oder Kundendaten im Repository.**
   Nur `*.example`, RFC-5737-Adressen, `example.com`; `.gitignore` hält `.env`
   und `secrets/*` draußen.
10. **Die Box bootet ohne Menschen vollständig** — Netz vor Docker, Host-Resolver
    bleibt beim DHCP, nach **jedem** Reboot laufen **alle** Container. Beweis
    ist eine Reboot-Serie, nicht ein Boot.
11. **`JNPT_TRUSTED_PROXY_CIDR` ist fest** `10.201.44.10,10.201.44.11,10.201.44.12`,
    nie das Subnetz, nie per `${…}` überschreibbar — am Netz hängt auch der
    Tunnel-Client. Subnetz, `ip_range`, drei `ipv4_address` und Liste ändern
    sich nur gemeinsam.
12. **Die Sicherung hängt nie unter `/ablage`.** Die KI sieht sie per
    Konstruktion nicht.
    **Ein Abbruch räumt auf (#1785):** Beide Sicherungsskripte (`smb/jnpt-backup.sh`,
    `sharepoint/jnpt-sicherung-sharepoint.sh`) setzen ein `trap … EXIT`: Nach einem Fehler
    sind die lokale Kopie, das `.teil` und ein nicht gegengelesenes Artefakt am Ziel weg;
    Artefakte früherer Läufe und der Exit-Code bleiben. `ERFOLG=1` steht erst nach dem
    Gegenlesen. Wächter: `script-runner/internal/hygiene/box_sicherung_trap_test.go`
    (läuft die echten Skripte mit Attrappen unter `sh`).
13. **Der Master-Key gehört dem Kunden.** Er wird bei der Einrichtung erzeugt,
    geht versiegelt an den Kunden; der Hersteller behält keine Kopie.
14. **Geheimnisse stehen in `RUNBOOK.md` nie als Literal in einer Zeile.**
    Master-Key und Tailscale-Schlüssel kommen per `read -rs`, die Datei entsteht
    unter `umask 077`, danach `unset`; sonst läge der Wert im Shell-Verlauf und
    die Zwischendatei weltlesbar. Der Host-Knoten bekommt einen einmal nutzbaren,
    kurzlebigen Schlüssel und immer `--accept-dns=false`. Wächter:
    `../script-runner/internal/hygiene/box_runbook_test.go`.
15. **`schreibe_datei` in `hardening.sh` bricht bei jedem Schreibfehler ab.**
    Sie läuft im `if`, dort greift `set -e` nicht; `cat` und `install` tragen
    deshalb `|| fehler`. Ohne das meldet sie „geändert“, obwohl nichts auf der
    Platte steht. Die Funktion bleibt wortgleich mit `deploy/box/scripts/hardening.sh`
    im Produkt-Repo. Wächter: `../script-runner/internal/hygiene/box_hardening_test.go`.
16. **`--lan-cidr` ist geprüft (#1785).** `cidr_pruefen` in `hardening.sh` läuft vor jeder
    Änderung (auch vor der Root-Prüfung) und lässt nur `a.b.c.d/n` zu, mit Präfix
    `/16` bis `/32` und nur in 10.0.0.0/8, 172.16.0.0/12 oder 192.168.0.0/16; `0.0.0.0/0`,
    `/8`, öffentliche und Sondernetze (100.64/10, 169.254/16) scheitern mit `FEHLER`.
    **Offen:** 443 und 8443 hängen weiter an einem Schalter; ein getrenntes `--admin-cidr`
    ist nicht gebaut (Firewall-Ausgabe, eigenes Ticket). Wächter:
    `../script-runner/internal/hygiene/box_hardening_cidr_test.go`.
17. **Der Gateway-Container der Box lässt keine Capability und keinen Rechtegewinn zu (#1785).**
    `jnpt` trägt `cap_drop: [ALL]` und `no-new-privileges:true` (Wächter
    `box_gateway_haertung_test.go`); `read_only` fehlt noch (#373). **Offen:**
    `JNPT_LICENSE_FETCH_TOKEN` steht weiter als Umgebungswert im Gateway-Dienst (sichtbar in
    `docker inspect`). Der Kern kennt kein `JNPT_LICENSE_FETCH_TOKEN_FILE`
    (`cmd/jnpt/doc/konfiguration-env.md`, Stand 09.12.2026), also kein `_FILE`-Secret hier,
    bis der Kern es liest. Der Wert ist nur ein Default; ein im Tresor gespeicherter Token
    gewinnt.

16. **rclone sieht keine Wurzelgeheimnisse** (JanuaPort/januaport#1784). Der Abgleich
    verarbeitet alle fünf Minuten fremde Inhalte und läuft als 65532, der uid, der auch
    Master-Key, EBICS-Zugang und Plugin-Schlüssel gehören. Die Unit sperrt per
    `InaccessiblePaths=-/opt/jnpt -/etc/jnpt/ebics -/run/jnpt` (das `-` lässt den Start
    gelingen, wenn ein Pfad fehlt), setzt `PrivateDevices`, `ProtectKernelTunables/Modules/Logs`,
    `ProtectControlGroups`, `RestrictAddressFamilies=AF_INET AF_INET6`, ein leeres
    `CapabilityBoundingSet` und `PrivatePIDs=yes`: rclone läuft als 65532 wie die Gateway-Container
    und käme sonst über `/proc/<pid>/root` an den Sperren vorbei an den Master-Key. `PrivatePIDs`
    braucht systemd ≥ 257 (Debian 13, nicht 12); `ExecStartPre` bricht darunter ab, die Option wird
    nie still ignoriert. Die Prüfung steht in der Unit, nicht im Abgleich-Skript, weil die Option eine
    Eigenschaft der Unit ist und der Handlauf `resync` ohne Unit läuft. Was der Abgleich braucht (`/etc/jnpt/rclone`, `/var/lib/jnpt`,
    `/srv/jnpt`, `/usr/local/{bin,sbin}`) liegt nie unter diesen Sperren; der Wächter prüft es
    gegen die Pfade des Skripts. **Kein AF_UNIX** mit Absicht: rclone ist ein statisches
    Go-Binary mit eigenem Resolver, das Journal hängt systemd als Dateideskriptor an; AF_UNIX
    öffnete D-Bus und Docker-Socket. `secrets/` ist root 0700 (RUNBOOK 2.4): `cp -r` legt den
    Ordner sonst 0755 an. Die Sicherungs-Units (`jnpt-sicherung-sharepoint`, `jnpt-backup`) laufen als root, sprechen Docker und
    verarbeiten nur selbst erzeugte Artefakte; sie sind nicht abgeschottet, ihr Staging (Docker-Volume
    unter `/var/lib/docker`) ist für 65532 auf dem Host unerreichbar, was beide Skripte je Lauf
    prüfen (`setpriv … test -r`, sonst Abbruch). Eine eigene uid für rclone
    ist als Folgeticket offen (Gateway, Skript-Läufer, EBICS, agent-runner und rclone teilen 65532);
    für den Abgleich ist 65532 bisher Pflicht, weil die Ablage 65532 gehört (`fs.protected_hardlinks`).

## Bewusste Design-Entscheidungen

- **Projektname in der Datei statt `-p`.** Ohne Namen leitet Compose ihn vom
  Verzeichnis ab und legt leere Volumes an. Ein `-p`, an das jeder Hand-Start
  denken muss, ist eine Falle mit Datenverlust als Preis.
- **Wartungsprofil über `COMPOSE_PROFILES` in der `.env`** statt
  `--profile wartung` in Units und Befehlen. So startet der Boot, der Aktuator
  und jeder Hand-Start dasselbe — und ohne Opt-in nie den Wartungszugang. (Die
  Pilot-Anlage rief das Profil noch fest in der Boot-Unit.)
- **Die Hülle ist in sich geschlossen.** `Caddyfile` und `tailscale-serve.json`
  liegen als Kopie hier statt als relativer Mount in ein Produkt-Repository.
  Preis: eine zweite Stelle für die Whitelist — deshalb Invariante 2.
- **Zwei Caddy-Instanzen.** Die Betreiber-Fläche braucht `default_sni` (IP-Aufrufe
  senden kein SNI), eine globale Option; im Haupt-Caddy hätte sie die Whitelist
  berührt.
- **Interne CA statt ACME.** Die Box hat keinen öffentlichen Namen; der
  Box-Name lebt nur in der Box, im Identity-Provider und im Client-Dialog. Der
  Tunnel-Client vertraut der Wurzel per `CA_BUNDLE`.
- **Tunnel als eigener Stack**, nicht in dieser Compose: eigener Update-Takt,
  eigener Lebenszyklus; ein Neustart des Clients reißt das Gateway nie mit.
  Einzige Berührung: der Netz-Alias `${JNPT_DOMAIN}` am `caddy`.
- **Festes Netz direkt in der Compose, kein Override** — ein Override wäre eine
  zweite Datei, an die jeder denken müsste (die Aktuator-Liste gibt es, aber der Kern-Stack braucht sie nicht).
- **SSH-Grenze in der Firewall (`iifname "tailscale0"`), nicht als
  `ListenAddress`.** Die Tailnet-Adresse gibt es beim Boot noch nicht;
  `ListenAddress` ließe sshd scheitern. `iifname` statt `iif`, weil `iif` beim
  Laden ein existierendes Interface verlangt.
- **TPM2 über Clevis an PCR 7.** Debians initramfs-tools kennen den
  systemd-Token-Weg nicht; PCR 0 bräche das Auto-Unlock bei jedem BIOS-Update.
- **Nächtlicher Reboot nur mit belegtem Auto-Unlock** — sonst ist er ein
  Ausfallrisiko.
- **Port 80 bleibt zu.** Keine ACME-Challenge nötig; kein Port auf Vorrat.
- **Ausgehend offen.** Eine Outbound-Whitelist wäre für ein Gateway, das
  beliebige Kundensysteme anspricht, nicht wartbar.
- **SMB/SharePoint als Host-Sache.** Das Gateway sieht nur ein Verzeichnis; ein
  Client im Binary bräche das statische, CGO-freie Binary.
- **SMB: zwei Credential-Dateien, zwei Konten.** `srv-jnpt-sicherung.mount` liest
  `/etc/jnpt/smb/sicherung.cred`, die Ablage-Mounts `/etc/jnpt/smb/ablage.cred`
  (JanuaPort/januaport#1429). Ein gemeinsames Konto ließe die Seite, über die
  Ordner für die KI eingehängt werden, die Vollsicherungen lesen — und ein Konto
  nur für die Sicherung ließe die Ablage-Mounts scheitern. Wächter:
  `script-runner/internal/hygiene/box_smb_test.go`.

## Stolperfallen

- **Docker startet vor dem Netz.** `allow-hotplug` + DHCP: `network-online` ist
  sofort „erreicht". Caddy scheitert am Bind, das ist ein Start-Fehler, kein
  Crash — keine Restart-Politik holt ihn. `ifupdown-wait-online` allein reicht
  nicht (der Link kam Sekunden nach „fertig"); deshalb `jnpt-netz-warten` und
  `jnpt-stack-nachstart`. Handheilung: `up -d --force-recreate caddy caddy-admin`
  (ein `restart` bindet die Ports nicht neu).
- **nftables ist ein UND über alle Tabellen.** Ein `accept` beendet nur die
  eigene Kette; Dockers Freigaben ersetzen die `jnpt0`-Ausnahmen in unserer
  forward-Kette nicht. Die 443-Politik lebt in **forward** (DNAT vor dem
  Routing), nicht in input.
- **br_netfilter ist auf der Pilot-Box nicht geladen** (gemessen 14.10.2026,
  Docker 29.7.2). Verkehr innerhalb einer Bridge (jnpt ↔ vermittler auf
  `jnpt-plug0`) erreicht die forward-Kette deshalb nicht. Die Freigabe
  `iifname "jnpt-plug0" oifname "jnpt-plug0"` ist Versicherung für den Fall,
  dass ein späteres Docker das Modul lädt. Beleg: `lsmod | grep br_netfilter`.
- **Jedes Netz mit Weg durch die forward-Kette braucht einen festen Bridge-Namen
  und eine eigene Zeile.** Der Abholer des Skript-Läufers hängt am Netz `egress`
  (`jnpt-fetch0`); die Kette gibt ihm genau `tcp dport 22` frei, kein allgemeines
  `accept`. Ein zufälliges `br-<hash>` ließe die Container fehlerfrei laufen, aber
  nie einen Pin holen. Der Name steht **nur** in `docker-compose.script-runner.box.yml`:
  In der allgemeinen Läufer-Compose ließe ein fester Bridge-Name auf einem Host kein
  zweites Projekt zu („networks have same bridge name"; Tests, Probeläufe). `jnpt-apps0`
  steht in der Box-Compose, die nur auf der Box läuft, und ist dort unbedenklich.
  Der Plugin-Aktuator nimmt je Plugin eine `:`-Liste von Compose-Dateien
  (`COMPOSE_FILE`, ab Aktuator-Fassung 5, JanuaPort/januaport#1535); der Box-Deskriptor
  nennt Basis **und** Override, in dieser Reihenfolge. Ein Lauf ohne den
  Override würde `egress` ohne den Namen neu anlegen. Die Zeile steht in RUNBOOK 12
  und ist durch `TestBoxRunbookDeskriptorNenntBasisUndOverride` gehalten.
  `jnpt-apps0` ist wie `jnpt-plug0` nur innerhalb der Bridge
  frei. Wächter: `script-runner/internal/hygiene/box_netz_test.go` (Compose,
  Firewall-Zeilen und Apps-Netz zugleich). Die Gateway-Seite des Apps-Profils
  (Adresse im Netz, Listener, Caddy-Importe) ist in dieser Vorlage nicht
  nachgezogen; der Kern pflegt sie (RUNBOOK 12).
- **`flush ruleset` räumt Dockers Regeln ab.** `hardening.sh` startet Docker
  nach einem Ruleset-Wechsel neu; bleibt „No chain … DOCKER-FORWARD", hilft
  `systemctl restart docker`.
- **`docker compose` ohne `-f`** findet über den Verzeichnis-Aufstieg eine
  fremde Compose — kein Fehler, ein anderes Projekt.
- **Non-root-Container und Datei-Secrets.** Compose ohne Swarm ignoriert
  `uid`/`mode`; das Secret muss uid 65532 gehören. Master-Key als Hex.
- **`TS_AUTHKEY_FILE` wird vom Tailscale-Image ignoriert** — der Entrypoint-
  Wrapper liest den Key aus dem Secret.
- **Der Wartungs-Container bringt den Host nicht ins Tailnet** (Userspace). Zwei
  Schalter: Container und Host-`tailscaled`; der Entzug braucht beide.
- **Tailscale hängt den Resolver um** — ohne `--accept-dns=false` erben die
  Container MagicDNS.
- **Ein geänderter `networks`-Block** legt `jnpt_default` neu an und scheitert,
  solange der Tunnel-Client daran hängt — `jnpt` bleibt gestoppt. Nur im
  Wartungsfenster nach `RUNBOOK.md` §9.
- **`propagation: rslave` am Ablage-Bind** — ohne bleiben später gemountete
  Einstiegspunkte im Container leer, lautlos.
- **Ablage-Ordner nie ersetzen.** Das Gateway nagelt sie an Gerät + Inode fest;
  Heilung `docker kill -s HUP jnpt-jnpt-1`. Für CIFS `serverino`.
- **Alles in einer Ablage gehört 65532** (`fs.protected_hardlinks=1`; `move_file`
  verschiebt per Hardlink). Der SharePoint-Abgleich läuft deshalb als 65532.
- **harpoon:** ohne Ziel `unsupported channel`, Komma in `description` =
  Endlos-Neustart; `log.level` ohne `log.format` = Endlos-Neustart;
  `CA_BUNDLE`, nicht `SSL_CERT_FILE`.
- **Aktuator-`DOMAIN`** muss auf eine Fläche mit vertrautem Zertifikat zeigen,
  sonst rollt er jedes Update zurück.
- **Das Admin-Passwort vor dem Transport setzen** — sonst beansprucht der
  Erste im Kunden-LAN den Admin-Zugang.
- **Namen nicht „aufräumen".** Volume-, DB- und Key-Namen auf einer laufenden
  Anlage umzubenennen kostet Daten.
- **Pilotwerte gehören in keine Datei dieses Repositorys** — nicht in
  Beispiele, nicht in Kommentare, nicht in Commit-Nachrichten. Lehren aus dem
  Betrieb werden als allgemeine Stolperfalle formuliert.

## Verifikation

- `box_hardening_test.go` fährt `schreibe_datei` aus dem echten Skript ohne root
  (Ziel unter einer Datei, Zwischendatei auf `/dev/full`); `box_runbook_test.go` prüft die
  Geheimnis-Zeilen und das EBICS-Drop-in des Runbooks (#1539).
- `box_rclone_test.go` (#1784) prüft die Unit-Optionen als Pflicht (auch `PrivatePIDs`), die Versionsprüfung als
  Tabellentest mit einem Schein-`systemctl` (252/255/256 Abbruch, 257/258 ok, unlesbar Abbruch), die Staging-Prüfung
  der beiden Sicherungs-Skripte, dass keine gesperrte Pfadgruppe
  einen Pfad des Abgleichs enthält, `systemd-analyze security --offline` (übersprungen, wo das
  Werkzeug fehlt), `secrets/` 0700 im Runbook samt Probe-Rezept, und fährt `install-rclone.sh`
  netzfrei: falsche Summe, leere oder fremde Datei und unbekannte Version brechen ohne
  Installation ab, die passende Summe installiert. Die Wirkung am Gerät (Probe im Runbook)
  ist damit nicht belegt.
- `bash -n` für alle Shell-Skripte, `python3 -m py_compile` für
  `scripts/lasttest.py` und `sharepoint/*.py`.
- `docker compose -f docker-compose.box.yml config -q` mit gesetztem
  `JANUAPORT_IMAGE`, einmal ohne und einmal mit `COMPOSE_PROFILES=wartung`
  (der Dienst `tailscale` erscheint nur dann). Ohne `JANUAPORT_IMAGE` bricht
  Compose ab — gewollt.
- Secret-Scan: `.github/workflows/secret-scan.yml` (gitleaks über die ganze
  Historie).
- Am Gerät: Reboot-Serie, Rundlauf nach `RUNBOOK.md` §6. `hardening.sh` ist
  ohne Debian-Host nicht prüfbar (nftables, sshd, rfkill).

## Verwandt

`README.md` · `RUNBOOK.md` · `tunnel/README.md` · `sharepoint/README.md` ·
`../ebics-abholer/`
