# Objects — Nouns of `mia`

Object cards are clustered by how an editor asks about the system, not by Go package layout. Open the cluster index first, then only the card you need.

## Clusters

| Cluster | Index | What lives here |
| --- | --- | --- |
| `core` | [core/_index.md](core/_index.md) | Domain entities & scoping: `Memory`, `Project`, `Attachment`, `Scope` |
| `runtime` | [runtime/_index.md](runtime/_index.md) | Configuration, auth session lifecycle, PocketBase HTTP client, exit-code errors |
| `surfaces` | [surfaces/_index.md](surfaces/_index.md) | CLI `App` wiring, output `Formatter`, PocketBase collection schema |

## Regenerate indexes

Run from the repository root after adding or updating any object card:

```bash
python3 -I map/_tools/index.py objects/core objects/runtime objects/surfaces
```
