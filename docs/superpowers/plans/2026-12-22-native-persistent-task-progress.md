# Native persistent Task progress

Updated: 2026-12-22. Sol planning complete; Luna implementation has not started.

## Authorization and handoff

The user approved the native persistent Task design after explicitly requiring the existing Data module. Database operations required by Task must be added to Data. The user requires Sol for planning and Luna for implementation and switches the model personally. The implementation plan is ready for review; wait for the user's response/model switch before product edits.

- Design: `docs/superpowers/specs/2026-12-22-native-persistent-task-design.md`.
- Plan: `docs/superpowers/plans/2026-12-22-native-persistent-task.md`.
- Planning checkout: `/workspace`, branch `main`.
- No implementation worktree has been created; no merge action is applicable yet.
- No product code, dependencies, or database schema has been changed during planning.

## Completed planning

- [x] Read the superpowers using/brainstorming/writing-plans skills.
- [x] Review existing Task/Data code, tests, examples, lifecycle strategies, and current documentation.
- [x] Use jcodemunch route, ranked context, and TaskPublisher/TaskOptions blast-radius analysis; cross-check indexed findings against the checkout.
- [x] Write and commit the design; required independent builder check reported nothing important left.
- [x] Correct the design to make Data mandatory and record user approval.
- [x] Write/self-review a complete implementation plan with fixed interfaces, ordered testable tasks, full requirement coverage, and a final implementation audit.

## Implementation checklist

- [ ] Baselines and implementation checkout/worktree setup in Luna; record path, branch, base commit and baseline results.
- [ ] Task 1: Data atomic mutation, bounded delete, database clock, transaction validation.
- [ ] Task 2: Data transactional notifications and PostgreSQL listener lifecycle.
- [ ] Task 3: Task model, native store, options/config, retry policy.
- [ ] Task 4: Existing publishing preserved; synchronous PublishTx.
- [ ] Task 5: Shared execution capacity, handlers, routing and polling.
- [ ] Task 6: Heartbeats, fenced results, recovery and retention.
- [ ] Task 7: Native module/lifecycle integration, distributed/crash tests, River code/dependency removal.
- [ ] Task 8: Public documentation/examples, complete verification and requirement mapping.
- [ ] Final report including worktree merge state and merge option if applicable.

## Evidence and remaining work

Planning documents pass `git diff --check`. No product tests have been run during planning. Establish baselines during implementation and record exact commands/results here; PostgreSQL tests must run in required mode and cannot be counted as verified when skipped. Go may need `/usr/local/go/bin` added to PATH.

All implementation tasks remain. After the user reviews the plan and switches to Luna, execute the plan through completion; update this file and plan checkboxes after each task. Continue tool execution after interruptions from the first unfinished task. Do not treat phase completion, compaction, or context limits as task completion. When asking any user question, stop all work immediately and wait for the response.
