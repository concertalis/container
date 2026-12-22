# Changelog

All notable changes to Container are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Descriptor values, keys and lifetimes (`Key`, `Lifetime`, `Descriptor`) and
  graph validation (`Validate`, `Violation`, `Violations`), which reports every
  violation in a deterministic order.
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

### Changed

- `Key.Validate` rejects `#` in a key type, because the node ID grammar reads
  `#` as the separator between the type and the qualifier.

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
