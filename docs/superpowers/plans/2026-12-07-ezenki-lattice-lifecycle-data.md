# Ezenki Lattice Lifecycle and Data Implementation Plan

> **For agentic workers:** Use `superpowers:executing-plans`, `superpowers:test-driven-development`, and `superpowers:verification-before-completion` to execute the approved plan inline in Luna. Track progress with the checkboxes and resume from the remaining work.

**Goal:** Add the Core setup barrier and a standalone Data module for GORM model registration, reflection, and database access.

**Architecture:** Core populates its existing `ModuleManager`, calls optional Setup methods sequentially, and starts its existing concurrent Run phase once setup succeeds. Data owns an immediately available, synchronized registry of GORM schema definitions and exposes the caller's database.

**Tech stack:** Go 1.27.0 or newer, GORM `v1.31.2`, and GORM's SQLite driver `v1.6.0` in tests. Go 1.27.3 and gcc are available in this checkout. Put `/usr/local/go/bin` on `PATH` for Go commands when needed.

**Spec:** [Approved Core Lifecycle and Data Design](../specs/2026-12-07-ezenki-lattice-lifecycle-data-design.md).

## Global constraints

- Keep separate `core/go.mod` and `data/go.mod` projects. Core uses the standard library. Data depends on Core and GORM and stays independent of consumers. No root Go module or required Go workspace.
- Build `data/` from the checkout using `require github.com/ezenki-hq/ezenki-lattice/core v0.0.0` and `replace github.com/ezenki-hq/ezenki-lattice/core => ../core`. Explain external consumer resolution and the publication dependency on a resolvable Core version.
- Setup and Run are the two lifecycle stages. Setup order is unspecified. Application owners supply the configured database and own connection handling, migrations, and provisioning.
- Registration is a Setup operation by caller contract. Use GORM for database operations, schema parsing, and GORM field addressing. Keep reflection focused on native Go value access and assignment.
- Keep the existing Core, repository, and Docker conventions. Follow the Superpowers worktree skill at execution. Preserve the approved design and current plan in the working copy. Record focused Git checkpoints when an author identity is available. If a worktree is used, report its merge status and offer integration at handoff.

## Review focus

- Cancellation must prevent Run even if an interrupted Setup returns nil. Task 1 also covers a late Setup error and a parent cancelled before Setup starts.
- Failed registration must publish no entries. A duplicate key arriving concurrently has exactly one winner. Task 2 tests both.
- Raw reads must preserve valid Go values for serialized fields and leave unset embedded pointers alone. Task 3 tests both.
- An incompatible bulk assignment must leave the instance unchanged, including an unset embedded pointer. Task 3 tests this with valid and invalid entries in the same map.
- Dynamic instances must still invoke model hooks and retain their exact Go types through a real database round trip. Task 4 tests both.

## Tasks

### Task 1 — Core Setup and Run lifecycle

**Files:** Add `core/setup_test.go`. Update `core/manager.go`, `core/lattice.go`, and `core/README.md`. Preserve the existing runner tests in `core/lattice_test.go`.

**Interface:** Add `type SetupModule interface { Setup(ctx context.Context, manager *ModuleManager) error }` alongside the existing `Module`.

- [x] Write lifecycle tests with `testing/synctest` and callback-backed test modules.
  - `TestRunLatticeSetupBarrier` registers two Setup-capable modules and one Run-only module. Block Setup callbacks behind a gate and assert that exactly one enters before release and no Run callback enters. Each Setup can look up all three registrations. Both Setup callbacks use the same manager and derived context as Run. Once released, all three concurrent Run callbacks observe both completed setups. Drive shutdown through parent cancellation.
  - `TestRunLatticeSetupFailure` makes Setup for key `"broken"` return a sentinel while context is live. Assert `errors.Is`, the key and setup phase in the error, zero Run invocations, and cancellation of the derived context. Exercise `context.Canceled` as an independent Setup error while the parent is live.
  - `TestRunLatticeSetupCancellation` gates an active callback after cancelling the parent and proves Lattice waits for its return. For both nil and sentinel callback results, assert `RunLattice` returns nil, remaining Setup callbacks stay uncalled, and zero Run callbacks enter. A pre-cancelled parent with Setup-capable registrations skips both callbacks. Existing Run-only tests keep their assertions for pre-cancellation and cleanup.
  - `TestRunLatticeSetupValidatesFirst` includes a valid Setup-capable module and a typed nil module. Assert the nil module key appears in the error and zero Setup and Run callbacks enter.
- [x] From `core/`, run `go test -count=1 -run '^TestRunLatticeSetup' ./...` and observe failures for the missing lifecycle behavior.
- [x] Add the optional interface and perform setup after validation, snapshot, and context derivation. Check cancellation before invoking Setup and after the phase for applications with Setup methods. Observe cancellation before classifying a Setup result. Wrap active setup failure with `fmt.Errorf("module %q setup: %w", key, err)`. Leave the existing concurrent Run body and shutdown error handling in place. Document the lifecycle, the shared registry, unspecified setup order, and cancellation in the Core README and Go doc.
- [x] Run `go test -count=1 ./...` from `core/` and confirm all old and new tests pass.
- [x] Record the Core checkpoint.

### Task 2 — Isolated Data module, registry, and schema

**Files:** Create `data/go.mod`, `data/go.sum`, `data/module.go`, `data/model.go`, and `data/module_test.go`.

**Interfaces:** `func New(db *gorm.DB) (Module, error)`. `Module` embeds `core.Module` and exposes `AddModels(map[string]any) error`, `GetModel(string) (*ModelDefinition, bool)`, `GetModels() map[string]*ModelDefinition`, `FindModelsByInterface(reflect.Type) (map[string]*ModelDefinition, error)`, and `GetDB() *gorm.DB`. Add `ModelDefinition.Key() string`, `Type() reflect.Type`, and `Schema() *schema.Schema`.

- [x] Set up the independent Go module and dependencies. In test code, open the official SQLite driver in memory, constrain it to one database connection, and close the caller-owned SQL handle with `t.Cleanup`. Use external package `data_test` for public API coverage.
- [x] Write the registry tests before implementation.
  - `TestNew` rejects nil and zero-value GORM databases and keeps pointer identity with a configured instance. The registry starts empty and mutable results can be written to without affecting the registry.
  - `TestModelRegistration` registers value and pointer prototypes, including the same Go type under two keys and one empty key. Assert definition key/type, exact lookup and missing lookup, and that deleting or replacing a result entry does not change a subsequent lookup. Configure a table prefix and singular naming and assert the expected schema table `app_article` and `Title` column `headline`. Verify the custom `admin` tag is `label=Title` and the DB parses the same schema for the model.
  - `TestInvalidModelRegistration` exercises nil, typed nil `*Article`, scalar, slice, `**Article`, and a struct whose invalid relationship produces a GORM schema error. Each failure names the rejected key, and neither a failed parse nor a batch containing a duplicate may register an otherwise valid sibling. Check that the original duplicate definition stays intact.
  - `TestFindModelsByInterface` uses models with value receivers, pointer receivers, and no matching method. Assert both matches by their registry keys, independent result maps, empty match results, and descriptive errors for nil and concrete reflection types.
  - `TestConcurrentRegistryAccess` races multiple distinct registrations with readers exercising all lookup methods, then attempts the same key from two goroutines. Assert all distinct registrations succeed and exactly one duplicate attempt succeeds.
- [x] From `data/`, run `go test -count=1 -run '^(TestNew|TestModelRegistration|TestInvalidModelRegistration|TestFindModelsByInterface|TestConcurrentRegistryAccess)$' ./...` and observe the missing API failure.
- [x] Implement the public API. Initialize the private map in `New`, implement `Run` as a successful no-op, and use a GORM statement bound to the configured DB to parse each canonical struct type. Prepare each batch, then hold the registry's write lock across duplicate checks and publication. Use read locks and allocated result maps for discovery and lookup. Use the pointer-to-struct method set for interface matching, which includes the value receiver methods. Keep model definition fields private and document the schema as shared metadata.
- [x] Run `go mod tidy` and the focused tests from `data/`, then run the registry concurrency test with `go test -race -count=10 -run '^TestConcurrentRegistryAccess$' ./...`.
- [x] Record the Data registry checkpoint.

### Task 3 — Dynamic model instances and Go field access

**Files:** Update `data/model.go`. Add `data/model_test.go`.

**Interfaces:** On `*ModelDefinition`, add `New() any`, `NewSlice() any`, `GetValue(instance any, field string) (any, error)`, `SetValue(instance any, field string, value any) error`, `GetValues(instance any) (map[string]any, error)`, and `SetValues(instance any, values map[string]any) error`.

- [x] Write field and instantiation tests before implementation.
  - `TestModelInstantiation` asserts distinct `*Article` allocations with independent writes and a usable `*[]Article` from `NewSlice`.
  - `TestModelFieldValues` asserts value and pointer reads, exact Go field names, a bulk round trip, a nil pointer assignment, raw Go map values for a `serializer:json` field, and Go writes to a field with GORM read-only permissions. Include distinct promoted Go names mapped to one column and check each is resolved by its own name. The DB column name, wrong case, ignored field, and relationship must return unknown-field errors and be absent from bulk reads.
  - `TestEmbeddedModelFields` exercises a value embed and a pointer embed mapped with `embeddedPrefix`. Reading the unset pointer's field returns nil without allocating. Setting a mapped field allocates the pointer and updates the native model. The prefix appears in the GORM column rather than the Go field name.
  - `TestInvalidFieldOperations` exercises nil, typed nil, wrong model type, and value arguments on writes. Wrong field value types and nil for a scalar produce descriptive errors. An invalid `SetValues` batch must leave ordinary fields and unset embedded pointers unchanged. Include unknown field and type-mismatch batches.
- [x] From `data/`, run `go test -count=1 -run '^(TestModelInstantiation|TestModelFieldValues|TestEmbeddedModelFields|TestInvalidFieldOperations)$' ./...` and observe the missing API failure.
- [x] Implement dynamic access using the registered type and schema. Instantiate `*T` and `*[]T` using reflection. Validate instance type and mutability before addressing fields. Resolve eligible Go names through `FieldsByName` for both single and bulk operations. Read the raw field by following GORM's `StructField.Index` path, interpreting negative indices as pointer embeds and stopping with nil at an unset embed. Validate assignment using Go type assignability. Apply the checked values through GORM's `ReflectValueOf` with ordinary reflection assignment, using a typed zero for nil. Validate a bulk write before applying values. Add Go doc comments for all public methods.
- [x] Run the focused Data tests again and confirm they pass.
- [x] Record the dynamic model checkpoint.

### Task 4 — Core and GORM integration and documentation

**Files:** Add `data/integration_test.go` and `data/README.md`. Update `README.md`.

**Interfaces:** Use `core.RunLattice`, `(*core.ModuleManager).FindModules[data.Module]()`, and the Data APIs from Tasks 2 and 3.

- [x] Write `TestCoreDataGORMIntegration` against a caller-configured in-memory SQLite database. The test owns `AutoMigrate` and connection cleanup. A registration module discovers Data and adds `Article` during Setup. A consumer discovers the registration in Run, performs a typed `Create`, uses `New()` and `SetValues` for a dynamic `Create`, reads a dynamic instance with `First`, and queries `NewSlice()` with `Find`. Assert actual Go types, field values, both rows, and a real `BeforeCreate` hook effect on both writes. Use parent cancellation for a normal Run exit and a bounded context so a lifecycle regression cannot leave the test hanging.
- [x] Run `go test -count=1 -run '^TestCoreDataGORMIntegration$' ./...` from `data/`. Tasks 1–3 should already cover the production behavior required by this test. If the test exposes a missing behavior, preserve the failing assertion before fixing it and rerun the owning unit tests.
- [x] Add Data README documentation for construction, checkout dependency resolution, Setup registration, Run discovery, optional model interfaces, raw field assignment, and database ownership. Include a minimal complete Go program using the same Setup/Run discovery path and typed and dynamic GORM operations, with SQLite setup and migrations in application code. Link Data from the root README and include formatting, race, and test commands.
- [x] Extract and run the README Go example in a temporary application module with local replacements for both projects, the pinned dependencies, and its own `go.mod`. Assert normal exit and the expected query output. Clean up the temporary module.
- [x] Record the integration and documentation checkpoint.

### Task 5 — Verify the full implementation

- [x] From each of `core/` and `data/`, run `gofmt -l .`, `go mod tidy -diff`, `go test -count=1 ./...`, `go test -count=1 -race ./...`, and `go vet ./...`. Expect empty formatting and tidy output and successful test and vet exits. Check `git diff --check` and review all changed and new files.
- [x] Confirm Core has no external dependencies and that the Data package's production import graph contains no SQLite driver. Re-index the implementation with jCodeMunch and inspect the new lifecycle and Data symbols against the approved API.
- [x] Use the Superpowers review skill for a final review. Compare each completed task and original requirement with the actual implementation, tests, and documentation. Fix and reverify any discrepancy. Record the results and worktree status, including whether it has been merged.
