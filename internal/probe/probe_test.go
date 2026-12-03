package probe

import (
	"strings"
	"testing"
)

func key(name string) Key {
	return Key{Type: name}
}

func TestKey(t *testing.T) {
	t.Parallel()

	plain := key("*postgres.Repository")
	if err := plain.Validate(); err != nil {
		t.Fatalf("Validate on a plain key: %v", err)
	}
	if got, want := plain.String(), "*postgres.Repository"; got != want {
		t.Errorf("String: got %q, want %q", got, want)
	}
	qualified := Key{Type: "repo.User", Qualifier: "readonly"}
	if err := qualified.Validate(); err != nil {
		t.Fatalf("Validate on a qualified key: %v", err)
	}
	if got, want := qualified.String(), "repo.User#readonly"; got != want {
		t.Errorf("String: got %q, want %q", got, want)
	}
	if !(Key{}).IsZero() {
		t.Error("IsZero on the zero key: got false, want true")
	}
	if plain.IsZero() {
		t.Error("IsZero on a plain key: got true, want false")
	}

	for _, tc := range []struct {
		name string
		key  Key
	}{
		{"empty type", Key{}},
		{"whitespace type", Key{Type: "repo User"}},
		{"uppercase qualifier", Key{Type: "repo.User", Qualifier: "ReadOnly"}},
		{"leading separator", Key{Type: "repo.User", Qualifier: "-ro"}},
	} {
		if err := tc.key.Validate(); err == nil {
			t.Errorf("%s: got nil, want an error", tc.name)
		}
	}
}

func TestLifetime(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		input string
		want  Lifetime
	}{
		{"singleton", Singleton},
		{"scoped", Scoped},
		{"transient", Transient},
	} {
		got, err := ParseLifetime(tc.input)
		if err != nil {
			t.Fatalf("ParseLifetime(%q): %v", tc.input, err)
		}
		if got != tc.want {
			t.Errorf("ParseLifetime(%q): got %v, want %v", tc.input, got, tc.want)
		}
		if got.String() != tc.input {
			t.Errorf("String: got %q, want %q", got.String(), tc.input)
		}
	}
	if _, err := ParseLifetime("application"); err == nil {
		t.Error("ParseLifetime(application): got nil, want an error")
	}
}

func validGraph() []Descriptor {
	return []Descriptor{
		{Provider: "NewPostgresRepository", Provides: key("*postgres.Repository"), Lifetime: Singleton},
		{Provider: "NewUserService", Provides: key("*app.UserService"), Requires: []Key{key("*postgres.Repository")}, Lifetime: Singleton},
	}
}

func TestDescriptorValidate(t *testing.T) {
	t.Parallel()

	for _, descriptor := range validGraph() {
		if err := descriptor.Validate(); err != nil {
			t.Fatalf("Validate on %s: %v", descriptor.Provider, err)
		}
	}

	type mutation struct {
		mutate func(*Descriptor)
		name   string
	}

	for _, tc := range []mutation{
		{func(d *Descriptor) { d.Provider = "" }, "empty provider"},
		{func(d *Descriptor) { d.Provides = Key{} }, "zero key"},
		{func(d *Descriptor) { d.Lifetime = 9 }, "unknown lifetime"},
		{func(d *Descriptor) { d.Requires = []Key{key("a.B"), key("a.B")} }, "duplicate require"},
	} {
		descriptor := Descriptor{Provider: "New", Provides: key("a.B"), Lifetime: Singleton}
		tc.mutate(&descriptor)
		if err := descriptor.Validate(); err == nil {
			t.Errorf("%s: got nil, want an error", tc.name)
		}
	}
}

func TestValidateCleanGraph(t *testing.T) {
	t.Parallel()

	if violations := Validate(validGraph()); violations != nil {
		t.Fatalf("Validate on a sound graph: got %v, want nil", violations)
	}
}

// TestSpecExample compiles the amended form of the specification's example:
// two descriptors instead of two package-level Provide calls, and a Requires
// entry instead of Bind[A, B].
func TestSpecExample(t *testing.T) {
	t.Parallel()

	graph := []Descriptor{
		{
			Provider: "NewPostgresRepository",
			Provides: Key{Type: "*postgres.Repository"},
			Lifetime: Singleton,
		},
		{
			Provider: "NewUserService",
			Provides: Key{Type: "*app.UserService"},
			Requires: []Key{{Type: "app.UserRepository"}},
			Lifetime: Singleton,
		},
		{
			Provider: "BindUserRepositoryToPostgres",
			Provides: Key{Type: "app.UserRepository"},
			Requires: []Key{{Type: "*postgres.Repository"}},
			Lifetime: Singleton,
		},
	}
	if violations := Validate(graph); violations != nil {
		t.Fatalf("Validate on the amended example: %v", violations)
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
