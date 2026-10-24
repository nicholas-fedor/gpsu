// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/dell"
)

// PCIeCooling is what a controller does with the iDRAC's cooling response
// to third-party PCIe cards. With the response on, the iDRAC raises fan
// speeds while it controls the fans and sees a card it does not know. The
// iDRAC keeps the setting itself. It therefore outlasts gpsu.
type PCIeCooling string

// PCIe cooling choices.
const (
	// PCIeUnchanged leaves the iDRAC's setting alone.
	PCIeUnchanged PCIeCooling = ""

	// PCIeEnabled turns the response on.
	PCIeEnabled PCIeCooling = "enabled"

	// PCIeDisabled turns the response off.
	PCIeDisabled PCIeCooling = "disabled"
)

// keyPCIe is the log key of the PCIe cooling response.
const keyPCIe = "pcie_cooling"

// errPCIeCooling reports a PCIe cooling choice that does not exist.
var errPCIeCooling = errors.New("PCIe cooling is not enabled or disabled")

// Validate checks a PCIe cooling choice.
//
// Returns:
//   - error: [errPCIeCooling] for a choice that does not exist.
func (p PCIeCooling) Validate() error {
	switch p {
	case PCIeUnchanged, PCIeEnabled, PCIeDisabled:
		return nil
	default:
		return fmt.Errorf("%w: %q", errPCIeCooling, string(p))
	}
}

// PCIeCooling returns the iDRAC's cooling response to third-party PCIe
// cards as the controller last read or set it.
//
// Returns:
//   - *bool: true when the response is on, or nil before a read or for a
//     BMC without Dell's command.
func (c *Controller) PCIeCooling() *bool {
	if state := c.pcie.Load(); state != nil {
		return new(*state)
	}

	return nil
}

// syncPCIeCooling reads the iDRAC's cooling response to third-party PCIe
// cards once. It then sets it as configured. It writes only when the iDRAC
// holds another setting. It never writes in observe mode. A read that fails
// with nothing to set is not tried again. A failure to set is logged once
// and tried again on the next tick.
//
// Parameters:
//   - ctx: cancellation and deadline.
func (c *Controller) syncPCIeCooling(ctx context.Context) {
	if c.pcieDone {
		return
	}

	setting := c.cfg.PCIeCooling != PCIeUnchanged && !c.cfg.Observe

	enabled, err := dell.PCIeCooling(ctx, c.session)
	if err == nil {
		c.pcie.Store(&enabled)

		if setting && enabled != (c.cfg.PCIeCooling == PCIeEnabled) {
			err = c.setPCIeCooling(ctx)
		}
	}

	if err != nil && setting {
		if !c.pcieWarned {
			c.log.Warn(ctx, "Setting the PCIe cooling response failed", keyServer, c.cfg.Name, keyError, err)
		}

		c.pcieWarned = true

		return
	}

	c.pcieDone = true
}

// setPCIeCooling writes the configured PCIe cooling response and keeps it.
//
// Parameters:
//   - ctx: cancellation and deadline.
//
// Returns:
//   - error: a send or completion code error.
func (c *Controller) setPCIeCooling(ctx context.Context) error {
	enabled := c.cfg.PCIeCooling == PCIeEnabled

	var err error

	if enabled {
		err = dell.EnablePCIeCooling(ctx, c.session)
	} else {
		err = dell.DisablePCIeCooling(ctx, c.session)
	}

	if err != nil {
		return fmt.Errorf("set PCIe cooling response: %w", err)
	}

	c.pcie.Store(&enabled)
	c.log.Info(ctx, "PCIe cooling response set", keyServer, c.cfg.Name, keyPCIe, string(c.cfg.PCIeCooling))

	return nil
}
