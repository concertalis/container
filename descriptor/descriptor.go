// Package descriptor exports the container nodes the intelligence graph
// ingests.
//
// Export reads declared descriptors and never resolves a package, calls a
// constructor or opens a connection. Every node and every edge carries its
// source span, and the wire form is byte-stable so a stored graph can be
// compared with a fresh export.
//
// ADR 0003 fixes the contract. The node and edge vocabulary is copied as string
// constants rather than imported from intelligence, because the container
// dependency budget allows only contracts; the cross-check test in this package
// keeps the copy honest.
package descriptor

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/concertalis/container"
	"github.com/concertalis/contracts"
)

// SchemaVersion is the schema version this package writes. A major-only version
// marshals as the number 1.
func SchemaVersion() contracts.SchemaVersion {
	return contracts.SchemaVersion{Major: 1}
}

// NodeKind is an intelligence node kind.
type NodeKind string

// The node kinds container emits.
const (
	NodeService     NodeKind = "service"
	NodeBinding     NodeKind = "binding"
	NodeConstructor NodeKind = "constructor"
)

// EdgeKind is an intelligence edge kind.
type EdgeKind string

// The edge kinds container emits.
const (
	EdgeBinds      EdgeKind = "binds"
	EdgeInjects    EdgeKind = "injects"
	EdgeReferences EdgeKind = "references"
	EdgeReturns    EdgeKind = "returns"
)

// Confidence says how a relationship was established. Container emits only
// declared: a composition root wrote the binding down.
type Confidence string

// Declared is the confidence of every exported edge.
const Declared Confidence = "declared"

// Node is one graph node.
//
//nolint:govet // fieldalignment: the wire order is the contract
type Node struct {
	ID            string                  `json:"id"`
	Kind          NodeKind                `json:"kind"`
	Name          string                  `json:"name"`
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	SourceSpan    contracts.SourceSpan    `json:"source_span"`
	ModuleVersion string                  `json:"module_version"`
	Revision      contracts.Revision      `json:"revision"`
}

// Edge is one directed graph edge, always attested by its evidence.
type Edge struct {
	From       string     `json:"from"`
	Kind       EdgeKind   `json:"kind"`
	To         string     `json:"to"`
	Confidence Confidence `json:"confidence"`
	Evidence   string     `json:"evidence"`
}

// Graph is the exported descriptor document.
//
//nolint:govet // fieldalignment: the wire order is the contract
type Graph struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	Revision      contracts.Revision      `json:"revision"`
	Nodes         []Node                  `json:"nodes"`
	Edges         []Edge                  `json:"edges"`
}

// Declaration is one descriptor together with the source site that declared it.
//
//nolint:govet // fieldalignment: the field order is the ADR 0003 sketch
type Declaration struct {
	Descriptor    container.Descriptor
	Package       string
	Span          contracts.SourceSpan
	ModuleVersion string
}

// Request is one export run.
type Request struct {
	Revision     contracts.Revision
	Declarations []Declaration
}

var (
	// ErrNoDeclarations reports an empty request.
	ErrNoDeclarations = errors.New("container/descriptor: no declarations")
	// ErrMissingPackage reports a declaration without its package.
	ErrMissingPackage = errors.New("container/descriptor: declaration has no package")
	// ErrMissingSpan reports a declaration without its source span.
	ErrMissingSpan = errors.New("container/descriptor: declaration has no source span")
)

// Export projects the declarations onto the intelligence graph.
//
// The request must be non-empty, every declaration needs its package and a
// non-zero valid source span, and the descriptor graph must pass
// container.Validate. On any error Export returns the zero Graph.
func Export(req Request) (Graph, error) {
	if len(req.Declarations) == 0 {
		return Graph{}, ErrNoDeclarations
	}

	descriptors := make([]container.Descriptor, len(req.Declarations))
	for i, declaration := range req.Declarations {
		if strings.TrimSpace(declaration.Package) == "" {
			return Graph{}, fmt.Errorf("%w (declaration %d)", ErrMissingPackage, i)
		}
		if declaration.Span.IsZero() {
			return Graph{}, fmt.Errorf("%w (declaration %d)", ErrMissingSpan, i)
		}
		if err := declaration.Span.Validate(); err != nil {
			return Graph{}, fmt.Errorf("container/descriptor: declaration %d: invalid source span: %w", i, err)
		}
		descriptors[i] = declaration.Descriptor
	}

	if violations := container.Validate(descriptors); violations != nil {
		return Graph{}, fmt.Errorf("container/descriptor: invalid graph for revision %q: %w", req.Revision, violations)
	}

	version := SchemaVersion()
	servicePrefix := kindPrefix(NodeService)
	bindingPrefix := kindPrefix(NodeBinding)
	constructorPrefix := kindPrefix(NodeConstructor)

	nodes := make(map[string]Node, len(req.Declarations)*3)
	edges := make(map[string]Edge, len(req.Declarations)*3)

	addEdge := func(edge Edge) {
		key := edge.From + "\x00" + string(edge.Kind) + "\x00" + edge.To
		if _, ok := edges[key]; !ok {
			edges[key] = edge
		}
	}

	for _, declaration := range req.Declarations {
		descriptor := declaration.Descriptor
		key := descriptor.Provides.String()
		serviceID := servicePrefix + ":" + key
		bindingID := bindingPrefix + ":" + key
		constructorID := constructorPrefix + ":" + declaration.Package + "." + descriptor.Provider

		nodes[serviceID] = Node{
			ID:            serviceID,
			Kind:          NodeService,
			Name:          key,
			SchemaVersion: version,
			SourceSpan:    declaration.Span,
			ModuleVersion: declaration.ModuleVersion,
			Revision:      req.Revision,
		}
		nodes[bindingID] = Node{
			ID:            bindingID,
			Kind:          NodeBinding,
			Name:          key,
			SchemaVersion: version,
			SourceSpan:    declaration.Span,
			ModuleVersion: declaration.ModuleVersion,
			Revision:      req.Revision,
		}
		// Duplicate declarations of one constructor in one package yield one
		// node; the first declaration supplies its source span.
		if _, ok := nodes[constructorID]; !ok {
			nodes[constructorID] = Node{
				ID:            constructorID,
				Kind:          NodeConstructor,
				Name:          descriptor.Provider,
				SchemaVersion: version,
				SourceSpan:    declaration.Span,
				ModuleVersion: declaration.ModuleVersion,
				Revision:      req.Revision,
			}
		}

		evidence := declarationEvidence(declaration, descriptor.Provider)
		addEdge(Edge{From: bindingID, Kind: EdgeBinds, To: serviceID, Confidence: Declared, Evidence: evidence})
		addEdge(Edge{From: bindingID, Kind: EdgeReferences, To: constructorID, Confidence: Declared, Evidence: evidence})
		addEdge(Edge{From: constructorID, Kind: EdgeReturns, To: serviceID, Confidence: Declared, Evidence: evidence})

		for _, required := range descriptor.Requires {
			subject := required.String()
			addEdge(Edge{
				From:       bindingID,
				Kind:       EdgeInjects,
				To:         servicePrefix + ":" + subject,
				Confidence: Declared,
				Evidence:   requiresEvidence(declaration, descriptor.Provider, subject),
			})
		}
	}

	graph := Graph{
		SchemaVersion: version,
		Revision:      req.Revision,
		Nodes:         make([]Node, 0, len(nodes)),
		Edges:         make([]Edge, 0, len(edges)),
	}
	for _, node := range nodes {
		graph.Nodes = append(graph.Nodes, node)
	}
	for _, edge := range edges {
		graph.Edges = append(graph.Edges, edge)
	}
	slices.SortFunc(graph.Nodes, func(a, b Node) int {
		return strings.Compare(a.ID, b.ID)
	})
	slices.SortFunc(graph.Edges, func(a, b Edge) int {
		if c := strings.Compare(a.From, b.From); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.Kind), string(b.Kind)); c != 0 {
			return c
		}
		return strings.Compare(a.To, b.To)
	})
	return graph, nil
}

// kindPrefix derives the ID prefix from the kind literal: lowercased, with
// spaces replaced by hyphens.
func kindPrefix(kind NodeKind) string {
	return strings.ReplaceAll(strings.ToLower(string(kind)), " ", "-")
}

func declarationEvidence(declaration Declaration, provider string) string {
	return fmt.Sprintf("%s:%d declares %s", declaration.Span.File, declaration.Span.StartLine, provider)
}

func requiresEvidence(declaration Declaration, provider, required string) string {
	return fmt.Sprintf("%s:%d: %s requires %s", declaration.Span.File, declaration.Span.StartLine, provider, required)
}
