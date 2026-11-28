#!/usr/bin/env bash
# Runs inside the toolchain image (see Containerfile and build.sh).
#   container.sh build   writes the shipped files to /out/lang/<package>/ and their hashes to /out/hashes
#   container.sh oracle  writes expected.txt (and tags.scm without predicates) for each fixture in /oracle
set -euo pipefail
export LC_ALL=C

lock=/src/grammars.lock
clang=$TREE_SITTER_WASI_SDK_PATH/bin/clang
ts=$TREE_SITTER_SRC
work=$(mktemp -d)
cflags=(--target=wasm32-wasip1 -O2 -DNDEBUG -fno-exceptions)

# Prints "lang repo sha" for every shipped grammar in the lock.
grammars() { awk '$1 !~ /^(#|tool$|core$|tags-base$)/ && NF { print $1, $2, $3 }' "$lock"; }

# The Go package directory of a shipped language.
package() { if [ "$1" = go ]; then echo golang; else echo "$1"; fi; }

# Prints "repo sha" of the grammar whose tags.scm a language's tags.scm inherits, if any.
tags_base() { awk -v lang="$1" '$1 == "tags-base" && $2 == lang { print $3, $4 }' "$lock"; }

# The grammar directory inside its repository.
grammar_dir() { if [ "$1" = typescript ]; then echo typescript; else echo .; fi; }

fetch() {
  local lang=$1 repo=$2 sha=$3 dir=$work/$1
  git init -q "$dir"
  git -C "$dir" fetch -q --depth 1 "$repo" "$sha"
  git -C "$dir" checkout -q --detach FETCH_HEAD
  [ "$(git -C "$dir" rev-parse HEAD)" = "$sha" ]
}

# tree-sitter core with the standard library for libc-hungry scanners and without
# WASI: the vendored stdlib headers replace stdio, so no fd_* or clock imports remain.
build_objects() {
  "$clang" "${cflags[@]}" -c -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE -DTREE_SITTER_WASM_STDLIB \
    -I "$ts/crates/language/wasm/include" -I "$ts/lib/include" -I "$ts/lib/src" -I "$ts/lib/src/wasm" \
    -o "$work/lib.o" "$ts/lib/src/lib.c"
  "$clang" "${cflags[@]}" -c -I "$ts/lib/include" -o "$work/glue.o" /src/core/glue.c
}

# Side modules link against this: exported memory, growable table and stack pointer,
# the full ts_* API and the libc subset tree-sitter exposes to scanners.
build_core() {
  local flags=(-Wl,--export-table -Wl,--growable-table -Wl,--export=__stack_pointer -Wl,-z,stack-size=1048576)
  local sym
  for sym in $(grep -v -e '^;' -e '^EXPORTS' -e ' DATA' "$ts/lib/src/tree_sitter.def" | tr -d ' ') \
             $(tr -d '",' < "$ts/lib/src/wasm-stdlib/imports.txt"); do
    flags+=("-Wl,--export=$sym")
  done
  "$clang" --target=wasm32-wasip1 -mexec-model=reactor -s "${flags[@]}" \
    -o "$work/core.wasm" "$work/lib.o" "$work/glue.o"
}

# The stock side module, exactly as a plugin author would build it.
build_side() { tree-sitter build --wasm -o "$2" "$work/$1/$(grammar_dir "$1")"; }

# Prints the upstream tags.scm of a grammar, preceded by its tags-base grammar's file.
upstream_tags() {
  local repo sha
  if read -r repo sha < <(tags_base "$1"); then
    fetch "$1.base" "$repo" "$sha"
    cat "$work/$1.base/queries/tags.scm"
  fi
  cat "$work/$1/queries/tags.scm"
}

# Writes the gzip of a file reproducibly and records its hash under a lock name.
ship() {
  local name=$1 src=$2 dest=$3
  mkdir -p "$(dirname "$dest")"
  gzip -n -9 -c "$src" > "$dest"
  echo "$name $(sha256sum < "$dest" | cut -d' ' -f1)" >> /out/hashes
}

# One line per capture: name, byte range, row:col range. The CLI prints points
# only, so bytes are the byte offset of the row start plus the column, which
# tree-sitter counts in bytes.
oracle() {
  local lang=$1 sample
  sample=$(ls /oracle/"$lang"/sample.*)
  if [ -f "$work/$lang/queries/tags.scm" ]; then upstream_tags "$lang" > "/oracle/$lang/tags.scm"; fi
  # The CLI evaluates text predicates and the core does not (hosts do), so the oracle
  # query leaves them out to make both report the same raw matches.
  grep -Ev '^[[:space:]]*\(#(not-)?(eq|match|any-of)\?' "/oracle/$lang/tags.scm" > "$work/tags.scm" || true
  cp "$work/tags.scm" "/oracle/$lang/tags.scm"
  tree-sitter query --config-path "$work/config.json" -p "$work/$lang/$(grammar_dir "$lang")" \
    "/oracle/$lang/tags.scm" "$sample" |
    awk -v sample="$sample" '
      BEGIN { pos = 0; while ((getline line < sample) > 0) { start[n++] = pos; pos += length(line) + 1 } }
      match($0, /^ +capture: ([0-9]+ - )?[^,]+, start: \([0-9]+, [0-9]+\), end: \([0-9]+, [0-9]+\)/) {
        s = substr($0, RSTART, RLENGTH)
        sub(/^ +capture: ([0-9]+ - )?/, "", s)
        split(s, f, /, start: \(|\), end: \(|, |\)/)
        printf "%s %d %d %d:%d %d:%d\n", f[1], start[f[2]] + f[3], start[f[4]] + f[5], f[2], f[3], f[4], f[5]
      }' > "/oracle/$lang/expected.txt"
}

case ${1:-} in
  build)
    : > /out/hashes
    build_objects
    build_core
    ship core "$work/core.wasm" /out/lang/core/core.wasm.gz
    while read -r lang repo sha; do
      fetch "$lang" "$repo" "$sha"
      build_side "$lang" "$work/$lang.wasm"
      dest=/out/lang/$(package "$lang")
      ship "$lang" "$work/$lang.wasm" "$dest/parser.wasm.gz"
      # Grammars without an upstream tags.scm (bash) keep a hand-written one in the package.
      if [ -f "$work/$lang/queries/tags.scm" ]; then upstream_tags "$lang" > "$dest/tags.scm"; fi
    done < <(grammars)
    ;;
  oracle)
    echo '{"parser-directories": ["/var/empty"]}' > "$work/config.json"
    while read -r lang repo sha; do
      fetch "$lang" "$repo" "$sha"
      oracle "$lang"
    done < <(grammars)
    ;;
  *)
    echo "usage: container.sh build|oracle" >&2
    exit 2
    ;;
esac
