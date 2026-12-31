---
type: process
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
consumes: [../objects/core/scope.md, ../objects/core/memory.md, ../objects/runtime/pb-client.md]
produces: [../objects/core/memory.md, ../objects/surfaces/formatter.md]
description: Resolve explicit scope, read non-interactive body, escape PocketBase filters, and render progressive disclosure output.
---

# memory-write-and-search

Moves memory inputs from CLI flags/files/stdin into PocketBase and queries them back with escaped filters and token-efficient progressive disclosure.

## Input → Movement → Output

Input is CLI flags (`--project`, `--global`, `--include-global`, `--all`, `--tag`, `--title`, `--content`, `--file`, `--attach`, `--snippet`, `--full`) plus optional stdin. Commands resolve scope strictly (failing with `ExitUsage` if missing/ambiguous), validate inputs locally before any network call, translate scope/tags/query into escaped PocketBase filter expressions, and project fields on the wire so default `list`/`search` omit `content`. Output is a created/updated/fetched `domain.Memory` (or `PageResult[domain.Memory]`) rendered via `Formatter`.

## Why this shape

`mia add` auto-reads piped stdin when neither `--content` nor `--file` is set, while `mia update` never auto-reads stdin (requiring `--content-stdin` or `--file -`) so piped metadata-only updates cannot accidentally wipe memory bodies. Escaping SQLite LIKE wildcards (`\`, `%`, `_`) before filter-string escaping prevents `_` or `%` in search tokens from acting as wildcards.

## Steps

1. Resolve scope via `ResolveWriteScope` (`add`) or `ResolveReadScope` (`list`/`search`) (`internal/config/resolver.go:47-108`).
2. Read body non-interactively via `ReadContentForAdd` or `ReadContentForUpdate` with 1 MiB bounded reads (`internal/cli/input.go:35-100`).
3. Validate title, content, tags (`NormalizeAndValidateTags`), and any `--attach` files locally before calling PocketBase (`internal/domain/validate.go:56-77`, `167-194`, `internal/cli/memory.go:15-135`).
4. For `list`/`search`, build the PocketBase filter via `BuildMemoryFilter` (`EscapeFilterValue`, `EscapeLikeFilterValue`, `TokenizeQuery`) matching `title`, `content`, `tags`, and `attachments_via_memory.{filename,description,source_path}` (`internal/pocketbase/filter.go:11-97`).
5. Fetch via `ListMemories` (omitting `content` via `fields` unless `--snippet`/`--full` is set) or `GetMemory`/`GetMemories` (`skipTotal=1`) (`internal/pocketbase/memories.go:137-208`, `257-318`).
6. Render compact single-line confirmation on `add`/`update` (or full text when `--full`, `MIA_WRITE_OUTPUT=full`, or `write_output: full`), compact list/search metadata, `--snippet` (`ExtractSnippet`), `--full`, `--raw`, or full `--json` via `Formatter` (`internal/output/formatter.go`).

## If you change this

- **Hits:** `internal/cli/memory.go`, `internal/cli/input.go`, `internal/config/resolver.go`, `internal/pocketbase/filter.go`, `internal/pocketbase/memories.go`, `internal/output/formatter.go`
- **Does not hit:** [AuthSession](../objects/runtime/auth-session.md) or `internal/pocketbase/setup.go`

## Surfaces

| Surface | Role |
| --- | --- |
| `mia add / get / list / search / update / delete` | primary CLI verbs (`internal/cli/memory.go`) |
| `SKILL.md` | documents progressive disclosure and non-interactive stdin rules |

## See

- Objects: [Scope](../objects/core/scope.md), [Memory](../objects/core/memory.md), [PBClient](../objects/runtime/pb-client.md), [Formatter](../objects/surfaces/formatter.md)
- Source: [internal/cli/memory.go](../../internal/cli/memory.go)
