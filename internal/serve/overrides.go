// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// overrideBook applies overrides to the controllers and keeps them in the
// store. An override then outlives a restart until it expires.
type overrideBook struct {
	// store keeps the overrides.
	store *store.Store

	// now returns the current time.
	now func() time.Time

	// servers finds each server's controller.
	servers *roster
}

// Log keys of overrides.
const (
	keyKind    = "kind"
	keyExpires = "expires"
)

var _ overrides.Book = (*overrideBook)(nil)

// errUnknownServer reports an override for a server gpsu does not control.
var errUnknownServer = errors.New("serve: unknown server")

// Clear ends a server's override.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//
// Returns:
//   - error: errUnknownServer, or a failure to store the change.
func (b *overrideBook) Clear(ctx context.Context, server string) error {
	controller, ok := b.servers.controller(server)
	if !ok {
		return fmt.Errorf("%w: %s", errUnknownServer, server)
	}

	err := b.store.ClearOverride(ctx, server)
	if err == nil {
		err = controller.SetOverride(nil)
	}

	if err != nil {
		return fmt.Errorf("clear override: %w", err)
	}

	return nil
}

// Get returns a server's override while it is in effect.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - *control.Override: the override, or nil for none or one that expired.
func (b *overrideBook) Get(server string) *control.Override {
	controller, ok := b.servers.controller(server)
	if !ok {
		return nil
	}

	override := controller.Override()
	if override == nil || !b.now().Before(override.Expires) {
		return nil
	}

	return override
}

// Set stores a server's override and then applies it.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//   - override: the override.
//
// Returns:
//   - error: errUnknownServer, [control.ErrOverride], or a failure to store it.
func (b *overrideBook) Set(ctx context.Context, server string, override *control.Override) error {
	controller, ok := b.servers.controller(server)
	if !ok {
		return fmt.Errorf("%w: %s", errUnknownServer, server)
	}

	err := override.Validate()
	if err == nil {
		err = b.store.SaveOverride(ctx, server, override)
	}

	if err == nil {
		err = controller.SetOverride(override)
	}

	if err != nil {
		return fmt.Errorf("set override: %w", err)
	}

	return nil
}

// restore applies a server's stored override when it has not expired.
//
// Parameters:
//   - ctx: cancellation.
//   - log: records the override restored and a failure to read it.
//   - server: the server's name.
func (b *overrideBook) restore(ctx context.Context, log control.Logger, server string) {
	stored, err := b.store.Overrides(ctx, b.now())
	if err != nil {
		log.Warn(ctx, "Restoring overrides failed", keyServer, server, keyError, err)

		return
	}

	override, ok := stored[server]
	if !ok {
		return
	}

	controller, ok := b.servers.controller(server)
	if !ok {
		return
	}

	err = controller.SetOverride(&override)
	if err != nil {
		log.Warn(ctx, "Restoring an override failed", keyServer, server, keyError, err)

		return
	}

	log.Info(ctx, "Override restored", keyServer, server, keyKind, string(override.Kind),
		keyExpires, override.Expires)
}
