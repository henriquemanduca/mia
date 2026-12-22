# mia — System Map

Walkable edit graph for `mia`. The Go source tree and `schema/pb_schema.json` remain the source of truth; this map cites them and never replaces them.

## Where things live

| Path | What it holds |
| --- | --- |
| [CONTEXT.md](CONTEXT.md) | How to walk the map, universe definitions, and verification rules |
| [_meta/schema.md](_meta/schema.md) | Closed node types, frontmatter fields, and naming convention |
| [objects/CONTEXT.md](objects/CONTEXT.md) | Object cards (nouns) clustered into `core/`, `runtime/`, and `surfaces/` |
| [processes/CONTEXT.md](processes/CONTEXT.md) | Process cards (verbs): repeating end-to-end movements across objects |
| [effects/CONTEXT.md](effects/CONTEXT.md) | Change-impact index ("if you change X, open these cards") + external consumers |
| `_templates/` | Blank starters for `object.md` and `process.md` |
| `_tools/` | `index.py` (generates `_index.md`) and `links.py` (checks links and inputs) |

## Name collisions (product vs. code / schema)

| Product term | Code / schema name | Note |
| --- | --- | --- |
| Project binding file | `.mia.yaml` (`config.ProjectFile`) | Local repo binding; distinct from user `config.yaml` |
| Global memory | `Memory.ProjectID == ""` (`project = ''` in PB) | Not a special project slug |
| Attachment command | `mia attachment` (aliases `att`, `file`) | Backed by `attachments` collection (`pbc_miaattachments`) |
| Stored file vs. filename | `Attachment.StoredFile` vs `Attachment.Filename` | `StoredFile` is PocketBase's generated name; `Filename` is user-facing unique basename |
| PocketBase version | `v0.43+` (`Dockerfile`: `0.43.3`) | `docs/spec.md` still says `v0.23+` in prose; code & Docker target `v0.43+` |

## Route by question

| If you are asking | Go to |
| --- | --- |
| What is noun X (`Memory`, `Scope`, `Client`, etc.) and what does changing it hit? | [objects/CONTEXT.md](objects/CONTEXT.md) |
| How does flow Y work end-to-end (auth, search, attachments, setup, delete)? | [processes/_index.md](processes/_index.md) |
| I am about to change area Z — which cards and external consumers should I check? | [effects/CONTEXT.md](effects/CONTEXT.md) |
| How do I add, verify, or update a card? | [CONTEXT.md](CONTEXT.md) and [_meta/schema.md](_meta/schema.md) |
| Are all map links and indexes valid? | Run `python3 -I map/_tools/links.py .` from repo root |
