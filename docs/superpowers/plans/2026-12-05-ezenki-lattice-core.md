# Ezenki Lattice Core Implementation Plan

> **For agentic workers:** Use superpowers:executing-plans to implement this plan inline in Luna. Use the checkboxes to track progress and resume from the remaining work.

**Goal:** Deliver the standalone Ezenki Lattice core Go library, its tests, and both READMEs.

**Architecture:** `ModuleManager` holds an immutable snapshot of module registrations and exposes lookup and generic discovery. `RunLattice` owns input validation, concurrent execution, cancellation, and the first failure.

**Tech stack:** Go 1.27.0 or newer, standard library only. The workspace has Go 1.27.3 at `/usr/local/go/bin` and cgo enabled for race verification.

**Spec:** The original Core Implementation request and the [approved core design](../specs/2026-12-05-ezenki-lattice-core-design.md).

## Global constraints

- `core/go.mod` uses `github.com/ezenki-hq/ezenki-lattice/core` and `go 1.27.0`. The package name is `core`.
- The root README and `core/` are the library deliverables. Keep the two existing workspace setup files intact. Use the current checkout because the branch has no commits. Track progress in this plan.
- Use no external dependencies or repository-wide Go module. Limit the API to the specified interface, registry methods, and `RunLattice`.
- Registry reads require no locking. Registration order and module readiness remain application concerns.

## Review focus

- Treat a nil input map as an empty registration set and wait for cancellation.
- Accept empty keys and non-nil value types that implement `Module`, including non-comparable types.
- Pass an already-cancelled context to each registered module and wait for each to finish.
- Treat `context.Canceled` from an independent module operation as a failure while the shared context is still live.
- Keep the first failure if a sibling reports a different error during cleanup. Return nil for cleanup errors after parent cancellation.

## Task 1 — Standalone module and registry

**Files:** `core/go.mod`, `core/manager_test.go`, `core/manager.go`.

- [x] **Set up the module and write registry tests first.** `TestModuleManagerLookup` verifies registered and missing keys and pointer identity. `TestModuleManagerGetModules` verifies the returned map contains the original instances and can be modified without affecting the registry. `TestModuleManagerFindModules` checks single and multiple interface matches, concrete pointer matches, original keys and instances, an isolated result map, and an allocated empty result for no matches. `TestModuleManagerConcurrentReads` exercises all three methods from multiple goroutines.
- [x] **Run the registry tests before adding the implementation.** From `core/`, run `go test -run '^TestModuleManager' ./...` and confirm it fails on undefined registry API symbols.
- [x] **Implement the registry.** `Module` exposes `Run(ctx context.Context, manager *ModuleManager) error`. `ModuleManager` stores a private `modules map[string]Module`. Implement `GetModule(key string) (Module, bool)`, `GetModules() map[string]Module`, and `FindModules[T any]() map[string]T` on `*ModuleManager`. Allocate output maps and preserve the entries by shallow assignment. Use `module.(T)` for discovery. Give exported declarations Go doc comments.
- [x] **Run the registry tests.** Confirm the same command passes.

## Task 2 — Runner, validation, and lifecycle

**Files:** `core/lattice_test.go`, `core/lattice.go`.

- [x] **Write runner integration tests before adding the runner.** Use channels and `testing/synctest` for concurrent assertions so tests do not depend on wall-clock sleeps. Cover these behaviors.
  - `TestRunLatticeConcurrentExecutionAndRegistry`: both modules reach a gate before either exits. They share the same manager and context, and the context derives from the parent. Once they start, change the input map and verify the manager retains the original keys and instances. Cover an empty key as a valid registration.
  - `TestRunLatticeCancellationWaitsForModules`: cancel externally, observe the module enter cleanup, and verify the caller stays blocked until cleanup is released. Exercise both a wrapped shared cancellation error and an independent cleanup error. Both produce a nil result. Include deadline cancellation as a subtest.
  - `TestRunLatticeFirstFailure`: release a sentinel failure only after peers start. Verify peer cancellation, require all peers to finish, and verify the result names the first module and satisfies `errors.Is` for its sentinel even after a peer reports a different error. Cover a live module returning `context.Canceled` as an independent failure.
  - `TestRunLatticeNormalReturnsKeepRunning`: let one module return nil while a sibling is still live, and then let both return nil. Verify Lattice keeps running at both points and returns nil after external cancellation.
  - `TestRunLatticeRejectsNilModules`: cover a nil interface and typed nil pointer, function, map, slice, and channel. Assert the error identifies the invalid key and a valid registered module never starts. Include a successful non-nil instance of a non-comparable module type.
  - `TestRunLatticeEmptyRegistry`: cover allocated empty and nil maps. Each waits for external cancellation and returns nil.
  - `TestRunLatticeWithAlreadyCanceledParent`: verify the module sees a cancelled context, finishes, and returns a cleanup error that leaves the application result nil.
- [x] **Run the runner tests before adding the implementation.** From `core/`, run `go test -run '^TestRunLattice' ./...` and confirm it fails on undefined `RunLattice`.
- [x] **Implement `RunLattice(ctx context.Context, modules map[string]Module) error`.** Validate the full map before launch. Check nil interfaces directly and use `reflect.ValueOf`, a nil-capable kind switch, and `IsNil` for typed nils. Use the registry snapshot in a locally initialized manager. Derive the shared context with `context.WithCancel` and start one goroutine per registration using `sync.WaitGroup`. Use `sync.Once` to serialize recording the first module failure while the shared context is live and cancel as part of claiming it. After `<-ctx.Done()` and the wait group join, return the failure as `fmt.Errorf("module %q: %w", key, err)` or return nil. Keep the manager immutable and reflection out of discovery.
- [x] **Run the runner tests.** Confirm the same command passes.

## Task 3 — Documentation and final verification

**Files:** `README.md`, `core/README.md`.

- [x] **Write both READMEs.** Explain the multi-project repository at the root. In the core README, document the interface, API, snapshot, startup, shutdown, error policy, and module ownership of readiness, synchronization, and resources. Explain that callers keep the original map stable until the initial snapshot is made. Provide a complete two-module program using an immutable additional capability interface and a consumer calling `manager.FindModules[Capability]()`. The program terminates by cancelling its context after the consumer calls the provider.
- [x] **Verify the README example.** Extract the complete Go example to a temporary module and run it with a local replacement of the core module. Confirm its output and successful exit.
- [x] **Verify the entire deliverable from `core/`.** Use Go 1.27 or newer for `gofmt`, `go test ./...`, and `go test -race ./...`. Verify there are no external dependencies and that all new library files belong to `core/`. Compare the actual implementation and tests against every requirement in the approved design and this plan before reporting completion.

## Verification results

- Both focused suites failed on their missing API before implementation and passed afterward.
- Go 1.27.3 passed `go test ./...`, `go test -race ./...`, and 100 consecutive runs of the race-enabled suite. `gofmt -l .` and `go mod tidy -diff` produced no changes.
- The README example compiled and printed `Hello from Lattice!` using a temporary application module with a local replacement for `core`.
- The API, dependency list, repository layout, implementation, and tests were checked against the plan and design. An independent review found no issues.
