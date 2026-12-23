# Beiträge zu januaport-plugins

Dieses Repository gehört zur **JanuaPort GmbH** und steht unter der
[Apache License 2.0](LICENSE). Beiträge sind willkommen — auf Deutsch oder
Englisch.

**Melde dich zuerst.** Öffne für alles außer einer Tippfehler-Korrektur ein
Issue. Wir sagen dir dort, ob wir den Beitrag aufnehmen wollen — das erspart dir
Arbeit, die wir am Ende nicht zusammenführen können.

**Keine Kundendaten, keine personenbezogenen Daten.** Nicht im Code, nicht in
Beispielen, Testdaten, Screenshots, Logauszügen, Dateinamen oder
Commit-Nachrichten. Brauchst du ein Beispiel, erfinde es. Ein öffentliches
Repository ist dauerhaft: Was einmal in der Historie steht, bekommt man nicht
mehr heraus.

**Keine Schlüssel und Zugangsdaten** — auch nicht „nur zum Testen" und auch nicht
auskommentiert. Ist doch etwas hineingeraten, sag es uns sofort: Der Schlüssel
muss gewechselt werden, das Entfernen des Commits allein genügt nicht.

**Bei Spezifikationen: einmal gegen die echte Schnittstelle gelaufen sein.**
Gleiche Endpunkt, Parameter, Antwort und die Kopfzeilen der Anfrage gegen die
offizielle Dokumentation des Anbieters ab und verlinke die Stelle. Schreib dazu,
was du beobachtet hast — ohne Zugangsdaten und ohne echte Daten. Hast du keinen
echten Zugang, sag das: Ein ungeprüfter Entwurf ist willkommen, er wird nur nicht
als geprüft zusammengeführt.

**Sei ehrlich über Grenzen.** Beschreibungen von Werkzeugen und Integrationen
sind ein Produktmerkmal — eine KI wählt allein danach aus, was sie aufruft.
Versprich nichts, was die Schnittstelle nicht hält, und schreib dazu, was sie
**nicht** kann.

**Pull Requests:** eine Sache je Pull Request, mit Bezug auf das Issue, und
beschreib, **wie du geprüft hast** — nicht nur, was du geändert hast. Wenn wir
einen Beitrag nicht aufnehmen, sagen wir den Grund.

**GitHub-Releases:** Nur der Windows-Desktop-Läufer wird „Latest“, denn der Kern verlinkt
`releases/latest/download/desktop-runner.exe` (#1652). Wer für ein anderes Modul eine
GitHub-Release anlegt, setzt `make_latest=false`; der Workflow `release-latest` prüft das.
Die Linux-Vorschau (`linux-runner-v0.Y.Z`) bleibt immer Pre-Release.
Auch der Windows-Läufer entsteht zunächst als Pre-Release (Tag-Push oder `workflow_dispatch`). Auf Latest hebt ihn
nur `desktop-runner-promote.yml` mit der PO-Freigabe als Eingabe (`desktop-runner/README.md`, „Release auslösen“).

**Herkunft beim Tag-Weg (JanuaPort/januaport#2151):** Die Tags von `agent-runner`, `script-runner`, `google-reporting`,
`linkedin-seite`, `bing-webmaster` und `ebics-abholer` bauen nur, wenn der getaggte Commit auf `main` liegt. Der erste Job
`herkunft` prüft das (`scripts/release-tag-herkunft.sh`), alle anderen Jobs hängen daran; `scripts/release-tag-herkunft_test.sh`
hält das im Workflow `release-latest` fest. Die Läufer-Tags `desktop-runner-v*` und `linux-runner-v*` schützt die Tag-Regel
(nur Admins legen an).
Die Prüfung ergänzt die Regeln des Repositorys, sie ersetzt sie nicht.

**Sicherheitslücken** bitte nicht als öffentliches Issue, sondern an
`security@januaport.ai`.

Dein Beitrag erscheint unter der Apache License 2.0 — wie alles hier.
