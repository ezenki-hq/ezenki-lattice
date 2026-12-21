# Ezenki Lattice in jCodeMunch

Lattice is indexed under the shared-store repository ID `ezenki-hq/ezenki-lattice`, registered from <https://github.com/ezenki-hq/ezenki-lattice>. Agents can use this index for framework interfaces, functions, types, and implementations without opening the Lattice repository. The index is a code reference; it does not add Go dependencies to a consuming project.

## Discover and search

The index is stored at `/home/codex/.code-index` in this environment. Global discovery is enabled by `"repo_visibility": "all"` in `/home/codex/.code-index/config.jsonc`. Sessions need to use this same store; this setting does not share an index across separate machines. A project or process configuration override may change discovery. Restart or reconnect an already running MCP server after changing global configuration.

In jCodeMunch, call `list_repos` to find the ID, then search with the exact ID:

```json
{"action":"list_repos"}
{"action":"search_symbols","args":{"repo":"ezenki-hq/ezenki-lattice","query":"RunLattice"}}
```

The index includes these nine independent Go modules: `core`, `data`, `http`, `event`, `admin`, `dashboard`, `data-dashboard`, `task`, and `schedule`.

## Refresh

To register or refresh from GitHub, use the jCodeMunch action:

```json
{"action":"index_repo","args":{"url":"https://github.com/ezenki-hq/ezenki-lattice"},"allow_state_change":true}
```

This updates the index to the GitHub revision. If the local checkout contains newer or additional source, refresh from that checkout with:

```json
{"action":"index_folder","args":{"path":"/workspace"},"allow_state_change":true}
```

The local-folder refresh reuses the canonical Lattice ID when the path is already associated with it. Verify the returned repository ID and commit before relying on the result. A local refresh can replace the indexed revision with the checkout revision; refresh from GitHub again to return to the remote revision. The installed CLI also supports `jcodemunch-mcp index https://github.com/ezenki-hq/ezenki-lattice` for a URL refresh, and `jcodemunch-mcp index /workspace` for a local refresh.

## Current verification

On 2026-12-21, the GitHub URL registration completed, then the local checkout refresh reconciled files absent from the fetched GitHub revision. The final index reports 200 files and 3,083 symbols at checkout commit `9716a9941fe5bfd6a3a231232586150c03d5906c`.

| Module | Search evidence |
| --- | --- |
| `core` | `RunLattice`, `ResolveDependencies`, `SetupModule`, and `RunStrategy` resolved to Core definitions. |
| `data` | `New` resolved to `data/module.go`; `Module` interface found by full-text search. |
| `http` | `New` resolved to `http/module.go`; symbols include `HTTPRouteProvider`. |
| `event` | `New` resolved to `event/module.go`; symbols include `EventProvider` and `EventListener`. |
| `admin` | `New` resolved to `admin/module.go`; `Module` interface found by full-text search. |
| `dashboard` | `New` resolved to `dashboard/module.go`; `Module` interface found by full-text search. |
| `data-dashboard` | `New` resolved to `data-dashboard/module.go`; `Module` interface found by full-text search. |
| `task` | `New` resolved to `task/module.go`; `Module` interface found by full-text search. |
| `schedule` | `New` resolved to `schedule/module.go`; `Module` interface found by full-text search; `cron.go` and `interval.go` are indexed. |

Cross-directory discovery was checked by running a fresh jCodeMunch CLI from `/tmp`; its default repository listing included the Lattice index. The existing MCP session still reported its previous `workspace` visibility setting, so reconnect it to load the global change. The index tool reported 9 files with no symbols; these are scripts, embedded frontend assets, or mockup HTML. Five additional non-Go/asset files have no symbols, while their contents remain indexed for text search.
