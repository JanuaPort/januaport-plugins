#!/bin/sh
# Tabellentest für check-release-inputs.sh (JanuaPort/januaport#1682, L1): sh scripts/check-release-inputs_test.sh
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
    if sh "$here/check-release-inputs.sh" "$dir" > "$dir.out" 2>&1; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then
        echo "FAIL $name: want exit $want, got $got"; cat "$dir.out"; fails=1
    else
        echo "ok   $name"
    fi
}

case_ env_ist_erlaubt 0 'x-release.yml=jobs:
  tag:
    steps:
      - name: Prüfen
        env:
          INPUT_VERSION: ${{ inputs.version }}
        run: sh scripts/check.sh "$INPUT_VERSION"'
case_ if_und_with_sind_erlaubt 0 'x-release.yml=jobs:
  tag:
    if: ${{ inputs.version != '"''"' }}
    steps:
      - uses: a/b@0000000000000000000000000000000000000000
        with:
          ref: ${{ inputs.ref }}'
case_ run_einzeilig 1 'x-release.yml=    steps:
      - run: echo ${{ inputs.version }}'
case_ run_einzeilig_ohne_leerzeichen 1 'x-release.yml=      - run: echo ${{inputs.version}}'
case_ run_block 1 'x-release.yml=      - name: Tag
        run: |
          set -eu
          git tag "v${{ inputs.version }}"'
case_ run_block_gefaltet 1 'x-release.yml=      - run: >
          echo ${{ inputs.ref }}'
case_ run_block_zweite_zeile_nach_env 1 'x-release.yml=      - name: Tag
        env:
          V: ${{ inputs.version }}
        run: |
          echo "$V"
          echo ${{ inputs.ref }}'
case_ github_script_ist_ein_run 1 'x-release.yml=      - uses: actions/github-script@0000000000000000000000000000000000000000
        with:
          script: |
            const v = "${{ inputs.version }}";'
case_ event_inputs_in_run 1 'x-release.yml=      - run: echo ${{ github.event.inputs.version }}'
case_ nach_dem_block_wieder_erlaubt 0 'x-release.yml=      - name: Tag
        run: |
          echo "$V"
      - name: Zweiter
        env:
          V: ${{ inputs.version }}
        run: echo "$V"'
case_ promote_wird_geprueft 1 'desktop-runner-promote.yml=      - run: gh release edit ${{ inputs.version }}'
case_ fremder_workflow_ignoriert 0 'ci.yml=      - run: echo ${{ inputs.version }}'
case_ ohne_workflows 0 'README.md=nichts'

exit $fails
