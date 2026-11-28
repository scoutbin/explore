"""Check where explore ranks the obvious answer to naive queries on the Go standard library.

usage: python3 -I scripts/bench/ranking.py <explore-binary> <goroot>/src

Each query runs through `explore find --json`; the expected definition is
looked for in the top ten results. A row passes when it ranks at most third.
Run by hand. The explore cache is redirected to a temporary directory, never
the user's cache.
"""

import json
import os
import shutil
import subprocess
import sys
import tempfile

XP, ROOT = sys.argv[1], os.path.abspath(sys.argv[2])
TOP, PASS = 10, 3

# query, expected paths (any of them), symbol name, symbol container ("" for none)
CASES = [
    ("http server", ["net/http/server.go"], "Server", ""),
    ("http.Server", ["net/http/server.go"], "Server", ""),
    ("sort slice", ["sort/slice.go"], "Slice", ""),
    ("sort.Slice", ["sort/slice.go"], "Slice", ""),
    ("string builder", ["strings/builder.go"], "Builder", ""),
    ("mutex lock", ["sync/mutex.go"], "Lock", "Mutex"),
    ("read file", ["os/file.go"], "ReadFile", ""),
    ("ReadFile -test", ["os/file.go"], "ReadFile", ""),
    ("os ReadFile", ["os/file.go"], "ReadFile", ""),
    ("readfile", ["os/file.go"], "ReadFile", ""),
    ("json.Unmarshal", ["encoding/json/decode.go", "encoding/json/v2_decode.go"], "Unmarshal", ""),
    ("unmarshal json", ["encoding/json/decode.go", "encoding/json/v2_decode.go"], "Unmarshal", ""),
    ("Unmarshall", ["encoding/json/decode.go", "encoding/json/v2_decode.go"], "Unmarshal", ""),
    ("url parse", ["net/url/url.go"], "Parse", ""),
    ("with timeout", ["context/context.go"], "WithTimeout", ""),
    ("base64 encode", ["encoding/base64/base64.go"], "EncodeToString", "Encoding"),
    ("kind:type server", ["net/http/server.go"], "Server", ""),
]

HOME = tempfile.mkdtemp(prefix="explore-ranking-")
ENV = dict(os.environ, HOME=HOME, XDG_CACHE_HOME=os.path.join(HOME, "cache"))


def find(query):
    cmd = [XP, "find", "--root", ROOT, "--json", "--limit", str(TOP), "--budget", "20000", query]
    p = subprocess.run(cmd, cwd=ROOT, env=ENV, capture_output=True, text=True)
    if p.returncode not in (0, 1):
        sys.exit(f"{query!r}: exit {p.returncode}: {p.stderr.strip()}")
    return json.loads(p.stdout)["results"] if p.stdout.strip() else []


def rank_of(results, paths, name, container):
    for i, r in enumerate(results, 1):
        s = r.get("symbol") or {}
        if r["path"] in paths and s.get("name") == name and s.get("container", "") == container:
            return i
    return None


try:
    find("warmup")
    print("| query | expected | rank | pass |")
    print("| --- | --- | --- | --- |")
    failed = 0
    for query, paths, name, container in CASES:
        rank = rank_of(find(query), paths, name, container)
        expected = f"{paths[0]} {container + '.' if container else ''}{name}"
        ok = rank is not None and rank <= PASS
        failed += not ok
        print(f"| `{query}` | {expected} | {rank or f'missing (top {TOP})'} | {'pass' if ok else 'FAIL'} |")
    sys.exit(1 if failed else 0)
finally:
    shutil.rmtree(HOME, ignore_errors=True)
