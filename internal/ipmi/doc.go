// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ipmi holds the IPMI message layer and the standard commands gpsu
// sends to a BMC.
//
// It covers what sits inside an IPMI payload. It defines the network
// functions and completion codes. It encodes and decodes the request and
// response messages of IPMI v2.0 rev 1.1 §13.8, "IPMI LAN Message Format".
// The session that carries the messages lives in the lanplus package.
//
// Commands are sent through a [Sender]. [Do] treats every completion code
// other than [CompletionOK] as an error. That way a BMC that rejects a
// command can never look like a success.
package ipmi
