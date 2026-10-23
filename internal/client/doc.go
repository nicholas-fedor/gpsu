// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package client calls a gpsu server's JSON API for the command-line
// commands.
//
// It sends the bearer token the settings name and turns the API's error
// responses into errors. Each command's use case lives in a subpackage named
// after it. One example is status.
package client
