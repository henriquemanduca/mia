---
type: object
cluster: surfaces
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/output/formatter.go
description: Non-interactive stdout/stderr renderer for compact text/Markdown, --json, --raw, and snippets.
---

# Formatter

The stdout/stderr presentation layer (`output.Formatter`) that renders memories, projects, attachments, auth status, setup reports, and errors as token-efficient text/Markdown, `--json`, or `--raw`.

## Why this shape

AI agents pay per token, so default output is compact one-line metadata (`- [id] (scope) Title [tags] (N files) timestamp`) with optional ~160-char `--snippet` excerpts centered on query matches, and mutating write commands (`add`, `update`, `attachment add/update`, `project create/update`) emit single-line confirmations by default in text mode (overridable via `--full`, `MIA_WRITE_OUTPUT`, or `write_output: full`). `--json` always emits full deterministic `snake_case` JSON records (with `SetEscapeHTML(false)`) and structured JSON errors on `stderr`.

## Shape

- Core struct & views: `DefaultSnippetMaxLen = 160`, `AuthStatusView` (never includes raw JWT), `ActionResult`, `Formatter` (`Out`, `ErrOut`, `JSON`), `NewFormatter` — `internal/output/formatter.go:15-51`
- Error output: `WriteError` extracts `domain.AppError` `Code`, `Message`, `Hint` to `ErrOut` — `internal/output/formatter.go:54-92`
- Renderers: `WriteMemory`, `WriteMemorySaved`, `WriteMemoriesDetail`, `WriteMemoryList`, `WriteAttachment*` (including `WriteAttachmentSaved`, `WriteAttachmentsSaved`), `WriteDownloadResult*`, `WriteProject*` (including `WriteProjectSaved`), `WriteAction`, `WriteConfigPath`, `WriteAuthStatus`, `WriteSetupReport` — `internal/output/formatter.go`
- Snippet extraction: `ExtractSnippet(content, query, maxLen)` tokenizes via `pocketbase.TokenizeQuery` — `internal/output/formatter.go:11`, `499-555`

## Connected to

- **owns:** none
- **owned-by:** [CLIApp](cli-app.md) (`App.formatter()`)
- **joins:** [Memory](../core/memory.md), [Project](../core/project.md), [Attachment](../core/attachment.md), [AppError](../runtime/app-error.md), [PBClient](../runtime/pb-client.md) (`TokenizeQuery`)
- **looks-like-but-is-not:** `internal/cli/input.go` (reads stdin/files *into* commands; `Formatter` only writes *out* to `Out`/`ErrOut`)

## If you change this

- **Hits:** `internal/output/formatter.go`, `internal/output/formatter_test.go`, `internal/cli/cli_test.go` (asserts output shapes), [SKILL.md](../../../SKILL.md) (if output contract changes)
- **Does not hit:** [PBSchema](pb-schema.md) or [Config](../runtime/config.md)

## Surfaces

| Surface | Role |
| --- | --- |
| `stdout` | renders records, lists, snippets, `--json`, and `--raw` |
| `stderr` | renders plain-text or JSON errors via `WriteError` |

## See

- Source: [internal/output/formatter.go](../../../internal/output/formatter.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
