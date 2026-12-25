# Dependency injection for Go without a global registry

A Go library for dependency injection: descriptors declare what a component can
build and what it needs, and a validation pass reports duplicate providers,
missing bindings, cycles and scope leaks before anything is constructed. It is for
applications that want constructors to ask for their dependencies and a graph
they can validate in a unit test, instead of a package-level service locator.

> **Status: v0.4.1.** The public package implements the
> [public contract ADR](adr/0001-public-contract.md): keys, lifetimes,
> descriptors and the validation pass, plus the value-scoped `Runtime` with typed test overrides, the `container/gen` service-graph generator, the
> `container/descriptor` intelligence descriptor export and the
> `container/conformance` checks. v0.4.0 adds typed accessors for the values an
> application needs and cleanups that can report errors. `Scoped` descriptors validate, but the
> generator refuses them because the runtime has no request or message scope, and
> decorators are not included.

## What the container does

A component declares what it can build and what that needs:

- **Descriptors.** A provider name, the keys it requires, the key it provides and
  the lifetime it lives under.
- **Keys.** A type name plus an optional qualifier, so two repositories of the
  same Go type stay distinguishable.
- **Lifetimes.** Application (one instance), request or message (one per scope),
  and transient (a new instance per resolution).
- **Validation.** Duplicate providers, missing bindings, cycles and scope leaks
  are reported before the application starts, with the key that caused them.
- **Generation.** `container/gen` turns a validated graph into plain Go wiring
  carrying a generator-versioned fingerprint. Call `gen.Check` from a test or CI
  step to fail on a stale generated file, including one written by an older
  generator; the compiler alone does not detect one. Duplicate accessor names
  and accessor collisions are refused per generated graph, and the generator
  aliases its own imports when an application package shares their name. A
  package may call its accessors while it is being generated; the loading stub
  declares each with its real result type.
- **Cleanup errors.** Constructors may return `func()` or `func() error`
  cleanups. `Stop` runs them in reverse creation order, joins their errors with
  the provider names, and runs each cleanup once. A second or parallel call
  returns at once and does not wait for cleanups that are still running.
- **Runtime overrides.** A generated container owns a `Runtime` value; typed
  test overrides are installed before boot and sealed by `Start`.
- **Intelligence descriptors.** `container/descriptor` exports the declared
  service, binding and constructor nodes and their edges as byte-stable JSON.

```mermaid
flowchart LR
    Key["Key<br/>Type + Qualifier"] -->|"Provides / Requires"| Descriptor["Descriptor"]
    Descriptor -->|"Lifetime"| Lifetime["Lifetime<br/>Singleton / Scoped / Transient"]
    Descriptor -->|"Validate"| Resolve["Graph resolution"]
    Lifetime -->|"rank check"| Resolve
    Resolve -->|"Violation"| Violations["Violations<br/>DuplicateProvider / MissingBinding / Cycle / ScopeLeak"]
```

Validation walks the requires-edges of every provided key; the lifetime on each
descriptor is what turns a singleton requiring a shorter-lived binding into a
`ScopeLeak`, which is why that failure is reported before anything is
constructed.

The container is a graph, not a service locator. A constructor asks for its
dependencies as arguments; nothing reaches into a package-level registry.

## Module

```text
github.com/concertalis/container
```

Requires Go 1.27 or later. The root package imports only the standard library
and one documented use of `reflect`; `container/descriptor` adds
`github.com/concertalis/contracts`, and `container/gen` adds
`golang.org/x/tools` for `go/packages` at generation time. Nothing else from
the ecosystem is imported.

## What it does not do

- No request or message scope: `Scoped` descriptors validate, but the generator
  refuses them with `ErrUnsupportedLifetime`.
- No decorators, no multi-bindings and no variadic constructors.
- No optional parameters and no lazy providers.
- No global runtime or registry, no reflective construction, and no general
  lookup such as `Get[T]`: only accessors a descriptor names are generated.

## Development

```bash
xdrun --list
xdrun ci
```

The library has no CLI, so there is no binary to build or package.

## License

BSD-3-Clause. See [LICENSE](https://github.com/concertalis/container/blob/master/LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
