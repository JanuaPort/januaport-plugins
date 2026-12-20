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
    /: write/ && job != "publish:" { exit 1 }
    /id-token: write|attestations: write/ && job != "publish:" { exit 1 }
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
for file in jnpt-runner-linux-amd64 jnpt-runner.service runner.example.json buildinfo.txt SHA256SUMS basis.json; do
    grep -A6 'subject-path: |' "$release" | grep -Fxq "            release/$file"
done
block 'Prüfsummen prüfen' "$install"
(
    cd "$tmp"
    for file in jnpt-runner-linux-amd64 jnpt-runner.service runner.example.json buildinfo.txt basis.json; do
        echo original > "$file"
    done
    sha256sum jnpt-runner-linux-amd64 jnpt-runner.service runner.example.json buildinfo.txt basis.json > SHA256SUMS
    bash -e run
    echo manipuliert >> basis.json
    reject Basis
    echo original > basis.json
    echo manipuliert >> jnpt-runner.service
    reject Unit
)
block 'Falscher Quell-Tag' "$install"
grep -Fq -- '--source-ref "$1"' "$tmp/run"
grep -Fq 'if verify_ref "refs/tags/linux-runner-v$VERSION-wrong"; then' "$tmp/run"
grep -q '^  exit 1$' "$tmp/run"
grep -Fxq 'verify_ref "refs/tags/linux-runner-v$VERSION"' "$tmp/run"
# B3: echter Workflow-Block, nur der externe GitHub-Dienst ist ersetzt.
grep -Fq 'buildinfo.txt basis.json > SHA256SUMS' "$release"
grep -Fq "'SHA256SUMS', 'basis.json'" "$release"
grep -Fq -- '-p basis.json' "$install"
grep -Fq 'SHA256SUMS basis.json; do' "$install"
block 'Basis prüfen' "$release"
(
    cd "$tmp"
    mkdir script-runner
    echo '## 1.2.3 — Test' > script-runner/CHANGELOG.md
    cat > probe <<'EOF'
set -eu
gh() {
    case "$1 $2" in
        'release download')
            test "$3" = script-runner-v1.2.3 || return 1
            echo test > script-runner-basis.tar.gz
            hash=$(sha256sum script-runner-basis.tar.gz | cut -d' ' -f1)
            digest=$(printf %064d 1)
            if [ "$FALL" = hand ]; then digest=$(printf %064d 2); fi
            printf '{"index":"sha256:%s","script_runner_version":"1.2.3","tar_sha256":"%s"}' "$digest" "$hash" > basis.json
            if [ "$FALL" = version ]; then sed -i 's/1\.2\.3/9.9.9/' basis.json; fi
            if [ "$FALL" = hash ]; then echo tausch >> script-runner-basis.tar.gz; fi ;;
        'attestation verify')
            test "$*" = "attestation verify $3 --repo JanuaPort/januaport-plugins --signer-workflow JanuaPort/januaport-plugins/.github/workflows/script-runner-release.yml --source-ref refs/tags/script-runner-v1.2.3" || return 1
            test "$3" != "$FALL" || return 1
            case "$3" in
                basis.json|script-runner-basis.tar.gz|"oci://ghcr.io/januaport/script-runner@sha256:$(printf %064d 1)") ;;
                *) return 1 ;;
            esac ;;
        *) return 1 ;;
    esac
}
source run
EOF
    FALL=gut bash probe
    cmp basis.json desktop-runner/out/basis.json
    for fall in hand hash version basis.json script-runner-basis.tar.gz; do
        if FALL=$fall bash probe; then echo "Basis-Sperre fehlt: $fall"; exit 1; fi
    done
)
echo 'Linux-Vorschau geprüft'
