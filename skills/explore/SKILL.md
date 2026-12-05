---
name: explore
description: Gives ranked, token-budgeted codebase context with every result as path:line. Use instead of grep, find or cat to orient in a repo, locate a symbol, outline a file, show code, find usages or find structurally similar functions.
license: Apache-2.0
compatibility: Requires the explore CLI (brew install scoutbin/tap/explore or npm install -g @scoutbin/explore).
---

- `explore map` - repo overview; `explore outline <path>` - symbols of a file or directory.
- `explore find <query>` - ranked hits; supports `kind:`, `lang:`, `path:`, `-term`, `"phrase"`. Use `--text` for literal strings.
- `explore show <path#Symbol | path:a-b | Type.member>` - the code itself.
- `explore refs <Symbol | Type.member>` - usage sites; `explore similar <path#Symbol>` - same-shaped functions.

Stdout is results only, one per line, safe to pipe. Footers go to stderr: when it has an omitted line, run the continue command it gives (`--offset` or a larger `--budget`). Exit 1 means no results, 2 a usage or path error. Add `--all` to lift the result limit and the budget (not with `--limit` or `--budget`), for example before `grep` or `sort`. Add `--json` for structured output.
