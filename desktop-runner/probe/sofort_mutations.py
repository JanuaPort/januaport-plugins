"""Mutationen für den Sofortstart (JanuaPort/januaport#1726, Läuferteil, Invariante 32).

Jeder Mutant muss kompilieren und dann an seinem benannten Test scheitern (rot). Läuft lokal mit Go, ohne Docker und
ohne native Ausführung; Mutanten an cmd/bedienfeld werden zusätzlich für Windows kompiliert (Kompilierung ist kein
nativer Beleg). Alle geänderten Bytes werden in finally exakt wiederhergestellt. Es werden keine Berichtsdateien
geschrieben.

  python3 probe/sofort_mutations.py [label ...]
"""
from pathlib import Path
import os
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
SOFORT = "internal/client/sofortstart.go"
ENGINE = "internal/client/engine.go"
HALT = "internal/client/halt.go"
HTTP = "internal/client/http.go"
FOLGE = "internal/client/folgelauf.go"
MODEL = "internal/panel/model.go"
SCHEMA = "internal/pipe/schema.go"
UI = "cmd/bedienfeld/main_windows.go"
BILD = "internal/client/appbilder.go"
COPY = "internal/client/copied_apphost.go"


def edit(file, old, new, count=1):
    return file, old, new, count


# (label, Paket, Testnamen (Alternative mit |), Änderungen)
CASES = [
    # Modus im Body fest „fern“ (S1): Der Läufer nennt nicht den Modus aus der Config.
    ("modus-im-body-fest-fern", "internal/client", "TestClaimSofortBodyJeZustand",
     [edit(SOFORT, "e.claimWith(ctx, nil, modus)", "e.claimWith(ctx, nil, sofortFern)")]),
    ("api-body-ohne-modusvergleich", "internal/client", "TestClaimSofortBodyIstGenauDerModus",
     [edit(HTTP, "if modus != sofortFern && modus != sofortBestaetigen {", "if false {")]),
    # Rückfrage übersprungen: bestaetigen startet ohne zu fragen.
    ("rueckfrage-uebersprungen", "internal/client", "TestBestaetigenKeinStartOhneBestaetigung|TestBestaetigenStartenStartetMitFesterRueckfrage",
     [edit(SOFORT, "return e.sofortBestaetigen(ctx, j, pin)", "return nil")]),
    ("nur-wahl-null-startet-nicht", "internal/client", "TestBestaetigenKeinStartOhneBestaetigung",
     [edit(SOFORT, "*wahl != 0", "false")]),
    ("fern-fragt-doch", "internal/client", "TestFernStartetOhneFrageMitGenauEinemHinweis",
     [edit(SOFORT, "if p.modus == sofortFern {", "if p.modus == sofortAus {")]),
    # Halt-Prüfung direkt vor dem Spawn entfernt (wie beim Folgelauf).
    ("halt-pruefung-vor-spawn-entfernt", "internal/client", "TestSofortHaltWaehrendDerStartAnfrageVerhindertDenSpawn",
     [edit(ENGINE, " || !e.sofortPermitValidLocked(ctx) {", " {")]),
    ("halt-version-nach-dem-claim", "internal/client", "TestSofortHaltZwischenAntwortUndSpawnGilt",
     [edit(ENGINE, "sofortPermit{modus: s.Modus, haltVersion: s.haltAt}", "sofortPermit{modus: s.Modus, haltVersion: e.haltVersion}")]),
    ("halt-schliesst-frage-nicht", "internal/client", "TestBestaetigenKeinStartOhneBestaetigung",
     [edit(HALT, "e.sofortCancel() // Halt", "_ = e.sofortCancel // Halt")]),
    # Kein Mutant für die Prüfung nach der Antwort (weiter/askCtx.Err in sofortBestaetigen): Sie ist doppelt gesichert
    # (Halt schließt die Rückfrage, der Spawn prüft Halt und Halt-Version erneut) und daher nicht einzeln zu töten.
    # Body ohne Leerlauf-Bedingung: auch bei bereitem Gerät oder anderen Gründen.
    ("body-ohne-leerlauf-bedingung", "internal/client", "TestSofortModusNurWennAlleinDerLeerlaufFehlt",
     [edit(SOFORT, " || !e.readyWith(b, s, true) || e.readyWith(b, s, false) {", " {")]),
    ("body-bei-bereitem-geraet", "internal/client", "TestSofortModusNurWennAlleinDerLeerlaufFehlt",
     [edit(SOFORT, " || e.readyWith(b, s, false) {", " {")]),
    ("body-trotz-anderer-gruende", "internal/client", "TestClaimSofortBodyJeZustand",
     [edit(SOFORT, "|| !e.readyWith(b, s, true) ||", "||")]),
    ("claim-bei-gesperrter-sitzung", "internal/client", "TestClaimSofortBodyJeZustand",
     [edit(SOFORT, "!folgelaufSitzungOK(s, b.Config) ||", "localStartRefusal(s, b.Config) != nil ||")]),
    ("sofort-trotz-folgelauf", "internal/client", "TestClaimFolgelaufHatVorrangVorSofort",
     [edit(FOLGE, "return e.claimSofortRound(ctx)", "return e.claimSofortRound(ctx)\n\t}\n\tif true {\n\t\te.claimSofortRound(ctx)"),
      edit(SOFORT, "if f, _, _ := e.folgelaufGueltig(); f != nil {\n\t\treturn \"\", 0\n\t}", "")]),
    ("schalter-aus-holt-ab", "internal/client", "TestClaimSofortBodyJeZustand",
     [edit(SOFORT, "(modus != sofortBestaetigen && modus != sofortFern)", "false"),
      # Zwei Schichten: Auch die Prüfung in API.ClaimSofort muss weg, sonst fängt sie den Fehler ab.
      edit(HTTP, "if modus != sofortFern && modus != sofortBestaetigen {", "if false {")]),
    ("bestaetigen-ohne-bedienfeld", "internal/client", "TestClaimSofortBodyJeZustand",
     [edit(SOFORT, "if !e.Questions.Attached() {", "if false {")]),
    # SEC R4 B1 (S3): fern ohne Bedienfeld (alter Stand: Prüfung nur für bestaetigen).
    ("fern-ohne-bedienfeld-abgeholt", "internal/client", "TestClaimSofortBodyJeZustand|TestFernOhneBedienfeldStartetNicht",
     [edit(SOFORT, "if !e.Questions.Attached() {", "if modus == sofortBestaetigen && !e.Questions.Attached() {")]),
    ("fern-startet-ohne-zugestellten-hinweis", "internal/client", "TestFernOhneBedienfeldStartetNicht",
     [edit(SOFORT, "if !e.sofortFernHinweis() {", "if e.sofortFernHinweis(); false {")]),
    # Sitzung beim Start: gesperrt oder anderes Konto darf nicht starten.
    ("spawn-ohne-sperrpruefung", "internal/client", "TestBestaetigenSitzungWechseltWaehrendDerFrage",
     [edit(ENGINE, "s.Locked && (isFolgelaufRun(ctx) || isSofortRun(ctx))", "s.Locked && isFolgelaufRun(ctx)")]),
    ("sofort-ohne-startregel", "internal/client", "TestSofortSitzungNachAbholungIstAccount",
     [edit(SOFORT, "if err != nil || !folgelaufSitzungOK(s, config) {", "if _ = err; false && !folgelaufSitzungOK(s, config) {")]),
    ("sofort-merkmal-ohne-localrefusal", "internal/client", "TestSofortMerkmalNurFuerDenGeholtenAuftrag|TestFernStartetOhneFrageMitGenauEinemHinweis",
     [edit(ENGINE, "isPanelRun(ctx) || isFolgelaufRun(ctx) || isSofortRun(ctx)", "isPanelRun(ctx) || isFolgelaufRun(ctx)")]),
    # 400 sofort_ungueltig.
    ("sofort-400-ohne-sperre", "internal/client", "TestClaim400SofortUngueltigKeinNeuversuch",
     [edit(SOFORT, "e.sofortBis = e.now().Add(sofortSperre)", "_ = sofortSperre")]),
    ("sofort-400-ohne-logcode", "internal/client", "TestClaim400SofortUngueltigKeinNeuversuch",
     [edit(SOFORT, "e.logCode(LogSofortstart, 1)", "_ = LogSofortstart")]),
    ("sofort-400-ohne-config-neu", "internal/client", "TestRunSofortHoltMitModusUndLaedtNachDem400DieConfigNeu",
     [edit(ENGINE, "if out.SofortUngueltig {", "if false {")]),
    # Frist und Ergebnis.
    ("frist-ohne-deckel", "internal/client", "TestSofortFristTabelle",
     [edit(SOFORT, "min(rest, sofortFristMax*time.Second)", "rest")]),
    ("frist-ohne-minimum", "internal/client", "TestSofortFristTabelle",
     [edit(SOFORT, "if s < sofortFristMin {", "if s < 1 {")]),
    ("detail-nicht-bestaetigt-als-idle", "internal/client", "TestRefusedNichtBestaetigtImVokabular|TestBestaetigenKeinStartOhneBestaetigung",
     [edit(ENGINE, 'detail = "nicht_bestaetigt"', 'detail = "idle"')]),
    # fern: Hinweis je Start.
    ("fern-ohne-hinweis", "internal/client", "TestFernStartetOhneFrageMitGenauEinemHinweis",
     [edit(SOFORT, "if !e.sofortFernHinweis() {", "if false {")]),
    ("fern-hinweis-mit-pin", "internal/client", "TestFernStartetOhneFrageMitGenauEinemHinweis",
     [edit(SOFORT, 'pipe.Message{Type: "hinweis", Code: "fernstart"}', 'pipe.Message{Type: "hinweis", Code: "fernstart", Pin: "demo"}')]),
    ("zustand-ohne-fernstart", "internal/client", "TestZustandTraegtFernstartNurBeiFern",
     [edit("internal/client/pipe.go", "m.Fernstart = b.Config.Sofortstart == sofortFern", "m.Fernstart = false")]),
    # Draht: Header und Config.
    ("header-fehlt", "internal/client", "TestSofortstartHeaderAufJedemGeraeteRequest",
     [edit(HTTP, "\t\treq.Header.Set(SofortstartHeader, \"1\")\n", "")]),
    ("config-feld-ungeprueft", "internal/client", "TestConfigSofortstartOptionalUndStreng",
     [edit("internal/client/sofortstart.go", "return s == sofortAus || s == sofortBestaetigen || s == sofortFern", "return true")]),
    ("server-config-mit-feld", "internal/client", "TestConfigSofortstartNieAmServerLaeufer",
     [edit(HTTP, " && !c.Folgelauf && c.Sofortstart == \"\"", " && !c.Folgelauf")]),
    # Pipe, Modell, Bedienfeld.
    ("pipe-fernstart-false-gueltig", "internal/pipe", "TestPipeFernstartStreng",
     [edit(SCHEMA, 'string(bytes.TrimSpace(v)) == "true"', 'len(bytes.TrimSpace(v)) > 0')]),
    ("pipe-hinweis-beliebiger-code", "internal/pipe", "TestPipeHinweisStreng",
     [edit(SCHEMA, "valid = m.Code == hinweisFernstart", "valid = true")]),
    ("menuezeile-ohne-zustand", "internal/panel", "TestFernstartZeileNurSolangeDerZustandEsMeldet",
     [edit(MODEL, "if m.status.Fernstart && !m.fault {", "if !m.fault {")]),
    ("menuezeile-aktiv", "internal/panel", "TestFernstartMenuezeile",
     [edit(MODEL, '"Fernstart an", false}', '"Fernstart an", true}')]),
    ("fern-hinweis-nicht-verbraucht", "internal/panel", "TestFernstartHinweisEinmalJeStart",
     [edit(MODEL, "due := m.fernNotice\n\tm.fernNotice = false", "due := m.fernNotice")]),
    ("fern-hinweis-text", "internal/panel", "TestFernstartFesterText",
     [edit(MODEL, 'FernstartNoticeText = "JanuaPort startet einen Fernlauf"', 'FernstartNoticeText = "Fernlauf"')]),
    ("fern-blase-mit-pin", "internal/panel", "TestHinweisNurAnEinerStelle",
     [edit(UI, "syscall.StringToUTF16(text))", "syscall.StringToUTF16(text+a.dialogID))")]),
    ("fern-blase-jeden-render", "internal/panel", "TestHinweisNurAnEinerStelle",
     [edit(UI, "if a.tray && a.model.TakeFernNotice() {", "if a.tray {")]),
    ("fern-blase-oeffnet-dialog", "internal/panel", "TestHinweisNurAnEinerStelle",
     [edit(UI, "a.notify(panel.FernstartNoticeText)\n", "a.notify(panel.FernstartNoticeText)\n\t\ta.apply(a.model.Choose(\"frage\", time.Now()))\n")]),
    ("fern-blase-dritter-text", "internal/panel", "TestHinweisNurAnEinerStelle",
     [edit(UI, "a.notify(panel.FernstartNoticeText)", "a.notify(panel.NoticeTitle)")]),
    # Bilder im PC-App-Paket (#1723/#1726): Inhalt, Größe, Header, MIME-Liste der Kopie.
    ("bild-ohne-inhaltspruefung", "internal/client", "TestAppBilderAbgewiesen",
     [edit(BILD, "if !bytes.HasPrefix(content, sig) {", "if !bytes.HasPrefix(content, sig[:0]) {")]),
    ("bild-ohne-groessengrenze", "internal/client", "TestAppBilderAbgewiesen",
     [edit(BILD, "if len(content) > maxAppBildBytes {", "if false {")]),
    ("bild-fehler-verschluckt", "internal/client", "TestAppBilderAbgewiesen",
     [edit(COPY, "if bild, err := appBild(file, content); err != nil {\n\t\t\t\treturn err", "if bild, err := appBild(file, content); err != nil {\n\t\t\t\t_ = err")]),
    ("bild-endung-ohne-bild-durchgelassen", "internal/client", "TestAppPaketAblehnungenLegenNichtsAb",
     [edit(COPY, "!ok && !bild {", "!ok && false && !bild {")]),
    ("bild-header-fehlt", "internal/client", "TestAppBilderHeaderAufJedemGeraeteRequest",
     [edit(HTTP, '\t\treq.Header.Set(AppBilderHeader, "1")\n', "")]),
    ("bild-header-auch-am-server", "internal/client", "TestAppBilderHeaderAufJedemGeraeteRequest",
     [edit(HTTP, '\t\treq.Header.Set(AppBilderHeader, "1")\n\t}\n', '\t}\n\treq.Header.Set(AppBilderHeader, "1")\n')]),
    ("bild-in-mime-liste", "internal/client", "TestCopiedApphostFunctions|TestAppBilderNichtInDerKopiertenMIMEListe",
     [edit(COPY, '".txt": "text/plain; charset=utf-8",', '".txt": "text/plain; charset=utf-8", ".png": "image/png",')]),
]


def command(args, timeout=400, env=None):
    r = subprocess.run(args, cwd=ROOT, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=timeout, env=env)
    return r.returncode, r.stdout.decode(errors="replace")


def run(case):
    label, package, tests, edits = case
    originals = {}
    try:
        for name, old, new, expected in edits:
            path = ROOT / name
            originals.setdefault(path, path.read_bytes())
            source = path.read_text(encoding="utf-8")
            if source.count(old) != expected:
                raise RuntimeError(f"{label}: anchor count {source.count(old)} != {expected}: {old}")
            path.write_bytes(source.replace(old, new).encode("utf-8"))
        if any(name == UI for name, *_ in edits):
            env = dict(os.environ, CGO_ENABLED="0", GOOS="windows", GOARCH="amd64")
            code, out = command(["go", "build", "-o", os.devnull, "./cmd/bedienfeld"], env=env)
            if code:
                raise RuntimeError(f"{label}: Windows compile failure is NOT rejection\n{out}")
        code, out = command(["go", "vet", "./" + package])
        if code:
            raise RuntimeError(f"{label}: compile failure is NOT rejection\n{out}")
        code, out = command(["go", "test", "-count=1", "-timeout=120s", "-run=^(" + tests + ")$", "./" + package])
        failed = [t for t in tests.split("|") if "--- FAIL: " + t in out]
        if code == 0 or not failed:
            raise RuntimeError(f"{label}: survived or infrastructure failed\n{out}")
        print(f"{label}: RED ({', '.join(failed)})", flush=True)
    finally:
        for path, original in originals.items():
            path.write_bytes(original)
            if path.read_bytes() != original:
                raise RuntimeError("restoration failed")


def main():
    selected = set(sys.argv[1:])
    known = {c[0] for c in CASES}
    if selected - known:
        raise RuntimeError(f"unknown cases: {selected - known}")
    count, bad = 0, []
    for case in CASES:
        if not selected or case[0] in selected:
            try:
                run(case)
                count += 1
            except RuntimeError as e:
                if "restoration failed" in str(e):
                    raise
                bad.append(str(e).splitlines()[0])
                print("FAILED: " + bad[-1], flush=True)
    print(f"{count} mutants rejected, {len(bad)} survived or failed; source bytes restored. Compilation is not native proof.", flush=True)
    if bad:
        sys.exit(1)


if __name__ == "__main__":
    main()
