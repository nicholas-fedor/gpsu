// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Provider keeps the identity provider. [provider.Service] implements it.
type Provider interface {
	// Current returns the provider.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - provider.Settings: the provider. It is not enabled without one.
	//   - error: a failed query.
	Current(ctx context.Context) (provider.Settings, error)

	// Remove removes the provider and signs out its users.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//
	// Returns:
	//   - error: [provider.ErrNotSet], or a failed query or statement.
	Remove(ctx context.Context, actor string) error

	// Save sets or changes the provider.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - change: the new provider.
	//
	// Returns:
	//   - error: [provider.ErrInvalid], [provider.ErrConfirm],
	//     [provider.ErrCheck], or a failed query or statement.
	Save(ctx context.Context, actor string, change *provider.Change) error
}

// Limits keeps the limits on signing in. [signin.Service] implements it.
type Limits interface {
	// Save replaces the limits an admin set.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - set: the limits. A zero limit keeps its default.
	//
	// Returns:
	//   - error: [signin.ErrInvalid], or a failed statement.
	Save(ctx context.Context, actor string, set *signin.Limits) error

	// Set returns the limits an admin set.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - signin.Limits: the limits set. An unset limit is zero.
	//   - error: a failed query.
	Set(ctx context.Context) (signin.Limits, error)
}

// Notices of the Sign-in page.
const (
	// noticeSaved confirms a saved provider.
	noticeSaved = "Identity provider saved."

	// noticeLimits confirms saved sign-in limits.
	noticeLimits = "Sign-in limits saved."

	// doneLimits is the ?done= value after the sign-in limits are saved.
	doneLimits = "limits"

	// noticeRemoved confirms a removed provider.
	noticeRemoved = "Identity provider removed. Its users are signed out."

	// problemCheck explains an issuer that did not answer.
	problemCheck = "Nothing was saved. The issuer didn't answer. Check its URL and that gpsu can reach it."

	// problemVault explains a key in Vault that does not parse.
	problemVault = "Nothing was saved. Write the client secret's key in Vault as MOUNT:PATH#KEY or PATH#KEY."
)

// errVaultKey reports a key in Vault that does not parse.
var errVaultKey = errors.New("the client secret's key in Vault does not parse")

// removeSignIn removes the identity provider.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to redirect.
func (s *Page) removeSignIn(c fiber.Ctx) error {
	err := s.deps.Provider.Remove(c.Context(), authz.CallerOf(c).User.Subject)
	if err != nil && !errors.Is(err, provider.ErrNotSet) {
		return fmt.Errorf("remove the identity provider: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/sign-in?done=removed")
}

// saveSignIn sets or changes the identity provider from the form. A new
// issuer draws the page again with the form filled in and a dialog that
// confirms it.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to redirect or write.
func (s *Page) saveSignIn(c fiber.Ctx) error {
	change := changeOf(c)

	vault, err := vaultOf(c)
	if err == nil {
		change.SecretVault = vault
		err = s.deps.Provider.Save(c.Context(), authz.CallerOf(c).User.Subject, change)
	}

	if err == nil {
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/sign-in?done=saved")
	}

	current, readErr := s.deps.Provider.Current(c.Context())
	if readErr != nil {
		return fmt.Errorf("read the identity provider: %w", readErr)
	}

	view := formOf(change, &current)

	switch {
	case errors.Is(err, errVaultKey):
		c.Status(fiber.StatusBadRequest)

		view.Error, view.SecretVault = problemVault, c.FormValue("clientSecretVault")
	case errors.Is(err, provider.ErrInvalid):
		c.Status(fiber.StatusBadRequest)

		view.Error = "Nothing was saved. " + refusal.Sentence(err)
	case errors.Is(err, provider.ErrConfirm):
		view.Confirm, view.Secret = settingsUI.ConfirmIssuer, change.Secret.Reveal()
	case errors.Is(err, provider.ErrCheck):
		c.Status(fiber.StatusUnprocessableEntity)

		view.Error = problemCheck
	default:
		return fmt.Errorf("save the identity provider: %w", err)
	}

	return s.drawSignIn(c, &view)
}

// saveSignInLimits replaces the limits on signing in from their card. A
// refusal draws the page again with the values as typed.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query or statement, or a failure to redirect or write.
func (s *Page) saveSignInLimits(c fiber.Ctx) error {
	text := signin.Text{
		IdleTimeout: c.FormValue("idleTimeout"), SessionLength: c.FormValue("sessionLength"),
		Failures: c.FormValue("failures"), FirstWait: c.FormValue("firstWait"), LongestWait: c.FormValue("longestWait"),
		RequireSecondFactor: c.FormValue("requireSecondFactor") == "on",
	}

	set, err := text.Limits()
	if err == nil {
		err = s.deps.Limits.Save(c.Context(), authz.CallerOf(c).User.Subject, &set)
	}

	if err == nil {
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/sign-in?done=" + doneLimits)
	}

	if !errors.Is(err, signin.ErrInvalid) {
		return fmt.Errorf("save the sign-in limits: %w", err)
	}

	current, readErr := s.deps.Provider.Current(c.Context())
	if readErr != nil {
		return fmt.Errorf("read the identity provider: %w", readErr)
	}

	c.Status(fiber.StatusBadRequest)

	view := viewOf(&current)

	view.Error, view.Limits = "Nothing was saved. "+refusal.Sentence(err), limitsCardOf(&text)

	return s.drawSignIn(c, &view)
}

// showSignIn draws the Sign-in page. ?done= confirms a change. ?confirm=remove
// asks to confirm removing the provider.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showSignIn(c fiber.Ctx) error {
	current, err := s.deps.Provider.Current(c.Context())
	if err != nil {
		return fmt.Errorf("read the identity provider: %w", err)
	}

	view := viewOf(&current)

	switch c.Query("done") {
	case doneSaved:
		view.Notice = noticeSaved
	case "removed":
		view.Notice = noticeRemoved
	case doneLimits:
		view.Notice = noticeLimits
	default:
	}

	if c.Query("confirm") == settingsUI.ConfirmRemove && current.Enabled {
		view.Confirm = settingsUI.ConfirmRemove
	}

	return s.drawSignIn(c, &view)
}

// drawSignIn writes the Sign-in page.
//
// Parameters:
//   - c: the request.
//   - view: the page without its frame.
//
// Returns:
//   - error: a failure to write.
func (s *Page) drawSignIn(c fiber.Ctx, view *settingsUI.SignIn) error {
	shell, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	view.Tabs, view.CSRFToken = tabsOf("sign-in"), shell.Shell.CSRFToken

	if s.deps.Limits != nil && view.Limits == nil {
		set, err := s.deps.Limits.Set(c.Context())
		if err != nil {
			return fmt.Errorf("read the sign-in limits: %w", err)
		}

		text := set.Text()

		view.Limits = limitsCardOf(&text)
	}

	return frame.Render(c, shell.Shell, settingsUI.SignInPage(*view))
}

// changeOf reads the form without the client secret's key in Vault. Groups
// are separated by commas. A command-line client row left empty is dropped.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - *provider.Change: the change.
func changeOf(c fiber.Ctx) *provider.Change {
	change := &provider.Change{
		SecretVault: nil, Secret: secret.Secret(c.FormValue("clientSecret")), Name: c.FormValue("name"),
		Issuer: c.FormValue("issuer"), ClientID: c.FormValue("clientID"), CLI: nil,
		Roles: provider.Roles{
			Admins: splitGroups(c.FormValue("admins")), Operators: splitGroups(c.FormValue("operators")),
			Viewers: splitGroups(c.FormValue("viewers")),
		},
		ConfirmIssuer: c.FormValue("confirmIssuer") == "on",
	}

	issuers, ids := c.Request().PostArgs().PeekMulti("cliIssuer"), c.Request().PostArgs().PeekMulti("cliClientID")

	for i := range min(len(issuers), len(ids)) {
		client := provider.Client{
			Issuer: strings.TrimSpace(string(issuers[i])), ClientID: strings.TrimSpace(string(ids[i])),
		}
		if client.Issuer != "" || client.ClientID != "" {
			change.CLI = append(change.CLI, client)
		}
	}

	return change
}

// formOf fills the page from a change that was not saved. The secret is left
// out unless a dialog asks to confirm.
//
// Parameters:
//   - change: the change.
//   - current: the provider now.
//
// Returns:
//   - settingsUI.SignIn: the page.
func formOf(change *provider.Change, current *provider.Settings) settingsUI.SignIn {
	view := viewOf(current)

	view.Name, view.Issuer, view.ClientID = change.Name, change.Issuer, change.ClientID
	view.Admins, view.Operators = strings.Join(change.Roles.Admins, ", "), strings.Join(change.Roles.Operators, ", ")
	view.Viewers, view.SecretVault, view.CLI = strings.Join(change.Roles.Viewers, ", "), "", nil

	if change.SecretVault != nil {
		view.SecretVault = change.SecretVault.String()
	}

	for _, client := range change.CLI {
		view.CLI = append(view.CLI, settingsUI.CLIClient{Issuer: client.Issuer, ClientID: client.ClientID})
	}

	return view
}

// limitsCardOf builds the sign-in limits card. Each field's helper text
// names its default.
//
// Parameters:
//   - text: the values to show.
//
// Returns:
//   - *settingsUI.SignInLimits: the card.
func limitsCardOf(text *signin.Text) *settingsUI.SignInLimits {
	defaults := signin.Defaults().Text()

	field := func(key, label, value, help, fallback string) settingsUI.TextField {
		return settingsUI.TextField{Key: key, Label: label, Value: value, Help: help + " Default: " + fallback + "."}
	}

	return &settingsUI.SignInLimits{
		Sessions: []settingsUI.TextField{
			field("idleTimeout", "Idle timeout", text.IdleTimeout,
				"Signs out a browser after this long unused.", defaults.IdleTimeout),
			field("sessionLength", "Session length", text.SessionLength,
				"Signs out a browser this long after it signs in.", defaults.SessionLength),
		},
		Failures: []settingsUI.TextField{
			field("failures", "Failures before a wait", text.Failures,
				"Failed sign-ins in a row before a username waits.", defaults.Failures),
			field("firstWait", "First wait", text.FirstWait,
				"Doubles with each later failure.", defaults.FirstWait),
			field("longestWait", "Longest wait", text.LongestWait,
				"The wait never grows past this.", defaults.LongestWait),
		},
		RequireSecondFactor: text.RequireSecondFactor,
	}
}

// splitGroups reads groups separated by commas.
//
// Parameters:
//   - text: the groups as typed.
//
// Returns:
//   - []string: the groups.
func splitGroups(text string) []string {
	var groups []string

	for group := range strings.SplitSeq(text, ",") {
		group = strings.TrimSpace(group)
		if group != "" {
			groups = append(groups, group)
		}
	}

	return groups
}

// vaultOf reads the client secret's key in Vault from the form.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - *config.VaultSecret: the key, or nil when the field is empty.
//   - error: [errVaultKey] for a key that does not parse.
func vaultOf(c fiber.Ctx) (*config.VaultSecret, error) {
	text := strings.TrimSpace(c.FormValue("clientSecretVault"))
	if text == "" {
		return nil, nil //nolint:nilnil // An empty field names no key, and that is not a failure.
	}

	vault, err := config.ParseVaultSecret(text)
	if err != nil {
		return nil, errVaultKey
	}

	return vault, nil
}

// viewOf shows the provider in the page.
//
// Parameters:
//   - current: the provider.
//
// Returns:
//   - settingsUI.SignIn: the page without its frame.
func viewOf(current *provider.Settings) settingsUI.SignIn {
	view := settingsUI.SignIn{
		Notice: "", Error: "", CSRFToken: "", Name: current.Name, Issuer: current.Issuer,
		ClientID: current.ClientID, Secret: "", SecretVault: "", SecretHelp: "",
		RedirectURL: current.RedirectURL, Admins: strings.Join(current.Roles.Admins, ", "),
		Operators: strings.Join(current.Roles.Operators, ", "), Viewers: strings.Join(current.Roles.Viewers, ", "),
		Confirm: "", Tabs: nil, CLI: nil, Limits: nil, Enabled: current.Enabled,
	}

	switch {
	case !current.Enabled:
		view.SecretHelp = "The web client's secret. gpsu encrypts it with the seal key."
	case current.SecretVault != nil:
		view.SecretVault = current.SecretVault.String()
		view.SecretHelp = "The secret is in Vault. Enter one here to encrypt it with the seal key instead."
	default:
		view.SecretHelp = "A secret is saved. Enter a new one to replace it."
	}

	for _, client := range current.CLI {
		view.CLI = append(view.CLI, settingsUI.CLIClient{Issuer: client.Issuer, ClientID: client.ClientID})
	}

	return view
}
