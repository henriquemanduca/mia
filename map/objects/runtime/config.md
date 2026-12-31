---
type: object
cluster: runtime
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/config/config.go
description: XDG user config.yaml (0600), local .mia.yaml binding, and env/flag precedence resolver.
---

# Config

User runtime configuration (`config.Config`, `config.ResolvedConfig`, `config.Store`) persisted in XDG `config.yaml` (`0600`), plus local repo binding in `.mia.yaml` (`config.ProjectFile`).

## Why this shape

Credentials are restricted to JWTs only—passwords are never persisted to disk, and `Save` writes atomically via a `0600` temp file + `os.Rename` inside a `0700` directory. `Store` injects `LookupEnv` and `UserHomeDir` so tests never touch real user dotfiles or process env.

## Shape

- Env constants: `MIA_CONFIG`, `MIA_URL`, `MIA_TOKEN`, `MIA_PROJECT`, `MIA_WRITE_OUTPUT`, `MIA_EMAIL`, `MIA_PASSWORD`, `MIA_SUPERUSER_EMAIL`, `MIA_SUPERUSER_PASSWORD` — `internal/config/config.go`
- Persisted YAML (`Config`: `url`, `token`, `email`, `user_id`, `write_output`) vs runtime `ResolvedConfig` (adds `ConfigPath`, `TokenSource`: `"env"|"config"|"none"`, `Password` from env only, `WriteOutput`: `"compact"|"full"`, validated via `NormalizeWriteOutput`) — `internal/config/config.go`
- Precedence: path (`ResolvePath` / `DefaultPath`: `--config` > `MIA_CONFIG` > `$XDG_CONFIG_HOME/mia/config.yaml` > `~/.config/mia/config.yaml`), URL (`--url` > `MIA_URL` > `config.yaml`), token (`MIA_TOKEN` > `config.yaml`, stripping optional `Bearer ` prefix), write output (`--full`/`--full=false` > `MIA_WRITE_OUTPUT` > `config.yaml` `write_output` > `compact`) — `internal/config/config.go`, `internal/cli/app.go`
- Local binding: `ProjectFile` (`.mia.yaml`), `FindProjectFile` (upward walk + slug validation), `WriteProjectFile` (`ExitConflict` unless `--force`) — `internal/config/project_file.go:15-95`

## Connected to

- **owns:** none
- **owned-by:** [CLIApp](../surfaces/cli-app.md) (`App.configStore()`)
- **joins:** [AuthSession](auth-session.md) (reads/persists JWT), [Scope](../core/scope.md) (`.mia.yaml` discovery), [PBClient](pb-client.md) (initialized from `ResolvedConfig`)
- **looks-like-but-is-not:** `.mia.yaml` vs `config.yaml` — `.mia.yaml` is repo-local (`0644`, only `project: <slug>`); `config.yaml` is user-global (`0600`, URL + JWT)

## If you change this

- **Hits:** `internal/config/config.go`, `internal/config/project_file.go`, `internal/cli/app.go` (`newClient`, `newAuthenticatedClient`), `internal/cli/auth.go`, `internal/cli/setup.go` (`--save-url`), `internal/cli/init.go`
- **Does not hit:** [PBSchema](../surfaces/pb-schema.md) or [Formatter](../surfaces/formatter.md) (except `AuthStatusView` fields and `Write*Saved` mode selection via `resolveWriteFull`)

## Surfaces

| Surface | Role |
| --- | --- |
| `~/.config/mia/config.yaml` (or XDG / `MIA_CONFIG`) | persisted by `mia auth login/refresh/logout`, `mia setup --save-url`, and auto-refresh |
| `.mia.yaml` (repo root, e.g. this repo's `.mia.yaml`) | written by `mia init`, read by `ResolveProjectSlug` and attachment `source_path` |

## See

- Source: [internal/config/config.go](../../../internal/config/config.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
