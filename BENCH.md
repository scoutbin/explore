# Benchmark: explore, ripgrep and grep

ripgrep matches text faster than explore does. explore is built for something else: answering a question within a token budget, in a form an agent can act on. This report measures both sides of that trade, wall time and output size in tokens, on a large repository and a small one.

## Setup

|            |                                                                                                                           |
| ---------- | ------------------------------------------------------------------------------------------------------------------------- |
| Commit     | `2047847`                                                                                                                 |
| Machine    | Apple M1 Pro, 8 cores, 16 GB, macOS 27.0.1, Go 1.27.4                                                                     |
| Large repo | Go standard library source (`$GOROOT/src`), 12,032 files, 157 MB                                                          |
| Small repo | scoutbin spine at `7536648`, 160 files, under 1 MB                                                                        |
| Tools      | ripgrep 16.0.0, `/usr/bin/grep` (BSD), explore built with `CGO_ENABLED=0`                                                 |
| Method     | Five runs per command. The tables show the median. Tokens are ceil(bytes / 4), the same rule explore uses for its budget. |
| Script     | [scripts/bench/compare.py](scripts/bench/compare.py), query sets `stdlib` and `spine`                                     |

The machine was not idle. The load average was 8 to 15, with an editor and the Microsoft Defender real-time scanner running. Both slow every tool, and tools that make many file system calls the most. Treat absolute times as an upper bound; the percentages between tools are more reliable.

Percentages compare explore with the closest ripgrep command. A negative number means explore is faster or smaller.

## Go standard library

| Command                                             | Median ms | Lines | Tokens |
| --------------------------------------------------- | --------: | ----: | -----: |
| `explore find ParseDuration` (cold cache, fills it) |     6,867 |    22 |    463 |
| **Definition of ParseDuration**                     |           |       |        |
| `rg ParseDuration`                                  |       741 |    56 |  1,070 |
| `rg 'func ParseDuration'`                           |       686 |     2 |     45 |
| `grep -rn ParseDuration`                            |     2,887 |    56 |  1,098 |
| `explore find ParseDuration` (warm cache)           |     1,212 |    22 |    463 |
| `explore find ParseDuration --no-cache`             |     6,526 |    22 |    466 |
| **Concept: "read deadline"**                        |           |       |        |
| `rg -i 'read.?deadline'`                            |     1,125 |   255 |  5,225 |
| `explore find 'read deadline'`                      |     1,580 |    22 |    444 |
| **Literal: "connection reset by peer"**             |           |       |        |
| `rg`                                                |       691 |    73 |  1,689 |
| `grep -rn`                                          |     3,522 |    73 |  1,725 |
| `explore find --text`                               |     1,056 |    82 |    909 |
| **Usages of ParseDuration**                         |           |       |        |
| `rg -w ParseDuration`                               |       766 |    48 |    931 |
| `explore refs ParseDuration`                        |       989 |    36 |    935 |
| **Contents of net/http/server.go**                  |           |       |        |
| `cat`                                               |         5 | 4,319 | 35,122 |
| `rg '^func '`                                       |         7 |   162 |  2,441 |
| `explore outline`                                   |        17 |   116 |  1,500 |

| Question                | Compared with      |  Time | Tokens |
| ----------------------- | ------------------ | ----: | -----: |
| Definition, warm cache  | `rg ParseDuration` |  +64% |   -57% |
| Definition, warm cache  | `grep -rn`         |  -58% |   -58% |
| Concept "read deadline" | `rg -i`            |  +40% |   -92% |
| Literal string          | `rg`               |  +53% |   -46% |
| Literal string          | `grep -rn`         |  -70% |   -47% |
| Usages                  | `rg -w`            |  +29% |    +0% |
| Outline of a file       | `rg '^func '`      | +143% |   -39% |
| Outline of a file       | `cat`              | +240% |   -96% |

All commands exited 0.

## Spine

| Command                                              | Median ms | Lines | Tokens |
| ---------------------------------------------------- | --------: | ----: | -----: |
| `explore find RunWithDefault` (cold cache, fills it) |       403 |    22 |    349 |
| **Definition of RunWithDefault**                     |           |       |        |
| `rg RunWithDefault`                                  |        11 |     5 |    105 |
| `rg 'func RunWithDefault'`                           |        12 |     1 |     27 |
| `grep -rn RunWithDefault`                            |       113 |     5 |    107 |
| `explore find RunWithDefault` (warm cache)           |        38 |    22 |    349 |
| `explore find RunWithDefault --no-cache`             |       279 |    22 |    351 |
| **Concept: "usage error"**                           |           |       |        |
| `rg -i 'usage.?err'`                                 |        12 |    43 |    936 |
| `explore find 'usage error'`                         |        43 |    22 |    375 |
| **Literal: "unknown flag"**                          |           |       |        |
| `rg`                                                 |        11 |     7 |    228 |
| `grep -rn`                                           |       107 |     7 |    231 |
| `explore find --text`                                |        28 |    27 |    476 |
| **Usages of usageErr**                               |           |       |        |
| `rg -w usageErr`                                     |        11 |     9 |    215 |
| `explore refs usageErr`                              |        29 |     9 |    256 |
| **Contents of internal/devcmd/devcmd.go**            |           |       |        |
| `cat`                                                |         5 |   447 |  3,705 |
| `rg '^func '`                                        |         7 |    15 |    205 |
| `explore outline`                                    |        16 |    21 |    311 |

| Question               | Compared with       |  Time | Tokens |
| ---------------------- | ------------------- | ----: | -----: |
| Definition, warm cache | `rg RunWithDefault` | +245% |  +232% |
| Definition, warm cache | `grep -rn`          |  -66% |  +226% |
| Concept "usage error"  | `rg -i`             | +258% |   -60% |
| Literal string         | `rg`                | +155% |  +109% |
| Usages                 | `rg -w`             | +164% |   +19% |
| Outline of a file      | `rg '^func '`       | +129% |   +52% |
| Outline of a file      | `cat`               | +220% |   -92% |

All commands exited 0.

## Speed

On the standard library, explore with a warm cache is 29-64% slower than ripgrep and 58-70% faster than BSD grep. On spine every warm call takes under 45 ms. ripgrep is faster in relative terms, but an agent does not notice a difference of tens of milliseconds.

- **The cache pays off.** A warm `find` takes 81% less time than `--no-cache` on the standard library (1.2 s against 6.5 s) and 86% less on spine (38 ms against 279 ms). A cold call costs little more than `--no-cache`, because it parses only the files that hold a query word.
- **Specification targets.** The target for `find` and `refs` on 10,000 files is under 2 s cold and under 1 s warm. Warm `refs` (989 ms) meets it, and warm `find` (1.2 s) is close. Cold `find` (6.9 s) misses it.
- **What remains.** A warm call still walks the whole tree and scans the raw bytes of every file for the query words. That scan is what separates explore from ripgrep on a large repository, and an index of words per file would remove it.
- **A single file is fast.** `outline` takes 16-17 ms in both repositories, within the 100 ms warm target.

## Output size

An agent pays for every token it reads, and for every extra call it needs when the first answer is too long or too vague. On the standard library explore's answer is 39-96% smaller for every question except usages, where it is the same size and holds only code. On spine it is smaller only for the concept query and the whole-file contents.

The reason is that explore returns a page of up to about 20 ranked results. When the repository holds only a few matches, as with `RunWithDefault` (5 lines in ripgrep), the page fills with related definitions and the answer is larger than a plain match list. explore's advantage grows with the number of matches.

## When explore is the better tool

- **The agent does not know the exact spelling.** `find 'read deadline'` matches `readDeadline`, `SetReadDeadline` and `read_deadline` through identifier splitting and stemming. The closest regex returned 255 lines of definitions, calls and comments mixed together, 12 times the tokens of explore's 22 lines.
- **The agent wants definitions, not mentions.** `rg ParseDuration` mixes the definition with calls, tests and comments. `rg 'func ParseDuration'` is precise, but only if the agent already knows the language's declaration syntax. explore ranks definitions first, for every built-in language.
- **The output has to fit a context window.** explore never prints more than its budget. When there are more results, it prints an `explore ...` command that fetches the next page. ripgrep's output grows with the repository.
- **References should be code, not text.** `refs` counts only sites the grammar marks as references, so comments and strings are excluded. Code comes before tests, and each site names the function it sits in.
- **Hidden files must stay hidden.** explore never searches `.env` files, keys or credentials, and treats them exactly like missing paths (SPEC.md section 9). ripgrep searches them unless they are ignored.
- **Results need to be reproducible.** The same input gives byte-identical output, and every ref can be passed straight to `explore show`.

## When grep or ripgrep is the better tool

- A small repository with a known exact name or literal. ripgrep's answer is smaller there, as the spine results show.
- Any search where raw speed matters more than output size on a large repository.
- Exact patterns the caller already knows, such as `rg 'func ParseDuration'` (45 tokens).
- Shell pipelines and exhaustive listings, where complete output is the goal and a budget gets in the way.
- Files explore does not search: ignored paths, dependencies and hidden files.

## Ranking issue seen in this run

`find 'read deadline'` ranks internal struct fields (`connHalf.readDeadline`, `pipe.readDeadline`) above the public method `SetReadDeadline`. The fields match both words as a whole name, while the method name has an extra word.
