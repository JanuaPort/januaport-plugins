#!/bin/sh
# Prüflogik des Tag-Jobs der Release-Workflows (JanuaPort/januaport#1682).
# Aufruf im git-Checkout (voller Verlauf, origin/main und origin/release/* geholt):
#   sh scripts/release-tag-check.sh <version> <ref> <changelog> <tag-praefix> <nachrichtdatei>
# Bei Erfolg: volle SHA auf stdout, CHANGELOG-Abschnitt "## <version>" in <nachrichtdatei>
# (Nachricht des annotierten Tags). Bei jeder Abweichung: Meldung auf stderr, Exit 1,
# keine Nachrichtendatei. Das Skript legt nie selbst einen Tag an.
# Die Eingaben kommen im Workflow nur über env: (L1) und werden hier vor jeder Verwendung geprüft.
set -eu

fail() {
    echo "release-tag-check: $1" >&2
    exit 1
}

[ $# -eq 5 ] || fail "usage: <version> <ref> <changelog> <tag-praefix> <nachrichtdatei>"
version=$1 ref=$2 changelog=$3 prefix=$4 msgfile=$5

# Zeilenweise prüfen: grep -x auf einem Wert mit Zeilenumbruch träfe sonst eine Zeile davon.
is_match() { [ "$(printf '%s\n' "$2" | wc -l)" -eq 1 ] && printf '%s\n' "$2" | grep -Eq "$1"; }

is_match '^[0-9]+\.[0-9]+\.[0-9]+$' "$version" || fail "version_invalid"
is_match '^[a-z0-9][a-z0-9-]*-v$' "$prefix" || fail "tag_prefix_invalid"
is_match '^[A-Za-z0-9._/][A-Za-z0-9._/-]*$' "$ref" || fail "ref_invalid"
tag="$prefix$version"

# L2: ref genau einmal zu einer vollen SHA auflösen; alles Weitere läuft nur noch auf dieser SHA.
# Ein Zweigname gilt als der Stand am origin, nicht als lokaler Zweig.
sha=
for candidate in "refs/remotes/origin/$ref" "$ref"; do
    sha=$(git rev-parse --verify --quiet "$candidate^{commit}" 2>/dev/null) && break
    sha=
done
[ -n "$sha" ] || fail "ref_unknown"

on_main() { git merge-base --is-ancestor "$sha" refs/remotes/origin/main; }
release_tip() {
    git for-each-ref --format='%(objectname)' refs/remotes/origin/release/ | grep -qx "$sha"
}
on_main || release_tip || fail "ref_not_on_main"

# Nie überschreiben: der Tag darf weder hier noch am origin existieren.
if git rev-parse --verify --quiet "refs/tags/$tag" > /dev/null; then fail "tag_exists"; fi
remote_tag=$(git ls-remote --tags origin "refs/tags/$tag") || fail "ls_remote_failed"
[ -z "$remote_tag" ] || fail "tag_exists_remote"

# Tag-Nachricht = CHANGELOG-Abschnitt am geprüften Commit, nicht im Arbeitsbaum.
section=$(git show "$sha:$changelog" 2>/dev/null | awk -v v="$version" '
    /^## / { if (on) exit; on = ($2 == v) }
    on { print }
') || true
section=$(printf '%s\n' "$section" | awk '{ lines[NR] = $0 } END { n = NR; while (n > 0 && lines[n] == "") n--; for (i = 1; i <= n; i++) print lines[i] }')
[ -n "$section" ] || fail "changelog_section_missing"

printf '%s\n' "$section" > "$msgfile"
printf '%s\n' "$sha"
