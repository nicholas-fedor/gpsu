// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package provider keeps the identity provider in gpsu's database. It holds
// the OpenID Connect clients and the groups that map to each role. Admins
// set, change, and remove the provider while gpsu runs. Sign-in uses each
// change at once.
//
// The web client's secret is encrypted with the seal key or named in Vault.
// A provider is checked by discovering its issuers before it is saved. At
// startup, discovery waits for the first sign-in. A provider that is down
// then never holds up fan control.
//
// Changing the issuer or removing the provider signs out every user of the
// provider. Their subjects come from the provider. A user of another
// provider could otherwise carry on as someone else. Local accounts keep
// their logins.
package provider
