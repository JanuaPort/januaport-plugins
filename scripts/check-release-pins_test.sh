#!/bin/sh
# Tabellentest für check-release-pins.sh (JanuaPort/januaport#1779): sh scripts/check-release-pins_test.sh
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
sha=0123456789abcdef0123456789abcdef01234567
# Ohne permissions-Block ist ein Workflow schon deshalb release-erreichbar.
lesend='permissions:
  contents: read'

# case_ <name> <expected exit> <file>=<content> ...
case_() {
    name=$1 want=$2
    shift 2
    dir="$tmp/$name"
    mkdir -p "$dir"
    for spec in "$@"; do
        printf '%s\n' "${spec#*=}" > "$dir/${spec%%=*}"
    done
    if sh "$here/check-release-pins.sh" "$dir" > "$dir.out" 2>&1; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then
        echo "FAIL $name: want exit $want, got $got"; cat "$dir.out"; fails=1
    else
        echo "ok   $name"
    fi
}

case_ sha_gepinnt 0 "ci.yml=    steps:
      - uses: actions/checkout@$sha # v4.4.0"
case_ beweglicher_tag 1 'ci.yml=    steps:
      - uses: actions/checkout@v4'
case_ beweglicher_tag_ohne_bindestrich 1 'ci.yml=    steps:
      - name: Go
        uses: actions/setup-go@v5'
case_ branch_ref 1 'ci.yml=      - uses: actions/checkout@main'
case_ kurze_sha 1 'ci.yml=      - uses: actions/checkout@0123456'
case_ grossbuchstaben_sha 1 'ci.yml=      - uses: actions/checkout@0123456789ABCDEF0123456789ABCDEF01234567'
case_ ohne_ref 1 'ci.yml=      - uses: actions/checkout'
case_ docker_ohne_digest 1 'ci.yml=      - uses: docker://alpine:3'
case_ docker_mit_digest 0 'ci.yml=      - uses: docker://alpine@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'
case_ lokaler_workflow 0 'ci.yml=    uses: ./.github/workflows/x.yml'
case_ gequotet 1 'ci.yml=      - uses: "actions/checkout@v4"'
case_ gequotet_gepinnt 0 "ci.yml=      - uses: 'actions/checkout@$sha'"
case_ nicht_release_workflow_auch 1 'lint.yaml=      - uses: actions/setup-python@v5'

case_ release_setup_go_cache_aus 0 "x-release.yml=    steps:
      - uses: actions/setup-go@$sha # v5.6.0
        with:
          go-version-file: go.mod
          cache: false
      - run: go build"
case_ release_setup_go_ohne_cache_angabe 1 "x-release.yml=    steps:
      - uses: actions/setup-go@$sha
        with:
          go-version-file: go.mod
      - run: go build"
case_ release_setup_go_cache_true 1 "x-release.yml=    steps:
      - uses: actions/setup-go@$sha
        with:
          cache: true"
case_ release_cache_false_im_naechsten_schritt_zaehlt_nicht 1 "x-release.yml=    steps:
      - uses: actions/setup-go@$sha
      - uses: actions/setup-python@$sha
        with:
          cache: false"
case_ release_setup_go_name_davor 0 "x-release.yml=    steps:
      - name: Go
        uses: actions/setup-go@$sha
        with:
          cache: false"
case_ promote_auch 1 "x-promote.yml=      - uses: actions/setup-go@$sha"
case_ aufgerufener_workflow_ist_release_erreichbar 1 "x-release.yml=jobs:
  tests:
    uses: ./.github/workflows/ci.yml" "ci.yml=$lesend
    steps:
      - uses: actions/setup-go@$sha
        with:
          go-version-file: go.mod"
case_ nicht_erreichbarer_ci_cache_erlaubt 0 "ci.yml=$lesend
    steps:
      - uses: actions/setup-go@$sha
        with:
          go-version-file: go.mod"
case_ zweiter_setup_go_ohne_cache_aus 1 "x-release.yml=    steps:
      - uses: actions/setup-go@$sha
        with:
          cache: false
      - uses: actions/setup-go@$sha
        with:
          go-version: '1.26'"

# Ilka W1 (#1779): Release-Job in einer CI-Datei ohne release im Namen.
case_ tag_ausloeser_ohne_namen 1 "ci.yml=$lesend
on:
  push:
    tags:
      - 'x/v*'
jobs:
  b:
    steps:
      - uses: actions/setup-go@$sha # v5.6.0
        with:
          go-version: '1.26'"
case_ tag_ausloeser_cache_aus 0 "ci.yml=on:
  push:
    tags:
      - 'x/v*'
jobs:
  b:
    steps:
      - uses: actions/setup-go@$sha # v5.6.0
        with:
          cache: false"
case_ schreibrecht_ohne_namen 1 "ci.yml=on: push
jobs:
  b:
    permissions:
      packages: write
    steps:
      - uses: actions/setup-go@$sha # v5.6.0"
case_ docker_tags_kein_ausloeser 0 "ci.yml=on: push
$lesend
jobs:
  b:
    steps:
      - uses: docker/build-push-action@$sha
        with:
          tags: x:lokal
      - uses: actions/setup-go@$sha # v5.6.0"

# Hinweise aus der R4 zu #1779: write-all, fehlender permissions-Block und das Ereignis release.
go_mit_cache="jobs:
  b:
    steps:
      - uses: actions/setup-go@$sha # v5.6.0"
case_ write_all_oben 1 "ci.yml=on: push
permissions: write-all
$go_mit_cache"
case_ write_all_gequotet 1 "ci.yml=on: push
permissions: 'write-all' # alles
$go_mit_cache"
case_ write_all_am_job 1 "ci.yml=on: push
$lesend
jobs:
  b:
    permissions: write-all
    steps:
      - uses: actions/setup-go@$sha # v5.6.0"
case_ ohne_permissions_block 1 "ci.yml=on: push
$go_mit_cache"
case_ ohne_permissions_block_cache_aus 0 "ci.yml=on: push
$go_mit_cache
        with:
          cache: false"
case_ permissions_nur_im_kommentar 1 "ci.yml=on: push
# permissions: erbt vom Repo
$go_mit_cache"
case_ leerer_permissions_block_zaehlt 0 "ci.yml=on: push
permissions: {}
$go_mit_cache"
case_ read_all_ist_kein_schreibrecht 0 "ci.yml=on: push
permissions: read-all
$go_mit_cache"
case_ on_release_mapping 1 "ci.yml=$lesend
on:
  release:
    types: [published]
$go_mit_cache"
case_ on_release_skalar 1 "ci.yml=$lesend
on: release
$go_mit_cache"
case_ on_release_flussliste 1 "ci.yml=$lesend
on: [push, release]
$go_mit_cache"
case_ on_release_blockliste 1 "ci.yml=$lesend
on:
  - push
  - release
$go_mit_cache"
case_ on_release_blockliste_ohne_einzug 1 "ci.yml=$lesend
on:
- release
$go_mit_cache"
case_ on_gequotet_release 1 "ci.yml=$lesend
\"on\":
  # Kommentar vor dem ersten Ereignis
  release:
$go_mit_cache"
case_ release_als_zweigname_kein_ereignis 0 "ci.yml=$lesend
on:
  push:
    branches:
      - release
$go_mit_cache"
case_ release_im_kommentar_kein_ereignis 0 "ci.yml=$lesend
on: push # kein release
$go_mit_cache"
case_ job_namens_release_kein_ereignis 0 "ci.yml=$lesend
on:
  push:
jobs:
  release:
    steps:
      - uses: actions/setup-go@$sha # v5.6.0"

# Weitere Schreibweisen (JanuaPort/januaport#2188): Was der Wächter nicht zeilenweise liest, gilt als erreichbar.
case_ permissions_nur_an_einem_job 1 "ci.yml=on: push
jobs:
  a:
    permissions:
      contents: read
    steps:
      - run: true
  b:
    steps:
      - uses: actions/setup-go@$sha # v5.6.0"
case_ permissions_einzeilig 1 "ci.yml=on: push
permissions: {contents: write}
$go_mit_cache"
case_ permissions_einzeilig_am_job 1 "ci.yml=on: push
$lesend
jobs:
  b:
    permissions: { packages: write }
    steps:
      - uses: actions/setup-go@$sha # v5.6.0"
case_ permissions_als_anker 1 "ci.yml=on: push
permissions: &rechte
  contents: read
$go_mit_cache"
case_ schreibrecht_wert_gequotet 1 "ci.yml=on: push
permissions:
  contents: 'write'
$go_mit_cache"
case_ schreibrecht_schluessel_gequotet 1 "ci.yml=on: push
permissions:
  \"contents\" : write
$go_mit_cache"
case_ write_all_schluessel_gequotet 1 "ci.yml=on: push
\"permissions\": write-all
$go_mit_cache"
case_ read_all_gequotet 0 "ci.yml=on: push
permissions: \"read-all\"
$go_mit_cache"
case_ on_einzeilig_mit_tags 1 "ci.yml=$lesend
on: {push: {tags: ['x/v*']}}
$go_mit_cache"
case_ on_push_einzeilig_mit_tags 1 "ci.yml=$lesend
on:
  push: {tags: ['x/v*']}
$go_mit_cache"
case_ on_tags_gequotet 1 "ci.yml=$lesend
on:
  push:
    'tags' :
      - 'x/v*'
$go_mit_cache"
case_ on_tags_ignore_kein_ausloeser 0 "ci.yml=$lesend
on:
  push:
    tags-ignore:
      - '**'
$go_mit_cache"

# Andere Schreibweisen von uses liest der Wächter nicht, sie sind selbst ein Fund.
case_ uses_in_flussschreibweise 1 'ci.yml=      - {uses: actions/checkout@v4}'
case_ uses_schluessel_gequotet 1 'ci.yml=      - "uses": actions/checkout@v4'
case_ uses_mit_leerraum_vor_doppelpunkt 1 'ci.yml=      - uses : actions/checkout@v4'
case_ uses_wert_in_naechster_zeile 1 'ci.yml=      - uses:
          actions/checkout@v4'
case_ uses_im_kommentar 0 "ci.yml=      # - {uses: actions/checkout@v4}
      - uses: actions/checkout@$sha"
case_ uses_als_wortteil 0 'ci.yml=      - run: reuses: x'
case_ gequotet_aufgerufener_workflow 1 "x-release.yml=jobs:
  tests:
    uses: \"./.github/workflows/ci.yml\"" "ci.yml=$lesend
$go_mit_cache"
case_ permissions_in_naechster_zeile 1 "ci.yml=on: push
$lesend
jobs:
  b:
    permissions:
      {contents: write}
    steps:
      - uses: actions/setup-go@$sha # v5.6.0"
case_ schreibrecht_in_naechster_zeile 1 "ci.yml=on: push
permissions:
  contents:
    write
$go_mit_cache"

exit $fails
