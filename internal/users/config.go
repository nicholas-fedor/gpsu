// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Config configures the service.
type Config struct {
	// Access decides what each role may do.
	Access *access.Service

	// Store keeps the users.
	Store *store.Store

	// Now returns the current time.
	Now func() time.Time

	// Log records failures to write the audit log.
	Log control.Logger

	// Limits say when a browser login ends.
	Limits *signin.Service
}

// Client is what a request says about its client.
type Client struct {
	// UserAgent is the User-Agent header.
	UserAgent string

	// Address is the client's address.
	Address string
}
