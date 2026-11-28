#!/usr/bin/env bash
# Sample script.
set -euo pipefail

source ./lib/common.sh
. "$ROOT/env.sh"
source lib/extra.sh --quiet

# MAX caps the retries.
readonly MAX=8
declare -r NAME=sample
declare -x FLAG=1
export PATH="$PATH:/opt/bin"
counter=0
local_dir=$(pwd)

# log prints a line with a prefix.
log() {
  echo "[$NAME] $*"
}

function build {
  log "building"
  make -j4 | tee build.log
  counter=$((counter + 1))
  local result=ok
}

# clean removes the artifacts.
clean() (
  rmdir dist
)

function deploy() {
  if build; then
    helper --target prod
  fi
}

if [ "${1:-}" = deploy ]; then
  deploy
  after=done
fi
