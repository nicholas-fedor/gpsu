// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package pages serves gpsu's web pages to signed-in browsers.
//
// Each page lives in its own subpackage. This package wires them together and
// mounts their routes behind the handlers that sign a browser in. Package frame
// builds what every page shares. Each page builds its views from the domain
// services and renders them with the components of package ui. What a role may
// not see is left out. The API leaves it out of its answers too.
package pages
