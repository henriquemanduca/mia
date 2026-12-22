---
type: object
cluster: core
universe: live
status: verified
verified_at: 2026-12-22
verified_commit: a53f05e
entity: internal/domain/models.go
description: Resolved read/write memory scope (project, global, project+global, or all).
---

# Scope

The resolved target boundary for a memory read or write operation (`domain.Scope` + `domain.ScopeKind`), enforcing explicit scope with no implicit global fallback.

## Why this shape

AI agents running in arbitrary directories would silently pollute global memories if missing project context defaulted to global. Separating `ResolveWriteScope` (only `project` or `global`) from `ResolveReadScope` (`project`, `global`, `project+global`, `all`) guarantees deterministic `ExitUsage` (code `2`) on ambiguous or missing scope before any HTTP call.

## Shape

- Types: `domain.ScopeKind` (`ScopeUnknown`, `ScopeProject`, `ScopeGlobal`, `ScopeProjectAndGlobal`, `ScopeAll`) and `domain.Scope` (`Kind`, `ProjectSlug`) — `internal/domain/models.go:6-36`
- Resolution precedence: `--project` > `MIA_PROJECT` > nearest `.mia.yaml` walking upward (`ResolveProjectSlug`) — `internal/config/resolver.go:13-43`
- Write guard: `ResolveWriteScope` rejects `--project` + `--global` and missing scope — `internal/config/resolver.go:47-69`
- Read guard: `ResolveReadScope` enforces mutual exclusion of `--all` and `--global` — `internal/config/resolver.go:72-108`

## Connected to

- **owns:** none
- **owned-by:** none (ephemeral per-command value)
- **joins:** [Project](project.md) (slug resolved to PocketBase `project_id`), [Config](../runtime/config.md) (`.mia.yaml` discovery), [PBClient](../runtime/pb-client.md) (`BuildMemoryFilter`)
- **looks-like-but-is-not:** `config.ResolvedConfig` (server URL/auth settings; `Scope` is strictly about which memories a command targets)

## If you change this

- **Hits:** `internal/config/resolver.go`, `internal/pocketbase/filter.go` (`BuildMemoryFilter`), `internal/cli/memory.go` (`add`, `list`, `search`, `update`), `internal/config/config_test.go`
- **Does not hit:** [Attachment](attachment.md) or [AuthSession](../runtime/auth-session.md)

## Surfaces

| Surface | Role |
| --- | --- |
| `mia add`, `mia list`, `mia search` | resolves scope before PocketBase calls (`internal/cli/memory.go`) |
| `SKILL.md` | documents scope rules for external agents |

## See

- Source: [internal/config/resolver.go](../../../internal/config/resolver.go)
- Spec: [docs/spec.md](../../../docs/spec.md)
