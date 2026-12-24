package gen

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/concertalis/container"
)

const fixtureCleanupErrorsApp = `package app

import (
	"errors"
	"sync"
	"sync/atomic"
)

var (
	// ErrCleanupA is returned by A's cleanup when FailCleanups is set.
	ErrCleanupA = errors.New("cleanup A failed")
	// ErrCleanupB is returned by B's cleanup when FailCleanups is set.
	ErrCleanupB = errors.New("cleanup B failed")
	// ErrBuildC is returned by NewC when FailBuildC is set.
	ErrBuildC = errors.New("build C failed")
	// FailCleanups makes the error cleanups fail.
	FailCleanups = true
	// FailBuildC makes NewC fail.
	FailBuildC = false
	// BlockCleanup makes C's cleanup wait for CleanupGate.
	BlockCleanup = false
	// Order records the cleanups in the order they run.
	Order []string
	// TotalCalls counts every cleanup invocation.
	TotalCalls atomic.Int32
	// CleanupEntered is closed when C's blocking cleanup starts.
	CleanupEntered = make(chan struct{})
	// CleanupGate releases C's blocking cleanup.
	CleanupGate = make(chan struct{})
	enterOnce   sync.Once
)

type A struct{ Name string }
type B struct{ Name string }
type C struct{ Name string }

func NewA() (*A, func() error, error) {
	return &A{Name: "a"}, func() error {
		Order = append(Order, "A")
		TotalCalls.Add(1)
		if FailCleanups {
			return ErrCleanupA
		}
		return nil
	}, nil
}

func NewB(a *A) (*B, func() error, error) {
	return &B{Name: "b"}, func() error {
		Order = append(Order, "B")
		TotalCalls.Add(1)
		if FailCleanups {
			return ErrCleanupB
		}
		return nil
	}, nil
}

func NewC(b *B) (*C, func(), error) {
	if FailBuildC {
		return nil, nil, ErrBuildC
	}
	return &C{Name: "c"}, func() {
		if BlockCleanup {
			enterOnce.Do(func() { close(CleanupEntered) })
			<-CleanupGate
		}
		Order = append(Order, "C")
		TotalCalls.Add(1)
	}, nil
}
`

const cleanupFixtureTest = `package app_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"example.com/fixture/app"
	"github.com/concertalis/container"
)

func reset() {
	app.FailCleanups = true
	app.FailBuildC = false
	app.BlockCleanup = false
	app.Order = nil
	app.TotalCalls.Store(0)
}

func TestStopErrorsAndOrder(t *testing.T) {
	reset()
	instance := app.NewApp()
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	err := instance.Stop(context.Background())
	if !errors.Is(err, app.ErrCleanupA) || !errors.Is(err, app.ErrCleanupB) {
		t.Fatalf("Stop error = %v, want both cleanup errors", err)
	}
	for _, name := range []string{"NewA", "NewB"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("Stop error %q does not name provider %s", err, name)
		}
	}
	if got, want := strings.Join(app.Order, ","), "C,B,A"; got != want {
		t.Fatalf("cleanup order = %q, want %q", got, want)
	}
	if err := instance.Stop(context.Background()); err != nil {
		t.Fatalf("second Stop = %v, want nil", err)
	}
	if got := app.TotalCalls.Load(); got != 3 {
		t.Fatalf("second Stop changed total cleanup calls to %d, want 3", got)
	}
}

func TestStartFailureJoinsCleanupErrorsAfterOriginal(t *testing.T) {
	reset()
	app.FailBuildC = true
	instance := app.NewApp()
	err := instance.Start(context.Background())
	if err == nil {
		t.Fatal("Start with a failing constructor: got nil, want an error")
	}
	for _, want := range []error{app.ErrBuildC, app.ErrCleanupA, app.ErrCleanupB} {
		if !errors.Is(err, want) {
			t.Errorf("Start error %q does not match %q", err, want)
		}
	}
	text := err.Error()
	original := strings.Index(text, app.ErrBuildC.Error())
	cleanupA := strings.Index(text, app.ErrCleanupA.Error())
	cleanupB := strings.Index(text, app.ErrCleanupB.Error())
	if original < 0 || cleanupA < 0 || cleanupB < 0 {
		t.Fatalf("Start error %q does not contain every failure", err)
	}
	if original > cleanupA || original > cleanupB {
		t.Fatalf("Start error %q does not keep the original error first", err)
	}
	if got, want := strings.Join(app.Order, ","), "B,A"; got != want {
		t.Fatalf("failure cleanup order = %q, want %q", got, want)
	}
	if value, err := instance.A(); value != nil || !errors.Is(err, container.ErrNotStarted) {
		t.Fatalf("accessor after failed Start = %v, %v", value, err)
	}
	if err := instance.Stop(context.Background()); err != nil {
		t.Fatalf("Stop after failed Start = %v, want nil", err)
	}
	if got := app.TotalCalls.Load(); got != 2 {
		t.Fatalf("Stop after failed Start ran cleanups again: total %d, want 2", got)
	}
}

func TestParallelStopRunsCleanupsOnce(t *testing.T) {
	reset()
	app.FailCleanups = false
	app.BlockCleanup = true
	instance := app.NewApp()
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			errs <- instance.Stop(context.Background())
		})
	}
	close(start)
	<-app.CleanupEntered
	close(app.CleanupGate)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("Stop error = %v, want nil", err)
		}
	}
	if got := app.TotalCalls.Load(); got != 3 {
		t.Fatalf("parallel Stop ran %d cleanups, want 3", got)
	}
	if got, want := strings.Join(app.Order, ","), "C,B,A"; got != want {
		t.Fatalf("parallel Stop order = %q, want %q", got, want)
	}
}
`

func cleanupGraph() []container.Descriptor {
	return []container.Descriptor{
		{
			Provider: "NewA",
			Provides: container.Key{Type: "*app.A"},
			Lifetime: container.Singleton,
			Accessor: "A",
		},
		{
			Provider: "NewB",
			Provides: container.Key{Type: "*app.B"},
			Requires: []container.Key{{Type: "*app.A"}},
			Lifetime: container.Singleton,
			Accessor: "B",
		},
		{
			Provider: "NewC",
			Provides: container.Key{Type: "*app.C"},
			Requires: []container.Key{{Type: "*app.B"}},
			Lifetime: container.Singleton,
			Accessor: "C",
		},
	}
}

func TestGeneratedCleanupErrorsAndParallelStop(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureCleanupErrorsApp)
	req := request(dir)
	req.Graph = cleanupGraph()
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	write(t, dir, "app/container_gen.go", string(result.Source))
	write(t, dir, "app/cleanup_test.go", cleanupFixtureTest)

	cmd := exec.Command("go", "test", "-race", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated cleanup tests: %v\n%s\n%s", err, output, result.Source)
	}
}

func TestGeneratedStopDocumentation(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	result, err := Generate(request(dir))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	source := string(result.Source)
	for _, want := range []string{
		"A second call returns at once",
		"does not wait for cleanups that are still running",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("generated Stop documentation does not contain %q:\n%s", want, source)
		}
	}
}

func TestCheckRejectsV030Fingerprint(t *testing.T) {
	t.Parallel()

	dir := fixture(t, fixtureApp)
	req := request(dir)
	result, err := Generate(req)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	const legacy = "1dee511a58b5ee08d59d36b12a4b8d84c5d973a007fe82f1e1b3f339adcb9b94"
	if result.Fingerprint == legacy {
		t.Fatal("the fingerprint algorithm did not change for v0.3.0 inputs")
	}
	legacySource := strings.Replace(string(result.Source), result.Fingerprint, legacy, 1)
	if err := Check(req, []byte(legacySource)); !errors.Is(err, ErrStale) {
		t.Fatalf("Check on a v0.3.0 file: got %v, want ErrStale", err)
	}
}
