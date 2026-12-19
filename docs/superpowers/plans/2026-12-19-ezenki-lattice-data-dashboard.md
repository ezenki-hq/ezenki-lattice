# Ezenki Lattice Data Dashboard Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the optional Data Explorer module using the approved mockup, existing admin portal, and registered GORM models.

**Architecture:** Keep Data's registration interface intact and add an optional registration descriptor for dashboard exclusions. A separate `datadashboard` module contributes one component and existing Admin permission definitions. Request-local policy compilation, typed GORM operations, sanitized presentation objects, and HTMX workspace rendering implement the explorer and drawers without another registry, portal, or permission system.

**Tech Stack:** Go 1.27, GORM 1.31.2, existing Core/Data/Admin/Dashboard/HTTP modules, Chi 5.5.0, html/template, portal-provided HTMX/Alpine, independently compiled prefixed Tailwind CSS, SQLite integration tests, Playwright browser tests.

**Spec:** `docs/superpowers/specs/2026-12-19-ezenki-lattice-data-dashboard-design.md` (user approved).

**UI reference:** `docs/mockups/data-dashboard-mockup/` (user approved). Keep the existing admin shell. Do not port its fictional model registry or client-side database logic.

## Global Constraints

- Separate optional Go module at `data-dashboard/`, import path `github.com/ezenki-hq/ezenki-lattice/data-dashboard`, package `datadashboard`.
- No standalone portal, ORM, model registry, validation framework, schema management, migrations, SQL editor, or extra authentication/permission system.
- Ordinary registrations require no dashboard interface or configuration and permit all CRUD operations, subject to existing admin permissions and schema field permissions.
- `data.Module.AddModels(map[string]any) error` keeps its signature; all six Admin model registrations are excluded from this dashboard.
- Unknown and excluded models return 404. Exclusions and sensitivity follow physical table aliases.
- Read permission is required for every record page and endpoint; each mutation additionally requires its operation permission.
- Shared GORM schemas are read-only. All discovery must respect unspecified Setup order.
- Stored sensitive values never cross the presentation boundary, including HTML, schema inspection, relationship options, error text, URLs, and renderer inputs.
- Pagination: 8 default; UI choices 8, 15 and 25; endpoint maximum 100. Bulk selection limit: 100.
- Component ID `data`; navigation/title `Data Explorer`; subtitle `Browse and manage records in registered data models.`
- Forms, queries, relationships, selection and generated values follow the approved spec; no client-side record querying or full related-table downloads.
- Commit compiled embedded assets and lockfiles. Ordinary consumers build and run using Go only.
- User questions are blocking: after asking one, stop all work until answered. Sol plans; Luna implements after the user switches models.

## Review Focus

1. A differently named Go struct maps an existing sensitive/excluded table: policy must remain protective (Tasks 4 and 8).
2. A submitted zero or NULL has a model/database default: preserve the explicit value while running typed hooks and leaving shared schema unchanged (Task 6).
3. Attaching/detaching a relationship changes a restricted target FK: reject and roll back every owner/target change (Task 7).
4. Reissued randomized record tokens differ across renders: reconcile selection by internal decoded identity, and prevent cross-model selection (Tasks 8 and 9).
5. An edit drawer targets a related model while the background list has filters or loses its last row: mutate the correct model and restore usable URL/page state (Tasks 8–10).

## Execution and durable progress

The requested execution model is Luna; do not implement in Sol. Before coding, read the approved spec, this entire plan, applicable AGENTS instructions, and the selected execution skill. Use jcodemunch for impact searches, with direct `rg`/reads as the authority when an index is stale. Its index was refreshed during planning; Go package-level references can still be incomplete.

At implementation start create `docs/superpowers/plans/2026-12-19-ezenki-lattice-data-dashboard-progress.md` recording branch/worktree, selected execution method, task checkboxes, verification commands/results, and the next exact action. Update it and this plan's checkboxes after completed tasks. Context compaction, a task boundary, or a milestone is not completion. Resume unfinished tasks after interruption. Never say implementation is continuing unless tool execution resumes.

No worktree was created during planning. If using one during implementation, follow using-git-worktrees, keep all writes/tests in it, and report whether it was merged at completion with an option to merge. Commit task-owned files by explicit path, preserving unrelated changes. Do not alter the reference mockup to make visual comparisons pass.

## File map and dependency order

| Files | Responsibility |
| --- | --- |
| `data/registration.go`, `data/module.go` | Optional descriptor and immutable exclusion flag |
| `admin/module.go` | Exclude all owned models during registration |
| `data-dashboard/module.go`, `config.go`, `component.go`, `embed.go` | Lifecycle, permissions, component and embedded resources |
| `metadata.go`, `policy.go`, `projection.go`, `renderers.go` | Optional public metadata/renderers, request-local effective policy, safe presentation |
| `keys.go`, `query.go` | Opaque complete key tuples and typed database queries |
| `fields.go`, `binding.go`, `create_defaults.go`, `records.go`, `errors.go` | Conversion, omission/null/default states, typed CRUD and safe failures |
| `relationships.go` | Schema reference mapping, bounded lookup/read/write behavior |
| `state.go`, `handlers.go`, `record_handlers.go`, `relationship_handlers.go`, `views.go` | URLs, route enforcement, request orchestration and workspace DTOs |
| `templates/explorer.gohtml`, `models.gohtml`, `records.gohtml`, `schema.gohtml`, `drawer.gohtml`, `fields.gohtml`, `relationships.gohtml`, `confirm.gohtml` | Component content, including server-rendered drawer and selector state |
| `frontend/app.css`, `frontend/app.js`, `scripts/build.mjs`, `static/dist/app.css`, `static/dist/app.js` | Prefixed Tailwind and component-only interaction code |
| `examples/server/main.go`, `examples/models/models.go`, `browser/*`, `scripts/verify-go-only.sh`, `README.md` | Real sample, acceptance/asset checks and consumer documentation |

Every new Go behavior file gets the focused `_test.go` file named in its task. Helpers belong to the task that first needs them; do not create a general repository framework. Tasks 1–4 establish registration/lifecycle/policy; 5–7 implement queries/CRUD/relations; 8–9 connect routes and the reference UI; 10 verifies the complete product and documentation.

### Task 1: Preserve registration compatibility and carry exclusions

**Files:** Create `data/registration.go`, `data/registration_test.go`; modify `data/module.go`, `data/README.md`.

**Interfaces:** Produce `type ModelRegistration struct { Model any; DashboardExcluded bool }` and `func (*ModelDefinition) DashboardExcluded() bool`. Existing Data methods and model helper behavior remain unchanged.

- [x] **Write failing tests** `TestModelRegistrationDescriptor`, `TestRegistrationDescriptorAtomicity`, `TestDescriptorPreservesTypedHelpers`. Include these cases in table tests:

```go
// map value                                excluded / valid
Article{}                              // false / true
data.ModelRegistration{Model: Article{}, DashboardExcluded: true} // true / true
&data.ModelRegistration{Model: &Article{}} // false / true
data.ModelRegistration{Model: nil}      // invalid
(*data.ModelRegistration)(nil)          // invalid
data.ModelRegistration{Model: data.ModelRegistration{Model: Article{}}} // invalid
```

Assert Type/Schema/New/NewSlice/interface discovery still describe Article, schema pointer identity is retained, wrapped invalid models and duplicates publish no siblings, and descriptor mutation after registration cannot change the stored flag. Extend concurrent registry coverage to mixed plain/wrapped registrations.
- [x] **Run failing tests:** `cd /workspace/data && /usr/local/go/bin/go test ./... -run 'Test(ModelRegistrationDescriptor|RegistrationDescriptorAtomicity|DescriptorPreservesTypedHelpers)'`; expect missing descriptor/accessor failures.
- [x] **Implement** descriptor unwrapping before existing type/schema parsing; save the boolean in ModelDefinition at publication. Reject nested descriptors, including pointer nesting. Do not change schema metadata or broaden the Module interface. Document included-by-default behavior and descriptor examples.
- [x] **Verify:** Data `go test ./...`, `go test -race ./...`, `go vet ./...` pass.
- [x] **Commit:** `feat(data): support dashboard exclusions during model registration`.

### Task 2: Make Admin own its model exclusions

**Files:** Modify `admin/module.go`, `admin/module_test.go`, `admin/README.md`.

**Interfaces:** Consume Task 1 descriptor/accessor. Admin's public provider and `Models() []any` remain unchanged.

- [x] **Write failing tests** `TestAdminModelsExcludedFromDashboard`, `TestAdminPreRegistrationExclusion`. For all six model keys assert `definition.DashboardExcluded() == true`, ordinary Data access still works, and migrations still use the original structs. Pre-register matching types with excluded true and false: true starts successfully; false returns an error naming that registration and required exclusion. Retain incompatible-type collision coverage and verify Admin authentication/roles continue working.

```go
// Within TestAdminModelsExcludedFromDashboard after successful Core Setup:
for key, definition := range store.GetModels() {
    if strings.HasPrefix(key, "admin.") && !definition.DashboardExcluded() {
        t.Fatalf("Admin model %q is dashboard-accessible", key)
    }
}
```

- [x] **Run failing tests:** Admin `go test ./... -run 'TestAdmin(ModelsExcludedFromDashboard|PreRegistrationExclusion)'`; expect false flags/incorrect Setup acceptance.
- [x] **Implement** excluded wrappers in Admin Setup and reject non-excluded matching pre-registration after its existing type check. Preserve migration checks and bootstrap behavior. Explain pre-registration compatibility in the README.
- [x] **Verify:** Admin `go test ./...`, `go test -race ./...`, `go vet ./...` pass.
- [x] **Commit:** `feat(admin): exclude owned models from the data dashboard`.

### Task 3: Add the optional module through existing component APIs

**Files:** Create `data-dashboard/go.mod`, `go.sum`, `config.go`, `module.go`, `component.go`, `embed.go`, `templates/explorer.gohtml`, `module_test.go`, `integration_test.go`, `test_helpers_test.go`.

**Interfaces:**

```go
type Config struct {
    DataModuleKey string
    PermissionNamespace string // default "data-dashboard"
    RecordKeySecret []byte     // absent or exactly 32 bytes; snapshot input
}
type Module interface {
    core.Module
    core.SetupModule
    dashboard.ComponentProvider
    admin.AdminPermissionProvider
}
func New(Config) (Module, error)
```

The module owns a stable private `component` returned before Setup and a selected `data.Module` published by Setup. New creates its standard-library AEAD key (Task 5 supplies token encoding); absent secret uses secure randomness. Config validates a nonblank safe permission namespace and snapshots the key. Setup requires its registration key to equal the namespace, selects Data by key or unique provider, and requires exactly one registered dashboard.Module, failing ambiguous portal dependencies rather than duplicating the component.

- [x] **Write failing tests** `TestModuleConfiguration`, `TestComponentBeforeSetup`, `TestOptionalModuleIntegration`. Assert stable component ID `data`, navigation label/title/subtitle, four namespace-prefixed permission definitions before Setup, missing/ambiguous/wrong-key failures, custom namespace success, a real protected route under `/ops/lattice/components/data/`, no HTTPRouteProvider assertion, and absent-module startup without explorer navigation/routes. Test registration before module Setup using a capturing test dashboard provider; invoke captured handlers after all Setup has finished. Use real Core/Admin/Data/Dashboard in end-to-end fixtures, migrated temporary SQLite with foreign keys on, cookie jar/TLS, real CSRF and existing role grants.

```go
// TestComponentBeforeSetup: call twice before Setup, using the same New result.
first, second := module.GetDashboardComponents(), module.GetDashboardComponents()
if len(first) != 1 || first[0] != second[0] || first[0].ID() != "data" {
    t.Fatal("component identity depends on Setup")
}
```

- [x] **Run:** new module tests must fail before module implementation. Create go.mod only as required to run its first tests, with local replacements for Core/Data/Admin/Dashboard/HTTP/Event. Reuse checked-in dependency versions: GORM 1.31.2, SQLite 1.6.0, Chi 5.5.0; no root go.work or change to existing dependency direction.
- [x] **Implement** module lifecycle/component, minimal safe index template and embedding. Register GET `/` behind `<namespace>.read`; handlers capture module state without reading Data during route registration. Run waits for context cancellation. Use existing ComponentContext.Render/RequirePermissions. Metadata/renderer discovery is added in Task 4, substantive handlers in Task 8, and assets in Task 9; no empty distribution placeholders.
- [x] **Verify:** new module `go test ./...` and `go vet ./...` pass; existing Dashboard suite passes with the module omitted.
- [x] **Commit:** `feat(data-dashboard): register optional authenticated explorer component`.

### Task 4: Compile effective metadata and enforce the presentation boundary

**Files:** Create `metadata.go`, `policy.go`, `projection.go`, `renderers.go` and corresponding four test files; modify `module.go` for renderer discovery.

**Interfaces:** Implement the spec's exact public MetadataProvider, ModelMetadata (including Description/RecordLabelField), Operations, SortField, FieldMetadata and Option declarations. Define renderer DTOs without raw record/schema pointers:

```go
type FieldInfo struct {
    Name, Label, Kind, Input string
    GoType reflect.Type
    Required, Nullable, ReadOnly, Sensitive, Generated bool
    Options []Option
}
type FieldView struct {
    Field FieldInfo
    Value, Mode, Name string // sanitized display/control value; mode is table/detail/create/edit
}
type FieldInput struct { Field FieldInfo; Raw string; Null bool }
type FieldRenderer interface {
    Render(context.Context, FieldView) (template.HTML, error)
    Parse(context.Context, FieldInput) (any, error)
}
type FieldRendererProvider interface {
    GetDataDashboardFieldRenderers() map[string]FieldRenderer
}
```

Private types: `modelPolicy` owns Definition, effective Meta/Operations, scalar Fields/ByName, relationship metadata, Excluded and safe configuration error; `fieldPolicy` owns FieldInfo and its read-only *schema.Field. `buildPolicies(map[string]*data.ModelDefinition, map[string]FieldRenderer) map[string]*modelPolicy` builds an ephemeral request snapshot, not a second registry. `projectField(context.Context, *fieldPolicy, any, string, map[string]FieldRenderer) (FieldView, template.HTML, error)` reads an instance only internally and returns sanitized output. Private query/record code may hold typed records; templates/renderers may not.

- [x] **Write failing tests** `TestMetadataDefaultsAndOverrides`, `TestPolicyAliasProtection`, `TestSensitiveProjection`, `TestRendererDiscoveryAndBoundary`. Assert default CRUD all true, explicit operation allowlist, nil versus empty field/search lists, pointer/value receiver metadata, labels from existing admin tags, descriptions, safe label fallback, schema permissions/generated fields, invalid configuration isolation and no schema mutation. Same table/different struct/different field name must inherit sensitivity by DB column; exclusion follows type/table aliases; invalid sensitivity metadata disables access to that table. Secrets must yield exactly `••••••••` in views, an empty input value, and zero custom Render calls. A normal renderer receives only its safe scalar value; duplicate/nil/unknown renderer names fail safely. Provider key `billing` plus local name `money` resolves as `billing.money`; discover/copy provider maps in sorted module-key order during Setup.

```go
// TestSensitiveProjection: project the seeded sensitive field in detail mode.
if view.Value != "••••••••" || customRenderCalls != 0 {
    t.Fatal("sensitive detail crossed the renderer boundary")
}
// Repeat in edit mode: view.Value must equal "" and customRenderCalls remain 0.
```

- [x] **Run:** `go test ./... -run 'Test(Metadata|Policy|SensitiveProjection|Renderer)'`; expect missing types/policy failures.
- [x] **Implement** metadata parsing, monotonic tag/schema restrictions, union-by-table sensitivity/exclusion, label selection and scalar projection. Never pass default expressions, raw GORM fields, GetValues maps, nested records or unknown struct String methods to rendering. Custom Render HTML is trusted module output; document escaping responsibility later. Shared metadata/schema stays immutable; copy option slices. Canonicalize duplicate registrations deterministically for relationship lookup, preferring exact target type among eligible definitions. Keep policy code independent from HTTP and SQL construction.
- [x] **Verify:** focused tests, new module `go test -race ./...`, `go vet ./...` pass.
- [x] **Commit:** `feat(data-dashboard): compile model policy and sanitize field rendering`.

### Task 5: Implement complete record identities and database-backed queries

**Files:** Create `keys.go`, `query.go`, `fields.go`, `keys_test.go`, `query_test.go`, `fields_test.go`.

**Interfaces:** Private `keyCodec` wraps the New-created cipher.AEAD; `Encode(*data.ModelDefinition, any) (string, error)` and `Decode(*data.ModelDefinition, string) (map[string]any, error)` use every schema primary field. Define `querySpec { Page, PerPage int; Search string; Filters []filterSpec; Sort []SortField }`, `filterSpec { Field, Op, Value string }`, `queryResult { Records []any; Total int64; Page int }`. Produce `parseQuery(url.Values, *modelPolicy) (querySpec, error)`, `queryRecords(context.Context, *gorm.DB, *modelPolicy, querySpec) (queryResult, error)` and `findRecord(context.Context, *gorm.DB, *modelPolicy, map[string]any) (any, error)`. Shared private conversion `parseScalar(*fieldPolicy, string, bool) (any, error)` lives in fields.go and handles typed scalars/nulls; Task 6 extends this file for form/render-specific conversion rather than duplicating query and binding parsers.

- [x] **Write failing tests** `TestRecordKeys`, `TestRecordQueries`, `TestQueryInputRejection`, `TestQueryUsesDatabaseLimits`. Test unsigned/integer/string/composite/zero-valued key parts, custom scalar text/valuer encodings supported by GORM, sensitive keys absent from URL token text, same-secret cross-instance decoding, wrong model, changed/oversized/malformed/incomplete token rejection, no-key safe diagnostic, and every WHERE key component. Test default 8 rows, 15/25/100 sizes, 0/negative/101/conflicting/overflow rejection, filtered totals, out-of-range page clamp, stable tie breakers and SQL LIMIT/OFFSET. Literal `%`, `_`, backslash and quotes must search as data; invalid field/operator/sort identifiers must never enter SQL. NULL equality/ranges and typed boolean/date/numeric filters must be correct; sensitive/unreadable search/filter/sort must be rejected/excluded. Use a test query callback to assert bounded database fetches and no whole-table in-memory pagination.

```go
// TestRecordQueries: seed 26 rows, request default query without filters.
if result.Total != 26 || len(result.Records) != 8 || result.Page != 1 {
    t.Fatalf("incorrect default page: total=%d rows=%d page=%d", result.Total, len(result.Records), result.Page)
}
// With Page=99 and PerPage=8, expect Page=4 and exactly 2 records.
```

- [x] **Run:** `go test ./... -run 'Test(RecordKeys|RecordQueries|Query)'`; expect missing query/codec failures.
- [x] **Implement** standard-library AES-GCM with random nonces and a versioned tuple payload bound to the model key/type/table as authenticated context, using RawURLEncoding. Cap tokens at 16 KiB and validate tuple field names/order/type conversions against the current definition; use established primitives without custom cryptographic algorithms. Preserve empty/slashed registration keys as data. Use `clause.Column`, bound comparisons and grouped OR search expressions; request input cannot supply SQL. Filter operator values: `eq`, `ne`, `lt`, `lte`, `gt`, `gte`, `contains`, `isnull`, `notnull`. Query encoding is fixed in Task 8. COUNT before Find; clamp pages after count and append eligible primary-key tie breakers. Fetch only necessary scalar columns plus identity and relationship reference columns, and keep every sensitive identity internal to codec/projection.
- [x] **Verify:** focused tests and new module `go test -race ./...`, `go vet ./...` pass.
- [x] **Commit:** `feat(data-dashboard): add opaque record keys and server-side queries`.

### Task 6: Bind generated inputs and preserve typed CRUD semantics

**Files:** Create `binding.go`, `create_defaults.go`, `records.go`, `errors.go` and corresponding tests; extend Task 5's `fields.go`/`fields_test.go`; modify `module.go` to install the scoped create callback.

**Interfaces:** Private `recordInput { Values map[string]any; Columns []string; Relations map[string]relationInput; SafeValues, States map[string]string }`; `relationInput { State string; Tokens, AddTokens, RemoveTokens []string }`. Produce `bindRecord(context.Context, *modelPolicy, url.Values, string, map[string]FieldRenderer) (recordInput, error)`, `parseField(context.Context, *fieldPolicy, FieldInput, map[string]FieldRenderer) (any, error)`, `createRecord(context.Context, *gorm.DB, *modelPolicy, recordInput) (any, error)`, `updateRecord(context.Context, *gorm.DB, *modelPolicy, map[string]any, recordInput) (any, error)`, `deleteRecords(context.Context, *gorm.DB, *modelPolicy, []map[string]any) error`. Passed DB may already be a transaction. Define safe `operationError { Status int; Code, Message string; Fields map[string]string }`; no raw DB/hook/renderer error becomes its Message.

Form contract: `field.<GoName>` scalar input, `state.<GoName>=value|default|null|keep`. Default applies only on creation and means omission; keep applies on editing and means preserve. Boolean checkboxes pair with value state so absent checkbox means false, without duplicate hidden/checkbox values. Nonempty sensitive value replaces; an empty sensitive value preserves unless `replace.<GoName>=1` or explicit nullable null is supplied. Relation fields use the separate Task 7 contract. Reject contradictory states, duplicate scalar values, unknown/forbidden fields, and unassignable renderer outputs before any write. SafeValues never contains sensitive input.

- [x] **Write failing tests** `TestFieldBinding`, `TestExplicitDefaultStates`, `TestTypedCRUD`, `TestCreateDefaultHookSemantics`, `TestBulkDeleteRollback`, `TestSafeOperationErrors`. Cover strings/text, signed/unsigned widths and overflow, finite floats, booleans, time/date, enum allowlists, JSON map/struct/raw bytes with GORM serializers, pointers/sql.Null* values, embedded pointer fields and custom Parse results. Assert omitted defaults work while explicit `false`, `0`, `""`, NULL survive create and update. Before/AfterCreate/Update/Delete hooks must run once with correct values; unsupported types render a diagnostic instead of panic. Mutation attempts on read-only/generated/schema-forbidden fields never run custom Parse or alter DB. Sensitive blank preserves, nonempty replaces, explicit empty replaces, nullable NULL clears, and failed inputs are absent from SafeValues/errors. Partial composite keys cannot update/delete. Bulk missing/constraint/hook failure rolls back all rows, duplicate selections are deduplicated, empty/>100 rejected, and soft deletion stays scoped.

```go
// TestExplicitDefaultStates: test model has defaults true, 7, "fallback", "nick".
// Explicitly submit false, 0, empty string, NULL; reload through ordinary GORM.
if got.Active || got.Rank != 0 || got.Name != "" || got.Nick != nil {
    t.Fatal("explicit zero/NULL input was replaced by defaults")
}
// A second create using default states must yield true, 7, "fallback", "nick".
```

- [x] **Run:** `go test ./... -run 'Test(FieldBinding|ExplicitDefaultStates|TypedCRUD|CreateDefaultHookSemantics|BulkDeleteRollback|SafeOperationErrors)'`; expect absent binder/CRUD failures.
- [x] **Implement binding/conversion** through existing ModelDefinition accessors, standard reflection/scanner/text/JSON conversion, and renderer Parse. Apply database/model validation only via existing typed hooks and constraints. Unsupported types stay visible read-only without custom parsing. Errors are safe field/type/constraint categories; never concatenate raw errors or submitted values into responses.
- [x] **Implement explicit-zero creation** using one named GORM create callback installed during Setup, before `gorm:create` and after typed BeforeCreate hooks. Callback name: `lattice:data-dashboard:explicit-create`; per-statement setting: `lattice:data-dashboard:explicit-fields`. For tagged dashboard statements only, clone Statement.Schema and affected schema.Field descriptors/maps/slices; wrap each explicitly supplied field's ValueOf so its existing value is considered supplied even when zero/NULL. Keep serializers' original ValueOf result and all hook flags. Set that statement's schema only; never mutate cached schemas, callbacks per request, global data values, or unrelated CRUD behavior. This addresses GORM 1.31.2 `callbacks/create.go`, which substitutes DefaultValueInterface even for a selected zero field. Callback registration is idempotent in Setup and a no-op on ordinary GORM operations. Tests must inspect before/after-hook values, database content, original schema pointer/field metadata, concurrent dashboard writes and ordinary non-dashboard default insertion. Generated/omitted fields keep normal GORM behavior.
- [x] **Implement typed writes** with `Omit(clause.Associations)`, never Save/upsert or map-only CRUD that skips typed hooks. Typed creation lets GORM populate model defaults, database-generated fields and hook-produced values, with the callback preserving supplied zeros/NULL; do not exclude a hook-produced UUID or generated timestamp merely because it had no form input. Updates use an explicit selected scalar column list, locate the original complete tuple, support manual key changes and return the new typed record. Delete loads exact records and executes typed Delete in one transaction; never Unscoped or an unqualified delete. Install silent logging on dashboard operation sessions so raw SQL/values are not emitted by this module. Callers apply relationships in the same transaction in Task 7/8.
- [x] **Verify:** new module tests/race/vet pass, including the five explicit-default assertions above.
- [x] **Commit:** `feat(data-dashboard): bind schema inputs and implement typed record mutations`.

### Task 7: Navigate and select schema relationships without bypassing policy

**Files:** Create `relationships.go`, `relationships_test.go`; extend `policy.go` for effective reference restrictions.

**Interfaces:** Private `relationPolicy` holds its schema.Relationship, eligible Target *modelPolicy and reference field mappings. Produce `relatedRecords(context.Context, *gorm.DB, *modelPolicy, any, string, querySpec) (queryResult, error)` for existing memberships, `relationshipOptions(context.Context, *gorm.DB, *modelPolicy, string, querySpec) (queryResult, error)` for eligible candidates, and `applyRelationships(context.Context, *gorm.DB, *modelPolicy, any, map[string]relationInput) error`. Caller has checked operation permissions; these helpers enforce owner/target metadata and reference-field policy. Has-one/has-many target rewrites also need the global update permission checked by the handler before transaction execution.

Contract: `relation.<GoName>` repeats opaque target tokens; `relation_state.<GoName>=keep|set|clear|patch`. Patch uses `relation_add.<GoName>` and `relation_remove.<GoName>` repeated tokens for collection changes, preserving unvisited existing members in paginated selectors. Omitted relation state preserves on edit. Set is explicit full replacement and validates existence and complete foreign references; clear is an explicit operation, allowed only when reference constraints allow it. Reject contradictory patch/set fields and add/remove overlap by decoded identity. No implicit creation/deletion of target records. Candidate and member queries are bounded; collection reads are paginated too. The UI uses patch for existing collection edits and set for new collections/singular associations; every unvisited membership remains intact unless an explicit replacement/clear was requested.

- [ ] **Write failing tests** `TestBelongsToRelationships`, `TestCollectionRelationships`, `TestCompositeReferences`, `TestRelationshipPolicyRollback`. Use belongs-to, has-one, has-many, many-to-many, nullable references, non-primary referenced unique columns, composite reference tuples and a self-reference. Assert links/options contain only sanitized labels/tokens; selections beyond the first candidate page work; absent edits preserve; explicit clear works/fails with schema constraints. Patch one member of an association larger than a page and assert all unvisited members remain; conflicting patch tokens fail before writes. Excluded/unregistered/unreadable targets have no options/labels/links and cannot be reached via forged FK inputs. Owner create with existing belongs-to target needs target read; target-row attachment/detachment needs target Update eligibility and writable, non-sensitive reference fields, even during owner creation. A many-to-many join-only edit succeeds when target metadata Update=false but Read=true. A rejected association must roll back the already-created/updated owner and every related change. Cycles must not cause recursive projection or unbounded preload.

```go
// TestCollectionRelationships: seed members 1..30; patch removes 1 and adds 31.
// members is the reloaded identity set, independently queried after commit.
if len(members) != 30 || members[1] || !members[30] || !members[31] {
    t.Fatal("paginated selection lost an unvisited association")
}
```

- [ ] **Run:** `go test ./... -run 'Test(BelongsTo|CollectionRelationships|CompositeReferences|RelationshipPolicy)'`; expect missing relationship behavior.
- [ ] **Implement** GORM reference inspection and scoped Association operations in the caller's transaction, resolving targets against the request policy snapshot. Normalize collection inputs to typed model slices, not map records or nested create payloads. Do not let restricted scalar FK controls bypass association policy. Preserve unchanged sensitive references internally but reject editing those relationship mappings. Verify affected target row hooks/constraints when reference updates occur; if an Association API would skip required hooks, use scoped typed target updates for the FK portion and the Association API for join-only work. No `Unscoped` associations or implicit target deletes. Surface safe failure categories.
- [ ] **Verify:** focused tests, all new module tests/race/vet pass.
- [ ] **Commit:** `feat(data-dashboard): manage schema relationships with bounded selectors`.

### Task 8: Connect authenticated endpoints, URL state and transactional actions

**Files:** Create `state.go`, `handlers.go`, `record_handlers.go`, `relationship_handlers.go`, `views.go`, `state_test.go`, `handlers_test.go`, `security_test.go`; modify `component.go`, `integration_test.go`.

**Interfaces:** Routes are relative to `/components/data` under the configured portal base:

| Method/path | Behavior and extra permission |
| --- | --- |
| `GET /` | Explorer/tab/drawer workspace; read, plus create/update/delete for corresponding drawer |
| `POST /records/create` | Create scalar + relationships transaction; create |
| `POST /records/update` | Update complete original identity + relationships transaction; update |
| `POST /records/delete` | Delete single record; delete |
| `POST /records/delete-selected` | Atomic bounded selected deletion; delete |
| `GET /relationships/options` | Paginated candidate options; safe selector fragment for a recognized HTMX target, full workspace on direct visits; read and active owner create/update eligibility |
| `GET /relationships/records` | Paginated existing association members within a detail workspace; read |

GET state: `model` is a registry key (missing selects first eligible model; explicit empty means the empty registration key), `tab=records|schema`, `q`, `page`, `per_page`, `sort=<GoName>`, `dir=asc|desc`; filter keys `filter.<GoName>.<operator>=<value>` (multiple different field/operator filters combine with AND; repeated scalar keys reject conflicting values). Drawer state: `drawer=view|create|edit|delete|delete-selected`, `record_model`, `record` token; relationship state: `relation`, `relation_q`, `relation_page`, `relation_per_page`, `relation_view=options|records`, and repeated opaque `relation_selected` tokens. Model/filter names containing dots must be parsed using the known policy field names and operator suffix rather than blindly splitting every dot. `selected` is repeated encrypted background-model record tokens (maximum 100); carried through pagination/sort/drawer navigation and reset by model/search/filter changes. Selected tokens are decoded to compare primary tuples; never compare randomized ciphertext strings as record identity. Reject conflicting duplicate scalar state everywhere; repeated equal values may be canonicalized as one, while scalar form field duplication is always invalid.

POSTs carry explicit `target_model`, `record`/`selected`, scalar/relation input fields, CSRF, and allowlisted `background_*` state (same list query fields without drawer). Reconstruct the return URL using ComponentContext.URL and url.Values; do not accept an arbitrary redirect URL. The drawer's target may differ from background model; all policies/key decoding use target_model. `notice` is a fixed success code, never raw submitted text. No secret input is propagated to a GET URL.

Define `workspaceView`/`modelNavView`/`recordRowView`/`schemaFieldView`/`drawerView`/`relationSelectorView` in views.go with safe scalar values, projected FieldViews/custom HTML, opaque locators, validated local URLs, checked-state booleans, counts, and safe operationError. They contain no *schema.Field, raw instance or map[string]any. Produce `parseWorkspaceState(url.Values) (workspaceState, error)`, `workspaceURL(*dashboard.ComponentContext, workspaceState) (string, error)`, `buildWorkspace(context.Context, *dashboard.ComponentContext, *http.Request, workspaceState) (workspaceView, error)` and handler factories `func (*component) workspace(*dashboard.ComponentContext) http.HandlerFunc` plus matching create/update/delete/relationship factories.

- [ ] **Write failing tests** `TestAllEndpointsRequireAdminAndPermissions`, `TestDashboardHTTPCRUD`, `TestWorkspaceStateAndKeys`, `TestRelationshipEndpoints`, `TestSensitiveResponses`. Iterate every endpoint as anonymous, authenticated-ungranted, partially granted and fully granted; enforce form GETs, metadata restrictions, current revoked grants/deactivated account, forged cross-model tokens and excluded aliases. Invalid/missing CSRF must prevent writes. Test full/HTMX/history-restore, nested mount path, space/slash/empty/Unicode model keys and values, invalid/conflicting state, restricted query-state echo, and unrelated modules absent. Reissued tokens must preserve same-record selections across pages but cannot move selection between models. Invalid bulk member must roll back all deletes. Assert sensitive sentinel absence in bodies, header values/Location/HX-Location, schema/tab data, form errors, relation labels/options, notices, and captured renderer args; bypass attempts on sensitive filter/sort return safe errors without echoing their query values. Edit a related category while products is selected: only category changes, and return URL still has products/filter state. No-key model browse/schema succeeds with explicit disabled key-dependent actions; creation uses typed GORM if supported.

```go
// TestSensitiveResponses: run this oracle for each response family/mode.
if strings.Contains(body, sentinel) || strings.Contains(resp.Header.Get("HX-Location"), sentinel) || strings.Contains(resp.Header.Get("Location"), sentinel) {
    t.Fatal("sensitive value appeared in a dashboard response")
}
```

- [ ] **Run:** `go test ./... -run 'Test(AllEndpoints|DashboardHTTP|WorkspaceState|RelationshipEndpoints|SensitiveResponses)'`; expect substantive route/state failures.
- [ ] **Implement** current permissions through ComponentContext only, per-request policy compilation, safe URL parsing, bounded body handling inside existing portal limit, and orchestration. Validate all submitted models/keys/actions/associations before commit. Wrap scalar and relationship writes in a single DB transaction. For has-one/has-many changes, check update permission in addition to create when necessary. Keep count queries restricted to readable models and do not let a bad metadata entry expose a shared table. GET/POST responses use no-store rendering and fixed safe errors; use Render with a safe workspace message rather than ComponentContext.Error when a meaningful form/constraint message is needed, since the latter intentionally discards arbitrary error messages. Unexpected failures never serialize raw errors. For recognized relationship-option HTMX targets only, `renderRelationshipOptions(http.ResponseWriter, *http.Request, relationSelectorView) error` executes the embedded relationships template against its own parsed private template set and returns sanitized selector HTML, no-store and Vary on HX-Request/HX-Target. Other requests use ComponentContext.Render. This is a private fragment renderer, not an extension of the portal API.
- [ ] **Implement navigation results:** POST success uses portal Redirect to `components/data/?...` with background state/notice and no drawer; HTMX receives existing HX-Location behavior. On validation errors return 422 with the active sanitized drawer and HTTP-safe workspace. GET normalizations use canonical local URLs; refreshing a drawer returns shell plus explorer/drawer. Clamp final-page deletions to a valid page and update counts.
- [ ] **Verify:** HTTP integration suite, new module race/vet, and existing Admin/Dashboard suites pass.
- [ ] **Commit:** `feat(data-dashboard): secure explorer endpoints and transactional record actions`.

### Task 9: Build the mockup workspace and drawer interactions

**Files:** Modify `templates/explorer.gohtml`, `embed.go`, `component.go`, `views.go`; create `templates/models.gohtml`, `records.gohtml`, `schema.gohtml`, `drawer.gohtml`, `fields.gohtml`, `relationships.gohtml`, `confirm.gohtml`, `frontend/app.css`, `frontend/app.js`, `scripts/build.mjs`, `package.json`, `package-lock.json`, `static/dist/app.css`, `static/dist/app.js`, `render_test.go`, `assets_test.go`.

**Interfaces:** DashboardResources returns component FS/patterns and `app.css`/`app.js` asset entries. Single root `.lattice-data` owns all styling and scoped behavior; content templates receive the sanitized workspaceView through dashboard.Page.Data. Add renderer HTML only from Task 4 projection. JS uses shared window.htmx/window.Alpine; do not import or bundle another runtime.

- [ ] **Write failing tests** `TestExplorerRendering`, `TestDrawerAndSchemaRendering`, `TestEmbeddedAssets`. Assert model groups/counts/search/selection, title/subtitle, model description/context, Records/Schema tabs, allowed actions/read-only badge, disabled empty controls, safe labels/statuses, total/range text, active filters, row choices 8/15/25, bounded numbered pagination, field attributes, all composite key badges, sensitive masks/empty inputs, and a single existing portal shell in full responses. HTMX responses must have exactly one #dashboard-workspace root and correct CSRF/local URLs. Assert generated CSS/JS embed and no inline scripts or external requests.

```go
// TestExplorerRendering: same workspace identity for full and HTMX responses.
if strings.Count(body, `id="dashboard-workspace"`) != 1 {
    t.Fatal("response must preserve exactly one workspace swap target")
}
```

- [ ] **Run:** `go test ./... -run 'Test(ExplorerRendering|DrawerAndSchemaRendering|EmbeddedAssets)'`; expect incomplete template/asset failures.
- [ ] **Implement templates** following the approved mockup's component layout and colors/density. Keep existing portal identity/global sidebar. Use complete `dd:` prefixed Tailwind class tokens; theme/utilities only, explicit @source directories, no preflight, custom selectors scoped to `.lattice-data`. Use independent package dev dependencies matching checked-in dashboard tooling: Tailwind/@tailwindcss/cli 4.3.5, esbuild 0.28.2, @playwright/test 1.66.1, @sparticuz/chromium 158.0.1. Reuse present packages only while developing; install/lock dependencies in this module for repeatable builds. `npm run build` compiles frontend/app.css and bundles/copies app.js to static/dist. Add locally embedded notices/license documentation for tools/assets as applicable, without copying unused shared runtime licenses as new dependencies.
- [ ] **Implement interaction code** idempotent on direct load and HTMX swaps. Open server-marked native dialogs; focus error/initial control; Escape/close/cancel navigate to the validated background URL; restore focus to the triggering control via a safe DOM focus identifier. Intercept component dialog Escape so it does not trigger the portal's global sidebar Escape focus handler; do not change shared dashboard.js. Related drawer targets remain separate from background state. Use existing hx-get/post to replace #dashboard-workspace and hx-push-url for GET workspace state. Relationship-option search/pagination uses GET with an explicit allowlist of owner/drawer/relation/query state and opaque selection tokens, swaps only its named option-list fragment, and leaves the live record form controls in place. Never hx-include the whole record form in that GET; never carry sensitive controls, record scalar inputs or arbitrary DOM values into its URL. Candidate choice changes update the form's relation tokens and safe visible labels locally. Preserve selection/query state within the option list, with HX-Replace-Url only when reconstructing a safe canonical workspace/drawer URL is needed. Full direct visits still render the same selector within the workspace. Authentication/permission failures keep existing HX-Redirect behavior; a full workspace error returned to an option-list target must be retargeted to #dashboard-workspace by a scoped htmx:beforeSwap listener. Preserve transient sensitive inputs only in the live browser control, never hidden fields, storage or HTML attributes.
- [ ] **Implement selection/feedback** from server checked-state and decoded-token reconciliation; submit current tokens through HTMX, page-select/indeterminate, max-100 notice, and model/search/filter reset. Give confirmations safe count/model text and Cancel that never mutates. Disable pending submits and show local loading states, form errors and success live-region toasts. Use scoped event listeners and escaped DOM/textContent operations, with no eval or whole-record JSON objects. Mobile stacks model groups above the table, confines horizontal scrolling to the table, and uses full-width accessible drawers.
- [ ] **Verify:** `npm ci`, `npm run build`, focused rendering/asset tests, all new module tests/vet pass. Confirm generated outputs are tracked and rebuilding produces no unexpected diff.
- [ ] **Commit:** `feat(data-dashboard): implement mockup explorer and record drawers`.

### Task 10: Prove the complete module and document public integration

**Files:** Create `examples/models/models.go`, `examples/models/models_test.go`, `examples/server/main.go`, `browser/playwright.config.mjs`, `browser/data-dashboard.spec.mjs`, `browser/screenshots/desktop.png`, `browser/screenshots/mobile.png`, `scripts/verify-go-only.sh`, `README.md`, `THIRD_PARTY_NOTICES.md`, `acceptance_test.go`; modify repository `README.md` and finalize Data/Admin documentation from Tasks 1/2. Update package scripts for `test:browser` and the progress file.

**Interfaces:** Example server composes the real existing portal at `/ops/lattice`, Data, Admin, HTTP and this module, with no separate portal implementation. An example registrar owns/migrates seeded models matching the mockup's Commerce/Application groups, including products/categories/orders/pages/API connections/audit events. Use real relationships, JSON/defaults/enums, display labels and metadata-driven read-only audit entries. Include an example renderer provider under a different Core key for currency (do not infer currency from arbitrary floats). Seed safe fictional records and a distinctive server-only sensitive fixture, never a stored secret in JS/HTML. Add an excluded example model plus composite-key/nullable models for acceptance where helpful.

- [ ] **Write failing acceptance/browser tests** for the approved behaviors before completing sample/frontend polish. `TestCompleteDashboardAcceptance` verifies every spec requirement through real modules, including both Setup order arrangements from Task 3's capture fixture and normal Core startup, full permissions and read-only operators, all CRUD/default/NULL/key classes, collection pagination and cross-page deletion rollback. Browser tests sign in through real Admin, compare desktop at 1440px and mobile at 390px with the mockup's component area, and assert model search/grouping/counts, Schema inspection, search/filter/sort/pagination, sensitive preservation/replacement, create/update/delete, relationship selectors and related-target editing, dialog focus/Escape/Cancel, final-page deletion clamp, multi-page selection and reset, loading/success/error states, reload/back/forward/deep links, current-grant loss, expiry/deactivation, no external requests/console errors and no page-level horizontal overflow. Use visible/DB assertions, not screenshots alone; do not fix failures by weakening assertions or changing the reference.

```javascript
// Mobile acceptance after setting viewport to { width: 390, height: 844 }:
expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
await page.getByRole('button', { name: 'New record', exact: true }).click();
await expect(page.getByRole('dialog')).toBeVisible();
await page.keyboard.press('Escape');
await expect(page.getByRole('dialog')).toHaveCount(0);
```

- [ ] **Run failing cases:** `go test ./... -run TestCompleteDashboardAcceptance` and `npm run test:browser`; expect missing sample/acceptance behavior until implemented.
- [ ] **Implement example and docs:** application migrates its own tables/Admin.Models before RunLattice, environment-supplied login/JWT/CSRF/key settings, loopback server, graceful shutdown, and health endpoint. Document `modules["data-dashboard"]`, matching PermissionNamespace for other keys, optional omission, Data selection, record-key lifetime/replicas, descriptor exclusions/admin pre-registration, metadata/types/tags, renderer provider/escaping/parse contract, relationships/restrictions, NULL/default/secret semantics, URLs/selection, unsupported types/no-key diagnostics, safe errors, no automatic migrations and asset/test commands. Add the root module link and remove the duplicate existing dashboard bullet only as part of that edited list.
- [ ] **Implement Go-only verification** with a temporary external consumer importing this module and local replaces, Node/npm absent from PATH, running `go build` and reading component resource entries to prove all templates/CSS/JS are embedded. It must not execute npm or migrations as a side effect of importing/building. Match existing `dashboard/scripts/verify-go-only.sh` and clean temporary files.
- [ ] **Verify:** Run final verification from the implementation checkout (prepend `/usr/local/go/bin` to PATH). For each `core`, `data`, `event`, `admin`, `http`, `dashboard`, `data-dashboard`: `go test ./...`, `go test -race ./...`, `go vet ./...`. In `data-dashboard`: `npm ci`, `npm run build`, `npm run test:browser`, `bash scripts/verify-go-only.sh`, `go build -o /tmp/lattice-data-dashboard-example ./examples/server`. Check `gofmt -l` is empty for modified/new Go files and `git diff --check` passes. Existing baseline tests passed before planning; new failures must be resolved, not assumed pre-existing. Run each required suite once after the final relevant change; repeat only affected checks when failures/new changes justify it.
- [ ] **Compare actual implementation with the entire approved spec and plan:** record a requirement-to-test map and results in the progress file. Every task/checkbox must be complete or identify a genuine blocker; no silent deferrals of relationships/renderers/security/browser behavior. Preserve unfinished work if blocked. Mark completion only after all required checks pass and report material limitations/test blockers honestly.
- [ ] **Commit:** `test(data-dashboard): verify explorer workflows and document integration` including final assets/screenshots/docs and completed progress. Follow the chosen finishing workflow; if a worktree exists, state merged/unmerged and offer merging. Report implementation outcome, key behavior and actual verification evidence.

## Coverage cross-check

| Approved requirement | Owning tasks |
| --- | --- |
| Separate optional module, existing portal/component registration, Setup order | 3, 8, 10 |
| Registration exclusions and all six Admin models | 1, 2, 4, 8 |
| Discovery without model requirements; optional metadata/schema conventions | 4, 8 |
| Full CRUD, typed hooks/defaults/null/zero, single/atomic bulk delete | 5, 6, 8, 10 |
| Server pagination/search/filter/sort, string/composite keys | 5, 8, 10 |
| Relationship navigation, bounded selection, composite references, target restrictions | 7, 8, 9, 10 |
| Custom renderers from other modules with safe typed conversion | 4, 6, 9, 10 |
| Sensitive-field server protection across aliases/every response family | 4, 5, 6, 7, 8, 10 |
| Authoritative mockup, shell integration, Records/Schema, drawers/history/selection | 8, 9, 10 |
| Tailwind/HTMX/Alpine, separate assets, responsive/accessibility/states/dialogs | 9, 10 |
| Integration/auth/CRUD/query/relations/renderer/security tests and docs | 1–10 |

## Self-review and handoff

Planning self-review completed: every spec section is mapped in the table; Task 5 owns shared scalar parsing consumed by Task 6; relation input states/DTOs agree between Tasks 6–9; request-local policy snapshots remain separate from persistent registries. Added checks for physical aliases, explicit defaults with hooks/shared schema isolation, restricted target FK rewrites, changing token ciphertext, related-target/background state, and preservation of unvisited collection memberships. The Task 6 callback must remain a tagged-statement no-op for other GORM users, and selector interactions in Task 9 must never serialize sensitive inputs to GET state or replace live form values with HTML. Full implementation/verification is still pending.

Execution method remains the user's choice: native Luna execution using executing-plans, or subagent-driven execution with the corresponding skill. Do not choose models for the user or begin implementation before the user switches to Luna and confirms the plan/execution method. Once approved implementation begins, continue through all ten tasks and full verification unless genuinely blocked.
