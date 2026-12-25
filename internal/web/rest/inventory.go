// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Inventory keeps the servers gpsu controls.
type Inventory interface {
	// Create adds a server and starts its controller.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - change: the server.
	//
	// Returns:
	//   - inventory.Server: the server added.
	//   - error: [inventory.ErrInvalid], [inventory.ErrPassword],
	//     [inventory.ErrExists], or a failed statement.
	Create(ctx context.Context, actor inventory.Actor, change *inventory.Change) (inventory.Server, error)

	// Delete stops a server's controller and removes the server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - name: the server's name.
	//
	// Returns:
	//   - error: [inventory.ErrUnknown], [inventory.ErrNotHandedBack], or a
	//     failed statement.
	Delete(ctx context.Context, actor inventory.Actor, name string) error

	// Get returns one server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the server's name.
	//
	// Returns:
	//   - inventory.Server: the server.
	//   - error: [inventory.ErrUnknown], or a failed query.
	Get(ctx context.Context, name string) (inventory.Server, error)

	// List returns every server sorted by name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []inventory.Server: the servers.
	//   - error: a failed query.
	List(ctx context.Context) ([]inventory.Server, error)

	// Test reads a running server's BMC over its controller's session.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - actor: the admin.
	//   - name: the server's name.
	//
	// Returns:
	//   - inventory.Check: what the BMC reported.
	//   - error: [inventory.ErrUnknown], [inventory.ErrNotRunning], or the
	//     BMC's failure.
	Test(ctx context.Context, actor inventory.Actor, name string) (inventory.Check, error)

	// Update changes a server's settings and restarts its controller.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - name: the server's name.
	//   - change: the new settings.
	//
	// Returns:
	//   - inventory.Server: the server changed.
	//   - error: [inventory.ErrUnknown], [inventory.ErrInvalid],
	//     [inventory.ErrPassword], a failed statement, or
	//     [inventory.ErrNotHandedBack] for a change that stands.
	Update(ctx context.Context, actor inventory.Actor, name string, change *inventory.Change) (inventory.Server, error)
}

// ServerSettings is a stored server as the API shows it. It never holds a
// password.
type ServerSettings struct {
	// Created is when it was added.
	Created time.Time `json:"created"`

	// Updated is when it last changed.
	Updated time.Time `json:"updated"`

	// PCIeCooling reports whether the iDRAC's cooling response to
	// third-party PCIe cards is on as the server's controller last read it.
	// It is nil before a read and for a server that does not run.
	//
	//nolint:tagliatelle // "PCIe" is one word.
	PCIeCooling *bool `json:"pcieCooling"`

	// CreatedBy is who added it.
	CreatedBy string `json:"createdBy"`

	// UpdatedBy is who last changed it.
	UpdatedBy string `json:"updatedBy"`

	// Problem says why the server did not start from its settings, or is "". A
	// server that runs all the same still uses its earlier settings.
	Problem string `json:"problem,omitempty"`

	// Settings are its settings.
	Settings config.Server `json:"settings"`

	// Sealed reports a password sealed in gpsu's database. Otherwise the
	// settings name the password in Vault.
	Sealed bool `json:"sealed"`

	// Running reports a server whose controller runs.
	Running bool `json:"running"`
}

// ServerChange is what an admin sends to add or change a server.
type ServerChange struct {
	// Password is the BMC password, or "" for one in Vault. A change without
	// one keeps the sealed password.
	Password string `json:"password,omitempty"`

	// Settings are the server's settings. A change keeps the server's name.
	Settings config.Server `json:"settings"`
}

// ServerCheck is what a test of a server read from its BMC.
type ServerCheck struct {
	// PowerWatts is the DCMI power reading, or nil for a BMC without DCMI.
	PowerWatts *uint16 `json:"powerWatts"`

	// PCIeCooling reports whether the iDRAC's cooling response to
	// third-party PCIe cards is on, or is nil for a BMC without Dell's
	// command.
	//
	//nolint:tagliatelle // "PCIe" is one word.
	PCIeCooling *bool `json:"pcieCooling"`

	// Address is the BMC's address.
	Address string `json:"address"`

	// Firmware is the BMC's firmware version.
	Firmware string `json:"firmware"`

	// IPMIVersion is the IPMI version the BMC speaks.
	IPMIVersion string `json:"ipmiVersion"`

	// Sensors are the BMC's analog sensors in repository order.
	Sensors []CheckedSensor `json:"sensors"`

	// ManufacturerID is the IANA enterprise number of the BMC's maker.
	ManufacturerID uint32 `json:"manufacturerId"`

	// ProductID is the maker's product number.
	ProductID uint16 `json:"productId"`
}

// CheckedSensor is one sensor a test read.
type CheckedSensor struct {
	// Name is the sensor ID string.
	Name string `json:"name"`

	// Role is "cpu", "inlet", or "exhaust" for a temperature gpsu reads. It
	// is "" for any other sensor.
	Role string `json:"role,omitempty"`

	// Unit is the reading's unit.
	Unit string `json:"unit"`

	// Value is the reading. It holds when Valid is true.
	Value float64 `json:"value"`

	// Number is the sensor number.
	Number uint8 `json:"number"`

	// Entity is the monitored entity.
	Entity uint8 `json:"entity"`

	// Instance is the entity instance.
	Instance uint8 `json:"instance"`

	// Valid reports a reading that is available and converts.
	Valid bool `json:"valid"`
}

// createServer adds a server from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [inventoryError] maps it.
func (s *API) createServer(c fiber.Ctx) error {
	change, err := changeOf(c)
	if err != nil {
		return err
	}

	added, err := s.deps.Inventory.Create(c.Context(), adminOf(c), &change)
	if err != nil {
		return inventoryError(err)
	}

	return c.Status(fiber.StatusCreated).JSON(settingsOf(&added))
}

// deleteServer removes a server.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [inventoryError] maps it.
func (s *API) deleteServer(c fiber.Ctx) error {
	err := s.deps.Inventory.Delete(c.Context(), adminOf(c), c.Params("name"))
	if err != nil {
		return inventoryError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// getServer serves one server's settings.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [inventoryError] maps it.
func (s *API) getServer(c fiber.Ctx) error {
	server, err := s.deps.Inventory.Get(c.Context(), c.Params("name"))
	if err != nil {
		return inventoryError(err)
	}

	return c.JSON(settingsOf(&server))
}

// listServers serves every server's settings.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [inventoryError] maps it.
func (s *API) listServers(c fiber.Ctx) error {
	servers, err := s.deps.Inventory.List(c.Context())
	if err != nil {
		return inventoryError(err)
	}

	shown := make([]ServerSettings, 0, len(servers))
	for i := range servers {
		shown = append(shown, settingsOf(&servers[i]))
	}

	return c.JSON(shown)
}

// testServer reads a running server's BMC.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [inventoryError] maps it.
func (s *API) testServer(c fiber.Ctx) error {
	check, err := s.deps.Inventory.Test(c.Context(), adminOf(c), c.Params("name"))
	if err != nil {
		return inventoryError(err)
	}

	report := check.Report
	shown := ServerCheck{
		PowerWatts: nil, PCIeCooling: report.PCIeCooling, Address: report.Address,
		Firmware:    report.Device.FirmwareVersion(),
		IPMIVersion: report.Device.IPMIVersionString(), Sensors: make([]CheckedSensor, 0, len(report.Sensors)),
		ManufacturerID: report.Device.ManufacturerID, ProductID: report.Device.ProductID,
	}

	if report.Power != nil {
		shown.PowerWatts = &report.Power.Current
	}

	for i, sensor := range report.Sensors {
		shown.Sensors = append(shown.Sensors, CheckedSensor{
			Name: sensor.Name, Role: string(check.Roles[i]), Unit: sensor.Unit.String(), Value: sensor.Value,
			Number: sensor.Number, Entity: uint8(sensor.Entity), Instance: sensor.Instance, Valid: sensor.Valid,
		})
	}

	return c.JSON(shown)
}

// updateServer changes a server from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [inventoryError] maps it.
func (s *API) updateServer(c fiber.Ctx) error {
	change, err := changeOf(c)
	if err != nil {
		return err
	}

	changed, err := s.deps.Inventory.Update(c.Context(), adminOf(c), c.Params("name"), &change)
	if err != nil {
		return inventoryError(err)
	}

	return c.JSON(settingsOf(&changed))
}

// registerInventory installs the routes that manage servers for admins. A
// personal API token may use them. It can already change curves and
// overrides. A changed host gets no password it could use. The client checks
// RAKP Message 2 against the password before it answers with RAKP Message 3.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerInventory(v1 fiber.Router) {
	if s.deps.Inventory == nil {
		return
	}

	admin := authz.RequireRole(auth.RoleAdmin)
	v1.Get("/settings/servers", admin, s.listServers)
	v1.Post("/settings/servers", admin, s.createServer)
	v1.Get("/settings/servers/:name", admin, s.getServer)
	v1.Put("/settings/servers/:name", admin, s.updateServer)
	v1.Delete("/settings/servers/:name", admin, s.deleteServer)
	v1.Post("/settings/servers/:name/test", admin, s.testServer)
}

// adminOf returns the request's user as the inventory sees them.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - inventory.Actor: the user.
func adminOf(c fiber.Ctx) inventory.Actor {
	caller := authz.CallerOf(c)

	return inventory.Actor{Subject: caller.User.Subject, Role: caller.User.Role}
}

// changeOf reads a server change from the request body. The password becomes
// a secret at once.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - inventory.Change: the change.
//   - error: a 400 for a body that is not a server change.
func changeOf(c fiber.Ctx) (inventory.Change, error) {
	var body ServerChange

	err := decodeStrict(c.Body(), &body)
	if err != nil {
		return inventory.Change{}, fiber.NewError(fiber.StatusBadRequest, "the body must be a server change")
	}

	return inventory.Change{Password: secret.Secret(body.Password), Settings: body.Settings}, nil
}

// settingsOf returns a stored server as the API shows it.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - ServerSettings: the server.
func settingsOf(server *inventory.Server) ServerSettings {
	return ServerSettings{
		Created: server.Created, Updated: server.Updated, CreatedBy: server.CreatedBy, UpdatedBy: server.UpdatedBy,
		Problem: server.Problem, Settings: server.Settings, Sealed: server.Sealed, Running: server.Running,
		PCIeCooling: server.PCIeCooling,
	}
}

// inventoryError maps a failure to read or change a server to a response.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - error: a 403, 404, 409, or 400 for the caller's mistakes, a 503 for a
//     test while gpsu waits after a refused login, a 502 for a BMC that failed,
//     or err otherwise.
func inventoryError(err error) error {
	switch {
	case errors.Is(err, inventory.ErrForbidden):
		return authz.ErrForbidden
	case errors.Is(err, inventory.ErrUnknown):
		return fiber.NewError(fiber.StatusNotFound, messageOf(err))
	case errors.Is(err, inventory.ErrExists), errors.Is(err, inventory.ErrNotRunning):
		return fiber.NewError(fiber.StatusConflict, messageOf(err))
	case errors.Is(err, inventory.ErrInvalid), errors.Is(err, inventory.ErrPassword):
		return fiber.NewError(fiber.StatusBadRequest, messageOf(err))
	case errors.Is(err, inventory.ErrNotHandedBack):
		// The change stands even when a refused login caused this. A 503 would ask
		// the caller to send it again.
		return fiber.NewError(fiber.StatusBadGateway, messageOf(err))
	case errors.Is(err, lanplus.ErrLoginBackoff):
		return fiber.NewError(fiber.StatusServiceUnavailable, messageOf(err))
	case errors.Is(err, inventory.ErrTest):
		return fiber.NewError(fiber.StatusBadGateway, messageOf(err))
	default:
		return fmt.Errorf("servers: %w", err)
	}
}
