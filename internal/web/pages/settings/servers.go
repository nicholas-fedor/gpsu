// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Servers keeps the servers gpsu controls.
type Servers interface {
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

	// SealKey names the key a new password is sealed under.
	//
	// Returns:
	//   - string: the key's ID, or "" without a seal key.
	SealKey() string

	// Test reads a running server's BMC over its controller's session.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - actor: the admin.
	//   - name: the server's name.
	//
	// Returns:
	//   - inventory.Check: what the BMC reported.
	//   - error: [inventory.ErrUnknown], [inventory.ErrNotRunning], or
	//     [inventory.ErrTest].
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
	//     [inventory.ErrPassword], or a failed statement.
	Update(ctx context.Context, actor inventory.Actor, name string, change *inventory.Change) (inventory.Server, error)
}

// serverNotices confirm each change after the page is drawn again.
var serverNotices = map[string]string{
	"added":   "Server added. Fan control started.",
	"changed": "Server saved. Fan control restarted.",
	"removed": "Server removed. The iDRAC now controls its fans.",
}

// reasonPrefixes are the error prefixes a reason for the page leaves out.
var reasonPrefixes = []string{
	"inventory: invalid server: ", "inventory: invalid password: ", "inventory: the test could not read the BMC: ",
	"inventory: ", "invalid setting: ",
}

// drawServers writes the Servers page. ?remove= asks to confirm removing a
// server.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - notice: confirms a change, or is "".
//   - problem: explains a change that failed, or is "".
//   - check: a test just run, or nil.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawServers(c fiber.Ctx, status int, notice, problem string, check *settingsUI.ServerCheck) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	servers, err := s.deps.Servers.List(c.Context())
	if err != nil {
		return fmt.Errorf("list servers: %w", err)
	}

	page := settingsUI.Servers{
		Check: check, Removing: nil, Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken,
		KeyLine: "No seal key is configured. Store server passwords in Vault.", Counts: countsOfServers(servers),
		Tabs: tabsOf("servers"), Rows: make([]settingsUI.ServerRow, 0, len(servers)),
	}

	if key := s.deps.Servers.SealKey(); key != "" {
		page.KeyLine = "Passwords are encrypted with seal key " + key + "."
	}

	for i := range servers {
		row := serverRowOf(&servers[i])
		if row.Name == c.Query("remove") {
			page.Removing = &row
		}

		page.Rows = append(page.Rows, row)
	}

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.ServersPage(page))
}

// removeServer removes a server once the admin typed its name.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not have, a failed statement, or a
//     failure to write or redirect.
func (s *Page) removeServer(c fiber.Ctx) error {
	name := c.Params("name")

	if strings.TrimSpace(c.FormValue("confirm")) != name {
		c.Request().URI().QueryArgs().Set("remove", name)

		return s.drawServers(c, fiber.StatusBadRequest, "", "Type the server's name to remove it.", nil)
	}

	err := s.deps.Servers.Delete(c.Context(), adminOf(c), name)

	switch {
	case err == nil:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/servers?done=removed")
	case errors.Is(err, inventory.ErrUnknown):
		return fiber.ErrNotFound
	case errors.Is(err, inventory.ErrNotHandedBack):
		return s.drawServers(c, fiber.StatusOK, "", "Removed "+name+". The iDRAC did not take its fans back. "+
			reasonOf(err), nil)
	default:
		return fmt.Errorf("remove server: %w", err)
	}
}

// showServers draws the Servers page, or the page that adds one for ?new.
// ?done= names a change just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showServers(c fiber.Ctx) error {
	if c.Request().URI().QueryArgs().Has("new") {
		form := newServerForm(s.deps.Servers.SealKey())

		return s.drawServerForm(c, fiber.StatusOK, &form)
	}

	return s.drawServers(c, fiber.StatusOK, serverNotices[c.Query("done")], "", nil)
}

// testServer reads a running server's BMC and draws what it read.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not have, a failed query, or a
//     failure to write.
func (s *Page) testServer(c fiber.Ctx) error {
	name := c.Params("name")

	check, err := s.deps.Servers.Test(c.Context(), adminOf(c), name)

	switch {
	case err == nil:
		view := checkViewOf(name, &check)

		return s.drawServers(c, fiber.StatusOK, "", "", &view)
	case errors.Is(err, inventory.ErrUnknown):
		return fiber.ErrNotFound
	case errors.Is(err, lanplus.ErrLoginBackoff):
		return s.drawServers(c, fiber.StatusServiceUnavailable, "", "The iDRAC refused gpsu's last login. "+
			reasonOf(err), nil)
	case errors.Is(err, inventory.ErrNotRunning), errors.Is(err, inventory.ErrTest):
		return s.drawServers(c, fiber.StatusBadGateway, "", reasonOf(err), nil)
	default:
		return fmt.Errorf("test server: %w", err)
	}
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

// checkViewOf returns what a test read as the page shows it.
//
// Parameters:
//   - name: the server's name.
//   - check: what the test read.
//
// Returns:
//   - settingsUI.ServerCheck: the test.
func checkViewOf(name string, check *inventory.Check) settingsUI.ServerCheck {
	report := &check.Report
	summary := "Firmware " + report.Device.FirmwareVersion() + " · IPMI " + report.Device.IPMIVersionString()

	if report.Power != nil {
		summary += " · " + strconv.Itoa(int(report.Power.Current)) + " W"
	}

	if report.PCIeCooling != nil {
		state := "Disabled"
		if *report.PCIeCooling {
			state = "Enabled"
		}

		summary += " · PCIe cooling response: " + state
	}

	view := settingsUI.ServerCheck{
		Name: name, Summary: summary, Sensors: make([]settingsUI.SensorRow, 0, len(report.Sensors)),
	}

	for i := range report.Sensors {
		sensor := &report.Sensors[i]

		view.Sensors = append(view.Sensors, settingsUI.SensorRow{
			Number: fmt.Sprintf("0x%02X", sensor.Number), Name: sensor.Name, Role: roleLabel(string(check.Roles[i])),
			Reading: readingOf(sensor),
		})
	}

	return view
}

// countsOfServers says how many servers run and how many stopped.
//
// Parameters:
//   - servers: the servers.
//
// Returns:
//   - string: the counts such as "4 servers · 3 running".
func countsOfServers(servers []inventory.Server) string {
	running := 0

	for i := range servers {
		if servers[i].Running {
			running++
		}
	}

	counts := util.Counted(len(servers), "server") + " · " + strconv.Itoa(running) + " running"
	if stopped := len(servers) - running; stopped > 0 {
		counts += " · " + strconv.Itoa(stopped) + " stopped"
	}

	return counts
}

// readingOf formats a sensor's reading.
//
// Parameters:
//   - sensor: the sensor.
//
// Returns:
//   - string: the reading such as "21 °C", or "unavailable".
func readingOf(sensor *probe.Sensor) string {
	if !sensor.Valid {
		return "unavailable"
	}

	unit := sensor.Unit.String()
	if sensor.Unit == sdr.UnitCelsius {
		unit = "°C"
	}

	return strconv.FormatFloat(sensor.Value, 'f', -1, 64) + " " + unit
}

// reasonOf turns a server change's failure into a sentence for the page.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - string: the reason.
func reasonOf(err error) string {
	reason := err.Error()

	for _, prefix := range reasonPrefixes {
		reason = strings.TrimPrefix(reason, prefix)
	}

	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}

// roleLabel names a sensor's role for the page.
//
// Parameters:
//   - role: the role, or "".
//
// Returns:
//   - string: the role's label, or "" for a sensor gpsu does not read.
func roleLabel(role string) string {
	for _, option := range settingsUI.Roles {
		if option.Value == role && role != "" {
			return option.Label
		}
	}

	return ""
}

// serverRowOf returns a server as the list shows it.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - settingsUI.ServerRow: the row.
func serverRowOf(server *inventory.Server) settingsUI.ServerRow {
	row := settingsUI.ServerRow{
		Name: server.Settings.Name, Host: server.Settings.Host, Template: server.Settings.Template,
		State: "Controls", Problem: server.Problem, Tone: ui.ToneNormal, Running: server.Running,
	}

	switch {
	case !server.Running:
		row.State, row.Tone = "Stopped", ui.ToneWarn
	case server.Settings.Observe:
		row.State, row.Tone = "Observes", ui.ToneWarn
	default:
	}

	return row
}
