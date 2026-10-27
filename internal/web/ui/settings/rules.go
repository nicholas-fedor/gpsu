// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// Rules is the Delivery rules card. It says where targets may send.
type Rules struct {
	// Services are the shoutrrr services a target may use. Each one chosen
	// is allowed.
	Services []Choice

	// AllowPrivate lets targets reach private network addresses.
	AllowPrivate bool
}
