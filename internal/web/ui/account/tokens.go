// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

// Tokens are the user's API tokens and the form that creates one.
type Tokens struct {
	// Access says what the user's tokens may do, such as "Read only".
	Access string

	// List are the tokens, newest first.
	List []Token

	// Lifetime is the lifetime a new token has unless the user picks another.
	Lifetime string

	// Lifetimes are the lifetimes a new token may have.
	Lifetimes []Option

	// CanCreate reports that the role may create tokens.
	CanCreate bool
}

// Token is one of the user's API tokens.
type Token struct {
	// ID identifies it.
	ID string

	// Name is what the user calls it.
	Name string

	// LastUsed says when it was last used, or "never".
	LastUsed string

	// Expires says when it ends.
	Expires string

	// Soon marks a token that ends within a week.
	Soon bool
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
