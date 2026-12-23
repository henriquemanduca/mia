# Effects — Change-Impact Index

Catalog of which cards to open *before* editing a given area of `mia`. This file routes to cards and does not copy their waterfalls; if an entry here disagrees with a card, fix the card.

## If you are changing...

| Area you are changing | Open these cards first | Usually does not hit |
| --- | --- | --- |
| Memory fields, tags, limits, or progressive disclosure | [Memory](../objects/core/memory.md), [PBSchema](../objects/surfaces/pb-schema.md), [memory-write-and-search](../processes/memory-write-and-search.md) | [Config](../objects/runtime/config.md), [AuthSession](../objects/runtime/auth-session.md) |
| Project fields, slug rules, or deletion behavior | [Project](../objects/core/project.md), [PBSchema](../objects/surfaces/pb-schema.md), [project-delete](../processes/project-delete.md) | [Attachment](../objects/core/attachment.md) |
| Attachment validation, upload/replace, or download | [Attachment](../objects/core/attachment.md), [PBSchema](../objects/surfaces/pb-schema.md), [attachment-transfer](../processes/attachment-transfer.md) | [Project](../objects/core/project.md), [Scope](../objects/core/scope.md) |
| Scope flags or `.mia.yaml` discovery precedence | [Scope](../objects/core/scope.md), [Config](../objects/runtime/config.md), [memory-write-and-search](../processes/memory-write-and-search.md) | [Attachment](../objects/core/attachment.md), [AuthSession](../objects/runtime/auth-session.md) |
| PocketBase schema (`pb_schema.json` or `setup.go`) | [PBSchema](../objects/surfaces/pb-schema.md), [setup-and-migrate](../processes/setup-and-migrate.md), plus affected `core/` card | [Config](../objects/runtime/config.md), [Scope](../objects/core/scope.md) |
| Auth, JWT refresh, `config.yaml`, or `401` retry | [AuthSession](../objects/runtime/auth-session.md), [Config](../objects/runtime/config.md), [PBClient](../objects/runtime/pb-client.md), [auth-and-refresh](../processes/auth-and-refresh.md) | [PBSchema](../objects/surfaces/pb-schema.md), [Scope](../objects/core/scope.md) |
| HTTP transport, error mapping, filter escaping, or `/api/batch` | [PBClient](../objects/runtime/pb-client.md), [AppError](../objects/runtime/app-error.md) | [Formatter](../objects/surfaces/formatter.md) (except `TokenizeQuery`) |
| CLI flags, subcommands, stdin rules, or DI wiring | [CLIApp](../objects/surfaces/cli-app.md), [AppError](../objects/runtime/app-error.md), plus relevant process card | [PBSchema](../objects/surfaces/pb-schema.md) |
| Text/Markdown, `--json`, `--raw`, `--snippet`, or error output | [Formatter](../objects/surfaces/formatter.md), [AppError](../objects/runtime/app-error.md) | [PBSchema](../objects/surfaces/pb-schema.md), [Config](../objects/runtime/config.md) |
| Exit codes (`0..6`) or error categories | [AppError](../objects/runtime/app-error.md), [CLIApp](../objects/surfaces/cli-app.md), [Formatter](../objects/surfaces/formatter.md) | [PBSchema](../objects/surfaces/pb-schema.md) |

## External consumers (walked backwards)

Nothing inside the Go source tree references these; update them when their contracts change:

| External path | Synced from | Refresh command | Affected cards |
| --- | --- | --- | --- |
| `~/.agents/skills/mia/SKILL.md` | [SKILL.md](../../SKILL.md) | `make install-skill` | [CLIApp](../objects/surfaces/cli-app.md), [AppError](../objects/runtime/app-error.md), [Formatter](../objects/surfaces/formatter.md), [Memory](../objects/core/memory.md) |
| `~/.local/bin/mia` | `cmd/mia/` | `make install`, or [install.sh](../../install.sh) from a published release | [CLIApp](../objects/surfaces/cli-app.md) |
