#!/bin/sh
# Tabellentest für check-release-latest.sh (JanuaPort/januaport#1652 B, #1682): sh scripts/check-release-latest_test.sh
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0

# case_ <name> <expected exit> <file>=<content> ...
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

# #1682: Der Läufer-Release-Workflow legt immer ein Pre-Release an (Tag-Push und Dispatch);
# nur der Promote-Workflow hebt ausdrücklich auf Latest.
runner_ok='desktop-runner-release.yml=createRelease({tag_name: t, prerelease: true, draft: true})
updateRelease({draft: false, prerelease: true, make_latest: "false"})'
promote_ok='desktop-runner-promote.yml=gh api -X PATCH "repos/$R/releases/$ID" -F prerelease=false -f make_latest=true'

case_ laeufer_pre_release_und_promote 0 "$runner_ok" "$promote_ok"
case_ laeufer_release_ohne_make_latest 1 'desktop-runner-release.yml=updateRelease({draft: false, prerelease: true})' "$promote_ok"
case_ laeufer_release_make_latest_true 1 'desktop-runner-release.yml=updateRelease({draft: false, prerelease: true, make_latest: "true"})' "$promote_ok"
case_ laeufer_release_ohne_prerelease 1 'desktop-runner-release.yml=updateRelease({draft: false, make_latest: "false"})' "$promote_ok"
case_ laeufer_release_prerelease_false 1 'desktop-runner-release.yml=updateRelease({draft: false, prerelease: false, make_latest: "false"})' "$promote_ok"
case_ promote_fehlt 1 "$runner_ok"
case_ promote_ohne_make_latest 1 "$runner_ok" 'desktop-runner-promote.yml=gh api -X PATCH x -F prerelease=false'
case_ promote_ohne_prerelease_false 1 "$runner_ok" 'desktop-runner-promote.yml=gh api -X PATCH x -f make_latest=true'
case_ promote_make_latest_false 1 "$runner_ok" 'desktop-runner-promote.yml=gh api -X PATCH x -F prerelease=false -f make_latest=false'
case_ release_workflow_fehlt 1 "$promote_ok"
case_ nur_ghcr_image 0 "$runner_ok" "$promote_ok" 'x-release.yml=docker push ghcr.io/januaport/x'
case_ fremd_github_script_false 0 "$runner_ok" "$promote_ok" 'x-release.yml=createRelease({tag_name: t, make_latest: "false"})'
case_ fremd_github_script_ohne 1 "$runner_ok" "$promote_ok" 'x-release.yml=createRelease({tag_name: t})'
case_ fremd_github_script_true 1 "$runner_ok" "$promote_ok" 'x-release.yml=createRelease({tag_name: t, make_latest: "true"})'
case_ fremd_gh_api_true 1 "$runner_ok" "$promote_ok" 'x-release.yml=gh release create v1 --latest=false
gh api -X PATCH r -f make_latest=true'
case_ fremd_gh_cli_latest_false 0 "$runner_ok" "$promote_ok" 'x-release.yml=gh release create v1 --latest=false'
case_ fremd_gh_cli_ohne 1 "$runner_ok" "$promote_ok" 'x-release.yml=gh release create v1 a.tgz'
case_ fremd_action_false 0 "$runner_ok" "$promote_ok" "x-release.yml=uses: softprops/action-gh-release@v2
  with:
    make_latest: false"
case_ fremd_action_ohne 1 "$runner_ok" "$promote_ok" 'x-release.yml=uses: softprops/action-gh-release@v2'
case_ fremd_yaml_endung 1 "$runner_ok" "$promote_ok" 'x-release.yaml=gh release create v1'

exit $fails
