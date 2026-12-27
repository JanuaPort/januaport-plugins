# CLAUDE.md: desktop-runner/cmd/setup

## Verantwortung

`JanuaPort-Setup.exe` (JanuaPort/januaport#2136): das Programm um den Ablauf aus
[internal/setup](../../internal/setup/CLAUDE.md). Hier liegen nur Aufruf, Zusammensetzen der Adapter
(`internal/setupwin`), Dialoge und Nutzlast. Fachregeln und Texte stehen nicht hier.

Aufrufe: ohne Argument (sichtbar), `still`, `entfernen`, `entfernen still`, `entfernen still kopplung`. Jedes andere
Argument endet ohne Änderung mit Fehler. Rückgabewerte: siehe internal/setup; ein stiller Lauf wartet höchstens
10 Minuten auf ein laufendes Skript.

## Invarianten

- Bibliotheken nur aus System32: `SetDefaultDllDirectories` in `init`, sonst `windows.NewLazySystemDLL`, keine
  statischen Importe außerhalb von System32 (`dll_windows_test.go`).
- Zuerst in den Systemordner wechseln; geht das nicht, endet der Lauf ohne Änderung.
- Ist die Erhöhung nicht lesbar, gilt der Lauf als erhöht.
- Kein `webviewloader`: Sein Import setzt Umgebungsvariablen. WebView2 wird über die Registry erkannt.
- Dialoge: `TaskDialogIndirect`, Texte, Titel und Vorbelegung allein aus `internal/setup`; Esc und Kreuz ergeben -1.
  Der Zeiger auf die Struktur bleibt über `runtime.Pinner` am Ort.
- `rsrc_windows_amd64.syso` (Symbol, Manifest `asInvoker`, Common Controls 6, DPI) kommt aus
  [tools/icon](../../tools/icon/CLAUDE.md).

## Nutzlast und Release

Ohne den Tag `nutzlast` baut das Programm ohne die EXE und endet beim Installieren mit S-16. Gebaut wird mit Nutzlast
allein durch [tools/setup-bauen.ps1](../../tools/setup-bauen.ps1) (`-Version -Laeufer -Bedienfeld -Aus`), für das Release
und für die CI-Probe dasselbe Skript: Es legt die EXE nach `cmd/setup/nutzlast/` (git ignoriert dort alles außer
`.gitignore`), baut mit `-trimpath -tags nutzlast` und `-ldflags "-H=windowsgui -X main.version -X
main.pruefsummeLaeufer -X main.pruefsummeBedienfeld"`, prüft mit `setup-gegenprobe.ps1`, dass beide EXE byte-gleich im
Ergebnis stehen, und räumt die Kopien wieder ab. Es prüft **keine** Signaturen.

Im Release (`.github/workflows/desktop-runner-release.yml`): `sign` signiert die EXE → `setup-build` (kein Environment,
kein `id-token`) ruft erst `signatur-pruefen.ps1` (Status `Valid`, Unterzeichner genau `JanuaPort GmbH`), dann
`setup-bauen.ps1` mit Tag-Version → `setup-sign` signiert nur das Setup, prüft Signatur und Herausgeber aller drei Dateien und schreibt `SHA256SUMS` → `publish` wiederholt
die Byte-Probe (eigener Code ohne Checkout). Reihenfolge und Rechte hält `scripts/check-release-setup.sh` fest; die
Werkzeuge prüft `probe/setup-release-tests.ps1` (Windows-CI, mit `-Tools` auch gegen verfälschte Kopien).

Der Ablauf samt Standardkonto ist in `probe/setup-durchlauf.ps1` (nur CI) nachgestellt. Die Prüfmaschine hat keine
Anmeldesitzung, eine Aufgabe startet dort nicht: Der Durchlauf misst dann den Autostart-Rückfall (HKCU Run). Der Start
über die Aufgabe ist nur auf einem Gerät belegbar.

## Prüfen

`go test ./cmd/setup/`, `GOOS=windows go vet ./cmd/setup/`; Dialoge, DLL-Suchpfad und Aufruf nur in der
Windows-CI.
