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
CASES = [
    ("Vertrag", H, "a.contract = ServerContract", "a.contract = 2", "TestVertragJeGeraeteart"),
    ("Downgrade", "engine.go", "m.Contract != e.API.Contract() || (m.Contract == ServerContract) != (e.Container != nil)", "false", "TestVertrag6AmHTTPAdapterUndBeideStartwege"),
    ("Nullwert", "../../server_linux.go", 'if string(value) == "null"', 'if string(value) == "unbekannt"', "TestSandboxGrenzen"),
    ("Grenzen", "../../server_linux.go", "!c.Valid()", "false", "TestSandboxGrenzen"),
    ("Heartbeat", H, "runtime, err = a.runtimeProbe(ctx)", "runtime = a.containerRuntime", "TestSandboxHeartbeat"),
    ("Rootless", S, 'runtime.mode != "rootless"', 'runtime.mode == ""', "rootful"),
    ("Profil", D, 'hello.Profile != "jnpt"', "false", "profil"),
    ("Seccomp", D, "hello.Seccomp != 2", "false", "seccomp"),
    ("Gruppe", D, '"--user", "65532:65532"', '"--user", "65532"', "TestSandboxArgumenteLaufzeit"),
    ("Netz", D, '"--network", "none"', '"--network", "host"', "name"),
    ("Argumente", D, '"run", "-i"', '"run", "-i", "--privileged"', "pfad"),
    ("Digest", D, "!repoDigestMatches(", "false && !repoDigestMatches(", "digest"),
    ("Tag", S, "sandboxDigest.MatchString(p.Sandbox.Image)", "true", "TestSandboxGolden"),
    ("Wheels", S, 'pm.Requirements != ""', "false", "wheel"),
    ("Dateizahl", S, "len(files) > 1000", "false", "anzahl"),
    ("Paketgröße", S, "total > 4<<20", "total > 5<<20", "paket"),
    ("Tokenfrist", S, "context.WithDeadline(ctx, expiry)", "context.WithDeadline(ctx, expiry.AddDate(100,0,0))", "frist"),
    ("Lokale Ausgabe", D, "OutputBytes: l.Output", "OutputBytes: 500", "lokal"),
    ("Paketkopf", S, "files, err := PackageFiles(raw, p)",
     'var h packageHead; json.Unmarshal(raw[4:4+int(raw[3])], &h); p.Commit = h.Commit; files, err := PackageFiles(raw, p)', "hash"),
    ("Baum", S, "job, timeout, err := sandboxJob(raw, p, input)",
     'job, timeout, err := sandboxJob(raw, p, input); if err != nil { err=nil; timeout=10 }', "baum"),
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
