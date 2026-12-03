package container

import "errors"

// Lifetime says how long an instance lives.
type Lifetime uint8

// The three lifetimes, ordered by how long an instance lives.
const (
	Singleton Lifetime = iota + 1
	Scoped
	Transient
)

// ParseLifetime reads the lower-case name String renders.
func ParseLifetime(s string) (Lifetime, error) {
	switch s {
	case "singleton":
		return Singleton, nil
	case "scoped":
		return Scoped, nil
	case "transient":
		return Transient, nil
	default:
		return 0, errors.New("container: lifetime: want singleton, scoped or transient")
	}
}

// String renders the lower-case name.
func (l Lifetime) String() string {
	switch l {
	case Singleton:
		return "singleton"
	case Scoped:
		return "scoped"
	case Transient:
		return "transient"
	default:
		return "invalid"
	}
}
