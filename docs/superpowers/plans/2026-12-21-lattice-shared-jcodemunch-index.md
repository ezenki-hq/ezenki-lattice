# Lattice Shared jCodeMunch Index Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. The user requires Sol for planning and Luna for implementation, with questions blocking all further work.

**Goal:** Register Ezenki Lattice by its GitHub URL and make a complete, searchable framework index discoverable to Codex sessions in other repositories using the same index store.

**Architecture:** Use jCodeMunch's GitHub repository indexing action and persistent shared store. Enable global repository discovery, then verify complete module coverage and searches from a separate working directory. Keep the repository identity stable across refreshes.

**Tech Stack:** jcodemunch-mcp, GitHub, Go module source, global JSONC configuration.

**Spec:** The user's indexing request in this conversation; requirements reproduced below.

## Global Constraints

- Register using `https://github.com/ezenki-hq/ezenki-lattice`.
- Do not modify framework source code.
- Index Core and all included modules: `core`, `data`, `http`, `event`, `admin`, `dashboard`, `data-dashboard`, `task`, and `schedule`.
- Make the index discoverable across repositories sharing the same store.
- Verify interfaces, exported functions, types, and module implementations are searchable.
- Document the repository identifier and refresh procedure.
- Use Luna for implementation; do not execute state-changing indexing or configuration steps in Sol.
- No implementation worktree is needed for index/configuration/documentation work. Do not commit or push unless requested.

## Review Focus

- Existing stale index must not conceal missing modules; compare indexed paths with the complete source inventory.
- GitHub URL registration must actually run; an existing local index with a GitHub-shaped identifier is insufficient.
- Workspace visibility must not hide Lattice when the working directory changes.
- GitHub and local checkout revisions may differ; record which revision is indexed and explicitly reconcile missing local modules rather than silently claiming parity.
- Go modules are independent and `list_workspaces` currently returns no members; enumerate module files directly instead of relying on workspace detection.

## Planning Evidence

- Git remote: `git@github.com:ezenki-hq/ezenki-lattice.git`.
- Canonical existing repository identifier: `ezenki-hq/ezenki-lattice`.
- Current store: `/home/codex/.code-index`; global configuration: `/home/codex/.code-index/config.jsonc`.
- Existing index: 189 files, 2,918 symbols, indexed SHA `7c586319907cae5c7e5c13537cd412dc3b4a29f9`.
- Checkout SHA at planning: `9716a9941fe5bfd6a3a231232586150c03d5906c`.
- Existing index has no `schedule/` files. `get_repo_outline` reports staleness.
- `list_repos` reports visibility `workspace` and hides one other index.
- `repo_visibility: "all"` in global configuration enables discovery; exact repository IDs work in either visibility mode.
- Initial Git working tree was clean.

### Task 1: Register and fully index Lattice

**Files:** Index artifacts under `/home/codex/.code-index/`; no framework source edits.

**Interfaces:** jCodeMunch `order(action, args, allow_state_change)`; canonical repository identifier `ezenki-hq/ezenki-lattice`.

- [x] Read the executing-plans skill, inspect this plan and current Git status, and retain any unrelated user changes.
- [x] Invoked URL indexing. It succeeded for `ezenki-hq/ezenki-lattice`, but remote HEAD omitted 131 locally indexed files (950 symbols remained after pruning). No authentication issue.
- [x] Compared module trees and source files. Local refresh reported 200 files, 3,083 symbols, no file-limit skips, and nine files without symbols. `schedule/` has 11 Go files.
- [x] Refreshed `/workspace` under the canonical identifier because it contained additional current source. Final indexed SHA matches checkout `9716a9941fe5bfd6a3a231232586150c03d5906c`.
- [x] `get_repo_outline` shows all nine module directories; `get_file_tree` confirms `schedule/` files.

### Task 2: Enable and verify cross-repository discovery

**Files:** Modify `/home/codex/.code-index/config.jsonc` only as needed; temporary verification artifacts outside framework source.

**Interfaces:** Global `repo_visibility: "all"`; all sessions must use the same persistent store. Session-specific/project overrides may supersede global configuration.

- [x] Enabled global `repo_visibility: "all"`; no workspace override was found.
- [x] Used the installed CLI from `/tmp`, reading the same store without indexing the temporary directory.
- [x] Fresh CLI `list-repos` from `/tmp` includes Lattice. Search tools addressed the exact ID successfully. The preexisting MCP process still reports workspace visibility; it needs reconnection to load global config.
- [x] Symbol queries returned Core `RunLattice`, `ResolveDependencies`, `SetupModule`, `RunStrategy`, and `ModuleManager`.
- [x] Searches verified constructors/interfaces in all nine modules, plus schedule cron and interval implementations. Evidence is in `docs/jcodemunch-index.md`.

### Task 3: Document usage, refresh, and verified limits

**Files:** Create `docs/jcodemunch-index.md`; update this plan's checkboxes/evidence.

**Interfaces:** Reusable instructions for agents in any repository sharing the index store.

- [x] Documented canonical URL/ID, shared-store scope, configuration, discovery, search examples, all nine modules, and refresh calls in `docs/jcodemunch-index.md`.
- [x] Recorded final commit, timestamp, counts, search evidence, reconnection requirement, and symbol-free file limitations.
- [x] Final requirement review: URL registration, nine modules, shared-store cross-directory discovery, symbols and implementations, refresh documentation all covered. Framework source was not edited. Implementation used branch `2026-12-21-lattice-shared-jcodemunch-index`; no worktree was used.
- [x] No blockers remain for the index or documentation. Existing MCP client reconnection is needed to observe updated global visibility.

## Handoff Status

Implementation complete in Luna on `2026-12-21-lattice-shared-jcodemunch-index`. The shared store was updated outside the repository; configuration and documentation are ready for review. No implementation worktree was created.
