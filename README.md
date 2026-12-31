# Memory-AI (mia)

`mia` is a Linux CLI written in Go for saving and retrieving plain-text memories (documentation, decisions, and findings) per project and globally, backed by an external **PocketBase v0.43+** server.

Built primarily for **AI agents and automations**: 100% non-interactive, deterministic exit codes, token-efficient progressive disclosure, compact Markdown/plain-text default output, and optional `--json` output.

See [docs/spec.md](docs/spec.md) for the full technical specification and [SKILL.md](SKILL.md) for AI agent usage instructions.

## Install

Prebuilt static binaries for Linux (`amd64` and `arm64`), no Go toolchain or root required:

```bash
curl -fsSL https://raw.githubusercontent.com/henriquemanduca/mia/main/install.sh | sh
# or
wget -qO- https://raw.githubusercontent.com/henriquemanduca/mia/main/install.sh | sh
```

[install.sh](install.sh) downloads the latest release, verifies its SHA-256 checksum, and installs `mia` into `~/.local/bin`. Run it again to upgrade. To pin a version or change the directory, set the variables on `sh`:

```bash
curl -fsSL https://raw.githubusercontent.com/henriquemanduca/mia/main/install.sh | MIA_VERSION=v0.1.0 INSTALL_DIR="$HOME/bin" sh
```

To let AI agents use `mia`, also install the skill ([SKILL.md](SKILL.md)):

```sh
mkdir -p ~/.agents/skills/mia
curl -fsSL https://raw.githubusercontent.com/henriquemanduca/mia/main/SKILL.md -o ~/.agents/skills/mia/SKILL.md
```

To uninstall, run `rm ~/.local/bin/mia`. Your configuration stays in `~/.config/mia/`.

## Build from Source

```bash
make build      # outputs ./bin/mia
make install    # installs mia into ~/.local/bin (override with INSTALL_DIR=...)
```

## Releasing

Pushing a `v*` tag runs [.github/workflows/release.yml](.github/workflows/release.yml), which tests the code and publishes static Linux binaries (`mia_linux_amd64.tar.gz`, `mia_linux_arm64.tar.gz`) and `checksums.txt` to GitHub Releases. [install.sh](install.sh) depends on these file names:

```bash
git tag v0.1.0
git push origin v0.1.0
```

## Quick Start

### 1. Bootstrap PocketBase Collections

Either import [schema/pb_schema.json](schema/pb_schema.json) in the PocketBase Admin UI, or run `mia setup` once using superuser credentials (never saved to disk):

```bash
printf '%s\n' "$SUPERUSER_PASSWORD" | mia setup \
  --url https://pb.example.com \
  --email admin@example.com \
  --password-stdin \
  --create-user \
  --user-email agent@example.com \
  --user-password "$AGENT_PASSWORD" \
  --save-url
```

### 2. Authenticate

```bash
printf '%s\n' "$AGENT_PASSWORD" | mia auth login \
  --email agent@example.com \
  --password-stdin

mia auth status
```

Credentials are stored as a JWT only in `~/.config/mia/config.yaml` (`chmod 0600`). Passwords are never written to disk.

### 3. Create & Bind a Project

```bash
mia project create my-app --name "My App" --description "Service docs and ADRs"
cd /path/to/my-app
mia init my-app
```

This writes `.mia.yaml` with `project: my-app`.

### 4. Store and Retrieve Memories

```bash
# Add via flag, file, or stdin (prints a compact confirmation by default; pass --full or --json for the full record)
mia add --title "Use PocketBase v0.23+" --content "Single binary REST backend." --tag adr,backend
mia add --title "Architecture Notes" --file docs/arch.md --tag doc
echo "Always validate tags" | mia add --title "Tag Rule" --global --tag convention

# Progressive disclosure (metadata only by default)
mia list
mia list --include-global
mia search "PocketBase" --snippet
mia search "PocketBase" --full

# Read full content or raw body for piping
mia get <id>
mia get <id> --raw
mia get <id> --json

# Update in place (never auto-reads stdin; use --content-stdin or --file - for stdin)
mia update <id> --title "Updated Title" --add-tag reviewed
mia update <id> --global

# Delete
mia delete <id>
```

### 5. Attach and Download Files

Files are stored as protected PocketBase attachments (`attachments` collection, up to 25 MiB per file, any MIME type). Downloading requires a short-lived authenticated file token automatically fetched by `mia`.

```bash
# Attach during creation or update (validates all files locally first)
mia add --title "Service Architecture" --content "See attached diagram." --attach docs/arch.pdf
mia update <mem_id> --attach docs/arch.pdf --replace

# Manage attachments directly (aliases: att, file)
mia attachment add <mem_id> internal/cli/memory.go --description "snapshot"
mia attachment list <mem_id>
mia attachment update <att_id> --name "memory-v2.go" --description "updated"
mia attachment get <att_id> -o ./out/
mia attachment get <att_id> --stdout
mia attachment get --memory <mem_id> -o ./bundle/ --force
mia attachment delete <att_id>
```

Existing PocketBase instances can be migrated idempotently by running `mia setup` again (it creates missing collections and patches existing ones while preserving field IDs and custom fields).

## Configuration Precedence

- Server URL: `--url` > `MIA_URL` > `config.yaml`
- Token: `MIA_TOKEN` > `config.yaml`
- Config file: `--config` > `MIA_CONFIG` > `$XDG_CONFIG_HOME/mia/config.yaml` > `~/.config/mia/config.yaml` (run `mia config get` to print the active path)
- Project: `--project` > `MIA_PROJECT` > nearest `.mia.yaml` walking upward (no implicit global default)
- Write output: `--full` / `--full=false` > `MIA_WRITE_OUTPUT` > `config.yaml` (`write_output: compact|full`, default `compact`; `--json` always returns the full record)

Headless re-authentication: set `MIA_EMAIL` and `MIA_PASSWORD` in the environment to automatically obtain a new JWT when a stored token expires or returns HTTP 401.

## Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Unexpected error |
| `2` | Usage or validation error |
| `3` | Authentication / authorization error |
| `4` | Resource not found |
| `5` | Conflict (duplicate slug, non-empty project delete, existing `.mia.yaml`) |
| `6` | Network / server error |

## Development

```bash
make fmt
make vet
make test-race
```
