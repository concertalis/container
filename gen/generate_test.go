package gen

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/container"
)

const fixtureApp = `package app

import "example.com/fixture/dep"

// Service uses the repository.
type Service struct {
	Repo *dep.Repo
}

// NewRepo builds the repository.
func NewRepo() *dep.Repo { return &dep.Repo{} }

// NewService builds the service.
func NewService(repo *dep.Repo) *Service { return &Service{Repo: repo} }
`

const fixtureCleanupApp = `package app

import "example.com/fixture/dep"

// Service uses the repository.
type Service struct {
	Repo *dep.Repo
}

// NewRepo builds the repository.
func NewRepo() *dep.Repo { return &dep.Repo{} }

// NewService builds the service and returns a cleanup.
func NewService(repo *dep.Repo) (*Service, func(), error) {
	return &Service{Repo: repo}, func() {}, nil
}
`

func graph() []container.Descriptor {
	return []container.Descriptor{
		{
			Provider: "NewRepo",
			Provides: container.Key{Type: "*dep.Repo"},
			Lifetime: container.Singleton,
		},
		{
			Provider: "NewService",
			Provides: container.Key{Type: "*app.Service"},
			Requires: []container.Key{{Type: "*dep.Repo"}},
			Lifetime: container.Singleton,
		},
	}
}

func fixture(t *testing.T, app string) string {
	t.Helper()

	dir := t.TempDir()
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	write(t, dir, "go.mod", "module example.com/fixture\n\ngo 1.27\n\nrequire github.com/concertalis/container v0.0.0\n\nreplace github.com/concertalis/container => "+filepath.ToSlash(repo)+"\n")
	write(t, dir, "dep/dep.go", "package dep\n\n// Repo is a dependency.\ntype Repo struct{}\n")
	write(t, dir, "app/app.go", app)
	return dir
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()

	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func request(dir string) Request {
	return Request{
		Dir:      dir,
		Package:  "example.com/fixture/app",
		TypeName: "App",
		Graph:    graph(),
	}
}

func TestGenerateCompilesAndIsStable(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	req := request(dir)

	first, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	second, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate again: %v", err)
	}
	if !bytes.Equal(first.Source, second.Source) {
		t.Fatal("Generate is not byte-stable across runs")
	}
	if first.Fingerprint == "" {
		t.Fatal("Generate returned no fingerprint")
	}

	write(t, dir, "app/container_gen.go", string(first.Source))
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated code does not compile: %v\n%s\n%s", err, output, first.Source)
	}
}

func TestFingerprintFollowsSignature(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	before, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	write(t, dir, "app/app.go", fixtureCleanupApp)
	after, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate after signature change: %v", err)
	}
	if before.Fingerprint == after.Fingerprint {
		t.Fatalf("fingerprint did not change when the constructor signature did: %s", after.Fingerprint)
	}
}

func TestCheckAcceptsFreshAndRejectsStale(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	req := request(dir)
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if err := Check(req, result.Source); err != nil {
		t.Fatalf("Check on a fresh file: %v", err)
	}

	tampered := bytes.Replace(result.Source,
		[]byte(result.Fingerprint),
		[]byte(strings.Repeat("0", len(result.Fingerprint))), 1)
	if err := Check(req, tampered); !errors.Is(err, ErrStale) {
		t.Fatalf("Check on a stale file: got %v, want ErrStale", err)
	}
}

func TestGenerateRefusesScopedLifetime(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	req := request(dir)
	req.Graph = []container.Descriptor{{
		Provider: "NewRepo",
		Provides: container.Key{Type: "*dep.Repo"},
		Lifetime: container.Scoped,
	}}

	if _, err := Generate(req); !errors.Is(err, ErrUnsupportedLifetime) {
		t.Fatalf("Generate with a scoped binding: got %v, want ErrUnsupportedLifetime", err)
	}
}
