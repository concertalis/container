package gen

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/concertalis/container"
)

const fixtureAccessorApp = `package app

import (
	"errors"

	"example.com/fixture/dep"
)

var (
	// Fail makes NewService return ErrBoom.
	Fail bool
	// ErrBoom is the error NewService returns when Fail is true.
	ErrBoom = errors.New("boom")
)

// Service uses the repository.
type Service struct {
	Repo *dep.Repo
}

// NewRepo builds the repository.
func NewRepo() *dep.Repo { return &dep.Repo{} }

// NewService builds the service unless Fail is set.
func NewService(repo *dep.Repo) (*Service, error) {
	if Fail {
		return nil, ErrBoom
	}
	return &Service{Repo: repo}, nil
}
`

func accessorGraph() []container.Descriptor {
	return []container.Descriptor{
		{
			Provider: "NewRepo",
			Provides: container.Key{Type: "*dep.Repo"},
			Lifetime: container.Singleton,
			Accessor: "Repo",
		},
		{
			Provider: "NewService",
			Provides: container.Key{Type: "*app.Service"},
			Requires: []container.Key{{Type: "*dep.Repo"}},
			Lifetime: container.Singleton,
			Accessor: "Service",
		},
	}
}

const accessorMain = `package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"example.com/fixture/app"
	"example.com/fixture/dep"
	"github.com/concertalis/container"
)

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func main() {
	instance := app.NewApp()
	if value, err := instance.Repo(); value != nil || !errors.Is(err, container.ErrNotStarted) {
		fail("before Start: Repo() = %v, %v", value, err)
	}
	replaced := &dep.Repo{}
	if err := container.Replace[*dep.Repo](instance.Runtime(), replaced); err != nil {
		fail("replace: %v", err)
	}
	if err := instance.Start(context.Background()); err != nil {
		fail("start: %v", err)
	}
	repo, err := instance.Repo()
	if err != nil || repo != replaced {
		fail("after Start: Repo() = %v, %v", repo, err)
	}
	service, err := instance.Service()
	if err != nil || service == nil || service.Repo != replaced {
		fail("after Start: Service() = %v, %v", service, err)
	}
	if err := instance.Stop(context.Background()); err != nil {
		fail("stop: %v", err)
	}
	if value, err := instance.Repo(); value != nil || !errors.Is(err, container.ErrNotStarted) {
		fail("after Stop: Repo() = %v, %v", value, err)
	}

	failed := app.NewApp()
	app.Fail = true
	if err := failed.Start(context.Background()); !errors.Is(err, app.ErrBoom) {
		fail("failed Start error = %v, want ErrBoom", err)
	}
	if value, err := failed.Service(); value != nil || !errors.Is(err, container.ErrNotStarted) {
		fail("after failed Start: Service() = %v, %v", value, err)
	}
	fmt.Println("accessors ok")
}
`

func TestGenerateAccessorLifecycle(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureAccessorApp)
	req := request(dir)
	req.Graph = accessorGraph()
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate with accessors: %v", err)
	}
	if !bytes.Contains(result.Source, []byte("func (a *App) Repo() (*dep.Repo, error)")) {
		t.Fatalf("generated source has no Repo accessor:\n%s", result.Source)
	}
	write(t, dir, "app/container_gen.go", string(result.Source))
	write(t, dir, "cmd/main.go", accessorMain)

	cmd := exec.Command("go", "run", "./cmd")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running the generated accessors: %v\n%s\n%s", err, output, result.Source)
	}
	if got, want := string(output), "accessors ok\n"; got != want {
		t.Fatalf("generated container printed %q, want %q", got, want)
	}
}

func TestGenerateRefusesAccessorCollisions(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"Start", "Stop", "Runtime"} {
		dir := fixture(t, fixtureApp)
		req := request(dir)
		req.Graph[1].Accessor = name
		if _, err := Generate(req); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("accessor %q: got %v, want a collision error naming it", name, err)
		}
	}

	const fixtureMethodApp = fixtureApp + `
// Server is declared by the application on the generated type.
func (a *App) Server() {}
`
	dir := fixture(t, fixtureMethodApp)
	req := request(dir)
	req.Graph[1].Accessor = "Server"
	if _, err := Generate(req); err == nil || !strings.Contains(err.Error(), "Server") {
		t.Fatalf("accessor Server with an application method: got %v, want a collision error naming it", err)
	}
}

func TestAccessorChangesFingerprint(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	plain, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate without accessor: %v", err)
	}
	withAccessor := request(dir)
	withAccessor.Graph[1].Accessor = "Service"
	changed, err := Generate(withAccessor)
	if err != nil {
		t.Fatalf("Generate with accessor: %v", err)
	}
	if changed.Fingerprint == plain.Fingerprint {
		t.Fatal("adding an accessor did not change the fingerprint")
	}
}

// TestWithoutAccessorsFingerprintIsUnchanged guards the promise that adding the
// accessor feature alone does not invalidate every existing generated file.
func TestWithoutAccessorsFingerprintIsUnchanged(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	result, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	const legacy = "1dee511a58b5ee08d59d36b12a4b8d84c5d973a007fe82f1e1b3f339adcb9b94"
	if result.Fingerprint != legacy {
		t.Fatalf("fingerprint without accessors = %s, want %s", result.Fingerprint, legacy)
	}
}

const fixtureRaceApp = `package app

import "sync"

var (
	// StartReady is closed when NewServer is entered.
	StartReady = make(chan struct{})
	// StartGate blocks NewServer until the test closes it.
	StartGate = make(chan struct{})
	// StopReady is closed when the cleanup is entered.
	StopReady = make(chan struct{})
	// StopGate blocks the cleanup until the test closes it.
	StopGate = make(chan struct{})
	startOnce sync.Once
	stopOnce  sync.Once
)

// Server is the value the accessor returns.
type Server struct {
	Name string
}

// NewServer blocks until the test lets Start finish.
func NewServer() (*Server, func(), error) {
	startOnce.Do(func() { close(StartReady) })
	<-StartGate
	return &Server{Name: "srv"}, func() {
		stopOnce.Do(func() { close(StopReady) })
		<-StopGate
	}, nil
}
`

const fixtureRaceTest = `package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"example.com/fixture/app"
	"github.com/concertalis/container"
)

func TestAccessorSafeWhileStartAndStopRun(t *testing.T) {
	instance := app.NewApp()
	problems := make(chan string, 1)
	stopReaders := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stopReaders:
					return
				default:
				}
				value, err := instance.Server()
				if err != nil {
					if !errors.Is(err, container.ErrNotStarted) {
						select {
						case problems <- "unexpected accessor error: " + err.Error():
						default:
						}
						return
					}
					continue
				}
				if value == nil || value.Name != "srv" {
					select {
					case problems <- "unexpected accessor value":
					default:
					}
					return
				}
			}
		})
	}

	startErr := make(chan error, 1)
	go func() { startErr <- instance.Start(context.Background()) }()
	<-app.StartReady
	close(app.StartGate)
	if err := <-startErr; err != nil {
		t.Fatalf("Start: %v", err)
	}

	stopErr := make(chan error, 1)
	go func() { stopErr <- instance.Stop(context.Background()) }()
	<-app.StopReady
	close(app.StopGate)
	if err := <-stopErr; err != nil {
		t.Fatalf("Stop: %v", err)
	}

	close(stopReaders)
	wg.Wait()
	select {
	case problem := <-problems:
		t.Fatal(problem)
	default:
	}
}
`

func TestGeneratedAccessorIsRaceFreeWithStartAndStop(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureRaceApp)
	req := request(dir)
	req.Graph = []container.Descriptor{{
		Provider: "NewServer",
		Provides: container.Key{Type: "*app.Server"},
		Lifetime: container.Singleton,
		Accessor: "Server",
	}}
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	write(t, dir, "app/container_gen.go", string(result.Source))
	write(t, dir, "app/accessor_race_test.go", fixtureRaceTest)

	cmd := exec.Command("go", "test", "-race", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated accessor race test: %v\n%s\n%s", err, output, result.Source)
	}
}
