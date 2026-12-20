"""Linux, Go-Overlay. Auch die Laufkern-Quellen bleiben bytegleich."""
import json
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
CLIENT = ROOT / "internal/client"
S = "sandbox.go"
D = "sandbox_docker.go"
H = "http.go"
K = "../../../laufkern/"
C = "wheel_cache_linux.go"
W = "wheels_linux.go"
WHEELS = [
    ("Hardlink", C, " || info.Sys().(*syscall.Stat_t).Nlink != 1", "", "TestWheelsCache"),
    ("Host-Mount", S, "if !d.libsMountOK()", "if false", "TestWheelsHostMount"),
    ("Host-nosuid", W, "unix.ST_NOSUID | unix.ST_NODEV", "unix.ST_NODEV", "TestWheelsHostMount"),
    ("Host-nodev", W, "unix.ST_NOSUID | unix.ST_NODEV", "unix.ST_NOSUID", "TestWheelsHostMount"),
    ("Host-statfs", W, "return err == nil && flags&required", "_ = err; return flags&required", "TestWheelsHostMount"),
    ("Hashform", C, "if !lockName.MatchString(hash) {\n\t\treturn nil,", "if false {\n\t\treturn nil,", "TestWheelsHashVorPlattenzugriff"),
    ("Wheel-Auswahl", C, 'hash, c.binding)', 'hash, "")', "TestWheelsCache"),
    ("Elternpfad", C, "info.Mode().Perm()&0022 != 0", "false", "TestWheelsCachePfad"),
    ("Fremdes Libs-Feld", K+"frame/decode.go", "if err != nil || !ok || allowed[name] == nil {",
     'if name=="libs" { var ignored any; d.Decode(&ignored); continue }; if err != nil || !ok || allowed[name] == nil {', "libs"),
    ("Widerruf", "engine.go", "err = errors.Join(err, cache.PruneLibs())", "_ = cache", "TestWheelsWiderruf"),
    ("Lock im Rahmen", S, 'path == "requirements.lock"', 'path == "lock"', "TestWheelsGolden"),
    ("Wheel im Rahmen", S, 'strings.HasPrefix(path, "wheels/")', 'strings.HasPrefix(path, "whl/")', "TestWheelsGolden"),
    ("Hash aus Eingabe", S, "job.Libs = mount.hash", 'job.Libs = strings.Repeat("f",64)', "TestWheelsGolden"),
    ("Mount aus Eingabe", D, '"/libs/"+mount.hash', '"/libs/" + strings.Repeat("f",64)', "TestWheelsGolden"),
    ("Podman V3", D, ":ro,nosuid,nodev", ":ro", "TestWheelsGolden/Podman"),
    ("Docker V3", D, '",readonly"', '",rw"', "TestWheelsGolden/Docker"),
    ("Mountprüfung", D, 'mountCheck, dst', '"pass", dst', "TestWheelsGolden"),
    ("Fehlende Flags", D, 'exit.ExitCode() == 78', 'false', "TestWheelsMountFehler"),
    ("Wheel-Hash", W, "!slices.Contains(w.Entry.Hashes, digest)", "false", "TestWheelsCacheTreffer"),
    ("pip", W, 'w.Entry.Name == "pip"', 'false', "TestWheelsAblehnung"),
    ("Plattform", K+"libs/wheel.go", "if !anyTagAllowed(", "if false && !anyTagAllowed(", "TestWheelsAblehnung"),
    ("sdist", K+"libs/wheel.go", 'invalid("Datei ist kein Wheel")', 'nil', "TestWheelsAblehnung"),
    ("Zuordnung", K+"libs/plan.go", "case !ok:", "case false && !ok:", "TestWheelsAblehnung"),
    ("Doppel", K+"libs/plan.go", "case used[w.Name]:", "case false:", "TestWheelsAblehnung"),
    ("Baumhash", C, "bytes.Equal(got, want)", "bytes.Equal(got, got) || want == nil", "TestWheelsCache"),
    ("Prune", C, "unix.Flock(int(f.Fd())", "false && unix.Flock(int(f.Fd())", "TestWheelsGolden"),
    ("Ordner", C, "os.Chmod(path, 0755)", "os.Chmod(path, 0777)", "TestWheelsCache"),
    ("Datei", C, "os.Chmod(path, 0644)", "os.Chmod(path, 0666)", "TestWheelsCache"),
    ("Modusprüfung", C, "info.Mode() == mode", "info.Mode().Type() == mode.Type()", "TestWheelsCache"),
    ("Symlink", C, "real != c.dir", "false && real != c.dir", "TestWheelsCachePfad"),
    ("Cachewurzel", C, "!ownedMode(info, os.ModeDir|0700)", "!info.IsDir()", "TestWheelsCachePfad"),
    ("Unfertiger Baum", C, "tree, err := unpackWheels", "_ = os.Mkdir(filepath.Join(c.dir,hash),0755); tree, err := unpackWheels", "TestWheelsAbbruch"),
    ("Zustandsgrenze", "../../server_linux.go", "pathsOverlap(parent, c.LibsDir)", "false", "TestWheelsKonfiguration"),
    ("Geheimnisgrenze", "../../server_linux.go", "pathsOverlap(c.SecretsDir, c.LibsDir)", "false", "TestWheelsKonfiguration"),
    ("Pfadsyntax", "../../server_linux.go", "!client.ValidLibsDir(c.LibsDir)", "false", "TestWheelsKonfiguration"),
]
STROM = [
    ("M1 X2", H, "a.Contract() != ServerContract || !errors.As(err, &he)", "!errors.As(err, &he)", "TestStromRueckfallNurVonSieben"),
    ("M1 X1", "engine.go", "e.isReady(), e.Version, seq}, false)", "e.isReady(), e.Version, seq}, true)", "TestStromHeartbeatOhneNeuverhandlung"),
    ("M1 X5", "engine.go", "b.Config.Contract == e.API.Contract() && ", "", "TestStromBereitNurBeiGleichemVertrag"),
    ("Deklaration", D, "!slices.Contains(tools.declared, laufkern.ETLScope)", "false", "TestStromAdapter/stromOhne"),
    ("Paket allein", "environment.go", "!slices.Equal(a, btools)", "false", "TestStromAdapter/stromPaket"),
    ("MCP-Strom", S, "name == laufkern.ETLScope", "false", "TestSandboxZweitePruefung"),
    ("Vertrag 6", S, "e.API.Contract() == ServerContract &&", "true &&", "TestStromAdapter/strom6"),
    ("Bericht", H, "if r.Stream != nil &&", "if false &&", "TestStromBerichtNurSandboxV7"),
    ("Status", D, "tools.report = session.Report", "_ = session.Report", "TestStromAdapter/stromWiderruf"),
    ("Fehlerstatus", H, "he.Status != http.StatusBadRequest ||", "", "TestStromKeinRueckfallBeiAnderemFehler"),
    ("Fehlerklasse", H, 'he.Class != "contract"', 'false', "TestStromKeinRueckfallBeiAnderemFehler"),
    ("Ziel", H, "addr != target", "addr != target && false", "TestStromKeinFremddial"),
    ("Proxy", H, "Proxy: nil", "Proxy: http.ProxyFromEnvironment", "TestStromKeinFremddial"),
    ("Umleitung", H, "CheckRedirect: func(*http.Request, []*http.Request) error { return ErrProtocol }", "CheckRedirect: nil", "TestStromAdapter/stromUmlenkung"),
    ("Laufkopf doppelt", H, 'req.Header.Set("X-Jnpt-Run-Token", o.token)', 'req.Header.Add("X-Jnpt-Run-Token", o.token);req.Header.Add("X-Jnpt-Run-Token", o.token)', "TestStromAdapter/strom"),
    ("Credential", H, 'req.Header.Set("Accept", "application/x-ndjson")', 'req.Header.Del("Authorization")', "TestStromAdapter/strom"),
    ("Token im Job", S, "tools.token = start.RunToken", "tools.token=start.RunToken;job.Entry=tools.token", "TestStromAdapter/strom"),
    ("Credential im Job", S, "tools.token = start.RunToken", "tools.token=start.RunToken;job.Entry=e.API.token", "TestStromAdapter/strom"),
    ("Log", S, "r.Log = res.Log", "r.Log = tools.token", "TestStromAdapter/strom401"),
    ("stderr", D, "if cmd.Start() != nil", "cmd.Stderr=cmd.Stdout; if cmd.Start() != nil", "TestStromAdapter/strom403"),
    ("Anfrage", H, "Header: h, Body: resp.Body", "Request:resp.Request,Header:h,Body:resp.Body", "TestStromOpener"),
    ("Fremde Header", H, "Header: h, Body: resp.Body", "Header: resp.Header, Body: resp.Body", "TestStromOpener"),
    ("Fehlertext", H, "return nil, ErrProtocol\n\t}\n\t// Response.Request", "return nil,err\n\t}\n\t// Response.Request", "TestStromOpener/transport"),
    ("Widerruf", H, "a.revoked.Load() || a.token", "false || a.token", "TestStromOpener/widerruf"),
    ("Kein Token", H, '|| o.token == ""', '', "TestStromOpener/leer"),
    ("Kein Gerät", H, '|| a.token == "" || o.token', '|| o.token', "TestStromOpener/geraet"),
    ("Opener-Fassung", H, "a.Contract() != ServerContract || a.revoked", "a.revoked", "TestStromOpener/alt"),
    ("Stromfrist", H, 'ctx, http.MethodPost, a.base+"etl/stream"', 'context.WithoutCancel(ctx), http.MethodPost, a.base+"etl/stream"', "TestStromAdapter/stromWall"),
]

CASES = WHEELS + STROM + [
    ("Vertrag", H, "a.contract = ServerContract", "a.contract = 2", "TestVertragJeGeraeteart"),
    ("Downgrade", "engine.go", "m.Contract != e.API.Contract() || serverContract(m.Contract) != (e.Container != nil)", "false", "TestVertrag6AmHTTPAdapterUndBeideStartwege"),
    ("Nullwert", "../../server_linux.go", 'if string(value) == "null"', 'if string(value) == "unbekannt"', "TestSandboxGrenzen"),
    ("Grenzen", "../../server_linux.go", "!c.Valid()", "false", "TestSandboxGrenzen"),
    ("Heartbeat", H, "runtime, err = a.runtimeProbe(ctx)", "runtime = a.containerRuntime", "TestSandboxHeartbeat"),
    ("Rootless", S, 'runtime.mode != "rootless"', 'runtime.mode == ""', "rootful"),
    ("Profil", D, 'hello.Profile != "jnpt"', "false", "profil"),
    ("Seccomp", D, "hello.Seccomp != 2", "false", "seccomp"),
    ("Gruppe", D, '"--user", "65532:65532"', '"--user", "65532"', "TestSandboxArgumenteLaufzeit"),
    ("Netz", D, '"--network", "none"', '"--network", "host"', "name"),
    ("Argumente", D, '"run", "-i"', '"run", "-i", "--privileged"', "pfad"),
    ("Digest", "bereitstellung.go", "!repoDigestMatches(", "false && !repoDigestMatches(", "digest"),
    ("Tag", S, "sandboxDigest.MatchString(p.Sandbox.Image)", "true", "TestSandboxGolden"),
    ("Wheels", S, 'pm.Requirements != ""', "false", "wheel"),
    ("Dateizahl", S, "len(files) > 1000", "false", "anzahl"),
    ("Paketgröße", S, "total > 4<<20", "total > 5<<20", "paket"),
    ("Tokenfrist", S, "context.WithDeadline(ctx, expiry)", "context.WithDeadline(ctx, expiry.AddDate(100,0,0))", "frist"),
    ("Lokale Ausgabe", D, "OutputBytes: l.Output", "OutputBytes: 500", "lokal"),
    ("Paketkopf", S, "files, err := PackageFiles(raw, p)",
     'var h packageHead; json.Unmarshal(raw[4:4+int(raw[3])], &h); p.Commit = h.Commit; files, err := PackageFiles(raw, p)', "hash"),
    ("Baum", S, "pkg, timeout, err := sandboxJob(raw, p, input)",
     'pkg, timeout, err := sandboxJob(raw, p, input); if err != nil { err=nil; timeout=10 }', "baum"),
    ("Token", S, "tools.token = start.RunToken", "tools.token = start.RunToken; job.Entry=tools.token", "ok"),
    ("Proxy", H, "Proxy: nil", "Proxy: http.ProxyFromEnvironment", "ok"),
    ("Redirect", H, "CheckRedirect: func(*http.Request, []*http.Request) error { return ErrProtocol }",
     "CheckRedirect: nil", "redirect"),
    ("Fremde Bindung", K+"frame/decode.go", "if err != nil || !ok || allowed[name] == nil {",
     'if name=="token" || name=="job_id" { var ignored any; d.Decode(&ignored); continue }; if err != nil || !ok || allowed[name] == nil {', "job_id|token"),
    ("Rahmen", K+"kanal/stdio.go", "frame.MaxFromSandbox", "frame.MaxJobFrame", "gross"),
    ("Werkzeuge", S, "!slices.Contains(w.declared, name)", "false", "TestSandboxZweitePruefung"),
    ("Namen", S, "!laufkern.ValidToolName(name)", "false", "TestSandboxZweitePruefung"),
    ("Tokenpflicht", S, 'w.token == ""', "false", "TestSandboxZweitePruefung"),
    ("Pfad", S, 'obj == nil {', 'obj == nil || string(obj["x"]) == `"../"` {', "pfad"),
    ("Option", S, 'obj == nil {', 'obj == nil || string(obj["x"]) == `"--privileged"` {', "flag"),
    ("Aufrufe", S, "min(calls, 10000)", "10000", "calls"),
    ("Ausgabe", D, "OutputBytes: l.Output", "OutputBytes: l.Output+1", "output"),
    ("Log", K+"runlog/buffer.go", "MaxBytes = 64 << 10", "MaxBytes = 65 << 10", "ok"),
    ("Bericht", S, "for len(encode(r)) > 80<<10", "for false", "escape"),
    ("Auto-RM", D, '"run", "-i"', '"run", "--rm", "-i"', "oom"),
    ("Kein rm", D, 'if d.removeContainer(cleanup, name, "-f")', 'if false && d.removeContainer(cleanup, name, "-f")', "inspectfehler"),
    ("OOM", D, 'out.Detail = "memory"', 'out.Detail = "sandbox_lost"', "oom"),
    ("Verlust", D, 'fields[0] == "true"', 'fields[1] == "137"', "eof"),
    ("Signal", K+"run.go", "m.Signal == 9", "m.Signal == 8", "kind"),
    ("Platte", K+"run.go", "m.Signal == 9", "m.Signal == 9 || m.Code == 1", "platte"),
    ("Frist", S, "min(l.Wall, wall)", "l.Wall", "wall"),
    ("Besen", "container.go", "label=ai.januaport.run", "label=anderes", "TestSandboxNeustart"),
    ("Plan", "engine.go", "return slices.Equal(encode(p), encode(q))", "return true", "TestSandboxZeitplan/tausch"),
    ("Eingabe", "engine.go", "return slices.Equal(encode(signed), encode(s))", "return true", "TestSandboxZeitplan/eingabe"),
]


def check(case, tmp):
    label, file, old, new, test = case
    source = (CLIENT / file).resolve()
    body = source.read_text()
    if body.count(old) != 1:
        raise ValueError(f"{label} Fundstellen {body.count(old)}")
    mutant = tmp / "mutant.go"
    mutant.write_text(body.replace(old, new))
    overlay = tmp / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(source): str(mutant)}}))
    if not test.startswith("Test"):
        test = "TestSandboxAdapter/" + test
    target = "." if source.parent == ROOT else "./internal/client"
    cmd = ["go", "test", "-vet=off", "-count=1", "-overlay", str(overlay),
           "-run", "/".join("^("+part+")$" for part in test.split("/")), target]
    run = subprocess.run(cmd, cwd=ROOT, capture_output=True, text=True, timeout=100)
    output = run.stdout + run.stderr
    if run.returncode != 1 or "--- FAIL: "+test.split("/")[0] not in output or "build failed" in output:
        raise RuntimeError(label+"\n"+output)
    print("rot", label, flush=True)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as directory:
        for item in CASES:
            check(item, Path(directory))
