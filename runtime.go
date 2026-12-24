package container

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// ErrAlreadyBooted reports a Replace after the container sealed its overrides.
var ErrAlreadyBooted = errors.New("container: runtime already booted")

// ErrNotStarted reports an accessor read before Start succeeded, after a failed
// Start or after Stop.
var ErrNotStarted = errors.New("container: container has not started")

// Runtime is the state one generated container owns: the overrides a test
// installed before boot and whether boot has begun.
//
// It is a value, never package state. Two containers in one process cannot see
// each other's overrides, and a test that builds its own container cannot affect
// a production one.
type Runtime struct {
	overrides map[Key]any
	used      map[Key]bool
	mu        sync.Mutex
	booted    bool
}

// NewRuntime returns an empty runtime.
func NewRuntime() *Runtime {
	return &Runtime{
		overrides: make(map[Key]any),
		used:      make(map[Key]bool),
	}
}

// Replace registers value as the override for the binding T names. The key comes
// from T, not from value, so an interface binding is replaced by any
// implementation and the fake need not be the declared type.
//
// It must be called before Start: once the runtime is sealed, Replace returns
// ErrAlreadyBooted instead of changing a graph that is already being built.
func Replace[T any](rt *Runtime, value T) error {
	if rt == nil {
		return errors.New("container: replace: want a runtime")
	}
	key := Key{Type: reflect.TypeFor[T]().String()}
	return rt.replace(key, value)
}

// replace stores the value under key unless the runtime has already booted.
func (r *Runtime) replace(key Key, value any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.booted {
		return ErrAlreadyBooted
	}
	if r.overrides == nil {
		r.overrides = make(map[Key]any)
		r.used = make(map[Key]bool)
	}
	r.overrides[key] = value
	return nil
}

// Override returns the value registered for key and records that a provider
// read it. Generated code calls it before a constructor.
func (r *Runtime) Override(key Key) (any, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.overrides[key]
	if ok {
		r.used[key] = true
	}
	return value, ok
}

// Seal marks the runtime booted. Every later Replace returns ErrAlreadyBooted,
// so an override cannot land halfway through construction.
func (r *Runtime) Seal() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.booted {
		return ErrAlreadyBooted
	}
	r.booted = true
	return nil
}

// Unused reports an override whose key no provider read, which is how a
// mistyped key becomes a failed test instead of a silent omission.
func (r *Runtime) Unused() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var unused []string
	for key := range r.overrides {
		if !r.used[key] {
			unused = append(unused, key.String())
		}
	}
	if len(unused) == 0 {
		return nil
	}
	sort.Strings(unused)
	return fmt.Errorf("container: overrides nothing consumed: %s", strings.Join(unused, ", "))
}
