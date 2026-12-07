# Ezenki Lattice Lifecycle and Data Design

Core supplies the startup barrier. The standalone Data project supplies a GORM-backed model registry that other modules can discover during setup, populate during setup, and use during run. Core stays independent of individual modules. Data stays independent of its consumers.

## Approaches

The design adds an optional interface alongside the existing Core module interface. The existing runner owns the setup barrier and reuses its concurrent run phase. Putting a setup method on every module would break existing module implementations. A dependency scheduler would add an ordering contract to modules designed to configure themselves independently.

Data uses `gorm.Statement.Parse` on the supplied DB. This shares the DB's naming strategy and schema cache with its existing GORM operations. An independent `schema.Parse` cache would have to be kept consistent with the caller's GORM configuration. A sibling-module replacement keeps checkout builds self-contained. A Go workspace would require an additional workspace file and leave the isolated `data/` project unable to resolve unpublished Core on its own.

## Core lifecycle

Keep `core.Module` unchanged. Add `core.SetupModule`, an optional interface with `Setup(ctx context.Context, manager *ModuleManager) error`. Every registration continues to satisfy `Module`.

`RunLattice` validates every module, snapshots the input map, and creates its shared derived context before calling setup. It invokes setup callbacks sequentially, with the same context and manager it passes to run. Order is unspecified. Setup callbacks can discover any registered module and call facilities already available at construction time. Run callbacks can use resources registered by any setup callback.

A setup error observed while the context is active prevents all run callbacks and returns an error identifying the setup phase and module key, wrapping the original error. Parent cancellation before or during the setup stage prevents run, waits for any active callback to finish, and returns `nil` if cancellation wins. For an application with no setup callbacks, preserve the current behavior of invoking `Run` with an already-cancelled context and waiting for completion. After run starts, retain the existing wait, cancellation, and first-failure behavior. Modules own resource cleanup, including any rollback they need during setup, and readiness for work performed in run.

## Data project and public API

Create `data/` as `github.com/ezenki-hq/ezenki-lattice/data` with Go 1.27.0. Its runtime code depends on Core and GORM. Use a `require` for Core and a local `replace` to `../core` in `data/go.mod` for this checkout. The repository currently has no versioned Core release. Go applies replacements from the main module or workspace only, so the README explains how a checkout-based application resolves Core and Data with its own replacements or workspace. A published release will need a resolvable Core version.

```go
type Module interface {
    core.Module
    AddModels(models map[string]any) error
    GetModel(key string) (*ModelDefinition, bool)
    GetModels() map[string]*ModelDefinition
    FindModelsByInterface(interfaceType reflect.Type) (map[string]*ModelDefinition, error)
    GetDB() *gorm.DB
}

func New(db *gorm.DB) (Module, error)
```

The constructor requires a configured `*gorm.DB`, retains that instance, and initializes the registry immediately. Data's `Run` returns `nil`. The application owns database connection management, migrations, and provisioning. Callers use `GetDB` for GORM operations.

`AddModels` accepts a struct value or non-nil pointer to a struct. The registry stores the underlying struct type and GORM schema. It rejects nil or unsupported inputs, failed GORM schema parsing, and repeated keys. Any string is a valid key. A key is independent of the model's type or table name. A failed batch leaves the registry unchanged. Registry reads and atomic batch publication use a read-write mutex. Map-returning methods return fresh maps. Definitions use private fields with accessors, and callers treat the exposed GORM schema as shared, read-only metadata. `FindModelsByInterface` accepts an interface `reflect.Type`, typically supplied by `reflect.TypeFor[T]()`, and matches value and pointer method sets. A nil or concrete type yields an error. An unmatched interface yields an empty map.

`AddModels` is a setup operation by caller contract. Consumers call it during setup and use discovery during run. Synchronization makes registry calls safe when concurrent. Standard GORM structs qualify without additional method requirements and can implement arbitrary consumer-owned interfaces.

## Registered models and dynamic fields

`ModelDefinition` exposes `Key() string`, `Type() reflect.Type`, and `Schema() *schema.Schema`. The returned schema includes GORM and custom tags through its field reflection metadata. The model type is the struct type `T`. `New() any` returns a fresh `*T` and `NewSlice() any` returns a fresh `*[]T`, both suitable for GORM. These types preserve model hook and capability methods.

```go
func (m *ModelDefinition) GetValue(instance any, field string) (any, error)
func (m *ModelDefinition) SetValue(instance any, field string, value any) error
func (m *ModelDefinition) GetValues(instance any) (map[string]any, error)
func (m *ModelDefinition) SetValues(instance any, values map[string]any) error
```

Reads accept `T` and non-nil `*T`. Writes require non-nil `*T`. Resolve exact Go field names through the schema's `FieldsByName`, requiring a mapped database column. Follow GORM's field selection for embedded names and exclude ignored fields and relationships from these helpers. Bulk reads use the same names and selection as individual reads. A read through an unset embedded pointer returns nil and leaves the instance untouched. Read raw Go values using schema field paths so GORM serializers remain a database concern. Set validated values using GORM's `ReflectValueOf`, which allocates supported embedded pointers for writes. Check Go assignability and allow nil for nil-capable fields. Unknown fields, invalid instances, and incompatible values return errors identifying the model and, where applicable, the field. Validate all fields in a bulk write before applying any updates. The dynamic helpers use shallow Go assignment and provide no synchronization for callers sharing model instances.

Field operations act on the Go instance. If GORM maps two distinct Go field names to the same column, each eligible name resolves to its own field. GORM still applies its own column selection, serializers, and field permissions during SQL operations.

## Documentation and verification

Document setup, cancellation, and order independence in the Core README. Link the Data project from the root README. Show a small app with a consuming module registering a model in setup and using typed and dynamic GORM operations in run. Explain constructor and database ownership, model discovery, field access, and the local dependency arrangement.

Use focused failing tests before each change. Core tests use the existing `testing/synctest` conventions for setup ordering and shutdown. Data tests cover registry and field operations, including concurrent access and embedded fields. An integration test supplies an in-memory SQLite database through the official GORM driver in test code, creates its schema from the test, and exercises Core setup, dynamic writes and queries, typed operations, model hooks, and shutdown. Run formatting, module tidy checks, tests, race detection, and `go vet` from both isolated projects. Compile the documented usage example and compare the finished work against the approved plan.
