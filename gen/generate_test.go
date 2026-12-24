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

const fixtureOverridableApp = `package app

import "example.com/fixture/dep"

// LastRepo records the repository the last Service received.
var LastRepo *dep.Repo

// Service uses the repository.
type Service struct {
	Repo *dep.Repo
}

// NewRepo builds the repository.
func NewRepo() *dep.Repo { return &dep.Repo{} }

// NewService builds the service and records the repository it used.
func NewService(repo *dep.Repo) *Service {
	LastRepo = repo
	return &Service{Repo: repo}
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

const fixtureUsesNewApp = `package app

import "example.com/fixture/dep"

// Service uses the repository.
type Service struct {
	Repo *dep.Repo
}

// NewRepo builds the repository.
func NewRepo() *dep.Repo { return &dep.Repo{} }

// NewService builds the service.
func NewService(repo *dep.Repo) *Service { return &Service{Repo: repo} }

// Build constructs the generated container.
func Build() *App { return NewApp() }
`

func buildFixture(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture does not compile: %v\n%s", err, output)
	}
}

func TestGenerateReplacesChangedConstructor(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	first, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	write(t, dir, "app/container_gen.go", string(first.Source))

	write(t, dir, "app/app.go", fixtureCleanupApp)
	second, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate after constructor change with old output: %v", err)
	}
	if second.Fingerprint == first.Fingerprint {
		t.Fatalf("fingerprint did not change after constructor change: %s", second.Fingerprint)
	}
	write(t, dir, "app/container_gen.go", string(second.Source))
	buildFixture(t, dir)
}

func TestGenerateWhenPackageUsesGeneratedType(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureUsesNewApp)
	result, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate with NewApp used before the output exists: %v", err)
	}
	write(t, dir, "app/container_gen.go", string(result.Source))
	buildFixture(t, dir)
}

func TestGenerateIgnoresBrokenOutputFile(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	first, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	write(t, dir, "app/container_gen.go", "package app\n\nfunc broken( {\n")
	second, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate with broken output file: %v", err)
	}
	if second.Fingerprint != first.Fingerprint || !bytes.Equal(second.Source, first.Source) {
		t.Fatal("Generate with broken output file changed the generated source or fingerprint")
	}
}

func TestGenerateWithCustomOutputName(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	req := request(dir)
	req.Output = "wiring_gen.go"
	req.TypeName = "Graph"
	write(t, dir, "app/wiring_gen.go", "package app\n\nfunc broken( {\n")
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate with custom output: %v", err)
	}
	if !bytes.Contains(result.Source, []byte("type Graph struct")) {
		t.Fatalf("generated source does not declare Graph:\n%s", result.Source)
	}
	write(t, dir, "app/wiring_gen.go", string(result.Source))
	buildFixture(t, dir)
}

func TestGenerateOverlayStandsInForAnotherGeneratedPackage(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	write(t, dir, "other/other.go", "package other\n\nvar Start = NewApp\n")
	write(t, dir, "app/uses.go", "package app\n\nimport \"example.com/fixture/other\"\n\nvar _ = other.NewApp\n")

	req := request(dir)
	if _, err := Generate(req); err == nil || !strings.Contains(err.Error(), "does not type-check") {
		t.Fatalf("Generate without the other package's file = %v, want a type-check error", err)
	}

	pending := filepath.Join(dir, "other", "container_gen.go")
	own := filepath.Join(dir, "app", "container_gen.go")
	req.Overlay = map[string][]byte{
		pending: []byte("package other\n\ntype App struct{}\n\nfunc NewApp() *App { return nil }\n"),
		own:     []byte("package app\n\nfunc broken( {\n"),
	}
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate with overlay: %v", err)
	}
	if err = Check(req, result.Source); err != nil {
		t.Errorf("Check with overlay: %v", err)
	}
	if len(req.Overlay) != 2 || !bytes.Contains(req.Overlay[own], []byte("broken")) {
		t.Error("Generate changed the caller's overlay")
	}
	if _, err = os.Stat(pending); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Generate wrote the overlay to disk: %v", err)
	}

	plain, err := Generate(request(fixture(t, fixtureApp)))
	if err != nil {
		t.Fatalf("Generate without overlay: %v", err)
	}
	if !bytes.Equal(plain.Source, result.Source) {
		t.Error("the overlay changed the generated source")
	}
}

func TestGenerateStillReportsApplicationCompileErrors(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	first, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	write(t, dir, "app/container_gen.go", string(first.Source))
	write(t, dir, "app/app.go", fixtureApp+"\nvar broken = doesNotExist\n")
	_, err = Generate(request(dir))
	if err == nil {
		t.Fatal("Generate with a real compile error succeeded")
	}
	if !strings.Contains(err.Error(), "does not type-check") || !strings.Contains(err.Error(), "doesNotExist") {
		t.Fatalf("Generate error = %v, want the application compile error", err)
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

const overridableMain = `package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"example.com/fixture/app"
	"example.com/fixture/dep"
	"github.com/concertalis/container"
)

func main() {
	instance := app.NewApp()
	replaced := &dep.Repo{}
	if err := container.Replace[*dep.Repo](instance.Runtime(), replaced); err != nil {
		fmt.Fprintln(os.Stderr, "replace:", err)
		os.Exit(1)
	}
	if err := instance.Start(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "start:", err)
		os.Exit(1)
	}
	if app.LastRepo != replaced {
		fmt.Fprintln(os.Stderr, "the constructor did not receive the replacement")
		os.Exit(1)
	}
	service, err := instance.Service()
	if err != nil || service == nil || service.Repo != replaced {
		fmt.Fprintln(os.Stderr, "reach Service:", service, err)
		os.Exit(1)
	}
	repo, err := instance.Repo()
	if err != nil || repo != replaced {
		fmt.Fprintln(os.Stderr, "reach Repo:", repo, err)
		os.Exit(1)
	}
	fmt.Println("override honoured")

	if err := container.Replace[*dep.Repo](instance.Runtime(), &dep.Repo{}); !errors.Is(err, container.ErrAlreadyBooted) {
		fmt.Fprintln(os.Stderr, "late replace:", err)
		os.Exit(1)
	}
	fmt.Println("late replace refused")

	if err := instance.Stop(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "stop:", err)
		os.Exit(1)
	}
	if value, err := instance.Service(); value != nil || !errors.Is(err, container.ErrNotStarted) {
		fmt.Fprintln(os.Stderr, "after stop:", value, err)
		os.Exit(1)
	}
	fmt.Println("stopped")
}
`

func TestGeneratedContainerHonoursReplace(t *testing.T) {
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
	write(t, dir, "cmd/main.go", overridableMain)

	cmd := exec.Command("go", "run", "./cmd")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running the generated container: %v\n%s\n%s", err, output, result.Source)
	}
	const want = "override honoured\nlate replace refused\nstopped\n"
	if got := string(output); got != want {
		t.Fatalf("generated container printed %q, want %q", got, want)
	}
}
