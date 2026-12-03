# ADR 0003: The descriptor export contract

- **Status:** Accepted
- **Date:** 2026-12-03
- **Deciders:** Phillarmonic Software
- **Scope:** the v0.2.0 `container/descriptor` package
- **Sources:** ecosystem specification §12.1; container ADRs 0001 and 0002; intelligence ADR 0001; contracts ADR 0001

## Context

Specification §12.1 fixes a graph of twenty-six node kinds and twenty edge kinds.
`container` owns three of those kinds (`service`, `binding`, `constructor`) and
four of those edges (`binds`, `injects`, `references`, `returns`). The engine that
reads the graph, `intelligence`, publishes the vocabulary but not an encoder.

ADR 0002 deferred the descriptor file. The reason was ordering: the generator and
runtime had to exist before there was a graph worth exporting. They now do, so
v0.2.0 adds the export, and this ADR fixes it before any JSON is written, because
a node ID or a field name is what other components store.

Two constraints shape the decision:

- **The dependency budget.** `container` may depend on `contracts` and nothing
  else. It may not import `intelligence`, so the vocabulary is copied as pinned
  string constants and checked against the intelligence ADR, not linked to it.
- **No construction.** Export reads descriptors and never resolves a package,
  calls a constructor or opens a connection. That is the same rule the generator
  follows, and it is why the export can run in CI on a machine with no database.

## Decision

### 1. A subpackage carries the wire form

`github.com/concertalis/container/descriptor` is a separate package. The root
package keeps its stdlib-only dependency, the generator keeps `go/packages`, and
the export keeps `contracts` and JSON. An application that does not use
intelligence never imports the new package, so it pays nothing for it.

### 2. Three node kinds, named the way intelligence names them

One `service` node per provided key, one `binding` node per descriptor, and one
`constructor` node per `(package, provider)` pair. The strings are the ones
intelligence ADR 0001 §5 fixes:

| Constant | Wire value | Node |
|---|---|---|
| `NodeService` | `"service"` | a key an application can ask for |
| `NodeBinding` | `"binding"` | the descriptor that binds the key |
| `NodeConstructor` | `"constructor"` | the provider function |

A `service` or `binding` node's name is the key exactly as `Key.String` renders
it, qualifier included. A `constructor` node's name is the provider name.

### 3. Four edges, each one direction

Every edge reads from the declaration outward:

| Edge | From | To | Meaning |
|---|---|---|---|
| `binds` | `binding:<key>` | `service:<key>` | this binding resolves this key |
| `references` | `binding:<key>` | `constructor:<package>.<provider>` | this binding names this constructor |
| `returns` | `constructor:<package>.<provider>` | `service:<key>` | this constructor returns this key |
| `injects` | `binding:<key>` | `service:<required>` | this binding needs this key |

No other edge is emitted. In particular there is no `implements` edge when a
descriptor provides an interface and the constructor returns a concrete type:
the descriptor says the generator proved assignability, and container itself did
not observe the implementation relationship. An edge nobody observed is left
out, which is §12.1's rule applied literally.

### 4. IDs are kind-prefixed, not `contracts.QualifiedID`

A node ID is `<kind>:<subject>`:

```text
service:*app.UserService
binding:*app.UserService#read
constructor:example.com/app.NewUserService
```

The root identifier cannot be reused here. `contracts.QualifiedID` restricts both
parts to `[a-z0-9]([a-z0-9._-]*[a-z0-9])?`; a container key is a Go type name
with uppercase letters, a leading `*` and an optional `#qualifier`. Lowercasing
would collide `app.User` with `app.user`, and the graph could no longer tell two
bindings apart. Intelligence's own example ID is `svc:app.UserService`, which is
also a kind-prefixed string rather than a `QualifiedID`, so the export follows the
graph it is written for.

`contracts` still supplies the values that fit: `SchemaVersion`, `SourceSpan` and
`Revision`.

### 5. A declaration carries its source

The exporter is given descriptors that are already declared, and it requires the
declaration site:

```go
declaration := descriptor.Declaration{
	Descriptor:    container.Descriptor{ /* provider, key, requires, lifetime */ },
	Package:       "example.com/app/postgres",
	Span:          contracts.SourceSpan{File: "internal/app/container.go", StartLine: 12, StartColumn: 1, EndLine: 12, EndColumn: 48},
	ModuleVersion: "v0.3.0",
}
```

`Package` and a non-zero, valid `Span` are required. A descriptor without a source
is refused with `ErrMissingSpan` or `ErrMissingPackage`, because §12.1 says every
node carries a span and a synthetic one would record a location that does not
exist. `ModuleVersion` may be empty, which means the caller did not know it, the
same meaning the empty revision has in contracts.

`Request.Revision` is copied into the graph and into every node. It is opaque: the
caller computes it, and an empty value means unknown. The export does not hash its
own input, because the revision names the project revision the declarations were
read from, not the file this package wrote.

### 6. Every edge is declared, and says why

The only confidence category the export emits is `declared`, spelled `"declared"`
like intelligence ADR 0001 §5. The container knows a binding because a
composition root wrote it down, not because it ran an analysis.

Evidence is the declaration site and the fact it supports:

- `internal/app/container.go:12 declares NewPostgresRepository`
- `internal/app/container.go:13: NewUserService requires *postgres.Repository`

Both strings start with `file:line`, so a consumer can jump to the source. No edge
is emitted without evidence.

### 7. The wire form is fixed and byte-stable

The graph marshals with `encoding/json/v2` in this shape:

```json
{
  "schema_version": 1,
  "revision": "9f2c1a",
  "nodes": [
    {
      "id": "binding:*app.UserService",
      "kind": "binding",
      "name": "*app.UserService",
      "schema_version": 1,
      "source_span": {
        "file": "internal/app/container.go",
        "start_line": 13,
        "start_column": 1,
        "end_line": 13,
        "end_column": 61
      },
      "module_version": "v0.3.0",
      "revision": "9f2c1a"
    }
  ],
  "edges": [
    {
      "from": "binding:*app.UserService",
      "kind": "binds",
      "to": "service:*app.UserService",
      "confidence": "declared",
      "evidence": "internal/app/container.go:13 declares NewUserService"
    }
  ]
}
```

The snippet is one node and one edge; the golden file under
`descriptor/testdata` holds the whole two-binding graph. The rules that make it
stable:

1. Nodes are sorted by ID, edges by `from`, then `kind`, then `to`.
2. Duplicate declarations of one constructor in one package yield one node.
3. `Export` is pure: the same request returns the same graph, and marshalling it
   twice returns identical bytes.
4. `contracts.SchemaVersion{Major: 1}` writes as the number `1`, which is the
   form §12.3 uses.

Every node carries `schema_version`, its qualified ID and its source span. The
graph carries the same version, so a reader can reject a document before walking
it.

### 8. Errors

```go
var (
	ErrNoDeclarations = errors.New("container/descriptor: no declarations")
	ErrMissingPackage = errors.New("container/descriptor: declaration has no package")
	ErrMissingSpan    = errors.New("container/descriptor: declaration has no source span")
)
```

A graph that `container.Validate` rejects is returned as that `Violations` value,
wrapped with the request context, so the caller reads the same violation text the
rest of the module produces. `Export` never panics and never partially writes:
it returns a zero graph on error.

### 9. Versioning

The export is schema `1.0.0`. Adding a field or a node kind that intelligence has
already published is a minor version; renaming or removing a field, an ID prefix,
a kind or an edge is a major version, because a stored graph becomes unreadable.
A new kind must exist in intelligence first: emitting a name the graph validator
rejects is not an additive change, it is a broken document.

### 10. Dependency budget

| Package | Imports |
|---|---|
| `container` | standard library, one documented `reflect` call |
| `container/gen` | `go/packages`, standard library |
| `container/descriptor` | standard library, `contracts`, `container` |

`go.mod` gains `github.com/concertalis/contracts v0.1.0`, published. The root
package and the generated file still import neither `contracts` nor
`container/descriptor`; a generated container stays plain Go.

## API sketch

```go
package descriptor

import (
	"encoding/json/v2"
	"errors"

	"github.com/concertalis/contracts"
	"github.com/concertalis/container"
)

func SchemaVersion() contracts.SchemaVersion

type NodeKind string

const (
	NodeService     NodeKind = "service"
	NodeBinding     NodeKind = "binding"
	NodeConstructor NodeKind = "constructor"
)

type EdgeKind string

const (
	EdgeBinds      EdgeKind = "binds"
	EdgeInjects    EdgeKind = "injects"
	EdgeReferences EdgeKind = "references"
	EdgeReturns    EdgeKind = "returns"
)

type Confidence string

const Declared Confidence = "declared"

type Node struct {
	ID            string                  `json:"id"`
	Kind          NodeKind                `json:"kind"`
	Name          string                  `json:"name"`
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	SourceSpan    contracts.SourceSpan    `json:"source_span"`
	ModuleVersion string                  `json:"module_version"`
	Revision      contracts.Revision      `json:"revision"`
}

type Edge struct {
	From       string        `json:"from"`
	Kind       EdgeKind      `json:"kind"`
	To         string        `json:"to"`
	Confidence Confidence    `json:"confidence"`
	Evidence   string        `json:"evidence"`
}

type Graph struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	Revision      contracts.Revision      `json:"revision"`
	Nodes         []Node                  `json:"nodes"`
	Edges         []Edge                  `json:"edges"`
}

type Declaration struct {
	Descriptor    container.Descriptor
	Package       string
	Span          contracts.SourceSpan
	ModuleVersion string
}

type Request struct {
	Revision     contracts.Revision
	Declarations []Declaration
}

func Export(req Request) (Graph, error)
```

## Non-goals

- **Construction or resolution.** No constructor runs, no package loads, no
  database connects. `gen` owns go/types; this package owns JSON.
- **The rest of the graph.** Packages, symbols, types, DTOs, routes, validators,
  repositories and every other kind belong to the extractors that can observe
  them. Container emits what a descriptor says and nothing more.
- **Inferred edges.** No `implements`, no transitive `injects`, no `decorates`.
  A future decorator feature adds its edge when it exists.
- **Writing files.** `Export` returns a value; the caller decides where it goes.
- **Content addressing.** The revision is the caller's project revision. Snapshot
  hashing and redaction belong to the intelligence snapshot layer.

## Consequences

An application or a test can write a `container.descriptors.json` that
intelligence reads without building the application, and every fact in it points
at a line of source. The cost is that a caller who has only a
`[]container.Descriptor`, with no declaration site, cannot use the export; it
must keep the span it already knows or say nothing. That is deliberate: the
alternative is a graph whose spans are guesses.

Because the vocabulary is copied rather than imported, a rename in intelligence
does not break this package's build. The golden JSON and the cross-check in the
descriptor task are what make the copy visible. The kind values are also
validated by intelligence itself when it reads the document, so a mismatch fails
where it matters.

## Validation

```console
$ test -s docs/adr/0003-descriptor-export.md
$ xdrun ci
```

The first command is the plan's check that this record is not empty. The second
runs the module gate, including the strict documentation build this page is part
of.
