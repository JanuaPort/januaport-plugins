#!/bin/sh
# Tabellentest für release-tag-herkunft.sh (JanuaPort/januaport#2151): sh scripts/release-tag-herkunft_test.sh
# Teil 1 läuft gegen temporäre git-Repos (bare origin + Klon), ohne Netz.
# Teil 2 prüft die Verdrahtung: In jedem Workflow mit Tag-Auslöser hängt jeder Job am Job herkunft.
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0

export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.test GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.test
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null

# mk <name>: bare origin + Klon; main = c1 -> c2, feat = c1 -> f1 (Zweig neben main).
mk() {
    d="$tmp/$1"
    mkdir -p "$d"
    git init -q --bare "$d/origin.git"
    git clone -q "$d/origin.git" "$d/w" 2>/dev/null
    cd "$d/w"
    git checkout -q -b main
    git commit -q --allow-empty -m c1
    C1=$(git rev-parse HEAD)
    git commit -q --allow-empty -m c2
    C2=$(git rev-parse HEAD)
    git push -q origin main
    git checkout -q -b feat "$C1"
    git commit -q --allow-empty -m f1
    F1=$(git rev-parse HEAD)
    git push -q origin feat
    git checkout -q main
    git fetch -q origin
}

sym() {
    case $1 in
        C1) echo "$C1" ;; C2) echo "$C2" ;; F1) echo "$F1" ;;
        *) echo "$1" ;;
    esac
}

# case_ <name> <want exit> <tag> <sha> [<setup>]; das Setup legt den Tag an.
case_() {
    name=$1 want=$2 tag=$3 sha=$4 setup=${5:-}
    mk "$name"
    [ -z "$setup" ] || eval "$setup"
    sha=$(sym "$sha")
    if sh "$here/release-tag-herkunft.sh" "$tag" "$sha" > "$d/out" 2> "$d/err"; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then
        echo "FAIL $name: want exit $want, got $got"; cat "$d/err"; fails=1; return
    fi
    if [ "$want" = 1 ] && ! grep -q '^release-tag-herkunft: ' "$d/err"; then
        echo "FAIL $name: Abbruch ohne Meldung des Skripts"; cat "$d/err"; fails=1; return
    fi
    echo "ok   $name"
}

# Erfolg
case_ tag_auf_main_spitze        0 agent-runner-v1.2.3 C2 'git tag agent-runner-v1.2.3 "$C2"'
case_ tag_auf_aelterem_main      0 agent-runner-v1.2.3 C1 'git tag agent-runner-v1.2.3 "$C1"'
case_ annotierter_tag_auf_main   0 script-runner-v1.2.3 C2 'git tag -a -m x script-runner-v1.2.3 "$C2"'
case_ annotierter_tag_als_objekt 0 script-runner-v1.2.3 "tagobjekt" 'git tag -a -m x script-runner-v1.2.3 "$C2" && sha=$(git rev-parse refs/tags/script-runner-v1.2.3)'
case_ tag_mit_schraegstrich      0 ebics-abholer/v1.2.3 C2 'git tag ebics-abholer/v1.2.3 "$C2"'
case_ tag_ohne_praefix           0 v1.2.3 C2 'git tag v1.2.3 "$C2"'
case_ tag_mit_rc                 0 v1.2.3-rc.1 C2 'git tag v1.2.3-rc.1 "$C2"'

# Zweig neben main
case_ tag_neben_main             1 agent-runner-v1.2.3 F1 'git tag agent-runner-v1.2.3 "$F1"'
case_ annotierter_tag_neben_main 1 agent-runner-v1.2.3 F1 'git tag -a -m x agent-runner-v1.2.3 "$F1"'

# fail-closed
case_ origin_main_fehlt          1 agent-runner-v1.2.3 C2 'git tag agent-runner-v1.2.3 "$C2" && git update-ref -d refs/remotes/origin/main'
case_ nur_lokaler_main_reicht_nicht 1 agent-runner-v1.2.3 F1 'git update-ref refs/heads/main "$F1" && git tag agent-runner-v1.2.3 "$F1"'
case_ tag_fehlt                  1 agent-runner-v1.2.3 C2
case_ tag_zeigt_woanders         1 agent-runner-v1.2.3 C1 'git tag agent-runner-v1.2.3 "$C2"'
case_ sha_unbekannt              1 agent-runner-v1.2.3 deadbeefdeadbeefdeadbeefdeadbeefdeadbeef 'git tag agent-runner-v1.2.3 "$C2"'
case_ sha_ist_zweigname          1 agent-runner-v1.2.3 main 'git tag agent-runner-v1.2.3 "$C2"'
case_ sha_leer                   1 agent-runner-v1.2.3 '' 'git tag agent-runner-v1.2.3 "$C2"'

# Ungültige Tagnamen (vor jeder git-Verwendung abgewiesen)
case_ tag_leer                   1 '' C2
case_ tag_zweiteilig             1 agent-runner-v1.2 C2 'git tag agent-runner-v1.2 "$C2"'
case_ tag_ohne_version           1 main C2
case_ tag_option                 1 --help C2
case_ tag_mit_semikolon          1 'agent-runner-v1.2.3;id' C2
case_ tag_mit_zeilenumbruch      1 'agent-runner-v1.2.3
x' C2
case_ tag_mit_punktpunkt         1 '../agent-runner-v1.2.3' C2

# --- Verdrahtung ---------------------------------------------------------------------------

# verdrahtet <workflow>: Job herkunft prüft ohne needs und ohne Job-Bedingung, mit voller Historie und
# nur contents: read; jeder andere Job hängt (auch mittelbar) per needs daran, und kein if: hebt das auf.
verdrahtet() {
    awk -v name="$(basename "$1")" '
        function melde(s) { printf "%s: %s\n", name, s; bad = 1 }
        /^jobs:/ { injobs = 1; next }
        !injobs { next }
        /^  [A-Za-z0-9_-]+:[[:space:]]*$/ { job = $1; sub(/:$/, "", job); jobs[job] = 1; next }
        job == "" { next }
        /^    needs:/ { n = $0; sub(/^    needs:/, "", n); gsub(/[][,]/, " ", n); needs[job] = n }
        /^[[:space:]]*(- )?if:/ && /always\(|failure\(|cancelled\(/ { melde("Job " job ": if hebt needs auf") }
        job == "herkunft" {
            if ($0 ~ /^    (needs|if):/) melde("herkunft darf weder needs noch Job-if haben")
            if ($0 ~ /^[[:space:]]+(- )?if:/ && $0 !~ /if: github\.ref_type == \047tag\047$/) melde("herkunft: unerlaubte Bedingung")
            if ($0 ~ /continue-on-error/) melde("herkunft: continue-on-error")
            if ($0 ~ /:[[:space:]]*write/) melde("herkunft: Schreibrecht")
            if ($0 ~ /^      contents: read$/) lesen = 1
            if ($0 ~ /^          fetch-depth: 0$/) tief = 1
            if ($0 ~ /^        run: sh scripts\/release-tag-herkunft\.sh "\$GITHUB_REF_NAME" "\$GITHUB_SHA"$/) lauf = 1
        }
        END {
            if (!("herkunft" in jobs)) melde("Job herkunft fehlt")
            else if (!lesen || !tief || !lauf) melde("herkunft unvollständig: contents: read, fetch-depth: 0, Skriptaufruf")
            haengt["herkunft"] = 1
            for (runde = 0; runde < 50; runde++)
                for (j in jobs) {
                    c = split(needs[j], teile, " ")
                    for (i = 1; i <= c; i++) if (teile[i] in haengt) haengt[j] = 1
                }
            for (j in jobs) if (!(j in haengt)) melde("Job " j " hängt nicht an herkunft")
            exit bad ? 1 : 0
        }
    ' "$1"
}

# Selbstprobe der Verdrahtungsprüfung an Attrappen.
gut='jobs:
  herkunft:
    permissions:
      contents: read
    steps:
      - uses: x
        with:
          fetch-depth: 0
      - name: p
        run: sh scripts/release-tag-herkunft.sh "$GITHUB_REF_NAME" "$GITHUB_SHA"
  unit:
    needs: herkunft
  build:
    needs: [unit]'
probe() {
    name=$1 want=$2
    printf '%s\n' "$3" > "$tmp/$name.yml"
    if verdrahtet "$tmp/$name.yml" > "$tmp/$name.out" 2>&1; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then
        echo "FAIL $name: want exit $want, got $got"; cat "$tmp/$name.out"; fails=1
    else
        echo "ok   $name"
    fi
}
probe verdrahtung_gut 0 "$gut"
probe verdrahtung_job_ohne_needs 1 "$gut
  publish:
    runs-on: x"
probe verdrahtung_always 1 "$gut
  publish:
    needs: build
    if: always()"
probe verdrahtung_ohne_herkunft 1 'jobs:
  unit:
    runs-on: x'
probe verdrahtung_ohne_historie 1 "$(printf '%s\n' "$gut" | grep -v fetch-depth)"
probe verdrahtung_step_abgeschaltet 1 "$(printf '%s\n' "$gut" | sed 's/^      - name: p$/      - if: false\n        name: p/')"

# Die echten Workflows. desktop-runner und linux-runner schützt die Tag-Regel desktop-runner-tags-nur-admins.
geprueft=0
for f in "$here"/../.github/workflows/*.yml; do
    awk '/^on:/ { o = 1; next } /^[^[:space:]#]/ { o = 0 } o && /^[[:space:]]+tags:/ { found = 1 } END { exit found ? 0 : 1 }' "$f" || continue
    case $(basename "$f") in
        desktop-runner-release.yml|linux-runner-release.yml) continue ;;
    esac
    geprueft=$((geprueft + 1))
    if verdrahtet "$f"; then echo "ok   verdrahtet $(basename "$f")"; else fails=1; fi
done
if [ "$geprueft" -lt 6 ]; then echo "FAIL nur $geprueft Tag-Workflows geprüft, erwartet mindestens 6"; fails=1; fi

exit $fails
