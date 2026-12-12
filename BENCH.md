# Benchmark: explore, ripgrep, git grep and grep

ripgrep matches text faster than explore does. explore is built for something else: answering a question within a token budget, in a form an agent can act on. This report measures both sides of that trade, wall time and output size in tokens, on a large repository and a small one.

## Setup

|            |                                                                                                                                                    |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| Commit     | `059d201`                                                                                                                                          |
| Machine    | Apple M1 Pro, 8 cores, 16 GB, macOS 27.0.1, Go 1.27.5                                                                                              |
| Large repo | Go standard library source (`$GOROOT/src`), 12,064 files                                                                                           |
| Small repo | scoutbin spine at `b2107a4`, 134 files                                                                                                             |
| Tools      | ripgrep 16.0.0, git 2.54.0, `/usr/bin/grep` (BSD), explore built with `CGO_ENABLED=0`                                                              |
| Method     | Five runs per command. The tables show the median. The cold call runs once. Tokens are ceil(bytes / 4), the same rule explore uses for its budget. |
| Script     | [scripts/bench/compare.py](scripts/bench/compare.py), query sets `stdlib` and `spine`                                                              |

The machine was not idle. The load average was 6 to 11, with an editor and the Microsoft Defender real-time scanner running. Both slow every tool, and tools that make many file system calls the most. Treat absolute times as an upper bound; the percentages between tools are more reliable.

`$GOROOT/src` is not a git work tree, so git grep runs there with `--no-index` and searches every file. In spine it searches the tracked files.

Percentages compare explore with the other tool. A negative number means explore is faster or smaller.

## Go standard library

| Command                                             | Median ms | Lines | Tokens |
| --------------------------------------------------- | --------: | ----: | -----: |
| `explore find ParseDuration` (cold cache, fills it) |    12,970 |    20 |    410 |
| **Definition of ParseDuration**                     |           |       |        |
| `rg ParseDuration`                                  |       885 |    56 |  1,070 |
| `rg 'func ParseDuration'`                           |       811 |     2 |     45 |
| `git grep ParseDuration`                            |     1,082 |    56 |  1,070 |
| `grep -rn ParseDuration`                            |     3,888 |    56 |  1,098 |
| `explore find ParseDuration` (warm cache)           |       693 |    20 |    410 |
| `explore find ParseDuration --no-cache`             |     7,241 |    20 |    410 |
| **Concept: "read deadline"**                        |           |       |        |
| `rg -i 'read.?deadline'`                            |       841 |   255 |  5,225 |
| `git grep -iE 'read.?deadline'`                     |     1,788 |   255 |  5,225 |
| `explore find 'read deadline'`                      |     1,653 |    20 |    391 |
| **Literal: "connection reset by peer"**             |           |       |        |
| `rg`                                                |       885 |    73 |  1,689 |
| `git grep`                                          |     1,040 |    73 |  1,689 |
| `grep -rn`                                          |     4,545 |    73 |  1,725 |
| `explore find --text`                               |       264 |    80 |    851 |
| **Usages of ParseDuration**                         |           |       |        |
| `rg -w ParseDuration`                               |       907 |    48 |    931 |
| `git grep -w ParseDuration`                         |     1,063 |    48 |    931 |
| `explore refs ParseDuration`                        |       433 |    35 |    901 |
| **Contents of net/http/server.go**                  |           |       |        |
| `cat`                                               |         8 | 4,319 | 35,122 |
| `rg '^func '`                                       |         10 |   162 |  2,441 |
| `explore outline`                                   |        30 |   117 |  1,500 |

The cold call is a single run and the first of the series. Another run of the same build at a similar load took 7.1 s cold, so treat 13 s as an outlier rather than the typical cold cost.

| Question                | Compared with      |  Time | Tokens |
| ----------------------- | ------------------ | ----: | -----: |
| Definition, warm cache  | `rg ParseDuration` |  -22% |   -62% |
| Definition, warm cache  | `git grep`         |  -36% |   -62% |
| Definition, warm cache  | `grep -rn`         |  -82% |   -63% |
| Concept "read deadline" | `rg -i`            |  +97% |   -93% |
| Concept "read deadline" | `git grep -iE`     |   -8% |   -93% |
| Literal string          | `rg`               |  -70% |   -50% |
| Literal string          | `git grep`         |  -75% |   -50% |
| Literal string          | `grep -rn`         |  -94% |   -51% |
| Usages                  | `rg -w`            |  -52% |    -3% |
| Usages                  | `git grep -w`      |  -59% |    -3% |
| Outline of a file       | `rg '^func '`      | +200% |   -39% |
| Outline of a file       | `cat`              | +275% |   -96% |

All commands exited 0.

## Spine

| Command                                              | Median ms | Lines | Tokens |
| ---------------------------------------------------- | --------: | ----: | -----: |
| `explore find RunWithDefault` (cold cache, fills it) |       767 |    20 |    303 |
| **Definition of RunWithDefault**                     |           |       |        |
| `rg RunWithDefault`                                  |        11 |     5 |    105 |
| `rg 'func RunWithDefault'`                           |        11 |     1 |     27 |
| `git grep RunWithDefault`                            |        23 |     5 |    105 |
| `grep -rn RunWithDefault`                            |        14 |     5 |    107 |
| `explore find RunWithDefault` (warm cache)           |        45 |    20 |    303 |
| `explore find RunWithDefault --no-cache`             |       439 |    20 |    303 |
| **Concept: "usage error"**                           |           |       |        |
| `rg -i 'usage.?err'`                                 |        11 |    43 |    936 |
| `git grep -iE 'usage.?err'`                          |        21 |    43 |    936 |
| `explore find 'usage error'`                         |        35 |    20 |    328 |
| **Literal: "unknown flag"**                          |           |       |        |
| `rg`                                                 |        11 |     7 |    228 |
| `git grep`                                           |        16 |     7 |    228 |
| `grep -rn`                                           |        15 |     7 |    231 |
| `explore find --text`                                |        24 |    26 |    454 |
| **Usages of usageErr**                               |           |       |        |
| `rg -w usageErr`                                     |        10 |     9 |    215 |
| `git grep -w usageErr`                               |        18 |     9 |    215 |
| `explore refs usageErr`                              |        24 |     8 |    234 |
| **Contents of internal/devcmd/devcmd.go**            |           |       |        |
| `cat`                                                |         4 |   450 |  3,741 |
| `rg '^func '`                                        |         6 |    15 |    205 |
| `explore outline`                                    |        16 |    21 |    311 |

| Question               | Compared with       |  Time | Tokens |
| ---------------------- | ------------------- | ----: | -----: |
| Definition, warm cache | `rg RunWithDefault` | +309% |  +189% |
| Definition, warm cache | `git grep`          |  +96% |  +189% |
| Definition, warm cache | `grep -rn`          | +221% |  +183% |
| Concept "usage error"  | `rg -i`             | +218% |   -65% |
| Concept "usage error"  | `git grep -iE`      |  +67% |   -65% |
| Literal string         | `rg`                | +118% |   +99% |
| Literal string         | `git grep`          |  +50% |   +99% |
| Literal string         | `grep -rn`          |  +60% |   +97% |
| Usages                 | `rg -w`             | +140% |    +9% |
| Usages                 | `git grep -w`       |  +33% |    +9% |
| Outline of a file      | `rg '^func '`       | +167% |   +52% |
| Outline of a file      | `cat`               | +300% |   -92% |

All commands exited 0.

## Speed

On the standard library, explore with a warm cache is faster than ripgrep for a definition, a literal string and usages (22-70%), and faster than git grep for every search. Only the concept query is slower than ripgrep, by 97%. On spine every warm call takes under 50 ms. ripgrep is faster there in relative terms, but an agent does not notice a difference of tens of milliseconds.

- **The summary index skips most files.** For each file, the cache keeps a summary of the character trigrams it holds. A warm search reads only the files whose summary can hold the query rather than the raw bytes of the whole tree.
- **git grep sits between ripgrep and BSD grep.** On the standard library, where it runs with `--no-index`, git grep is 17-113% slower than ripgrep. Its output is identical to ripgrep's, so explore's token savings hold against both.
- **The cache pays off.** A warm `find` takes 90% less time than `--no-cache` on the standard library (0.7 s against 7.2 s) and 90% less on spine (45 ms against 439 ms). A cold call parses only the files that hold a query word.
- **Specification targets.** The target for `find` and `refs` on 10,000 files is under 2 s cold and under 1 s warm. Warm `find` (0.7 s) and warm `refs` (0.4 s) meet the warm target. Cold `find` misses the cold target.
- **A single file is fast.** `outline` takes 16-30 ms in both repositories, within the 100 ms warm target.

## Output size

An agent pays for every token it reads, and for every extra call it needs when the first answer is too long or too vague. On the standard library explore's answer is 39-96% smaller for every question except usages, where it is about the same size (3% smaller) and holds only code. On spine it is smaller only for the concept query and the whole-file contents.

The reason is that explore returns a page of up to about 20 ranked results. When the repository holds only a few matches, as with `RunWithDefault` (5 lines in ripgrep), the page fills with related definitions and the answer is larger than a plain match list. explore's advantage grows with the number of matches.

## When explore is the better tool

- **The agent does not know the exact spelling.** `find 'read deadline'` matches `readDeadline`, `SetReadDeadline` and `read_deadline` through identifier splitting and stemming. The closest regex returned 255 lines of definitions, calls and comments mixed together, 13 times the tokens of explore's 20 lines.
- **The agent wants definitions, not mentions.** `rg ParseDuration` mixes the definition with calls, tests and comments. `rg 'func ParseDuration'` is precise, but only if the agent already knows the language's declaration syntax. explore ranks definitions first, for every built-in language.
- **The output has to fit a context window.** explore never prints more than its budget. When there are more results, it prints an `explore ...` command that fetches the next page. ripgrep's output grows with the repository.
- **References should be code, not text.** `refs` counts only sites the grammar marks as references, so comments and strings are excluded. Code comes before tests, and each site names the function it sits in.
- **Hidden files must stay hidden.** explore never searches `.env` files, keys or credentials, and treats them exactly like missing paths (SPEC.md section 9). ripgrep searches them unless they are ignored.
- **Results need to be reproducible.** The same input gives byte-identical output, and every ref can be passed straight to `explore show`.

## When grep, git grep or ripgrep is the better tool

- A small repository with a known exact name or literal. ripgrep's and git grep's answers are smaller there, as the spine results show.
- Any search where raw speed matters more than output size on a large repository.
- Exact patterns the caller already knows, such as `rg 'func ParseDuration'` (45 tokens).
- Shell pipelines and exhaustive listings, where complete output is the goal and a budget gets in the way.
- Files explore does not search: ignored paths, dependencies and hidden files.

## Ranking issue seen in this run

`find 'read deadline'` ranks internal struct fields (`connHalf.readDeadline`, `pipe.readDeadline`) above the public method `SetReadDeadline`. The fields match both words as a whole name, while the method name has an extra word.
