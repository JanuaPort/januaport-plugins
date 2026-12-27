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

## Nutzlast (für den Release-Bau, B-3)

Ohne den Tag `nutzlast` baut das Programm ohne die EXE und endet beim Installieren mit S-16. Für das Release:

1. Die **signierten** `desktop-runner.exe` und `jnpt-bedienfeld.exe` nach `cmd/setup/nutzlast/` legen (dort ignoriert
   git alles außer `.gitignore`).
2. Bauen mit `-tags nutzlast` und `-ldflags "-H=windowsgui -X main.version=<Version> -X
   main.pruefsummeLaeufer=<SHA-256> -X main.pruefsummeBedienfeld=<SHA-256>"`. Die Version ist die der
   eingebetteten EXE, die Summen sind die der signierten Dateien (hex).
3. Danach das Setup selbst signieren.

Der Ablauf samt Standardkonto ist in `probe/setup-durchlauf.ps1` (nur CI) nachgestellt. Die Prüfmaschine hat keine
Anmeldesitzung, eine Aufgabe startet dort nicht: Der Durchlauf misst dann den Autostart-Rückfall (HKCU Run). Der Start
über die Aufgabe ist nur auf einem Gerät belegbar.

## Prüfen

`go test ./cmd/setup/`, `GOOS=windows go vet ./cmd/setup/`; Dialoge, DLL-Suchpfad und Aufruf nur in der
Windows-CI.
