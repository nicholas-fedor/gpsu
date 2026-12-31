// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package owner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Resetter gives the owner back their access from gpsu's host.
// [serve.Service] implements it. It opens the database the way gpsu serve
// does.
//
//nolint:iface // The owner command takes it. Its implementation lives in serve.
type Resetter interface {
	// ResetOwner opens the database gpsu serve uses and resets the owner.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the configuration gpsu serve uses.
	//
	// Returns:
	//   - Reset: the owner and their reset link.
	//   - error: [ErrNoOwner], [ErrNoAccount], a database that cannot be
	//     opened, or a failed query or statement.
	ResetOwner(ctx context.Context, cfg *config.Serve) (Reset, error)
}

// Reset is the owner's restored access.
type Reset struct {
	// Expires is when the link stops working.
	Expires time.Time

	// Username names the owner's local account.
	Username string

	// URL is the one-time link that sets the owner's password. It holds the
	// link's secret.
	URL string
}

// actionReset records the owner's access restored from the command line.
const actionReset = "owner-reset"

// Reset errors.
var (
	// ErrNoOwner reports a reset while gpsu has no owner.
	ErrNoOwner = errors.New("gpsu has no owner yet. Set one up with the setup code in gpsu's log")

	// ErrNoAccount reports an owner without a local account.
	ErrNoAccount = errors.New("gpsu's owner has no local account")
)

// Reset gives the owner back their access. It enables them and gives them
// the admin role. It removes their second factors. It makes a one-time link
// that sets a new password. Using the link ends the owner's other logins and
// tokens. The audit log records
// the reset.
//
// Parameters:
//   - ctx: cancellation.
//   - publicURL: the address browsers use.
//
// Returns:
//   - Reset: the owner and their link.
//   - error: [ErrNoOwner], [ErrNoAccount], or a failed query or statement.
func (s *Service) Reset(ctx context.Context, publicURL string) (Reset, error) {
	subject, err := s.cfg.Store.Owner(ctx)
	if err != nil {
		return Reset{}, wrap(err)
	}

	if subject == "" {
		return Reset{}, ErrNoOwner
	}

	err = s.cfg.Store.RestoreOwner(ctx, subject)

	switch {
	case errors.Is(err, store.ErrOwnerTarget):
		return Reset{}, ErrNoAccount
	case err != nil:
		return Reset{}, wrap(err)
	default:
	}

	account, found, err := s.cfg.Store.AccountOf(ctx, subject)
	if err != nil || !found {
		return Reset{}, errors.Join(ErrNoAccount, wrap(err))
	}

	now := s.cfg.Now()
	link, hash := accounts.NewLink(now)

	// Whoever runs the command on gpsu's host acts as the owner.
	err = s.cfg.Store.SaveSetupLink(ctx, subject, &store.SetupLink{
		Created: now, Expires: link.Expires, Subject: subject, SecretHash: hash,
	})
	if err != nil {
		return Reset{}, wrap(err)
	}

	s.audit(ctx, store.ActorCommandLine, actionReset, account.Username)

	return Reset{Expires: link.Expires, Username: account.Username, URL: link.URL(publicURL)}, nil
}

// WriteReset writes the owner's restored access and their link.
//
// Parameters:
//   - w: where to write.
//   - reset: the reset.
//
// Returns:
//   - error: a failed write.
func WriteReset(w io.Writer, reset *Reset) error {
	_, err := fmt.Fprintf(w, `gpsu's owner is %s. Their account is enabled and has the admin role.
Open this link to set a new password. It works once until %s.
%s
`, reset.Username, reset.Expires.UTC().Format("2006-01-02 15:04 MST"), reset.URL)
	if err != nil {
		return fmt.Errorf("write reset: %w", err)
	}

	return nil
}
