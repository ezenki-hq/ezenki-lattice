# Data Dashboard

The optional `datadashboard` module adds a Data Explorer component to the existing Admin Dashboard. It discovers models registered with the Data module, builds record views and forms from their GORM schemas, and uses existing Admin authentication and permissions. It does not provide a separate portal, model registry, permission system, ORM, or schema editor.

## Registration

Register Data and Admin as usual, then register the dashboard module when the application should expose record management. The optional module uses the normal Lattice module setup lifecycle and must be able to discover Data, Admin, HTTP, and Dashboard through their existing interfaces. Omitting it leaves the Admin portal unchanged.

The included server uses `core.RunLattice` with a strategy selected by `-mode standard|initialize-only|run-only`. Add `datadashboard.New(...)` alongside the registered Data, Admin, Dashboard, and HTTP modules. Its key must match `PermissionNamespace` and the Dashboard module's discovery configuration when custom module keys are used. Example model registration happens during Setup and example records are provisioned transactionally during Initialize. Run-only services skip persistent setup stages.

Use the normal `DataModuleKey` configuration when Data was registered under a custom module key. `RecordKeySecret` may be set to a stable 32-byte secret when record links and selections must survive process restarts or be shared across replicas. If omitted, an ephemeral key is generated for that process. Record tokens are opaque and authenticated; do not log them as durable identifiers.

Models are available by default as soon as they are registered with Data. Registration-time exclusions are appropriate for internal models. The Admin module marks all six of its own models excluded:

```go
data.ModelRegistration{Model: InternalModel{}, DashboardExcluded: true}
```

## Optional model metadata

Models do not need to implement an interface. A model may implement `DataDashboardMetadata() datadashboard.ModelMetadata` to customize `DisplayName`, `Description`, `Group`, `RecordLabelField`, `TableFields`, `SearchableFields`, `DefaultSort`, `Operations`, and per-field metadata. `FieldMetadata` supports `Label`, `ReadOnly`, `Sensitive`, `Input`, enum `Options`, and a `Renderer` key. Defaults use the Go type name, the module registration key as the group, schema-supported fields, and all CRUD operations. GORM schema tags and existing Data schema metadata define field types, nullability, defaults, primary keys, relationships, and generated fields. Fields excluded by the effective model policy remain protected even when a differently named Go type maps to the same table.

Sensitive fields remain represented in forms and record views. Responses show a masked placeholder. The stored value is not included in HTML, schema output, relationship options, errors, renderer inputs, or search/filter results. Create forms accept an entered value; edit forms begin empty and retain the current value unless an explicit replacement is supplied.

Read-only fields are displayed but cannot be changed. Unsupported schema types remain visible with a diagnostic and are not bound as editable input. Database constraints and model hooks remain the validation authority; safe operation messages are shown when a write fails.

## Custom field renderers

Other modules may expose renderer implementations through the dashboard renderer-provider interface. Each renderer has a module-scoped key and supports rendering a sanitized `FieldView` plus parsing a submitted value. A renderer can only receive the field's safe projected value; it never receives a sensitive stored value. Render output is trusted HTML, so escape untrusted text before returning it. Parsing must return a value assignable to the model field type. The example server registers a currency renderer for the Product price field.

## Operations and permissions

All component pages and related requests use the existing Admin authentication and permission checks. Dashboard operations use the Admin read, create, update, and delete permissions. There is no additional dashboard role or permission configuration. Searching, filtering, sorting, and pagination run on the server. Relationship lookups are bounded and only include records the active policy permits; a relationship write cannot change a read-only target foreign key.

Query state and opaque record tokens can appear in URLs, but sensitive values and form inputs do not. Selection tokens are authenticated and model-bound. Models without a usable primary key can be browsed but do not expose mutation actions. Unsupported schema types remain visible with a read-only diagnostic. Data performs registered model migrations during Initialize; the application owns connection setup and deployment ordering.

The included example server demonstrates module wiring and can be started from this directory with `go run ./examples/server`. It reads signing keys from environment variables; bootstrap credentials are required in standard and initialize-only modes and can be omitted in run-only mode. See `examples/server/main.go` for names and development defaults.

## Frontend assets and verification

The component's Tailwind CSS and JavaScript are compiled into Go-embedded assets. Consumers need Go only to build and run the module. To rebuild assets or run the full browser acceptance test, install the pinned Node dependencies and use:

```sh
npm ci
npm run build
npm run test:browser
```

`scripts/verify-go-only.sh` creates and builds a separate consumer with a restricted PATH to verify the embedded assets need no Node toolchain at runtime.
