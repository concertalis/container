package container

import (
	"strings"
	"testing"
)

func validGraph() []Descriptor {
	return []Descriptor{
		{Provider: "NewPostgresRepository", Provides: key("*postgres.Repository"), Lifetime: Singleton},
		{Provider: "NewUserService", Provides: key("*app.UserService"), Requires: []Key{key("*postgres.Repository")}, Lifetime: Singleton},
	}
}

func TestValidateCleanGraph(t *testing.T) {
	t.Parallel()

	if violations := Validate(validGraph()); violations != nil {
		t.Fatalf("Validate on a sound graph: got %v, want nil", violations)
	}
}

func TestValidateViolations(t *testing.T) {
	t.Parallel()

	graph := []Descriptor{
		{Provider: "A", Provides: key("a.A"), Requires: []Key{key("a.B")}, Lifetime: Singleton},
		{Provider: "B", Provides: key("a.B"), Requires: []Key{key("a.A")}, Lifetime: Singleton},
		{Provider: "Dup", Provides: key("a.C"), Lifetime: Singleton},
		{Provider: "Dup2", Provides: key("a.C"), Lifetime: Singleton},
		{Provider: "Missing", Provides: key("a.D"), Requires: []Key{key("a.Nope")}, Lifetime: Transient},
		{Provider: "Leak", Provides: key("a.E"), Requires: []Key{key("a.F")}, Lifetime: Singleton},
		{Provider: "Scoped", Provides: key("a.F"), Lifetime: Scoped},
	}
	violations := Validate(graph)

	kinds := make(map[ViolationKind]int, 4)
	for _, violation := range violations {
		kinds[violation.Kind]++
	}
	for _, kind := range []ViolationKind{DuplicateProvider, MissingBinding, Cycle, ScopeLeak} {
		if kinds[kind] == 0 {
			t.Errorf("missing %s in %v", kind, violations)
		}
	}

	text := violations.Error()
	for _, want := range []string{"graph violations:", "duplicate provider: a.C", "missing binding: a.Nope", "cycle: a.A", "scope leak: a.F"} {
		if !strings.Contains(text, want) {
			t.Errorf("Error output %q does not contain %q", text, want)
		}
	}
}

func TestScopeLeakNamesTheKey(t *testing.T) {
	t.Parallel()

	graph := []Descriptor{
		{Provider: "NewRequestCache", Provides: key("app.RequestCache"), Lifetime: Scoped},
		{Provider: "NewSingleton", Provides: key("app.Singleton"), Requires: []Key{key("app.RequestCache")}, Lifetime: Singleton},
	}
	violations := Validate(graph)
	if len(violations) != 1 {
		t.Fatalf("violations: got %v, want exactly one scope leak", violations)
	}
	violation := violations[0]
	if violation.Kind != ScopeLeak {
		t.Fatalf("kind: got %v, want %v", violation.Kind, ScopeLeak)
	}
	if got, want := violation.Key.String(), "app.RequestCache"; got != want {
		t.Errorf("key: got %q, want %q", got, want)
	}
	if !strings.Contains(violation.Detail, "scoped") {
		t.Errorf("detail: %q does not name the scoped lifetime", violation.Detail)
	}
}

func TestCycleNamesBothKeys(t *testing.T) {
	t.Parallel()

	graph := []Descriptor{
		{Provider: "NewA", Provides: key("app.A"), Requires: []Key{key("app.B")}, Lifetime: Singleton},
		{Provider: "NewB", Provides: key("app.B"), Requires: []Key{key("app.A")}, Lifetime: Singleton},
	}
	violations := Validate(graph)
	if len(violations) != 1 {
		t.Fatalf("violations: got %v, want exactly one cycle", violations)
	}
	violation := violations[0]
	if violation.Kind != Cycle {
		t.Fatalf("kind: got %v, want %v", violation.Kind, Cycle)
	}
	for _, want := range []string{"app.A", "app.B"} {
		if !strings.Contains(violation.Detail, want) {
			t.Errorf("detail: %q does not name %q", violation.Detail, want)
		}
	}
}

func TestValidateAccessor(t *testing.T) {
	t.Parallel()

	graph := validGraph()
	graph[0].Accessor = "Repository"
	graph[1].Accessor = "Service"
	if violations := Validate(graph); violations != nil {
		t.Fatalf("Validate with distinct accessors: %v", violations)
	}

	for _, name := range []string{"repository", "Service Name", "1Service", "_Service", "Service!"} {
		descriptor := Descriptor{Provider: "New", Provides: key("a.A"), Lifetime: Singleton, Accessor: name}
		if err := descriptor.Validate(); err == nil {
			t.Errorf("accessor %q: got nil, want an error", name)
		}
	}
}

func TestValidateAllowsSameAccessorInTwoBundles(t *testing.T) {
	t.Parallel()

	// kernel validates the descriptors of every bundle together, and each
	// bundle can generate its own container with its own Server accessor.
	graph := []Descriptor{
		{Provider: "NewAdminServer", Provides: key("*admin.Server"), Lifetime: Singleton, Accessor: "Server"},
		{Provider: "NewPublicServer", Provides: key("*public.Server"), Lifetime: Singleton, Accessor: "Server"},
	}
	if violations := Validate(graph); violations != nil {
		t.Fatalf("Validate with two bundles sharing an accessor name: got %v, want nil", violations)
	}
}

func TestValidateOrderIsStable(t *testing.T) {
	t.Parallel()

	graph := []Descriptor{
		{Provider: "Z", Provides: key("z.Z"), Requires: []Key{key("y.Y")}},
		{Provider: "A", Provides: key("a.A"), Requires: []Key{key("b.B")}},
	}
	first := Validate(graph).Error()
	second := Validate(graph).Error()
	if first != second {
		t.Errorf("Validate is not deterministic:\n%s\n---\n%s", first, second)
	}
	if !strings.HasPrefix(first, "2 graph violations:") {
		t.Errorf("Error: got %q", first)
	}
}

func TestViolationsErrorWhenEmpty(t *testing.T) {
	t.Parallel()

	if got := (Violations{}).Error(); got != "" {
		t.Errorf("Error on an empty slice: got %q, want an empty string", got)
	}
}
