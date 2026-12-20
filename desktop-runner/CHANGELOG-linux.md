# Linux-Server-Läufer

## Unveröffentlicht

- Ein gesperrter Läufer (Aufräumen verwaister Container gescheitert) meldet nicht mehr „bereit“; der Alarm „nicht bereit“ greift damit (JanuaPort/januaport#2074).

## 0.1.1 — 2026-12-20

- B1 Bei abgewiesenem Kopplungscode über HTTP erklärt ein Hinweis die Loopback-Grenze. Unbekannte und abgelaufene Codes ergeben dieselbe Meldung.
- B2 Podman 4 erhält für das Token-tmpfs `U`. Die Docker-Argumente bleiben gleich.
- B3 Das Rezept für podman-remote verwendet einen privaten Laufzeitordner bei unveränderter Unit-Härtung. Startdiagnosen helfen bei Ordner- und Socket-Problemen.
- B4 `status`, `pair` und `run` melden eine belegte Zustandssperre im Klartext.
- B5 Die Installationsanleitung erklärt das AppArmor-Profil für rootlesskit unter Ubuntu 24.04.

## 0.1.0 — 2026-12-20

Erste Vorschau des Linux-Server-Modus mit Vertrag 2, nur für linux/amd64.
Rootless-Betrieb empfohlen. Der Einsatzbeleg folgt in JanuaPort/januaport#2064.
