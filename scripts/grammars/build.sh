#!/usr/bin/env bash
# Builds the grammar modules in the pinned toolchain container into .build/ and checks
# them against grammars.lock and the committed files under internal/lang/.
#   build.sh            build and verify
#   build.sh --update   build, copy the shipped files into internal/lang/ and rewrite the hashes in the lock
#   build.sh oracle     rewrite the expected captures under test/testdata/oracle/
set -euo pipefail
cd "$(dirname "$0")/../.."

engine=${CONTAINER_ENGINE:-docker}
image=explore-grammars
dir=scripts/grammars
out=.build
oracle=test/testdata/oracle
# Packages whose tags.scm is written by hand and is not taken from the upstream grammar.
own=(golang python typescript javascript rust java csharp bash)

is_own() {
  local pkg
  for pkg in "${own[@]}"; do
    [ "$1" = "./$pkg/tags.scm" ] && return 0
  done
  return 1
}

"$engine" build --quiet --file "$dir/Containerfile" --tag "$image" "$dir" > /dev/null
run=("$engine" run --rm --user "$(id -u):$(id -g)" --volume "$PWD/$dir:/src:ro")

if [ "${1:-}" = oracle ]; then
  "${run[@]}" --volume "$PWD/$oracle:/oracle" "$image" oracle
  exit
fi

rm -rf "$out"
mkdir -p "$out"
"${run[@]}" --volume "$PWD/$out:/out" "$image" build

next=$(mktemp)
trap 'rm -f "$next"' EXIT
awk -v sums="$out/hashes" '
  BEGIN { while ((getline line < sums) > 0) { split(line, f, " "); hash[f[1]] = f[2] } }
  $1 == "core" { print $1, hash["core"]; next }
  $1 == "tool" || $1 == "tags-base" || $1 ~ /^#/ || !NF { print; next }
  { print $1, $2, $3, $4, hash[$1] }
' "$dir/grammars.lock" > "$next"

if [ "${1:-}" = --update ]; then
  cp "$next" "$dir/grammars.lock"
  while read -r file; do
    is_own "$file" || cp "$out/lang/$file" "internal/lang/$file"
  done < <(cd "$out/lang" && find . -type f)
else
  diff -u "$dir/grammars.lock" "$next"
  while read -r file; do
    is_own "$file" || cmp "$out/lang/$file" "internal/lang/$file"
  done < <(cd "$out/lang" && find . -type f)
fi
