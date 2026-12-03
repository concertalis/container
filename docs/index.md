# Dependency injection for Go without a global registry

A Go library for dependency injection: descriptors declare what a component can
build and what it needs, and a validation pass reports duplicate providers,
missing bindings, cycles and scope leaks before anything is constructed. It is for
applications that want constructors to ask for their dependencies and a graph
they can validate in a unit test, instead of a package-level service locator.

> **Status: v0.1.0, descriptors and validation.** The public package implements
> the surface fixed by the [public contract ADR](adr/0001-public-contract.md):
> keys, lifetimes, descriptors and the validation pass. [ADR 0002](adr/0002-generator-and-runtime.md)
> fixes the v0.2.0 generator and runtime surface; request scopes, decorators and the
> intelligence descriptors stay later milestones.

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

```mermaid
flowchart LR
    Key["Key<br/>Type + Qualifier"] -->|"Provides / Requires"| Descriptor["Descriptor"]
    Descriptor -->|"Lifetime"| Lifetime["Lifetime<br/>Singleton / Scoped / Transient"]
    Descriptor -->|"Validate"| Resolve["Graph resolution"]
    Lifetime -->|"rank check"| Resolve
    Resolve -->|"Violation"| Violations["Violations<br/>DuplicateProvider / MissingBinding / Cycle / ScopeLeak"]
```

Resolution only follows requires-edges from the keys a caller asks for; the
lifetime on each descriptor is what turns a reachable binding into a
`ScopeLeak`, which is why that failure is reported before anything is
constructed.

The container is a graph, not a service locator. A constructor asks for its
dependencies as arguments; nothing reaches into a package-level registry.

## Module

```text
github.com/concertalis/container
```

Ecosystem dependency: `contracts`, deferred by ADR 0001. v0.1.0 keeps no
`require` line; the release that needs a shared sentinel or diagnostic type adds
the import and drops the local shape.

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
