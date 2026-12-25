package gen

import (
	"strings"
	"testing"

	"github.com/concertalis/container"
)

const samePackageAccessorUse = `package app

import "example.com/fixture/dep"

// UseRepo calls the generated accessor from the same package.
func UseRepo(a *App) (*dep.Repo, error) {
	repo, err := a.Repo()
	if err != nil {
		return nil, err
	}
	return repo, nil
}
`

func accessorRequest(dir string) Request {
	req := request(dir)
	req.Graph = accessorGraph()
	return req
}

func TestGenerateWhenSamePackageCallsAccessor(t *testing.T) {
	t.Parallel()

	t.Run("without generated file", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureAccessorApp)
		write(t, dir, "app/use.go", samePackageAccessorUse)
		req := accessorRequest(dir)

		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with same-package accessor call and no file: %v", err)
		}
		if err := Check(req, result.Source); err != nil {
			t.Fatalf("Check after Generate: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		buildFixture(t, dir)
	})

	t.Run("with current generated file", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureAccessorApp)
		req := accessorRequest(dir)
		current, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate before adding the caller: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(current.Source))
		write(t, dir, "app/use.go", samePackageAccessorUse)

		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with same-package accessor call and current file: %v", err)
		}
		if err := Check(req, result.Source); err != nil {
			t.Fatalf("Check with a current generated file: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		buildFixture(t, dir)
	})

	t.Run("with old generated file lacking the method", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureAccessorApp)
		oldReq := request(dir)
		old, err := Generate(oldReq)
		if err != nil {
			t.Fatalf("Generate old output: %v", err)
		}
		if strings.Contains(string(old.Source), "func (a *App) Repo()") {
			t.Fatal("old generated output unexpectedly declares Repo")
		}
		write(t, dir, "app/container_gen.go", string(old.Source))
		write(t, dir, "app/use.go", samePackageAccessorUse)
		req := accessorRequest(dir)

		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with same-package accessor call and old file: %v", err)
		}
		if err := Check(req, result.Source); err != nil {
			t.Fatalf("Check after replacing the old generated file: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		buildFixture(t, dir)
	})
}

func TestGenerateResolvesAccessorResultTypes(t *testing.T) {
	t.Parallel()

	t.Run("pointer", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, `package app

import "example.com/fixture/dep"

// NewRepo builds the repository.
func NewRepo() *dep.Repo { return &dep.Repo{} }
`)
		write(t, dir, "dep/dep.go", `package dep

// Repo is a dependency.
type Repo struct{}

// Name returns the repository name.
func (*Repo) Name() string { return "repo" }
`)
		write(t, dir, "app/use.go", `package app

// UseRepo uses the accessor result as a pointer.
func UseRepo(a *App) (string, error) {
	repo, err := a.Repo()
	if err != nil {
		return "", err
	}
	return repo.Name(), nil
}
`)
		req := request(dir)
		req.Graph = []container.Descriptor{{
			Provider: "NewRepo",
			Provides: container.Key{Type: "*dep.Repo"},
			Lifetime: container.Singleton,
			Accessor: "Repo",
		}}
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with a pointer accessor result: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("interface", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, `package app

import "fmt"

type label string

func (l label) String() string { return string(l) }

// NewStringer returns a named interface value.
func NewStringer() fmt.Stringer { return label("ready") }
`)
		write(t, dir, "app/use.go", `package app

// UseStringer uses the accessor result as an interface.
func UseStringer(a *App) (string, error) {
	value, err := a.Stringer()
	if err != nil {
		return "", err
	}
	return value.String(), nil
}
`)
		req := request(dir)
		req.Graph = []container.Descriptor{{
			Provider: "NewStringer",
			Provides: container.Key{Type: "fmt.Stringer"},
			Lifetime: container.Singleton,
			Accessor: "Stringer",
		}}
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with an interface accessor result: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("generic", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, `package app

import "example.com/fixture/dep"

// NewBox builds a box of ints.
func NewBox() *dep.Box[int] { return &dep.Box[int]{Value: 7} }
`)
		write(t, dir, "dep/dep.go", `package dep

// Box holds a value.
type Box[T any] struct {
	Value T
}

// Get returns the box value.
func (b *Box[T]) Get() T { return b.Value }
`)
		write(t, dir, "app/use.go", `package app

// UseBox uses the accessor result as a generic type.
func UseBox(a *App) (int, error) {
	box, err := a.Box()
	if err != nil {
		return 0, err
	}
	return box.Get(), nil
}
`)
		req := request(dir)
		req.Graph = []container.Descriptor{{
			Provider: "NewBox",
			Provides: container.Key{Type: "*dep.Box[int]"},
			Lifetime: container.Singleton,
			Accessor: "Box",
		}}
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with a generic accessor result: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("package named like a generator import", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, `package app

import "example.com/fixture/context"

// NewBus builds the bus.
func NewBus() *context.Bus { return &context.Bus{} }
`)
		write(t, dir, "context/context.go", `package context

// Bus is a type in a package named context.
type Bus struct{}

// Route reports the route.
func (*Bus) Route() string { return "ok" }
`)
		write(t, dir, "app/use.go", `package app

// UseBus uses the accessor result from a package named context.
func UseBus(a *App) (string, error) {
	bus, err := a.Bus()
	if err != nil {
		return "", err
	}
	return bus.Route(), nil
}
`)
		req := request(dir)
		req.Graph = []container.Descriptor{{
			Provider: "NewBus",
			Provides: container.Key{Type: "*context.Bus"},
			Lifetime: container.Singleton,
			Accessor: "Bus",
		}}
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with a package named context: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("package named like a package identifier", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, `package app

import d "example.com/fixture/dep"

// dep has the same name as the dependency package.
var dep = "local"

// NewRepo builds the repository.
func NewRepo() *d.Repo { return &d.Repo{} }
`)
		write(t, dir, "dep/dep.go", `package dep

// Repo is a dependency.
type Repo struct{}

// Name returns the repository name.
func (*Repo) Name() string { return "repo" }
`)
		write(t, dir, "app/use.go", `package app

// UseRepo uses the accessor result from a package with a clashing name.
func UseRepo(a *App) (string, error) {
	repo, err := a.Repo()
	if err != nil {
		return "", err
	}
	return repo.Name(), nil
}
`)
		req := request(dir)
		req.Graph = []container.Descriptor{{
			Provider: "NewRepo",
			Provides: container.Key{Type: "*dep.Repo"},
			Lifetime: container.Singleton,
			Accessor: "Repo",
		}}
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with a package named like a package identifier: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("package named like the generated receiver", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, `package app

import "example.com/fixture/a"

// NewBus builds the bus.
func NewBus() *a.Bus { return &a.Bus{} }
`)
		write(t, dir, "a/a.go", `package a

// Bus is a type in a package named a.
type Bus struct{}

// Route reports the route.
func (*Bus) Route() string { return "ok" }
`)
		write(t, dir, "app/use.go", `package app

// UseBus uses the accessor result from a package named like the receiver.
func UseBus(a *App) (string, error) {
	bus, err := a.Bus()
	if err != nil {
		return "", err
	}
	return bus.Route(), nil
}
`)
		req := request(dir)
		req.Graph = []container.Descriptor{{
			Provider: "NewBus",
			Provides: container.Key{Type: "*a.Bus"},
			Lifetime: container.Singleton,
			Accessor: "Bus",
		}}
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate with a package named a: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})
}

func TestGenerateReportsWrongAccessorUse(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureAccessorApp)
	write(t, dir, "app/use.go", `package app

// Bad uses the accessor result as a string.
func Bad(a *App) {
	repo, err := a.Repo()
	_, _ = repo, err
	var text string = repo
	_ = text
}
`)
	_, err := Generate(accessorRequest(dir))
	if err == nil {
		t.Fatal("Generate with a wrongly typed accessor use succeeded")
	}
	for _, want := range []string{"does not type-check", "use.go:7:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("wrong-type error %q does not contain %q", err, want)
		}
	}
}

func TestGenerateReportsUndeclaredAccessorCall(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureAccessorApp)
	write(t, dir, "app/use.go", `package app

// Bad calls a declared accessor and one no descriptor declares.
func Bad(a *App) {
	repo, err := a.Repo()
	_, _ = repo, err
	_, _ = a.Missing()
}
`)
	_, err := Generate(accessorRequest(dir))
	if err == nil {
		t.Fatal("Generate with an undeclared accessor call succeeded")
	}
	for _, want := range []string{"does not type-check", "use.go:7:", "Missing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("undeclared-accessor error %q does not contain %q", err, want)
		}
	}
}

func TestGenerateReportsAccessorDefinitionErrorsWithCaller(t *testing.T) {
	t.Parallel()

	t.Run("duplicate", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureAccessorApp)
		write(t, dir, "app/use.go", samePackageAccessorUse)
		req := accessorRequest(dir)
		req.Graph[0].Accessor = "Repo"
		req.Graph[1].Accessor = "Repo"
		_, err := Generate(req)
		if err == nil {
			t.Fatal("Generate with a duplicate accessor succeeded")
		}
		const want = `container/gen: accessor "Repo" is declared by NewRepo, NewService`
		if err.Error() != want {
			t.Errorf("duplicate accessor error = %q, want %q", err, want)
		}
	})

	t.Run("colliding", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureAccessorApp)
		write(t, dir, "app/use.go", samePackageAccessorUse)
		req := accessorRequest(dir)
		req.Graph[0].Accessor = "Start"
		_, err := Generate(req)
		if err == nil {
			t.Fatal("Generate with a colliding accessor succeeded")
		}
		const want = `container/gen: accessor "Start" on NewRepo collides with a method on App`
		if err.Error() != want {
			t.Errorf("colliding accessor error = %q, want %q", err, want)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureAccessorApp)
		write(t, dir, "app/use.go", samePackageAccessorUse)
		req := accessorRequest(dir)
		req.Graph[0].Accessor = "repo"
		_, err := Generate(req)
		if err == nil {
			t.Fatal("Generate with an invalid accessor succeeded")
		}
		for _, want := range []string{"graph is invalid", "invalid descriptor", "container: descriptor.accessor: want an exported Go identifier"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("invalid accessor error %q does not contain %q", err, want)
			}
		}
		if strings.Contains(err.Error(), "does not type-check") {
			t.Errorf("invalid accessor error %q is a type-check error", err)
		}
	})
}
