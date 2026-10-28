// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/color"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// Role is one color of a palette.
type Role string

// Palette holds a theme's own colors. Surface, text, and accent are
// required. gpsu derives any other role it lacks.
type Palette map[Role]color.RGB

// Group is a set of roles the editor shows together.
type Group struct {
	// Name is the group's heading.
	Name string

	// Roles are the group's roles.
	Roles []Role
}

// Base roles.
const (
	// RoleBackground is the page behind the cards.
	RoleBackground Role = "background"

	// RoleSurface is a card. It is required.
	RoleSurface Role = "surface"

	// RoleText is body text. It is required.
	RoleText Role = "text"

	// RoleAccent is buttons, links, and focus. It is required.
	RoleAccent Role = "accent"

	// RoleNav is the navigation's background.
	RoleNav Role = "nav"
)

// Status roles.
const (
	// RoleOK is a healthy state.
	RoleOK Role = "ok"

	// RoleWarn is a state that needs attention.
	RoleWarn Role = "warn"

	// RoleCritical is a failure.
	RoleCritical Role = "critical"

	// RoleInfo is a neutral notice.
	RoleInfo Role = "info"
)

// Chart series roles.
const (
	// RoleCPU1 is the first CPU's line.
	RoleCPU1 Role = "cpu1"

	// RoleCPU2 is the second CPU's line.
	RoleCPU2 Role = "cpu2"

	// RoleInlet is the inlet's line.
	RoleInlet Role = "inlet"

	// RoleExhaust is the exhaust's line.
	RoleExhaust Role = "exhaust"

	// RoleFan is the fans' line.
	RoleFan Role = "fan"

	// RolePower is power's line.
	RolePower Role = "power"
)

// groups lists the roles in the editor's order.
var groups = []Group{
	{Name: "Base", Roles: []Role{RoleBackground, RoleSurface, RoleText, RoleAccent, RoleNav}},
	{Name: "Status", Roles: []Role{RoleOK, RoleWarn, RoleCritical, RoleInfo}},
	{Name: "Chart series", Roles: []Role{RoleCPU1, RoleCPU2, RoleInlet, RoleExhaust, RoleFan, RolePower}},
}

// fixedRoles are the palette roles gpsu may raise for contrast. The rest
// are only ever backgrounds.
var fixedRoles = []Role{
	RoleText, RoleAccent, RoleOK, RoleWarn, RoleCritical, RoleInfo,
	RoleCPU1, RoleCPU2, RoleInlet, RoleExhaust, RoleFan, RolePower,
}

// Groups returns the roles in the editor's order.
//
// Returns:
//   - []Group: the groups. The caller may change the slice but not the
//     roles in it.
func Groups() []Group {
	return append([]Group(nil), groups...)
}

// Known reports whether a palette has the role.
//
// Returns:
//   - bool: true for a role in [Groups].
func (r Role) Known() bool {
	for _, group := range groups {
		if slices.Contains(group.Roles, r) {
			return true
		}
	}

	return false
}

// Required reports whether every palette needs the role.
//
// Returns:
//   - bool: true for surface, text, and accent.
func (r Role) Required() bool {
	return r == RoleSurface || r == RoleText || r == RoleAccent
}

// validate reports a palette with a role gpsu does not know or without a
// required role.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (p Palette) validate() error {
	for role := range p {
		if !role.Known() {
			return refusal.Newf(ErrInvalid, "unknown palette color %q", role)
		}
	}

	for _, group := range groups {
		for _, role := range group.Roles {
			if _, found := p[role]; role.Required() && !found {
				return refusal.Newf(ErrInvalid, "the palette needs %s", role)
			}
		}
	}

	return nil
}

// roleToken returns the token a palette role sets directly.
//
// Parameters:
//   - role: a role in [Groups].
//
// Returns:
//   - Token: the token.
func roleToken(role Role) Token {
	for _, line := range series {
		if line.role == role {
			return line.token
		}
	}

	switch role {
	case RoleBackground:
		return Background
	case RoleNav:
		return NavBackground
	default:
		return Token(role)
	}
}
