#!/bin/sh
# JanuaPort/januaport#2064: Sperren direkt aus den beiden Workflows prüfen.
set -eu
cd "$(dirname "$0")/../.github/workflows"
release=linux-runner-release.yml
install=linux-runner-installtest.yml
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Die echten Bash-Blöcke nur bis zur ersten externen Aktion ausführen.
block() {
    awk -v step="$1" '
        /^      - name:/ { active = index($0, step) > 0 }
        /^        run: [|]/ && active { body = 1; next }
        body && /^          / { print substr($0, 11); next }
        body { exit }
    ' "$2" > "$tmp/run"
    test -s "$tmp/run"
}
reject() {
    if bash -e "$tmp/run"; then echo "Sperre fehlt: $*"; exit 1; fi
    echo "Abgewiesen: $*"
}
# Nur der Tag-Push eines Admins startet den Bau; kein Dispatch-Weg mit Schreibrecht (#2064, Regel ohne Actions-Ausnahme).
if grep -q 'workflow_dispatch' "$release"; then echo "Sperre fehlt: Dispatch-Weg im Release"; exit 1; fi
if grep -q 'contents: write' "$release" && [ "$(grep -c 'contents: write' "$release")" -ne 1 ]; then echo "Sperre fehlt: Schreibrecht außerhalb publish"; exit 1; fi
block 'Tag prüfen' "$release"
GITHUB_REF=refs/tags/linux-runner-v0.1.0 bash -e "$tmp/run"
GITHUB_REF=refs/tags/desktop-runner-v0.1.0 reject Windows-Tag
GITHUB_REF=refs/tags/linux-runner-v1.2.3 reject Hauptversion
GITHUB_REF=refs/heads/linux-runner-v0.1.0 reject Zweig
block 'Version prüfen' "$install"
VERSION=0.1.0 bash -e "$tmp/run"
VERSION='0.1.0; exit 0' reject Eingabe

# Kein Schreibrecht in Tests oder Bau. Beide API-Aufrufe müssen die Vorschau festlegen.
awk '
    /^  [a-z]+:$/ { job = $1 }
    /: write/ && job != "publish:" && job != "tag:" { exit 1 }
    /id-token: write|attestations: write/ && job != "publish:" { exit 1 }
    /DISPATCH_REF.*!=.*refs\/heads\/main/ { main = 1 }
    /actions\/checkout@/ && !main { exit 1 }
    /createRelease\(|updateRelease\(/ { call = 1; flags = 0 }
    call && /prerelease: true, make_latest: "false"/ { flags = 1 }
    call && /\}\);/ { if (!flags) exit 1; call = 0; calls++ }
    END { if (calls != 2) exit 1 }
' "$release"
grep -A1 '^  build:' "$release" | grep -q '^    needs: tests$'
grep -A1 '^  publish:' "$release" | grep -q '^    needs: build$'
for command in 'go vet ./...' 'go test ./...' 'govulncheck ./...'; do
    sed -n '/^  tests:/,/^  build:/p' "$release" | grep -Fxq "      - run: $command"
done
for file in jnpt-runner-linux-amd64 jnpt-runner.service runner.example.json buildinfo.txt SHA256SUMS; do
    grep -A5 'subject-path: |' "$release" | grep -Fxq "            release/$file"
done
block 'Prüfsummen prüfen' "$install"
(
    cd "$tmp"
    for file in jnpt-runner-linux-amd64 jnpt-runner.service runner.example.json buildinfo.txt; do
        echo original > "$file"
    done
    sha256sum jnpt-runner-linux-amd64 jnpt-runner.service runner.example.json buildinfo.txt > SHA256SUMS
    bash -e run
    echo manipuliert >> jnpt-runner.service
    reject Unit
)
block 'Falscher Quell-Tag' "$install"
grep -Fq -- '--source-ref "$1"' "$tmp/run"
grep -Fq 'if verify_ref "refs/tags/linux-runner-v$VERSION-wrong"; then' "$tmp/run"
grep -q '^  exit 1$' "$tmp/run"
grep -Fxq 'verify_ref "refs/tags/linux-runner-v$VERSION"' "$tmp/run"
echo 'Linux-Vorschau geprüft'
