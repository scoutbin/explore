"""Compare explore with ripgrep and grep on the Go standard library.

usage: python3 -I scripts/bench/compare.py <explore-binary> <goroot>/src

Each command runs five times; the median wall time is reported with the size
of its stdout. Tokens are ceil(bytes / 4), the rule explore budgets with. The
explore cache is redirected to a temporary directory, never the user's cache.
"""

import os
import shutil
import statistics
import subprocess
import sys
import tempfile
import time

XP, ROOT = sys.argv[1], os.path.abspath(sys.argv[2])
HOME = tempfile.mkdtemp(prefix="explore-bench-")
ENV = dict(os.environ, HOME=HOME, XDG_CACHE_HOME=os.path.join(HOME, "cache"))
RUNS = 5


def run(cmd):
    start = time.perf_counter()
    p = subprocess.run(cmd, cwd=ROOT, env=ENV, capture_output=True)
    return (time.perf_counter() - start) * 1000, p


def row(label, ms, p):
    out = p.stdout
    tokens = (len(out) + 3) // 4
    print(f"| {label} | {ms:,.0f} | {out.count(10)} | {tokens:,} | {p.returncode} |")


def bench(label, cmd):
    times, p = [], None
    for _ in range(RUNS):
        ms, p = run(cmd)
        times.append(ms)
    row(label, statistics.median(times), p)


def xp(command, *args):
    return [XP, command, "--root", ROOT, *args]


QUERIES = [
    ("Definition of ParseDuration", [
        ("`rg ParseDuration`", ["rg", "-n", "ParseDuration"]),
        ("`rg 'func ParseDuration'`", ["rg", "-n", "func ParseDuration"]),
        ("`grep -rn ParseDuration`", ["/usr/bin/grep", "-rn", "ParseDuration", "."]),
        ("`explore find ParseDuration` (warm)", xp("find", "ParseDuration")),
        ("`explore find ParseDuration --no-cache`", xp("find", "ParseDuration", "--no-cache")),
    ]),
    ("Concept: read deadline", [
        ("`rg -i 'read.?deadline'`", ["rg", "-n", "-i", "read.?deadline"]),
        ("`explore find 'read deadline'`", xp("find", "read deadline")),
    ]),
    ("Literal: connection reset by peer", [
        ("`rg`", ["rg", "-n", "connection reset by peer"]),
        ("`grep -rn`", ["/usr/bin/grep", "-rn", "connection reset by peer", "."]),
        ("`explore find --text`", xp("find", "--text", "connection reset by peer")),
    ]),
    ("Usages of ParseDuration", [
        ("`rg -w ParseDuration`", ["rg", "-n", "-w", "ParseDuration"]),
        ("`explore refs ParseDuration`", xp("refs", "ParseDuration")),
    ]),
    ("Contents of net/http/server.go", [
        ("`cat`", ["cat", "net/http/server.go"]),
        ("`rg '^func '`", ["rg", "-n", "^func ", "net/http/server.go"]),
        ("`explore outline`", xp("outline", "net/http/server.go")),
    ]),
]


def main():
    files = sum(len(f) for _, _, f in os.walk(ROOT))
    print(f"{files} files under {ROOT}\n")
    print("| Command | Median ms | Lines | Tokens | Exit |")
    print("| --- | --: | --: | --: | --: |")
    ms, p = run(xp("find", "ParseDuration"))
    row("`explore find ParseDuration` (cold, fills the cache)", ms, p)
    for title, commands in QUERIES:
        print(f"| **{title}** | | | | |")
        for label, cmd in commands:
            bench(label, cmd)


try:
    main()
finally:
    shutil.rmtree(HOME, ignore_errors=True)
