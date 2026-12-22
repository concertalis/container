# ADR 0001: The container public contract

- **Status:** Accepted
- **Date:** 2026-12-02
- **Deciders:** Phillarmonic Software
- **Scope:** the v0.1.0 public API of `github.com/concertalis/container`
- **Sources:** ecosystem specification §3 (Container), ADR 0003, `contracts` ADR 0001

## Context

The specification gives the container one job and one shape: register ordinary
constructor functions with explicit bindings, qualifiers, tags, decorators and
lifetimes; support application, request/message and transient scopes; validate
assignability, ambiguity, missing bindings, cycles, scope leaks and ordering;
never inject a request-scoped instance into a singleton; propagate constructor
errors and run cleanup functions on failure. Generated output is plain Go with a
source mapping and a graph fingerprint.

It also gives one prohibition that decides the API: "Lazy providers are explicit
typed dependencies, not global lookups", and §2 forbids cycles by keeping
interfaces at the consumer. A package-level registry that any init function can
write to is a global service locator, and this ecosystem does not have one.

The specification's own example is a package-level registration:

```go
// Proposed descriptor API; generator validates constructor signatures.
container.Provide(NewPostgresRepository)
container.Provide(NewUserService)
container.Bind[UserRepository, *PostgresRepository]()
```

That example cannot stand as written. `container.Provide` implies mutable package
state, and `Bind[A, B]` implies that Go can infer a constructor's parameters from
two type arguments, which the same section tells us not to pretend. v0.1.0
therefore publishes the descriptor and the validation pass, and this ADR records
the replacement form for the example.

## Decision

### 1. A graph is a value

The container does not hold a registry. A graph is a slice of descriptors:

```go
graph := []container.Descriptor{
	{Provider: "NewPostgresRepository", Provides: container.Key{Type: "*postgres.Repository"}, Lifetime: container.Singleton},
	{Provider: "NewUserService", Provides: container.Key{Type: "*app.UserService"}, Lifetime: container.Singleton,
		Requires: []container.Key{{Type: "*postgres.Repository"}}},
}
if violations := container.Validate(graph); violations != nil {
	return violations
}
```

The caller builds the graph, validates it, and constructs from it. Nothing is
registered by importing a package, so two applications in one process cannot
collide, and a test can validate a graph without booting one.

This is the amendment the specification example needs: the two `Provide` calls
become two descriptors, and `Bind[A, B]` becomes a `Requires` entry whose `Type`
is the interface name. A later milestone adds a generated `Bind` helper that
writes those descriptors, not a global one.

### 2. Keys, not types

A key is a type name plus an optional qualifier:

```go
container.Key{Type: "repo.User"}
container.Key{Type: "repo.User", Qualifier: "readonly"}
```

Both parts are non-empty strings. The qualifier follows the identifier rule from
`contracts` ADR 0001; the type name may carry a package path and a pointer star
because it names a Go type, not an identifier. It may not contain `#`, because
`Key.String` writes `#` between the type and the qualifier and ADR 0003 §4 reads
it back as the separator: a type carrying one would make two different keys render
the same string. A Go type can never contain `#`, so the check rejects nothing
that could exist. The qualifier exists so two providers of the same type stay
distinguishable, which is what the specification's "qualifiers" mean.

### 3. Lifetimes

Three lifetimes, ordered by how long an instance lives:

| Lifetime | Meaning |
|---|---|
| `Singleton` | one instance for the application |
| `Scoped` | one instance per request, message or explicit scope |
| `Transient` | a new instance per resolution |

A singleton that requires a scoped or transient binding is a scope leak: the
long-lived object captures a short-lived one. A scoped binding may require a
transient; a transient may require anything. The validator reports a leak, it
does not repair it.

### 4. Validation

`Validate` returns every violation in a deterministic order (kind, then key, then
provider) and never stops at the first one, because a build error that lists one
problem at a time wastes a developer's afternoon.

| Violation | Condition |
|---|---|
| `DuplicateProvider` | two descriptors provide the same key |
| `MissingBinding` | a descriptor requires a key nothing provides |
| `Cycle` | the requires-edges form a cycle |
| `ScopeLeak` | a singleton requires a scoped binding |
| `ScopeLeak` | a singleton requires a transient binding |
| `InvalidDescriptor` | empty provider, zero key, unknown lifetime, duplicate require |

Validation is static. It inspects descriptors and never constructs anything, so it
runs in a unit test and in a build step with no infrastructure.

### 5. API sketch for v0.1.0

```go
package container

type Key struct {
	Type      string
	Qualifier string
}

func (k Key) String() string
func (k Key) Validate() error
func (k Key) IsZero() bool

type Lifetime uint8

const (
	Singleton Lifetime = iota + 1
	Scoped
	Transient
)

func ParseLifetime(s string) (Lifetime, error)
func (l Lifetime) String() string

type Descriptor struct {
	Provider string
	Provides Key
	Requires []Key
	Lifetime Lifetime
}

func (d Descriptor) Validate() error

type ViolationKind uint8

const (
	InvalidDescriptor ViolationKind = iota + 1
	DuplicateProvider
	MissingBinding
	Cycle
	ScopeLeak
)

func (k ViolationKind) String() string

type Violation struct {
	Kind   ViolationKind
	Key    Key
	Detail string
}

func (v Violation) Error() string

type Violations []Violation

func (v Violations) Error() string

func Validate(descriptors []Descriptor) Violations
```

`Validate` returns a nil `Violations` when the graph is sound, so `if violations
:= Validate(g); violations != nil` is the whole check.

### 6. Error model

Constructor errors are not modelled here: this package does not call
constructors in v0.1.0. The errors it owns are graph violations, a value type that
implements `error` on the slice so a caller can return it straight out of a build
step or a test. `Violations.Error` renders the count and each violation on its own
line, which is what a compiler-style report needs.

`Key.Validate` and `Descriptor.Validate` return an error for a malformed value,
using the same lower-level shape as `contracts`: a plain `error` whose message
names the field. They are not wrapped in `contracts.ErrInvalid` because this
module does not import `contracts` yet; when it does, the sentinel replaces the
ad-hoc error.

### 7. Allowed ecosystem dependencies

`contracts`, matching the specification §2 row:

| Component | Allowed direct ecosystem dependencies |
|---|---|
| `container` | `contracts` |

`contracts` is not published, so v0.1.0 has no `require` line and the probe keeps
the one shared shape it needs (`Key` semantics) locally. The first published
release replaces that copy with an import. No optional adapter, no nested module.

### 8. Descriptor node kinds exported to the intelligence graph

v0.1.0 exports none at runtime: it validates a graph the caller already built and
writes no descriptor file. The vocabulary it will export, when the generator
lands, follows §12.1: node kinds `service`, `binding` and `constructor`, and edge
kinds `binds`, `injects` and `decorates`. Recording that now keeps the generator
honest later; claiming it now would claim a file that does not exist.

### 9. Milestone and compatibility

v0.1.0 is validation only, in M1. Instantiation, scopes and the generator are
later milestones and change this contract by adding types, not by changing these
signatures.

## Non-goals

- **A global registry.** No `Provide` at package level, no mutable state, no
  `init` registration.
- **Reflection-based resolution.** The specification asks for generated plain Go;
  reflection would make the graph invisible to `intelligence` and to the compiler.
- **Decorators in v0.1.0.** The specification lists them; they change the graph
  shape (a decorator provides the same key as the thing it wraps), so they get
  their own decision when the generator lands.
- **Ordering guarantees beyond determinism.** Descriptors are validated, not
  instantiated, so "start hooks in dependency order" belongs to `kernel`.

## Consequences

A failing graph is a value the caller can print, test and diff, which is cheaper
than a panic during boot. The validator is pure, so it is the first part of this
module that can be relied on in a test.

The specification's example no longer compiles as written, and this ADR says so
instead of leaving a reader to discover it. The replacement is longer; it is also
the only form that does not put a registry in a package.

## Validation

```console
$ test -s docs/adr/0001-public-contract.md
$ go vet ./...
$ go test -race ./...
$ xdrun ci
```

The probe compiles the sketch and the amended example, and its tests cover each
violation kind with a graph that triggers it and one that does not.
