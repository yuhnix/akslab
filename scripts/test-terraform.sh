#!/usr/bin/env bash
# Validates Terraform roots and runs their tests, four at a time, on a copy of the
# source. Needs no Azure access.
#
# Usage: scripts/test-terraform.sh <root directory>...
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R infra scenarios "$work"
export work TF_PLUGIN_CACHE_DIR=$work/plugins TF_IN_AUTOMATION=1
mkdir "$TF_PLUGIN_CACHE_DIR"

init() { terraform -chdir="$work/$1" init -backend=false -input=false -lockfile=readonly >/dev/null; }

root() {
  local log
  log=$work/$(tr / _ <<<"$1").log
  if {
    init "$1" && terraform -chdir="$work/$1" validate -no-color &&
      { ! compgen -G "$work/$1/*.tftest.hcl" >/dev/null || terraform -chdir="$work/$1" test -no-color; }
  } >"$log" 2>&1; then
    echo "ok   $1: $(grep -o '[0-9]* passed' "$log" || echo valid)"
  else
    echo "FAIL $1"
    cat "$log"
    return 1
  fi
}
export -f init root

init "$1"
printf '%s\0' "$@" | xargs -0 -P 4 -I{} bash -c 'root {}'
