package container

import (
	"strconv"
	"strings"
)

// ViolationKind names a class of graph problem.
type ViolationKind uint8

// The violation kinds.
const (
	InvalidDescriptor ViolationKind = iota + 1
	DuplicateProvider
	MissingBinding
	Cycle
	ScopeLeak
	DuplicateAccessor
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
