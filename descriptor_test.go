package container

import "testing"

// TestSpecExample builds the amended form of the specification's section 3
// example: two descriptors instead of two package-level Provide calls, and a
// Requires entry instead of Bind[A, B].
func TestSpecExampleDescriptors(t *testing.T) {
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
	if got, want := len(graph), 3; got != want {
		t.Fatalf("descriptors: got %d, want %d", got, want)
	}
	for _, descriptor := range graph {
		if err := descriptor.Validate(); err != nil {
			t.Errorf("Validate on %s: %v", descriptor.Provider, err)
		}
	}
}

func TestDescriptorValidate(t *testing.T) {
	t.Parallel()

	for _, descriptor := range []Descriptor{
		{Provider: "NewPostgresRepository", Provides: key("*postgres.Repository"), Lifetime: Singleton},
		{Provider: "NewUserService", Provides: key("*app.UserService"), Requires: []Key{key("*postgres.Repository")}, Lifetime: Singleton},
	} {
		if err := descriptor.Validate(); err != nil {
			t.Fatalf("Validate on %s: %v", descriptor.Provider, err)
		}
	}

	for _, tc := range []struct {
		mutate func(*Descriptor)
		name   string
	}{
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
