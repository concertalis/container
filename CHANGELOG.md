# Changelog

All notable changes to Container are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.4.1] - 2026-12-25

### Fixed

- `container/gen` loads a package that calls an accessor declared by its graph: the loading stub now declares each accessor with the constructor's real result type, so `Generate` and `Check` no longer fail with an undefined method. Generated output, the fingerprint and the public API are unchanged.

## [0.4.0] - 2026-12-24

### Added

- `container.Descriptor.Accessor` names an optional typed accessor method on the generated container. `Start` and `Stop` make the accessor safe from another goroutine, and reading it before a successful `Start`, after a failed `Start` or after `Stop` returns the zero value and `container.ErrNotStarted`. A value installed with `Replace` is what the accessor returns.
- `Descriptor.Validate` refuses an accessor that is not an exported Go identifier. Duplicate accessor names are refused by `container/gen` for the graph being generated, so bundles may reuse an accessor name when they have separate generated containers.
- `container/gen` emits the accessor methods, includes a non-empty accessor in the fingerprint and refuses duplicate accessors and accessor names that collide with `Start`, `Stop`, `Runtime` or with a method the application declares on the generated type in another file.
- Constructors may now also return `(T, func() error, error)`. The existing `(T, func(), error)` form keeps working.

### Changed

- `Stop` runs every cleanup in reverse creation order even when one fails and returns the errors joined, each naming its provider. A second or parallel `Stop` returns at once, does not wait for cleanups that are still running, and returns nil. When `Start` fails halfway, its error keeps the original failure first and includes the cleanup errors too.
- The generator aliases its own imports when an application package uses the same name, so an application package called `sync` works again.
- The fingerprint now carries generator version 2. Generated files from v0.3.0 report `ErrStale` from `Check` even when their descriptors and constructors did not change, so they are regenerated with the new cleanup behaviour.

## [0.3.0] - 2026-12-24

### Added

- `gen.Request.Overlay` replaces file contents while the package loads, so a package that uses another generated container can be generated while that other file is missing or old.

### Changed

- `container/gen` ignores the existing generated output while loading the package, so `Generate` and `Check` still work after a constructor changes, when the old output contains broken Go, or when the package already uses `NewApp` before the first run. An amendment to ADR 0002 records this.

## [0.2.0] - 2026-12-22

### Added

- Descriptor values, keys and lifetimes (`Key`, `Lifetime`, `Descriptor`) and
  graph validation (`Validate`, `Violation`, `Violations`), which reports every
  violation in a deterministic order. `Key.Validate` rejects `#` in a key type,
  because the node ID grammar reads `#` as the separator between the type and
  the qualifier.
- The service-graph generator `container/gen`, which loads constructors with
  `go/packages` and emits plain-Go wiring carrying a staleness fingerprint, and
  the container `Runtime` with typed test overrides (`Replace`, `Override`,
  `Seal`, `Unused`), documented in
  [ADR 0002](docs/adr/0002-generator-and-runtime.md).
- Standalone examples and the importable `container/conformance` checks.
- The `container/descriptor` package exporting the `service`, `binding` and
  `constructor` nodes and the `binds`, `injects`, `references` and `returns`
  edges as byte-stable JSON, documented in
  [ADR 0003](docs/adr/0003-descriptor-export.md).
- CI runs the matrix only when a Go change can alter its result.

### Notes

- `Scoped` descriptors validate, but the generator refuses them because v0.2.0
  has no request or message scope; decorators are not included.

## [0.1.0] - 2026-12-03

### Added

- The public contract fixed by [ADR 0001](docs/adr/0001-public-contract.md) and
  compiled by `internal/probe`, so the declared API cannot drift from the
  specification without a failing test.
- The published documentation site and the ecosystem specification reference.

### Notes

- v0.1.0 is a contract release. The importable package holds its documentation
  only; the implementation lands in a later minor version, which may add
  identifiers but cannot remove or change the ones fixed here.

### Added

- Repository skeleton: README, LICENSE (BSD-3-Clause), AGENTS.md, SCAFFOLDING.md.
