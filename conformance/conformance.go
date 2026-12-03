// Package conformance holds the checks an adapter runs to prove the container
// contract still holds. An adapter passes its own testing handle, so it imports
// no test framework, and the package depends on nothing but the container root.
//
// The checks are additive: they are not part of the contract ADR 0001 fixes, so
// an adapter can call them without depending on the generator or on anything
// else in this module.
package conformance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/concertalis/container"
)

// Reporter is the part of testing.TB the checks use. *testing.T satisfies it.
type Reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// Store and Service are the fixture bindings the checks declare. They exist so
// the fixture keys name real types; no check constructs them.
type Store interface {
	Lookup(key string) (string, bool)
}

// Service needs a Store.
type Service struct {
	Store Store
}

type fixtureStore struct{}

func (fixtureStore) Lookup(string) (string, bool) { return "value", true }

// FixtureGraph is a sound two-binding graph an adapter can validate, generate
// or compare against.
func FixtureGraph() []container.Descriptor {
	return []container.Descriptor{
		{
			Provider: "NewStore",
			Provides: container.Key{Type: "conformance.Store"},
			Lifetime: container.Singleton,
		},
		{
			Provider: "NewService",
			Provides: container.Key{Type: "*conformance.Service"},
			Requires: []container.Key{{Type: "conformance.Store"}},
			Lifetime: container.Singleton,
		},
	}
}

// All runs every check that needs no adapter input: the fixture graph validates,
// the key and lifetime contract holds, and the runtime override seam behaves.
// An adapter that owns a module also calls FrameworkFree on its own directory.
func All(r Reporter) {
	r.Helper()
	Graph(r, FixtureGraph())
	Keys(r)
	Runtime(r)
}

// Graph checks one declared graph before an adapter hands it to a generator or
// a runtime: every key is well formed, no provider repeats, every requirement is
// bound, the graph has no cycle or scope leak, and nothing asks for a Scoped
// lifetime that the v0.2.0 runtime refuses.
func Graph(r Reporter, graph []container.Descriptor) {
	r.Helper()
	if len(graph) == 0 {
		r.Errorf("Graph: want at least one descriptor, got none")
		return
	}
	for _, descriptor := range graph {
		if descriptor.Lifetime == container.Scoped {
			r.Errorf("Graph: %s is Scoped, which the v0.2.0 runtime does not support", descriptor.Provides)
		}
	}
	for _, violation := range container.Validate(graph) {
		r.Errorf("Graph: %v", violation)
	}
}

// Keys checks the key and lifetime contract an adapter writes in its own
// descriptors: a key renders and validates the way the ADR fixes, a malformed
// key is refused, and every lifetime round trips through its name.
func Keys(r Reporter) {
	r.Helper()

	key := container.Key{Type: "*postgres.Repository", Qualifier: "read"}
	if got, want := key.String(), "*postgres.Repository#read"; got != want {
		r.Errorf("Keys: Key.String() = %q, want %q", got, want)
	}
	if err := key.Validate(); err != nil {
		r.Errorf("Keys: Key.Validate() on %q: %v", key, err)
	}
	if err := (container.Key{Type: "app User"}).Validate(); err == nil {
		r.Errorf("Keys: Key.Validate() accepted a type name with a space")
	}
	for _, lifetime := range []container.Lifetime{container.Singleton, container.Scoped, container.Transient} {
		parsed, err := container.ParseLifetime(lifetime.String())
		if err != nil || parsed != lifetime {
			r.Errorf("Keys: ParseLifetime(%q) = %v, %v", lifetime.String(), parsed, err)
		}
	}
	if _, err := container.ParseLifetime("request"); err == nil {
		r.Errorf("Keys: ParseLifetime accepted an unknown lifetime")
	}
}

// Runtime checks the override seam: Replace before Seal is visible through
// Override and counted as consumed by Unused, an unread override is reported,
// two runtimes share nothing, and Replace after Seal returns ErrAlreadyBooted.
func Runtime(r Reporter) {
	r.Helper()

	production := container.NewRuntime()
	if err := production.Seal(); err != nil {
		r.Errorf("Runtime: Seal: %v", err)
	}

	own := container.NewRuntime()
	if err := container.Replace[Store](own, fixtureStore{}); err != nil {
		r.Errorf("Runtime: Replace before Seal: %v", err)
		return
	}
	value, ok := own.Override(container.Key{Type: "conformance.Store"})
	if !ok {
		r.Errorf("Runtime: Replace[Store] did not register the conformance.Store key")
	} else if _, ok := value.(Store); !ok {
		r.Errorf("Runtime: Override returned %T, want conformance.Store", value)
	}
	if err := own.Unused(); err != nil {
		r.Errorf("Runtime: Unused after a read override: %v", err)
	}

	unread := container.NewRuntime()
	if err := container.Replace[Store](unread, fixtureStore{}); err != nil {
		r.Errorf("Runtime: Replace on a second runtime: %v", err)
	} else if err := unread.Unused(); err == nil {
		r.Errorf("Runtime: Unused accepted an override nothing read")
	}

	if _, ok := production.Override(container.Key{Type: "conformance.Store"}); ok {
		r.Errorf("Runtime: an override reached a different runtime")
	}

	if err := own.Seal(); err != nil {
		r.Errorf("Runtime: first Seal: %v", err)
	}
	if err := container.Replace[Store](own, fixtureStore{}); !errors.Is(err, container.ErrAlreadyBooted) {
		r.Errorf("Runtime: Replace after Seal = %v, want ErrAlreadyBooted", err)
	}
}

// FrameworkFree reports an error when dir/go.mod requires or replaces the
// framework distribution. A standalone component must not depend on it, and an
// adapter checks its own module the same way.
func FrameworkFree(dir string) error {
	path := filepath.Join(dir, "go.mod")
	// #nosec G304 -- path is <dir>/go.mod for a module the caller named.
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		for field := range strings.FieldsSeq(line) {
			if field == "github.com/concertalis/concertalis" || strings.HasPrefix(field, "github.com/concertalis/concertalis/") {
				return fmt.Errorf("%s names the framework distribution %s", path, field)
			}
		}
	}
	return nil
}
