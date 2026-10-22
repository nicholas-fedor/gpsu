// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package status reports each server a gpsu server controls, for the status
// command.
//
// It reads the servers from the API. It says who controls each server's
// fans with the same words as the web pages, and shows the latest readings.
package status
