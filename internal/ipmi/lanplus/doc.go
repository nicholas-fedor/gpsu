// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package lanplus is gpsu's IPMI v2.0 RMCP+ client. IPMI tools commonly call
// this interface "lanplus".
//
// [Open] establishes one authenticated, encrypted session with a BMC over
// UDP:
//  1. Get Channel Authentication Capabilities (IPMI v2.0 rev 1.1 §22.13) runs
//     outside a session. It confirms the channel accepts RMCP+.
//  2. RMCP+ Open Session Request and Response (§13.17, §13.18) propose the
//     configured cipher suites in order.
//  3. RAKP Messages 1 to 4 (§13.20 to §13.23) authenticate both ends. They
//     also derive the session keys (§13.31, §13.32).
//  4. Set Session Privilege Level (§22.18) raises the privilege level. Every
//     session starts at USER level.
//
// A [Session] then carries one request at a time. [Client] wraps a session and
// opens a new one after any session or transport failure. A BMC reset or an
// expired session then heals on the next request.
package lanplus
