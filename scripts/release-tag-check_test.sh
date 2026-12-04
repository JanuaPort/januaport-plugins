#!/bin/sh
# Tabellentest für release-tag-check.sh (JanuaPort/januaport#1682): sh scripts/release-tag-check_test.sh
# Läuft gegen temporäre git-Repos (bare origin + Klon), ohne Netz.
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0

export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.test GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.test
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null

CHANGELOG='# Changelog

## Unreleased (JanuaPort/januaport#1)

- offen

## 0.6.1 — 2026-12-04 (JanuaPort/januaport#2)

- a
- b

## 0.6.10 — 2026-12-05

- zehn

## 0.6.0

- alt
'

# mk <name>: bare origin + Klon; main = c1 (mit CHANGELOG) -> c2, release/0.6 = c1 -> r1 -> r2, feat = c2 -> f1.
mk() {
    d="$tmp/$1"
    mkdir -p "$d"
    git init -q --bare "$d/origin.git"
    git clone -q "$d/origin.git" "$d/w" 2>/dev/null
    cd "$d/w"
    git checkout -q -b main
    mkdir -p pkg
    printf '%s\n' "$CHANGELOG" > pkg/CHANGELOG.md
    git add pkg/CHANGELOG.md
    git commit -q -m c1
    C1=$(git rev-parse HEAD)
    echo 2 > f.txt && git add f.txt && git commit -q -m c2
    C2=$(git rev-parse HEAD)
    git push -q origin main
    git checkout -q -b release/0.6 "$C1"
    echo r1 > r.txt && git add r.txt && git commit -q -m r1
    R1=$(git rev-parse HEAD)
    echo r2 > r.txt && git add r.txt && git commit -q -m r2
    R2=$(git rev-parse HEAD)
    git push -q origin release/0.6
    git checkout -q -b feat "$C2"
    echo f > g.txt && git add g.txt && git commit -q -m f1
    F1=$(git rev-parse HEAD)
    git push -q origin feat
    git checkout -q main
    git fetch -q origin
}

sym() {
    case $1 in
        C1) echo "$C1" ;; C2) echo "$C2" ;; R1) echo "$R1" ;; R2) echo "$R2" ;; F1) echo "$F1" ;;
        *) echo "$1" ;;
    esac
}

# case_ <name> <want exit> <version> <ref> <erwartete SHA|-> [<setup>]
# Das Skript prüft nur; es legt nie selbst einen Tag an.
case_() {
    name=$1 want=$2 version=$3 ref=$4 wantsha=$5 setup=${6:-}
    mk "$name"
    [ -z "$setup" ] || eval "$setup"
    ref=$(sym "$ref")
    msg="$d/msg.txt"
    if sh "$here/release-tag-check.sh" "$version" "$ref" pkg/CHANGELOG.md desktop-runner-v "$msg" > "$d/out" 2> "$d/err"; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then
        echo "FAIL $name: want exit $want, got $got"; cat "$d/err"; fails=1; return
    fi
    if [ "$want" = 0 ] && [ "$(cat "$d/out")" != "$(sym "$wantsha")" ]; then
        echo "FAIL $name: SHA $(cat "$d/out") statt $(sym "$wantsha")"; fails=1; return
    fi
    if [ "$want" = 1 ] && [ ! -s "$d/err" ]; then
        echo "FAIL $name: Abbruch ohne Meldung auf stderr"; fails=1; return
    fi
    if [ "$want" = 1 ] && [ -e "$msg" ]; then
        echo "FAIL $name: Nachrichtendatei trotz Abbruch angelegt"; fails=1; return
    fi
    if [ -n "$(git -C "$d/w" tag -l)" ] && [ -z "$setup" ]; then
        echo "FAIL $name: Skript hat einen Tag angelegt"; fails=1; return
    fi
    echo "ok   $name"
}

# Erfolg
case_ sha_auf_main              0 0.6.1 C2 C2
case_ aelterer_commit_auf_main  0 0.6.1 C1 C1
case_ branchname_main_wird_sha  0 0.6.1 main C2

# Ref-Prüfung
case_ feature_nicht_auf_main    1 0.6.1 F1 -
case_ feature_branchname        1 0.6.1 feat -
case_ release_nicht_spitze      1 0.6.1 R1 -
# SEC B1 (Ilka, #1682): release/* ist ungeschützt; seine Spitze darf nie an main vorbei getaggt werden.
case_ release_spitze_abgelehnt  1 0.6.1 R2 -
case_ release_branchname_abgelehnt 1 0.6.1 release/0.6 -
case_ ref_unbekannt             1 0.6.1 deadbeefdeadbeefdeadbeefdeadbeefdeadbeef -
case_ ref_leer                  1 0.6.1 '' -
case_ ref_option_eingeschleust  1 0.6.1 --help -
case_ ref_mit_leerzeichen       1 0.6.1 'main x' -
case_ ref_mit_semikolon         1 0.6.1 'main;id' -

# Versionsmuster (vor jeder anderen Verwendung)
case_ version_mit_v             1 v0.6.1 C2 -
case_ version_zweiteilig        1 0.6 C2 -
case_ version_suffix            1 0.6.1-rc1 C2 -
case_ version_leer              1 '' C2 -
case_ version_injection         1 '0.6.1; touch pwned' C2 -
case_ version_zeilenumbruch     1 '0.6.1
1.0.0' C2 -
case_ version_buchstaben        1 0.6.x C2 -

# Tag existiert schon (lokal oder nur am origin) – nie überschreiben
case_ tag_lokal_vorhanden       1 0.6.1 C2 - 'git tag desktop-runner-v0.6.1 "$C1"'
case_ tag_nur_am_origin         1 0.6.1 C2 - 'git tag desktop-runner-v0.6.1 "$C1" && git push -q origin desktop-runner-v0.6.1 && git tag -d desktop-runner-v0.6.1 >/dev/null'

# CHANGELOG-Abschnitt
case_ changelog_ohne_abschnitt  1 9.9.9 C2 -
case_ nur_unreleased            1 0.6.2 C2 -
case_ versionsprefix_kein_treffer 1 0.6.100 C2 -
case_ changelog_fehlt_am_ref    1 0.7.0 C2 - 'printf "## 0.7.0\n\n- neu\n" >> pkg/CHANGELOG.md && git commit -q -am spaeter'
case_ changelog_fehlt_ganz      1 0.6.1 C2 - 'git rm -q pkg/CHANGELOG.md && git commit -q -m weg && git push -q origin main && C2=$(git rev-parse HEAD)'

# Tag-Präfix
mk praefix
if sh "$here/release-tag-check.sh" 0.6.1 "$C2" pkg/CHANGELOG.md 'x; id' "$d/msg.txt" > /dev/null 2>&1; then
    echo "FAIL praefix_ungueltig: Abbruch erwartet"; fails=1
else
    echo "ok   praefix_ungueltig"
fi

# Tag-Nachricht ist genau der CHANGELOG-Abschnitt (Überschrift bis vor die nächste, ohne Leerzeilen am Ende)
mk nachricht
sh "$here/release-tag-check.sh" 0.6.1 "$C2" pkg/CHANGELOG.md desktop-runner-v "$d/msg.txt" > /dev/null
want='## 0.6.1 — 2026-12-04 (JanuaPort/januaport#2)

- a
- b'
if [ "$(cat "$d/msg.txt")" = "$want" ]; then echo "ok   nachricht_ist_abschnitt"; else
    echo "FAIL nachricht_ist_abschnitt:"; cat "$d/msg.txt"; fails=1; fi
# letzter Abschnitt der Datei
sh "$here/release-tag-check.sh" 0.6.0 "$C2" pkg/CHANGELOG.md desktop-runner-v "$d/msg0.txt" > /dev/null
if [ "$(cat "$d/msg0.txt")" = "$(printf '## 0.6.0\n\n- alt')" ]; then echo "ok   nachricht_letzter_abschnitt"; else
    echo "FAIL nachricht_letzter_abschnitt:"; cat "$d/msg0.txt"; fails=1; fi

exit $fails
