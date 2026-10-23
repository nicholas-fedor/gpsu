// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package handoff

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// Handoffer gives fan control back to a BMC. [Service] implements it. The
// handoff command takes it. That way the command can be tested with a fake.
type Handoffer interface {
	// Handoff opens a session and gives fan control back to the BMC. It then
	// closes the session.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - cfg: the BMC and how to log in.
	//
	// Returns:
	//   - Result: what was done.
	//   - error: a login or command failure.
	Handoff(ctx context.Context, cfg lanplus.Config) (Result, error)
}

// Result is the outcome of a handoff.
type Result struct {
	// Address is the BMC that took fan control back.
	Address string
}

// Service hands fan control back over lanplus sessions.
type Service struct{}

var _ Handoffer = Service{}

// New returns a handoff service.
//
// Returns:
//   - Service: the service.
func New() Service {
	return Service{}
}

// Handoff opens a session and sends Dell's command to return fan control to
// the iDRAC. It then closes the session.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - cfg: the BMC and how to log in.
//
// Returns:
//   - Result: the BMC that took control back.
//   - error: a login, command, or close failure.
func (Service) Handoff(ctx context.Context, cfg lanplus.Config) (Result, error) {
	session, err := lanplus.Open(ctx, cfg)
	if err != nil {
		return Result{}, fmt.Errorf("open session: %w", err)
	}

	err = dell.SetAuto(ctx, session)

	closeErr := session.Close(context.WithoutCancel(ctx))
	if closeErr != nil {
		closeErr = fmt.Errorf("close session: %w", closeErr)
	}

	if err != nil {
		return Result{}, errors.Join(err, closeErr)
	}

	return Result{Address: cfg.Address}, closeErr
}

// Write reports a handoff.
//
// Parameters:
//   - out: the stream to write to.
//   - result: the handoff's result.
//
// Returns:
//   - error: a failure to write.
func Write(out io.Writer, result Result) error {
	_, err := fmt.Fprintf(out, "The iDRAC at %s controls the fans again.\n", result.Address)
	if err != nil {
		return fmt.Errorf("write handoff result: %w", err)
	}

	return nil
}
