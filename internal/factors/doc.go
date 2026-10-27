// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package factors keeps the second factors of local accounts. A second factor
// is an authenticator app that shows TOTP codes. One-time recovery codes back
// it up.
//
// A user adds an app in two steps. gpsu first makes a secret and shows it as a
// QR code. The app is added once the user enters a code from it. Confirming
// the app makes ten recovery codes. gpsu shows them once.
//
// The app's secret is encrypted with the seal key. Only the SHA-256 of each
// recovery code is kept. A recovery code works once. A TOTP code works once
// too.
package factors
