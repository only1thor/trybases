package services

import (
	"errors"
	"regexp"
)

// ErrInvalidServiceName is returned when a service name does not match
// the allowed pattern: lowercase alphanumeric with hyphens, 1-63 chars.
var ErrInvalidServiceName = errors.New("invalid service name: must be 1-63 lowercase alphanumeric characters or hyphens, must start and end with alphanumeric")

var serviceNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidateServiceName checks that name is a valid DNS label suitable for
// use as a subdomain.
func ValidateServiceName(name string) error {
	if !serviceNameRe.MatchString(name) {
		return ErrInvalidServiceName
	}
	return nil
}
