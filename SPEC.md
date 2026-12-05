# explore - product spec

Status: `draft`

## 1. Purpose and users

explore gives an agent or a developer the smallest correct context for a question about a codebase: where things are, what they look like and what uses them, with every claim pointing at `path:line`.

**Problem:** Coding agents spend most of their context window on exploration. They run broad searches, read whole files to find one function, and re-read the same files across turns. Output from `grep`, `find` and `cat` is either too large or too thin, it has no ranking, and it has no structure. The answer is buried in the dump and the window fills before the work starts.

**User:** a coding agent (Claude Code, Codex, Cursor, a custom agent loop) that calls explore as a tool. The second user is a developer in a terminal who is new to a repository.

**Job:** "When I need to understand or change part of a codebase, give me the ranked locations and the exact excerpts that matter, within a size I choose, so I can act without reading files I do not need."

Positioning: lead with "fewer tokens, same answer". explore is a precise, budgeted reader. It is not a search engine, not a language server and not an AI.

| Alternative                    | Where explore wins                                                                     | Where explore loses                                                 |
| ------------------------------ | -------------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| `grep` / `ripgrep` + `cat`     | Ranked, structured, symbol-aware, budgeted output. Excerpts end at symbol boundaries.  | ripgrep is faster for raw text search and is installed everywhere.  |
| Language servers (LSP)         | One binary for many languages, no project setup, no build, no running process.         | Exact type-aware references and definitions.                        |
| Repo-map tools (aider repomap) | Standalone CLI for any agent, deterministic, cited output.                             | Tighter integration inside their own agent.                         |
| Embedding / RAG code search    | Offline, no model, no index service, reproducible results, nothing leaves the machine. | Finds code by meaning when the query shares no words with the code. |

## 2. Core concepts

- **Configless:** explore has no config file and reads no environment variables of its own. Behaviour comes from flags on the call and from ignore files in the repository.
- **Root:** the directory explore works in (section 3). explore never reads outside the root, with one exception for git worktrees (section 3).
- **Scope:** the paths a call searches, given as `[path...]` arguments. Defaults to the whole root.
- **File set:** the files in the scope that explore considers (section 3).
- **Explicit-only paths:** paths that are searched only when the scope names them: ignored paths, dependency and build directories, nested repositories (section 3).
- **Hidden files:** files explore must never read: the built-in credential list and anything matched by `.exploreignore` (section 9). They are never opened and never appear in any output, count or suggestion.
- **Tiers:** every file in the file set is searchable. A file in a language with a grammar is **parsed**: it has symbols and references. A parsed file with syntax errors is **partial**. Every other text file (configs, YAML, SQL, Markdown, templates, languages without a grammar) is **text**: it is searched by content and shown by line, with the same refs, budget, ranking rules and safety as parsed files.
- **Symbol:** a named, located declaration such as a function, method, type, class, interface, constant or top-level variable. It has a kind, a name, a signature, a container (for example a method's type), whether it is exported, a file and a line range.
- **Grammar:** a tree-sitter parser for one language, compiled to WebAssembly, with a symbol query that says which syntax nodes are definitions and references (section 6).
- **Plugin:** a grammar and query, or a query alone, that a user installs to add or extend a language (section 7).
- **Excerpt:** a contiguous range of lines from one file, always with its ref. explore cuts excerpts at symbol boundaries where it can.
- **Budget:** a cap on output size in tokens (`--budget`). explore fills the budget in rank order and reports what it left out. It never silently truncates and never exceeds the budget: everything written to stdout counts, including the JSON envelope, whose space is reserved before results are added, except the parts of a JSON document that echo the call: `input` and the `next` command. Those depend on how the call was spelled, such as `--root`, `--no-cache` or a path, and not on what it found, so they do not count and the results that fit never depend on them. In text output the footers are on stderr and do not count for the same reason. Results are added in rank order and filling stops at the first result that does not fit, so what is left out is always a contiguous tail that `next` continues. The minimum budget is 100; a lower value is a usage error. `--all` lifts the budget and the result limit for one call: nothing is omitted, so there is no omitted footer, and `--all` with an explicit `--limit` or `--budget` is a usage error. `--offset` still applies. A budget that cannot hold the first result, or the envelope around it, is a usage error too, and its message names the smallest budget at which the same call succeeds. Tokens are estimated as the UTF-8 bytes of stdout that count divided by 4, rounded up, in both text and JSON output. The estimate is deterministic and does not match any one model's tokenizer.
- **Rank:** the order of results. It is computed only from the file set and the query, so the same input gives the same output.
- **Reference (`ref`):** `path:line` or `path:start-end`, relative to the root, always with `/` separators. Every result carries one, and every ref explore prints can be passed back to `show` unchanged. In `outline` text output a symbol line gives only its line range, and its ref is the file header above it joined with that range.

## 3. Files and paths

### Root

1. `--root <dir>` sets the root.
2. Otherwise explore walks up from the current directory to the first directory that contains `.git`, either a directory or a file (a worktree or submodule). That directory is the root.
3. Otherwise the current directory is the root, except when it is the file system root or the user's home directory. Then explore exits 2 and asks for `--root`, so a stray call never walks a whole disk. `--root ~` is allowed when meant.

When `.git` is a file, explore follows its `gitdir:` line (and `commondir` for worktrees) only to read `info/exclude`. That one file may lie outside the root. explore reads nothing else from git and never calls `git`. Global git excludes (`core.excludesFile`) are not read, because they are user configuration, not repository content.

### Path input

- Scope paths and selector paths are relative to the root, not to the current directory, so refs round-trip. Absolute paths are accepted when they resolve inside the root.
- Every path is resolved to its on-disk spelling, whatever case it was typed in, and with symlinks evaluated, and must stay inside the root. A path outside the root is a usage error (exit 2).

### File set

- explore honours `.gitignore` files at every level, `.git/info/exclude` and `.ignore`, with `!` negation and last match wins. It matches these rules itself.
- Dotfiles are included. `.git` is not.
- Files are walked in byte order of their path, so output order never depends on the file system.
- Symlinks to files inside the root are included under the link's path. Symlinked directories are not walked unless the scope names them. Symlinks that resolve outside the root are never followed. Device files, FIFOs and sockets are never read.

### Explicit-only paths

These are left out of a call unless the scope names them or a path inside them, for example `explore find --text useState node_modules/react`. A glob in `--include` does not count as naming a path, and no flag turns this off for the whole root.

- Paths matched by `.gitignore`, `.git/info/exclude` or `.ignore`.
- Dependency and build directories: `node_modules/`, `vendor/`, `dist/`, `build/`, `out/`, `target/`, `coverage/`, `.next/`, `.nuxt/`, `.venv/`, `venv/`, `__pycache__/`, `.gradle/`, `.terraform/`, `.tox/`.
- Nested repositories and submodules: any directory below the root that has its own `.git`.

### Two kinds of ignore

- `.gitignore`, `.git/info/exclude` and `.ignore` mean "not by default": the path is explicit-only. Rules combine like git's: `.git/info/exclude` first, then each directory from the root down, with `.ignore` after `.gitignore` in the same directory. The last matching rule wins.
- `.exploreignore` means "never": the path is hidden (section 9).

### File content

- **Binary:** files with a known binary extension (images, archives, fonts, compiled objects, `.wasm`) are skipped without being opened. Other files are binary if their first 8 KiB contain a NUL byte. Binary files are left out silently.
- **Encoding:** text must be UTF-8. A UTF-8 byte order mark is stripped. A file that is not valid UTF-8, including UTF-16, is skipped and counted in coverage as `encoding`.
- **Lines:** lines end at LF. A CR before LF is removed. A lone CR is not a line break. Lines are numbered from 1, ranges are inclusive, and a last line without a trailing newline still counts. Refs have no columns.
- **Size:** files over 1 MiB are skipped and counted as `size`.
- **Long lines:** a file with a line over 4 KiB (typically minified code) is skipped for search and parsing and counted as `long-lines`. An explicit `show` selector still shows it, with each line cut at 1 KiB and marked.
- **Count:** a walk stops after 200,000 files and coverage reports `truncated`.
- **Names:** paths are printed as stored on disk, with control characters escaped like content.

## 4. CLI

Each command does one job and answers one question.

`xp` is a short alias for `explore`, installed by spine's installers next to the main command. It behaves identically. Output never depends on the name used to call it: commands that explore prints, such as continuation footers and fold markers, always start with `explore`, so output stays byte-identical and the printed commands work wherever explore is installed.

| Command                             | Question it answers                  | Default budget | Output                                                                                                                                                                                                                                    |
| ----------------------------------- | ------------------------------------ | -------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `explore map [path...]`             | "What is this codebase?"             | 1,500          | Languages, manifests, entry points, build files, test layout, a tree and top files                                                                                                                                                        |
| `explore find <query> [path...]`    | "Where is X?"                        | 1,000          | Ranked refs with a one-line preview, from symbols, paths and content in every tier                                                                                                                                                        |
| `explore outline <path>`            | "What is in this file or directory?" | 1,500          | Symbols with kind and line range. No bodies                                                                                                                                                                                               |
| `explore show <selector>...`        | "Show me X."                         | 2,000          | The excerpt for each selector, folded to fit the budget (section 5)                                                                                                                                                                       |
| `explore refs <symbol> [path...]`   | "What uses X?"                       | 1,000          | Ranked usage sites of a name, grouped by file, with the enclosing symbol of each site                                                                                                                                                     |
| `explore similar <query> [path...]` | "What else is built like X?"         | 1,000          | Functions of the same code structure as a snippet or a symbol, whatever their names, with a similarity percentage                                                                                                                         |
| `explore plugin <sub>`              | "Add or check a language."           | -              | Plugin management (section 7)                                                                                                                                                                                                             |
| `explore cache [sub]`               | "Warm the cache. How big is it?"     | -              | Without `sub`, parses the files of the root that a cached command would parse and stores the results (section 10). `info` prints the cache path, size and entry counts and whether the permission check passes. `clear` deletes the cache |

### Flags

| Flag                            | Commands                                         | Default                  | Purpose                                              |
| ------------------------------- | ------------------------------------------------ | ------------------------ | ---------------------------------------------------- |
| `--budget <tokens>`             | all except `plugin`, `cache`                     | per command, table above | Output cap                                           |
| `--all`                         | all except `plugin`, `cache`                     | off                      | No result limit and no budget                        |
| `--root <dir>`                  | all except `plugin`, `cache info`, `cache clear` | detected (section 3)     | Root directory                                       |
| `--lang <name>`                 | `map`, `find`, `refs`                            | all                      | Only files of this language (section 6). Repeatable  |
| `--lang <name>`                 | `similar`                                        | none                     | The language of a snippet query. One value           |
| `--include`, `--exclude <glob>` | `map`, `find`, `refs`, `similar`                 | none                     | Filter the file set. Repeatable                      |
| `--limit <n>`                   | `find`, `refs`, `similar`                        | 20 (`refs`: 50)          | Most results to return                               |
| `--offset <n>`                  | `find`, `refs`, `similar`, `outline`             | 0                        | Skip the first n results or outline entries          |
| `--files`                       | `find`                                           | off                      | Search file paths only. No file is read              |
| `--text`                        | `find`                                           | off                      | Content-only search                                  |
| `--regex`                       | `find`                                           | off                      | Query is an RE2 regular expression. Implies `--text` |
| `--context <n>`                 | `find --text`, `show`                            | 1 (`find`), 3 (`show`)   | Lines around a hit or a `path:line` selector         |
| `--depth <n>`                   | `map`, `outline`                                 | 2 (`map`), 1 (`outline`) | Directory levels shown                               |
| `--no-cache`                    | all except `plugin`, `cache`                     | off                      | Neither read nor write the cache for this call       |

`--include` and `--exclude` patterns use `.gitignore` syntax and match paths relative to the root. When `--include` is given, a file must match at least one include pattern, and it must match no exclude pattern.

spine adds `--json`, `--no-color` and `-h`.

### Queries

`find` takes a plain query. Its terms match identifier tokens, case-insensitively: names, paths and content are split at case changes, digits and separators, so `user session` matches `UserSession`, `user_session` and `user-session`. Terms are also stemmed (section 8). A term of three or more letters also matches any token that starts with it, so `spin` finds `spine`; this is a weaker match than the whole token (section 8). A query can narrow results with `kind:`, `lang:` and `path:` filters (`path:` takes a `.gitignore`-style pattern), exclude a term with `-term` and require terms as adjacent tokens in order with quotes. An excluded term matches whole tokens only. In a quoted phrase only the last word may match as the start of a token. A dotted word such as `http.Server` or `net.http.Server` is qualified: its last part matches the name of a definition and the earlier parts match its container or its path, so the package word `http` counts when the file lives under `net/http`. A lowercase word of three or more letters such as `readfile` also matches an identifier whose tokens run together into it: `ReadFile`, `readFile` and `read_file`. A word of five letters or more also matches a name with one typo, and a word of nine or more with two, a swapped pair of letters counting as one (section 8).

`refs` takes one name, or `Type.member`. It has no query syntax; filters come from flags. Without type information, `Type.member` uses a textual rule: it keeps the sites of `member` in files where the token `Type` also appears. It only removes sites, never adds them.

`similar` takes one query and finds the functions whose code has the same structure, with no regard for names, comments or literal values. The query is either `path#Symbol`, a function or method in the root, or a snippet of code, which needs `--lang` to say how to parse it. A snippet is a whole function or the statements of a function body; the statements are wrapped in a minimal function of the language when they do not parse alone. A snippet that does not parse as the language, a snippet without `--lang`, `--lang` together with `path#Symbol`, a symbol that is not found and a query with too few tokens to hold a 3-token gram are usage errors. Only files of the language of the query are searched, and the symbol a `path#Symbol` names is not its own match. A call that finds no function exits 1.

`find --text` searches content only, in every tier, and skips symbol and path matching. It is for strings that are not names: an error message, a config key, a URL. The whole query is one literal substring matched within a line. It is case-insensitive unless the query contains an upper-case letter. Hits are grouped by file and hits within `--context` lines of each other merge into one excerpt. `--regex` makes the query an RE2 expression, matched against each line with RE2's own case rules, and implies `--text`. Without `--text`, `find` still returns content hits, ranked below symbol and path matches.

`find --files` searches file paths only, with the query syntax and term rules above: the terms match the tokens of the directories and the file name, whole or as a prefix, and `-term`, `lang:` and `path:` apply. No file is opened or parsed, so the call costs a walk, which on a warm cache reads no file either. Every result is a file, with no symbol or content hits and no fuzzy retry. `kind:` has no meaning for paths and is a usage error, as is combining `--files` with `--text`, `--regex` or `--context`. A call that finds no file exits 1.

### Outline

`outline <file>` lists every symbol in the file. `outline <dir>` lists the files directly in the directory with their top-level symbols, and each subdirectory as one line with its file count. `--depth` descends further. Entries are symbols in source order for a file and files in path order for a directory, and `--offset` skips the first n entries. `outline` on a text file prints nothing and exits 1, with a stderr hint to use `find --text` or `show`.

### Selectors

| Selector           | Shows                                                                                             |
| ------------------ | ------------------------------------------------------------------------------------------------- |
| `path:line`        | That line with `--context` lines around it                                                        |
| `path:start-end`   | That line range                                                                                   |
| `path:start+count` | `count` lines from `start`                                                                        |
| `path:/regex/`     | The first line in the file that matches, with `--context` lines. Later matches are listed as refs |
| `path#Symbol`      | The symbol's full range. `Type.member` selects a member                                           |
| `Symbol`           | The best-ranked definition of that name. Other definitions are listed as refs, not shown          |

- **Bare path:** a selector that names a file in the root is that whole file, folded to the budget. A directory is a usage error with a hint to use `outline`. Anything else without a `:` or `#` is a symbol name.
- **Parsing:** a selector is split at the first `:` or `#` where the part before it names a file and the part after it is a valid suffix. A `/regex/` suffix runs to the last `/` of the selector, so the regex may contain `:` and `/`.
- **Ranges:** a range that runs past the end of the file is cut at the last line. A range that starts past the end matches nothing.
- **Failure:** every selector is resolved before anything is printed. A malformed selector or a missing path makes the whole call exit 2 with nothing on stdout. A hidden path gives exactly the same "no such path" error. A valid selector that matches nothing (an unknown symbol, a regex with no match, `path#Symbol` on a text file, a range past the end) is reported on stderr and skipped, and the call exits 1 only if nothing was shown.

### Default command

A call without a command name runs the command its arguments route to. A registered command name always wins, so a file named like a command needs `./name` or the explicit command.

| Arguments                                                                        | Runs                                                                               |
| -------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| none                                                                             | `map`                                                                              |
| one path to a file or directory in the root                                      | `outline <path>`                                                                   |
| one `path#Symbol` or `path#Type.member`, where `path` is a file in the root      | `refs` of that name, with `Type.member` as `refs` takes it                         |
| one `path:line`, where `path` is a file in the root                              | `refs` of the symbol defined on that line, else the innermost symbol that holds it |
| one range selector (`path:a-b`, `path:a+n`, `path:/re/`) with a path in the root | usage error with a hint to use `explore show`                                      |
| anything else                                                                    | `find` with all arguments joined by single spaces as the query                     |

- A hidden path routes exactly like a missing one, to `find`, so the routing never shows that it exists.
- Every token after `--` is a find query term, so `explore -- map` searches for `map`.
- With `--files`, the arguments always route to `find`, as `find --files` with the arguments joined, so a word that names a path is still searched for.
- A member found by `path:line` is named `Type.member`. A line with no symbol is reported on stderr and exits 1.
- The call accepts the flags of the commands it can route to. A flag that does not apply to the chosen command is a usage error that names the flag and the command.
- Output is byte-identical to the explicit command with the same arguments and flags, except that JSON `command` names the routed command. Printed commands, such as continuation footers and fold markers, name the explicit command.

### Exit codes

| Code | Meaning                                                               |
| ---- | --------------------------------------------------------------------- |
| 0    | Results found                                                         |
| 1    | The command ran and found nothing, or `plugin test` found differences |
| 2    | Usage error, unreadable root, invalid plugin or internal error        |

This matches `grep`, so scripts and agents can branch on "found" without parsing output.

### Agentic use

- Text output is the default and is written for a model to read: compact, refs first, no decoration, no color when stdout is not a terminal.
- `--json` is the stable contract for programs (section 5).
- `map`, `find`, `refs` and `similar` end with a coverage line on stderr: files scanned, files skipped and why, and whether explicit-only paths exist that were not searched. An agent can then trust "nothing found", or knows where to look next. Hidden files are not counted.
- When output is cut, a footer line on stderr gives the exact command that continues (`next` in JSON):
  - `find`, `refs`, `similar` and `outline`: the same command with `--offset` set to the first result left out.
  - `show`: the same command with only the selectors left out. Folded ranges inside an excerpt have their own command on the fold line.
  - `map`: the same command with the `--budget` the full map needs.
- Close names surface as `fuzzy` results (section 8), so the agent's next call can be a direct hit.
- Every result says how it was found (section 5), so an agent can judge how far to trust it.
- The README has a short, copyable instruction block for agent prompt files (`AGENTS.md`, `CLAUDE.md`) that tells an agent when to use which command.

## 5. Output

### Text output

Text output is for reading. Its layout may change in a minor release. Programs use `--json`.

- Every result starts with its ref, except `outline` symbol lines (section 2).
- A marker in square brackets follows the ref only when it adds information: `[partial]`, `[text]`, `[fuzzy]` (typo or prefix match), `[token]` (a `refs` match by identifier token, not by reference capture) and `[plugin:<name>]`. Exact matches in parsed files have no marker.
- Symbols are shown as `<kind> <Container.Name><signature>`, the same for every language. One space comes before the signature when the source has whitespace between the name and the signature, and none otherwise, so `syms  []T` shows as `syms []T` and `Map[T any](x T)` stays as it is. The JSON `signature` has no leading space.
- Excerpt lines start with the line number and a tab. Lines that start with `-- ` are explore's own. On stdout they are markers inside the content, such as fold markers, and never confused with it, because content lines always start with a digit.
- Stdout holds results only, so a program that pipes it through `grep`, `sort`, `tail` or `wc` sees nothing else. The footers are written to stderr after stdout is complete, in this order: the omitted line (`-- 12 more: <command>`), then the coverage line. A progress line on a terminal is cleared before they print. `--json` is one document on stdout and has no footers.
- Control characters and escape sequences in content and paths are escaped.

`find`, with the footers that go to stderr after the results:

```text
internal/auth/session.go:42 method Store.NewSession(user User) (*Session, error)
internal/auth/session_test.go:15 func TestNewSession(t *testing.T)
docs/auth.md:12 [text] New sessions expire after 24 hours.
-- 9 more: explore find "new session" --offset 3
-- scanned 4,812 files; skipped 3 (size); not searched: ignored, dependency paths (name a path to include one)
```

`find --files`, one line per file with its language or the `[text]` marker, and its size in bytes:

```text
internal/app/route.go go 6412 B
internal/app/route_test.go go 3120 B
docs/routes.md [text] 912 B
-- 4 more: explore find route --files --offset 3
-- scanned 4,812 files
```

`find --text`:

```text
config/app.yaml:10-12 [text]
10	session:
11	  ttl: 24h
12	  cookie: sid
-- scanned 4,812 files; not searched: ignored, dependency paths (name a path to include one)
```

`outline`:

```text
internal/auth/session.go
12-20 type Store
22-40 func NewStore(db *sql.DB) *Store
42-88 method Store.NewSession(user User) (*Session, error)
```

Members inside a container's span (for example methods in a class) are indented by two spaces under it.

`show`:

```text
internal/auth/session.go:42-88 method Store.NewSession
42	func (s *Store) NewSession(user User) (*Session, error) {
43		if err := user.Validate(); err != nil {
-- folded 44-86: explore show internal/auth/session.go:44-86
87		return sess, nil
88	}
```

`refs`:

```text
internal/api/handler.go:57 in method Handler.Login: sess, err := h.store.NewSession(u)
internal/api/handler.go:91 in method Handler.Refresh: sess, err := h.store.NewSession(u)
scripts/seed.sh:14 [text] [token] NewSession
-- scanned 4,812 files
```

`similar`:

```text
internal/auth/token.go:31-38 function parseToken(raw string) (Token, error)  100% identical
internal/api/session.go:12-20 method Store.load(id string) (*Session, error)  86%
-- scanned 4,812 files
```

`map` prints these sections in this order and leaves out empty ones: a summary line (root, file count per language and tier), `manifests`, `packages` (the import graph between packages, see below), `entry points`, `build` (Dockerfiles, Makefiles, CI workflows), `tests` (layout patterns with file counts), `duplicates` (functions with the same body structure), `tree` (directories to `--depth`, each with its file count and top three symbols) and `top files` (by rank, with their top symbols). The summary names at most 8 text-tier extensions, largest first, and ends the list with `+ N more extensions`. `manifests` and `entry points` list only files outside auxiliary directories: `testdata`, `vendor`, `node_modules`, `third_party`, `fixture` and `fixtures`, and any directory whose name starts with `_` or `.` (`__tests__` excepted). Those outside count in one line, `+ N in testdata or generator dirs`. To fit the budget, `map` trims from the end: `top files` loses entries from the bottom, then `tree` loses its deepest level until one level is left, then whole sections are dropped from the end of the list. Only the last step of the other direction lists more than 20 entry points, so a repository with hundreds of generator programs does not crowd out `build`, `tests` and `tree`; the omitted line counts the rest. The summary line is never dropped. Each trimmed section ends with a line that says how much it left out.

### Folding in `show`

`show` fills selectors in the order given. When an excerpt does not fit the remaining budget:

1. The bodies of symbols that lie wholly inside the excerpt and below its top symbol (methods in a class, functions in a module) are folded, largest first. Each keeps its signature lines and its closing line.
2. If it still does not fit, explore keeps the head, as many following lines as fit, and the last line, and folds the rest.

The head of a symbol is its signature lines: from its first line to the line where its `@body` capture starts (section 6). The head of any other excerpt, such as a line range or a text file, is its first line. Excerpts with no symbols inside skip step 1. Each fold is one marker line with the exact command that shows the folded range. A selector that does not fit at all, not even its header line, is listed in the omitted footer on stderr.

### JSON output

`--json` writes one JSON document to stdout per call.

| Field      | Type   | Content                                                                                                                                                                                                  |
| ---------- | ------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `schema`   | string | `explore/1`                                                                                                                                                                                              |
| `command`  | string | `map`, `find`, `outline`, `show`, `refs`, `similar`, `plugin` or `cache`                                                                                                                                 |
| `input`    | object | `query` or `selectors`, `scope` (paths) and `flags` (every flag with its effective value, defaults included)                                                                                             |
| `results`  | array  | Command-specific results, below                                                                                                                                                                          |
| `omitted`  | object | `count`, `refs` of what was cut and `next`, the command that continues. Absent if nothing was cut                                                                                                        |
| `coverage` | object | `scanned`, `skipped` (counts per reason: `size`, `long-lines`, `encoding`, `parse`), `notSearched` (`ignored`, `dependency`, `nested-repo`) and `truncated` (true when the walk stopped at the file cap) |
| `budget`   | object | `limit` and `used`, in estimated tokens. `used` is what counts against the limit, so it leaves out `input` and `next`. `limit` is 0 for a call with `--all`                                                                                                                            |

Result fields:

- **Location**, in every result: `ref`, `path`, `line`, `end`, `tier` (`parsed`, `partial`, `text`) and `plugin` when a plugin produced it.
- **Symbol**, when the result is a symbol: `name`, `kind`, `tag` (for kind `other`), `container`, `signature`, `exported`.
- `find`: location, `match` (`symbol`, `path`, `content`, `fuzzy`), `symbol` when present, `preview`.
- `find --files`: one result per file with `ref` (the path), `path`, `tier` (`parsed` for a file with a built-in language, else `text`), `lang` when the file has a built-in language, and `size` in bytes. There is no `line`, `end`, `match` or `preview`.
- `refs`: location, `match` (`reference`, `token`), `enclosing` (a symbol), `preview`.
- `similar`: location, `match` (`identical`, `similar`), `score` (the similarity in whole percent), `symbol`.
- `outline`: one result per file with `path`, `tier` and `symbols`, a tree where each symbol has its location and `children`. Subdirectories appear as `{ "path", "files" }`.
- `show`: location, `symbol` when present, `lines` (`{ "n", "text" }`) and `folded` (`{ "line", "end", "next" }`).
- `map`: one result with:
  - `languages`: `{ "name", "tier", "files" }`. Text-tier files are grouped by extension, the largest 8 listed. `moreLanguages` counts the extensions left out.
  - `manifests` and `build`: paths. `otherManifests` counts the manifests in auxiliary directories, which `manifests` does not list.
  - `packages`: `{ "count", "languages", "edges", "imports", "resolved", "partial", "core", "cycles", "entries", "leaves", "untested", "dependencies" }`. `imports` is the number of internal imports and `resolved` those that resolved to a package, `partial` is true below 80%. `core` lists `{ "path", "importedBy" }`, `cycles` lists `{ "path", "size" }` where `path` repeats the first package at the end and an empty list means none, `moreCycles` counts the cycles left out, and `entries` and `leaves` are `{ "count", "examples" }`. `dependencies`, left out when there are none, is `{ "count", "top" }` with `top` listing `{ "name", "packages" }`. `untested` is `{ "count", "top" }` with `top` listing `{ "path", "importedBy" }` for the untested packages imported by most packages.
  - `entryPoints`: `{ "ref", "reason" }`, where `reason` names the signal from section 8. `otherEntryPoints` counts those in auxiliary directories.
  - `tests`: `{ "pattern", "files" }`.
  - `duplicates`: `{ "groups", "functions", "largest" }`, left out when no body repeats. `largest` lists up to 3 groups as `{ "copies", "refs" }` with up to 3 `path#name` refs each, `name` being `Container.name` for a method.
  - `tree`: `{ "path", "files", "symbols" }`, with symbol names.
  - `topFiles`: `{ "path", "symbols" }` in rank order, with symbols as above. No scores are printed.
- `plugin list`: one result per plugin with `name`, `version`, `kind`, `extensions`, `filenames` and `status` (`ok`, `modified`, `invalid`, `old-format`).
- `plugin test`: one result per fixture with `fixture`, `pass` and `diff`.
- `plugin new`, `plugin add` and `plugin remove`: one result with `name`, `path` and `action` (`created`, `added`, `replaced`, `removed`).
- `cache info`: one result with `path`, `bytes`, `limit`, `modules`, `files` and `secure` (whether the permission check passes).
- `cache clear`: one result with `path` and `freed` in bytes.
- `cache` without a subcommand: one result with `root`, `files` (the file set), `text` (files of it without a grammar, which are not parsed), `parsed` (files this call parsed), `cached` (files with a grammar whose result the cache already held) and `skipped` (files left out by reason, as in `coverage.skipped`). Files skipped by size, encoding or long lines are not in `files`. `parsed` plus `cached` plus `skipped.parse` is `files` minus `text`. The plain output prints the same fields as `key: value` lines.

`plugin` and `cache` documents have no `omitted`, `coverage` or `budget` fields.

`coverage.scanned` counts the files of the file set that the call read or took from the cache. Skipped files are counted only under `skipped`, so `scanned` plus all `skipped` counts is the size of the file set after filters. Hidden files are in neither. A file that vanishes or becomes binary after the walk is in neither as well, and no call fails on it. A file that becomes too big, not UTF-8 or long-lined after the walk is counted under its reason.

Content in JSON is the file's text as is. JSON encoding handles control characters, and file content sits only in `preview`, `lines` and `signature` fields, apart from explore's own fields.

On exit 2, stdout holds `{ "schema", "error": { "code", "message" } }` with `code` one of `usage`, `root`, `path`, `plugin` and `internal`. The same message also goes to stderr as one line. Without `--json`, errors go to stderr only.

## 6. Language support

explore parses source with tree-sitter. The tree-sitter core is one WebAssembly module embedded in the binary. Each grammar is a separate WebAssembly side module, the standard output of `tree-sitter build --wasm`, that explore links to the core when it is loaded. Built-in grammars and plugin grammars load the same way. The modules run in wazero, a WebAssembly runtime written in pure Go, so explore needs no cgo and stays a single static binary.

- **Built-in languages:** Go, TypeScript, JavaScript, Python, Rust, Java, C# and Bash, matched as in the table below. More languages come as plugins (section 7).
- **Symbol query:** each language has a `tags.scm` query with the captures listed under Symbols below. explore's queries start from the grammar's upstream `queries/tags.scm` where one exists, and add what upstream lacks, such as `@body` and `@import`.
- **On demand:** a grammar is loaded only when a call touches a file in its language. Instances are pooled per language.
- **Unsupported languages:** files with no grammar, including `.tsx`, `.c` and `.cpp` unless a plugin adds them, are in the text tier. `map`, `find`, `refs` (by identifier token) and `show` all work on them.
- **Parse errors:** tree-sitter recovers from syntax errors. Symbols outside the broken region are kept, and the file is marked `partial`.

A missing or wrong symbol is a bug in the query, not an expected outcome. Each language has a fixture with an expected outline (section 13).

| Name (`--lang`, `lang:`) | Files                                                                                  |
| ------------------------ | -------------------------------------------------------------------------------------- |
| `go`                     | `.go`                                                                                  |
| `typescript`             | `.ts`, `.mts`, `.cts`                                                                  |
| `javascript`             | `.js`, `.mjs`, `.cjs`, `.jsx`                                                          |
| `python`                 | `.py`, `.pyi`, and files without an extension whose shebang runs `python` or `python3` |
| `rust`                   | `.rs`                                                                                  |
| `java`                   | `.java`                                                                                |
| `csharp`                 | `.cs`                                                                                  |
| `bash`                   | `.sh`, `.bash`, and files without an extension whose shebang runs `sh` or `bash`       |

A shebang's interpreter is the base name of its first word, or of the word after `env`. Matching is on the extension, case-sensitive. `--lang` and `lang:` also accept installed plugin names and `text`, which selects every text-tier file.

### Symbols

Every language maps its definition captures to one closed set of kinds, so filters, output and ranking behave the same in every language. The table order is the kind order used in ranking tie-breaks (section 8).

| Kind        | Capture                       | Covers                                                                |
| ----------- | ----------------------------- | --------------------------------------------------------------------- |
| `function`  | `@definition.function`        | Free functions                                                        |
| `method`    | `@definition.method`          | Functions with a container: class, struct, impl, interface            |
| `class`     | `@definition.class`           | Classes and records                                                   |
| `interface` | `@definition.interface`       | Interfaces, Rust traits                                               |
| `type`      | `@definition.type`            | Structs, type aliases and other named types                           |
| `enum`      | `@definition.enum`            | Enums                                                                 |
| `constant`  | `@definition.constant`        | Constants and enum members                                            |
| `variable`  | `@definition.variable`        | Top-level variables                                                   |
| `field`     | `@definition.field`           | Fields and properties of a type                                       |
| `module`    | `@definition.module`          | Modules and namespaces, such as Rust `mod` and C# `namespace`         |
| `other`     | any other `@definition.<tag>` | Plugin captures such as `@definition.route`. The symbol keeps `<tag>` |

The `kind:` query filter accepts a kind or a plugin tag. Text output shows the tag in place of `other`.

A query uses these captures. Only `@definition.<kind>` with `@name` is required for a symbol:

| Capture              | On                            | Meaning                                                                                                                                                                                 |
| -------------------- | ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `@definition.<kind>` | the whole definition          | Its node span is the symbol's line range                                                                                                                                                |
| `@name`              | inside a definition or ref    | The name                                                                                                                                                                                |
| `@owner`             | inside a definition           | The container's name. Without it, the container is the nearest enclosing definition                                                                                                     |
| `@body`              | inside a definition           | The body. The signature is the text from the end of `@name` to the start of `@body`, with whitespace collapsed and cut at 200 bytes. Without `@body`, it is the rest of the name's line |
| `@doc`               | inside or before a definition | The doc text (below)                                                                                                                                                                    |
| `@exported`          | inside a definition           | Marks the symbol exported (below)                                                                                                                                                       |
| `@reference.<kind>`  | a usage site                  | A reference to `@name`, used by `refs`                                                                                                                                                  |
| `@import`            | an import statement           | The imported module or path, used by `map` (section 8)                                                                                                                                  |

A plugin language that captures `@import` gets relative-path resolution only. Module-path resolution from manifests is built in for the built-in languages.

**Exported.** A definition is exported when the query captures `@exported` on it. Without that capture, the built-in rule for the language applies:

| Language               | Exported when                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------- |
| Go                     | The name starts with an upper-case letter                                                   |
| TypeScript, JavaScript | It is declared in an `export` statement or named in an `export { }` clause of the same file |
| Python                 | The name does not start with `_`                                                            |
| Rust                   | It has a `pub` visibility modifier in any form                                              |
| Java, C#               | It has a `public` or `protected` modifier, or is a member of an interface                   |
| Bash                   | Always                                                                                      |
| Plugin languages       | Always, unless the query captures `@exported`                                               |

**Doc.** The doc text of a symbol is its `@doc` capture. Without one, it is the comment block that ends on the line directly above the symbol or above its decorators and attributes, or, in Python, the docstring. Comment markers are stripped and the text is cut at 512 bytes. Doc text feeds ranking (section 8) and is not printed.

### Grammar sources and provenance

- Every built-in grammar comes from the official `tree-sitter` GitHub organization: `tree-sitter-go`, `tree-sitter-typescript` (the `typescript` grammar), `tree-sitter-javascript`, `tree-sitter-python`, `tree-sitter-rust`, `tree-sitter-java`, `tree-sitter-c-sharp` and `tree-sitter-bash`.
- A later built-in uses the official grammar when one exists. Otherwise the commit that adds it to `grammars.lock` names the chosen grammar and the reason.
- `grammars.lock`, in the syntax module (`github.com/scoutbin/syntax`), lists, for each built-in language, the upstream repository, the commit, the tree-sitter version used to build it and the SHA-256 of the embedded file. The same is recorded for the core module.
- A script rebuilds every module from that lock in a pinned toolchain container. CI checks that the embedded files match their recorded hashes.
- A grammar change is its own commit, so the diff shows exactly which grammar moved.
- The WebAssembly bindings to the tree-sitter API are written for explore. Any code adapted from another project keeps its license notice in `NOTICE`.

## 7. Plugins

Plugins let a user add a language, or extend a built-in one, without rebuilding explore.

### Plugin kinds

- **Language plugin:** a grammar and a query for a language explore does not ship, such as Kotlin, C or TSX.
- **Query plugin:** an extra query for a built-in or installed language that adds captures, for example HTTP routes or test cases as symbols. It cannot remove existing captures.

### Layout

```text
kotlin/
  plugin.json
  grammar.wasm        # language plugins only, from `tree-sitter build --wasm`
  tags.scm
  fixtures/
    sample.kt
    sample.kt.outline # expected `explore outline` output for sample.kt
```

```json
{
  "format": 1,
  "name": "kotlin",
  "version": "0.1.0",
  "kind": "language",
  "extensions": [".kt", ".kts"],
  "grammar": "grammar.wasm",
  "query": "tags.scm"
}
```

| Field        | Required                 | Rule                                                                                          |
| ------------ | ------------------------ | --------------------------------------------------------------------------------------------- |
| `format`     | yes                      | Plugin format version. `1`                                                                    |
| `name`       | yes                      | `[a-z][a-z0-9-]*`, at most 32 characters, unique among installed plugins                      |
| `version`    | yes                      | Semantic version                                                                              |
| `kind`       | yes                      | `language` or `query`                                                                         |
| `extensions` | language, or `filenames` | File extensions, each starting with `.`                                                       |
| `filenames`  | no                       | Exact file names, such as `Jenkinsfile`                                                       |
| `grammar`    | language                 | Path of the grammar file inside the plugin directory                                          |
| `symbol`     | no                       | The grammar's exported language function. Default `tree_sitter_<name>`, with `-` as `_`       |
| `query`      | yes                      | Path of the query file inside the plugin directory                                            |
| `extends`    | query                    | The language the query adds to                                                                |
| `replace`    | no                       | `true` lets a language plugin claim an extension a built-in language handles. Default `false` |

Unknown fields are errors. The expected outline file of a fixture is exactly the text output of `explore outline` for that file, so authors can create it by running `explore outline` and checking the result.

### Commands

| Command                                        | What it does                                                                                                                              |
| ---------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `explore plugin new <name> [--extends <lang>]` | Creates `./<name>/` with a `plugin.json`, a starter `tags.scm` and a fixture. Refuses if it exists                                        |
| `explore plugin test <dir>`                    | Parses the fixtures with the plugin and prints a diff against the expected outlines                                                       |
| `explore plugin add <dir> [--force]`           | Validates the plugin, copies it into the plugin directory and records its hashes. `--force` replaces an installed plugin of the same name |
| `explore plugin list`                          | Lists installed plugins with name, version, kind, extensions and status                                                                   |
| `explore plugin remove <name>`                 | Removes an installed plugin                                                                                                               |

`explore plugin test` is the inner loop for plugin authors: edit `tags.scm`, run the test, read the diff. It exits 0 when every fixture matches, 1 when any differs and 2 when the plugin is invalid.

`plugin add` validates:

- `plugin.json` against the table above.
- The grammar is at most 8 MiB and the query at most 256 KiB.
- The grammar loads in the sandbox, exports its language function and has a tree-sitter ABI version in the supported range.
- The query compiles against the grammar (or the extended language's grammar).
- Fixtures, when present, pass `plugin test`.
- No extension or file name is claimed by another installed plugin, or by a built-in language without `replace`.

### Loading rules

- Plugins load only from the user plugin directory: `$XDG_DATA_HOME/explore/plugins` (default `~/.local/share/explore/plugins`), `~/Library/Application Support/explore/plugins` on macOS and `%LOCALAPPDATA%\explore\plugins` on Windows. explore never loads a plugin from the root, from a path in the repository or from the network. Opening an untrusted repository cannot add code to explore.
- `plugin add` records the SHA-256 of every plugin file in `plugins.lock` in that directory. At load time a plugin whose files do not match is disabled, with one warning line on stderr. The rest of the call proceeds.
- Plugins run in the same WebAssembly sandbox and under the same limits as built-in grammars (section 9).
- Installed plugins are installed software, not configuration.

## 8. Ranking

Rank is a fixed, documented score. It is not learned, and its constants are published in the docs.

### `find`

Symbols are scored with BM25F over five fields:

| Field     | Boost |
| --------- | ----- |
| name      | 4.0   |
| signature | 2.0   |
| doc       | 1.5   |
| owner     | 1.0   |
| path      | 0.5   |

Terms are split identifiers, lowercased and stemmed. The stemmer only strips the English suffixes `s`, `es`, `ed`, `ing` and `er` from tokens of at least five letters, so a stem is always a prefix of the words that map to it. A query word of three or more letters also matches, in every field, a token that starts with it, as typed rather than stemmed. Such a prefix match is weaker than a whole-token match:

- Where a symbol holds the word as a whole token in no field, its term frequency in each field counts at 0.5 for a prefix match. Where it holds the whole token, prefix matches add nothing, so a query of whole tokens scores as it would without prefix matching.
- A definition, path or excerpt that covers the whole query but at least one word only by prefix is in the tier `prefix`, between full coverage and partial coverage. Among paths and excerpts of equal coverage, those with fewer prefix-only words rank first.
- A match whose every word holds only by prefix ranks below every match that holds a whole token, whatever its kind or tier. Among themselves such matches rank by the rules below.

Document frequencies come from the candidate files of the call (section 10), which keeps the score deterministic for a given root and query.

A term is covered by the name of a definition, its container or its file path, which is the directories and the file name without its extension. A definition whose name holds at least one term and whose name, container and path together cover every term has full coverage, so `http server` finds `Server` in `net/http/server.go` although `http` is only in the path. A definition that covers every term without its name holding one, or that leaves a term uncovered, has partial coverage. A term also matches a name that runs the words together, as the section on queries says. On top of the BM25F score:

1. Match tier: an exact name match ranks above full term coverage, which ranks above partial coverage. A name is exact when it is the query, or, for a query typed as one identifier such as `ReadFile`, when its tokens are the tokens of the query.
2. Definitions rank above path matches, which rank above content matches.
3. Location: non-test source ranks above tests, examples and docs, unless the query or `--include` targets them.
4. Within a tier, definitions without typos rank first, then those whose name is made only of words of the query, then those with more terms held by the name, the container and the whole tokens of the path, then those with more terms in the path.
5. Importance: exported before unexported, where the language records it, then hand-written files before generated ones, which are detected by name (`.pb.go`, `_generated.go`, `.g.cs` and similar). The directory a file is in does not change the order, and an import count is not used because it needs every file parsed.
6. The BM25F score.
7. Tie-break: exported before unexported, then kind in the order of the kinds table (section 6), then path depth, path and line, so the order is stable.

A qualified query `a.b` needs `a` in the container or the path and `b` in the name.

Content matches, and all of `find --text`, are scored per excerpt by query term coverage, then proximity of the terms, then the location rule above. Tie-break is path, then line.

A name also matches a word as a typo: a word of five to eight letters within one edit of a token of the name, and a word of nine letters or more within two edits, a swap of neighbouring letters counting as one edit. Words under five letters allow none. When the main pass, prefix matches included, finds no definition or path that covers the query by whole tokens or prefixes and the query has a word long enough for a typo, or finds nothing at all, `find` also ranks prefix and typo matches on symbol names at a reduced weight, marks those results `fuzzy`, and merges them with the main results. A typo match ranks below a whole-token or prefix match of a definition and above a path or content match, so `Unmarshall` lists the `Unmarshal` definitions before the comments that hold the word. This is the one mechanism that finds close names: there is no separate suggestion. The fuzzy pass needs the symbols of every parsed file in the scope, so on a cold cache it costs about as much as `map`.

### `find --files`

Files are ranked by path alone, with the same terms, stems and prefix rule as `find`. In order:

1. A file that holds at least one term as a whole token ranks above a file whose every matched term is only a prefix.
2. More terms matched.
3. More terms matched in the file name than in its directories.
4. Non-test before test, unless the query or `--include` targets tests, examples or docs as above. Only tests rank lower here.
5. Shorter path.
6. Path in byte order.

### `refs`

`refs` uses reference captures where the language's query has them, so matches in comments and strings are excluded. Elsewhere it falls back to identifier tokens and marks those results `token`. It ranks by file: non-test before test, then files with more usages first, then path, so that code outranks any number of test sites. Sites within a file are in line order.

### `similar`

`similar` compares the shape of function bodies. A body is reduced to the sequence of its syntax nodes, in tree order, without the node of the body and the delimiters that open and close it. Named nodes and anonymous tokens (operators, keywords, punctuation) stay as they are, comments are dropped, a literal is its kind and an identifier is a placeholder numbered by where its text first occurs in the body. So `a + b` and `x + y` have one shape, `a - b` and `a + a` each have another.

The fingerprint of a body is the hash of the whole sequence and the set of hashes of its runs of 3 tokens, the grams, at most 64 of them: a longer body keeps the 64 smallest hashes, a uniform sample. Three tokens is the longest run at which the smallest useful body, such as `a + b`, still has more than one gram, and short enough that one changed token breaks only the grams that hold it. The fingerprints are computed when a file is parsed and live in the cache with its symbols.

The score of a function is the share of the grams of the query that it holds, in whole percent, and a function under 70 is not a result. A function that was cut at 64 grams can speak only for the grams of the query at or below its largest kept hash, and is not a result when that is fewer than half of the grams of the query. Results rank as follows:

1. A function with the same whole sequence as the query before one that only holds its grams.
2. Higher score.
3. Smaller body, which is closer to the query when both hold all of it.
4. Non-test before test.
5. Path in byte order.
6. Line.

### `map`

- **Top files:** PageRank over the import graph, with damping 0.85 and a fixed iteration count so the result is deterministic. Imports come from `@import` captures and are resolved to files by language rules: relative paths, and module paths from the manifest (`go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml`). Unresolved imports are ignored.
- **Manifests:** `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml`, `requirements*.txt`, `pom.xml`, `build.gradle`, `build.gradle.kts`, `*.csproj` and `*.sln`.
- **Packages:** a package is a directory with parsed Go, JavaScript, TypeScript or Python files, the root being `.`. An edge is an internal import resolved to a package of the file set. The graph is computed in memory from the `@import` captures that the cache holds for each file and is not stored. Test files, files in testdata, vendor, fixture and `_`- or `.`-prefixed directories, and the modules declared there, are left out, and a self-import is not an edge. Resolution:
  - Go: the longest module path in a `go.mod` (every `go.mod` of the file set, so a `go.work` needs nothing more) that prefixes the import, with the rest as a directory under the module. In the module `std` of the standard library, imports resolve as directories of the module without its name.
  - JavaScript and TypeScript: relative specifiers, with an extension or an `index` file as a bundler would find it, and the names of `package.json` packages of the file set. Aliases from a `tsconfig.json` are not read.
  - Python: relative imports, and absolute imports whose first name is a package or module under the root, `src/` or the directory of a `pyproject.toml`. An import of something inside a module resolves to the longest prefix that is a module or directory, so a directory without `__init__.py` is a package.
  - Imports of the standard library and of dependencies are not internal and count for nothing. A specifier that should be inside the file set and does not resolve counts as unresolved. Imports of asset files (`.css`, `.json`, images and the like) are not counted. Files in other languages are not part of the graph.

  The section shows the number of packages, the languages, the edges, and the share of internal imports that resolved; `core:` with the up to 8 packages imported by most packages, each with its number of importers; `dependencies:` with the number of packages from outside the file set that the packages import and the up to 8 that most packages import, as `name 12`, left out when none is imported; `cycles:` with `none` or, for each group of packages that import each other (strongly connected components), the shortest cycle through its first package as `a -> b -> a`, marked with the size of the group when larger, up to 5 groups; `untested:` with `none` or the number of packages that no test covers out of all packages, and the up to 5 untested packages imported by most packages, as `a 12`; and `layers:` with the number of entry packages (imported by none, importing some) and leaf packages (importing none, imported by some), each with up to 3 examples, ordered by most imports made and most importers. Ties are in path order. A dependency is named by a Go module that a `go.mod` requires (the longest one the import is in, else the first three elements of the import path), by a JavaScript or TypeScript package name including its `@scope/`, or by the top-level name of a Python import that is not in the file set. The Go standard library, Node built-ins and the Python standard library are not dependencies, and no dependencies are listed when the file set is the Go standard library. Imports of a module that is declared nowhere still count. Dependencies are counted by importing package, so that one package importing a module in ten files counts once. A package is tested when a test file (`*_test.go`, `*.test.*`, `*.spec.*`, `test_*.py`, `*_test.py`) of a language with a grammar sits in its directory, or a file of such a language sits below a `test`, `tests`, `__tests__` or `src/test` directory and the path from that directory to the file's directory ends the package path, below the same parent: `test/app/x_test.go` covers `internal/app`, `web/tests/ui/a.js` covers `web/src/ui` but not `ui`, and `__tests__/a.js` in a package covers that package. The match is by path only, not by what the test imports. When fewer than 80% of the internal imports resolved, `cycles:` and `layers:` are marked `(partial)`: a cycle that is shown is made of imports that resolved, but one that is not shown is not ruled out. The section is left out when no import names anything inside the file set. A Go file that no normal build compiles, because its `//go:build` or `// +build` constraint is just `ignore`, is left out of the packages, so a generator tagged that way adds no edge. A Go file with any other constraint, or with a system or architecture in its name such as `file_linux.go`, still counts for edges, but a cycle is shown only if every edge around it comes from at least one file without a constraint: a cycle that needs a file for one system and a file for another is not shown, as Go forbids import cycles and no single build holds it. The section is the second in the order, so that on a large repository it survives the trimming of entry points, build files, tests, the tree and top files, and it is trimmed as a whole.

- **Duplicates:** functions and methods outside tests and auxiliary directories whose bodies have the same token structure, as `similar` compares them (the hash of the whole body, so names and literals do not matter), and that have at least 40 tokens, which leaves out accessors, one-line wrappers and option setters. The section shows the number of groups of two or more and of the functions in them, then up to 3 groups with the most copies, ties by larger body then by path, each as up to 3 refs and the number of copies. It is left out when no body repeats, comes between `tests` and `tree`, and is trimmed as a whole. Generated files repeat by construction and are not told apart.
- **Entry points:** Go files in `package main` that declare `func main`, except files tagged `ignore` as above; `cmd/<name>/` directories, shown by `main.*` or else the first file that is not a test, and not at all when the directory holds only tests; `bin` and `main` in `package.json`; `src/main.rs`, `src/bin/*.rs` and `[[bin]]` in `Cargo.toml`; `__main__.py`, `[project.scripts]` in `pyproject.toml` and files with an `if __name__ == "__main__"` block; Java and C# `static void main` and `Main` methods; files with a shebang in `bin/` or `scripts/`.
- **Build:** `Dockerfile*`, `Makefile`, `justfile` and `.github/workflows/*.yml`.
- **Tests:** files and directories matching `*_test.go`, `*.test.*`, `*.spec.*`, `test_*.py`, `*_test.py`, `test/`, `tests/`, `__tests__/` and `src/test/`, grouped by pattern with counts.

## 9. Security and privacy

Security and safety come first. These are guarantees:

- **Read-only.** explore never writes inside the root. It never runs code from the repository, its build tools or its package managers. The only command that writes outside its own data and cache directories is `plugin new`, and it only creates a new directory.
- **Offline.** explore makes no network calls, except for spine's own `check` and `upgrade` commands. It has no telemetry.
- **Contained.** Every path, including paths in selectors and scope, is resolved with symlinks evaluated and must stay inside the root (section 3).
- **Credential files are hidden.** explore leaves them out entirely: no error, no mask, no placeholder. They are never opened, so their content is never searched, parsed or cached, and their paths never appear in results, counts, coverage lines or suggestions. Nothing in the output tells an agent the file exists, so it has no reason to go read it. A direct selector such as `show .env:1` behaves exactly like a path that does not exist. The list is built into the binary and cannot be changed by flags, ignore files, plugins, scope or environment variables. It matches file names case-insensitively:

| Pattern                                                                       | Covers                         |
| ----------------------------------------------------------------------------- | ------------------------------ |
| `.env`, `.env.*` (except `.env.example`, `.env.sample`, `.env.template`)      | Environment secrets            |
| `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.jks`, `*.keystore`, `*.kdbx`           | Private keys and keystores     |
| `id_rsa`, `id_dsa`, `id_ecdsa`, `id_ed25519`                                  | SSH private keys               |
| `.npmrc`, `.yarnrc.yml`, `.pypirc`, `.netrc`, `.git-credentials`, `.htpasswd` | Registry and login credentials |
| `credentials`, `credentials.json`, `service-account*.json`                    | Cloud credentials              |
| `*.tfstate`, `*.tfstate.backup`, `*.tfvars`                                   | Terraform state and variables  |
| Any file under `.ssh/`, `.gnupg/`, `.aws/`, `.kube/`, `.docker/`              | Credential directories         |

Adding to the list is a security fix and ships in a patch release. Removing an entry needs an explicit decision.

- **Repository hide list.** `.exploreignore` adds paths to the hidden set for one repository. Anything it matches is treated exactly like a built-in credential file: never opened, never listed, never counted, and `show` on it behaves like a missing path. Naming the path in the scope does not bring it back.
  - It uses `.gitignore` syntax and may appear in any directory. Patterns apply relative to the directory of the file, like `.gitignore`.
  - It can only add. A `!` line negates only an earlier line of the same file. It cannot reveal a built-in hidden file, and a nested `.exploreignore` cannot reveal what a parent one hid.
  - It is meant to be committed, so every developer and agent on the repository gets the same protection without setup.
  - explore reads `.exploreignore` files itself and never shows their content: the files themselves are hidden, so the list of hidden paths is not exposed through explore.
- **Isolated parsing.** Grammars, built-in and plugin, parse untrusted source inside WebAssembly with their own linear memory and no host functions beyond memory allocation. Each instance has a memory cap (256 MiB) and each parse has a time limit (2 s). A grammar that crashes, hangs or runs out of memory on a crafted file fails that one file, which is counted in coverage as `parse`, not the call. Files are parsed in parallel, so a parse that runs out of the time limit is tried again, one at a time, with a limit of 10 s before it counts as skipped: a busy machine does not change what is parsed. A grammar that cannot be loaded makes every file of its language a `parse` skip and is reported by one warning line on stderr naming the language. The time limit depends on the machine, so a `parse` skip is never cached and the next call tries the file again.
- **Pinned code.** explore loads only modules embedded at build time and verified by `grammars.lock`, and plugins installed by the user and verified by `plugins.lock` (section 7).
- **Safe terminal output.** Control characters and escape sequences in file content and paths are escaped in text output, so a crafted file cannot rewrite the terminal.
- **Bounded.** Size, line length and file count limits (section 3) keep every call finite.
- **Private cache.** The cache directory (section 10) is created with owner-only permissions. On Unix, explore checks before each use that the directory is owned by the current user and not writable by group or others. If not, it ignores the cache for that call and prints one warning line. A cache entry that fails to decode or has the wrong version is discarded and rebuilt.

Non-guarantees:

- explore does not detect secrets inside ordinary source files. A secret committed into `config.go` is shown like any other line.
- Repository content is untrusted data. explore shows it faithfully, so text written to steer an agent (prompt injection in comments or docs) reaches the agent like any other line. JSON output keeps file content in dedicated fields, apart from explore's own messages.
- The hidden list matches names, not content. A credential file with an unusual name is treated like any other file until a `.exploreignore` names it.
- `.exploreignore` protects against reads through explore only. An agent that can edit the repository can edit `.exploreignore`, and other tools ignore it.
- There is no per-user hide list that applies across repositories. A pattern that belongs everywhere belongs in the built-in list.
- A process running as the same user can replace cached compiled modules. Such a process can also replace the explore binary itself, so this is outside explore's threat model.

## 10. Performance

Performance comes second, after security.

- No daemon and no index service. Every call walks the file set in parallel, with memory bounded by the worker count, not by repository size.
- **Parse only what is needed.** `show` and `outline` parse the selected files. `find` and `refs` first scan the raw bytes of each file for the stems of the query terms, case-insensitively, and parse only the files that contain one. Because a stem is a prefix of every word that maps to it, this never misses a match. Path matches are checked against the walked paths and need no file reads. The fuzzy pass is the exception (section 8). `find --text` and text-tier files are never parsed. `map` reads imports and symbols for all files, so it relies most on the cache.
- **Workers.** Parsing runs on one worker per CPU. Each language keeps a pool of grammar instances, capped at the CPU count, that share one compiled module.
- **Cache.** explore caches three things in the user cache directory (`$XDG_CACHE_HOME/explore`, `~/Library/Caches/explore` on macOS, `%LOCALAPPDATA%\explore\cache` on Windows), never inside the root:
  - Compiled modules, keyed by module SHA-256, wazero version and explore version, so a call does not recompile a grammar on every run.
  - Per-file parse results (symbols with the fingerprints of function bodies, references, imports, and for Go the build constraint of the file), keyed by content SHA-256 and grammar version. A per-root manifest of path, size, modification time and, where the OS provides them, inode and change time avoids rehashing unchanged files. A file modified within 2 seconds before the manifest was written is always rehashed, so an edit in the same clock tick is not missed.
  - The rendered output of `map`, the exact bytes it printed, keyed by the explore build, the root, everything the output depends on in the call (paths, every flag including the budget and the format, and the coverage of the walk), the version of the grammar of every language in the file set, and the path, language, size, modification time and, where the OS provides them, inode and change time of every file of the file set. The walk runs on every call, so a changed, added or removed file, or another input, gives another key and a stale map is never served. A repeat `map` on an unchanged root prints the stored output without parsing any file. The output is stored only when the call exits 0, when no file failed to parse, and when no file of the set was modified within 2 seconds before the call, for the reason given for the manifest. A memo that is missing, partial or fails its checksum is a miss. Old memos are not removed by root: they age out with the size cap.
- The explore build in those keys is a hash of the module version, the Go version, every dependency with its version and checksum, and the VCS revision. A build with no clean VCS revision, such as a release built without VCS stamping or a modified checkout, also includes the size and modification time of the executable, so a new release or a rebuild never reads the entries of another.
- The cache is a speed-up only. Deleting it never changes output. `--no-cache` neither reads nor writes it, so a call can be checked against a cache bug without changing the cache. `explore cache clear` deletes it, and deleting the directory by hand is equally safe. There is no per-root clear: entries are keyed by content and versions, and the manifest rules above catch edits, so a stale entry is not served. `explore cache` without a subcommand fills the cache for a root ahead of time: it walks the root and parses every file with a grammar exactly as `map` does, with the same ignore, hidden-file and size rules, and stores the results and the manifest as any call would, so that a following `find`, `refs`, `map` or `similar` is warm. A second build on an unchanged root parses nothing. It takes `--root` and root detection (section 3) and `--json`, and `--no-cache` is a usage error. It exits 2 when the cache cannot be used, because it has nothing else to do. The cache is capped at 512 MiB. At the end of a call that finds it over the cap, explore removes the least recently used entries, so entries from old repositories and old versions age out.
- **Progress.** When stderr is an interactive terminal, a call that has run for 500 ms starts to show its progress on one line of stderr, for example `explore: parsing 3,412/12,032 files` while it fills the cache and `explore: clearing cache 41/120 MB` for `cache clear`. The line is redrawn at most 10 times a second and erased when the work is done, so the output that follows is clean. A call with a piped or redirected stderr, which is how agents run explore, prints no progress, and stdout, JSON documents and exit codes are never affected.
- **Concurrent calls.** Any number of explore calls may share the cache. An entry is written to a temporary file in the cache directory and renamed into place, so a reader sees a whole entry or none. A missing, partial or unreadable entry is a miss, never an error. Pruning removes only entries not used since the pruning call started, and a `cache clear` while other calls run makes them miss, not fail.
- **Targets**, on a 10,000-file repository on a 2024 laptop with a warm file system cache, confirmed by the benchmark (section 13):

| Command            | Cold cache   | Warm cache   |
| ------------------ | ------------ | ------------ |
| `map`              | under 5 s    | under 1 s    |
| `outline` (a file) | under 300 ms | under 100 ms |
| `find`, `refs`     | under 2 s    | under 1 s    |
| `show` (a ref)     | under 300 ms | under 100 ms |

- **Binary size:** around 10 to 15 MB per platform, with built-in grammars. The size of each release binary is reported in the release notes. It is a target, not a release gate.

## 11. Compatibility

- **JSON:** the `schema` field names the format. New fields and new values for `tier`, `match`, `kind` and skip reasons are not breaking, and consumers must ignore what they do not know. Removing or renaming a field, or changing its meaning, gets a new schema name and is called out in the changelog.
- **Text output:** made for reading. Its layout may change in a minor release.
- **Flags, commands and exit codes:** removing or changing one is a breaking change.
- **Ranking constants:** may change in a minor release, with the change in the changelog.
- **Hidden list:** grows in patch releases (section 9).
- **Plugins:** `format` in `plugin.json` names the plugin format. explore loads the current and the previous format, and `plugin list` flags plugins in the previous one.

## 12. Non-goals for v1

- No configuration file, global or per repository. Ignore files are the only repository input that changes behaviour.
- No session state. explore does not remember earlier calls. Avoiding re-reads within a task is the agent's job.
- No LLM, embeddings or semantic search.
- Not a replacement for `grep` or `ripgrep`. Text search exists so explore can answer a question without the agent switching tools. It has no replace, no unbounded output (it is always budgeted) and no regex syntax beyond RE2.
- No type-aware resolution. `refs` matches names, so two unrelated `Close` methods are both reported. `Type.member` narrows by a textual rule (section 4), not by type.
- No editing, refactoring or code generation.
- No language server protocol.
- No MCP server. Agents call the CLI. An MCP wrapper can come later without changing the core.
- No git history (blame, churn, authorship).
- No cgo. Third-party Go dependencies are limited to spine and syntax (`github.com/scoutbin/syntax`, which brings wazero and `golang.org/x/sys`). Adding another one needs an explicit decision.
- No plugin registry, no plugin download and no plugins that run anything other than a tree-sitter grammar.

## 13. Acceptance criteria

Output:

- Running each command twice on an unchanged root gives byte-identical output, with and without the cache, when no file hits a parse limit, the retry after the time limit included.
- A second `map` on an unchanged root gives output and exit code identical to the first and to `--no-cache`, without parsing a file. After a file is edited, added or removed, or after a flag changes, `map` gives output identical to `--no-cache`. A corrupt stored map is a miss.
- Editing a file without changing its size, within the same second as the previous call, changes the next call's output.
- With `--budget N` for any N of at least 100, stdout is no more than N estimated tokens in text and, apart from `input` and `next`, in JSON, and the omitted footer (on stderr in text) and `omitted` block list everything that was cut. Following `next` until no footer is left yields every result exactly once. `--budget 99` is a usage error. A call that fails because its budget is too small exits 2 with the smallest budget that fits, and rerunning it with that budget succeeds while one token less fails.
- Every result carries a ref that `show` accepts unchanged and that resolves to the shown lines. For `outline`, the file header joined with a line range is such a ref. Every fold marker's command shows exactly the folded range.
- `--json` output validates against the published schema for every command, including the error document on exit 2.
- Exit codes follow section 4 for found, not found and error cases, for every command including `plugin test`.
- A call without a command name gives the output of the explicit command it routes to for each row of the default command table, with a hidden path equal to a missing one, a flag that does not apply exiting 2 and every printed command naming the explicit command.

Files and paths:

- Root detection finds the root from a subdirectory, from a worktree (a `.git` file) and from inside a submodule. Without a git root in the home directory, explore exits 2 and asks for `--root`.
- Inside a superproject, a submodule is explicit-only.
- Ignored and dependency paths never appear in results unless the scope names them or a path inside them. A glob in `--include` does not bring them in. A path matched only by `.gitignore` or `.ignore` is searchable when the scope names it.
- `map`, `find`, `refs` and `similar` print a coverage line that matches the files actually scanned and skipped.
- A CRLF file has the same line numbers as its LF version. A UTF-16 file is counted as skipped for `encoding`.
- `similar` finds a function of the same structure under other names, ranks the one with an identical body first, ranks a function with another operator or another pattern of repeated operands below it, never returns a function of another language or the symbol the query names, and gives the same results from a cold and a warm cache. A snippet that does not parse, a snippet without `--lang` and a query too small to compare exit 2.
- `find --files` lists a file whose path matches the query and no file that matches only in its content, ranks as section 8 says, reads no file beyond the walk's, and exits 2 for `kind:` and for `--text`, `--regex` or `--context`.
- `find` and `find --text` return content hits from text-tier files (for example YAML and Markdown in a fixture), marked `text`.
- A selector or symlink that resolves outside the root is rejected or not followed.
- `show` with one missing path among valid selectors exits 2 and prints nothing to stdout. With one unknown symbol among valid selectors it shows the rest and exits 0.
- A `path:/regex/` selector whose regex contains `:` and `/` resolves correctly.

Languages:

- A fixture repository per built-in language has a checked-in expected outline. Tests compare symbol names, kinds, containers and line ranges against it.
- Tests check the kind of every symbol and its `exported` flag against each built-in language's fixture, and that unknown `@definition.<tag>` captures from a query plugin come out as `other` with their tag.
- Every embedded module matches its SHA-256 in `grammars.lock`.
- Each extension and shebang in the language table maps to its language. Fixtures cover `@body` signatures and `@import` edges for every built-in language.
- For every query in a fixed test set, the raw-byte candidate scan selects a superset of the files that hold a match.
- A query word of three letters or more finds tokens that start with it (`spin` and `spi` find `spine`), a word of two letters does not, a whole-token match ranks above a prefix match, and `-term` excludes whole tokens only.
- A word in the path or the container covers a query word, so a definition whose name holds one word and whose path holds the other has full coverage. In `a.b` the last part matches the name and the earlier parts the container or the path.
- A name made only of the words of the query ranks above one that merely holds them, an exported name above an unexported one, and a hand-written file above a generated one, all else equal.
- A lowercase word such as `readfile` finds `ReadFile`, `readFile` and `read_file`, and not `ReadAFile`.
- A word of five letters finds a name one typo away and a word of nine letters one two typos away, a word of four letters finds neither, and a typo match ranks below a prefix match and above a path or content match.
- `refs` lists a file of code before a test file that has more sites.
- A file that makes a grammar exceed the parse time limit or memory cap is counted as skipped for `parse`, and the rest of the call completes. A file that exceeds only the first time limit is parsed by the retry and gives the same output as a call where it never ran out of time.
- A file with a syntax error still yields the symbols outside the broken region.

Security:

- Hidden files in a fixture never appear in any output, count, coverage line or suggestion, are never opened (checked by tracing file opens in the test), and `show` on one gives the same output and exit code as a missing path.
- A path matched by `.exploreignore` is hidden in the same way, also when the scope names it. A `!` line cannot reveal a built-in hidden file or a path a parent `.exploreignore` hid.
- Control characters in fixture content and file names are escaped in text output.
- No command except `plugin new` writes outside explore's own data and cache directories.
- A call with `--no-cache` leaves the cache directory unchanged. `explore cache clear` removes only files inside that directory, and output after it is byte-identical to a warm run.
- A cache directory writable by others is ignored with a warning.
- `explore cache` on a root, run twice, parses no file the second time, and `find`, `refs`, `map` and `similar` after it give output identical to `--no-cache`. Hidden files are in none of its counts.
- Eight parallel calls on one root, starting from an empty cache, each give output identical to a single call, and a later warm call does too.

Plugins:

- A plugin placed in the repository is never loaded. A plugin whose files changed after `plugin add` is disabled with a warning.
- `explore plugin new` followed by `explore plugin test` passes on the scaffold without edits.
- `plugin add` rejects unknown fields, a grammar outside the ABI range, a query that does not compile, failing fixtures and extension conflicts.
- A grammar built with the standard `tree-sitter build --wasm` loads as a plugin.

Performance:

- Performance targets from section 10 are measured by a benchmark script against a pinned public repository, run on demand and not in every CI run. Release notes report binary size per platform.

## 14. Risks

- **Side-module linking.** Loading `tree-sitter build --wasm` output means explore must implement the part of the WebAssembly dynamic-linking convention that tree-sitter grammars use (memory and table base, imported globals and functions from the core). This is the riskiest part of the design and should be built first. Fallback: build each grammar as a standalone module with the core linked in, which is known to work in wazero, and have `plugin new` scaffold a build script that does the same in a pinned container. The plugin format stays the same, except that `grammar` points to the standalone module.
- **Ranking quality.** The constants in section 8 are a starting point. A fixed set of queries with expected top results, run against pinned public repositories, keeps changes to them honest.
- **Performance.** The targets in section 10 are design targets until the benchmark has run on real repositories.
