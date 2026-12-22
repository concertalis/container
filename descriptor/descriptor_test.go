package descriptor_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/concertalis/container"
	"github.com/concertalis/container/descriptor"

	"github.com/concertalis/contracts"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func sampleRequest() descriptor.Request {
	return descriptor.Request{
		Revision: "9f2c1a",
		Declarations: []descriptor.Declaration{
			{
				Descriptor: container.Descriptor{
					Provider: "NewPostgresRepository",
					Provides: container.Key{Type: "*postgres.Repository"},
					Lifetime: container.Singleton,
				},
				Package: "example.com/app/postgres",
				Span: contracts.SourceSpan{
					File:        "internal/app/container.go",
					StartLine:   12,
					StartColumn: 1,
					EndLine:     12,
					EndColumn:   48,
				},
				ModuleVersion: "v0.3.0",
			},
			{
				Descriptor: container.Descriptor{
					Provider: "NewUserService",
					Provides: container.Key{Type: "*app.UserService"},
					Requires: []container.Key{{Type: "*postgres.Repository"}},
					Lifetime: container.Singleton,
				},
				Package: "example.com/app",
				Span: contracts.SourceSpan{
					File:        "internal/app/container.go",
					StartLine:   13,
					StartColumn: 1,
					EndLine:     13,
					EndColumn:   61,
				},
				ModuleVersion: "v0.3.0",
			},
		},
	}
}

func marshalIndent(t *testing.T, graph descriptor.Graph) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := json.MarshalWrite(&buffer, graph, jsontext.WithIndent("  ")); err != nil {
		t.Fatalf("marshal graph: %v", err)
	}
	buffer.WriteByte('\n')
	return buffer.Bytes()
}

func TestSchemaVersion(t *testing.T) {
	t.Parallel()

	got := descriptor.SchemaVersion()
	want := contracts.SchemaVersion{Major: 1}
	if got != want {
		t.Fatalf("SchemaVersion() = %s, want %s", got, want)
	}
}

func TestExportMatchesGolden(t *testing.T) {
	t.Parallel()

	graph, err := descriptor.Export(sampleRequest())
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	got := marshalIndent(t, graph)

	path := filepath.Join("testdata", "two-bindings.golden.json")
	if *update {
		if mkdirErr := os.MkdirAll(filepath.Dir(path), 0o755); mkdirErr != nil {
			t.Fatalf("create testdata: %v", mkdirErr)
		}
		if writeErr := os.WriteFile(path, got, 0o644); writeErr != nil {
			t.Fatalf("write golden: %v", writeErr)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("graph does not match %s\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}

func TestJSONIsByteStable(t *testing.T) {
	t.Parallel()

	request := sampleRequest()
	firstGraph, err := descriptor.Export(request)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	secondGraph, err := descriptor.Export(request)
	if err != nil {
		t.Fatalf("Export again: %v", err)
	}
	first, err := json.Marshal(firstGraph)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	second, err := json.Marshal(secondGraph)
	if err != nil {
		t.Fatalf("marshal again: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("graph JSON is not byte-stable across two runs")
	}
	if !bytes.Equal(marshalIndent(t, firstGraph), marshalIndent(t, firstGraph)) {
		t.Fatal("indented graph JSON is not byte-stable")
	}
}

func TestExportErrorsReturnZeroGraph(t *testing.T) {
	t.Parallel()

	withPackage := sampleRequest().Declarations[0]
	withoutPackage := withPackage
	withoutPackage.Package = ""
	withoutSpan := withPackage
	withoutSpan.Span = contracts.SourceSpan{}

	//nolint:govet // fieldalignment: keep the table fields readable in order
	tests := []struct {
		name    string
		request descriptor.Request
		want    error
	}{
		{"empty input", descriptor.Request{}, descriptor.ErrNoDeclarations},
		{"missing package", descriptor.Request{Declarations: []descriptor.Declaration{withoutPackage}}, descriptor.ErrMissingPackage},
		{"missing span", descriptor.Request{Declarations: []descriptor.Declaration{withoutSpan}}, descriptor.ErrMissingSpan},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			graph, err := descriptor.Export(tc.request)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Export error = %v, want %v", err, tc.want)
			}
			if len(graph.Nodes) != 0 || len(graph.Edges) != 0 || !graph.SchemaVersion.IsZero() || graph.Revision != "" {
				t.Fatalf("Export returned a non-zero graph on error: %+v", graph)
			}
		})
	}
}

func TestInvalidGraphIsReturnedAsViolations(t *testing.T) {
	t.Parallel()

	request := descriptor.Request{
		Declarations: []descriptor.Declaration{
			{
				Descriptor: container.Descriptor{
					Provider: "NewUserService",
					Provides: container.Key{Type: "*app.UserService"},
					Requires: []container.Key{{Type: "*postgres.Repository"}},
					Lifetime: container.Singleton,
				},
				Package: "example.com/app",
				Span:    contracts.SourceSpan{File: "internal/app/container.go", StartLine: 13},
			},
		},
	}
	graph, err := descriptor.Export(request)
	if err == nil {
		t.Fatal("Export accepted a graph with a missing binding")
	}
	var violations container.Violations
	if !errors.As(err, &violations) {
		t.Fatalf("error = %v, want a container.Violations value", err)
	}
	if len(violations) == 0 || violations[0].Kind != container.MissingBinding {
		t.Fatalf("violations = %v, want a missing binding", violations)
	}
	if len(graph.Nodes) != 0 || len(graph.Edges) != 0 || !graph.SchemaVersion.IsZero() {
		t.Fatalf("Export returned a non-zero graph on error: %+v", graph)
	}
}

// TestHashInKeyTypeIsRefused covers the first ID case in ADR 0003's
// Consequences: a qualified key and a type name carrying '#' must not both be
// constructible.
func TestHashInKeyTypeIsRefused(t *testing.T) {
	t.Parallel()

	qualified := container.Key{Type: "a", Qualifier: "read"}
	if err := qualified.Validate(); err != nil {
		t.Fatalf("qualified key Validate: %v", err)
	}
	graph, err := descriptor.Export(descriptor.Request{
		Declarations: []descriptor.Declaration{{
			Descriptor: container.Descriptor{
				Provider: "New",
				Provides: qualified,
				Lifetime: container.Singleton,
			},
			Package: "example.com/a",
			Span:    contracts.SourceSpan{File: "a.go", StartLine: 1},
		}},
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if _, ok := nodeByID(graph, "binding:a#read"); !ok {
		t.Fatalf("nodes = %v, want binding:a#read", nodeIDs(graph))
	}

	hashed := container.Key{Type: "a#read"}
	if validateErr := hashed.Validate(); validateErr == nil {
		t.Fatal("Key{Type: \"a#read\"}.Validate accepted a '#' in the type name")
	}
	graph, err = descriptor.Export(descriptor.Request{
		Declarations: []descriptor.Declaration{{
			Descriptor: container.Descriptor{
				Provider: "New",
				Provides: hashed,
				Lifetime: container.Singleton,
			},
			Package: "example.com/a",
			Span:    contracts.SourceSpan{File: "a.go", StartLine: 1},
		}},
	})
	if err == nil {
		t.Fatal("Export accepted a key whose type carries '#'")
	}
	if len(graph.Nodes) != 0 || len(graph.Edges) != 0 {
		t.Fatalf("Export returned a non-zero graph on error: %+v", graph)
	}
}

// TestCaseDistinctKeysStayDistinct covers the second ID case: *app.User and
// *app.user are two nodes because nothing is case-folded.
func TestCaseDistinctKeysStayDistinct(t *testing.T) {
	t.Parallel()

	export := func(provider, keyType string) descriptor.Declaration {
		return descriptor.Declaration{
			Descriptor: container.Descriptor{
				Provider: provider,
				Provides: container.Key{Type: keyType},
				Lifetime: container.Singleton,
			},
			Package: "example.com/app",
			Span:    contracts.SourceSpan{File: "internal/app/container.go", StartLine: 1},
		}
	}
	graph, err := descriptor.Export(descriptor.Request{
		Declarations: []descriptor.Declaration{
			export("NewUser", "*app.User"),
			export("NewLowerUser", "*app.user"),
		},
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	for _, want := range []string{"binding:*app.User", "binding:*app.user", "service:*app.User", "service:*app.user"} {
		if _, ok := nodeByID(graph, want); !ok {
			t.Errorf("missing node %q in %v", want, nodeIDs(graph))
		}
	}
}

// TestConstructorIDSplitsAtLastDot covers the third ID case.
func TestConstructorIDSplitsAtLastDot(t *testing.T) {
	t.Parallel()

	graph, err := descriptor.Export(descriptor.Request{
		Declarations: []descriptor.Declaration{{
			Descriptor: container.Descriptor{
				Provider: "NewDecoder",
				Provides: container.Key{Type: "*yaml.Decoder"},
				Lifetime: container.Singleton,
			},
			Package: "gopkg.in/yaml.v3",
			Span:    contracts.SourceSpan{File: "internal/yaml/container.go", StartLine: 7},
		}},
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	const id = "constructor:gopkg.in/yaml.v3.NewDecoder"
	node, ok := nodeByID(graph, id)
	if !ok {
		t.Fatalf("missing node %q in %v", id, nodeIDs(graph))
	}
	if node.Name != "NewDecoder" {
		t.Errorf("node.Name = %q, want NewDecoder", node.Name)
	}
	subject := strings.TrimPrefix(id, "constructor:")
	dot := strings.LastIndex(subject, ".")
	if dot < 0 {
		t.Fatalf("constructor subject %q has no dot", subject)
	}
	if got := subject[:dot]; got != "gopkg.in/yaml.v3" {
		t.Errorf("package = %q, want gopkg.in/yaml.v3", got)
	}
	if got := subject[dot+1:]; got != "NewDecoder" {
		t.Errorf("provider = %q, want NewDecoder", got)
	}
}

// TestEveryIDRoundTrips covers the fourth ID case: every emitted ID splits back
// into its kind prefix and subject and rebuilds the key or constructor it came
// from.
func TestEveryIDRoundTrips(t *testing.T) {
	t.Parallel()

	request := sampleRequest()
	graph, err := descriptor.Export(request)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	packages := make(map[string]struct{}, len(request.Declarations))
	for _, declaration := range request.Declarations {
		packages[declaration.Package] = struct{}{}
	}

	for _, node := range graph.Nodes {
		prefix, subject, ok := strings.Cut(node.ID, ":")
		if !ok {
			t.Fatalf("node ID %q has no ':'", node.ID)
		}
		if want := strings.ReplaceAll(strings.ToLower(string(node.Kind)), " ", "-"); prefix != want {
			t.Errorf("node %q prefix = %q, want %q", node.ID, prefix, want)
		}
		switch node.Kind {
		case descriptor.NodeService, descriptor.NodeBinding:
			typeName, qualifier, _ := strings.Cut(subject, "#")
			key := container.Key{Type: typeName, Qualifier: qualifier}
			if err := key.Validate(); err != nil {
				t.Errorf("node %q rebuilds invalid key %+v: %v", node.ID, key, err)
			}
			if key.String() != subject {
				t.Errorf("node %q subject = %q, rebuilt key renders %q", node.ID, subject, key.String())
			}
			if node.Name != subject {
				t.Errorf("node %q name = %q, want subject %q", node.ID, node.Name, subject)
			}
		case descriptor.NodeConstructor:
			dot := strings.LastIndex(subject, ".")
			if dot < 0 {
				t.Fatalf("constructor subject %q has no dot", subject)
			}
			pkg, provider := subject[:dot], subject[dot+1:]
			if provider != node.Name {
				t.Errorf("node %q provider = %q, node.Name = %q", node.ID, provider, node.Name)
			}
			if builder, want := prefix+":"+pkg+"."+provider, node.ID; builder != want {
				t.Errorf("rebuilt constructor ID = %q, want %q", builder, want)
			}
			if _, ok := packages[pkg]; !ok {
				t.Errorf("node %q package %q was not declared", node.ID, pkg)
			}
		default:
			t.Errorf("node %q has unexpected kind %q", node.ID, node.Kind)
		}
	}
}

func TestDuplicateConstructorDeclarationsYieldOneNode(t *testing.T) {
	t.Parallel()

	declaration := func(provides string) descriptor.Declaration {
		return descriptor.Declaration{
			Descriptor: container.Descriptor{
				Provider: "NewEach",
				Provides: container.Key{Type: provides},
				Lifetime: container.Singleton,
			},
			Package: "example.com/app",
			Span:    contracts.SourceSpan{File: "internal/app/container.go", StartLine: 5},
		}
	}
	graph, err := descriptor.Export(descriptor.Request{
		Declarations: []descriptor.Declaration{declaration("*app.A"), declaration("*app.B")},
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	count := 0
	for _, node := range graph.Nodes {
		if node.ID == "constructor:example.com/app.NewEach" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("constructor nodes = %d, want 1", count)
	}
}

func TestNodeKindsMatchIntelligenceADR(t *testing.T) {
	t.Parallel()

	path := filepath.Join("..", "..", "intelligence", "docs", "adr", "0001-public-contract.md")
	adr, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("%s is not checked out; the cross-repo kind check needs the sibling", path)
	}
	if err != nil {
		t.Fatalf("read intelligence ADR: %v", err)
	}
	for _, name := range []string{
		"NodeService", "NodeBinding", "NodeConstructor",
		"EdgeBinds", "EdgeInjects", "EdgeReferences", "EdgeReturns",
		"Declared",
	} {
		if !bytes.Contains(adr, []byte(name)) {
			t.Errorf("intelligence ADR does not list %s", name)
		}
	}
	if !bytes.Contains(adr, []byte("twenty-six node kinds")) {
		t.Error("intelligence ADR no longer fixes twenty-six node kinds; re-check the mapping")
	}
	if !bytes.Contains(adr, []byte("`NodeService` is `service:`")) {
		t.Error("intelligence ADR no longer derives the service prefix from the kind literal")
	}
	checks := []struct {
		got  string
		want string
	}{
		{string(descriptor.NodeService), "service"},
		{string(descriptor.NodeBinding), "binding"},
		{string(descriptor.NodeConstructor), "constructor"},
		{string(descriptor.EdgeBinds), "binds"},
		{string(descriptor.EdgeInjects), "injects"},
		{string(descriptor.EdgeReferences), "references"},
		{string(descriptor.EdgeReturns), "returns"},
		{string(descriptor.Declared), "declared"},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("literal = %q, want intelligence ADR's %q", check.got, check.want)
		}
	}
}

func nodeByID(graph descriptor.Graph, id string) (descriptor.Node, bool) {
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node, true
		}
	}
	return descriptor.Node{}, false
}

func nodeIDs(graph descriptor.Graph) []string {
	ids := make([]string, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		ids = append(ids, node.ID)
	}
	slices.Sort(ids)
	return ids
}
