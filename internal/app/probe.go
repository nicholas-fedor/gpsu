// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
	"github.com/nicholas-fedor/gpsu/internal/cmd/probe"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// bmcProber implements [probe.Prober] over a lanplus session.
type bmcProber struct{}

var _ probe.Prober = bmcProber{}

// Probe opens a session, reads the Device ID, and closes the session.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - bmc: the BMC to probe.
//
// Returns:
//   - probe.Report: what the BMC reported.
//   - error: a login, exchange, or close failure.
func (bmcProber) Probe(ctx context.Context, bmc options.BMC) (probe.Report, error) {
	session, err := lanplus.Open(ctx, lanplusConfig(bmc))
	if err != nil {
		return probe.Report{}, fmt.Errorf("open session: %w", err)
	}

	device, err := ipmi.GetDeviceID(ctx, session)

	closeErr := session.Close(context.WithoutCancel(ctx))
	if closeErr != nil {
		closeErr = fmt.Errorf("close session: %w", closeErr)
	}

	if err != nil {
		return probe.Report{}, errors.Join(err, closeErr)
	}

	return probe.Report{
		Address:     bmc.Address,
		CipherSuite: session.Suite().ID,
		Privilege:   session.Privilege(),
		Device:      device,
	}, closeErr
}

// lanplusConfig converts resolved BMC settings to a session configuration.
//
// Parameters:
//   - bmc: the resolved settings.
//
// Returns:
//   - lanplus.Config: the session configuration.
func lanplusConfig(bmc options.BMC) lanplus.Config {
	return lanplus.Config{
		Address:      bmc.Address,
		Username:     bmc.Username,
		Password:     bmc.Password,
		BMCKey:       "",
		CipherSuites: bmc.CipherSuites,
		Timeout:      bmc.Timeout,
		Retries:      0,
		Privilege:    ipmi.PrivilegeAdministrator,
	}
}
