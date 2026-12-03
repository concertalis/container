package container

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// repository stands in for an interface binding: Replace must key it by the
// interface, so a concrete fake can take its place.
type repository interface {
	Find(id string) string
}

type fakeRepository struct {
	value string
}

func (f fakeRepository) Find(string) string { return f.value }

func repositoryKey() Key {
	return Key{Type: "container.repository"}
}

func TestReplaceIsSeenByOverride(t *testing.T) {
	t.Parallel()

	rt := NewRuntime()
	if err := Replace[repository](rt, fakeRepository{value: "fake"}); err != nil {
		t.Fatalf("Replace before Seal: %v", err)
	}

	got, ok := rt.Override(repositoryKey())
	if !ok {
		t.Fatalf("Override(%q): not found", repositoryKey())
	}
	fake, ok := got.(fakeRepository)
	if !ok {
		t.Fatalf("Override(%q) holds %T, want fakeRepository", repositoryKey(), got)
	}
	if fake.value != "fake" {
		t.Fatalf("override value: got %q, want %q", fake.value, "fake")
	}
	if err := rt.Unused(); err != nil {
		t.Fatalf("Unused after a read override: %v", err)
	}
}

func TestReplaceAfterSealReturnsErrAlreadyBooted(t *testing.T) {
	t.Parallel()

	rt := NewRuntime()
	if err := rt.Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if err := Replace[repository](rt, fakeRepository{value: "late"}); !errors.Is(err, ErrAlreadyBooted) {
		t.Fatalf("Replace after Seal: got %v, want ErrAlreadyBooted", err)
	}
	if _, ok := rt.Override(repositoryKey()); ok {
		t.Fatal("an override landed after Seal")
	}
}

func TestReplaceDoesNotCrossContainers(t *testing.T) {
	t.Parallel()

	production := NewRuntime()
	if err := production.Seal(); err != nil {
		t.Fatalf("Seal production: %v", err)
	}

	var wg sync.WaitGroup
	for _, value := range []string{"alpha", "beta"} {
		wg.Go(func() {
			own := NewRuntime()
			if err := Replace[repository](own, fakeRepository{value: value}); err != nil {
				t.Errorf("Replace on the %s container: %v", value, err)
				return
			}
			got, ok := own.Override(repositoryKey())
			if !ok {
				t.Errorf("the %s container lost its own override", value)
				return
			}
			if fake, ok := got.(fakeRepository); !ok || fake.value != value {
				t.Errorf("the %s container read %#v", value, got)
			}
		})
	}
	wg.Wait()

	if _, ok := production.Override(repositoryKey()); ok {
		t.Fatal("a test override reached the production runtime")
	}
	if err := production.Unused(); err != nil {
		t.Fatalf("Unused on an untouched runtime: %v", err)
	}
}

func TestUnusedReportsUnreadOverride(t *testing.T) {
	t.Parallel()

	rt := NewRuntime()
	if err := Replace[repository](rt, fakeRepository{}); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	err := rt.Unused()
	if err == nil {
		t.Fatal("Unused with an unread override: got nil, want an error")
	}
	if !strings.Contains(err.Error(), repositoryKey().String()) {
		t.Fatalf("Unused error %q does not name %q", err, repositoryKey().String())
	}
}

func TestReplaceWorksOnTheZeroRuntime(t *testing.T) {
	t.Parallel()

	var rt Runtime
	if err := Replace[repository](&rt, fakeRepository{value: "zero"}); err != nil {
		t.Fatalf("Replace on a zero Runtime: %v", err)
	}
	if _, ok := rt.Override(repositoryKey()); !ok {
		t.Fatal("the zero Runtime kept no override")
	}
}

func TestSealTwiceReturnsErrAlreadyBooted(t *testing.T) {
	t.Parallel()

	rt := NewRuntime()
	if err := rt.Seal(); err != nil {
		t.Fatalf("first Seal: %v", err)
	}
	if err := rt.Seal(); !errors.Is(err, ErrAlreadyBooted) {
		t.Fatalf("second Seal: got %v, want ErrAlreadyBooted", err)
	}
}
