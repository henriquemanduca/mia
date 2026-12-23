# mia

`mia` is a non-interactive Go CLI for storing and retrieving plain-text memories and file attachments per project or globally, backed by PocketBase.

## Where things live

| Path | What it holds |
| --- | --- |
| [map/AGENTS.md](map/AGENTS.md) | System map: nouns, processes, and change-impact index for editing the repo |
| [docs/spec.md](docs/spec.md) | Technical & CLI specification (schema, endpoints, flags, exit codes) |
| [SKILL.md](SKILL.md) | Agent usage guide (copied to `~/.agents/skills/mia/SKILL.md` via `make install-skill`) |
| [README.md](README.md) | Human quickstart and installation |
| `cmd/mia/` | Binary entrypoint (`main.go`) and exit-code dispatch |
| `internal/domain/` | Core models, validation rules, and exit-code error types (`0..6`) |
| `internal/config/` | XDG `config.yaml` (`0600`), `.mia.yaml` discovery, and scope resolution |
| `internal/pocketbase/` | `net/http` PocketBase client, auth/refresh, filters, batching, and schema setup |
| `internal/output/` | Compact Markdown/text, `--json`, `--raw`, and snippet formatting |
| `internal/cli/` | Cobra commands, `App` dependency container, and non-interactive input helpers |
| [schema/pb_schema.json](schema/pb_schema.json) | Importable PocketBase collections snapshot (`projects`, `memories`, `attachments`) |
| [Makefile](Makefile) | Build, install, `install-skill`, fmt, vet, and test targets |
| [.goreleaser.yaml](.goreleaser.yaml) | Release binaries (`linux/amd64`, `linux/arm64`), published by `.github/workflows/release.yml` on `v*` tags |
| [install.sh](install.sh) | POSIX `sh` installer (`curl \| sh`); depends on the archive names set in `.goreleaser.yaml` |

## Route by task

| If you need to | Go to |
| --- | --- |
| understand what a noun/type is or what a change will hit | [map/AGENTS.md](map/AGENTS.md) |
| check CLI flags, REST endpoints, or exit codes | [docs/spec.md](docs/spec.md) |
| use `mia` as a CLI tool from an agent | [SKILL.md](SKILL.md) |
| build, format, vet, or run tests | [Makefile](Makefile) (`make fmt && make vet && make test-race`) |

## Rules

- Do not load the whole codebase; follow [map/AGENTS.md](map/AGENTS.md) to load only the cards and source files your change touches.
- External consumers of this repo: `~/.agents/skills/mia/SKILL.md` (via `make install-skill`) and `~/.local/bin/mia` (via `make install` or `install.sh`).
