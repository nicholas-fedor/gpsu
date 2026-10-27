// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// ResetOwner opens the database gpsu serve uses and gives the owner back
// their access. It never creates or upgrades a database. gpsu serve can keep
// running meanwhile. It reads each request's user from the database.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the configuration gpsu serve uses. Its secrets in Vault are
//     filled in.
//
// Returns:
//   - owner.Reset: the owner and their reset link.
//   - error: a secret that cannot be read, a database
//     that cannot be opened, [owner.ErrNoOwner], [owner.ErrNoAccount], or a
//     failed query or statement.
func (s *Service) ResetOwner(ctx context.Context, cfg *config.Serve) (owner.Reset, error) {
	_, closeSecrets, err := s.openSecrets(ctx, cfg)
	if err != nil {
		return owner.Reset{}, err
	}

	defer closeSecrets()

	source := cfg.Store.Path
	if cfg.Store.Driver == store.DriverPostgres {
		source = cfg.Store.URI.Reveal()
	}

	database, err := store.OpenCurrent(ctx, cfg.Store.Driver, source)
	if err != nil {
		return owner.Reset{}, fmt.Errorf("open the database: %w", err)
	}

	owners := owner.New(owner.Config{Store: database, Log: s.log, Now: s.now})
	reset, err := owners.Reset(ctx, cfg.API.PublicURL.String())

	return reset, errors.Join(err, database.Close())
}
