package container

import "errors"

// Descriptor is one provider: what it provides, what it needs and how long an
// instance lives.
type Descriptor struct {
	Provider string
	Provides Key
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
