# Benchmark: explore, ripgrep and grep

ripgrep is much faster than explore at matching text, and nothing in this report changes that. explore is built to answer a question within a token budget, in a form an agent can act on. This report measures both sides of that trade: wall time, and output size in tokens.

## Setup

|            |                                                                                                                           |
| ---------- | ------------------------------------------------------------------------------------------------------------------------- |
| Commit     | `f855ab9`                                                                                                                 |
| Machine    | Apple M1 Pro, 8 cores, 16 GB, macOS 27.0.1, Go 1.27.4                                                                     |
| Repository | Go standard library source (`$GOROOT/src`), 12,032 files, 157 MB                                                          |
| Tools      | ripgrep 16.0.0, `/usr/bin/grep` (BSD), explore built with `CGO_ENABLED=0`                                                 |
| Method     | Five runs per command. The table shows the median. Tokens are ceil(bytes / 4), the same rule explore uses for its budget. |
| Script     | [scripts/bench/compare.py](scripts/bench/compare.py)                                                                      |

Two things were running on the machine during the run: a `go test -race` run, and the Microsoft Defender real-time scanner. Both slow every tool, but they slow tools that make many file system calls the most. Treat the absolute times as an upper bound. The ratios between tools are more reliable.

## Results

| Command                                             | Median ms | Lines | Tokens |
| --------------------------------------------------- | --------: | ----: | -----: |
| `explore find ParseDuration` (cold cache, fills it) |    51,099 |    22 |    443 |
| **Definition of ParseDuration**                     |           |       |        |
| `rg ParseDuration`                                  |     2,341 |    56 |  1,070 |
| `rg 'func ParseDuration'`                           |     2,394 |     2 |     45 |
| `grep -rn ParseDuration`                            |     2,958 |    56 |  1,098 |
| `explore find ParseDuration` (warm cache)           |    27,613 |    22 |    443 |
| `explore find ParseDuration --no-cache`             |    23,042 |    22 |    446 |
| **Concept: "read deadline"**                        |           |       |        |
| `rg -i 'read.?deadline'`                            |       694 |   255 |  5,225 |
| `explore find 'read deadline'`                      |    17,104 |    22 |    437 |
| **Literal: "connection reset by peer"**             |           |       |        |
| `rg`                                                |       830 |    73 |  1,689 |
| `grep -rn`                                          |     5,015 |    73 |  1,725 |
| `explore find --text`                               |    13,351 |    82 |    909 |
| **Usages of ParseDuration**                         |           |       |        |
| `rg -w ParseDuration`                               |       820 |    48 |    931 |
| `explore refs ParseDuration`                        |    12,507 |    36 |    935 |
| **Contents of net/http/server.go**                  |           |       |        |
| `cat`                                               |         4 | 4,319 | 35,122 |
| `rg '^func '`                                       |         6 |   162 |  2,441 |
| `explore outline`                                   |        85 |   116 |  1,499 |

All commands exited 0.

## Speed

Searches across the whole repository are slow. Even explore's fastest search (`find --text`) took 13 s against 0.8 s for ripgrep, and a symbol query took 17-28 s. The specification's target for `find` and `refs` on 10,000 files is under 2 s cold and under 1 s warm, so explore misses it by a factor of 10 or more.

The cause is file system access, not parsing or matching:

- **Time spent waiting.** `explore find --text` spent 0.8 s of user CPU and 5.5 s of system CPU over 12-15 s of wall time. ripgrep spent 0.9 s of system CPU in 0.74 s. explore makes far more system calls, or makes them in sequence where ripgrep makes them in parallel, and spends the remaining time waiting.
- **The warm cache does not help.** It was slower than `--no-cache` (27.6 s against 23.0 s). Parsing is not the cost here, and checking and updating the cache adds work.
- **Likely sources, not yet profiled:**
  - The directory walk is sequential, while ripgrep walks in parallel.
  - Every open and stat goes through `os.Root`, which can resolve each path component separately.
  - A real-time scanner such as Defender inspects every file open, which multiplies the cost of each extra call.

A single file is fast. `explore outline` on a 4,300-line file takes 85 ms, within the 100 ms warm target.

## Output size

This is where explore earns its place. An agent pays for every token it reads, and for every extra call it needs when the first answer is too long or too vague.

| Question                           |                  Best grep-style answer | explore |                Ratio |
| ---------------------------------- | --------------------------------------: | ------: | -------------------: |
| Where is X defined, query as typed |                   1,070 tokens (`rg X`) |     443 |         2.4x smaller |
| Concept with several spellings     |                         5,225 (`rg -i`) |     437 |          12x smaller |
| Literal string                     |                            1,689 (`rg`) |     909 |         1.9x smaller |
| Usages of a name                   |                           931 (`rg -w`) |     935 |          about equal |
| What is in this file               | 35,122 (`cat`) or 2,441 (`rg '^func '`) |   1,499 | 23x and 1.6x smaller |

## When explore find is the better tool

- **The agent does not know the exact spelling.** `find 'read deadline'` matches `readDeadline`, `SetReadDeadline` and `read_deadline` through identifier splitting and stemming. The closest regex returned 255 lines, with definitions, calls and comments mixed together. explore returned 22 lines, made up of definitions with their kind and signature.
- **The agent wants definitions, not mentions.** `rg ParseDuration` mixes the definition with calls, tests and comments. `rg 'func ParseDuration'` is precise, but only if the agent already knows the language's declaration syntax. explore ranks definitions first, for every built-in language.
- **The output has to fit a context window.** explore never prints more than its budget. When there are more results, it prints an `explore ...` command that fetches the next page. ripgrep's output grows with the repository: one common identifier can return thousands of lines.
- **References should be code, not text.** `refs` counts only sites the grammar marks as references, so comments and strings are excluded: 9 of ripgrep's 48 lines here contain a `//` comment. Each site also names the function it sits in.
- **Hidden files must stay hidden.** explore never searches `.env` files, keys or credentials, and treats them exactly like missing paths (SPEC.md section 9). ripgrep searches them unless they are ignored.
- **Results need to be reproducible.** The same input gives byte-identical output, and every ref can be passed straight to `explore show`.

## When grep or ripgrep is the better tool

- Any search where speed matters more than output size, especially in large repositories. ripgrep is 10-25 times faster on whole-repository searches in this run.
- Exact patterns the caller already knows, such as `rg 'func ParseDuration'` (45 tokens, 2.4 s).
- Shell pipelines and exhaustive listings, where complete output is the goal and a budget gets in the way.
- Files explore does not search: ignored paths, dependencies and hidden files.

## Ranking issues seen in this run

- **Concept query.** `find 'read deadline'` ranked internal struct fields (`connHalf.readDeadline`, `pipe.readDeadline`) above the public `net.Conn` method `SetReadDeadline`.
- **Usages.** `refs ParseDuration` lists `time/example_test.go` first, because ordering by site count outranks putting code before tests.
