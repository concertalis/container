package container

import (
	"sort"
	"strconv"
	"strings"
)

// Validate returns every violation in the graph, deterministically ordered by
// kind, key and detail. It returns nil for a sound graph, so
//
//	if violations := container.Validate(graph); violations != nil {
//		return violations
//	}
//
// is the whole check. Validation inspects descriptors only and never constructs
// anything.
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

	accessors := make(map[string][]string)
	for _, descriptor := range descriptors {
		if descriptor.Accessor != "" && validAccessor(descriptor.Accessor) {
			accessors[descriptor.Accessor] = append(accessors[descriptor.Accessor], descriptor.Provider)
		}
	}
	for accessor, providers := range accessors {
		if len(providers) > 1 {
			sort.Strings(providers)
			violations = append(violations, Violation{
				Kind:   DuplicateAccessor,
				Key:    Key{Type: accessor},
				Detail: "declared by " + strings.Join(providers, ", "),
			})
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
