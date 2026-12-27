# CLAUDE.md — desktop-runner/tools/icon

## Verantwortung

Erzeugt die Windows-Icon-Ressource von `desktop-runner.exe` und `jnpt-bedienfeld.exe` (JanuaPort/januaport#1654) als
`rsrc_windows_amd64.syso` im Läuferordner und in `cmd/bedienfeld`, dazu eine eigene für `cmd/setup` (#2136: dasselbe
Symbol plus Manifest). Eigenes Go-Modul (`go.mod` hier), damit das Hauptmodul
keine Abhängigkeit dafür bekommt; `go build ./...` im Hauptmodul sieht diesen Ordner nicht. Kein Teil des Releases: Der
Release-Bau (`desktop-runner-release.yml`) bleibt unverändert, er baut mit der eingecheckten `.syso`.

## Herkunft und Erzeugen

- **Quelle:** `pitch/brand/januaport-logo/png-2500/Icon_Farbe2500px.png` im Kern-Repo (Markendatensatz vom 14.09.2026,
  Designer-Lieferung). SHA-256 gepinnt in `QuelleSHA256`; ein anderes Bild wird abgewiesen. Nichts wird neu gezeichnet.
- **Befehl:** `cd desktop-runner/tools/icon && go run . -quelle <Kern-Repo>/pitch/brand/januaport-logo/png-2500/Icon_Farbe2500px.png`
  schreibt die drei Dateien (`-ziele` und `-setup` ändern die Ordner). Mit dem im Modul genannten Go (1.26.12,
  `GOTOOLCHAIN=go1.26.12`) entstehen die eingecheckten Bytes; ein neueres Go verkleinert abweichend. Bibliothek `github.com/tc-hib/winres v0.3.1` (go.mod/go.sum gepinnt,
  reines Go, kein CGO, kein Werkzeug auf dem Release-Runner).
- **Schritte:** (1) auf die deckende Fläche zuschneiden, quadratisch, 4 % transparenter Rand je Seite (`Zuschneiden`); ohne
  Zuschnitt läge um das Zeichen ein Rand von 10 bis 16 % je Seite, bei 16 px bliebe zu wenig Zeichen; (2) mit Lanczos2 auf 16, 24, 32, 48,
  64, 128 und 256 verkleinern und als eine Symbolgruppe `APP` in ein COFF-Objekt (AMD64) schreiben (`Objekt`). 256 und die
  kleineren Größen sind PNG-Bilder in der Ressource (ab Windows Vista).
- **Deterministisch:** Die Bytes hängen nur von den Pixeln ab (kein Zeitstempel im COFF-Kopf, feste Reihenfolge, keine
  Zufallswerte); `TestObjektIstDeterministisch`. Die Rechnung der Verkleinerung ist Gleitkomma; die eingecheckte Datei stammt von
  Linux/amd64, auf einer anderen Architektur (arm64 verschmilzt Multiplikation und Addition) können einzelne Pixelwerte abweichen.
  Darum prüft der Test nur, wenn `JNPT_ICON_QUELLE` und `JNPT_ICON_SYSO` gesetzt sind
  (`TestEingechecktesSysoEntsprichtDerQuelle`), und der Läufer-Test `icon_syso_test.go` im Hauptmodul prüft Inhalt statt Bytes.

## Entscheidungen

- **Nur Explorer, Taskleiste, Startmenü-Eintrag.** Das Infobereich-Symbol des Bedienfelds bleibt ein Pixel-Symbol in
  Zustandsfarben (grün, gelb, rot, violett, orange tragen Bedeutung, Invariante 16); es wird nicht aus der Ressource geladen.
  Wächter: `TestInfobereichSymbolBleibtZustandsfarbe` (`internal/panel/icon_guard_test.go`).
- **Nur im Windows/amd64-Bau.** Der Dateiname `*_windows_amd64.syso` ist die Bedingung: Der Go-Befehl nimmt die Datei nur für
  dieses Paar auf (`TestIconRessourceNurImWindowsBau` mit `go/build`). Der Linux-Server-Läufer bleibt bytegleich.
- **Läufer und Bedienfeld: keine zweite Ressource.** Weder Manifest noch Versionsinfo (Invariante 30: kein Manifest;
  Version über `-X`).
- **Setup: Symbol und Manifest** (`SetupObjekt`): `asInvoker`, Common Controls 6 (Voraussetzung für
  `TaskDialogIndirect`), DPI je Monitor, ab Windows 10.
- **Zwei Dateien, gleiche Bytes**, weil `.syso` je Paketordner gilt (`TestIconRessourcenSindBytegleich`).

## Stolperfallen

- Dunkles Zeichen auf transparentem Grund: Auf dunkler Taskleiste kann es flach wirken. Das ist ein Sichtbefund für das
  Testgerät; die weiße Fassung (`Icon_Weiss…`) wäre eine Entscheidung von MARKETING, nicht des Implementierers.
- Die Dateien nie von Hand ändern, immer neu erzeugen; `.gitattributes` hält sie als `binary`.
