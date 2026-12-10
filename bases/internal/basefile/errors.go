package basefile

import (
	"errors"
	"fmt"
)

// ErrFileNotFound is returned when no Basefile exists at the given path.
var ErrFileNotFound = errors.New("basefile: file not found")

// ValidationError describes a single constraint violation in a Basefile.
type ValidationError struct {
	Field      string
	Constraint string
	Value      string
}

func (e *ValidationError) Error() string {
	if e.Value != "" {
		return fmt.Sprintf("basefile: field %q violates constraint %q (value: %q)", e.Field, e.Constraint, e.Value)
	}
	return fmt.Sprintf("basefile: field %q violates constraint %q", e.Field, e.Constraint)
}
