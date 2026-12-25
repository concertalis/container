# Container

**Documentation:** <https://concertalis.github.io/container/> — guides, the public contract ADR and the API reference.

Dependency injection descriptors, graph compiler and generated plain-Go runtime.

> **Status: v0.4.0.** The public contract in
> [ADR 0001](docs/adr/0001-public-contract.md) is implemented: keys, lifetimes,
> descriptors and graph validation, the value-scoped `Runtime` with typed test
> overrides and the `container/gen` service-graph generator, plus the
> `container/descriptor` intelligence descriptor export and the
> `container/conformance` checks. v0.4.0 adds typed accessors for the values an
> application needs and cleanups that can report errors.
>
> `Scoped` descriptors validate, but the generator refuses them because the
> runtime has no request or message scope, and decorators are not included.

## Module

```text
github.com/concertalis/container
```

Requires Go 1.27 or later. The root package imports only the standard library
and one documented use of `reflect`; `container/descriptor` adds
`github.com/concertalis/contracts`, and `container/gen` adds
`golang.org/x/tools` for `go/packages` at generation time. Nothing else from
the ecosystem is imported.

## Usage

Declare descriptors, then validate the graph before anything is constructed:

```go
graph := []container.Descriptor{
	{Provider: "NewUserRepository", Provides: container.Key{Type: "*app.UserRepository"}, Lifetime: container.Singleton},
	{Provider: "NewUserService", Provides: container.Key{Type: "*app.UserService"}, Requires: []container.Key{{Type: "*app.UserRepository"}}, Lifetime: container.Singleton},
}
if violations := container.Validate(graph); violations != nil {
	return violations
}
```

A generated container owns a `Runtime` value. Replace a binding by type before
`Start` seals the runtime:

```go
type fakeStringer struct{}

func (fakeStringer) String() string { return "fake" }

rt := container.NewRuntime()
if err := container.Replace[fmt.Stringer](rt, fakeStringer{}); err != nil {
	return err
}
value, ok := rt.Override(container.Key{Type: "fmt.Stringer"})
fmt.Println(value.(fmt.Stringer).String(), ok) // fake true
if err := rt.Seal(); err != nil {
	return err
}
err := container.Replace[fmt.Stringer](rt, fakeStringer{})
fmt.Println(errors.Is(err, container.ErrAlreadyBooted)) // true
```

Add an `Accessor` when the composition root must reach a constructed value
after `Start`:

```go
{Provider: "NewHTTPServer", Provides: container.Key{Type: "*http.Server"}, Lifetime: container.Singleton, Accessor: "Server"}
```

The generated container then has `func (a *App) Server() (*http.Server, error)`.
Before a successful `Start`, after a failed `Start` and after `Stop` it returns
the zero value and `container.ErrNotStarted`; otherwise it returns the value
built by the constructor, or the one installed with `Replace`. There is no
general lookup such as `Get[T]`; only the accessors a descriptor names exist.

Constructors may return `(T)`, `(T, error)`, `(T, func(), error)` or
`(T, func() error, error)`. `Stop` runs every cleanup in reverse creation order
even when one fails, returns the errors joined with their provider names, and
does nothing on a later call. A second or parallel call returns at once and
does not wait for cleanups that are still running. A failed `Start` keeps the
original error first and includes cleanup errors too. Duplicate accessor names
are refused for the graph being generated, so separate bundles may reuse one
name when they have separate generated containers. The generator aliases its
own imports when an application package shares their name, so a package called
`sync` works. `Check` compares a fingerprint that carries the generator
version, so generated files from an older version are stale and must be
regenerated. A package may call its own accessors while it is being generated;
the loading stub declares each accessor with the constructor's real result
type.

`container/gen` takes a module directory, a package and a validated graph and
returns plain Go wiring carrying a fingerprint; `container/descriptor` exports
the `service`, `binding` and `constructor` nodes and their edges as
byte-stable JSON. Runnable versions live in `example_test.go`, and
`go test ./...` executes them.

## What it does not do

- No request or message scope: `Scoped` descriptors validate, but the generator
  refuses them with `ErrUnsupportedLifetime`.
- No decorators, no multi-bindings and no variadic constructors.
- No optional parameters and no lazy providers.
- No global runtime or registry, and no reflective construction: reflection
  only derives an override key, and generated code calls constructors directly.

## Place in the ecosystem

| | |
|---|---|
| Layer | foundation |
| Umbrella milestone | M1 |
| Ecosystem dependencies | `contracts` |
| Optional adapters | none |
| Used by | `kernel`, `concertalis` |

No global service locator. Generated code calls constructors directly.

Every Concertalis component works without the framework distribution, an LLM,
MCP, a network connection or telemetry.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
