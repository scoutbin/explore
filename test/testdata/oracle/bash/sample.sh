#!/usr/bin/env bash
# Deploy helper used by the release pipeline.
set -euo pipefail

readonly VERSION="1.2.3"
declare -a TARGETS=(alpha beta "gamma delta")

log() {
  local level=$1
  shift
  printf '[%s] %s\n' "$level" "$*" >&2
}

function usage {
  cat <<EOF
Usage: ${0##*/} [-v] <target>
Deploys version ${VERSION} to the target.
EOF
}

die() {
  log error "$@"
  exit 1
}

check_target() {
  local target=$1 t
  for t in "${TARGETS[@]}"; do
    [[ $t == "$target" ]] && return 0
  done
  return 1
}

build() {
  local out
  out=$(mktemp -d)
  trap 'rm -rf "$out"' RETURN
  tar -C "$out" -xzf <(curl -fsSL "https://example.invalid/pkg-${VERSION}.tgz") || die "download failed"
  while IFS= read -r line; do
    case $line in
      *.conf) cp "$out/$line" /etc/app/ ;;
      \#*) continue ;;
      *) log info "skipping $line" ;;
    esac
  done < <(ls "$out")
}

main() {
  if [[ $# -lt 1 ]]; then
    usage
    exit 2
  fi
  check_target "$1" || die "unknown target: $1"
  build
  log info "deployed $1"
}

main "$@"
