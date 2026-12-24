package container

import (
	"errors"
	"unicode"
)

// Descriptor is one provider: what it provides, what it needs and how long an
// instance lives.
//
// Accessor is optional. When it names an exported Go identifier, the generator
// emits a method with that name on the generated container returning the
// constructed value, or ErrNotStarted before a successful Start and after Stop.
// An empty Accessor generates no method.
type Descriptor struct {
	Provides Key
	Provider string
	Accessor string
	Requires []Key
	Lifetime Lifetime
}

// Validate checks a descriptor in isolation. Whether the graph as a whole is
// sound is Validate's job.
func (d Descriptor) Validate() error {
	if d.Provider == "" {
		return errors.New("container: descriptor.provider: want a constructor name")
	}
	if err := d.Provides.Validate(); err != nil {
		return err
	}
	if d.Lifetime < Singleton || d.Lifetime > Transient {
		return errors.New("container: descriptor.lifetime: unknown lifetime")
	}
	if d.Accessor != "" && !validAccessor(d.Accessor) {
		return errors.New("container: descriptor.accessor: want an exported Go identifier")
	}
	seen := make(map[Key]struct{}, len(d.Requires))
	for _, required := range d.Requires {
		if err := required.Validate(); err != nil {
			return err
		}
		if _, ok := seen[required]; ok {
			return errors.New("container: descriptor.requires: duplicate " + required.String())
		}
		seen[required] = struct{}{}
	}
	return nil
}

func validAccessor(name string) bool {
	for i, r := range name {
		if i == 0 {
			if !unicode.IsUpper(r) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}
