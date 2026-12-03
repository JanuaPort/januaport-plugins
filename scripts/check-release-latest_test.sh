#!/bin/sh
# Tabellentest für check-release-latest.sh (JanuaPort/januaport#1652 B): sh scripts/check-release-latest_test.sh
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0

# case <name> <expected exit> <file>=<content> ...
case_() {
    name=$1 want=$2
    shift 2
    dir="$tmp/$name"
    mkdir -p "$dir"
    for spec in "$@"; do
        printf '%s\n' "${spec#*=}" > "$dir/${spec%%=*}"
    done
    if sh "$here/check-release-latest.sh" "$dir" > "$dir.out" 2>&1; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then
        echo "FAIL $name: want exit $want, got $got"; cat "$dir.out"; fails=1
    else
        echo "ok   $name"
    fi
}

runner_ok='desktop-runner-release.yml=updateRelease({draft: false, make_latest: "true"})'
case_ nur_laeufer_explizit       0 "$runner_ok"
case_ laeufer_ohne_make_latest   1 'desktop-runner-release.yml=updateRelease({draft: false})'
case_ nur_ghcr_image             0 "$runner_ok" 'x-release.yml=docker push ghcr.io/januaport/x'
case_ fremd_github_script_false  0 "$runner_ok" 'x-release.yml=createRelease({tag_name: t, make_latest: "false"})'
case_ fremd_github_script_ohne   1 "$runner_ok" 'x-release.yml=createRelease({tag_name: t})'
case_ fremd_github_script_true   1 "$runner_ok" 'x-release.yml=createRelease({tag_name: t, make_latest: "true"})'
case_ fremd_gh_cli_latest_false  0 "$runner_ok" 'x-release.yml=gh release create v1 --latest=false'
case_ fremd_gh_cli_ohne          1 "$runner_ok" 'x-release.yml=gh release create v1 a.tgz'
case_ fremd_action_false         0 "$runner_ok" "x-release.yml=uses: softprops/action-gh-release@v2
  with:
    make_latest: false"
case_ fremd_action_ohne          1 "$runner_ok" 'x-release.yml=uses: softprops/action-gh-release@v2'
case_ fremd_yaml_endung          1 "$runner_ok" 'x-release.yaml=gh release create v1'

exit $fails
