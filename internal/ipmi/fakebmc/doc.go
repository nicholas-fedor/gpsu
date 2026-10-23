// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package fakebmc is an in-process BMC that speaks IPMI v2.0 RMCP+ over UDP.
// It serves tests that must not touch real hardware.
//
// It implements the BMC side of what the lanplus client uses. It answers Get
// Channel Authentication Capabilities outside a session. It runs the RMCP+
// Open Session and RAKP exchange for cipher suites 3 and 17. It also answers
// Set Session Privilege Level and Close Session. Every other request goes to
// a [Handler]. Tests can drop packets and expire sessions to exercise retries
// and reconnects.
//
// It shares the rmcpplus package with the client. The two therefore cannot
// catch a mistake they share. The e2e tests run an independent IPMI implementation
// against it to rule that out.
package fakebmc
