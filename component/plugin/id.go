// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package plugin

import "regexp"

var (
	validIDPattern   = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]*$`)
	validTypePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// IsReservedCommandName reports whether name collides with a built-in
// `kaguya plugins` subcommand and cannot be used as a compiled plugin type.
func IsReservedCommandName(name string) bool {
	return name == "status" || name == "help"
}

// IsReservedID reports whether id is reserved by the host (for example,
// storage state directories or internal MITM verification services).
func IsReservedID(id string) bool {
	return id == "state" || id == "mitm-test" || id == "kaguya-mitm-test"
}

// ValidID reports whether id is a valid user-configured plugin instance identifier.
// Valid IDs are non-empty safe single path components and exclude reserved host IDs.
func ValidID(id string) bool {
	return validIDPattern.MatchString(id) && !IsReservedID(id)
}

// ValidInternalID reports whether id is syntactically valid as a host-adopted
// internal instance identifier (allowing reserved IDs such as "kaguya-mitm-test").
func ValidInternalID(id string) bool {
	return validIDPattern.MatchString(id)
}

// ValidType reports whether typ is a valid compiled plugin type name.
func ValidType(typ string) bool {
	return validTypePattern.MatchString(typ) && !IsReservedCommandName(typ)
}
