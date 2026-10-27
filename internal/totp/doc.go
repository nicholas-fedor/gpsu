// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package totp makes and checks time-based one-time passwords. It follows
// RFC 6238 (TOTP) over RFC 4226 (HOTP). It uses the parameters every common
// authenticator app supports. They are HMAC-SHA-1, six digits, and a
// 30-second step from the Unix epoch.
//
// A code checks against the step it falls in and the step on either side.
// A clock up to 30 seconds off therefore still works. A step that has been
// used is refused. A code read over someone's shoulder then can't be used
// again.
//
// A secret is shared with the app through a key URI. Its format is the one
// authenticator apps read from a QR code.
package totp
