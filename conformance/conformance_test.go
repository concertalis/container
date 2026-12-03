package conformance_test

import (
	"fmt"
	"testing"

	"github.com/concertalis/container"
	"github.com/concertalis/container/conformance"
)

func TestAll(t *testing.T) {
	t.Parallel()

	conformance.All(t)
}

func TestContainerModuleIsFrameworkFree(t *testing.T) {
	t.Parallel()

	if err := conformance.FrameworkFree(".."); err != nil {
		t.Fatal(err)
	}
}

func TestGraphReportsBrokenGraph(t *testing.T) {
	t.Parallel()

	recorder := &recorder{}
	conformance.Graph(recorder, []container.Descriptor{
		{Provider: "NewStore", Provides: container.Key{Type: "conformance.Store"}, Lifetime: container.Scoped},
		{Provider: "NewLoop", Provides: container.Key{Type: "*conformance.Service"}, Requires: []container.Key{{Type: "*conformance.Service"}}, Lifetime: container.Singleton},
	})
	if len(recorder.failures) == 0 {
		t.Fatal("Graph accepted a scoped, self-requiring graph")
	}
}

// recorder stands in for a testing handle and keeps what the checks reported.
type recorder struct {
	failures []string
}

func (*recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}
