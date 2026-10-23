// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package status reports how gpsu itself is doing.
//
// A Tracker records each server's ticks. It says which servers have gone too long
// without a successful tick. The readiness check reports them. It also keeps the
// last hour of reads. The Status page shows from them how quickly each BMC
// answers and how often it fails. A Service gathers that with the database's
// health and gpsu's own settings into one Report.
package status
