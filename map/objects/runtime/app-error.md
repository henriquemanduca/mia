---
type: object
cluster: runtime
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/domain/errors.go
description: Typed CLI error mapping failures to deterministic process exit codes 0..6.
---

# AppError

Structured CLI error (`domain.AppError`) carrying a deterministic exit code (`0..6`), machine-readable `Code`, human `Message`, optional actionable `Hint`, and wrapped `Err`.

## Why this shape

AI agents and shell scripts branch on exit codes without parsing prose. Centralizing exit-code semantics in `domain` lets every layer (`config`, `pocketbase`, `cli`) return typed errors while `cli.Execute` formats them once (text or `--json` on `stderr`) and exits with `ExitCodeOf(err)`.

## Shape

- Exit codes: `ExitOK=0`, `ExitError=1`, `ExitUsage=2`, `ExitAuth=3`, `ExitNotFound=4`, `ExitConflict=5`, `ExitNetwork=6` — `internal/domain/errors.go:9-17`
- Struct & methods: `AppError`, `Error()`, `Unwrap()`, `WithHint()` — `internal/domain/errors.go:20-58`
- Constructors & extraction: `NewUsageError`, `NewAuthError`, `NewNotFoundError`, `NewConflictError`, `NewNetworkError`, `AsAppError`, `ExitCodeOf` — `internal/domain/errors.go:61-131`
- Cobra usage translation: `isCobraUsageError` wraps unknown flags/args into `ExitUsage` (`2`) — `internal/cli/root.go:81-101`

## Connected to

- **owns:** none
- **owned-by:** none (returned across all layers)
- **joins:** [CLIApp](../surfaces/cli-app.md) (`Execute` returns `ExitCodeOf`), [Formatter](../surfaces/formatter.md) (`WriteError` renders `Code`, `Message`, `Hint`), [PBClient](pb-client.md) (maps HTTP status codes to `AppError`)
- **looks-like-but-is-not:** `output.ActionResult` (success confirmation payload on `stdout`, never an error)

## If you change this

- **Hits:** `internal/domain/errors.go`, `internal/cli/root.go` (`Execute`), `internal/output/formatter.go` (`WriteError`), `internal/pocketbase/client.go` (HTTP error mapping), [SKILL.md](../../../SKILL.md) (exit-code contract for external agents)
- **Does not hit:** [PBSchema](../surfaces/pb-schema.md)

## Surfaces

| Surface | Role |
| --- | --- |
| `cmd/mia/main.go` | passes `cli.Execute` return value to `os.Exit` |
| `stderr` (text or `--json`) | rendered by `Formatter.WriteError` |
| External agents (`~/.agents/skills/mia/SKILL.md`) | branch on exit codes `0..6` |

## See

- Source: [internal/domain/errors.go](../../../internal/domain/errors.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
