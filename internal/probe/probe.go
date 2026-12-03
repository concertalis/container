// Package probe holds a compiling translation of the v0.1.0 API sketch in
// docs/adr/0001-public-contract.md, plus the tests that exercise it. It is not
// the library and it is deleted when the library lands.
package probe

import (
	"errors"
	"sort"
	"strconv"
	"strings"
)

// --- Keys ----------------------------------------------------------------

// Key identifies a binding: a type name plus an optional qualifier.
type Key struct {
	Type      string
	Qualifier string
}

// String renders "type" or "type#qualifier".
func (k Key) String() string {
	if k.Qualifier == "" {
		return k.Type
	}
	return k.Type + "#" + k.Qualifier
}

// Validate requires a type name and, when present, an identifier-shaped
// qualifier.
func (k Key) Validate() error {
	if strings.TrimSpace(k.Type) == "" {
		return errors.New("container: key.type: want a type name")
	}
	if strings.ContainsAny(k.Type, " \t\n") {
		return errors.New("container: key.type: want no whitespace")
	}
	if k.Qualifier == "" {
		return nil
	}
	if !validPart(k.Qualifier) {
		return errors.New("container: key.qualifier: want [a-z0-9]([a-z0-9._-]*[a-z0-9])?")
	}
	return nil
}

// IsZero reports the zero key, which binds nothing.
func (k Key) IsZero() bool {
	return k.Type == "" && k.Qualifier == ""
}

func validPart(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '.' || c == '-' || c == '_':
			if i == 0 || i == len(s)-1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// --- Lifetimes -----------------------------------------------------------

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

// --- Descriptors ---------------------------------------------------------

// Descriptor is one provider: what it provides, what it needs and how long an
// instance lives.
type Descriptor struct {
	Provider string
	Provides Key
	Requires []Key
	Lifetime Lifetime
}

// Validate checks a descriptor in isolation.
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

// --- Violations ----------------------------------------------------------

// ViolationKind names a class of graph problem.
type ViolationKind uint8

// The violation kinds.
const (
	InvalidDescriptor ViolationKind = iota + 1
	DuplicateProvider
	MissingBinding
	Cycle
	ScopeLeak
)

// String renders the human name.
func (k ViolationKind) String() string {
	switch k {
	case InvalidDescriptor:
		return "invalid descriptor"
	case DuplicateProvider:
		return "duplicate provider"
	case MissingBinding:
		return "missing binding"
	case Cycle:
		return "cycle"
	case ScopeLeak:
		return "scope leak"
	default:
		return "unknown violation"
	}
}

// Violation is one problem in a graph.
//
// Kind, key and detail read as one sentence; the type is small and not hot.
//
//nolint:govet // fieldalignment
type Violation struct {
	Kind   ViolationKind
	Key    Key
	Detail string
}

// Error renders the kind, the key and the detail.
func (v Violation) Error() string {
	key := v.Key.String()
	if key == "" {
		key = "-"
	}
	return v.Kind.String() + ": " + key + ": " + v.Detail
}

// Violations is the full result of a validation pass.
type Violations []Violation

// Error renders one violation per line.
func (v Violations) Error() string {
	if len(v) == 0 {
		return ""
	}
	lines := make([]string, 0, len(v)+1)
	lines = append(lines, strconv.Itoa(len(v))+" graph violations:")
	for _, violation := range v {
		lines = append(lines, "  "+violation.Error())
	}
	return strings.Join(lines, "\n")
}

// --- Validation ----------------------------------------------------------

// Validate returns every violation in the graph, deterministically ordered by
// kind, key and detail. It returns nil for a sound graph.
func Validate(descriptors []Descriptor) Violations {
	provided := make(map[Key]int, len(descriptors))
	for _, descriptor := range descriptors {
		provided[descriptor.Provides]++
	}

	var violations Violations
	for _, descriptor := range descriptors {
		if err := descriptor.Validate(); err != nil {
			violations = append(violations, Violation{Kind: InvalidDescriptor, Key: descriptor.Provides, Detail: err.Error()})
			continue
		}
		for _, required := range descriptor.Requires {
			if provided[required] == 0 {
				violations = append(violations, Violation{
					Kind:   MissingBinding,
					Key:    required,
					Detail: "required by " + descriptor.Provider,
				})
			}
		}
	}

	for key, count := range provided {
		if count > 1 {
			violations = append(violations, Violation{
				Kind:   DuplicateProvider,
				Key:    key,
				Detail: strconv.Itoa(count) + " descriptors provide it",
			})
		}
	}

	violations = append(violations, scopeLeaks(descriptors)...)
	violations = append(violations, cycles(descriptors)...)

	sort.SliceStable(violations, func(i, j int) bool {
		a, b := violations[i], violations[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Key.String() != b.Key.String() {
			return a.Key.String() < b.Key.String()
		}
		return a.Detail < b.Detail
	})
	if len(violations) == 0 {
		return nil
	}
	return violations
}

// scopeLeaks reports singletons that capture a shorter-lived binding.
func scopeLeaks(descriptors []Descriptor) Violations {
	lifetimes := make(map[Key]Lifetime, len(descriptors))
	for _, descriptor := range descriptors {
		lifetimes[descriptor.Provides] = descriptor.Lifetime
	}
	var violations Violations
	for _, descriptor := range descriptors {
		if descriptor.Lifetime != Singleton {
			continue
		}
		for _, required := range descriptor.Requires {
			switch lifetimes[required] {
			case Scoped, Transient:
				violations = append(violations, Violation{
					Kind:   ScopeLeak,
					Key:    required,
					Detail: descriptor.Provider + " is a singleton requiring a " + lifetimes[required].String(),
				})
			}
		}
	}
	return violations
}

// cycles reports each cycle once, keyed by its smallest member.
func cycles(descriptors []Descriptor) Violations {
	requires := make(map[Key][]Key, len(descriptors))
	for _, descriptor := range descriptors {
		requires[descriptor.Provides] = descriptor.Requires
	}

	const (
		unvisited = iota
		visiting
		visited
	)
	state := make(map[Key]int, len(descriptors))
	seen := make(map[string]struct{})
	var violations Violations

	var walk func(Key, []Key)
	walk = func(key Key, path []Key) {
		switch state[key] {
		case visiting:
			violations = append(violations, cycleViolation(path, key, seen)...)
			return
		case visited:
			return
		}
		state[key] = visiting
		for _, next := range requires[key] {
			walk(next, append(path, key))
		}
		state[key] = visited
	}

	roots := make([]Key, 0, len(descriptors))
	for key := range requires {
		roots = append(roots, key)
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].String() < roots[j].String() })
	for _, root := range roots {
		if state[root] == unvisited {
			walk(root, nil)
		}
	}
	return violations
}

// cycleViolation builds one violation per cycle, deduplicated by its members.
func cycleViolation(path []Key, key Key, seen map[string]struct{}) Violations {
	start := 0
	for i, member := range path {
		if member == key {
			start = i
			break
		}
	}
	members := append([]Key{}, path[start:]...)
	members = append(members, key)

	names := make([]string, 0, len(members))
	sorted := make([]string, 0, len(members))
	for _, member := range members {
		names = append(names, member.String())
		sorted = append(sorted, member.String())
	}
	sort.Strings(sorted)
	id := strings.Join(sorted, ",")
	if _, ok := seen[id]; ok {
		return nil
	}
	seen[id] = struct{}{}
	return Violations{{Kind: Cycle, Key: key, Detail: strings.Join(names, " -> ")}}
}
