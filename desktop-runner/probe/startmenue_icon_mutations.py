"""Mutationen fuer Startmenue-Eintrag, Einzelinstanz und Icon (JanuaPort/januaport#1653, #1654).

Jeder Mutant muss kompilieren und dann an seinem benannten Test scheitern (rot). Laeuft lokal mit Go, ohne Docker und
ohne native Ausfuehrung; Mutanten an cmd/bedienfeld werden zusaetzlich fuer Windows kompiliert (Kompilierung ist kein
nativer Beleg). Alle geaenderten Bytes und verschobenen Dateien werden in finally exakt wiederhergestellt. Es werden keine
Berichtsdateien geschrieben.

  python3 probe/startmenue_icon_mutations.py [label ...]

Ein Eintrag besteht aus: Label, Modul-Ordner (relativ zu desktop-runner), Paket, Tests (mit | getrennt) und Aenderungen.
Aenderung: ("text", Datei, alt, neu) | ("umbenennen", Datei, neuer Name) | ("anhaengen", Datei, Bytes).
"""
from pathlib import Path
import os
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
INSTALL = "internal/platform/install.go"
ENTRY = "internal/platform/startmenu.go"
INSTANCE = "internal/panel/instance.go"
WININST = "cmd/bedienfeld/instance_windows.go"
UI = "cmd/bedienfeld/main_windows.go"
ICONGEN = "tools/icon/main.go"
SYSO = "rsrc_windows_amd64.syso"
SYSO_UI = "cmd/bedienfeld/rsrc_windows_amd64.syso"


def text(file, old, new):
    return ("text", file, old, new)


CASES = [
    # --- install/uninstall: Naht StartMenu ---
    ("menu-anlegen-fehlt", ".", "internal/platform", "TestInstallLegtStartmenuEintragFuerDasBedienfeldAn",
     [text(INSTALL, "err = menu.Create(panelExe)", "err = nil")]),
    ("menu-ruecknahme-fehlt", ".", "internal/platform", "TestInstallFehlerStelltAutostartUndStartmenuWieder",
     [text(INSTALL, "return false, errors.Join(err, restoreMenu(), restorePanel(), restoreRunner())",
           "_ = restoreMenu\n\t\treturn false, errors.Join(err, restorePanel(), restoreRunner())")]),
    ("menu-snapshot-fehler-ignoriert", ".", "internal/platform", "TestInstallStartmenuSnapshotFehlerAendertNichts",
     [text(INSTALL, "restoreMenu, err := menu.Snapshot()\n\tif err != nil {", "restoreMenu, err := menu.Snapshot()\n\tif false {")]),
    ("menu-uninstall-vergessen", ".", "internal/platform", "TestUninstallRaeumtStartmenuAuchBeiAutostartFehler",
     [text(INSTALL, "errors.Join(UninstallWith(runner), UninstallWith(panel), menu.Remove())", "errors.Join(UninstallWith(runner), UninstallWith(panel))")]),
    ("menu-uninstall-bricht-ab", ".", "internal/platform", "TestUninstallRaeumtStartmenuAuchBeiAutostartFehler",
     [text(INSTALL, "errors.Join(UninstallWith(runner), UninstallWith(panel), menu.Remove())",
           "func() error {\n\t\tif err := UninstallWith(runner); err != nil {\n\t\t\treturn err\n\t\t}\n\t\treturn errors.Join(UninstallWith(panel), menu.Remove())\n\t}()")]),
    ("menu-uninstall-autostart-bei-menuefehler", ".", "internal/platform", "TestUninstallRaeumtAutostartAuchBeiStartmenuFehler",
     [text(INSTALL, "errors.Join(UninstallWith(runner), UninstallWith(panel), menu.Remove())",
           "func() error {\n\t\tif err := menu.Remove(); err != nil {\n\t\t\treturn err\n\t\t}\n\t\treturn errors.Join(UninstallWith(runner), UninstallWith(panel))\n\t}()")]),
    # --- Dateiteil ---
    ("eintrag-name", ".", "internal/platform", "TestStartmenuEintragHeisstJanuaPort",
     [text(ENTRY, 'StartMenuLinkName      = "JanuaPort.lnk"', 'StartMenuLinkName      = "Bedienfeld.lnk"')]),
    ("eintrag-alter-bleibt", ".", "internal/platform", "TestStartmenuCreateEntferntDenAltenEintrag",
     [text(ENTRY, "\treturn e.removeAlt()\n}\n\nfunc (e startMenuEntry) removeAlt()", "\treturn nil\n}\n\nfunc (e startMenuEntry) removeAlt()")]),
    ("eintrag-ordner-erzwungen", ".", "internal/platform", "TestStartmenuRemoveLaesstFremdesUndDenOrdnerStehen",
     [text(ENTRY, "e.removeAlt())\n\t_ = os.Remove(e.dir)", "e.removeAlt())\n\t_ = os.RemoveAll(e.dir)")]),
    ("eintrag-fehlender-eintrag-ist-fehler", ".", "internal/platform", "TestStartmenuRemoveOhneEintragIstKeinFehler",
     [text(ENTRY, "if errors.Is(err, fs.ErrNotExist) {\n\t\treturn nil\n\t}\n\treturn err", "return err")]),
    ("eintrag-ohne-ordneranlage", ".", "internal/platform", "TestStartmenuCreateLegtOrdnerUndVerknuepfungAn",
     [text(ENTRY, "if err := os.MkdirAll(e.dir, 0o750); err != nil {\n\t\treturn err\n\t}\n\tif err := e.link", "if err := e.link")]),
    ("eintrag-vorheriges-nicht-wiederhergestellt", ".", "internal/platform", "TestStartmenuSnapshotStelltVorherigeVerknuepfungWieder",
     [text(ENTRY, "\t\t\tif !had {", "\t\t\tif !had || true {")]),
    ("eintrag-vorhandener-ordner-entfernt", ".", "internal/platform", "TestStartmenuSnapshotLaesstVorhandenenOrdnerStehen",
     [text(ENTRY, "if !dirExisted && len(saved) == 0 {", "if len(saved) == 0 || dirExisted && false {")]),
    ("eintrag-neuer-ordner-bleibt", ".", "internal/platform", "TestStartmenuSnapshotOhneVorherigesRaeumtAufAuchNachHalbemSchreiben",
     [text(ENTRY, "if !dirExisted && len(saved) == 0 {", "if false && !dirExisted && len(saved) == 0 {")]),
    # --- Einzelinstanz ---
    ("instanz-fail-closed", ".", "internal/panel", "TestInstanzDuplikatNurBeiEindeutigemBefund",
     [text(INSTANCE, "return created && lastError == errorAlreadyExists", "return lastError == errorAlreadyExists || !created")]),
    ("instanz-ohne-sid", ".", "internal/panel", "TestInstanzNameJeBenutzer",
     [text(INSTANCE, "return `Local\\JanuaPort-Bedienfeld-` + sid", "return `Local\\JanuaPort-Bedienfeld`")]),
    ("instanz-global", ".", "internal/panel", "TestInstanzNameJeBenutzer",
     [text(INSTANCE, "return `Local\\JanuaPort-Bedienfeld-` + sid", "return `Global\\JanuaPort-Bedienfeld-` + sid")]),
    ("instanz-pruefung-fehlt", ".", "internal/panel", "TestEinzelinstanzBeendetStill",
     [text(UI, "\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}\n", "")]),
    ("instanz-pruefung-zu-spaet", ".", "internal/panel", "TestEinzelinstanzBeendetStill",
     [text(UI, "\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}\n\truntime.LockOSThread()", "\truntime.LockOSThread()\n\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}")]),
    ("instanz-zweig-zeigt-fenster", ".", "internal/panel", "TestEinzelinstanzBeendetStill",
     [text(UI, "\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}", "\tif anotherInstance() {\n\t\tshowWindow.Call(0, 1)\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}")]),
    ("instanz-zweig-ohne-return", ".", "internal/panel", "TestEinzelinstanzBeendetStill",
     [text(UI, "\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}", "\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\tdpi.DeclareAwareness()\n\t}")]),
    ("instanz-sprechblase", ".", "internal/panel", "TestEinzelinstanzBeendetStill",
     [text(WININST, "\tif !duplicate {\n\t\tinstanceMutex = handle\n\t}", "\tif !duplicate {\n\t\tinstanceMutex = handle\n\t} else {\n\t\tnotifyIcon.Call(1, 0)\n\t}")]),
    ("instanz-vordergrund", ".", "internal/panel", "TestEinzelinstanzBeendetStill|TestFokusWaechter",
     [text(WININST, "\tif !duplicate {\n\t\tinstanceMutex = handle\n\t}", "\tif !duplicate {\n\t\tinstanceMutex = handle\n\t} else {\n\t\tsetForegroundWindow.Call(0)\n\t}")]),
    ("instanz-zweites-mutex", ".", "internal/panel", "TestEinzelinstanzBeendetStill",
     [text(UI, "\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}", 'cm := systemDLL("kernel32.dll").proc("CreateMutexW")\n\t_ = cm\n\tif anotherInstance() {\n\t\tzweiterStart(zeigen)\n\t\treturn\n\t}')]),
    ("instanz-zweig-ohne-signal", ".", "internal/panel", "TestEinzelinstanzBeendetStill",
     [text(UI, "\t\tzweiterStart(zeigen)\n\t\treturn\n", "\t\treturn\n")]),
    # --- Icon ---
    ("icon-syso-ohne-arch-suffix", ".", ".", "TestIconRessourceNurImWindowsBau",
     [("umbenennen", SYSO, "rsrc.syso")]),
    ("icon-syso-fehlt-im-bedienfeld", ".", ".", "TestIconRessourceLiegtInBeidenHauptpaketen",
     [("umbenennen", SYSO_UI, "rsrc_windows_386.syso")]),
    ("icon-syso-weicht-ab", ".", ".", "TestIconRessourcenSindBytegleich",
     [("anhaengen", SYSO_UI, b"\0")]),
    ("icon-groesse-fehlt", "tools/icon", ".", "TestGroessenSindDieSiebenWindowsStufen",
     [text(ICONGEN, "var Groessen = []int{16, 24, 32, 48, 64, 128, 256}", "var Groessen = []int{16, 32, 48, 64, 128, 256}")]),
    ("icon-ohne-rand", "tools/icon", ".", "TestZuschneidenEntferntRandUndBleibtQuadratisch",
     [text(ICONGEN, "const randAnteil = 4", "const randAnteil = 0")]),
    ("icon-quelle-ungeprueft", "tools/icon", ".", "TestQuelleMitFalscherSummeWirdAbgewiesen",
     [text(ICONGEN, "got != erwartet {", "got != erwartet && false {")]),
    ("icon-infobereich-klassensymbol", ".", "internal/panel", "TestInfobereichSymbolBleibtZustandsfarbe",
     [text(UI, "Background: 6, Cursor: cursor}", "Background: 6, Cursor: cursor, Icon: 1}")]),
    ("icon-infobereich-aus-ressource", ".", "internal/panel", "TestInfobereichSymbolBleibtZustandsfarbe",
     [text(UI, 'getModuleHandle  = systemDLL("kernel32.dll").proc("GetModuleHandleW")', 'getModuleHandle  = systemDLL("kernel32.dll").proc("GetModuleHandleW")\n\tloadIconRes      = user.proc("LoadIconW")')]),
    ("icon-infobereich-farbe-fehlt", ".", "internal/panel", "TestInfobereichSymbolBleibtZustandsfarbe",
     [text(UI, ', "orange": 0xe8731a}', "}")]),
]


def command(args, cwd, timeout=400, env=None):
    r = subprocess.run(args, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=timeout, env=env)
    return r.returncode, r.stdout.decode(errors="replace")


def run(case):
    label, module, package, tests, edits = case
    package = package if package.startswith(".") else "./" + package
    originals = {}   # Pfad -> Bytes
    moved = []       # (neu, alt)
    try:
        for edit in edits:
            kind = edit[0]
            if kind == "text":
                _, name, old, new = edit
                path = ROOT / name
                originals.setdefault(path, path.read_bytes())
                source = path.read_text(encoding="utf-8")
                if source.count(old) != 1:
                    raise RuntimeError(f"{label}: Anker {source.count(old)}x statt 1: {old!r}")
                path.write_bytes(source.replace(old, new).encode("utf-8"))
            elif kind == "umbenennen":
                _, name, neu = edit
                alt = ROOT / name
                ziel = alt.with_name(neu)
                alt.rename(ziel)
                moved.append((ziel, alt))
            elif kind == "anhaengen":
                _, name, data = edit
                path = ROOT / name
                originals.setdefault(path, path.read_bytes())
                path.write_bytes(path.read_bytes() + data)
        mod = ROOT / module
        if any(e[0] == "text" and e[1] in (UI, WININST) for e in edits):
            env = dict(os.environ, CGO_ENABLED="0", GOOS="windows", GOARCH="amd64")
            code, out = command(["go", "build", "-o", os.devnull, "./cmd/bedienfeld"], ROOT, env=env)
            if code:
                raise RuntimeError(f"{label}: Windows-Kompilierung scheitert, das ist KEINE Ablehnung\n{out}")
        code, out = command(["go", "vet", package], mod)
        if code:
            raise RuntimeError(f"{label}: Kompilierung scheitert, das ist KEINE Ablehnung\n{out}")
        code, out = command(["go", "test", "-count=1", "-timeout=120s", "-run=^(" + tests + ")$", package], mod)
        failed = [t for t in tests.split("|") if "--- FAIL: " + t in out]
        if code == 0 or not failed:
            raise RuntimeError(f"{label}: ueberlebt oder Infrastrukturfehler\n{out}")
        print(f"{label}: ROT ({', '.join(failed)})", flush=True)
    finally:
        for neu, alt in moved:
            if neu.exists():
                neu.rename(alt)
        for path, original in originals.items():
            path.write_bytes(original)
            if path.read_bytes() != original:
                raise RuntimeError("Wiederherstellung fehlgeschlagen")
        for neu, alt in moved:
            if not alt.exists() or neu.exists():
                raise RuntimeError("Wiederherstellung fehlgeschlagen (Datei)")


def main():
    selected = set(sys.argv[1:])
    known = {c[0] for c in CASES}
    if selected - known:
        raise RuntimeError(f"unbekannte Labels: {selected - known}")
    count, bad = 0, []
    for case in CASES:
        if not selected or case[0] in selected:
            try:
                run(case)
                count += 1
            except RuntimeError as e:
                if "Wiederherstellung fehlgeschlagen" in str(e):
                    raise
                bad.append(str(e).splitlines()[0])
                print("FEHLER: " + bad[-1], flush=True)
    print(f"{count} Mutanten abgelehnt, {len(bad)} ueberlebt oder fehlgeschlagen; Quell-Bytes wiederhergestellt. Kompilierung ist kein nativer Beleg.", flush=True)
    if bad:
        sys.exit(1)


if __name__ == "__main__":
    main()
