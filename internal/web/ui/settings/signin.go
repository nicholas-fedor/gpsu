// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// SignIn is the Sign-in settings page. It sets the identity provider.
type SignIn struct {
	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Name names the provider on the sign-in page.
	Name string

	// Issuer is the web client's issuer URL.
	Issuer string

	// ClientID is the web client's ID.
	ClientID string

	// Secret is a client secret typed in this form. It is filled in only
	// while a new issuer waits for confirming. Confirming then sends it
	// again.
	Secret string

	// SecretVault names the client secret's key in Vault, or is "".
	SecretVault string

	// SecretHelp says where the client secret is kept.
	SecretHelp string

	// RedirectURL is the web client's callback.
	RedirectURL string

	// Admins are the groups of admins, separated by commas.
	Admins string

	// Operators are the groups of operators, separated by commas.
	Operators string

	// Viewers are the groups of viewers, separated by commas.
	Viewers string

	// Confirm opens a dialog: [ConfirmIssuer], [ConfirmRemove], or "".
	Confirm string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// CLI are the command-line clients. An empty row follows them.
	CLI []CLIClient

	// Enabled reports that a provider is set.
	Enabled bool
}

// CLIClient is one command-line client in the form.
type CLIClient struct {
	// Issuer is the client's issuer URL.
	Issuer string

	// ClientID is the client's ID.
	ClientID string
}

// Dialogs of the Sign-in page.
const (
	// ConfirmIssuer asks to confirm a new issuer.
	ConfirmIssuer = "issuer"

	// ConfirmRemove asks to confirm removing the provider.
	ConfirmRemove = "remove"
)
