"""#1650 mutation evidence; exclusive worktree access required.

python agent-runner/probe/anbieterfehler_mutations.py [running-go-container]
Without a container argument, use local Go. Each mutation compiles; only a red
target test counts. Every file is restored byte-for-byte in finally, and the
unmutated baseline must be green first. Reports go to the system temp directory.
"""
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
L = "internal/runner/loop.go"
G = "internal/runner/gateway.go"
H = "internal/runner/conversation.go"

EMPTY = "TestEmptyInputNeverReachesProvider"
STATUS = "TestProviderStatusInLogLineOnly"
GUARD = 'strings.TrimSpace(a.Input) == ""'

# label, Go test regex, file, original, replacement
CASES = [
    ("#1650 Sperre fuer leere Eingabe entfernt", EMPTY, L, GUARD, GUARD + " && false"),
    ("#1650 Nur exakt leer, Leerraum durchgelassen", EMPTY, L, GUARD, 'strings.TrimPrefix(a.Input, "") == ""'),
    ("#1650 Sperre nur fuer Anthropic", EMPTY, L, GUARD, 'a.Model.Protocol != "openai" && ' + GUARD),
    ("#1650 Sperre nur fuer OpenAI", EMPTY, L, GUARD, 'a.Model.Protocol == "openai" && ' + GUARD),
    ("#1650 Falsches Detail", EMPTY, L, 'endDetailEmptyInput = "eingabe_leer"', 'endDetailEmptyInput = "rejected"'),
    ("#1650 Grund fehlt im Protokoll", EMPTY, L, 'record.Reason = reasonEmptyInput', '_ = reasonEmptyInput'),
    ("#1650 Leerer Lauf zaehlt einen Schritt", EMPTY, L, 'record.Reason = reasonEmptyInput', 'record.Reason = reasonEmptyInput\n\t\trecord.Steps++'),
    ("#1650 Status nicht ins Protokoll", STATUS, L, 'record.ProviderStatus = response.ProviderStatus', '_ = response.ProviderStatus'),
    ("#1650 Status ohne Bereichspruefung", STATUS, G, 's >= 100 && s <= 599', 's != 0'),
    ("#1650 Status auch bei anderer Klasse", STATUS, G,
     'case "rejected":\n\t\t\treturn response, "error", "rejected"',
     'case "rejected":\n\t\t\tresponse.ProviderStatus = envelope.Error.ProviderStatus\n\t\t\treturn response, "error", "rejected"'),
    ("#1650 Anthropic-Status geht verloren", STATUS, G,
     'response.ProviderStatus = raw.ProviderStatus\n\t\treturn response, end, detail\n\t}\n\tif json.Unmarshal(raw.Response',
     'return response, end, detail\n\t}\n\tif json.Unmarshal(raw.Response'),
    ("#1650 OpenAI-Status geht verloren", STATUS, G,
     'response.ProviderStatus = raw.ProviderStatus\n\t\treturn response, end, detail\n\t}\n\tresponse.Response, e',
     'return response, end, detail\n\t}\n\tresponse.Response, e'),
    ("#1650 Anthropic-Konversation verliert Status", STATUS, H,
     'r.model(ctx, client, c.request)\n\tif end != "" {\n\t\treturn turn{ProviderStatus: response.ProviderStatus}, end, detail',
     'r.model(ctx, client, c.request)\n\tif end != "" {\n\t\treturn turn{}, end, detail'),
    ("#1650 OpenAI-Konversation verliert Status", STATUS, H,
     'r.openAIModel(ctx, client, c.request)\n\tif end != "" {\n\t\treturn turn{ProviderStatus: response.ProviderStatus}, end, detail',
     'r.openAIModel(ctx, client, c.request)\n\tif end != "" {\n\t\treturn turn{}, end, detail'),
]


def go(command, *args):
    proc = subprocess.run(command + list(args), cwd=ROOT, text=True, encoding="utf-8", errors="replace",
                          capture_output=True, timeout=120)
    return proc.returncode, proc.stdout + proc.stderr


def main():
    command = ["go"] if len(sys.argv) == 1 else ["docker", "exec", sys.argv[1], "go"]
    code, output = go(command, "test", "./internal/runner/", "-run", f"{EMPTY}|{STATUS}", "-count=1")
    if code != 0:
        print("Ausgangslage nicht gruen:\n" + output)
        return 2
    report = []
    failed = False
    for label, test, name, old, new in CASES:
        path = ROOT / name
        original = path.read_bytes()
        try:
            body = original.decode("utf-8")
            if body.count(old) != 1:
                raise RuntimeError(f"mutation anchor not unique: {label}")
            path.write_text(body.replace(old, new, 1), encoding="utf-8", newline="\n")
            build, built = go(command, "build", "./...")
            code, output = go(command, "test", "./internal/runner/", "-run", test, "-count=1", "-timeout=30s")
            killed = build == 0 and code != 0 and "--- FAIL:" in output and "build failed" not in output and "timed out" not in output
            line = f"{'ROT' if killed else 'UNBELEGT'} | {label} | {test}"
            print(line, flush=True)
            report.append(line + "\n" + built + output)
            failed |= not killed
        finally:
            path.write_bytes(original)
    out = Path(tempfile.gettempdir()) / "agent-runner-mutations"
    out.mkdir(parents=True, exist_ok=True)
    (out / "anbieterfehler.txt").write_text("\n".join(report), encoding="utf-8", newline="\n")
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
