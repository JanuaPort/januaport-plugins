#!/bin/sh
# Herkunftsprüfung des Tag-Wegs (JanuaPort/januaport#2151). Aufruf im git-Checkout mit voller
# Historie (fetch-depth 0):
#   sh scripts/release-tag-herkunft.sh <tag> <sha>
# <sha> ist der Commit, den der Workflow baut (GITHUB_SHA). Erfolg nur, wenn der Tag genau auf
# diesen Commit zeigt und der Commit Vorfahr von origin/main ist; sonst Meldung auf stderr, Exit 1.
# Fehlt origin/main, scheitert die Prüfung (fail-closed). Anders als release-tag-check.sh läuft
# sie, wenn der Tag schon existiert. Das Skript holt und ändert nichts.
# Ergänzt die Regeln des Repositorys, ersetzt sie nicht.
set -eu

fail() {
    echo "release-tag-herkunft: $1" >&2
    exit 1
}

[ $# -eq 2 ] || fail "usage: <tag> <sha>"
tag=$1 sha=$2

# Zeilenweise prüfen: grep auf einem Wert mit Zeilenumbruch träfe sonst eine Zeile davon.
is_match() { [ "$(printf '%s\n' "$2" | wc -l)" -eq 1 ] && printf '%s\n' "$2" | grep -Eq "$1"; }

is_match '^([a-z0-9][a-z0-9-]*[-/])?v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+(\.[0-9A-Za-z]+)*)?$' "$tag" || fail "tag_invalid"
is_match '^[0-9a-f]{40}$' "$sha" || fail "sha_invalid"

git rev-parse --verify --quiet 'refs/remotes/origin/main^{commit}' > /dev/null || fail "origin_main_missing"
# ^{commit} löst annotierte Tags auf.
tagged=$(git rev-parse --verify --quiet "refs/tags/$tag^{commit}") || fail "tag_unknown"
built=$(git rev-parse --verify --quiet "$sha^{commit}") || fail "sha_unknown"
[ "$tagged" = "$built" ] || fail "tag_not_at_sha"
git merge-base --is-ancestor "$built" refs/remotes/origin/main || fail "commit_not_on_main"

echo "release-tag-herkunft: $tag ($built) liegt auf origin/main"
