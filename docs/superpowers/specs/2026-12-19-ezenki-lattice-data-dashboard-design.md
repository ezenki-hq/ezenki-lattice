# Ezenki Lattice data dashboard design

Status: proposed; awaiting user approval before implementation planning.

## Intent and scope

Provide schema-generated record management for registered Lattice data models inside the existing admin portal. This is a separate optional Go module at `data-dashboard/`, import path `github.com/ezenki-hq/ezenki-lattice/data-dashboard`, package `datadashboard`. Ordinary registrations require no dashboard interface or configuration and permit all CRUD operations, subject to existing admin permissions and schema field permissions. The user explicitly chose editable models by default, with registration-time exclusions applied by the admin module to all its models.

No standalone portal, ORM, model registry, validation framework, schema management, migrations, SQL editor, or extra authentication/permission system. Application code continues to own migrations and database connections.

## Existing integration points

- Core runs every Setup before Run, but Setup order is unspecified (`core/lattice.go`).
- Data exposes `AddModels(map[string]any)`, `GetModels`, `GetModel`, `GetDB`, `ModelDefinition.Schema`, `New`, `NewSlice`, and mapped field accessors (`data/module.go`, `data/model.go`). Shared GORM schemas are read-only.
- Admin registers six models in Setup, discovers `AdminPermissionProvider` implementations, and requires contributed permission keys to begin with the provider's Core registration key (`admin/module.go`).
- Dashboard discovers `ComponentProvider`, mounts components beneath its configured base path, and supplies authenticated requests, CSRF, permission middleware, templates, shell/fragments, and assets (`dashboard/component.go`, `registry.go`, `context.go`, `render.go`).
- HTTP mounts the existing dashboard; this module does not implement `HTTPRouteProvider` or expose another listener.
- Components own separately compiled, prefixed Tailwind CSS without preflight; HTMX and Alpine are already supplied by the portal. Compiled assets must be committed and embedded so consumers need only Go.

## Approaches

Use the user's chosen registration-time exclusion with an optional `data.ModelRegistration` descriptor accepted as an AddModels map value. The existing method signature and plain model values remain valid. This is preferable to changing the data.Module interface with variadic options, which would break external implementations, or maintaining an exclusion list in dashboard configuration, which would detach module-owned policy from registration. A separate portal or registry is outside scope.

## Registration exclusions

Add `data.ModelRegistration` with `Model any` and `DashboardExcluded bool`. AddModels unwraps descriptors before its existing validation/schema parsing and stores the exclusion on ModelDefinition; `DashboardExcluded() bool` exposes it. Retain atomic batches, model type identity, hooks, duplicate rejection, and schema sharing. Reject nested descriptors and nil/invalid wrapped models. Accept descriptor values and non-nil descriptor pointers. Ordinary model values default to inclusion.

Admin wraps all six registrations with exclusion true. If an identical admin model was pre-registered without exclusion, fail Setup with an actionable registration error rather than silently exposing it. Same-type pre-registrations with exclusion remain supported. `admin.Models()` remains the migration model list and is unchanged.

Dashboard exclusions apply to discovery, direct URLs, all mutations, relationship navigation and lookup/selection. Unknown and excluded models return 404. Aliases for the same type or physical table cannot bypass an exclusion: evaluate exclusions across the selected data registry. This dashboard policy does not remove definitions from Data or limit ordinary GORM access.

## Module lifecycle and permissions

`New(Config) (Module, error)` constructs stable component objects immediately. Module implements Core Module/SetupModule, dashboard.ComponentProvider, and admin.AdminPermissionProvider. Config contains `DataModuleKey`, `PermissionNamespace` (default `data-dashboard`), and optional 32-byte `RecordKeySecret` (see record identity). Setup validates its Core key equals PermissionNamespace, selects Data by configured key or requires exactly one, verifies a dashboard Module is present, and discovers renderer providers in deterministic key order. Missing/ambiguous dependencies and duplicate renderer names fail Setup.

The component ID is `data`; it adds one Models navigation entry in the existing sidebar. Component registration installs handlers capturing the module pointer without requiring its Setup to have run. Request-time discovery reads Data's completed registry, including models registered after dashboard Setup. No model list, metadata, or permissions depend on Setup ordering. Immutable renderer state is published before Run.

Register four permission definitions through Admin: `<namespace>.read`, `.create`, `.update`, `.delete`. Read permission is required for every record page and endpoint; each mutation additionally requires its operation permission. Form GETs require the corresponding operation permission too. Metadata restrictions can further prohibit an operation; they cannot grant permissions. Bulk deletion requires delete permission. Relationship endpoints require read, and association replacement additionally requires update on the owning model. All permission checks use ComponentContext; navigation visibility is not authorization. Existing portal middleware owns authentication and CSRF, including full-page and HTMX requests.

## Optional model metadata

In datadashboard define `MetadataProvider interface { DataDashboardMetadata() ModelMetadata }`, discovered on `definition.New()` so pointer and value receivers both work. Models without it work automatically. Define:

```go
type ModelMetadata struct {
    DisplayName string
    Group string
    TableFields []string
    SearchableFields []string
    DefaultSort []SortField
    Operations *Operations
    Fields map[string]FieldMetadata
}
type Operations struct { Read, Create, Update, Delete bool }
type SortField struct { Field string; Descending bool }
type FieldMetadata struct {
    Label string
    ReadOnly bool
    Sensitive bool
    Input string
    Options []Option
    Renderer string
}
type Option struct { Value, Label string }
```

Field references are Go mapped field names. nil Operations enables all four; a non-nil value is an explicit allowlist. nil TableFields uses all readable scalar fields; an explicit empty slice means no data columns, while record actions remain. Default search covers readable, non-sensitive text fields; explicit metadata restricts it. Sensitive fields are always excluded from search/filter/sort, including contradictory metadata. Default sorting uses metadata then all non-sensitive primary keys as deterministic tie breakers. If no non-sensitive ordering column exists, use another readable non-sensitive field; explicitly report when stable ordering is unavailable.

Use GORM metadata for names, types, nullability, sizes, database/model defaults, primary keys, generated timestamps, field read/write permissions, serializers and relationships. Existing `admin:"label=..."` field tags supply a fallback label. Optional `admin:"sensitive;readonly;input=textarea;renderer=name"` supports field policy without a model interface; metadata may strengthen but never clear a sensitive tag or schema restriction. Invalid metadata produces a safe model-specific configuration error without breaking unrelated models.

## Queries, record identity and CRUD

Keep query/mutation helpers private to this module and use the selected Data DB with request context. All identifiers come from validated schema fields and GORM clause.Column/expression APIs, never raw request interpolation. Bound values are typed. Do not use GORM's inline string-PK conditions. Validate page/size (25 default, 100 maximum), multiplication overflow, sort direction, field names, filter operators, and duplicate/conflicting query parameters. Search is literal substring across allowed text fields with escaped wildcard characters. Filters support typed equality, inequality, numeric/date ranges, text contains, and null/not-null, rejecting incompatible operators. Execute WHERE, ORDER, LIMIT and OFFSET in the database, with a filtered count. Preserve query state in pagination/sort links. Do not load every record or related option into memory.

Record identity contains the complete ordered primary-key tuple with typed string encodings, not an assumed `id`. Use versioned opaque record tokens protected by the standard library AES-GCM implementation with a 32-byte key, binding model registration identity to the token. This also prevents sensitive primary keys from appearing in URLs or hidden form inputs. A configured RecordKeySecret keeps links valid across replicas/restarts; absent it, generate a process-local key in New and document that old record links expire on restart. Tokens are locators, never authorization. Strictly reject malformed, oversized, wrong-model and incomplete tuples. No key implies a safe browse/detail diagnostic and disabled key-dependent operations rather than guessed identity or unscoped mutation.

Reads use typed model allocations and no automatic association preloads. Build explicit sanitized view models; never give raw model instances, GetValues maps, or nested associations to templates or renderers. Creation binds only explicit schema-creatable inputs. Omitted defaults remain omitted; input state distinguishes omission, empty, false, zero and explicit NULL. Updates load the typed model, set permitted submitted values, and issue an explicit selected-column update so zero values persist and hooks execute. Omit associations from scalar writes; change them explicitly in the same transaction. Preserve generated values and schema permissions. Manual primary keys can be edited when schema-writable; locate by the original complete tuple and redirect using the resulting tuple. Generated primary keys are not editable.

Delete loads each selected typed record and deletes through GORM to preserve hooks and soft-delete behavior. Bulk delete has a bounded selection (100), validates every token and authorization/restriction before changing anything, and runs in one transaction; any missing record/constraint/hook failure rolls back all selected deletions. Empty selection is a validation error. No unbounded or zero-key bulk delete. Return safe 404/403/409/422/503 outcomes as applicable, success notices, and fresh canonical URLs through portal-compatible HTMX transitions.

## Generated forms and relationships

Generate string/text, integer/float (range and finite-number checks), boolean, date/time/datetime, enumeration select, JSON textarea, FK/relationship, and nullable controls. Use schema data types and Go types, including pointers, standard sql.Null types and configured serializers. JSON binds to the existing field's Go representation; preserve GORM serializers and hooks. Custom database types can use renderer parsing. Unsupported types remain visible with an explanatory read-only display until a renderer is supplied; do not panic or stringify private structs. Parsing is HTTP input conversion, not another model validation layer. GORM hooks and database constraints remain authoritative.

Nullable controls distinguish NULL from empty/zero. Create forms distinguish use-default from explicit false/zero/empty. Automatically generated fields are displayed read-only or marked generated; edit forms preserve immutable/generated fields. After failures retain only safe non-sensitive input and show field/type errors or safe constraint messages. Never echo raw SQL, database/hook error text or submitted secrets.

Discover relationships from GORM schema and resolve targets only to available registered models. Belongs-to, has-one, has-many and many-to-many have related-record navigation and paginated, searchable server-side selection; collection selections use multiple opaque tokens. Composite foreign references use all reference columns. Associations to excluded/unregistered/unreadable targets do not expose names, labels, keys, values or options. Protect their scalar FK inputs from being used to bypass selection policy. A read-only/sensitive reference field constrains relationship edits accordingly.

Selection validates target existence, complete references and target read permission; writes require owning-model operation permission and schema writability of affected relationship/reference fields. Creating an owner with existing belongs-to targets only writes the owner, so it requires owner create and target read eligibility. Attaching has-one/has-many targets during either creation or editing updates target foreign keys: require target metadata Update eligibility, the existing update permission, and writable, non-read-only, non-sensitive reference fields on every target row changed, including rows detached by replacement. Many-to-many join-only changes require owner operation and target read eligibility without an unrelated target-row update grant. Never use an association operation that deletes a target row implicitly. Changing one relation does not implicitly save nested records. GORM Association operations execute in the owning mutation transaction. Related creation/deletion is never implicit. Omitted associations on edits are preserved; an explicit empty selection clears only nullable/clearable relationships and otherwise surfaces a constraint error.

## Sensitive data boundary

Sensitive fields remain listed in tables and details with a constant masked placeholder independent of stored value. Create inputs accept a value; edit inputs are always empty with a replace-value hint. Blank/omitted sensitive edits preserve the existing value. An explicit replace control distinguishes intentional empty-string replacement; explicit NULL is allowed only for nullable fields. Replacement values never reappear after any failed request.

Sanitize before invoking any renderer or constructing HTML, JSON, relationship labels, notices, redirect URLs, query-state links, or form errors. No sensitive stored value, nested sensitive value, raw model object, raw SQL/hook error, or secret-bearing record key may enter a response. Do not call String methods on whole model values. Searches, filters and sorting on sensitive fields fail closed. Metadata conflicts cannot make a sensitive field searchable or renderer-visible. Sensitivity is the conservative union of sensitive database columns across registrations sharing a physical table, including different Go structs and field names. Apply that union to every alias and response/query surface. If invalid metadata prevents establishing a shared table's sensitivity policy, fail access to that table safely until corrected rather than proceeding under a weaker alias policy. Prefer selecting only needed non-sensitive columns for list/lookup operations; typed mutation/detail loads may contain secrets internally but never cross the view boundary. No reflection dump endpoint is added.

## Custom field renderers

Other Core modules can implement `FieldRendererProvider interface { GetDataDashboardFieldRenderers() map[string]FieldRenderer }`. A FieldRenderer exposes `Render(context.Context, FieldView) (template.HTML, error)` and `Parse(context.Context, FieldInput) (any, error)`. FieldView contains safe field metadata, a sanitized scalar value, mode (`table`, `detail`, `create`, `edit`), and control name. FieldInput contains field type/schema information, raw submitted value and null state for conversion to an assignable Go value. Neither contains a record/model pointer or stored sensitive values. Exact DTO field definitions are settled in the implementation plan.

Renderer names are qualified by provider Core key. Rendered HTML is trusted module code, like other component templates; document escaping obligations and require Parse output to match the schema field type. Sensitive fields always use built-in masked/empty display, bypassing custom Render. Parse may convert an explicitly submitted replacement, but failures are mapped to safe errors. Read-only and schema permissions are enforced before custom parsing. Renderers do not receive or control query construction, permissions or model access. Duplicate/unknown names and invalid parse values fail safely.

## Frontend and states

Use the existing shell, navigation, breadcrumbs and matching panel/table/button patterns. The Models page groups visible registrations; model pages show paginated tables with search, typed filters, sort controls, create action and selection checkboxes; details link to related records; forms have generated inputs and related-record selectors. Single and bulk deletion use confirmation dialogs showing safe labels and selected counts. All operations have empty, loading, success and safe failure states. Full GETs, HTMX workspace swaps, back/forward navigation and nested dashboard base paths must work.

Keep JS, CSS, templates and any image files separate. No new images are needed. Use shared HTMX/Alpine runtime; external component JS handles selection and dialog behavior idempotently after swaps, without bundling another runtime. Compile prefixed `dd:` Tailwind utilities with explicit component sources and no preflight, scope custom CSS to the component, commit embedded distribution files and dependency lockfile. Go consumers do not require Node.

## Verification and documentation

Tests use SQLite with foreign keys enabled, real Data/Admin/Dashboard modules and authenticated requests. Cover registration compatibility/atomicity, admin exclusions including pre-registration and aliases, optional omission of the module, Setup order, missing dependencies, permission definitions/current grants, unauthenticated/full/HTMX requests, CSRF, all CRUD including false/zero/default/NULL, individual and transactional bulk deletion, schema permissions, hooks, soft deletes, string/numeric/composite keys, malformed tokens, pagination limits, literal search, typed filters and sort rejection, relationships/composite references/clearing/excluded targets, custom renderers, and safe errors.

Sensitive tests seed distinctive secrets and assert absence from every response family (HTML full/fragment, forms/errors, lookup/options, redirects, tokens and renderer inputs), including alternate struct/field aliases of the same database column. Verify masking and replacement/preservation including explicit empty replacement and NULL; forbid sensitive search/filter/sort. Relationship tests distinguish owner creation, owner update, target-row attachment/detachment and join-only changes, proving that target update restrictions and reference-field policy cannot be bypassed. Browser verification covers generated forms, asynchronous relationship selection, selection/dialog behavior, failures and mobile layouts. Add a Go-only embedded-asset consumer check. Run affected and existing module tests, race tests and vet; compare implementation against the entire approved plan before completion.

Document module registration and permission namespace, Config/key lifetime, data registration exclusion, optional metadata/tags, renderer providers and trust boundary, relationships, defaults/null semantics, unsupported types and absent keys, asset maintenance, testing, and the absence of automatic migrations. Update root, Data and Admin documentation for their changed contracts. Keep progress in the repository across context transitions. No implementation worktree exists yet; if one is used, report its merge state and offer merging when implementation finishes.

## Builder decisions and constraints

Descriptor-based registration, whole-table alias exclusion, safe failure on non-excluded admin pre-registration, permission naming, opaque keys, 25/100 pagination, bulk limit 100, omitted-vs-empty controls and type fallback above are proposed engineering decisions. The UI follows the existing portal design rather than introducing a new visual language. Implement schema-driven behavior without dialect-specific SQL where GORM already supplies an operation. Go is available at `/usr/local/go/bin/go` (1.27.5); it is currently absent from PATH, so verification must explicitly add that directory.
