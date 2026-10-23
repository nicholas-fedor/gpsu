// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package mode changes who controls a server's fans. The mode command uses
// it.
//
// It sets an override that hands the fans to the iDRAC or holds a fixed
// speed. It can instead end the override so the curve takes over again. It
// can also hand every server to the iDRAC at once. An override without a
// duration lasts as long as the admin's defaults say.
package mode
