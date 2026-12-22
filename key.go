package container

import (
	"errors"
	"strings"
)

// Key identifies a binding: a type name plus an optional qualifier.
//
// The type name is the Go type as a consumer writes it, such as
// "*postgres.Repository". The qualifier keeps two providers of one type
// distinguishable and follows the identifier rule from the contracts ADR.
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
// qualifier. A type name may not contain '#': String writes that byte between
// the type and the qualifier, and a graph node ID reads it back as the
// separator, so a type carrying one would collide with a qualified key.
func (k Key) Validate() error {
	if strings.TrimSpace(k.Type) == "" {
		return errors.New("container: key.type: want a type name")
	}
	if strings.ContainsAny(k.Type, " \t\n") {
		return errors.New("container: key.type: want no whitespace")
	}
	if strings.Contains(k.Type, "#") {
		return errors.New("container: key.type: want no '#': it separates the qualifier")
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
