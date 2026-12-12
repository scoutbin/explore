"""Compare explore with ripgrep, git grep and grep on a repository.

usage: python3 -I scripts/bench/compare.py <explore-binary> <root> [stdlib|spine]

The last argument picks the query set: stdlib for <goroot>/src (the default),
spine for the scoutbin spine repository.

Each command runs five times; the median wall time is reported with the size
of its stdout. Tokens are ceil(bytes / 4), the rule explore budgets with. The
explore cache is redirected to a temporary directory, never the user's cache.
git grep searches the tracked files of a git work tree, and every file with
--no-index elsewhere.
"""

import os
import shutil
import statistics
import subprocess
import sys
import tempfile
import time

XP, ROOT = sys.argv[1], os.path.abspath(sys.argv[2])
SET = sys.argv[3] if len(sys.argv) > 3 else "stdlib"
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


def in_work_tree():
    p = subprocess.run(["git", "-C", ROOT, "rev-parse", "--is-inside-work-tree"], capture_output=True, text=True)
    return p.stdout.strip() == "true"


GIT_GREP = ["git", "grep", "-n"] if in_work_tree() else ["git", "grep", "--no-index", "-n"]


def gg(*args):
    return [*GIT_GREP, *args]


STDLIB = [
    ("Definition of ParseDuration", [
        ("`rg ParseDuration`", ["rg", "-n", "ParseDuration"]),
        ("`rg 'func ParseDuration'`", ["rg", "-n", "func ParseDuration"]),
        ("`git grep ParseDuration`", gg("ParseDuration")),
        ("`grep -rn ParseDuration`", ["/usr/bin/grep", "-rn", "ParseDuration", "."]),
        ("`explore find ParseDuration` (warm)", xp("find", "ParseDuration")),
        ("`explore find ParseDuration --no-cache`", xp("find", "ParseDuration", "--no-cache")),
    ]),
    ("Concept: read deadline", [
        ("`rg -i 'read.?deadline'`", ["rg", "-n", "-i", "read.?deadline"]),
        ("`git grep -iE 'read.?deadline'`", gg("-i", "-E", "read.?deadline")),
        ("`explore find 'read deadline'`", xp("find", "read deadline")),
    ]),
    ("Literal: connection reset by peer", [
        ("`rg`", ["rg", "-n", "connection reset by peer"]),
        ("`git grep`", gg("connection reset by peer")),
        ("`grep -rn`", ["/usr/bin/grep", "-rn", "connection reset by peer", "."]),
        ("`explore find --text`", xp("find", "--text", "connection reset by peer")),
    ]),
    ("Usages of ParseDuration", [
        ("`rg -w ParseDuration`", ["rg", "-n", "-w", "ParseDuration"]),
        ("`git grep -w ParseDuration`", gg("-w", "ParseDuration")),
        ("`explore refs ParseDuration`", xp("refs", "ParseDuration")),
    ]),
    ("Contents of net/http/server.go", [
        ("`cat`", ["cat", "net/http/server.go"]),
        ("`rg '^func '`", ["rg", "-n", "^func ", "net/http/server.go"]),
        ("`explore outline`", xp("outline", "net/http/server.go")),
    ]),
]

SPINE = [
    ("Definition of RunWithDefault", [
        ("`rg RunWithDefault`", ["rg", "-n", "RunWithDefault"]),
        ("`rg 'func RunWithDefault'`", ["rg", "-n", "func RunWithDefault"]),
        ("`git grep RunWithDefault`", gg("RunWithDefault")),
        ("`grep -rn RunWithDefault`", ["/usr/bin/grep", "-rn", "RunWithDefault", "."]),
        ("`explore find RunWithDefault` (warm)", xp("find", "RunWithDefault")),
        ("`explore find RunWithDefault --no-cache`", xp("find", "RunWithDefault", "--no-cache")),
    ]),
    ("Concept: usage error", [
        ("`rg -i 'usage.?err'`", ["rg", "-n", "-i", "usage.?err"]),
        ("`git grep -iE 'usage.?err'`", gg("-i", "-E", "usage.?err")),
        ("`explore find 'usage error'`", xp("find", "usage error")),
    ]),
    ("Literal: unknown flag", [
        ("`rg`", ["rg", "-n", "unknown flag"]),
        ("`git grep`", gg("unknown flag")),
        ("`grep -rn`", ["/usr/bin/grep", "-rn", "unknown flag", "."]),
        ("`explore find --text`", xp("find", "--text", "unknown flag")),
    ]),
    ("Usages of usageErr", [
        ("`rg -w usageErr`", ["rg", "-n", "-w", "usageErr"]),
        ("`git grep -w usageErr`", gg("-w", "usageErr")),
        ("`explore refs usageErr`", xp("refs", "usageErr")),
    ]),
    ("Contents of internal/devcmd/devcmd.go", [
        ("`cat`", ["cat", "internal/devcmd/devcmd.go"]),
        ("`rg '^func '`", ["rg", "-n", "^func ", "internal/devcmd/devcmd.go"]),
        ("`explore outline`", xp("outline", "internal/devcmd/devcmd.go")),
    ]),
]

SETS = {"stdlib": (STDLIB, ("find", "ParseDuration")), "spine": (SPINE, ("find", "RunWithDefault"))}


def main():
    files = sum(len(f) for _, _, f in os.walk(ROOT))
    print(f"{files} files under {ROOT}\n")
    print("| Command | Median ms | Lines | Tokens | Exit |")
    print("| --- | --: | --: | --: | --: |")
    queries, cold = SETS[SET]
    ms, p = run(xp(*cold))
    row(f"`explore {' '.join(cold)}` (cold, fills the cache)", ms, p)
    for title, commands in queries:
        print(f"| **{title}** | | | | |")
        for label, cmd in commands:
            bench(label, cmd)


try:
    main()
finally:
    shutil.rmtree(HOME, ignore_errors=True)
