// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package rmcpplus holds the IPMI v2.0 RMCP+ wire format and its cryptography.
// The lanplus client shares it with the fake BMC its tests talk to.
//
// It covers:
//   - the RMCP header of IPMI v2.0 rev 1.1 §13.1.3, Table 13-2
//   - the IPMI v1.5 and v2.0 session packets of §13.6 and Table 13-8
//   - the session setup messages of §13.17 to §13.24, Tables 13-9 to 13-15
//   - the RAKP key exchange of §13.31 and the additional keying material of
//     §13.32
//   - the integrity and confidentiality algorithms of §13.28 and §13.29
//
// Only cipher suites 3 and 17 are supported (§22.15.2, Table 22-20). Both
// authenticate every message and encrypt it with AES-CBC-128. That is what an
// iDRAC offers. It is also what a fan controller sending administrator
// commands should require.
package rmcpplus
