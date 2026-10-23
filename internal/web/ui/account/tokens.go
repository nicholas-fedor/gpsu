// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// Tokens are the user's API tokens and the form that creates one.
type Tokens struct {
	// Access says what the user's tokens may do. An example is "Read only".
	Access string

	// List are the tokens from newest to oldest.
	List []ui.Token

	// Lifetime is the lifetime a new token has unless the user picks another.
	Lifetime string

	// Lifetimes are the lifetimes a new token may have.
	Lifetimes []Option

	// CanCreate reports that the role may create tokens.
	CanCreate bool
}

// Created is a token just created. Its secret is shown only now.
type Created struct {
	// Name is what the user calls it.
	Name string

	// Access says what it may do.
	Access string

	// Expires says when it ends.
	Expires string

	// Secret is the whole token.
	Secret string
}
