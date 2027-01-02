package model

import "strings"

// Permission is a set of rights as a bit mask: one vocabulary for users,
// groups, roles and frontend plugins. The bit layout is a contract: bits are
// only ever added, never renumbered.
type Permission uint64

// PermissionAreas lists the areas in bit order. Every area has read, write
// and delete; authorization ("auth") has read and write only.
var PermissionAreas = []string{
	"entries", "documents", "links", "comments",
	"config.entries", "config.documents", "config.links", "config.comments",
	"users", "auth",
}

// ParsePermission reads one permission name, "<area>:<r|w|d>", and returns
// its bit. Write includes read, and delete includes read but not write; that
// is applied where rights are evaluated, the name maps to a single bit.
func ParsePermission(name string) (Permission, bool) {
	area, right, ok := strings.Cut(name, ":")
	if !ok {
		return 0, false
	}
	for i, a := range PermissionAreas {
		if a != area {
			continue
		}
		switch right {
		case "r":
			return 1 << (3 * i), true
		case "w":
			return 1 << (3*i + 1), true
		case "d":
			if a == "auth" {
				return 0, false // removing a right is a change: auth:w
			}
			return 1 << (3*i + 2), true
		}
	}
	return 0, false
}
