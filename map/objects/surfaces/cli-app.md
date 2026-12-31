---
type: object
cluster: surfaces
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/cli/app.go
description: Injectable CLI App container and Cobra command tree wiring.
---

# CLIApp

The dependency-injected CLI runtime (`cli.App`, `cli.GlobalOptions`, `cli.NewRootCmd`, `cli.Execute`) wiring Cobra commands to `config.Store`, `pocketbase.Client`, and `output.Formatter` with zero global mutable state.

## Why this shape

`mia` uses manual constructor injection (`NewApp(opts...)`) and zero `init()` functions so full end-to-end CLI commands can be executed in-process in `internal/cli/cli_test.go` with fake I/O, TTY state, `Getwd`, `LookupEnv`, `UserHomeDir`, `HTTPClient`, and `Now`. `SilenceUsage` and `SilenceErrors` prevent Cobra from printing noisy usage blocks on `stderr`.

## Shape

- Container & options: `VersionInfo`, `GlobalOptions` (`JSON`, `URL`, `ConfigPath`, `Timeout`), `App` struct + `With*` functional options, `NewApp` — `internal/cli/app.go:16-144`
- Wiring helpers: `configStore()`, `formatter()`, `newClient()`, `newAuthenticatedClient()` — `internal/cli/app.go:154-210`
- Command tree & exit dispatch: `NewRootCmd` (13 subcommands: `add`, `get`, `list`, `search`, `update`, `delete`, `attachment`, `project`, `init`, `config`, `auth`, `setup`, `version`) and `Execute` — `internal/cli/root.go`
- Binary entrypoint: `main()` sets up `signal.NotifyContext` (`SIGINT`/`SIGTERM`), injects ldflags version info, calls `os.Exit(cli.Execute(...))` — `cmd/mia/main.go:18-29`

## Connected to

- **owns:** [Config](../runtime/config.md) (`config.Store`), [PBClient](../runtime/pb-client.md), [Formatter](formatter.md)
- **owned-by:** `cmd/mia/main.go`
- **joins:** [AppError](../runtime/app-error.md) (`Execute` maps errors to exit codes)
- **looks-like-but-is-not:** `GlobalOptions` (parsed root CLI flags per invocation) vs `config.ResolvedConfig` (merged file + env + flag runtime config)

## If you change this

- **Hits:** `cmd/mia/main.go`, `internal/cli/{app,root,memory,project,attachment,auth,config,init,setup,input}.go`, `internal/cli/cli_test.go`, [SKILL.md](../../../SKILL.md) (if flags/commands change)
- **Does not hit:** [PBSchema](pb-schema.md) or `internal/domain/models.go`

## Surfaces

| Surface | Role |
| --- | --- |
| `~/.local/bin/mia` (built via `make build` / `make install`) | external CLI binary |
| `internal/cli/cli_test.go` | drives `cli.Execute` in-process |

## See

- Source: [internal/cli/app.go](../../../internal/cli/app.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
