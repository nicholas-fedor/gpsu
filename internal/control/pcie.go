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

// applyPCIeCooling sets the iDRAC's cooling response to third-party PCIe
// cards as configured. It runs until it succeeds once. It writes the
// setting only when the iDRAC holds another. In observe mode it does
// nothing. A failure is logged once and tried again on the next tick.
//
// Parameters:
//   - ctx: cancellation and deadline.
func (c *Controller) applyPCIeCooling(ctx context.Context) {
	if c.pcieApplied || c.cfg.Observe || c.cfg.PCIeCooling == PCIeUnchanged {
		return
	}

	want := c.cfg.PCIeCooling == PCIeEnabled

	enabled, err := dell.PCIeCooling(ctx, c.session)
	if err == nil && enabled != want {
		if want {
			err = dell.EnablePCIeCooling(ctx, c.session)
		} else {
			err = dell.DisablePCIeCooling(ctx, c.session)
		}

		if err == nil {
			c.log.Info(ctx, "PCIe cooling response set", keyServer, c.cfg.Name, keyPCIe, string(c.cfg.PCIeCooling))
		}
	}

	if err != nil {
		if !c.pcieWarned {
			c.log.Warn(ctx, "Setting the PCIe cooling response failed", keyServer, c.cfg.Name, keyError, err)
		}

		c.pcieWarned = true

		return
	}

	c.pcieApplied = true
}
