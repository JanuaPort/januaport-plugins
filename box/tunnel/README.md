# box/tunnel — das Profil des Tunnel-Clients für die Box

Hier liegt **ausschließlich** die Profil-Vorlage für den OpenAI-Tunnel-Client
auf der Box (`profiles/box.yaml.example`). Einbau und Prüfung:
[`../RUNBOOK.md`](../RUNBOOK.md), Abschnitt „Anbindung".

**Nicht hier, mit Absicht:** Die Compose des Tunnel-Stacks, die systemd-Units
für den Schlüsselwechsel und die tmpfiles-Regel für `/run/jnpt/tunnel` gelten
für jede JanuaPort-Anlage, nicht nur für die Box. Sie werden mit JanuaPort
ausgeliefert und liegen (noch) nicht in diesem Repository. Zwei Vorlagen für
dieselbe Sache wären eine zu viel — und die falsche wird irgendwann kopiert.

Was der Stack auf der Box leisten muss, damit dieses Profil passt:

| Was | Erwartung |
|---|---|
| Stack | eigener Compose-Projektname, Ablage `/opt/jnpt/tunnel/` |
| Netz | hängt an `jnpt_tunnel` (extern, intern, von `docker-compose.box.yml` angelegt, dort nur Caddy) und an einem **eigenen** Ausgangsnetz (Bridge `jnpt-tunnel0`), **nie** an `jnpt_default` (JanuaPort/januaport#1781); Box-Compose zuerst ausrollen |
| Profil | `/opt/jnpt/tunnel/profiles/box.yaml` read-only im Container |
| Laufzeit-Schlüssel | das **Verzeichnis** `/run/jnpt/tunnel` read-only nach `/run/secrets/jnpt` |
| Kanal `main` | `https://<BOX_NAME>/mcp` über Caddys Whitelist (Alias im Netz `jnpt_tunnel`), nie `jnpt:8484` |
| Vertrauen zur Box-CA | `CA_BUNDLE` auf die Wurzel der Box (additiv zu den System-Wurzeln) |
| Health | im Container `0.0.0.0:8080`, auf dem Host nur `127.0.0.1:8081` |

Warum das Verzeichnis und nicht die Datei: Ein Datei-Bind-Mount hält den alten
Inode fest; ein erneuerter Schlüssel käme im Container nie an.

**Netztrennung (JanuaPort/januaport#1781).** Der Tunnel-Client ist ein Dritt-Image. Am
Gateway-Netz erreichte er mit `jnpt:8484` jede Route, auch Admin-GUI, Admin-API und Erst-Setup.
Darum hängt er nur an `jnpt_tunnel`; die Firewall (`scripts/hardening.sh`) lässt `jnpt-tun0`
nur innerhalb der Bridge und die Ausgangs-Bridge `jnpt-tunnel0` nur mit tcp/443 durch.

**Admin-Kanal: bewusste Ausnahme, standardmäßig aus.** Er läuft als eigener Tunnel-Stack und
braucht das Compose-Profil `tunnel-admin` der Box-Compose: Der Filter-Caddy `caddy-admin`
(Port 8444, Alias im Tunnel-Netz) lässt **genau `/admin/mcp`** durch (`Caddyfile.admin-tunnel`);
Admin-GUI, `/api/*` und `/setup` ergeben 404. Das volle `caddy-admin` (8443, LAN) hängt nie an
`jnpt_tunnel`. Das öffnet aus der Tunnel-Cloud den Admin-MCP, geschützt durch den eigenen
Admin-Token je Person bzw. Admin-SSO; Empfehlung (keine Pflicht): beim Tunnel-Anbieter einen
eigenen Hostnamen mit Zugriffsregel. Umstellung: `../RUNBOOK.md`, Abschnitt „Tunnel-Netz".
