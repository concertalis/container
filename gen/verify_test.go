package gen

import (
	"os"
	"os/exec"
	"testing"

	"github.com/concertalis/container"
)

func vetFixture(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("go", "vet", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go vet on generated fixture: %v\n%s", err, output)
	}
}

func TestGenerateSupportsApplicationPackageCalledSync(t *testing.T) {
	t.Parallel()

	const fixtureSyncApp = `package app

import "example.com/fixture/sync"

// Job is a type declared in the application's own sync package.
type Job struct {
	Name string
}

// Service uses the job.
type Service struct {
	Job *sync.Job
}

// NewJob builds the job.
func NewJob() *sync.Job { return &sync.Job{Name: "job"} }

// NewService builds the service.
func NewService(job *sync.Job) *Service { return &Service{Job: job} }
`
	dir := fixture(t, fixtureSyncApp)
	write(t, dir, "sync/sync.go", "package sync\n\n// Job is the application package's type.\ntype Job struct{ Name string }\n")
	req := Request{
		Dir:      dir,
		Package:  "example.com/fixture/app",
		TypeName: "App",
		Graph: []container.Descriptor{
			{
				Provider: "NewJob",
				Provides: container.Key{Type: "*sync.Job"},
				Lifetime: container.Singleton,
				Accessor: "Job",
			},
			{
				Provider: "NewService",
				Provides: container.Key{Type: "*app.Service"},
				Requires: []container.Key{{Type: "*sync.Job"}},
				Lifetime: container.Singleton,
				Accessor: "Service",
			},
		},
	}
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate with an application package called sync: %v", err)
	}
	write(t, dir, "app/container_gen.go", string(result.Source))
	vetFixture(t, dir)
}

func TestGeneratedCodeCompilesAndVetsForAllCombinations(t *testing.T) {
	t.Parallel()

	t.Run("no accessor", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureApp)
		req := request(dir)
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("all accessors", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureAccessorApp)
		req := request(dir)
		req.Graph = accessorGraph()
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("both cleanup forms", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureCleanupErrorsApp)
		req := request(dir)
		req.Graph = cleanupGraph()
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("overrides", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureOverridableApp)
		req := request(dir)
		req.Graph[0].Accessor = "Repo"
		req.Graph[1].Accessor = "Service"
		result, err := Generate(req)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		write(t, dir, "app/container_gen.go", string(result.Source))
		vetFixture(t, dir)
	})

	t.Run("two packages with several generated types", func(t *testing.T) {
		t.Parallel()
		dir := fixture(t, fixtureApp)
		write(t, dir, "one/one.go", `package one

// Item is a dependency.
type Item struct {
	Name string
}

// Service uses Item.
type Service struct {
	Item *Item
}

// NewItem builds the item.
func NewItem() *Item { return &Item{Name: "one"} }

// NewService builds the service.
func NewService(item *Item) *Service { return &Service{Item: item} }
`)
		write(t, dir, "two/two.go", `package two

// Item is a dependency.
type Item struct {
	Name string
}

// Service uses Item.
type Service struct {
	Item *Item
}

// NewItem builds the item.
func NewItem() *Item { return &Item{Name: "two"} }

// NewService builds the service.
func NewService(item *Item) *Service { return &Service{Item: item} }
`)

		graphs := map[string][]container.Descriptor{
			"one": {
				{
					Provider: "NewItem",
					Provides: container.Key{Type: "*one.Item"},
					Lifetime: container.Singleton,
					Accessor: "Item",
				},
				{
					Provider: "NewService",
					Provides: container.Key{Type: "*one.Service"},
					Requires: []container.Key{{Type: "*one.Item"}},
					Lifetime: container.Singleton,
					Accessor: "Service",
				},
			},
			"two": {
				{
					Provider: "NewItem",
					Provides: container.Key{Type: "*two.Item"},
					Lifetime: container.Singleton,
				},
				{
					Provider: "NewService",
					Provides: container.Key{Type: "*two.Service"},
					Requires: []container.Key{{Type: "*two.Item"}},
					Lifetime: container.Singleton,
				},
			},
		}
		for _, pkg := range []string{"one", "two"} {
			for _, generated := range []struct {
				typeName string
				output   string
			}{
				{"App", "container_gen.go"},
				{"Graph", "graph_gen.go"},
			} {
				req := Request{
					Dir:      dir,
					Package:  "example.com/fixture/" + pkg,
					TypeName: generated.typeName,
					Output:   generated.output,
					Graph:    graphs[pkg],
				}
				result, err := Generate(req)
				if err != nil {
					t.Fatalf("Generate %s.%s: %v", pkg, generated.typeName, err)
				}
				write(t, dir, pkg+"/"+generated.output, string(result.Source))
			}
		}
		vetFixture(t, dir)
	})
}
